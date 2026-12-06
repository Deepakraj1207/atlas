package tui

import (
	"context"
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

// fakeUpdater is Program Updater's engine with two apps, a Windows update
// and two outdated pip packages.
type fakeUpdater struct {
	mu       sync.Mutex
	admin    bool
	calls    []string
	running  int
	most     int
	aloneBad bool
	ignored  map[string]string
	sched    core.UpdSchedule
	fail     map[string]bool
	scans    int
}

func newFakeUpdater() *fakeUpdater {
	return &fakeUpdater{ignored: map[string]string{}, sched: core.DefaultUpdSchedule(), fail: map[string]bool{}}
}

func (f *fakeUpdater) call(s string) { f.mu.Lock(); f.calls = append(f.calls, s); f.mu.Unlock() }

func (f *fakeUpdater) Calls() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.calls, "\n")
}

func (f *fakeUpdater) Status(context.Context) core.UpdaterStatus {
	return core.UpdaterStatus{Admin: f.admin, Winget: true, Windows: true}
}
func (f *fakeUpdater) Cached() core.UpdaterCache { return core.UpdaterCache{} }

func app(id, name, from, to string) core.UpdItem {
	return core.UpdItem{ID: id, Kind: "winget", Cat: "apps", Name: name, Pub: "Pub", From: from, To: to, WID: id, Source: "winget", MB: 40}
}

func (f *fakeUpdater) ScanApps(_ context.Context, p func(float64, string)) (core.AppsScan, error) {
	f.mu.Lock()
	f.scans++
	f.mu.Unlock()
	p(.5, "Asking winget…")
	return core.AppsScan{Winget: true, Items: []core.UpdItem{
		app("Mozilla.Firefox", "Mozilla Firefox", "120.0", "121.0"),
		app("VideoLAN.VLC", "VLC media player", "3.0.18", "3.0.20"),
		app("Git.Git", "Git", "2.40.0", "2.41.0"),
		{ID: "Microsoft.DotNet.Runtime.8", Kind: "winget", Cat: "runtimes", Name: ".NET Runtime 8", From: "8.0.1", To: "8.0.2", WID: "Microsoft.DotNet.Runtime.8", MB: 30},
	}, At: time.Now()}, nil
}

func (f *fakeUpdater) ScanWindows(_ context.Context, p func(float64, string)) (core.WinScan, error) {
	p(.5, "Searching Windows Update…")
	return core.WinScan{Updates: []core.UpdItem{{ID: "wu1", Kind: "wu", Cat: "security", Name: "2026-12 Cumulative Update", KB: "KB5050001", UID: "u1", MB: 300, Admin: true}}, At: time.Now()}, nil
}

func (f *fakeUpdater) ScanDev(context.Context, func(float64, string)) (core.DevScan, error) {
	return core.DevScan{Python: "3.12.1", Pip: []core.DevPkg{{Name: "requests", From: "2.30.0", To: "2.32.0"}, {Name: "rich", From: "13.0", To: "13.7"}}, At: time.Now()}, nil
}

func (f *fakeUpdater) Notes(context.Context, string) (core.UpdNotes, error) {
	return core.UpdNotes{Notes: []string{"Faster start"}}, nil
}
func (f *fakeUpdater) Pin(_ context.Context, w string) error   { f.call("pin " + w); return nil }
func (f *fakeUpdater) Unpin(_ context.Context, w string) error { f.call("unpin " + w); return nil }
func (f *fakeUpdater) Ignored() map[string]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]string{}
	for k, v := range f.ignored {
		out[k] = v
	}
	return out
}
func (f *fakeUpdater) Ignore(id, v string) error {
	f.mu.Lock()
	f.ignored[id] = v
	f.mu.Unlock()
	f.call("ignore " + id + " " + v)
	return nil
}
func (f *fakeUpdater) Unignore(id string) error {
	f.mu.Lock()
	delete(f.ignored, id)
	f.mu.Unlock()
	return nil
}
func (f *fakeUpdater) SetPause(_ context.Context, w int) (time.Time, error) {
	return time.Now().AddDate(0, 0, 7*w), nil
}
func (f *fakeUpdater) StoreAuto(context.Context) (core.StoreAuto, error) {
	return core.StoreAuto{On: true}, nil
}
func (f *fakeUpdater) SetStoreAuto(_ context.Context, on bool) (core.StoreAuto, error) {
	return core.StoreAuto{On: on}, nil
}

