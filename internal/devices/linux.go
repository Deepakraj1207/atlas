//go:build !windows

package devices

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/deepakraj1207/atlas/internal/core"
)

type linuxPlatform struct{ root string }

func newPlatform() platform { return linuxPlatform{root: "/"} }

func (p linuxPlatform) read(s string) string {
	b, _ := os.ReadFile(filepath.Join(p.root, s))
	return strings.TrimSpace(string(b))
}

func (p linuxPlatform) devices(context.Context) ([]core.Device, error) {
	var out []core.Device
	// Screens: every connected display connector.
	cons, _ := filepath.Glob(filepath.Join(p.root, "sys/class/drm/card*-*"))
	for _, c := range cons {
		rel, _ := filepath.Rel(p.root, c)
		if p.read(filepath.Join(rel, "status")) != "connected" {
			continue
		}
		name := filepath.Base(c)
		if _, after, ok := strings.Cut(name, "-"); ok {
			name = after
		}
		out = append(out, core.Device{Kind: "screen", Name: connectorName(name), Status: "Connected", OK: true})
	}
	// Cameras.
	vids, _ := filepath.Glob(filepath.Join(p.root, "sys/class/video4linux/video*"))
	seen := map[string]bool{}
	for _, v := range vids {
		rel, _ := filepath.Rel(p.root, v)
		name := p.read(filepath.Join(rel, "name"))
		if name == "" || seen[name] {
			continue // each camera has several nodes
		}
		seen[name] = true
		out = append(out, core.Device{Kind: "camera", Name: name, Status: "Working", OK: true})
	}
	// Sound cards.
	for _, line := range strings.Split(p.read("proc/asound/cards"), "\n") {
		line = strings.TrimSpace(line)
		if _, rest, ok := strings.Cut(line, "]: "); ok {
			name := rest
			if _, after, ok := strings.Cut(rest, " - "); ok {
				name = after
			}
			out = append(out, core.Device{Kind: "sound card", Name: name, Status: "Working", OK: true})
		}
	}
	return out, nil
}

// connectorName turns "eDP-1" into "Built-in screen (eDP-1)".
func connectorName(c string) string {
	switch {
	case strings.HasPrefix(c, "eDP"), strings.HasPrefix(c, "LVDS"), strings.HasPrefix(c, "DSI"):
		return "Built-in screen (" + c + ")"
	case strings.HasPrefix(c, "HDMI"):
		return "HDMI screen (" + c + ")"
	case strings.HasPrefix(c, "DP"):
		return "DisplayPort screen (" + c + ")"
	}
	return "Screen (" + c + ")"
}

func (p linuxPlatform) play(ctx context.Context, wav string) error {
	for _, player := range []string{"pw-play", "paplay", "aplay"} {
		if path, err := exec.LookPath(player); err == nil {
			args := []string{wav}
			if player == "aplay" {
				args = []string{"-q", wav}
			}
			if out, err := exec.CommandContext(ctx, path, args...).CombinedOutput(); err != nil {
				msg := strings.TrimSpace(string(out))
				if msg == "" {
					msg = err.Error()
				}
				return errors.New(player + ": " + msg)
			}
			return nil
		}
	}
	return errors.New("no sound player was found (pw-play, paplay or aplay)")
}

func (p linuxPlatform) openCamera() error {
	for _, app := range []string{"snapshot", "cheese", "guvcview", "kamoso"} {
		if path, err := exec.LookPath(app); err == nil {
			cmd := exec.Command(path)
			if err := cmd.Start(); err != nil {
				return err
			}
			go func() { _ = cmd.Wait() }()
			return nil
		}
	}
	return errors.New("no camera app was found; install Snapshot or Cheese")
}
