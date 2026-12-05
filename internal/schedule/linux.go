//go:build !windows

package schedule

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/deepakraj1207/atlas/internal/core"
)

// linuxPlatform uses systemd user timers: they need no administrator
// rights, catch up after the computer was off (Persistent=true), and show
// up in `systemctl --user list-timers`.
type linuxPlatform struct {
	dir string // ~/.config/systemd/user
	run func(ctx context.Context, args ...string) (string, error)
}

func newPlatform() platform {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".config")
	}
	return linuxPlatform{dir: filepath.Join(dir, "systemd", "user"), run: systemctl}
}

func systemctl(ctx context.Context, args ...string) (string, error) {
	path, err := exec.LookPath("systemctl")
	if err != nil {
		return "", errors.New("systemd isn't available")
	}
	out, err := exec.CommandContext(ctx, path, append([]string{"--user"}, args...)...).CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return "", errors.New(msg)
	}
	return string(out), nil
}

func (p linuxPlatform) supported() (bool, string) {
	if _, err := p.run(context.Background(), "show-environment"); err != nil {
		return false, "This system has no systemd user session, so ATLAS can't schedule jobs here. " +
			"To run one regularly, add a line like this to crontab -e: 0 13 * * 0 atlas -run scan"
	}
	return true, ""
}

func unit(j Job) string { return "atlas-" + string(j.Job) }

func (p linuxPlatform) list(ctx context.Context) (map[core.ScheduleJob]taskInfo, error) {
	out := map[core.ScheduleJob]taskInfo{}
	for _, j := range Jobs {
		timer := filepath.Join(p.dir, unit(j)+".timer")
		if _, err := os.Stat(timer); err != nil {
			continue
		}
		in := taskInfo{exists: true, where: timer}
		if s, err := p.run(ctx, "show", unit(j)+".timer", "-p", "NextElapseUSecRealtime", "-p", "LastTriggerUSec"); err == nil {
			for _, line := range strings.Split(s, "\n") {
				k, v, _ := strings.Cut(strings.TrimSpace(line), "=")
				switch k {
				case "NextElapseUSecRealtime":
					in.next = cleanTime(v)
				case "LastTriggerUSec":
					in.last = cleanTime(v)
				}
			}
		}
		out[j.Job] = in
	}
	return out, nil
}

// cleanTime turns "Sun 2026-12-06 00:00:00 UTC" into "2026-12-06 00:00".
func cleanTime(v string) string {
	f := strings.Fields(v)
	if len(f) >= 3 && len(f[2]) >= 5 {
		return f[1] + " " + f[2][:5]
	}
	if v == "n/a" || v == "0" {
		return ""
	}
	return v
}

// quoteExec quotes a path for a systemd Exec line.
func quoteExec(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "%", "%%", "$", "$$").Replace(s) + `"`
}

func (p linuxPlatform) set(ctx context.Context, j Job, every, exe string) error {
	if err := os.MkdirAll(p.dir, 0o755); err != nil {
		return err
	}
	service := fmt.Sprintf("[Unit]\nDescription=ATLAS: %s\n\n[Service]\nType=oneshot\nExecStart=%s -run %s\nNice=10\n", j.Title, quoteExec(exe), j.Job)
	timer := fmt.Sprintf("[Unit]\nDescription=ATLAS: %s (%s)\n\n[Timer]\nOnCalendar=%s\nPersistent=true\nRandomizedDelaySec=1h\n\n[Install]\nWantedBy=timers.target\n", j.Title, every, every)
	if err := os.WriteFile(filepath.Join(p.dir, unit(j)+".service"), []byte(service), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(p.dir, unit(j)+".timer"), []byte(timer), 0o644); err != nil {
		return err
	}
	if _, err := p.run(ctx, "daemon-reload"); err != nil {
		return err
	}
	_, err := p.run(ctx, "enable", "--now", unit(j)+".timer")
	return err
}

func (p linuxPlatform) remove(ctx context.Context, j Job) error {
	_, _ = p.run(ctx, "disable", "--now", unit(j)+".timer")
	for _, ext := range []string{".timer", ".service"} {
		if err := os.Remove(filepath.Join(p.dir, unit(j)+ext)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	_, err := p.run(ctx, "daemon-reload")
	return err
}
