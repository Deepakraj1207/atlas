package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/nav"
)

// fakeDrivers is a Windows-like driver service: two drivers, a device with
// a problem, a disabled one, a disconnected one, two offers, a backup and
// an old driver copy.
type fakeDrivers struct {
	notAdmin  bool
	devmgr    int
	installed []string
	enabled   map[string]bool
	removed   []string
	exported  []string
	restored  []string
	deleted   []string
	purged    []string
	rolled    []string
	restarts  int
	backups   []core.DriverBackup
}

func (f *fakeDrivers) Capabilities() core.DriverCaps {
	return core.DriverCaps{Install: true, Problems: true, Backup: true, Versions: true, Store: true, Toggle: true, Admin: !f.notAdmin, Source: "Windows Update"}
}

func (f *fakeDrivers) Drivers(context.Context) (core.DriverReport, error) {
	return core.DriverReport{At: time.Now(),
		Drivers: []core.Driver{
			{ID: "d1", Name: "Intel UHD Graphics", Class: "DISPLAY", Provider: "Intel Corporation", Version: "31.0.101.2111", Date: "2019-05-01", Inf: "oem12.inf", HW: "PCI\\VEN_8086&DEV_5917", Instance: "PCI\\GPU", Status: "ok"},
			{ID: "d2", Name: "Realtek Audio", Class: "MEDIA", Provider: "Realtek", Version: "6.0.9", Date: "2026-01-10", Inf: "oem3.inf", Instance: "HDAUDIO\\X", Status: "ok"},
			{ID: "d3", Name: "Standard SATA AHCI Controller", Class: "HDC", Provider: "Microsoft", Version: "10.0.26100.1", Date: "2006-06-21", Inbox: true, Inf: "mshdc.inf", Instance: "PCI\\SATA", Status: "ok"},
		},
		Problems: []core.DeviceProblem{{Device: "Fingerprint reader", Class: "BIOMETRIC", Code: 28, Problem: "Its driver isn't installed."}},
	}, nil
}

func (f *fakeDrivers) LastSearch() core.DriverSearch {
	return core.DriverSearch{Source: "Windows Update"}
}

func (f *fakeDrivers) offers() []core.DriverOffer {
	return []core.DriverOffer{
		{ID: "11111111-1111-1111-1111-111111111111", Title: "Intel - Display - 31.0.101.5590", Ver: "31.0.101.5590", Date: "2026-09-01", MB: 512.4, Reboot: true, Class: "DISPLAY", Maker: "Intel",
			Current: &core.DriverInUse{Name: "Intel UHD Graphics", Version: "31.0.101.2111", Date: "2019-05-01", Class: "DISPLAY", Provider: "Intel Corporation"}, Present: "yes", Preselect: true},
		{ID: "22222222-2222-2222-2222-222222222222", Title: "Logitech - HIDClass - 1.2", Ver: "1.2", Date: "2020-01-01", MB: 0.4, Class: "HIDCLASS", Maker: "Logitech",
			Device: "Logitech receiver", Present: "no"},
	}
}

func (f *fakeDrivers) Search(_ context.Context, progress func(core.DriverSearchProgress)) (core.DriverSearch, error) {
	progress(core.DriverSearchProgress{Frac: .5, Text: "Comparing with your drivers"})
	return core.DriverSearch{At: time.Now(), Source: "Windows Update", Updates: f.offers()}, nil
}

func (f *fakeDrivers) Install(_ context.Context, ids []string, progress func(core.DriverStep)) (core.DriverInstallResult, error) {
	progress(core.DriverStep{ID: "rp", Phase: "run"})
	progress(core.DriverStep{ID: "rp", Phase: "done"})
	res := core.DriverInstallResult{RestorePoint: core.RestorePointResult{OK: true, Tried: true}}
	for _, id := range ids {
		progress(core.DriverStep{ID: id, Phase: "download"})
		progress(core.DriverStep{ID: id, Phase: "done", OK: true, Reboot: true})
		res.Results = append(res.Results, core.DriverInstalled{ID: id, OK: true, Reboot: true})
		f.installed = append(f.installed, id)
	}
	res.Reboot = true
	return res, nil
}

