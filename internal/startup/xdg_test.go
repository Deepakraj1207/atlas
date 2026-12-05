//go:build !windows

package startup

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func put(t *testing.T, path, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestXDGListAndToggle(t *testing.T) {
	root := t.TempDir()
	user, sys := filepath.Join(root, "home", "autostart"), filepath.Join(root, "etc", "autostart")
	put(t, filepath.Join(sys, "updater.desktop"), "[Desktop Entry]\nName=Updater\nExec=/usr/bin/updater --bg\n")
	put(t, filepath.Join(sys, "keyring.desktop"), "[Desktop Entry]\nName=Keyring\nExec=keyring\n")
	put(t, filepath.Join(user, "keyring.desktop"), "[Desktop Entry]\nName=Keyring\nExec=keyring\nHidden=true\n")
	put(t, filepath.Join(user, "chat.desktop"), "[Desktop Entry]\nName=Chat\nExec=chat %U\nX-GNOME-Autostart-enabled=false\n")
	put(t, filepath.Join(user, "notes.txt"), "not a desktop file")

	x := &xdgSource{user: user, system: []string{sys}}
	items, problems := x.list()
	if len(problems) != 0 || len(items) != 3 {
		t.Fatalf("%+v %v", items, problems)
	}
	by := map[string]int{}
	for i, it := range items {
		by[it.Name] = i
	}
	kr, up, chat := items[by["Keyring"]], items[by["Updater"]], items[by["Chat"]]
	if kr.Enabled || kr.Path != filepath.Join(user, "keyring.desktop") || kr.Where != "Set up for everyone; changes here apply to you only" {
		t.Errorf("the user's copy hides the system item: %+v", kr)
	}
	if !up.Enabled || up.Command != "/usr/bin/updater --bg" || !up.CanToggle {
		t.Errorf("%+v", up)
	}
	if chat.Enabled || chat.Command != "chat" || chat.Where != "Your autostart folder" {
		t.Errorf("%+v", chat)
	}

	// Turning off a system item copies it into the user's folder.
	if err := x.set(up, false, time.Now()); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(sys, "updater.desktop")); string(b) != "[Desktop Entry]\nName=Updater\nExec=/usr/bin/updater --bg\n" {
		t.Errorf("the system file must not change:\n%s", b)
	}
	if b, _ := os.ReadFile(filepath.Join(user, "updater.desktop")); !parseDesktop(b).hidden {
		t.Errorf("override:\n%s", b)
	}
	// Turning a GNOME-disabled item on clears both switches.
	if err := x.set(chat, true, time.Now()); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(user, "chat.desktop")); !parseDesktop(b).enabled() {
		t.Errorf("chat:\n%s", b)
	}
	items, _ = x.list()
	for _, it := range items {
		if want := it.Name != "Keyring" && it.Name != "Updater"; it.Enabled != want {
			t.Errorf("%s enabled = %v", it.Name, it.Enabled)
		}
	}
	if err := x.set(chat, true, time.Now()); err != nil {
		t.Error("turning on twice is fine")
	}
	bad := chat
	bad.Key = "../escape.desktop"
	if err := x.set(bad, false, time.Now()); err == nil {
		t.Error("a key with a path in it must be refused")
	}
}
