package remover

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/deepakraj1207/atlas/internal/core"
)

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func homeSys(t *testing.T) (*Posix, string) {
	t.Helper()
	for _, k := range []string{"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME"} {
		t.Setenv(k, "")
	}
	home := t.TempDir()
	sys := NewPosix(home, []string{filepath.Join(home, ".config", "atlas")})
	sys.known["Opt"] = filepath.Join(home, "opt") // never the real /opt
	return sys, home
}

func find(items []core.Leftover, target string) *core.Leftover {
	for i := range items {
		if items[i].Target == target {
			return &items[i]
		}
	}
	return nil
}

func TestLinuxLeftovers(t *testing.T) {
	sys, home := homeSys(t)
	write(t, filepath.Join(home, ".config", "Inkscape", "prefs.xml"), "x")
	write(t, filepath.Join(home, ".cache", "inkscape", "a"), "xx")
	write(t, filepath.Join(home, ".local", "share", "inkscape", "b"), "x")
	write(t, filepath.Join(home, ".inkscape", "c"), "x")
	write(t, filepath.Join(home, ".config", "autostart", "inkscape.desktop"), "[Desktop Entry]\nExec=inkscape\n")
	write(t, filepath.Join(home, ".config", "systemd", "user", "inkscape.service"), "[Unit]\n")
	write(t, filepath.Join(home, ".local", "share", "applications", "org.inkscape.Inkscape.desktop"),
		"[Desktop Entry]\nExec=/usr/bin/inkscape %F\n")
	// Someone else's.
	write(t, filepath.Join(home, ".config", "gimp", "x"), "x")
	write(t, filepath.Join(home, ".config", "atlas", "inkscape", "x"), "x")

	p := Program{ID: "apt|inkscape", Name: "Inkscape", Source: SourcePackage, Manager: "apt", PackageID: "inkscape"}
	other := Program{ID: "apt|gimp", Name: "GIMP", Source: SourcePackage, Manager: "apt", PackageID: "gimp"}
	scan := newScanner(sys, p, []Program{p, other}, LevelModerate, nil, nil).run()

	for _, want := range []struct {
		path, group string
		selected    bool
	}{
		{filepath.Join(home, ".config", "Inkscape"), GroupFiles, true},
		{filepath.Join(home, ".cache", "inkscape"), GroupFiles, true},
		{filepath.Join(home, ".local", "share", "inkscape"), GroupFiles, true},
		{filepath.Join(home, ".inkscape"), GroupFiles, true},
		{filepath.Join(home, ".config", "autostart", "inkscape.desktop"), GroupStartup, true},
		{filepath.Join(home, ".config", "systemd", "user", "inkscape.service"), GroupServices, true},
	} {
		it := find(scan.Items, want.path)
		if it == nil {
			t.Errorf("missing %s; found %v", want.path, targets(scan.Items))
			continue
		}
		if it.Group != want.group || it.Selected != want.selected {
			t.Errorf("%s: group %q selected %v, want %q %v (score %d, %v)", want.path, it.Group, it.Selected, want.group, want.selected, it.Score, it.Reasons)
		}
	}
	for _, not := range []string{filepath.Join(home, ".config", "gimp"), filepath.Join(home, ".config", "atlas", "inkscape")} {
		if it := find(scan.Items, not); it != nil && it.Blocked == "" {
			t.Errorf("%s offered for removal: %+v", not, it)
		}
	}
	// Files inside a found folder are not listed again.
	if find(scan.Items, filepath.Join(home, ".config", "Inkscape", "prefs.xml")) != nil {
		t.Error("a file inside a found folder is listed separately")
	}
	if scan.TotalSize == 0 {
		t.Error("no size")
	}
}

func targets(items []core.Leftover) []string {
	var out []string
	for _, it := range items {
		out = append(out, it.Target)
	}
	return out
}

func TestSafeLevelHidesUnsureItems(t *testing.T) {
	sys, home := homeSys(t)
	write(t, filepath.Join(home, ".config", "inkscape", "a"), "x")
	write(t, filepath.Join(home, ".config", "systemd", "user", "inkscape-sync.service"), "x")
	p := Program{ID: "1", Name: "Inkscape", Source: SourcePackage, PackageID: "inkscape"}
	scan := newScanner(sys, p, []Program{p}, LevelSafe, nil, nil).run()
	for _, it := range scan.Items {
		if it.Score < 90 {
			t.Errorf("safe level shows %s (%d)", it.Target, it.Score)
		}
	}
}