func (f *fakeUpdater) Install(ctx context.Context, it core.UpdItem, inter bool, report func(core.UpdProgress)) core.UpdResult {
	f.mu.Lock()
	f.running++
	f.most = max(f.most, f.running)
	if f.running > 1 && it.Kind != "winget" {
		f.aloneBad = true
	}
	f.mu.Unlock()
	defer func() { f.mu.Lock(); f.running--; f.mu.Unlock() }()
	what := "install " + it.ID
	if len(it.Pkgs) > 0 {
		what = "install " + it.Kind + " " + strings.Join(it.Pkgs, " ")
	}
	if inter {
		what += " (interactive)"
	}
	f.call(what)
	report(core.UpdProgress{St: "down", P: .5, MB: 40})
	select {
	case <-time.After(30 * time.Millisecond):
	case <-ctx.Done():
		return core.UpdResult{St: "cancel"}
	}
	report(core.UpdProgress{St: "inst"})
	if f.fail[it.ID] {
		return core.UpdResult{St: "fail", Info: &core.UpdFailInfo{Msg: "The installer failed.", Interactive: true}}
	}
	return core.UpdResult{St: "done"}
}
func (f *fakeUpdater) Schedule() core.UpdSchedule { return f.sched }
func (f *fakeUpdater) SaveSchedule(s core.UpdSchedule) error {
	f.mu.Lock()
	f.sched = s
	f.mu.Unlock()
	f.call("schedule saved")
	return nil
}

func bootUpdater(t *testing.T, native bool) (Model, *fakeUpdater) {
	t.Helper()
	f := newFakeUpdater()
	m := New(Options{ConfigResult: config.Load(filepath.Join(t.TempDir(), "c.yaml")), Monitor: &fakeMonitor{},
		Updater: f, UpdaterNative: native})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 130, Height: 44})
	return drain(t, next.(Model), m.Init()), f
}

func updView(m Model) string {
	ctx := m.ctx()
	ctx.Layout.ContentHeight = 10000
	return leafOf(m, nav.ProgramUpdater).View(ctx)
}

func TestUpdaterTabs(t *testing.T) {
	m, _ := bootUpdater(t, true)
	got := strings.Join(m.Screen(nav.ProgramUpdater).(*screens.Module).Tabs(), ",")
	if got != "Overview,Programs,Windows,Store,Components,Development,Schedule" {
		t.Errorf("Windows tabs = %s", got)
	}
	m, _ = bootUpdater(t, false)
	got = strings.Join(m.Screen(nav.ProgramUpdater).(*screens.Module).Tabs(), ",")
	if got != "Programs,Development,Schedule" {
		t.Errorf("other tabs = %s", got)
	}
}

func TestUpdaterCheckAndUpdateAll(t *testing.T) {
	m, f := bootUpdater(t, true)
	m.more.updater.(*fakeUpdater).admin = true
	m = open(t, m, nav.ProgramUpdater, "Overview")
	mustShow(t, updView(m), "Not checked yet")
	m = press(t, m, "c")
	v := updView(m)
	mustShow(t, v, "5 pending updates", "Mozilla Firefox", "Security")
	// Update all: a preview first; Enter adds everything to the queue.
	m = press(t, m, "U")
	if !m.PreviewOpen() {
		t.Fatal("Update all should preview first")
	}
	mustShow(t, m.View(), "up to three at a time", "2026-12 Cumulative Update: KB5050001")
	m = press(t, m, "m") // Advanced shows the commands
	mustShow(t, m.View(), "winget upgrade --id Mozilla.Firefox --exact --silent")
	m = press(t, m, "enter")
	d := m.Data().Updater
	for _, id := range []string{"Mozilla.Firefox", "VideoLAN.VLC", "Git.Git", "wu1", "Microsoft.DotNet.Runtime.8"} {
		if !d.Done[id] {
			t.Errorf("%s isn't done: %+v", id, d.Queue)
		}
	}
	if f.most > updPar || f.most < 2 {
		t.Errorf("at most %d ran at once, want 2-3", f.most)
	}
	if f.aloneBad {
		t.Error("Windows Update ran beside another install")
	}
	if !strings.Contains(m.Status().Text, "5 updates installed") {
		t.Errorf("status = %q", m.Status().Text)
	}
	if d.QRunning {
		t.Error("the queue should have ended")
	}
	if f.scans < 2 {
		t.Error("apps should be checked again after the queue")
	}
}

