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
	"github.com/deepakraj1207/atlas/internal/hangar"
	"github.com/deepakraj1207/atlas/internal/tui/nav"
	"github.com/deepakraj1207/atlas/internal/tui/screens"
)

// fakeHangar is App Hangar's engine: Chrome and 7-Zip are installed.
type fakeHangar struct {
	mu    sync.Mutex
	calls []string
	scans int
	fail  map[string]bool
	hist  []core.HangarRun
	prefs core.HangarPrefs
}

func newFakeHangar() *fakeHangar {
	return &fakeHangar{fail: map[string]bool{}, prefs: core.HangarPrefs{Opts: core.HangarOpts{Skip: true}}}
}

func (f *fakeHangar) call(s string) { f.mu.Lock(); f.calls = append(f.calls, s); f.mu.Unlock() }

func (f *fakeHangar) Calls() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.calls, "\n")
}

func (f *fakeHangar) Status(context.Context) core.HangarStatus {
	return core.HangarStatus{Winget: true}
}
func (f *fakeHangar) Cached() *core.HangarInstalled { return nil }
func (f *fakeHangar) ScanInstalled(context.Context) (core.HangarInstalled, error) {
	f.mu.Lock()
	f.scans++
	f.mu.Unlock()
	return core.HangarInstalled{Winget: true, Installed: []string{"Google.Chrome", "7zip.7zip"}, At: time.Now()}, nil
}
func (f *fakeHangar) Search(_ context.Context, q string) (core.HangarSearch, error) {
	f.call("search " + q)
	return core.HangarSearch{Q: q, Winget: true, Items: []core.HangarFound{
		{ID: "Zz.Tool", Name: "Zz Tool", Version: "1.2", Source: "winget"},
		{ID: "Google.Chrome", Name: "Google Chrome", Source: "winget", Installed: true},
	}}, nil
}
func (f *fakeHangar) Install(ctx context.Context, a core.HangarApp, o core.HangarOpts, run string, inter bool, report func(core.UpdProgress)) core.HangarResult {
	what := "install " + a.ID
	if inter {
		what += " (interactive)"
	}
	if o.Scope != "" {
		what += " for " + o.Scope
	}
	f.call(what)
	report(core.UpdProgress{St: "down", P: .5, MB: 40})
	report(core.UpdProgress{St: "inst", P: 1, MB: 40})
	r := core.HangarResult{St: "done", MB: 40}
	if f.fail[a.ID] {
		r = core.HangarResult{St: "fail", Msg: "The installer failed.", Info: &core.UpdFailInfo{Msg: "The installer failed.", Code: "0x8A150101", Interactive: true}}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.hist) == 0 || f.hist[0].Run != run {
		f.hist = append([]core.HangarRun{{Run: run, At: time.Now(), Scope: o.Scope}}, f.hist...)
	}
	f.hist[0].Items = append(f.hist[0].Items, core.HangarRunItem{ID: a.ID, Name: a.Name, St: r.St, Msg: r.Msg, At: time.Now()})
	return r
}
func (f *fakeHangar) History() []core.HangarRun {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]core.HangarRun(nil), f.hist...)
}
func (f *fakeHangar) ClearHistory() ([]core.HangarRun, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	old := f.hist
	f.hist = nil
	return old, nil
}
func (f *fakeHangar) RestoreHistory(r []core.HangarRun) error {
	f.mu.Lock()
	f.hist = r
	f.mu.Unlock()
	return nil
}
func (f *fakeHangar) Prefs() core.HangarPrefs { return f.prefs }
func (f *fakeHangar) SavePrefs(p core.HangarPrefs) error {
	f.prefs = p
	return nil
}
func (f *fakeHangar) ExportKit(k core.HangarKit) (string, error) {
	f.call("export " + k.Name)
	return "/home/you/Downloads/" + k.Name + ".json", nil
}
func (f *fakeHangar) ImportKit(path string) (core.HangarKit, error) {
	if path != "kit.json" {
		return core.HangarKit{}, hangar.ErrNotAKit
	}
	return core.HangarKit{Name: "From a file", Apps: []core.HangarApp{{ID: "Git.Git", Name: "Git"}}}, nil
}

func bootHangar(t *testing.T) (Model, *fakeHangar) {
	t.Helper()
	screens.HgSearchDelay = 0
	f := newFakeHangar()
	m := New(Options{ConfigResult: config.Load(filepath.Join(t.TempDir(), "c.yaml")), Monitor: &fakeMonitor{}, Hangar: f})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 130, Height: 44})
	return drain(t, next.(Model), m.Init()), f
}

