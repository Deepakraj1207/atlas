//go:build !windows

package devices

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestLinuxDevices(t *testing.T) {
	root := t.TempDir()
	w := func(name, body string) {
		p := filepath.Join(root, name)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, []byte(body), 0o644)
	}
	w("sys/class/drm/card1-eDP-1/status", "connected\n")
	w("sys/class/drm/card1-HDMI-A-1/status", "disconnected\n")
	w("sys/class/video4linux/video0/name", "Integrated Camera: Integrated C\n")
	w("sys/class/video4linux/video1/name", "Integrated Camera: Integrated C\n")
	w("proc/asound/cards", " 0 [PCH            ]: HDA-Intel - HDA Intel PCH\n                      HDA Intel PCH at 0xea1f0000 irq 141\n")
	ds, _ := linuxPlatform{root: root}.devices(context.Background())
	if len(ds) != 3 || ds[0].Name != "Built-in screen (eDP-1)" || ds[1].Kind != "camera" || ds[2].Name != "HDA Intel PCH" {
		t.Errorf("%+v", ds)
	}
}
