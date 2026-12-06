//go:build !windows

package autopilot

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// linuxProbe reads the desktop session through the tools desktops ship:
// loginctl (systemd-logind), nmcli/busctl (NetworkManager), pactl
// (PulseAudio/PipeWire), notify-send and gsettings. What a system lacks is
// reported as unknown.
type linuxProbe struct {
	proc string
}

func newProbe() probe { return linuxProbe{proc: "/proc"} }

func hide(*exec.Cmd) {}

func has(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

// idle: logind's IdleSinceHint, which GNOME and KDE keep up to date.
func (linuxProbe) idle() (time.Duration, bool) {
	out, err := runOut(context.Background(), "loginctl", "show-session", session(), "-p", "IdleHint", "-p", "IdleSinceHint")
	if err != nil {
		return 0, false
	}
	v := props(out)
	if v["IdleHint"] != "yes" {
		return 0, v["IdleHint"] == "no"
	}
	us, err := strconv.ParseInt(v["IdleSinceHint"], 10, 64)
	if err != nil || us == 0 {
		return 0, false
	}
	return time.Since(time.UnixMicro(us)), true
}

func session() string {
	if s := os.Getenv("XDG_SESSION_ID"); s != "" {
		return s
	}
	return "auto"
}

func props(out string) map[string]string {
	m := map[string]string{}
	for _, l := range strings.Split(out, "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(l), "="); ok {
			m[k] = v
		}
	}
	return m
}

func (linuxProbe) locked(ctx context.Context) (bool, bool) {
	out, err := runOut(ctx, "loginctl", "show-session", session(), "-p", "LockedHint")
	if err != nil {
		return false, false
	}
	v := props(out)["LockedHint"]
	return v == "yes", v != ""
}

func (linuxProbe) fullscreen() int { return -1 }

func (linuxProbe) wifi(ctx context.Context) (string, bool) {
	if has("nmcli") {
		out, err := runOut(ctx, "nmcli", "-t", "-f", "active,ssid", "dev", "wifi")
		if err == nil {
			for _, l := range strings.Split(out, "\n") {
				if s, ok := strings.CutPrefix(l, "yes:"); ok {
					return strings.ReplaceAll(s, `\:`, ":"), true
				}
			}
			return "", true
		}
	}
	if has("iwgetid") {
		out, err := runOut(ctx, "iwgetid", "-r")
		return strings.TrimSpace(out), err == nil || strings.TrimSpace(out) == ""
	}
	return "", false
}

// metered: NetworkManager's Metered property (1 yes, 2 no, 3 guessed yes,
// 4 guessed no).
func (linuxProbe) metered(ctx context.Context) (bool, bool) {
	out, err := runOut(ctx, "busctl", "get-property", "org.freedesktop.NetworkManager", "/org/freedesktop/NetworkManager",
		"org.freedesktop.NetworkManager", "Metered")
	if err != nil {
		return false, false
	}
	switch strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(out), "u")) {
	case "1", "3":
		return true, true
	case "2", "4":
		return false, true
	}
	return false, false
}

// inCall: something is recording from a microphone.
func (linuxProbe) inCall(ctx context.Context) (bool, bool) {
	if !has("pactl") {
		return false, false
	}
	out, err := runOut(ctx, "pactl", "list", "short", "source-outputs")
	if err != nil {
		return false, false
	}
	return strings.TrimSpace(out) != "", true
}

// loginTime: when your systemd user manager started, which is when you
// signed in.
func (p linuxProbe) loginTime() (time.Time, bool) {
	boot, ok := bootTime(p.proc)
	if !ok {
		return time.Time{}, false
	}
	uid := strconv.Itoa(os.Getuid())
	ents, _ := os.ReadDir(p.proc)
	var best time.Time
	for _, e := range ents {
		if _, err := strconv.Atoi(e.Name()); err != nil {
			continue
		}
		dir := filepath.Join(p.proc, e.Name())
		comm, _ := os.ReadFile(filepath.Join(dir, "comm"))
		if strings.TrimSpace(string(comm)) != "systemd" || !ownedBy(dir, uid) {
			continue
		}
		if t, ok := procStart(dir, boot); ok && (best.IsZero() || t.Before(best)) {
			best = t
		}
	}
	return best, !best.IsZero()
}

func ownedBy(dir, uid string) bool {
	b, err := os.ReadFile(filepath.Join(dir, "status"))
	if err != nil {
		return false
	}
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		if f := strings.Fields(sc.Text()); len(f) > 1 && f[0] == "Uid:" {
			return f[1] == uid
		}
	}
	return false
}

func bootTime(proc string) (time.Time, bool) {
	b, err := os.ReadFile(filepath.Join(proc, "stat"))
	if err != nil {
		return time.Time{}, false
	}
	for _, l := range strings.Split(string(b), "\n") {
		if s, ok := strings.CutPrefix(l, "btime "); ok {
			n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
			return time.Unix(n, 0), err == nil
		}
	}
	return time.Time{}, false
}

// procStart reads field 22 of /proc/<pid>/stat (clock ticks after boot;
// Linux uses 100 per second on every common build).
func procStart(dir string, boot time.Time) (time.Time, bool) {
	b, err := os.ReadFile(filepath.Join(dir, "stat"))
	if err != nil {
		return time.Time{}, false
	}
	s := string(b)
	i := strings.LastIndexByte(s, ')')
	if i < 0 {
		return time.Time{}, false
	}
	f := strings.Fields(s[i+1:])
	if len(f) < 20 {
		return time.Time{}, false
	}
	ticks, err := strconv.ParseInt(f[19], 10, 64)
	if err != nil {
		return time.Time{}, false
	}
	return boot.Add(time.Duration(ticks) * 10 * time.Millisecond), true
}