func hgView(m Model) string {
	ctx := m.ctx()
	ctx.Layout.ContentHeight = 10000
	return leafOf(m, nav.AppHangar).View(ctx)
}

func TestHangarTabsAndHeading(t *testing.T) {
	m, _ := bootHangar(t)
	got := strings.Join(m.Screen(nav.AppHangar).(*screens.Module).Tabs(), ",")
	if got != "Catalog,Kits,Queue,History" {
		t.Errorf("tabs = %s", got)
	}
	m = open(t, m, nav.AppHangar, "Catalog")
	// The module's title and tabs head every tab (the interface checks
	// look for them).
	mustShow(t, m.View(), "App Hangar", "[Catalog]", "Pick the apps you want")
	m = open(t, m, nav.AppHangar, "History")
	mustShow(t, m.View(), "[History]", "Nothing installed with App Hangar yet")

	u, _ := bootUpdater(t, true)
	u = open(t, u, nav.ProgramUpdater, "Overview")
	mustShow(t, u.View(), "Program Updater", "[Overview]")
	u = open(t, u, nav.ProgramUpdater, "Schedule")
	mustShow(t, u.View(), "[Schedule]")
}

func TestHangarCatalogInstall(t *testing.T) {
	m, f := bootHangar(t)
	m = open(t, m, nav.AppHangar, "Catalog")
	v := hgView(m)
	mustShow(t, v, "Browsers", "Google Chrome", "✓ Installed", "2 of these are installed", "Ready to install")
	m = press(t, m, "space") // Google Chrome, installed
	m = press(t, m, "down")
	m = press(t, m, "space") // Firefox
	if d := m.Data().Hangar; len(d.Sel) != 2 || len(f.prefs.Sel) != 2 {
		t.Fatalf("selection %+v, saved %+v", d.Sel, f.prefs.Sel)
	}
	mustShow(t, hgView(m), "Installed, will be skipped", "Install 1 app")
	m = press(t, m, "s") // for whom: just me
	m = press(t, m, "i")
	if !m.PreviewOpen() {
		t.Fatal("installing previews first")
	}
	mustShow(t, m.View(), "Install 1 app", "one after another", "Only for your account", "installed and will be skipped.")
	m = press(t, m, "enter")
	if c := f.Calls(); c != "install Mozilla.Firefox for user" {
		t.Errorf("calls = %q", c)
	}
	d := m.Data().Hangar
	if len(d.Sel) != 0 {
		t.Error("what was queued leaves the selection")
	}
	if len(d.Queue) != 2 || d.Queue[0].St != "skip" || d.Queue[1].St != "done" || d.QRunning {
		t.Errorf("queue %+v", d.Queue)
	}
	if m.Screen(nav.AppHangar).(*screens.Module).TabName() != "Queue" {
		t.Error("the queue opens")
	}
	mustShow(t, hgView(m), "Lift-off complete", "1 app installed. 1 was already installed.", "Firefox")
	if !strings.Contains(m.Status().Text, "1 app installed.") {
		t.Errorf("status %q", m.Status().Text)
	}
	if f.scans < 2 {
		t.Error("what's installed is checked again after installing")
	}
	m = open(t, m, nav.AppHangar, "History")
	mustShow(t, hgView(m), "1 app installed with App Hangar", "Firefox", "only for you")
	m = press(t, m, "C")
	if len(m.Data().Hangar.Hist) != 0 || !strings.Contains(m.Status().Text, "Press u to undo") {
		t.Fatal("clear")
	}
	m = press(t, m, "u")
	if len(m.Data().Hangar.Hist) != 1 || len(f.hist) != 1 {
		t.Error("undo puts the history back")
	}
}

