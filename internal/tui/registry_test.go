package tui

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/deepakraj1207/atlas/internal/config"
	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/nav"
	"github.com/deepakraj1207/atlas/internal/tui/screens"
)

type fakeRegistry struct {
	admin  bool
	groups []core.RegGroup
	scans  int
	fixed  [][]string
	undone []string
}

func (f *fakeRegistry) Admin() bool { return f.admin }
func (f *fakeRegistry) Scan(_ context.Context, progress func(string)) ([]core.RegGroup, error) {
	f.scans++
	progress("Uninstallers")
	return f.groups, nil
}
func (f *fakeRegistry) NeedsAdmin(id string) bool { return strings.HasPrefix(id, "HKLM") }
func (f *fakeRegistry) Fix(_ context.Context, ids []string, progress func(int, int, string)) (core.RegFixResult, error) {
	f.fixed = append(f.fixed, ids)
	progress(1, len(ids), "")
	f.groups = nil
	return core.RegFixResult{Fixed: len(ids), Backup: "20261205T100000", Folder: `C:\Users\me\AppData\Local\ATLAS\optimizer\registry\20261205T100000`}, nil
}
func (f *fakeRegistry) Undo(_ context.Context, b string, progress func(int, int)) (core.RegUndoResult, error) {
	f.undone = append(f.undone, b)
	progress(0, 2)
	return core.RegUndoResult{OK: true, Restored: 2, Total: 2}, nil
}

func userEntries() []core.RegGroup {
	return []core.RegGroup{
		{Name: "Orphaned file types", Items: []core.RegEntry{
			{ID: `HKCU|Software\Classes\.mepx|0||0`, Key: `HKCU\Software\Classes\.mepx`, Why: `Says it opens with "Movavi.Project", which no longer exists.`},
			{ID: `HKCU|Software\Classes\.mvd|0||0`, Key: `HKCU\Software\Classes\.mvd`, Why: `Says it opens with "Movavi.Doc", which no longer exists.`},
		}},
		{Name: "Startup entries pointing nowhere", Items: []core.RegEntry{
			{ID: `HKCU|SOFTWARE\Microsoft\Windows\CurrentVersion\Run|0|UpdaterHelper|1`, Key: `HKCU\SOFTWARE\Microsoft\Windows\CurrentVersion\Run  →  UpdaterHelper`, Why: `Starts C:\Temp\upd.exe, which doesn't exist.`},
		}},
	}
}

func bootRegistry(t *testing.T, reg *fakeRegistry) (Model, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "c.yaml")
	opts := Options{ConfigResult: config.Load(path), Monitor: &fakeMonitor{}, Optimizer: &fakeOptimizer{},
		Junk: &fakeJunk{opts: core.JunkOptions{Days: 7}, tempRoot: t.TempDir()}, Startup: &fakeStartup{}}
	if reg != nil {
		opts.Registry = reg
	}
	m := New(opts)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 130, Height: 45})
	return drain(t, next.(Model), m.Init()), path
}

func superTabs(m Model) []string { return m.Screen(nav.SuperOptimizer).(*screens.Module).Tabs() }

func TestRegistryCleanerIsOffUntilTurnedOnInSettings(t *testing.T) {
	reg := &fakeRegistry{groups: userEntries()}
	m, path := bootRegistry(t, reg)
	if slices.Contains(superTabs(m), "Registry") {
		t.Fatal("the Registry tab shows before it is turned on")
	}
	m = toSetting(t, m, "General", "registry")
	mustShow(t, m.View(), "Registry cleaner", "Off")
	mustShow(t, m.View(), "Microsoft doesn't usually recommend registry cleaners")
	m = press(t, m, "enter")
	if !m.Config().Optimizer.RegistryCleaner || !config.Load(path).Config.Optimizer.RegistryCleaner {
		t.Fatal("the setting wasn't saved")
	}
	if want := []string{"Overview", "Cleanup", "Startup", "Services", "Registry", "Repair", "Performance", "Debloat"}; !slices.Equal(superTabs(m), want) {
		t.Fatalf("tabs %v", superTabs(m))
	}
	if reg.scans != 0 {
		t.Fatal("turning it on scanned")
	}

	// Turned off while the tab is open: the tab goes, Super Optimizer opens its first.
	m = open(t, m, nav.SuperOptimizer, "Registry")
	m = press(t, m, ",") // Settings remembers its row
	m = press(t, m, "enter")
	if slices.Contains(superTabs(m), "Registry") {
		t.Fatal("the tab stayed")
	}
	m = press(t, m, "8")
	mustShow(t, m.View(), "[Overview]")
}