func (linuxProbe) batterySaver() bool {
	out, err := runOut(context.Background(), "powerprofilesctl", "get")
	return err == nil && strings.TrimSpace(out) == "power-saver"
}

// procs: each process's name and its program's file name (comm is cut at
// 15 characters).
func (p linuxProbe) procs() map[string]bool {
	out := map[string]bool{}
	ents, _ := os.ReadDir(p.proc)
	for _, e := range ents {
		if _, err := strconv.Atoi(e.Name()); err != nil {
			continue
		}
		dir := filepath.Join(p.proc, e.Name())
		if b, err := os.ReadFile(filepath.Join(dir, "comm")); err == nil {
			out[strings.ToLower(strings.TrimSpace(string(b)))] = true
		}
		if b, err := os.ReadFile(filepath.Join(dir, "cmdline")); err == nil && len(b) > 0 {
			arg0, _, _ := bytes.Cut(b, []byte{0})
			out[strings.ToLower(filepath.Base(string(arg0)))] = true
		}
	}
	return out
}

func (linuxProbe) notify(ctx context.Context, title, body string, _ bool) error {
	if !has("notify-send") {
		return errors.New("notify-send isn't installed")
	}
	_, err := runOut(ctx, "notify-send", "--app-name=ATLAS", "--", title, body)
	return err
}

const gnomeNotif = "org.gnome.desktop.notifications"

func (linuxProbe) notifications() (string, error) {
	out, err := runOut(context.Background(), "gsettings", "get", gnomeNotif, "show-banners")
	if err != nil {
		return "", errors.New("this desktop has no notification setting ATLAS can change")
	}
	if strings.TrimSpace(out) == "false" {
		return "0", nil
	}
	return "1", nil
}

func (linuxProbe) setNotifications(v string) error {
	var err error
	switch v {
	case "":
		_, err = runOut(context.Background(), "gsettings", "reset", gnomeNotif, "show-banners")
	case "0":
		_, err = runOut(context.Background(), "gsettings", "set", gnomeNotif, "show-banners", "false")
	default:
		_, err = runOut(context.Background(), "gsettings", "set", gnomeNotif, "show-banners", "true")
	}
	return err
}

func (linuxProbe) sleep() error {
	_, err := runOut(context.Background(), "systemctl", "suspend")
	return err
}

// powerOff: the engine has already counted down.
func (linuxProbe) powerOff(ctx context.Context, restart bool, _ int, _ string) error {
	what := "poweroff"
	if restart {
		what = "reboot"
	}
	_, err := runOut(ctx, "systemctl", what)
	return err
}

func (linuxProbe) open(path string) error {
	cmd := exec.Command("xdg-open", path)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

func (linuxProbe) shell(ctx context.Context, c string) *exec.Cmd {
	return exec.CommandContext(ctx, "/bin/sh", "-c", c)
}

func (linuxProbe) downloads() string {
	if out, err := runOut(context.Background(), "xdg-user-dir", "DOWNLOAD"); err == nil && strings.TrimSpace(out) != "" {
		return strings.TrimSpace(out)
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Downloads")
}

const unitName = "atlas-routines.service"

func unitPath() string {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "systemd", "user", unitName)
}

func (linuxProbe) startup() (bool, error) {
	if !has("systemctl") {
		return false, errors.New("this system has no systemd, so ATLAS can't start with it")
	}
	out, _ := runOut(context.Background(), "systemctl", "--user", "is-enabled", unitName)
	return strings.TrimSpace(out) == "enabled", nil
}

func (linuxProbe) setStartup(ctx context.Context, on bool, exe string) error {
	if !has("systemctl") {
		return errors.New("this system has no systemd, so ATLAS can't start with it")
	}
	if !on {
		_, _ = runOut(ctx, "systemctl", "--user", "disable", unitName)
		if err := os.Remove(unitPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		_, _ = runOut(ctx, "systemctl", "--user", "daemon-reload")
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(unitPath()), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(unitPath(), []byte(serviceUnit(exe)), 0o600); err != nil {
		return err
	}
	if _, err := runOut(ctx, "systemctl", "--user", "daemon-reload"); err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "systemctl", "--user", "enable", unitName)
	if out, err := cmd.CombinedOutput(); err != nil {
		return errors.New(strings.TrimSpace(string(out)))
	}
	return nil
}

func (linuxProbe) unavailable() map[string]string {
	return map[string]string{
		"t:shutdown":  "Linux doesn’t give programs a moment to run things when it shuts down.",
		"c:noFull":    "Linux desktops don’t tell other programs when something is in full screen.",
		"a:defender":  "Microsoft Defender is part of Windows.",
		"a:winUpd":    "Windows Update is part of Windows. Your system’s updates are in “Update apps”.",
		"a:store":     "The Microsoft Store is part of Windows.",
		"a:restore":   "Restore points are part of Windows.",
		"a:sfc":       "SFC and DISM are part of Windows.",
		"a:explorer":  "File Explorer is part of Windows.",
		"a:game":      "Game Mode is part of Windows.",
		"a:drvBackup": "Linux keeps drivers in the kernel, so there is nothing to back up.",
	}
}

func startBackground(exe string) error {
	cmd := exec.Command(exe, "-autopilot")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

func pidAlive(pid int) bool {
	return syscall.Kill(pid, 0) == nil
}
