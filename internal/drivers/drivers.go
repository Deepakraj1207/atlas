// Package drivers lists the computer's devices and their drivers, explains
// devices that aren't working, and asks Windows Update (or fwupd on Linux)
// whether newer drivers exist. It never installs a driver itself: it opens
// the system's own installer, which shows what will change and handles
// restarts and rollback.
package drivers

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

// platform reads one operating system's drivers.
type platform interface {
	drivers(ctx context.Context) (ds []core.Driver, problems []rawProblem, notes []string, err error)
	updates(ctx context.Context) (us []core.DriverUpdate, source, how string, err error)
	openInstaller() error
	openDeviceManager() error
}

// rawProblem is a device the system reports as not working.
type rawProblem struct {
	Device string `json:"d"`
	Class  string `json:"c"`
	Code   int    `json:"code"`
	// Text is used when there's no code (Linux).
	Text string `json:"-"`
	Fix  string `json:"-"`
}

// Service implements core.DriverService.
type Service struct {
	p   platform
	now func() time.Time
}

// New creates the service for this computer.
func New() *Service { return &Service{p: newPlatform(), now: time.Now} }

// Drivers lists devices and problems. It only reads.
func (s *Service) Drivers(ctx context.Context) (core.DriverReport, error) {
	ds, raw, notes, err := s.p.drivers(ctx)
	r := core.DriverReport{At: s.now(), Notes: notes}
	if err != nil {
		return r, err
	}
	sort.SliceStable(ds, func(i, j int) bool {
		if ci, cj := strings.ToLower(ds[i].Class), strings.ToLower(ds[j].Class); ci != cj {
			return ci < cj
		}
		return strings.ToLower(ds[i].Device) < strings.ToLower(ds[j].Device)
	})
	r.Drivers = ds
	for _, p := range raw {
		if p.Code == 45 {
			r.Unplugged++
			continue
		}
		problem, fix := Explain(p.Code)
		if p.Text != "" {
			problem, fix = p.Text, p.Fix
		}
		name := strings.TrimSpace(p.Device)
		if name == "" {
			// Windows has no name for a device whose driver is missing.
			name = "Unknown device"
			if p.Class != "" && p.Class != "Other" {
				name = "Unknown " + strings.ToLower(p.Class) + " device"
			}
		}
		r.Problems = append(r.Problems, core.DeviceProblem{Device: name, Class: p.Class, Code: p.Code, Problem: problem, Fix: fix})
	}
	return r, ctx.Err()
}

// CheckUpdates asks for newer drivers. It only reads.
func (s *Service) CheckUpdates(ctx context.Context) (core.DriverUpdates, error) {
	us, source, how, err := s.p.updates(ctx)
	return core.DriverUpdates{At: s.now(), Updates: us, Source: source, HowToInstall: how}, err
}

// OpenInstaller opens the system's own driver installer.
func (s *Service) OpenInstaller() error { return s.p.openInstaller() }

// OpenDeviceManager opens Device Manager.
func (s *Service) OpenDeviceManager() error { return s.p.openDeviceManager() }

// Explain turns a Device Manager problem code into plain words and a fix.
func Explain(code int) (problem, fix string) {
	switch code {
	case 1, 18, 19, 39:
		return "Its driver is missing or damaged", "Reinstall the driver: in Device Manager choose Update driver, or get it from the maker's website."
	case 3:
		return "Its driver may be damaged", "Restart the computer; if it stays, reinstall the driver."
	case 10:
		return "It can't start", "Restart the computer, then update its driver."
	case 12:
		return "Not enough free resources for it", "Turn off a device you don't use, or update the computer's firmware (BIOS/UEFI)."
	case 14:
		return "It needs a restart", "Restart the computer."
	case 21:
		return "Windows is removing it", "Wait a moment, then restart."
	case 22:
		return "It is turned off", "Turn it back on in Device Manager if you need it."
	case 24:
		return "It isn't working or isn't there", "Check it's connected; if it is built in, update the computer's firmware."
	case 28:
		return "Its driver isn't installed", "Look for an optional driver update, or get the driver from the maker's website."
	case 29:
		return "It's turned off in the firmware settings", "Turn it on in the computer's BIOS/UEFI settings."
	case 31, 37:
		return "Windows can't load its driver", "Update or reinstall its driver."
	case 32:
		return "Its driver is turned off", "Reinstall its driver."
	case 43:
		return "Windows stopped it after it reported a problem", "Unplug and reconnect it, or update its driver."
	case 47:
		return "It was prepared for safe removal", "Unplug it and plug it back in."
	case 48:
		return "Its driver is blocked because of known problems", "Get a newer driver from the maker."
	case 52:
		return "Its driver isn't signed, so Windows won't trust it", "Get a signed driver from the maker."
	}
	return "It isn't working properly", "Open Device Manager to see more, or update its driver."
}

var _ core.DriverService = (*Service)(nil)

// className makes Windows' device classes readable.
func className(c string) string {
	switch c {
	case "DISPLAY", "Display":
		return "Display"
	case "NET", "Net":
		return "Network"
	case "MEDIA", "Media":
		return "Sound"
	case "HIDClass", "HIDCLASS":
		return "Input"
	case "USB", "USBDevice":
		return "USB"
	case "DiskDrive", "DISKDRIVE":
		return "Drive"
	case "SCSIAdapter", "HDC", "hdc", "SCSIADAPTER":
		return "Storage controller"
	case "Bluetooth", "BLUETOOTH":
		return "Bluetooth"
	case "Camera", "Image":
		return "Camera"
	case "Monitor", "MONITOR":
		return "Screen"
	case "System", "SYSTEM":
		return "System"
	case "AUDIOENDPOINT", "AudioEndpoint":
		return "Audio endpoint"
	case "AUDIOPROCESSINGOBJECT", "AudioProcessingObject":
		return "Audio effects"
	case "PRINTQUEUE", "PrintQueue":
		return "Print queue"
	case "SOFTWARECOMPONENT", "SoftwareComponent":
		return "Software component"
	case "SOFTWAREDEVICE", "SoftwareDevice":
		return "Software device"
	case "":
		return "Other"
	}
	// Win32_PnPSignedDriver gives some classes in capitals (KEYBOARD,
	// MOUSE, PROCESSOR); show them like the rest.
	if strings.ToUpper(c) == c {
		return c[:1] + strings.ToLower(c[1:])
	}
	return c
}
