//go:build !windows

package security

import (
	"bufio"
	"context"
	"encoding/hex"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/deepakraj1207/atlas/internal/core"
)

// linuxPlatform reads files under root ("/" normally; a test folder in
// tests) and runs gsettings for the desktop settings.
type linuxPlatform struct {
	root string
	// run runs a command and returns its output; tests replace it.
	run func(ctx context.Context, name string, args ...string) (string, error)
}

func newPlatform() platform { return linuxPlatform{root: "/", run: runCmd} }

func runCmd(ctx context.Context, name string, args ...string) (string, error) {
	if _, err := exec.LookPath(name); err != nil {
		return "", errNotInstalled
	}
	out, err := exec.CommandContext(ctx, name, args...).Output()
	return string(out), err
}

var errNotInstalled = errors.New("not installed")

func (p linuxPlatform) path(s string) string { return filepath.Join(p.root, s) }

func (p linuxPlatform) read(s string) string {
	b, _ := os.ReadFile(p.path(s))
	return string(b)
}

func (p linuxPlatform) exists(s string) bool {
	_, err := os.Stat(p.path(s))
	return err == nil
}

func (p linuxPlatform) facts(ctx context.Context) (facts, []string) {
	f := facts{bitlocker: bitlockerUnknown}

	// Firewall: ufw keeps its on/off state in a file anyone can read;
	// firewalld and nftables are checked through systemd.
	switch {
	case p.exists("etc/ufw/ufw.conf"):
		f.firewallName = "ufw"
		f.firewallOn = ptr(confValue(p.read("etc/ufw/ufw.conf"), "ENABLED") == "yes")
	case p.exists("usr/lib/systemd/system/firewalld.service") || p.exists("lib/systemd/system/firewalld.service"):
		f.firewallName = "firewalld"
		f.firewallOn = ptr(p.active(ctx, "firewalld"))
	default:
		f.firewallOn = ptr(false)
	}

	// Encryption: is "/" on a dm-crypt device?
	if out, err := p.run(ctx, "lsblk", "-rno", "TYPE,MOUNTPOINT", "-s", rootSource(p.read("proc/self/mounts"))); err == nil {
		f.rootEncrypted = ptr(strings.Contains(out, "crypt"))
	}

	// Secure Boot: the EFI variable's fifth byte is 1 when on.
	if p.exists("sys/firmware/efi") {
		f.uefi = ptr(true)
		if m, _ := filepath.Glob(p.path("sys/firmware/efi/efivars/SecureBoot-*")); len(m) > 0 {
			if b, err := os.ReadFile(m[0]); err == nil && len(b) >= 5 {
				f.secureBoot = ptr(b[4] == 1)
			}
		}
	} else if p.exists("sys/firmware") {
		f.uefi = ptr(false)
	}

	// Automatic updates.
	switch {
	case p.exists("etc/apt/apt.conf.d/20auto-upgrades"):
		on := strings.Contains(strings.ReplaceAll(p.read("etc/apt/apt.conf.d/20auto-upgrades"), " ", ""), `Unattended-Upgrade"1"`)
		f.autoUpdates, f.autoHow = ptr(on), "unattended-upgrades"
		if !on {
			f.autoHow = "Turn them on with: sudo dpkg-reconfigure unattended-upgrades"
		}
	case p.exists("etc/dnf/automatic.conf"):
		on := p.active(ctx, "dnf-automatic.timer") || p.active(ctx, "dnf-automatic-install.timer")
		f.autoUpdates, f.autoHow = ptr(on), "dnf-automatic"
		if !on {
			f.autoHow = "Turn them on with: sudo systemctl enable --now dnf-automatic-install.timer"
		}
	case p.exists("usr/bin/apt-get"):
		f.autoUpdates, f.autoHow = ptr(false), "Install them with: sudo apt install unattended-upgrades"
	}
	f.rebootNeeded = p.exists("var/run/reboot-required") || p.exists("run/reboot-required")

	// SSH server.
	if p.active(ctx, "ssh") || p.active(ctx, "sshd") {
		f.sshRunning = true
		conf := p.read("etc/ssh/sshd_config")
		if m, _ := filepath.Glob(p.path("etc/ssh/sshd_config.d/*.conf")); len(m) > 0 {
			for _, x := range m {
				b, _ := os.ReadFile(x)
				conf = string(b) + "\n" + conf // included files come first and win
			}
		}
		f.sshPassword = sshOption(conf, "passwordauthentication", "yes") == "yes"
		root := sshOption(conf, "permitrootlogin", "prohibit-password")
		f.sshRoot = root == "yes"
	}
	return f, nil
}

