//go:build !windows

package optimizer

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/deepakraj1207/atlas/internal/core"
)

type linuxPlatform struct {
	run  func(ctx context.Context, name string, args ...string) (string, error)
	look func(string) (string, error)
	root bool
	// booted is systemd's own test: is this system running systemd?
	booted func() bool
}

func newPlatform(string) platform {
	return &linuxPlatform{run: runOut, look: exec.LookPath, root: os.Geteuid() == 0, booted: func() bool {
		fi, err := os.Stat("/run/systemd/system")
		return err == nil && fi.IsDir()
	}}
}

func runOut(ctx context.Context, name string, args ...string) (string, error) {
	out, err := exec.CommandContext(ctx, name, args...).Output()
	return string(out), err
}

func (*linuxPlatform) catalogue() []entry { return linuxServices }
func (p *linuxPlatform) admin() bool      { return p.root }

func (p *linuxPlatform) elevation() core.Elevation {
	if p.root {
		return core.ElevationNone
	}
	return core.ElevationSudo
}

func (p *linuxPlatform) blocked() string {
	if _, err := p.look("systemctl"); err != nil || p.booted != nil && !p.booted() {
		return "This system isn't running systemd, so ATLAS can't read or change its services."
	}
	return ""
}

// sys is a systemctl command, through sudo unless ATLAS runs as root.
func (p *linuxPlatform) sys(args ...string) core.Command {
	if p.root {
		return core.Command{Program: "systemctl", Args: args}
	}
	return core.Command{Program: "sudo", Args: append([]string{"systemctl"}, args...)}
}

// startOf maps systemd's unit file state to StellarHub's three words:
// enabled starts by itself, masked can't start, anything else starts only
// when something asks for it.
func startOf(raw string) core.ServiceStart {
	switch {
	case strings.HasPrefix(raw, "masked"):
		return core.StartDisabled
	case strings.HasPrefix(raw, "enabled"), strings.HasPrefix(raw, "linked"), raw == "alias":
		return core.StartAuto
	}
	return core.StartManual
}

// parseShow reads `systemctl show` blocks.
func parseShow(out string) map[string]unit {
	res := map[string]unit{}
	for _, block := range strings.Split(strings.TrimSpace(out), "\n\n") {
		kv := map[string]string{}
		for _, l := range strings.Split(block, "\n") {
			if k, v, ok := strings.Cut(l, "="); ok {
				kv[k] = v
			}
		}
		if kv["Id"] == "" || kv["LoadState"] == "not-found" {
			continue
		}
		raw := kv["UnitFileState"]
		if kv["LoadState"] == "masked" {
			raw = "masked"
		}
		res[kv["Id"]] = unit{Name: kv["Id"], Start: startOf(raw), Running: kv["ActiveState"] == "active", Raw: raw}
	}
	return res
}

func (p *linuxPlatform) units(ctx context.Context, names []string) (map[string]unit, error) {
	if b := p.blocked(); b != "" {
		return nil, errors.New(b)
	}
	if len(names) == 0 {
		return map[string]unit{}, nil
	}
	out, err := p.run(ctx, "systemctl", append([]string{"show", "--property=Id,LoadState,UnitFileState,ActiveState", "--"}, names...)...)
	if err != nil && out == "" {
		return nil, fmt.Errorf("couldn't read the services: %w", err)
	}
	return parseShow(out), nil
}

func (p *linuxPlatform) printers(ctx context.Context) ([]string, bool) {
	if _, err := p.look("lpstat"); err != nil {
		return nil, false
	}
	out, err := p.run(ctx, "lpstat", "-e")
	if err != nil {
		return nil, false
	}
	var names []string
	for _, l := range strings.Split(out, "\n") {
		n := strings.TrimSpace(l)
		low := strings.ToLower(n)
		if n != "" && !strings.Contains(low, "pdf") {
			names = append(names, n)
		}
	}
	return names, true
}

func (p *linuxPlatform) set(u unit, to core.ServiceStart) []core.Command {
	var cmds []core.Command
	masked := u.Start == core.StartDisabled
	enabled := u.Start == core.StartAuto
	switch to {
	case core.StartAuto:
		if masked {
			cmds = append(cmds, p.sys("unmask", u.Name))
		}
		cmds = append(cmds, p.sys("enable", "--now", u.Name))
	case core.StartManual:
		if masked {
			cmds = append(cmds, p.sys("unmask", u.Name))
		}
		if enabled {
			cmds = append(cmds, p.sys("disable", u.Name))
		}
	case core.StartDisabled:
		if enabled {
			cmds = append(cmds, p.sys("disable", u.Name))
		}
		cmds = append(cmds, p.sys("mask", "--now", u.Name))
	}
	return cmds
}

func (p *linuxPlatform) restore(u unit) []core.Command {
	if strings.HasPrefix(u.Raw, "masked") {
		return []core.Command{p.sys("mask", "--now", u.Name)}
	}
	cmds := []core.Command{p.sys("unmask", u.Name)}
	switch {
	case u.Start == core.StartAuto:
		cmds = append(cmds, p.sys("enable", u.Name))
	case u.Raw == "disabled":
		cmds = append(cmds, p.sys("disable", u.Name))
	}
	if u.Running {
		cmds = append(cmds, p.sys("start", u.Name))
	}
	return cmds
}

