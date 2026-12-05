//go:build !windows

package security

import (
	"bufio"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/deepakraj1207/atlas/internal/core"
)

// On Linux the auto-starts are systemd units that didn't come from a
// package (the ones in /etc or your own), cron jobs, desktop autostart
// entries that look odd, /etc/ld.so.preload and /etc/rc.local, and browser
// extensions.

func (p linuxPlatform) autostarts(ctx context.Context) ([]rawStart, bool, []string) {
	var items []rawStart
	var problems []string
	hooksOK := true
	home, _ := os.UserHomeDir()

	// systemd units enabled from /etc (an administrator added them) and the
	// user's own.
	units := []struct {
		dir, trigger string
		user         bool
	}{
		{p.path("/etc/systemd/system"), "At startup", false},
		{p.path("/etc/systemd/user"), "At sign-in (every user)", false},
	}
	if home != "" {
		units = append(units, struct {
			dir, trigger string
			user         bool
		}{filepath.Join(home, ".config/systemd/user"), "At sign-in", true})
	}
	seen := map[string]bool{}
	for _, u := range units {
		wants, _ := filepath.Glob(filepath.Join(u.dir, "*.wants", "*"))
		for _, link := range wants {
			name := filepath.Base(link)
			if !strings.HasSuffix(name, ".service") && !strings.HasSuffix(name, ".timer") || seen[u.dir+name] {
				continue
			}
			seen[u.dir+name] = true
			target, err := filepath.EvalSymlinks(link)
			if err != nil {
				target = link
			}
			// Units a package installed live in /usr/lib or /lib.
			if t := strings.TrimPrefix(target, p.root); strings.HasPrefix(t, "/usr/lib/") || strings.HasPrefix(t, "/lib/") || strings.HasPrefix(t, "usr/lib/") {
				continue
			}
			unitFile := target
			if strings.HasSuffix(name, ".timer") {
				svc := strings.TrimSuffix(target, ".timer") + ".service"
				if isFile(svc) {
					unitFile = svc
				}
			}
			exec, _ := unitExec(unitFile)
			exe, args := splitCommand(strings.TrimLeft(exec, "@-:+!"))
			it := rawStart{Autostart: core.Autostart{
				ID: "unit|" + u.dir + "|" + name, Kind: "unit", Name: strings.TrimSuffix(strings.TrimSuffix(name, ".service"), ".timer"),
				Where: target, Trigger: u.trigger, Enabled: true,
			}, exe: exe, args: args}
			if strings.HasSuffix(name, ".timer") {
				it.Trigger = "On a schedule"
			}
			if u.user {
				it.CanToggle, it.User = true, "You"
			} else {
				it.Note = "Changing it needs administrator rights: sudo systemctl disable " + name
			}
			items = append(items, finish(it))
		}
	}

	// cron.
	// /etc/crontab is the system's own file but people add lines to it;
	// files in /etc/cron.d that a package installed are the system's own.
	items = append(items, cronEntries(p.path("/etc/crontab"), true)...)
	for _, f := range globFiles(p.path("/etc/cron.d")) {
		if !p.packaged(ctx, f) {
			items = append(items, cronEntries(f, true)...)
		}
	}
	if out, err := p.run(ctx, "crontab", "-l"); err == nil {
		items = append(items, cronLines(out, "Your crontab", false)...)
	}

	// Desktop autostart entries (the Startup tab lists them; here only odd
	// ones show).
	dirs := []string{p.path("/etc/xdg/autostart")}
	if home != "" {
		dirs = append(dirs, filepath.Join(home, ".config/autostart"))
	}
	for _, d := range dirs {
		for _, f := range globFiles(d) {
			if !strings.HasSuffix(f, ".desktop") {
				continue
			}
			b, err := os.ReadFile(f)
			if err != nil {
				continue
			}
			de := parseDesktopExec(string(b))
			if de == "" {
				continue
			}
			exe, args := splitCommand(de)
			items = append(items, finish(rawStart{Autostart: core.Autostart{
				ID: "autostart|" + f, Kind: "autostart", Name: strings.TrimSuffix(filepath.Base(f), ".desktop"), Where: f,
				Trigger: "At sign-in", Enabled: true, Note: "Turn it off in Super Optimizer › Startup.",
			}, exe: exe, args: args, normal: true}))
		}
	}

	// Hooks.
	if b, err := os.ReadFile(p.path("/etc/ld.so.preload")); err == nil {
		for _, l := range strings.Split(string(b), "\n") {
			if l = strings.TrimSpace(l); l == "" || strings.HasPrefix(l, "#") {
				continue
			}
			hooksOK = false
			items = append(items, finish(rawStart{Autostart: core.Autostart{
				ID: "preload|" + l, Kind: "preload", Name: filepath.Base(l), Where: "/etc/ld.so.preload",
				Trigger: "Loads into every program", Enabled: true, Note: "Remove the line from /etc/ld.so.preload as administrator.",
			}, exe: l, basePts: 3, baseWhy: []string{"Loads into every program that starts"}}))
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		problems = append(problems, "Couldn't read /etc/ld.so.preload: "+err.Error())
	}
	if st, err := os.Stat(p.path("/etc/rc.local")); err == nil && st.Mode()&0o111 != 0 {
		for _, l := range scriptLines(p.path("/etc/rc.local")) {
			if l == "exit 0" {
				continue
			}
			hooksOK = false
			exe, args := splitCommand(l)
			items = append(items, finish(rawStart{Autostart: core.Autostart{
				ID: "rclocal|" + l, Kind: "hook", Name: "rc.local: " + filepath.Base(exe), Where: "/etc/rc.local",
				Trigger: "At startup", Enabled: true, Note: "Edit /etc/rc.local as administrator.",
			}, exe: exe, args: args, basePts: 1, baseWhy: []string{"Runs at every startup outside systemd's units"}}))
		}
	}

	items = append(items, extensions()...)
	return items, hooksOK, problems
}

// finish fills in what an entry runs and whether its file is there.
func finish(r rawStart) rawStart {
	r.exe = expand(r.exe)
	if r.exe != "" && !absPath(r.exe) {
		if s := here(r.exe); s.kind == "file" {
			r.exe = s.path
		}
	}
	r.missing = absPath(r.exe) && !isFile(r.exe)
	r.script = launch(r.exe, r.args)
	if r.Command == "" {
		r.Command = strings.TrimSpace(quoteIfSpace(r.exe) + " " + r.args)
	}
	return r
}

func globFiles(dir string) []string {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range ents {
		if !e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	return out
}

// unitExec is a unit file's first ExecStart.
func unitExec(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		l := strings.TrimSpace(sc.Text())
		if v, ok := strings.CutPrefix(l, "ExecStart="); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v), nil
		}
	}
	return "", sc.Err()
}