func (f *fakeDrivers) Problems(context.Context) (core.DriverProblems, error) {
	p := core.DriverProblems{At: time.Now(),
		Errors: []core.DeviceProblem{{Device: "Fingerprint reader", Class: "BIOMETRIC", ID: "USB\\FP", Code: 28, Problem: "Its driver isn't installed."}},
		Ghosts: []core.GhostDevice{{Name: "SanDisk Cruzer", Class: "DISKDRIVE", ID: "USBSTOR\\X", Last: time.Now().Add(-72 * time.Hour)}},
	}
	if !f.enabled["USB\\CAM"] {
		p.Disabled = []core.DeviceProblem{{Device: "Integrated Camera", Class: "CAMERA", ID: "USB\\CAM", Code: 22}}
	}
	return p, nil
}

func (f *fakeDrivers) SetEnabled(_ context.Context, instance, name string, enable bool) (core.DriverResult, error) {
	if f.enabled == nil {
		f.enabled = map[string]bool{}
	}
	f.enabled[instance] = enable
	return core.DriverResult{OK: true, Msg: name + " is enabled."}, nil
}

func (f *fakeDrivers) RemoveDevice(_ context.Context, instance, _ string) (core.DriverResult, error) {
	f.removed = append(f.removed, instance)
	return core.DriverResult{OK: true}, nil
}

func (f *fakeDrivers) History(context.Context) ([]core.DriverHistoryEntry, error) {
	return []core.DriverHistoryEntry{
		{Date: time.Date(2026, 11, 3, 10, 0, 0, 0, time.UTC), Name: "Intel", Class: "Display", Ver: "31.0.101.2111", OK: true},
		{Date: time.Date(2026, 10, 9, 10, 0, 0, 0, time.UTC), Name: "Realtek", Class: "Media", Ver: "6.0.9", OK: false, Err: "Windows Update couldn't install it (0x80070103)."},
	}, nil
}

func (f *fakeDrivers) Backups() []core.DriverBackup { return f.backups }
func (f *fakeDrivers) DefaultBackupDir() string {
	return "C:\\Users\\me\\Documents\\ATLAS\\Driver backups"
}

func (f *fakeDrivers) Export(_ context.Context, folder string, progress func(core.DriverProgress)) (core.DriverResult, error) {
	progress(core.DriverProgress{N: 1, Total: 2, Text: "oem3.inf"})
	f.exported = append(f.exported, folder)
	b := core.DriverBackup{Path: "C:\\Users\\me\\Documents\\ATLAS\\Driver backups\\2026-12-06", Count: 2, Bytes: 600 << 20, Date: time.Now()}
	f.backups = append(f.backups, b)
	return core.DriverResult{OK: true, Path: b.Path, Count: 2}, nil
}

func (f *fakeDrivers) RestoreBackup(_ context.Context, path string, _ func(core.DriverProgress)) (core.DriverResult, error) {
	f.restored = append(f.restored, path)
	return core.DriverResult{OK: true}, nil
}

func (f *fakeDrivers) DeleteBackup(_ context.Context, path string) (core.DriverResult, error) {
	f.deleted = append(f.deleted, path)
	f.backups = nil
	return core.DriverResult{OK: true}, nil
}

func (f *fakeDrivers) Versions(_ context.Context, instance string) ([]core.DriverVersion, error) {
	if instance != "PCI\\GPU" {
		return nil, nil
	}
	return []core.DriverVersion{
		{Inf: "oem12.inf", Version: "31.0.101.2111", Installed: true},
		{Inf: "oem7.inf", Version: "27.20.100.8681", Older: true},
	}, nil
}

