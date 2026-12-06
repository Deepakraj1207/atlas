//go:build !windows

package drivers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

// On Linux drivers come with the kernel and arrive with system updates;
// what can be updated separately is firmware, through fwupd (the LVFS).
// Device Manager's actions (disabling a device, forgetting one, backing
// drivers up, the driver store) have no Linux equivalent.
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

func (linuxPlatform) caps() core.DriverCaps {
	return core.DriverCaps{Install: true, Source: "fwupd"}
}

func (linuxPlatform) admin() bool { return os.Geteuid() == 0 }

func (linuxPlatform) documents() string {
	home, _ := os.UserHomeDir()
	if d := os.Getenv("XDG_DOCUMENTS_DIR"); d != "" {
		return d
	}
	return filepath.Join(home, "Documents")
}

func (p linuxPlatform) inventory(ctx context.Context) ([]core.Driver, []core.DeviceProblem, []string, error) {
	out, err := p.run(ctx, "lspci", "-k", "-nn")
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

// parseLspci reads `lspci -k -nn`.
func parseLspci(s string) ([]core.Driver, []core.DeviceProblem) {
	var ds []core.Driver
	var probs []core.DeviceProblem
	var cur *core.Driver
	var rawClass string
	flush := func() {
		if cur == nil {
			return
		}
		if cur.Service == "" {
			for _, k := range important {
				if strings.Contains(rawClass, k) {
					probs = append(probs, core.DeviceProblem{Device: cur.Name, Class: cur.Class, ID: cur.Instance, Code: 28, Problem: "It has no driver in use."})
					break
				}
			}
		} else {
			ds = append(ds, *cur)
		}
		cur = nil
	}
	for _, line := range strings.Split(s, "\n") {
		if line == "" {
			continue
		}
		if line[0] != '\t' && line[0] != ' ' {
			flush()
			// "00:02.0 VGA compatible controller [0300]: Intel Corporation UHD Graphics 620 [8086:5917] (rev 07)"
			slot, rest, _ := strings.Cut(line, " ")
			class, dev, ok := strings.Cut(rest, ": ")
			if !ok {
				continue
			}
			if i := strings.LastIndex(dev, " (rev "); i > 0 {
				dev = dev[:i]
			}
			hw := ""
			if i := strings.LastIndex(dev, " ["); i > 0 && strings.HasSuffix(dev, "]") {
				hw, dev = "PCI\\VEN_"+strings.ToUpper(strings.Replace(dev[i+2:len(dev)-1], ":", "&DEV_", 1)), dev[:i]
			}
			if i := strings.LastIndex(class, " ["); i > 0 {
				class = class[:i]
			}
			rawClass = class
			cur = &core.Driver{Name: dev, Class: linuxClass(class), HW: hw, Instance: "pci:" + slot, Provider: "Linux kernel"}
			continue
		}
		if cur == nil {
			continue
		}
		k, v, _ := strings.Cut(strings.TrimSpace(line), ": ")
		switch k {
		case "Kernel driver in use":
			cur.Service, cur.Inf = v, v
			cur.Version = moduleVersion(v)
		case "Subsystem":
			cur.Maker = v
		}
	}
	flush()
	return ds, probs
}

// moduleVersion is a kernel module's own version, or the kernel's.
func moduleVersion(mod string) string {
	if b, err := os.ReadFile(filepath.Join("/sys/module", mod, "version")); err == nil {
		return strings.TrimSpace(string(b))
	}
	if b, err := os.ReadFile("/proc/sys/kernel/osrelease"); err == nil {
		return strings.TrimSpace(string(b))
	}
	return ""
}

func linuxClass(c string) string {
	switch {
	case strings.Contains(c, "VGA"), strings.Contains(c, "3D"), strings.Contains(c, "Display"):
		return "DISPLAY"
	case strings.Contains(c, "Network"), strings.Contains(c, "Ethernet"), strings.Contains(c, "Wireless"):
		return "NET"
	case strings.Contains(c, "Audio"), strings.Contains(c, "Multimedia"):
		return "MEDIA"
	case strings.Contains(c, "USB"):
		return "USB"
	case strings.Contains(c, "SATA"), strings.Contains(c, "Non-Volatile"), strings.Contains(c, "RAID"):
		return "SCSIADAPTER"
	case strings.Contains(c, "Bridge"), strings.Contains(c, "bridge"), strings.Contains(c, "SMBus"), strings.Contains(c, "Signal processing"):
		return "SYSTEM"
	case strings.Contains(c, "Bluetooth"):
		return "BLUETOOTH"
	}
	return "OTHER"
}

// ---- fwupd ----------------------------------------------------------------------

type fwupdDevice struct {
	Name     string
	Vendor   string
	DeviceID string `json:"DeviceId"`
	Version  string
	Guid     []string
	Flags    []string
	Releases []struct {
		Version string
		Created int64
		Size    int64
		Flags   []string
	}
	Created     int64
	Modified    int64
	UpdateState int
	UpdateError string
}

func (p linuxPlatform) search(ctx context.Context) ([]rawOffer, []pnpDevice, bool, error) {
	out, err := p.run(ctx, "fwupdmgr", "get-updates", "--json")
	if errors.Is(err, errNotInstalled) {
		return nil, nil, false, errors.New("fwupd isn't installed: install it to look for firmware updates. Linux drivers come with the kernel and arrive with system updates")
	}
	offers, perr := parseFwupd(out)
	if perr != nil {
		if err != nil {
			return nil, nil, true, nil // fwupdmgr exits with an error when there is nothing to update
		}
		return nil, nil, false, perr
	}
	return offers, nil, true, nil
}

func parseFwupd(s string) ([]rawOffer, error) {
	var doc struct{ Devices []fwupdDevice }
	if err := json.Unmarshal([]byte(s), &doc); err != nil {
		return nil, err
	}
	var out []rawOffer
	browse := false
	for _, d := range doc.Devices {
		if len(d.Releases) == 0 {
			continue
		}
		r := d.Releases[0]
		o := rawOffer{ID: d.DeviceID, Title: d.Vendor + " - Firmware - " + d.Name + " " + r.Version, Class: "FIRMWARE", Maker: d.Vendor,
			Model: d.Name, MB: round1(float64(r.Size) / (1 << 20)), Browse: &browse}
		for _, f := range d.Flags {
			if f == "needs-reboot" {
				o.Reboot = true
			}
		}
		if r.Created > 0 {
			o.Date = time.Unix(r.Created, 0).UTC().Format("2006-01-02")
		}
		out = append(out, o)
	}
	return out, nil
}

func (p linuxPlatform) install(ctx context.Context, ids []string, step func(installMsg)) error {
	for _, id := range ids {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		step(installMsg{Step: "download", ID: id})
		out, err := p.run(ctx, "fwupdmgr", "update", id, "--assume-yes", "--no-reboot-check")
		if err != nil {
			msg := lastLine(out)
			if msg == "" {
				msg = err.Error()
			}
			step(installMsg{Step: "error", ID: id, Msg: msg})
			continue
		}
		step(installMsg{Step: "done", ID: id, OK: true, Reboot: strings.Contains(strings.ToLower(out), "restart")})
	}
	return nil
}

func (linuxPlatform) problems(ctx context.Context) (rawProblems, error) {
	return rawProblems{Unsupported: "Linux doesn't keep disabled or disconnected devices the way Windows does."}, nil
}

var errLinux = errors.New("Linux has no equivalent: drivers come with the kernel")

func (linuxPlatform) setEnabled(context.Context, string, bool) error { return errLinux }
func (linuxPlatform) removeDevice(context.Context, string) error     { return errLinux }

func (p linuxPlatform) history(ctx context.Context) ([]rawHistory, error) {
	out, err := p.run(ctx, "fwupdmgr", "get-history", "--json")
	if errors.Is(err, errNotInstalled) {
		return nil, errors.New("fwupd isn't installed")
	}
	var doc struct{ Devices []fwupdDevice }
	if json.Unmarshal([]byte(out), &doc) != nil {
		return nil, nil // nothing recorded yet
	}
	var res []rawHistory
	for _, d := range doc.Devices {
		ver := d.Version
		if len(d.Releases) > 0 {
			ver = d.Releases[0].Version
		}
		h := rawHistory{Title: d.Vendor + " - Firmware - " + ver, Code: 2}
		if d.UpdateState == 3 || d.UpdateError != "" { // FWUPD_UPDATE_STATE_FAILED
			h.Code, h.HR = 4, d.UpdateError
		}
		if d.Name != "" {
			h.Title = d.Name + " - Firmware - " + ver
		}
		when := d.Modified
		if when == 0 {
			when = d.Created
		}
		h.Date = time.Unix(when, 0).UTC().Format(time.RFC3339)
		res = append(res, h)
	}
	return res, nil
}

func (linuxPlatform) exportDrivers(context.Context, string, func(string)) (string, error) {
	return "", errLinux
}
func (linuxPlatform) thirdPartyCount() int { return 0 }
func (linuxPlatform) addDrivers(context.Context, string, func(string)) (int, string, error) {
	return -1, "", errLinux
}
func (linuxPlatform) recycle(string) error                                   { return errLinux }
func (linuxPlatform) enumVersions(context.Context, string) (string, error)   { return "", nil }
func (linuxPlatform) infPath(inf string) string                              { return inf }
func (linuxPlatform) rollback(context.Context, string, string) (bool, error) { return false, errLinux }
func (linuxPlatform) storeXML(context.Context) []byte                        { return nil }
func (linuxPlatform) packageFolder(string, string) string                    { return "" }
func (linuxPlatform) deletePackage(context.Context, string) (int, string, error) {
	return -1, "", errLinux
}

func (linuxPlatform) restorePoint(context.Context, string) core.RestorePointResult {
	return core.RestorePointResult{Reason: "unsupported", Msg: "Linux has no restore points."}
}

func (linuxPlatform) restart(seconds int) error {
	return exec.Command("shutdown", "-r", fmt.Sprintf("+%d", max(1, (seconds+59)/60))).Run()
}

func (linuxPlatform) cancelRestart() error { return exec.Command("shutdown", "-c").Run() }

func (linuxPlatform) openDeviceManager() error {
	return errors.New("Linux has no Device Manager; All drivers shows the same devices")
}

func (linuxPlatform) openRestorePoints() error { return errors.New("Linux has no restore points") }

func (linuxPlatform) openFolder(path string) error {
	cmd := exec.Command("xdg-open", path)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// CreateRestorePoint: Linux has no restore points.
func CreateRestorePoint(ctx context.Context, desc, _ string) core.RestorePointResult {
	return linuxPlatform{}.restorePoint(ctx, desc)
}
