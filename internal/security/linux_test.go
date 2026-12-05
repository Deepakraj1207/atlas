//go:build !windows

package security

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, root, name, body string) {
	t.Helper()
	p := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestParseProcNet(t *testing.T) {
	tcp := `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 00000000:0016 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 12345 1 0000000000000000 100 0 0 10 0
   1: 0100007F:0277 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 12346 1 0000000000000000 100 0 0 10 0
   2: 0501A8C0:D3A2 0101A8C0:01BB 01 00000000:00000000 00:00000000 00000000  1000        0 12347 1 0000000000000000 100 0 0 10 0
`
	tcp6 := `  sl  local_address                         remote_address                        st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 00000000000000000000000000000000:0016 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 22222 1 0000000000000000 100 0 0 10 0
   1: 00000000000000000000000001000000:2CAA 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 22223 1 0000000000000000 100 0 0 10 0
`
	ls := parseProcNet(tcp)
	if len(ls) != 2 || ls[0].Port != 22 || ls[0].Address != "0.0.0.0" || !ls[0].Public || ls[0].inode != "12345" {
		t.Fatalf("v4 = %+v", ls)
	}
	if ls[1].Address != "127.0.0.1" || ls[1].Port != 631 || ls[1].Public {
		t.Errorf("loopback = %+v", ls[1])
	}
	ls = parseProcNet(tcp6)
	if len(ls) != 2 || ls[0].Address != "::" || !ls[0].Public || ls[1].Address != "::1" || ls[1].Port != 11434 || ls[1].Public {
		t.Fatalf("v6 = %+v", ls)
	}
}

func fakeRun(outs map[string]string) func(context.Context, string, ...string) (string, error) {
	return func(_ context.Context, name string, args ...string) (string, error) {
		k := name + " " + strings.Join(args, " ")
		if o, ok := outs[k]; ok {
			return o, nil
		}
		return "", errNotInstalled
	}
}

func TestLinuxFacts(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "etc/ufw/ufw.conf", "# comment\nENABLED=yes\nLOGLEVEL=low\n")
	writeFile(t, root, "proc/self/mounts", "/dev/mapper/vg-root / ext4 rw 0 0\n")
	writeFile(t, root, "sys/firmware/efi/efivars/SecureBoot-8be4df61-93ca-11d2-aa0d-00e098032b8c", "\x06\x00\x00\x00\x01")
	writeFile(t, root, "etc/apt/apt.conf.d/20auto-upgrades", "APT::Periodic::Update-Package-Lists \"1\";\nAPT::Periodic::Unattended-Upgrade \"1\";\n")
	writeFile(t, root, "run/reboot-required", "")
	writeFile(t, root, "etc/ssh/sshd_config", "#PermitRootLogin yes\nPasswordAuthentication yes\nMatch User x\nPermitRootLogin yes\n")
	writeFile(t, root, "etc/ssh/sshd_config.d/50-cloud.conf", "PasswordAuthentication no\n")
	p := linuxPlatform{root: root, run: fakeRun(map[string]string{
		"lsblk -rno TYPE,MOUNTPOINT -s /dev/mapper/vg-root": "lvm /\ncrypt \npart \ndisk \n",
		"systemctl is-active ssh":                           "active\n",
	})}
	f, _ := p.facts(context.Background())
	if f.firewallName != "ufw" || f.firewallOn == nil || !*f.firewallOn {
		t.Errorf("firewall %q %v", f.firewallName, f.firewallOn)
	}
	if f.rootEncrypted == nil || !*f.rootEncrypted {
		t.Error("encryption not found")
	}
	if f.secureBoot == nil || !*f.secureBoot || f.uefi == nil || !*f.uefi {
		t.Error("secure boot")
	}
	if f.autoUpdates == nil || !*f.autoUpdates || !f.rebootNeeded {
		t.Error("updates")
	}
	if !f.sshRunning || f.sshPassword || f.sshRoot {
		t.Errorf("ssh running %v password %v root %v", f.sshRunning, f.sshPassword, f.sshRoot)
	}
}

func TestGnomeTweaks(t *testing.T) {
	vals := map[string]string{"org.gnome.desktop.privacy remember-recent-files": "true"}
	var calls []string
	p := linuxPlatform{root: t.TempDir(), run: func(_ context.Context, name string, args ...string) (string, error) {
		calls = append(calls, strings.Join(args, " "))
		if name != "gsettings" {
			return "", errNotInstalled
		}
		k := args[1] + " " + args[2]
		switch args[0] {
		case "get":
			if v, ok := vals[k]; ok {
				return v + "\n", nil
			}
			return "", os.ErrNotExist
		case "set":
			vals[k] = args[3]
		case "reset":
			delete(vals, k)
		}
		return "", nil
	}}
	s := newService(p, t.TempDir(), nil, nil)
	r, _ := s.Check(context.Background())
	var recent, loc = r.Tweaks[0], r.Tweaks[2]
	if recent.ID != "recent" || recent.Applied || !recent.CanChange || loc.CanChange || loc.Note == "" {
		t.Fatalf("tweaks = %+v", r.Tweaks)
	}
	if _, err := s.SetTweak(context.Background(), recent, true); err != nil {
		t.Fatal(err)
	}
	if vals["org.gnome.desktop.privacy remember-recent-files"] != "false" {
		t.Fatal("not applied")
	}
	if _, err := s.SetTweak(context.Background(), recent, false); err != nil {
		t.Fatal(err)
	}
	if vals["org.gnome.desktop.privacy remember-recent-files"] != "true" {
		t.Fatalf("not restored: %v (calls %v)", vals, calls)
	}
}

func TestLinuxDebloatUnsupported(t *testing.T) {
	s := newService(linuxPlatform{root: t.TempDir(), run: fakeRun(nil)}, "", nil, nil)
	r, err := s.Debloat(context.Background())
	if err != nil || r.Supported || len(r.Tweaks) != 0 {
		t.Errorf("debloat = %+v, %v", r, err)
	}
}