func (f *fakeDrivers) Rollback(_ context.Context, d core.Driver, inf string, _ func(string)) (core.DriverResult, error) {
	f.rolled = append(f.rolled, d.Name+"="+inf)
	return core.DriverResult{OK: true}, nil
}

func (f *fakeDrivers) Store(context.Context, bool) core.DriverStore {
	st := core.DriverStore{Supported: true, Packages: 4}
	if len(f.purged) == 0 {
		st.Old = []core.OldDriverPackage{{Inf: "oem5.inf", Name: "Intel Graphics", Provider: "Intel", Version: "26.20.100.7262", Date: "2019-08-01", Newer: "31.0.101.2111", NewerDate: "2019-05-01", MB: 820}}
	}
	return st
}

func (f *fakeDrivers) DeletePackages(_ context.Context, infs []string, _ func(core.DriverProgress)) (core.DriverResult, error) {
	f.purged = append(f.purged, infs...)
	return core.DriverResult{OK: true, FreedMB: 820}, nil
}

func (f *fakeDrivers) Restart(int) error        { f.restarts++; return nil }
func (f *fakeDrivers) CancelRestart() error     { f.restarts--; return nil }
func (f *fakeDrivers) OpenDeviceManager() error { f.devmgr++; return nil }
func (f *fakeDrivers) OpenRestorePoints() error { return nil }
func (f *fakeDrivers) OpenFolder(string) error  { return nil }

func TestDriverUpdates(t *testing.T) {
	m, f := bootMore(t)
	m = open(t, m, nav.DriverUpdater, "Updates")
	mustShow(t, m.View(), "Driver Updater", "[Updates]", "Look for new drivers", "You have not searched yet", "Enter (or s) asks Windows Update")

	m = press(t, m, "s")
	mustShow(t, m.View(), "2 new drivers for your PC", "Last search: just now", "Intel UHD Graphics", "31.0.101.2111 to 31.0.101.5590",
		"[Needs a restart]", "Logitech receiver", "[Not connected]", "1 selected", "512.4 MB", "A restore point will be created")
	// Only the driver Windows would install by itself is ticked.
	if !strings.Contains(m.View(), "[x] Intel UHD Graphics") || !strings.Contains(m.View(), "[ ] Logitech receiver") {
		t.Fatalf("preselection wrong:\n%s", m.View())
	}

	// Install: a preview that names the risky offer, then the steps.
	m = press(t, m, "a") // all
	m = press(t, m, "enter")
	if !m.PreviewOpen() {
		t.Fatal("enter didn't preview the install")
	}
	mustShow(t, m.View(), "Install 2 drivers", "1 of them is for a device that is not connected", "restore point")
	m = press(t, m, "enter")
	if len(f.drv.installed) != 2 {
		t.Fatalf("installed %v", f.drv.installed)
	}
	mustShow(t, m.View(), "2 drivers installed", "Restart the PC to finish", "Restore point", "[Created]", "[Done, needs a restart]", "b restarts the PC in 1 minute")

	// Restart in a minute (preview), and b again cancels it.
	m = press(t, m, "b")
	if !m.PreviewOpen() {
		t.Fatal("b didn't preview the restart")
	}
	m = press(t, m, "enter")
	if f.drv.restarts != 1 {
		t.Fatal("the restart wasn't asked for")
	}
	mustShow(t, m.View(), "The PC restarts in less than a minute")
	m = press(t, m, "b")
	if f.drv.restarts != 0 {
		t.Fatal("b didn't cancel the restart")
	}
	m = press(t, m, "enter")
	mustShow(t, m.View(), "Look for new drivers")
}

func TestDriverInstallNeedsAdmin(t *testing.T) {
	m, f := bootMore(t)
	f.drv.notAdmin = true
	m.more.drv = f.drv
	m.data.DriverCaps = f.drv.Capabilities()
	m = open(t, m, nav.DriverUpdater, "Updates")
	m = press(t, m, "s")
	m = press(t, m, "enter")
	if m.PreviewOpen() || len(f.drv.installed) != 0 {
		t.Fatal("installing without administrator rights went ahead")
	}
	if !strings.Contains(m.Status().Text, "administrator") {
		t.Errorf("status = %q", m.Status().Text)
	}
}