func TestUpdaterAdminWaits(t *testing.T) {
	m, f := bootUpdater(t, true)
	m = open(t, m, nav.ProgramUpdater, "Overview")
	m = press(t, m, "c")
	m = press(t, m, "U")
	m = press(t, m, "enter")
	if strings.Contains(f.Calls(), "install wu1") {
		t.Error("an update that needs admin rights ran without them")
	}
	var st string
	for _, q := range m.Data().Updater.Queue {
		if q.It.ID == "wu1" {
			st = q.St
		}
	}
	if st != "admin" {
		t.Errorf("wu1 state = %q, want admin", st)
	}
	mustShow(t, updView(m), "Needs administrator rights")
	if !strings.Contains(m.Status().Text, "1 waiting for administrator rights") {
		t.Errorf("status = %q", m.Status().Text)
	}
}

func TestUpdaterProgramsIgnoreAndPin(t *testing.T) {
	m, f := bootUpdater(t, true)
	m = open(t, m, nav.ProgramUpdater, "Programs")
	m = press(t, m, "c")
	mustShow(t, updView(m), "Mozilla Firefox", "VLC media player")
	m = press(t, m, "i") // the first row: Firefox
	if !strings.Contains(f.Calls(), "ignore Mozilla.Firefox 121.0") {
		t.Fatalf("calls = %s", f.Calls())
	}
	if strings.Contains(updView(m), "Mozilla Firefox") {
		t.Error("an ignored version should leave the Pending list")
	}
	m = press(t, m, "s") // now VLC: stays on this version
	if !strings.Contains(f.Calls(), "pin VideoLAN.VLC") {
		t.Fatalf("calls = %s", f.Calls())
	}
	if !strings.Contains(m.Status().Text, "stays on 3.0.18") {
		t.Errorf("status = %q", m.Status().Text)
	}
	if n := len(m.Data().Updater.PendingIn("apps")); n != 1 {
		t.Errorf("pending apps = %d, want 1 (Git)", n)
	}
	// f shows the hidden ones; h shows one again.
	m = press(t, m, "f")
	m = press(t, m, "f")
	mustShow(t, updView(m), "You ignore version 121.0", "Pinned to 3.0.18")
	m = press(t, m, "enter")
	if len(f.Ignored()) != 0 {
		t.Error("Enter should show the ignored version again")
	}
}

func TestUpdaterCancelAndRetry(t *testing.T) {
	m, f := bootUpdater(t, true)
	f.fail["Git.Git"] = true
	m = open(t, m, nav.ProgramUpdater, "Programs")
	m = press(t, m, "c")
	m = press(t, m, "U")
	m = press(t, m, "enter")
	var git *screens.UpdQueueRow
	for i, q := range m.Data().Updater.Queue {
		if q.It.ID == "Git.Git" {
			git = &m.Data().Updater.Queue[i]
		}
	}
	if git == nil || git.St != "fail" {
		t.Fatalf("Git should have failed: %+v", git)
	}
	// The queue is on the Overview: i opens the failed update's installer.
	m = open(t, m, nav.ProgramUpdater, "Overview")
	mustShow(t, updView(m), "The installer failed.")
	f.fail["Git.Git"] = false
	m = press(t, m, "i")
	if !strings.Contains(f.Calls(), "install Git.Git (interactive)") {
		t.Errorf("calls = %s", f.Calls())
	}
	if !m.Data().Updater.Done["Git.Git"] {
		t.Error("Git should be done after the installer ran")
	}
}

