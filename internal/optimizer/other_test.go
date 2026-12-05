//go:build !windows

package optimizer

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/deepakraj1207/atlas/internal/core"
)

func TestSystemdStates(t *testing.T) {
	out := "Id=cups.service\nLoadState=loaded\nUnitFileState=enabled\nActiveState=active\n\n" +
		"Id=kerneloops.service\nLoadState=not-found\nUnitFileState=\nActiveState=inactive\n\n" +
		"Id=geoclue.service\nLoadState=loaded\nUnitFileState=static\nActiveState=inactive\n\n" +
		"Id=avahi-daemon.service\nLoadState=masked\nUnitFileState=masked\nActiveState=inactive\n"
	got := parseShow(out)
	if len(got) != 3 {
		t.Fatalf("not-found units are left out: %+v", got)
	}
	if got["cups.service"].Start != auto || !got["cups.service"].Running {
		t.Errorf("cups: %+v", got["cups.service"])
	}
	if got["geoclue.service"].Start != manual || got["avahi-daemon.service"].Start != disabled {
		t.Errorf("static is manual, masked is disabled: %+v", got)
	}
}

func cmdline(cmds []core.Command) string {
	var s []string
	for _, c := range cmds {
		s = append(s, c.String())
	}
	return strings.Join(s, " | ")
}

func TestSystemdCommands(t *testing.T) {
	p := &linuxPlatform{look: func(string) (string, error) { return "/bin/x", nil }}
	cups := unit{Name: "cups.service", Start: auto, Running: true, Raw: "enabled"}
	if got := cmdline(p.set(cups, disabled)); got != "sudo systemctl disable cups.service | sudo systemctl mask --now cups.service" {
		t.Errorf("disable: %s", got)
	}
	if got := cmdline(p.set(cups, manual)); got != "sudo systemctl disable cups.service" {
		t.Errorf("manual: %s", got)
	}
	if got := cmdline(p.restore(cups)); got != "sudo systemctl unmask cups.service | sudo systemctl enable cups.service | sudo systemctl start cups.service" {
		t.Errorf("restore: %s", got)
	}
	static := unit{Name: "geoclue.service", Start: manual, Raw: "static"}
	if got := cmdline(p.restore(static)); got != "sudo systemctl unmask geoclue.service" {
		t.Errorf("restore static: %s", got)
	}
	p.root = true
	if got := cmdline(p.set(static, disabled)); got != "systemctl mask --now geoclue.service" {
		t.Errorf("as root, no sudo: %s", got)
	}
}

func TestLinuxRepairsOnlyWhereTheirToolIs(t *testing.T) {
	have := map[string]bool{"dpkg": true, "resolvectl": true}
	p := &linuxPlatform{look: func(n string) (string, error) {
		if have[n] {
			return "/usr/bin/" + n, nil
		}
		return "", errors.New("no")
	}}
	var ids []string
	for _, r := range p.repairs() {
		ids = append(ids, r.ID)
	}
	if strings.Join(ids, ",") != "dpkg,dns" {
		t.Errorf("repairs: %v", ids)
	}
	if b := p.blocked(); !strings.Contains(b, "systemd") {
		t.Errorf("no systemctl: %q", b)
	}
	have["systemctl"] = true
	p.booted = func() bool { return false }
	if b := p.blocked(); !strings.Contains(b, "isn't running systemd") {
		t.Errorf("systemctl but no systemd running: %q", b)
	}
	p.booted = func() bool { return true }
	if b := p.blocked(); b != "" {
		t.Errorf("systemd running: %q", b)
	}
}

func TestPowerProfiles(t *testing.T) {
	p := &linuxPlatform{look: func(string) (string, error) { return "/usr/bin/powerprofilesctl", nil },
		run: func(_ context.Context, _ string, args ...string) (string, error) {
			if args[0] == "get" {
				return "performance\n", nil
			}
			return "  performance:\n    Driver: amd\n\n* balanced:\n    Driver: amd\n\n  power-saver:\n", nil
		}}
	st, _ := p.perf(context.Background())
	if st.AC != "best" || st.DC != "" {
		t.Errorf("%+v", st)
	}
}