func TestHangarFiltersAndSearch(t *testing.T) {
	m, f := bootHangar(t)
	m = open(t, m, nav.AppHangar, "Catalog")
	m = press(t, m, "f") // Not installed
	if strings.Contains(hgView(m), "Google Chrome") {
		t.Error("an installed app shows under Not installed")
	}
	m = press(t, m, "f")
	mustShow(t, hgView(m), "Nothing selected yet")
	m = press(t, m, "f")
	m = press(t, m, "]")
	v := hgView(m)
	mustShow(t, v, "Category  Browsers")
	if strings.Contains(v, "Discord") {
		t.Error("one category at a time")
	}
	m = press(t, m, "[")
	m = press(t, m, "/")
	m = typeText(t, m, "qxq")
	if !strings.Contains(f.Calls(), "search qxq") {
		t.Fatalf("typing searches winget: %q", f.Calls())
	}
	m = press(t, m, "enter")
	v = hgView(m)
	mustShow(t, v, "More on winget", "Zz Tool", "Zz.Tool")
	m = press(t, m, "space")
	if d := m.Data().Hangar; len(d.Sel) != 1 || d.Sel[0].ID != "Zz.Tool" || d.Sel[0].Source != "winget" {
		t.Errorf("a winget result is selectable: %+v", d.Sel)
	}
	m = press(t, m, "C")
	if len(m.Data().Hangar.Sel) != 0 {
		t.Fatal("clear")
	}
	m = press(t, m, "esc") // clears the search first
	m = press(t, m, "u")
	if len(m.Data().Hangar.Sel) != 1 {
		t.Error("undo puts the selection back")
	}
}

func TestHangarKits(t *testing.T) {
	m, f := bootHangar(t)
	m = open(t, m, nav.AppHangar, "Catalog")
	m = open(t, m, nav.AppHangar, "Kits")
	mustShow(t, hgView(m), "Ready-made kits", "Essentials", "Privacy first", "No kits of your own yet")
	m = press(t, m, "enter") // Essentials: 9 apps, Chrome and 7-Zip installed
	if d := m.Data().Hangar; len(d.Sel) != 7 {
		t.Fatalf("selected %d", len(d.Sel))
	}
	if !strings.Contains(m.Status().Text, "7 apps added to your selection. 2 are already installed.") {
		t.Errorf("status %q", m.Status().Text)
	}
	mustShow(t, hgView(m), "✓ In your selection")
	// Customize: untick one, add the rest.
	m = press(t, m, "down")
	m = press(t, m, "c")
	mustShow(t, hgView(m), "Fresh Windows", "Untick what you don't want")
	m = press(t, m, "space")
	m = press(t, m, "enter")
	if n := len(m.Data().Hangar.Sel); n != 13 { // 10 not installed, 1 unticked, 3 already picked
		t.Errorf("selected %d", n)
	}
	// Save the selection as a kit, share it, export it, delete it, undo.
	m = press(t, m, "K")
	for range 6 {
		m = press(t, m, "backspace")
	}
	m = typeText(t, m, "Office PC")
	m = press(t, m, "enter")
	d := m.Data().Hangar
	if len(d.Kits) != 1 || d.Kits[0].Name != "Office PC" || len(f.prefs.Kits) != 1 {
		t.Fatalf("kits %+v", d.Kits)
	}
	for range len(hangar.Kits) {
		m = press(t, m, "down")
	}
	m = press(t, m, "s")
	v := hgView(m)
	mustShow(t, v, "Share “Office PC”", "HG1.")
	m = press(t, m, "esc")
	m = press(t, m, "e")
	if !strings.Contains(f.Calls(), "export Office PC") || !strings.Contains(m.Status().Text, "Kit saved to") {
		t.Errorf("export: %q %q", f.Calls(), m.Status().Text)
	}
	m = press(t, m, "d")
	if len(m.Data().Hangar.Kits) != 0 {
		t.Fatal("delete")
	}
	m = press(t, m, "u")
	if len(m.Data().Hangar.Kits) != 1 {
		t.Fatal("undo the delete")
	}
	// Import a share code: saved, then its apps to choose.
	code := hangar.KitCode("Shared", []core.HangarApp{{ID: "VideoLAN.VLC"}, {ID: "Foo.Bar", Name: "Foo"}})
	m = press(t, m, "i")
	m = typeText(t, m, code)
	m = press(t, m, "enter")
	d = m.Data().Hangar
	if len(d.Kits) != 2 || d.Kits[0].Name != "Shared" || len(d.Kits[0].Apps) != 2 {
		t.Fatalf("imported %+v", d.Kits)
	}
	mustShow(t, hgView(m), "Shared", "VLC media player", "Foo")
	m = press(t, m, "esc")
	m = press(t, m, "i")
	m = typeText(t, m, "nonsense.json")
	m = press(t, m, "enter")
	if !strings.Contains(m.Status().Text, "isn't an App Hangar kit") {
		t.Errorf("status %q", m.Status().Text)
	}
	m = press(t, m, "i")
	m = typeText(t, m, "kit.json")
	m = press(t, m, "enter")
	if k := m.Data().Hangar.Kits[0]; k.Name != "From a file" {
		t.Errorf("file import %+v", k)
	}
}

