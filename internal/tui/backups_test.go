package tui

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/deepakraj1207/atlas/internal/config"
	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/nav"
	"github.com/deepakraj1207/atlas/internal/tui/screens"
)

type fakeBackups struct {
	mu        sync.Mutex
	st        core.BackupStatus
	own       core.OwnBackups
	created   []string
	protected []string
	deleted   []int
	shadows   []string
	binned    []string
	opened    []string
	reads     int
}

func (f *fakeBackups) Status(context.Context, func(float64, string)) core.BackupStatus {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads++
	return f.st
}

func (f *fakeBackups) CreatePoint(_ context.Context, name string, p func(float64, string)) core.RestorePointResult {
	p(.5, "Creating the restore point")
	f.mu.Lock()
	defer f.mu.Unlock()
	f.created = append(f.created, name)
	if !f.st.Admin {
		return core.RestorePointResult{Reason: "needs_admin"}
	}
	f.st.Points = append([]core.RestorePoint{{Seq: 40, Desc: name, Type: 12, At: time.Now()}}, f.st.Points...)
	return core.RestorePointResult{OK: true, Tried: true, Reason: "created"}
}

func (f *fakeBackups) Protect(_ context.Context, drive string, pct int, _ func(float64, string)) core.BackupResult {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.protected = append(f.protected, fmt.Sprintf("%s %d", drive, pct))
	on := true
	f.st.Drives[0].Enabled = &on
	return core.BackupResult{OK: true, Msg: "System Protection is on for " + drive + "."}
}

func (f *fakeBackups) DeletePoint(_ context.Context, seq int, shadow string, _ func(float64, string)) core.BackupResult {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deleted, f.shadows = append(f.deleted, seq), append(f.shadows, shadow)
	return core.BackupResult{OK: true, Msg: "Restore point deleted."}
}

func (f *fakeBackups) Own() core.OwnBackups { return f.own }

func (f *fakeBackups) DeleteOwn(_ context.Context, ids []string, _ func(float64, string)) ([]string, []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.binned = append(f.binned, ids...)
	return ids, nil
}

func (f *fakeBackups) OpenPath(p string) error { f.opened = append(f.opened, p); return nil }

func onDrive(on bool) core.ProtectedDrive {
	return core.ProtectedDrive{Drive: "C:", System: true, Total: 1000 << 30, Enabled: &on, Used: 3 << 30, Max: 50 << 30, MaxPct: 5}
}

func sampleBackups() *fakeBackups {
	now := time.Now()
	return &fakeBackups{
		st: core.BackupStatus{Supported: true, Admin: true, SystemDrive: "C:", Services: map[string]string{"VSS": "manual"},
			Drives: []core.ProtectedDrive{onDrive(true)},
			Points: []core.RestorePoint{{Seq: 31, Desc: "ATLAS: before installing drivers", Type: 10, At: now.Add(-5 * time.Hour), Shadow: "aaaa"}, {Seq: 30, Desc: "Windows Update", Type: 7, At: now.Add(-50 * time.Hour)}}},
		own: core.OwnBackups{
			Optimizer: []core.OwnBackup{
				{ID: "opt-services|1", Kind: core.OwnOptServices, BID: "1", Path: "/d/optimizer/services/1.json", At: now.Add(-24 * time.Hour), Size: 109, Count: 3, Sample: []string{"DiagTrack", "RetailDemo", "WerSvc"}},
				{ID: "opt-registry|2", Kind: core.OwnOptRegistry, BID: "2", Path: "/d/optimizer/registry/2", At: now.Add(-44 * 24 * time.Hour), Size: 2210, Count: 5},
			},
			Drivers:    []core.OwnBackup{{ID: "driver|/d/drv", Kind: core.OwnDriver, Path: "/d/drv", At: now.Add(-70 * 24 * time.Hour), Size: 1700 << 20, Count: 81}},
			Quarantine: []core.OwnBackup{{ID: "quarantine|s1", Kind: core.OwnQuarantine, BID: "s1", Program: "Adobe Acrobat Reader", At: now.Add(-6 * 24 * time.Hour), Size: 412 << 20, Count: 37, Restorable: true}},
		},
	}
}