func (p *linuxPlatform) priv(prog string, args ...string) core.Command {
	if p.root {
		return core.Command{Program: prog, Args: args}
	}
	return core.Command{Program: "sudo", Args: append([]string{prog}, args...)}
}

func (p *linuxPlatform) has(prog string) bool {
	_, err := p.look(prog)
	return err == nil
}

// repairs are the Linux counterparts of StellarHub's: each one only where
// its tool is installed.
func (p *linuxPlatform) repairs() []repairDef {
	var out []repairDef
	add := func(t core.RepairTool, cmds ...core.Command) {
		out = append(out, repairDef{t, func() ([]core.Command, error) { return cmds, nil }})
	}
	if p.has("dpkg") {
		add(core.RepairTool{ID: "dpkg", Title: "Finish interrupted installs", Command: "dpkg --configure -a", Duration: "1 min", Admin: true,
			Desc: "Finishes setting up packages that an update or an install left half done.", When: "APT says “dpkg was interrupted”, or updates stop with a half-installed package."},
			p.priv("dpkg", "--configure", "-a"))
	}
	if p.has("rpm") && !p.has("dpkg") {
		add(core.RepairTool{ID: "rpmdb", Title: "Repair the package database", Command: "rpm --rebuilddb", Duration: "1 min", Admin: true,
			Desc: "Rebuilds the list of installed packages from the packages' own headers.", When: "rpm or dnf report a damaged database (“rpmdb open failed”)."},
			p.priv("rpm", "--rebuilddb"))
	}
	if p.has("resolvectl") {
		add(core.RepairTool{ID: "dns", Title: "Clear the DNS cache", Command: "resolvectl flush-caches", Duration: "5 s", Admin: true,
			Desc: "Forgets the addresses your computer remembered for websites.", When: "Only some sites fail, or a site moved and your computer still goes to the old address."},
			p.priv("resolvectl", "flush-caches"))
	}
	if p.has("systemctl") && p.has("nmcli") {
		add(core.RepairTool{ID: "net", Title: "Restart the network", Command: "systemctl restart NetworkManager", Duration: "10 s", Admin: true,
			Desc: "Starts the network service again; it reconnects by itself.", When: "There's Wi-Fi but pages don't load, or the connection is stuck.",
			Warn: "Your connection drops for a few seconds. Your network settings are kept."},
			p.sys("restart", "NetworkManager"))
	}
	return out
}

// ---- performance: power-profiles-daemon ----

var profileMode = map[string]string{"power-saver": "efficiency", "balanced": "balanced", "performance": "best"}

func (p *linuxPlatform) perf(ctx context.Context) (core.PerfState, error) {
	st := core.PerfState{Admin: p.root, Plugged: true}
	st.Plugged, st.HasBattery = linuxPower()
	if !p.has("powerprofilesctl") {
		st.Problems = append(st.Problems, "Power modes need power-profiles-daemon (powerprofilesctl), which isn't installed.")
		return st, nil
	}
	out, err := p.run(ctx, "powerprofilesctl", "get")
	if err != nil {
		st.Problems = append(st.Problems, "Power modes: power-profiles-daemon isn't running.")
		return st, nil
	}
	st.AC = profileMode[strings.TrimSpace(out)]
	return st, nil
}

func linuxPower() (plugged, battery bool) {
	plugged = true
	dirs, _ := filepath.Glob("/sys/class/power_supply/*")
	for _, d := range dirs {
		typ, _ := os.ReadFile(filepath.Join(d, "type"))
		switch strings.TrimSpace(string(typ)) {
		case "Battery":
			battery = true
		case "Mains":
			if on, err := os.ReadFile(filepath.Join(d, "online")); err == nil {
				plugged = strings.TrimSpace(string(on)) == "1"
			}
		}
	}
	return plugged, battery
}

func (p *linuxPlatform) setPerf(ctx context.Context, key, value string) error {
	if key != "ac" {
		return fmt.Errorf("%q is a Windows setting", key)
	}
	prof := ""
	for k, v := range profileMode {
		if v == value {
			prof = k
		}
	}
	if _, ok := profileMode[prof]; !ok {
		return fmt.Errorf("unknown power mode %q", value)
	}
	cmd := exec.CommandContext(ctx, "powerprofilesctl", "set", prof)
	var errb strings.Builder
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(firstLine(errb.String()))
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("powerprofilesctl: %s", msg)
	}
	return nil
}

func firstLine(s string) string {
	sc := bufio.NewScanner(strings.NewReader(s))
	for sc.Scan() {
		if l := strings.TrimSpace(sc.Text()); l != "" {
			return l
		}
	}
	return ""
}

func (*linuxPlatform) restorePoint(context.Context, string) error {
	return errors.New("restore points are a Windows feature")
}

func openPage(string) error {
	return errors.New("this opens Windows Settings, which this system doesn't have")
}