func TestDriverList(t *testing.T) {
	m, f := bootMore(t)
	m = open(t, m, nav.DriverUpdater, "All drivers")
	mustShow(t, m.View(), "[All drivers]", "Your 3 drivers", "Display adapters", "Intel UHD Graphics", "31.0.101.2111", "7.6 years")
	// The filter: From Windows.
	for i := 0; i < 3; i++ {
		m = press(t, m, "v")
	}
	mustShow(t, m.View(), "Standard SATA AHCI Controller", "Included with Windows")
	if strings.Contains(m.View(), "Realtek Audio") {
		t.Error("From Windows lists a manufacturer driver")
	}
	m = press(t, m, "v")
	m = press(t, m, "v") // back to All

	// Search by text.
	m = press(t, m, "f")
	m = typeText(t, m, "uhd")
	m = press(t, m, "enter")
	mustShow(t, m.View(), "Search: uhd", "Intel UHD Graphics")
	if strings.Contains(m.View(), "Realtek Audio") {
		t.Error("the search kept a driver that doesn't match")
	}

	// Choose the driver: details and versions, then go back to the older one.
	m = press(t, m, "down")
	mustShow(t, m.View(), "INF file", "oem12.inf", "Versions stored on this PC", "27.20.100.8681", "b goes back to this one")
	m = press(t, m, "b")
	if !m.PreviewOpen() {
		t.Fatal("b didn't preview going back")
	}
	mustShow(t, m.View(), "Go back to the previous version", "oem7.inf")
	m = press(t, m, "enter")
	if len(f.drv.rolled) != 1 || f.drv.rolled[0] != "Intel UHD Graphics=oem7.inf" {
		t.Fatalf("rolled back %v", f.drv.rolled)
	}
	// Disable it (preview).
	m = press(t, m, "e")
	mustShow(t, m.View(), "Disable the device", "will stop working")
	m = press(t, m, "enter")
	if f.drv.enabled["PCI\\GPU"] {
		t.Error("e enabled instead of disabling")
	}
	m = press(t, m, "o")
	if f.drv.devmgr != 1 {
		t.Error("o didn't open Device Manager")
	}
	m = press(t, m, "esc")
	if strings.Contains(m.View(), "Search: uhd") {
		t.Error("esc didn't clear the search")
	}
}

func TestDriverProblems(t *testing.T) {
	m, f := bootMore(t)
	m = open(t, m, nav.DriverUpdater, "Problems")
	mustShow(t, m.View(), "[Problems]", "1 device with problems", "Fingerprint reader", "Code 28", "Disabled 1", "Integrated Camera",
		"Devices that are no longer connected 1", "SanDisk Cruzer", "last connected 3 days ago")
	// Enable the disabled one.
	m = press(t, m, "down")
	m = press(t, m, "enter")
	mustShow(t, m.View(), "Enable Integrated Camera")
	m = press(t, m, "enter")
	if !f.drv.enabled["USB\\CAM"] {
		t.Fatal("the camera wasn't enabled")
	}
	mustShow(t, m.View(), "Nothing disabled")
	// Remove every disconnected device.
	m = press(t, m, "a")
	mustShow(t, m.View(), "Remove the device", "Windows will forget SanDisk Cruzer")
	m = press(t, m, "enter")
	if len(f.drv.removed) != 1 {
		t.Fatalf("removed %v", f.drv.removed)
	}
	// A device with an error leads to a search.
	m = press(t, m, "up")
	m = press(t, m, "up")
	m = press(t, m, "enter")
	mustShow(t, m.View(), "[Updates]", "2 new drivers for your PC")
}