func bootBackups(t *testing.T, bk core.BackupsService) Model {
	t.Helper()
	opts := Options{ConfigResult: config.Load(filepath.Join(t.TempDir(), "c.yaml")), Version: "test"}
	if bk != nil {
		opts.Backups = bk
	}
	m := New(opts)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 60})
	return drain(t, next.(Model), m.Init())
}

func TestBackupsTabOnlyWithAService(t *testing.T) {
	m := bootBackups(t, nil)
	if tabs := strings.Join(m.Screen(nav.Settings).(*screens.Module).Tabs(), " "); strings.Contains(tabs, "Backups") {
		t.Fatalf("tabs without a service: %s", tabs)
	}
	m = bootBackups(t, sampleBackups())
	if tabs := strings.Join(m.Screen(nav.Settings).(*screens.Module).Tabs(), " "); !strings.Contains(tabs, "Data Backups Shortcuts") {
		t.Fatalf("StellarHub's order puts Backups after Data: %s", tabs)
	}
}

func TestBackupsShowsProtectionPointsAndOwnBackups(t *testing.T) {
	f := sampleBackups()
	m := open(t, bootBackups(t, f), nav.Settings, "Backups")
	mustShow(t, m.View(), "Backups and restore", "System Protection is on for C:", "2 restore points saved. The newest is from",
		"3.2 GB used of 53.7 GB", "5% of the drive", "Restore points 2", "ATLAS: before installing drivers", "Driver installed",
		"Windows Update", "Automatic", "ATLAS backups", "4 backups, ", "Super Optimizer", "Service changes", "3 services: DiagTrack, RetailDemo, WerSvc",
		"Registry cleanup", "5 registry entries", "x: delete old ones (1)", "Driver Updater", "81 drivers", "Program Remover quarantine",
		"Adobe Acrobat Reader", "37 items", "Settings backup")
	if f.reads != 1 {
		t.Fatalf("System Protection read %d times", f.reads)
	}
	// Leaving and coming back reads the list again, not System Protection.
	m = press(t, m, "left")
	m = press(t, m, "right")
	if f.reads != 1 {
		t.Fatalf("read again on return: %d", f.reads)
	}
}

func TestBackupsCreateARestorePoint(t *testing.T) {
	f := sampleBackups()
	m := open(t, bootBackups(t, f), nav.Settings, "Backups")
	m = press(t, m, "enter")
	mustShow(t, m.View(), "Name:")
	m = typeText(t, m, "Before a game")
	m = press(t, m, "enter")
	mustShow(t, m.View(), "Create a restore point", "Windows saves a restore point named “Before a game”")
	if len(f.created) != 0 {
		t.Fatal("created before the preview was confirmed")
	}
	m = press(t, m, "enter")
	if strings.Join(f.created, ",") != "Before a game" {
		t.Fatalf("created %v", f.created)
	}
	if m.Status().Text != "Restore point created." || m.data.Backups.Job != nil {
		t.Fatalf("status %q job %+v", m.Status().Text, m.data.Backups.Job)
	}
	mustShow(t, m.View(), "3 restore points saved")
}

func TestBackupsCreateFailureSaysWhy(t *testing.T) {
	f := sampleBackups()
	m := open(t, bootBackups(t, f), nav.Settings, "Backups")
	f.st.Admin = false // it changed since it was read
	m = press(t, m, "c")
	m = press(t, m, "enter")
	m = press(t, m, "enter")
	if m.Status().Text != "Creating a restore point needs administrator rights." {
		t.Fatalf("status %q", m.Status().Text)
	}
	mustShow(t, m.View(), "Creating a restore point needs administrator rights.")
}

func TestBackupsDeletePointNeedsR(t *testing.T) {
	f := sampleBackups()
	m := open(t, bootBackups(t, f), nav.Settings, "Backups")
	m = press(t, m, "down")
	m = press(t, m, "d")
	mustShow(t, m.View(), "Delete this restore point?", "Only this restore point is", "the others stay as they are. This cannot be undone.")
	m = press(t, m, "enter")
	if len(f.deleted) != 0 {
		t.Fatal("Enter confirmed a deletion")
	}
	m = press(t, m, "r")
	if len(f.deleted) != 1 || f.deleted[0] != 31 || f.shadows[0] != "aaaa" {
		t.Fatalf("deleted %v %v", f.deleted, f.shadows)
	}
	if m.Status().Text != "Restore point deleted." {
		t.Fatalf("status %q", m.Status().Text)
	}
}

