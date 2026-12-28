package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var defaults = []string{"fan.fan", "switch.lights", "light.top_livingroom_ceiling", "light.stairwell_4", "light.downstairs_bedroom_ceiling_light"}

type settings struct {
	URL    string   `json:"url"`
	Token  string   `json:"token"`
	Lights []string `json:"lights"`
}

func readSettings(path string) (settings, error) {
	var cfg settings
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return settings{URL: "http://homeassistant.local:8123", Lights: defaults}, nil
	}
	if err != nil {
		return cfg, err
	}
	err = json.Unmarshal(data, &cfg)
	return cfg, err
}

func (s settings) save(path string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".settings-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) //nolint:errcheck
	err = json.NewEncoder(f).Encode(s)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

type entity struct {
	ID         string `json:"entity_id"`
	State      string `json:"state"`
	Attributes struct {
		Name    string          `json:"friendly_name"`
		Members json.RawMessage `json:"entity_id"`
	} `json:"attributes"`
}

func (e entity) name() string {
	if e.Attributes.Name != "" {
		return e.Attributes.Name
	}
	return e.ID
}

func (e entity) supported() bool {
	if strings.HasPrefix(e.ID, "light.") || strings.HasPrefix(e.ID, "fan.") || e.ID == "switch.lights" {
		return true
	}
	var members []string
	if !strings.HasPrefix(e.ID, "group.") || json.Unmarshal(e.Attributes.Members, &members) != nil || len(members) == 0 {
		return false
	}
	for _, id := range members {
		if !strings.HasPrefix(id, "light.") {
			return false
		}
	}
	return true
}

var client = &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (s settings) request(ctx context.Context, target string) (map[string]entity, error) {
	base, err := url.Parse(s.URL)
	if err != nil || base.Hostname() == "" || base.User != nil || base.RawQuery != "" || base.Fragment != "" || (base.Scheme != "http" && base.Scheme != "https") {
		return nil, errors.New("enter an HTTP or HTTPS base URL")
	}
	if s.Token == "" {
		return nil, errors.New("enter a long-lived access token")
	}
	method, path := http.MethodGet, "states"
	var body bytes.Buffer
	if target != "" {
		domain, _, _ := strings.Cut(target, ".")
		switch domain {
		case "group":
			domain = "homeassistant"
		case "light", "fan", "switch":
		default:
			return nil, errors.New("unsupported entity")
		}
		method, path = http.MethodPost, "services/"+domain+"/toggle"
		if err := json.NewEncoder(&body).Encode(map[string]string{"entity_id": target}); err != nil {
			return nil, err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(s.URL, "/")+"/api/"+path, &body)
	if err != nil {
		return nil, errors.New("invalid request URL")
	}
	req.Header.Set("Authorization", "Bearer "+s.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("cannot reach Home Assistant; check the URL and connection")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode/100 != 2 {
		return nil, fmt.Errorf("received HTTP %d", resp.StatusCode)
	}
	if target != "" {
		return nil, nil
	}
	var list []entity
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		return nil, errors.New("invalid Home Assistant state response")
	}
	states := map[string]entity{}
	for _, e := range list {
		if e.supported() {
			states[e.ID] = e
		}
	}
	return states, nil
}
