//go:build windows

package devices

import (
	"context"
	"strings"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/winps"
)

type winPlatform struct{}

func newPlatform() platform { return winPlatform{} }

const devicesScript = `ConvertTo-Json -Compress -InputObject @(Get-PnpDevice -PresentOnly -Class Camera,Image,AudioEndpoint,Monitor -ErrorAction SilentlyContinue|%{@{n=[string]$_.FriendlyName;c=[string]$_.Class;s=[string]$_.Status;i=[string]$_.InstanceId}})`

func (winPlatform) devices(ctx context.Context) ([]core.Device, error) {
	var raw []struct{ N, C, S, I string }
	if err := winps.JSON(ctx, devicesScript, &raw); err != nil {
		return nil, err
	}
	var out []core.Device
	for _, d := range raw {
		out = append(out, winDevice(d.N, d.C, d.S, d.I))
	}
	return out, nil
}

// winDevice turns a Plug and Play entry into a Device. Audio endpoints'
// instance IDs say which way the sound goes: {0.0.0…} plays, {0.0.1…}
// records.
func winDevice(name, class, status, id string) core.Device {
	d := core.Device{Name: name, OK: status == "OK", Status: "Working"}
	switch status {
	case "OK":
	case "Error":
		d.Status = "Not working"
	case "Degraded":
		d.Status = "Partly working"
	default:
		d.Status = status
	}
	switch class {
	case "Camera", "Image":
		d.Kind = "camera"
	case "Monitor":
		d.Kind = "screen"
	default:
		d.Kind = "speaker"
		if strings.Contains(strings.ToUpper(id), "{0.0.1.") {
			d.Kind = "microphone"
		}
	}
	return d
}

func (winPlatform) play(ctx context.Context, wav string) error {
	_, err := winps.Run(ctx, "(New-Object Media.SoundPlayer "+winps.Quote(wav)+").PlaySync()")
	return err
}

func (winPlatform) openCamera() error { return winps.Open("microsoft.windows.camera:") }