func TestBackupsOwnRows(t *testing.T) {
	f := sampleBackups()
	m := open(t, bootBackups(t, f), nav.Settings, "Backups")
	for i := 0; i < 4; i++ { // hero, 2 points, Super Optimizer → its first backup
		m = press(t, m, "down")
	}
	m = press(t, m, "u")
	mustShow(t, m.View(), "Put these services back?")
	m = press(t, m, "esc")
	m = press(t, m, "o")
	if len(f.opened) != 1 || f.opened[0] != "/d/optimizer/services/1.json" {
		t.Fatalf("opened %v", f.opened)
	}
	m = press(t, m, "d")
	mustShow(t, m.View(), "Delete this backup?", "goes to the")
	m = press(t, m, "enter") // reversible: Enter confirms
	if strings.Join(f.binned, ",") != "opt-services|1" {
		t.Fatalf("binned %v", f.binned)
	}
	// "Delete old ones" on the group row.
	m = press(t, m, "up")
	m = press(t, m, "x")
	mustShow(t, m.View(), "Delete old backups?", "1 backup older than 30 days")
	m = press(t, m, "enter")
	if strings.Join(f.binned, ",") != "opt-services|1,opt-registry|2" {
		t.Fatalf("binned %v", f.binned)
	}
	// The quarantine is read only here: Enter goes to Program Remover.
	for i := 0; i < 5; i++ {
		m = press(t, m, "down")
	}
	m = press(t, m, "d")
	if len(f.binned) != 2 {
		t.Fatalf("a quarantine session was deleted: %v", f.binned)
	}
	m = press(t, m, "enter")
	if m.Section() != nav.ProgramRemover {
		t.Fatalf("went to %v", m.Section())
	}
}

func TestBackupsProtectionOff(t *testing.T) {
	f := sampleBackups()
	f.st.Drives = []core.ProtectedDrive{onDrive(false)}
	f.st.Drives[0].Max, f.st.Drives[0].MaxPct = -1, -1
	m := open(t, bootBackups(t, f), nav.Settings, "Backups")
	mustShow(t, m.View(), "System Protection is off for C:", "Space for restore points", "10% of the drive")
	m = press(t, m, "e")
	m = press(t, m, "left")
	m = press(t, m, "left")
	if m.Screen(nav.Settings).(*screens.Module).TabName() != "Backups" {
		t.Fatal("← left the tab while the space control was open")
	}
	m = press(t, m, "enter")
	mustShow(t, m.View(), "Turn on System Protection for C:", "keeps up to 8%")
	m = press(t, m, "enter")
	if strings.Join(f.protected, ",") != "C: 8" {
		t.Fatalf("protected %v", f.protected)
	}
	mustShow(t, m.View(), "System Protection is on for C:")
}

func TestBackupsNormalModeAndPalette(t *testing.T) {
	f := sampleBackups()
	f.st.Admin, f.st.Points = false, nil
	f.st.Drives = []core.ProtectedDrive{{Drive: "C:", System: true, Used: -1, Max: -1, MaxPct: -1}}
	m := bootBackups(t, f)
	m = press(t, m, "ctrl+k")
	m = typeText(t, m, "see atlas backups")
	m = press(t, m, "enter")
	if m.Screen(nav.Settings).(*screens.Module).TabName() != "Backups" {
		t.Fatal("the palette didn't open Settings › Backups")
	}
	mustShow(t, m.View(), "Restore points need administrator mode", "Run ATLAS as administrator to see them.", "Adobe Acrobat Reader")
	m = press(t, m, "enter")
	if m.Screen(nav.Settings).(*screens.Module).TabName() != "Administrator" {
		t.Fatal("Enter didn't go to Settings › Administrator")
	}
}