func TestUpdaterQueueCancel(t *testing.T) {
	m, _ := bootUpdater(t, true)
	d := &m.data.Updater
	m, _ = m.ensureUpdater()
	d.Status.Admin = true
	d.Queue = []screens.UpdQueueRow{{It: app("a", "A", "1", "2"), St: "inst"}, {It: app("b", "B", "1", "2"), St: "queued"}}
	d.QRunning = true
	next, _, _ := m.queueAction(screens.UpdQueueMsg{Action: "cancel"})
	q := next.data.Updater.Queue
	if !q[0].CancelAfter || q[1].St != "cancel" {
		t.Errorf("cancel: installing finishes, queued is cancelled: %+v", q)
	}
	if !strings.Contains(next.Status().Text, "What is installing now will finish") {
		t.Errorf("status = %q", next.Status().Text)
	}
	// The install that was finishing ends as cancelled unless it got done.
	next2, _, _ := next.updateUpdater(updInstDoneMsg{id: "a", r: core.UpdResult{St: "fail"}})
	if next2.data.Updater.Queue[0].St != "cancel" {
		t.Errorf("after cancel = %q", next2.data.Updater.Queue[0].St)
	}
}

func TestUpdaterDevelopmentPackages(t *testing.T) {
	m, f := bootUpdater(t, false)
	m = open(t, m, nav.ProgramUpdater, "Development")
	mustShow(t, updView(m), "Not checked yet")
	m = press(t, m, "c")
	mustShow(t, updView(m), "Python  version 3.12.1", "requests", "python -m pip install -U requests rich")
	m = press(t, m, "down") // rich
	m = press(t, m, "space")
	mustShow(t, updView(m), "python -m pip install -U requests")
	m = press(t, m, "u")
	if !m.PreviewOpen() {
		t.Fatal("updating packages should preview first")
	}
	mustShow(t, m.View(), "Update pip packages", "1 pip package: requests")
	m = press(t, m, "enter")
	if !strings.Contains(f.Calls(), "install pip requests") || strings.Contains(f.Calls(), "rich") {
		t.Errorf("calls = %s", f.Calls())
	}
}

func TestUpdaterSchedule(t *testing.T) {
	m, f := bootUpdater(t, true)
	m = open(t, m, nav.ProgramUpdater, "Schedule")
	v := updView(m)
	mustShow(t, v, "Update automatically", "○ Off", "Every week", "03:00", "05:00", "Next automatic update", "None yet")
	m = press(t, m, "space")
	if !m.PreviewOpen() {
		t.Fatal("turning on automatic updates should preview first")
	}
	mustShow(t, m.View(), "nothing installs until you confirm it")
	m = press(t, m, "enter")
	if !f.Schedule().On || !strings.Contains(f.Calls(), "schedule saved") {
		t.Fatalf("schedule = %+v", f.Schedule())
	}
	mustShow(t, updView(m), "● On", "between 03:00 and 05:00")
	// ↓ to Frequency, → makes it monthly; the Day row goes away.
	m = press(t, m, "down")
	m = press(t, m, "right")
	if f.Schedule().Freq != "month" {
		t.Errorf("freq = %s", f.Schedule().Freq)
	}
	// From can't pass To: To moves along.
	m = press(t, m, "down") // From
	for i := 0; i < 3; i++ {
		m = press(t, m, "right")
	}
	if s := f.Schedule(); s.From != 6 || s.To != 7 {
		t.Errorf("window = %d-%d, want 6-7", s.From, s.To)
	}
	// Turning it off needs no preview.
	for i := 0; i < 3; i++ {
		m = press(t, m, "up")
	}
	m = press(t, m, "space")
	if m.PreviewOpen() || f.Schedule().On {
		t.Error("turning it off should just save")
	}
}