func TestProtectedFoldersAreNeverOffered(t *testing.T) {
	sys, home := homeSys(t)
	// A program "installed" in the home folder itself, or named like a
	// protected folder.
	write(t, filepath.Join(home, ".config", "x"), "x")
	write(t, filepath.Join(home, "Documents", "Reaper", "song.rpp"), "x")
	p := Program{ID: "1", Name: "Reaper", Location: home, Source: SourcePackage}
	scan := newScanner(sys, p, []Program{p}, LevelAdvanced, nil, nil).run()
	for _, it := range scan.Items {
		if it.Selected && (it.Target == home || strings.HasPrefix(home, it.Target)) {
			t.Errorf("home folder ticked: %+v", it)
		}
	}
	doc := find(scan.Items, filepath.Join(home, "Documents", "Reaper"))
	if doc == nil || doc.Group != GroupPersonal || doc.Selected {
		t.Errorf("documents folder: %+v", doc)
	}
}

func TestLinksAreRemovedNotFollowed(t *testing.T) {
	sys, home := homeSys(t)
	real := filepath.Join(home, "Music", "inkscape-stuff")
	write(t, filepath.Join(real, "a"), "x")
	if err := os.MkdirAll(filepath.Join(home, ".config"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, filepath.Join(home, ".config", "inkscape")); err != nil {
		t.Skip("no symlinks:", err)
	}
	p := Program{ID: "1", Name: "Inkscape", Source: SourcePackage, PackageID: "inkscape"}
	scan := newScanner(sys, p, []Program{p}, LevelModerate, nil, nil).run()
	it := find(scan.Items, filepath.Join(home, ".config", "inkscape"))
	if it == nil {
		t.Fatalf("link not found: %v", targets(scan.Items))
	}
	if !strings.Contains(strings.Join(it.Reasons, " "), "only the link") {
		t.Errorf("reasons %v", it.Reasons)
	}
}

func TestGenericNamesScoreLow(t *testing.T) {
	sys, home := homeSys(t)
	write(t, filepath.Join(home, ".config", "player", "x"), "x")
	p := Program{ID: "1", Name: "Player", Source: SourcePackage}
	scan := newScanner(sys, p, []Program{p}, LevelModerate, nil, nil).run()
	if it := find(scan.Items, filepath.Join(home, ".config", "player")); it != nil {
		t.Errorf("generic name offered at moderate: %+v", it)
	}
}

func TestStillInstalledPartsAreNotTicked(t *testing.T) {
	sys, home := homeSys(t)
	loc := filepath.Join(home, "opt", "Inkscape")
	write(t, filepath.Join(loc, "bin"), "x")
	p := Program{ID: "1", Name: "Inkscape", Location: loc, Source: SourcePackage}
	still := true
	scan := newScanner(sys, p, []Program{p}, LevelModerate, &still, nil).run()
	it := find(scan.Items, loc)
	if it == nil || it.Selected || !strings.Contains(strings.Join(it.Reasons, " "), "still installed") {
		t.Errorf("install folder of an installed program: %+v", it)
	}
}

func TestProgress(t *testing.T) {
	sys, _ := homeSys(t)
	var labels []string
	p := Program{ID: "1", Name: "Inkscape", Source: SourcePackage}
	newScanner(sys, p, nil, LevelModerate, nil, func(_ float64, l string) { labels = append(labels, l) }).run()
	if len(labels) < 3 || labels[0] != ScanSteps[0] || labels[len(labels)-1] != "Done" {
		t.Errorf("progress %v", labels)
	}
}

func TestPackGUID(t *testing.T) {
	if got := PackGUID("{12345678-90AB-CDEF-1234-567890ABCDEF}"); got != "87654321BA09FEDC2143658709BADCFE" {
		t.Errorf("PackGUID = %s", got)
	}
	if PackGUID("nope") != "" {
		t.Error("bad code packed")
	}
}

func TestRegRefRoundTrip(t *testing.T) {
	for _, r := range []RegRef{
		{Hive: "HKLM", Path: `SOFTWARE\Acme`, View: V32},
		Val("HKCU", `Software\Microsoft\Windows\CurrentVersion\Run`, 0, "Acme|Tray"),
		Val("HKCU", `Software\A|B`, 0, ""),
	} {
		got, err := ParseRegRef(r.String())
		if err != nil || got.String() != r.String() {
			t.Errorf("%s → %+v %v", r, got, err)
		}
	}
	if d := (RegRef{Hive: "HKLM", Path: `SOFTWARE\Acme`, View: V32}).Display(); d != `HKLM\SOFTWARE\WOW6432Node\Acme` {
		t.Errorf("display %s", d)
	}
}
