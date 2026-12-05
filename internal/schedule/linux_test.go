//go:build !windows

package schedule

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSystemdUnits(t *testing.T) {
	dir := t.TempDir()
	var calls []string
	p := linuxPlatform{dir: dir, run: func(_ context.Context, args ...string) (string, error) {
		calls = append(calls, strings.Join(args, " "))
		if args[0] == "show" {
			return "NextElapseUSecRealtime=Sun 2026-12-06 00:23:11 UTC\nLastTriggerUSec=n/a\n", nil
		}
		return "", nil
	}}
	j, _ := JobByName("scan")
	if err := p.set(context.Background(), j, "weekly", `/home/a b/atlas`); err != nil {
		t.Fatal(err)
	}
	svc, _ := os.ReadFile(filepath.Join(dir, "atlas-scan.service"))
	tmr, _ := os.ReadFile(filepath.Join(dir, "atlas-scan.timer"))
	if !strings.Contains(string(svc), `ExecStart="/home/a b/atlas" -run scan`) || !strings.Contains(string(tmr), "OnCalendar=weekly") || !strings.Contains(string(tmr), "Persistent=true") {
		t.Errorf("service:\n%s\ntimer:\n%s", svc, tmr)
	}
	if calls[len(calls)-1] != "enable --now atlas-scan.timer" {
		t.Errorf("calls %v", calls)
	}
	m, _ := p.list(context.Background())
	if in := m["scan"]; !in.exists || in.next != "2026-12-06 00:23" || in.last != "" {
		t.Errorf("%+v", in)
	}
	if err := p.remove(context.Background(), j); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "atlas-scan.timer")); !os.IsNotExist(err) {
		t.Error("timer left behind")
	}
}