func (p linuxPlatform) active(ctx context.Context, unit string) bool {
	out, err := p.run(ctx, "systemctl", "is-active", unit)
	return err == nil && strings.TrimSpace(out) == "active"
}

// confValue reads KEY=value (with optional quotes) from a shell-style file.
func confValue(s, key string) string {
	for _, line := range strings.Split(s, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if ok && strings.TrimSpace(k) == key {
			return strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	return ""
}

// sshOption is sshd's first setting of a keyword, as sshd itself reads it.
func sshOption(conf, key, def string) string {
	for _, line := range strings.Split(conf, "\n") {
		f := strings.Fields(line)
		if len(f) >= 2 && !strings.HasPrefix(f[0], "#") {
			if strings.EqualFold(f[0], "Match") {
				break
			}
			if strings.EqualFold(f[0], key) {
				return strings.ToLower(f[1])
			}
		}
	}
	return def
}

// rootSource is the device mounted at "/".
func rootSource(mounts string) string {
	for _, line := range strings.Split(mounts, "\n") {
		f := strings.Fields(line)
		if len(f) >= 2 && f[1] == "/" && strings.HasPrefix(f[0], "/dev/") {
			return f[0]
		}
	}
	return "/"
}

// uses lists programs that have the camera or microphone open right now.
// Linux doesn't keep a history.
func (p linuxPlatform) uses(ctx context.Context) []core.CapabilityUse {
	var out []core.CapabilityUse
	seen := map[string]bool{}
	dirs, _ := os.ReadDir(p.path("proc"))
	for _, d := range dirs {
		if _, err := strconv.Atoi(d.Name()); err != nil {
			continue
		}
		fds, err := os.ReadDir(p.path("proc/" + d.Name() + "/fd"))
		if err != nil {
			continue
		}
		for _, fd := range fds {
			t, err := os.Readlink(p.path("proc/" + d.Name() + "/fd/" + fd.Name()))
			if err != nil {
				continue
			}
			kind := ""
			switch {
			case strings.HasPrefix(t, "/dev/video"):
				kind = "camera"
			case strings.HasPrefix(t, "/dev/snd/pcm") && strings.HasSuffix(t, "c"):
				kind = "microphone"
			}
			if kind == "" {
				continue
			}
			name := strings.TrimSpace(p.read("proc/" + d.Name() + "/comm"))
			if seen[name+kind] {
				continue
			}
			seen[name+kind] = true
			out = append(out, core.CapabilityUse{App: name, Capability: kind, InUse: true})
		}
	}
	return out
}

func (p linuxPlatform) listeners(ctx context.Context) ([]core.Listener, string) {
	var ls []core.Listener
	inodes := map[string]int{}
	found := false
	for _, f := range []string{"proc/net/tcp", "proc/net/tcp6"} {
		b, err := os.ReadFile(p.path(f))
		if err != nil {
			continue
		}
		found = true
		for _, l := range parseProcNet(string(b)) {
			inodes[l.inode] = len(ls)
			ls = append(ls, l.Listener)
		}
	}
	if !found {
		return nil, "the network tables aren't readable"
	}
	// Match sockets to programs. Only your own programs' sockets can be
	// seen without administrator rights; the rest stay unnamed.
	dirs, _ := os.ReadDir(p.path("proc"))
	for _, d := range dirs {
		pid, err := strconv.Atoi(d.Name())
		if err != nil {
			continue
		}
		fds, err := os.ReadDir(p.path("proc/" + d.Name() + "/fd"))
		if err != nil {
			continue
		}
		for _, fd := range fds {
			t, err := os.Readlink(p.path("proc/" + d.Name() + "/fd/" + fd.Name()))
			if err != nil || !strings.HasPrefix(t, "socket:[") {
				continue
			}
			if i, ok := inodes[strings.TrimSuffix(strings.TrimPrefix(t, "socket:["), "]")]; ok {
				ls[i].PID = pid
				ls[i].Process = strings.TrimSpace(p.read("proc/" + d.Name() + "/comm"))
			}
		}
	}
	return ls, ""
}

type procListener struct {
	core.Listener
	inode string
}

// parseProcNet reads /proc/net/tcp or tcp6 and returns listening sockets.
func parseProcNet(s string) []procListener {
	var out []procListener
	seen := map[string]bool{}
	sc := bufio.NewScanner(strings.NewReader(s))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 10 || f[3] != "0A" { // 0A = LISTEN
			continue
		}
		host, port, ok := strings.Cut(f[1], ":")
		if !ok {
			continue
		}
		pn, err := strconv.ParseUint(port, 16, 16)
		if err != nil {
			continue
		}
		ip := hexIP(host)
		if ip == nil {
			continue
		}
		addr := ip.String()
		if seen[addr+port] {
			continue
		}
		seen[addr+port] = true
		out = append(out, procListener{Listener: core.Listener{Proto: "TCP", Address: addr, Port: int(pn), Public: !ip.IsLoopback()}, inode: f[9]})
	}
	return out
}

// hexIP decodes the kernel's address: 4-byte words in host (little-endian)
// order.
func hexIP(h string) net.IP {
	b, err := hex.DecodeString(h)
	if err != nil || (len(b) != 4 && len(b) != 16) {
		return nil
	}
	for i := 0; i < len(b); i += 4 {
		b[i], b[i+1], b[i+2], b[i+3] = b[i+3], b[i+2], b[i+1], b[i]
	}
	return net.IP(b)
}

// --- GNOME settings -----------------------------------------------------------

func (p linuxPlatform) tweakDefs() []tweakDef { return gnomeTweaks }

func (p linuxPlatform) gget(d tweakDef) (string, error) {
	out, err := p.run(context.Background(), "gsettings", "get", d.Schema, d.Key)
	return strings.TrimSpace(out), err
}

func (p linuxPlatform) readTweak(d tweakDef) (bool, bool, string) {
	v, err := p.gget(d)
	if err != nil {
		if errors.Is(err, errNotInstalled) {
			return false, false, "This needs the GNOME desktop."
		}
		return false, false, "This desktop doesn't have this setting."
	}
	return v == d.Value, true, ""
}

func (p linuxPlatform) saveTweak(d tweakDef) ([]savedValue, error) {
	v, err := p.gget(d)
	if err != nil {
		return nil, err
	}
	return []savedValue{{Where: d.Schema + " " + d.Key, Existed: true, Value: v}}, nil
}

func (p linuxPlatform) setTweak(d tweakDef, apply bool, saved []savedValue, hadSaved bool) error {
	var err error
	switch {
	case apply:
		_, err = p.run(context.Background(), "gsettings", "set", d.Schema, d.Key, d.Value)
	case hadSaved && len(saved) == 1:
		_, err = p.run(context.Background(), "gsettings", "set", d.Schema, d.Key, saved[0].Value)
	default:
		_, err = p.run(context.Background(), "gsettings", "reset", d.Schema, d.Key)
	}
	return err
}

func (p linuxPlatform) bloat(context.Context) ([]core.BloatApp, error) { return nil, errUnsupported }

func (p linuxPlatform) removeApp(context.Context, core.BloatApp) error { return errUnsupported }
