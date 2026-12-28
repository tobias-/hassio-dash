package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/sdk/resource"
	sdk "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

func (opts cli) exporter(ctx context.Context, stderr io.Writer) (sdk.SpanExporter, error) {
	switch opts.TraceExporter {
	case "console":
		return consoleExporter{stderr}, nil
	case "zipkin":
		endpoint, err := url.Parse(opts.ZipkinURL)
		if err != nil || (endpoint.Scheme != "http" && endpoint.Scheme != "https") || endpoint.Hostname() == "" || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" {
			return nil, errors.New("invalid Zipkin OTLP URL")
		}
		if endpoint.Path == "" || endpoint.Path == "/" {
			endpoint.Path = "/v1/traces"
		}
		// Keep credentials for a configured OTLP collector off the Zipkin endpoint.
		return otlptracehttp.New(ctx, otlptracehttp.WithEndpointURL(endpoint.String()), otlptracehttp.WithHeaders(map[string]string{}))
	case "otlp":
		return otlptracehttp.New(ctx)
	default:
		return nil, errors.New("unsupported trace exporter")
	}
}

func (opts cli) execute(ctx context.Context, command string, log zerolog.Logger, stderr io.Writer) error {
	if opts.TraceExporter == "none" {
		return opts.dispatch(ctx, command, log)
	}
	exporter, err := opts.exporter(ctx, stderr)
	if err != nil {
		return fmt.Errorf("cannot initialize %s tracing", opts.TraceExporter)
	}
	service := os.Getenv("OTEL_SERVICE_NAME")
	if service == "" {
		service = appName
	}
	safe := &safeExporter{SpanExporter: exporter}
	provider := sdk.NewTracerProvider(
		sdk.WithResource(resource.NewSchemaless(attribute.String("service.name", service), attribute.String("service.version", version))),
		sdk.WithBatcher(safe, sdk.WithExportTimeout(2*time.Second)),
	)
	// Only command names are safe to record. Arguments can contain credentials.
	ctx, span := provider.Tracer(appName).Start(ctx, command, trace.WithNewRoot(), trace.WithAttributes(attribute.String("cli.command", command)))
	sc := span.SpanContext()
	log = log.With().Str("trace_id", sc.TraceID().String()).Str("span_id", sc.SpanID().String()).Logger()
	err = opts.dispatch(ctx, command, log)
	if err != nil {
		reason := "command failed"
		if errors.Is(err, context.Canceled) {
			reason = "command canceled"
		}
		span.SetStatus(codes.Error, reason)
	}
	span.End()
	// A signal may already have canceled the command context.
	flush, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	if shutdownErr := provider.Shutdown(flush); shutdownErr != nil || safe.failed.Load() {
		_, _ = fmt.Fprintln(stderr, "trace export failed")
	}
	return err
}

type consoleExporter struct{ out io.Writer }

func (e consoleExporter) ExportSpans(_ context.Context, spans []sdk.ReadOnlySpan) error {
	for _, s := range spans {
		sc := s.SpanContext()
		if _, err := fmt.Fprintf(e.out, "span=%s trace_id=%s span_id=%s duration=%s status=%s description=%q attributes=%v\n", s.Name(), sc.TraceID(), sc.SpanID(), s.EndTime().Sub(s.StartTime()), s.Status().Code, s.Status().Description, spanAttributes(s)); err != nil {
			return err
		}
	}
	return nil
}
func (consoleExporter) Shutdown(context.Context) error { return nil }

func spanAttributes(s sdk.ReadOnlySpan) []string {
	var fields []string
	for _, a := range s.Attributes() {
		fields = append(fields, string(a.Key)+"="+a.Value.String())
	}
	return fields
}

// Exporter errors can include the endpoint and credentials. Report failures
// once to the CLI stream after shutdown, without forwarding raw SDK errors.
type safeExporter struct {
	sdk.SpanExporter
	failed atomic.Bool
}

func (e *safeExporter) ExportSpans(ctx context.Context, spans []sdk.ReadOnlySpan) error {
	if err := e.SpanExporter.ExportSpans(ctx, spans); err != nil {
		e.failed.Store(true)
	}
	return nil
}
