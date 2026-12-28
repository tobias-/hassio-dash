package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dash", "settings.json")
	s, err := readSettings(path)
	if err != nil || len(s.Lights) != 5 {
		t.Fatal("missing defaults", err)
	}
	s.Token = "test"
	if err := s.save(path); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("permissions", err)
	}
	got, err := readSettings(path)
	if err != nil || !reflect.DeepEqual(got, s) {
		t.Fatal("round trip failed", err)
	}
}

func TestHomeAssistant(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/states", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test" {
			t.Error("missing token")
		}
		_, _ = w.Write([]byte(`[
 {"entity_id":"fan.fan","state":"off","attributes":{"friendly_name":"Fan"}},
 {"entity_id":"switch.lights","state":"on"},
 {"entity_id":"group.hall","attributes":{"entity_id":["light.a"]}},
 {"entity_id":"group.mixed","attributes":{"entity_id":["light.a","switch.b"]}},
 {"entity_id":"switch.b"},{"entity_id":"sensor.other","attributes":{"entity_id":"light.a"}}
 ]`))
	})
	mux.HandleFunc("POST /api/services/{domain}/toggle", func(_ http.ResponseWriter, r *http.Request) {
		var payload map[string]string
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
		}
		want := map[string]string{"fan.fan": "fan", "switch.lights": "switch", "light.a": "light", "group.hall": "homeassistant"}
		if want[payload["entity_id"]] != r.PathValue("domain") {
			t.Error("wrong service")
		}
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	s := settings{URL: server.URL, Token: "test"}
	states, err := s.request(t.Context(), "")
	if err != nil || len(states) != 3 || states["fan.fan"].name() != "Fan" || states["switch.lights"].State != "on" || states["group.hall"].ID == "" {
		t.Fatal(states, err)
	}
	for _, id := range []string{"fan.fan", "switch.lights", "light.a", "group.hall"} {
		if _, err := s.request(t.Context(), id); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRejectRedirect(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/states" {
			t.Error("followed redirect")
		}
		http.Redirect(w, r, "/other", http.StatusFound)
	}))
	defer server.Close()
	s := settings{URL: server.URL, Token: "test"}
	if _, err := s.request(t.Context(), ""); err == nil {
		t.Fatal("accepted redirect")
	}
}
