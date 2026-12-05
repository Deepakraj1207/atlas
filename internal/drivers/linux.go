//go:build !windows

package drivers

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"strings"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

type linuxPlatform struct {
	run func(ctx context.Context, name string, args ...string) (string, error)
}

func newPlatform() platform { return linuxPlatform{run: runCmd} }

var errNotInstalled = errors.New("not installed")

func runCmd(ctx context.Context, name string, args ...string) (string, error) {
	if _, err := exec.LookPath(name); err != nil {
		return "", errNotInstalled
	}
	out, err := exec.CommandContext(ctx, name, args...).Output()
	return string(out), err
}

func (p linuxPlatform) drivers(ctx context.Context) ([]core.Driver, []rawProblem, []string, error) {
	out, err := p.run(ctx, "lspci", "-k")
	if errors.Is(err, errNotInstalled) {
		return nil, nil, []string{"Install pciutils (lspci) to see the computer's devices and drivers."}, nil
	}
	if err != nil {
		return nil, nil, nil, err
	}
	ds, probs := parseLspci(out)
	return ds, probs, nil, nil
}

// important are the kinds of device that matter when they have no driver.
var important = []string{"VGA", "3D", "Display", "Network", "Ethernet", "Wireless", "Audio", "Multimedia", "USB", "NVMe", "SATA", "Non-Volatile"}

// parseLspci reads `lspci -k`.
func parseLspci(s string) ([]core.Driver, []rawProblem) {
	var ds []core.Driver
	var probs []rawProblem
	var cur *core.Driver
	modules := false
	flush := func() {
		if cur == nil {
			return
		}
		if cur.File == "" {
			for _, k := range important {
				if strings.Contains(cur.Class, k) {
					fix := "No driver is loaded for it."
					if modules {
						fix = "A driver exists but isn't loaded; a restart or a firmware package may be needed."
					}
					probs = append(probs, rawProblem{Device: cur.Device, Class: cur.Class, Text: "It has no driver in use", Fix: fix})
					break
				}
			}
		} else {
			ds = append(ds, *cur)
		}
		cur, modules = nil, false
	}
	for _, line := range strings.Split(s, "\n") {
		if line == "" {
			continue
		}
		if line[0] != '\t' && line[0] != ' ' {
			flush()
			// "00:02.0 VGA compatible controller: Intel Corporation UHD Graphics 620 (rev 07)"
			_, rest, _ := strings.Cut(line, " ")
			class, dev, ok := strings.Cut(rest, ": ")
			if !ok {
				continue
			}
			if i := strings.LastIndex(dev, " (rev "); i > 0 {
				dev = dev[:i]
			}
			cur = &core.Driver{Device: dev, Class: linuxClass(class), Signed: true}
			continue
		}
		if cur == nil {
			continue
		}
		k, v, _ := strings.Cut(strings.TrimSpace(line), ": ")
		switch k {
		case "Kernel driver in use":
			cur.File = v
			cur.Provider = "Linux kernel"
		case "Kernel modules":
			modules = true
		}
	}
	flush()
	return ds, probs
}

func linuxClass(c string) string {
	switch {
	case strings.Contains(c, "VGA"), strings.Contains(c, "3D"), strings.Contains(c, "Display"):
		return "Display"
	case strings.Contains(c, "Network"), strings.Contains(c, "Ethernet"), strings.Contains(c, "Wireless"):
		return "Network"
	case strings.Contains(c, "Audio"), strings.Contains(c, "Multimedia"):
		return "Sound"
	case strings.Contains(c, "USB"):
		return "USB"
	case strings.Contains(c, "SATA"), strings.Contains(c, "Non-Volatile"), strings.Contains(c, "RAID"):
		return "Storage controller"
	}
	return c
}

func (p linuxPlatform) updates(ctx context.Context) ([]core.DriverUpdate, string, string, error) {
	how := "Firmware updates are installed with: fwupdmgr update (or GNOME Software › Updates)."
	out, err := p.run(ctx, "fwupdmgr", "get-updates", "--json")
	if errors.Is(err, errNotInstalled) {
		return nil, "fwupd", "Install fwupd to check for firmware updates. Linux drivers come with the kernel and arrive with system updates.", errors.New("fwupd isn't installed")
	}
	us, perr := parseFwupd(out)
	if perr != nil && err != nil {
		// fwupdmgr exits with an error when there is nothing to update.
		return nil, "fwupd", how, nil
	}
	if extra, err := p.run(ctx, "ubuntu-drivers", "list"); err == nil {
		for _, l := range strings.Split(strings.TrimSpace(extra), "\n") {
			if l = strings.TrimSpace(l); l != "" {
				name, _, _ := strings.Cut(l, ",")
				us = append(us, core.DriverUpdate{Title: name, Provider: "Ubuntu (extra driver)"})
			}
		}
		how += " Extra drivers: sudo ubuntu-drivers install."
	}
	return us, "fwupd", how, perr
}

func parseFwupd(s string) ([]core.DriverUpdate, error) {
	var doc struct {
		Devices []struct {
			Name, Vendor string
			Releases     []struct {
				Version string
				Created int64
				Size    int64
			}
		}
	}
	if err := json.Unmarshal([]byte(s), &doc); err != nil {
		return nil, err
	}
	var us []core.DriverUpdate
	for _, d := range doc.Devices {
		if len(d.Releases) == 0 {
			continue
		}
		r := d.Releases[0]
		u := core.DriverUpdate{Title: d.Name + " firmware " + r.Version, Device: d.Name, Provider: d.Vendor, Size: r.Size}
		if r.Created > 0 {
			u.Date = time.Unix(r.Created, 0).UTC().Format("2006-01-02")
		}
		us = append(us, u)
	}
	return us, nil
}

func (p linuxPlatform) openInstaller() error {
	for _, app := range [][]string{{"gnome-software", "--mode=updates"}, {"plasma-discover", "--mode", "update"}} {
		if path, err := exec.LookPath(app[0]); err == nil {
			cmd := exec.Command(path, app[1:]...)
			if err := cmd.Start(); err != nil {
				return err
			}
			go func() { _ = cmd.Wait() }()
			return nil
		}
	}
	return errors.New("no software updater app was found; run fwupdmgr update in a terminal")
}

func (p linuxPlatform) openDeviceManager() error {
	return errors.New("Linux has no Device Manager; the list here shows the same drivers")
}
