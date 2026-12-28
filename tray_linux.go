package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"fyne.io/systray"
	"github.com/godbus/dbus/v5"
)

func dialog(ctx context.Context, input string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "zenity", append([]string{"--title=Hassio Dash", "--no-markup"}, args...)...)
	cmd.Stdin = strings.NewReader(input)
	out, err := cmd.Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return "", context.Canceled
	}
	return strings.TrimSpace(string(out)), err
}

func configure(ctx context.Context, path string, s settings, connect bool) (settings, error) {
	var err error
	if connect || s.Token == "" {
		s.URL, err = dialog(ctx, "", "--entry", "--text=Home Assistant base URL", "--entry-text="+s.URL)
		if err != nil {
			return s, err
		}
		s.Token, err = dialog(ctx, "", "--entry", "--hide-text", "--text=Long-lived access token (Profile → Security)")
		if err != nil {
			return s, err
		}
	}
	states, err := s.request(ctx, "")
	if err != nil {
		return s, err
	}
	if len(states) == 0 {
		return s, errors.New("no fans or lights found")
	}
	ids := slices.Sorted(maps.Keys(states))
	slices.SortStableFunc(ids, func(a, b string) int {
		if slices.Contains(s.Lights, a) != slices.Contains(s.Lights, b) {
			if slices.Contains(s.Lights, a) {
				return -1
			}
			return 1
		}
		return strings.Compare(states[a].name(), states[b].name())
	})
	var rows strings.Builder
	for _, id := range ids {
		fmt.Fprintf(&rows, "%t\n%s\n%s\n", slices.Contains(s.Lights, id), id, strings.Join(strings.Fields(states[id].name()), " "))
	}
	selected, err := dialog(ctx, rows.String(), "--list", "--checklist", "--column=Show", "--column=Entity", "--column=Name", "--print-column=2", "--separator=|", "--width=700", "--height=550", "--ok-label=Save tray buttons")
	if err != nil {
		return s, err
	}
	if selected == "" {
		return s, errors.New("select at least one device")
	}
	s.Lights = strings.Split(selected, "|")
	for _, id := range s.Lights {
		if _, ok := states[id]; !ok {
			return s, errors.New("invalid selection")
		}
	}
	return s, s.save(path)
}

func trayIcon() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 32, 32))
	for y := range 32 {
		for x := range 32 {
			if (x-16)*(x-16)+(y-12)*(y-12) <= 110 || x >= 11 && x <= 21 && (y >= 18 && y <= 24 || y >= 27 && y <= 29) {
				img.Set(x, y, color.RGBA{255, 197, 54, 255})
			}
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

func runTray(ctx context.Context) error {
	dir, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	path := filepath.Join(dir, "hassio-dash", "settings.json")
	cfg, err := readSettings(path)
	if err != nil {
		return err
	}
	if _, err := exec.LookPath("zenity"); err != nil {
		return err
	}
	if _, err := dbus.SessionBus(); err != nil {
		return err
	}
	systray.Run(func() {
		systray.SetIcon(trayIcon())
		systray.SetTooltip("Home Assistant")
		go func() {
			defer systray.Quit()
			first := cfg.Token == ""
			for ctx.Err() == nil {
				action := "connect"
				if !first {
					action = menu(ctx, cfg)
				}
				first = false
				if action == "quit" {
					return
				}
				next, err := configure(ctx, path, cfg, action == "connect")
				if err == nil {
					cfg = next
				} else if !errors.Is(err, context.Canceled) {
					_, _ = dialog(ctx, "", "--error", "--text="+err.Error())
				}
			}
		}()
	}, nil)
	return ctx.Err()
}

func menu(parent context.Context, s settings) string {
	ctx, cancel := context.WithCancel(parent)
	defer systray.ResetMenu()
	defer cancel()
	clicks := make(chan string)
	buttons := map[string]*systray.MenuItem{}
	if s.Token != "" {
		for _, id := range s.Lights {
			item := systray.AddMenuItemCheckbox(id, id, false)
			item.Disable()
			buttons[id] = item
			go func() {
				for {
					select {
					case <-ctx.Done():
						return
					case _, ok := <-item.ClickedCh:
						if !ok {
							return
						}
						select {
						case clicks <- id:
						case <-ctx.Done():
							return
						}
					}
				}
			}()
		}
	}
	status := systray.AddMenuItem("Updating…", "")
	status.Disable()
	systray.AddSeparator()
	choose := systray.AddMenuItem("Choose fan and lights…", "")
	connect := systray.AddMenuItem("Connection settings…", "")
	refresh := systray.AddMenuItem("Refresh", "")
	quit := systray.AddMenuItem("Quit", "")
	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
	target := ""
	for {
		if s.Token != "" {
			for _, item := range buttons {
				item.Disable()
			}
			var toggleErr error
			if target != "" {
				_, toggleErr = s.request(ctx, target)
			}
			states, err := s.request(ctx, "")
			for id, item := range buttons {
				e, ok := states[id]
				if !ok {
					item.SetTitle(id + " (unavailable)")
					continue
				}
				item.SetTitle(e.name())
				if e.State == "on" {
					item.Check()
				} else {
					item.Uncheck()
				}
				if e.State == "on" || e.State == "off" {
					item.Enable()
				} else {
					item.SetTitle(e.name() + " (" + e.State + ")")
				}
			}
			if toggleErr != nil {
				err = toggleErr
			}
			if err != nil {
				status.SetTitle(err.Error())
				status.Show()
			} else {
				status.Hide()
			}
		} else {
			status.SetTitle("Connect to Home Assistant")
		}
		target = ""
		select {
		case <-ctx.Done():
			return "quit"
		case <-quit.ClickedCh:
			return "quit"
		case <-choose.ClickedCh:
			return "choose"
		case <-connect.ClickedCh:
			return "connect"
		case <-refresh.ClickedCh:
		case <-tick.C:
		case target = <-clicks:
		}
	}
}