func TestDriverBackup(t *testing.T) {
	m, f := bootMore(t)
	m = open(t, m, nav.DriverUpdater, "Backup")
	mustShow(t, m.View(), "[Backup]", "Saves the 2 manufacturer drivers", "Driver backups", "Saved backups 0", "No backups yet",
		"Old driver copies 1", "Intel · Intel Graphics", "820.0 MB", "replaced by 31.0.101.2111")
	m = press(t, m, "c")
	mustShow(t, m.View(), "Create a driver backup", "copies the 2 manufacturer drivers")
	m = press(t, m, "enter")
	if len(f.drv.exported) != 1 {
		t.Fatal("no backup was made")
	}
	mustShow(t, m.View(), "Saved backups 1", "2026-12-06")
	if !strings.Contains(m.Status().Text, "Backed up 2 drivers") {
		t.Errorf("status = %q", m.Status().Text)
	}
	// Reinstall it, then send it to the Recycle Bin.
	m = press(t, m, "enter")
	mustShow(t, m.View(), "Reinstall from the backup")
	m = press(t, m, "enter")
	if len(f.drv.restored) != 1 {
		t.Fatal("the backup wasn't reinstalled")
	}
	m = press(t, m, "d")
	mustShow(t, m.View(), "Send the backup to the "+core.RecycleBinName())
	m = press(t, m, "enter")
	if len(f.drv.deleted) != 1 {
		t.Fatal("the backup wasn't deleted")
	}
	mustShow(t, m.View(), "Saved backups 0")
	// Old copies: removing them is destructive, so Enter doesn't do it.
	m = press(t, m, " ")
	mustShow(t, m.View(), "1 ticked · 820.0 MB")
	m = press(t, m, "d")
	mustShow(t, m.View(), "Remove old driver copies", "cannot be used to roll a driver back")
	m = press(t, m, "enter")
	if len(f.drv.purged) != 0 {
		t.Fatal("Enter removed old driver copies")
	}
	m = press(t, m, "r")
	if len(f.drv.purged) != 1 {
		t.Fatalf("r didn't remove them: %v", f.drv.purged)
	}
	mustShow(t, m.View(), "Nothing to clean")
}

func TestDriverHistory(t *testing.T) {
	m, _ := bootMore(t)
	m = open(t, m, nav.DriverUpdater, "History")
	mustShow(t, m.View(), "[History]", "November 2026", "October 2026", "Intel", "31.0.101.2111", "[Installed]", "[Failed]", "0x80070103")
	m = press(t, m, "s")
	mustShow(t, m.View(), "Sorted by name")
}

func TestDriversFitEverySize(t *testing.T) {
	m, _ := bootMore(t)
	m = open(t, m, nav.DriverUpdater, "Updates")
	m = press(t, m, "s")
	type step struct {
		tab  string
		keys []string
	}
	steps := []step{{"Updates", nil}, {"All drivers", []string{"down"}}, {"Problems", nil}, {"Backup", []string{"down"}}, {"History", nil}}
	for _, sz := range [][2]int{{80, 24}, {100, 30}, {160, 45}} {
		next, _ := m.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
		m = next.(Model)
		for _, st := range steps {
			m = open(t, m, nav.DriverUpdater, st.tab)
			for _, k := range st.keys {
				m = press(t, m, k)
			}
			v := m.View()
			lines := strings.Split(v, "\n")
			if len(lines) > sz[1] {
				t.Errorf("%s at %dx%d: %d lines", st.tab, sz[0], sz[1], len(lines))
			}
			for i, l := range lines {
				if w := lipgloss.Width(l); w > sz[0] {
					t.Errorf("%s at %dx%d line %d is %d wide: %q", st.tab, sz[0], sz[1], i, w, l)
				}
			}
			if sz[0] == 160 && st.tab == "All drivers" && !strings.Contains(v, "│ Version") {
				t.Errorf("no detail panel beside the list at 160 wide:\n%s", v)
			}
		}
	}
}