func TestHangarQueueFailRetryCancel(t *testing.T) {
	m, f := bootHangar(t)
	f.fail["Mozilla.Firefox"] = true
	m = open(t, m, nav.AppHangar, "Catalog")
	m = press(t, m, "down")
	m = press(t, m, "space") // Firefox
	m = press(t, m, "down")
	m = press(t, m, "space") // Brave
	m = press(t, m, "i")
	m = press(t, m, "enter")
	d := m.Data().Hangar
	if d.Queue[0].St != "fail" || d.Queue[1].St != "done" {
		t.Fatalf("queue %+v", d.Queue)
	}
	if !strings.Contains(m.Status().Text, "1 app installed. 1 failed.") {
		t.Errorf("status %q", m.Status().Text)
	}
	mustShow(t, hgView(m), "Finished, with some errors", "The installer failed.", "winget code 0x8A150101")
	// Open the installer for the failed one: interactive this time.
	delete(f.fail, "Mozilla.Firefox")
	m = press(t, m, "i")
	if !strings.Contains(f.Calls(), "install Mozilla.Firefox (interactive)") || m.Data().Hangar.Queue[0].St != "done" {
		t.Errorf("open the installer: %q %+v", f.Calls(), m.Data().Hangar.Queue)
	}

	// Cancel while one installs: the rest is cancelled, the one installing
	// finishes; a queued app can be taken out.
	hv := &m.data.Hangar
	hv.Queue = []screens.HgQueueRow{
		{A: core.HangarApp{ID: "A.A", Name: "A"}, St: "inst"},
		{A: core.HangarApp{ID: "B.B", Name: "B"}, St: "queued"},
		{A: core.HangarApp{ID: "C.C", Name: "C"}, St: "queued"},
	}
	hv.QRunning = true
	next, cmd := m.Update(screens.HgQueueMsg{Action: "remove", Index: 2})
	m = drain(t, next.(Model), cmd)
	if m.Data().Hangar.Queue[2].St != "cancel" {
		t.Error("remove")
	}
	next, cmd = m.Update(screens.HgQueueMsg{Action: "cancel"})
	m = drain(t, next.(Model), cmd)
	q := m.Data().Hangar.Queue
	if !q[0].CancelAfter || q[1].St != "cancel" {
		t.Fatalf("cancel %+v", q)
	}
	next, cmd = m.Update(hgInstDoneMsg{id: "A.A", r: core.HangarResult{St: "done"}})
	m = drain(t, next.(Model), cmd)
	if q := m.Data().Hangar.Queue; q[0].St != "done" || m.Data().Hangar.QRunning {
		t.Errorf("after cancel %+v", q)
	}
	// Retry failed (and cancelled) ones.
	next, cmd = m.Update(screens.HgQueueMsg{Action: "retryall"})
	m = drain(t, next.(Model), cmd)
	for _, r := range m.Data().Hangar.Queue {
		if r.St != "done" {
			t.Errorf("retried %+v", r)
		}
	}
	m = press(t, m, "C")
	if len(m.Data().Hangar.Queue) != 0 {
		t.Error("clear the list")
	}
}

func TestHangarSkipOffAndHistoryRetry(t *testing.T) {
	m, f := bootHangar(t)
	f.fail["Brave.Brave"] = true
	m = open(t, m, nav.AppHangar, "Catalog")
	m = press(t, m, "n") // installed apps are installed again
	if f.prefs.Opts.Skip {
		t.Fatal("skip is saved off")
	}
	m = press(t, m, "space") // Chrome, installed
	m = press(t, m, "down")
	m = press(t, m, "down")
	m = press(t, m, "space") // Brave
	m = press(t, m, "i")
	mustShow(t, m.View(), "Install 2 apps")
	m = press(t, m, "enter")
	if c := f.Calls(); !strings.Contains(c, "install Google.Chrome") {
		t.Errorf("calls %q", c)
	}
	m = open(t, m, nav.AppHangar, "History")
	mustShow(t, hgView(m), "1 failed", "Brave: The installer failed.")
	m = press(t, m, "enter")
	if !m.PreviewOpen() {
		t.Fatal("retry failed previews")
	}
	mustShow(t, m.View(), "Install 1 app", "Brave")
}