func parseDesktopExec(s string) string {
	in := false
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "[") {
			in = l == "[Desktop Entry]"
			continue
		}
		if v, ok := strings.CutPrefix(l, "Exec="); ok && in {
			return cleanFieldCodes(v)
		}
	}
	return ""
}

// cleanFieldCodes drops a desktop entry's %f, %U… placeholders.
func cleanFieldCodes(s string) string {
	var out []string
	for _, f := range strings.Fields(s) {
		if len(f) == 2 && f[0] == '%' {
			continue
		}
		out = append(out, f)
	}
	return strings.Join(out, " ")
}

func cronEntries(path string, system bool) []rawStart {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return cronLines(string(b), path, system)
}

// cronLines reads crontab lines; system crontabs have a user field.
func cronLines(text, where string, system bool) []rawStart {
	var out []rawStart
	for i, l := range strings.Split(text, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		f := strings.Fields(l)
		if len(f) > 0 && strings.Contains(f[0], "=") {
			continue // a variable
		}
		var sched string
		var rest []string
		switch {
		case len(f) > 0 && strings.HasPrefix(f[0], "@"):
			sched, rest = f[0], f[1:]
		case len(f) >= 5:
			sched, rest = strings.Join(f[:5], " "), f[5:]
		default:
			continue
		}
		user := ""
		if system && len(rest) > 0 {
			user, rest = rest[0], rest[1:]
		}
		if len(rest) == 0 {
			continue
		}
		cmd := strings.Join(rest, " ")
		// run-parts of the cron.daily… folders is the system's own.
		if strings.Contains(cmd, "run-parts") {
			continue
		}
		trigger := "On a schedule (" + sched + ")"
		if sched == "@reboot" {
			trigger = "At startup"
		}
		exe, args := splitCommand(cmd)
		name := filepath.Base(exe)
		switch {
		case strings.HasPrefix(where, "/") && filepath.Dir(where) != "/etc":
			name = filepath.Base(where) // a file in /etc/cron.d
		case shellWords[name]:
			name = "cron job"
		}
		r := rawStart{Autostart: core.Autostart{
			ID: "cron|" + where + "|" + strconv.Itoa(i), Kind: "cron", Name: name, Where: where, Trigger: trigger,
			User: user, Enabled: true, Note: "Edit the crontab to change it (crontab -e, or as administrator for system ones).",
		}, exe: exe, args: args}
		// A cron line is run by the shell; one that fetches something from
		// the internet runs it through the shell.
		if strings.Contains(cmd, "http://") || strings.Contains(cmd, "https://") || strings.Contains(cmd, "ftp://") {
			r.script = &scriptInfo{kind: "remote", app: "the shell"}
		}
		out = append(out, finishCron(r))
	}
	return out
}

// shellWords are shell commands that say nothing about what a line runs.
var shellWords = map[string]bool{"test": true, "[": true, "cd": true, "if": true, "sh": true, "bash": true, "true": true, "nice": true, "ionice": true}

// packaged reports whether a package installed the file (dpkg or rpm).
func (p linuxPlatform) packaged(ctx context.Context, path string) bool {
	if _, err := p.run(ctx, "dpkg-query", "-S", path); err == nil {
		return true
	}
	_, err := p.run(ctx, "rpm", "-qf", path)
	return err == nil
}

func finishCron(r rawStart) rawStart {
	s := r.script
	r = finish(r)
	if s != nil {
		r.script = s
	}
	return r
}

func scriptLines(path string) []string {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var out []string
	for _, l := range strings.Split(string(b), "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			out = append(out, l)
		}
	}
	return out
}

func (p linuxPlatform) setAutostart(ctx context.Context, a core.Autostart, on bool) error {
	if a.Kind != "unit" {
		return errors.New("ATLAS only turns your own systemd units on and off")
	}
	_, unit, _ := strings.Cut(strings.TrimPrefix(a.ID, "unit|"), "|")
	verb := map[bool]string{true: "enable", false: "disable"}[on]
	_, err := p.run(ctx, "systemctl", "--user", verb, unit)
	return err
}
