# hassio-dash

Build the CLI with `make build`. Run `make tools` once with the Go binary directory on your PATH, then use `make check` for the same checks as CI.

## Home Assistant tray

On Linux, use a desktop with a StatusNotifierItem tray (such as XFCE with the Status Tray plugin), a session D-Bus and Zenity.

```sh
make build
bin/hassio-dash tray
```

On first launch, enter your Home Assistant base URL and a long-lived access token from **Profile → Security**. Use HTTPS on untrusted networks. Pick the devices to display and click **Save tray buttons**. The initial selection includes the fan, fan lights, upstairs living room ceiling, stairwell and downstairs bedroom ceiling when available.

Open the bulb icon's menu and click a device to toggle it. A checkmark means on. Unavailable devices are disabled. The menu refreshes after each toggle and every 15 seconds. Use **Refresh** for an immediate update, **Choose fan and lights…** to change the selection, or **Connection settings…** to replace the URL and token.

The Go and Python apps share `$XDG_CONFIG_HOME/hassio-dash/settings.json` (normally `~/.config/hassio-dash/settings.json`). The token is stored in plaintext with owner-only permissions. Keep this file private. The tray command requires Linux. Other commands remain available on macOS and Windows.

## Try the example

```sh
bin/hassio-dash --help
bin/hassio-dash -vv --log-format=json example
bin/hassio-dash -v example --delay=10s
```

Press Ctrl+C during the delay to cancel. On Unix, SIGINT exits with 130 and SIGTERM with 143. Usage errors exit with 2 and runtime errors with 1.

Logs go to stderr by default. Repeat `-v` or `-q` to change verbosity. Choose `--log-output` with stderr, stdout or a file path, `--log-format` with console or json, and `--log-color` with auto, always or never. A nonempty NO_COLOR disables color.

## Tracing

Tracing defaults to `none`. Choose one exporter with `--trace-exporter` or `OTEL_TRACES_EXPORTER`. The explicit flag takes precedence. Help, version and completion do not start a tracer.

```sh
bin/hassio-dash --trace-exporter=console example
bin/hassio-dash --zipkin example
bin/hassio-dash --trace-exporter=zipkin --zipkin-url=http://localhost:9411/v1/traces example
OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4318 bin/hassio-dash --trace-exporter=otlp example
```

- **Console** writes spans to stderr with IDs, duration, status and attributes. Command output stays on stdout.
- **Zipkin** requires OTLP ingestion enabled on the server. `--zipkin` is shorthand for `--trace-exporter=zipkin` and sends OTLP/HTTP protobuf to `http://localhost:9411/v1/traces`. Set `--zipkin-url` or `ZIPKIN_OTLP_ENDPOINT` to override it. A bare host URL uses `/v1/traces`. This shortcut ignores generic OTLP headers. For authenticated endpoints use the OTLP option below.
- **OTLP** uses HTTP/protobuf. Set `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT` for a full URL including the trace path. Use the standard OTLP headers environment variables for authentication.

Set `OTEL_SERVICE_NAME` to override the service name. The command span records the command name without arguments. Zerolog includes `trace_id` and `span_id` while tracing is active. Shutdown allows up to three seconds for pending spans, including after cancellation. A delivery failure emits a warning and preserves the command exit code.

## Shell completion

Run the command for your shell after adding the build directory to PATH. For Zsh, initialize completion with `autoload -Uz compinit && compinit` first if needed.

| Shell | Load for this session |
| --- | --- |
| Bash | `source <(hassio-dash completion bash)` |
| Zsh | `source <(hassio-dash completion zsh)` |
| Fish | `hassio-dash completion fish \| source` |

King generates scripts from the Kong command model in `cli.go`. When adapting this template, update the module path, internal imports and appName together.

## Releases

Run `make build` and `bin/hassio-dash --version` to see the development version and seven-character Git revision. A plain `go build` uses the fallback values `dev` and `unknown`.

To rehearse a release locally on Linux, run `make release VERSION=v1.2.3`. This replaces `dist/` with six archives and a SHA256SUMS file. It requires Bash, Go, Git, tar, zip, unzip and sha256sum. No tag or release is created locally.

Pull requests build the same archives with version `dev`. Pushing a tag matching `vMAJOR.MINOR.PATCH` publishes a GitHub release with generated notes after checks and packaging pass. Linux and macOS (darwin) use tar.gz, and Windows uses ZIP. Each platform gets amd64 and arm64 binaries with CGO disabled.

Verify downloaded archives with `sha256sum -c SHA256SUMS` from the directory containing all six files.