func TestNoRegistrySettingWhereThereIsNoRegistry(t *testing.T) {
	m, _ := bootRegistry(t, nil)
	m = open(t, m, nav.Settings, "General")
	if strings.Contains(m.View(), "Registry cleaner") {
		t.Fatal("the setting shows without a registry")
	}
}

func turnOn(t *testing.T, m Model) Model {
	t.Helper()
	next, cmd := m.Update(screens.SetRegistryCleanerMsg{On: true})
	return drain(t, next.(Model), cmd)
}

func TestRegistryTabFixesAfterAPreviewAndRestoresTheBackup(t *testing.T) {
	reg := &fakeRegistry{groups: userEntries()}
	m, _ := bootRegistry(t, reg)
	m = turnOn(t, m)
	m = open(t, m, nav.SuperOptimizer, "Registry")
	if reg.scans != 1 {
		t.Fatalf("opening the tab scanned %d times", reg.scans)
	}
	mustShow(t, m.View(), "[Registry]", "What gets fixed here", "3 selected", "Orphaned file types", `HKCU\Software\Classes\.mepx`,
		`Says it opens with "Movavi.Project"`, "Startup entries pointing nowhere", "Broken entries · 3")

	// space unselects one; a unselects and selects its whole group
	m = press(t, m, " ")
	mustShow(t, m.View(), "2 selected")
	m = press(t, m, "a")
	mustShow(t, m.View(), "3 selected")
	m = press(t, m, "a")
	mustShow(t, m.View(), "1 selected")
	m = press(t, m, "a")

	m = press(t, m, "f")
	if !m.PreviewOpen() {
		t.Fatal("no preview")
	}
	mustShow(t, m.View(), "Fix 3 entries", `Delete HKCU\Software\Classes\.mepx`, "backup")
	m = press(t, m, "enter")
	if len(reg.fixed) != 0 {
		t.Fatal("Enter confirmed a fix that deletes registry entries")
	}
	m = press(t, m, "r")
	if len(reg.fixed) != 1 || len(reg.fixed[0]) != 3 {
		t.Fatalf("fixed %v", reg.fixed)
	}
	if !strings.Contains(m.Status().Text, "3 entries fixed. u puts them back.") {
		t.Errorf("status %q", m.Status().Text)
	}
	if reg.scans != 2 {
		t.Fatal("not checked again after the fix")
	}
	mustShow(t, m.View(), "No broken entries", "Press u to restore it")

	m = press(t, m, "u")
	mustShow(t, m.View(), "Restore the registry backup")
	m = press(t, m, "enter")
	if !slices.Equal(reg.undone, []string{"20261205T100000"}) {
		t.Fatalf("undone %v", reg.undone)
	}
	if !strings.Contains(m.Status().Text, "Registry restored from the backup") {
		t.Errorf("status %q", m.Status().Text)
	}
	if m.data.RegistryBackup != "" {
		t.Fatal("the backup is still offered after it was put back")
	}
}

func TestSystemEntriesNeedAdministratorRights(t *testing.T) {
	reg := &fakeRegistry{groups: []core.RegGroup{{Name: "Broken uninstallers", Items: []core.RegEntry{
		{ID: `HKLM|SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\x|256||0`, Key: `HKLM\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\x`, Why: "gone"}}}}}
	m, _ := bootRegistry(t, reg)
	m = turnOn(t, m)
	m = open(t, m, nav.SuperOptimizer, "Registry")
	m = press(t, m, "f")
	if m.PreviewOpen() || len(reg.fixed) != 0 {
		t.Fatal("offered to fix a system entry without administrator rights")
	}
	if !strings.Contains(m.Status().Text, "Start ATLAS as administrator") {
		t.Errorf("status %q", m.Status().Text)
	}
}

func TestOverviewShowsTheRegistryOnlyWhenOnAndNeverPlansIt(t *testing.T) {
	reg := &fakeRegistry{groups: userEntries()}
	m, _ := bootRegistry(t, reg)
	m = open(t, m, nav.SuperOptimizer, "Overview")
	m = press(t, m, "enter")
	if reg.scans != 0 || strings.Contains(m.View(), "broken entries") {
		t.Fatal("the registry was read while the cleaner is off")
	}
	m = turnOn(t, m)
	m = press(t, m, "8")
	m = press(t, m, "enter")
	if reg.scans != 1 {
		t.Fatalf("scans %d", reg.scans)
	}
	mustShow(t, m.View(), "Registry", "3 broken entries")
	m = press(t, m, "o")
	if strings.Contains(m.View(), "registry") {
		t.Fatal("the registry is in Optimize everything")
	}
}
