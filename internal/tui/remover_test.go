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

// fakeRemover is Program Remover's engine as on Windows.
type fakeRemover struct {
	mu        sync.Mutex
	progs     []core.RemoverProgram
	settings  core.RemoverSettings
	calls     []string
	opts      core.UninstallOptions
	stall     chan string // the answer to a stalled uninstaller
	removed   map[string][]string
	sessions  []core.QuarantineSession
	traces    []core.WatchTrace
	history   []core.RemoverEvent
	restored  []string
	batchSeen []string
}

func newFakeRemover() *fakeRemover {
	return &fakeRemover{
		settings: core.RemoverSettings{DeleteMode: "quarantine", QuarantineDays: 14, DefaultLevel: "moderate", RestorePoint: true, ShowStore: true},
		progs: []core.RemoverProgram{
			{ID: "acme", Name: "Acme Paint", Version: "2.1", Publisher: "Acme", Size: 300 << 20, Date: "2026-01-02", Kind: "inno", KindLabel: "Inno Setup", CanQuiet: true, Location: `C:\Program Files\Acme`},
			{ID: "old", Name: "Old Tool", Publisher: "Old Co", Kind: "other", Broken: true},
			{ID: "vc", Name: "Microsoft Visual C++ 2015 Redistributable", Publisher: "Microsoft", Protected: &core.ProgramProtection{Category: "runtime", Label: "Runtime", NoForce: true, ScanLevelMax: "safe"}},
			{ID: "def", Name: "Microsoft Defender", Protected: &core.ProgramProtection{Blocked: true}},
		},
		removed: map[string][]string{},
	}
}

func (f *fakeRemover) call(s string) { f.mu.Lock(); f.calls = append(f.calls, s); f.mu.Unlock() }

func (f *fakeRemover) Calls() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.calls, ";")
}

func (f *fakeRemover) Init(context.Context) core.RemoverInfo {
	return core.RemoverInfo{Admin: true, Settings: f.settings}
}
func (f *fakeRemover) SaveSettings(s core.RemoverSettings) (core.RemoverSettings, error) {
	f.call("settings")
	f.settings = s
	return s, nil
}
func (f *fakeRemover) Programs(context.Context) ([]core.RemoverProgram, error) {
	return append([]core.RemoverProgram(nil), f.progs...), nil
}
func (f *fakeRemover) Find(context.Context, core.SoftwareItem) (core.RemoverProgram, bool) {
	return core.RemoverProgram{}, false
}
func (f *fakeRemover) Prepare(_ context.Context, p core.RemoverProgram) core.UninstallPrep {
	return core.UninstallPrep{Command: `"C:\Program Files\Acme\unins000.exe"`, QuietCommand: "/VERYSILENT", HasUninstall: true, Processes: []string{"paint.exe"}, Admin: true}
}

func leftovers(key string) core.LeftoverScan {
	return core.LeftoverScan{Key: key, Level: "moderate", Items: []core.Leftover{
		{ID: "1", Kind: "folder", Target: `C:\Users\ana\AppData\Roaming\Acme Paint`, Display: `C:\Users\ana\AppData\Roaming\Acme Paint`, Score: 91, Selected: true, Size: 5 << 20, Reasons: []string{"Only this program wrote here"}},
		{ID: "2", Kind: "regkey", Target: `HKCU\Software\Acme`, Display: `HKCU\Software\Acme`, Score: 89, Selected: true},
		{ID: "3", Kind: "file", Target: `C:\ProgramData\Microsoft\Windows\Start Menu\Programs\Acme.lnk`, Display: "Acme.lnk", Score: 99, Selected: true},
		{ID: "4", Kind: "folder", Target: `C:\Users\ana\Documents\Acme`, Display: `C:\Users\ana\Documents\Acme`, Score: 25, Personal: true},
		{ID: "5", Kind: "regkey", Target: `HKLM\SOFTWARE\Microsoft`, Display: `HKLM\SOFTWARE\Microsoft`, Score: 40, Blocked: "a Windows key"},
	}}
}

func (f *fakeRemover) Uninstall(ctx context.Context, p core.RemoverProgram, o core.UninstallOptions, progress func(core.UninstallProgress)) (core.UninstallResult, error) {
	f.call("uninstall " + p.ID + " " + o.Mode)
	f.mu.Lock()
	f.opts = o
	stall := f.stall
	f.mu.Unlock()
	progress(core.UninstallProgress{ID: p.ID, Step: "restore", Status: "running"})
	progress(core.UninstallProgress{ID: p.ID, Step: "restore", Status: "done"})
	progress(core.UninstallProgress{ID: p.ID, Step: "close", Status: "done", Detail: "paint.exe"})
	progress(core.UninstallProgress{ID: p.ID, Step: "uninstall", Status: "running"})
	if stall != nil {
		progress(core.UninstallProgress{ID: p.ID, Step: "uninstall", Status: "running", Stalled: 150})
		if <-stall == "stop" {
			return core.UninstallResult{Program: p, Cancelled: true, Abandoned: true}, nil
		}
	}
	progress(core.UninstallProgress{ID: p.ID, Step: "uninstall", Status: "done"})
	progress(core.UninstallProgress{ID: p.ID, Step: "scan", Status: "running", Detail: "Registry by name"})
	sc := leftovers(p.ID)
	progress(core.UninstallProgress{ID: p.ID, Step: "scan", Status: "done"})
	return core.UninstallResult{Program: p, Mode: o.Mode, Run: &core.UninstallRun{OK: true}, Scan: &sc}, nil
}
func (f *fakeRemover) BatchUninstall(ctx context.Context, ps []core.RemoverProgram, quiet bool, progress func(core.UninstallProgress)) ([]core.UninstallResult, error) {
	var out []core.UninstallResult
	for i, p := range ps {
		f.batchSeen = append(f.batchSeen, p.ID)
		progress(core.UninstallProgress{ID: p.ID, Step: "uninstall", Status: "running", Index: i, Total: len(ps)})
		sc := leftovers(p.ID)
		out = append(out, core.UninstallResult{Program: p, Mode: "batch", Run: &core.UninstallRun{OK: true}, Scan: &sc})
		progress(core.UninstallProgress{ID: p.ID, Step: "end", Status: "done", Index: i, Total: len(ps)})
	}
	return out, nil
}
func (f *fakeRemover) StopWaiting(id, action string) bool {
	f.call("wait " + action)
	if action == "show" {
		return true
	}
	f.stall <- action
	return true
}
func (f *fakeRemover) Scan(context.Context, core.RemoverProgram, string, func(float64, string)) (core.LeftoverScan, error) {
	return core.LeftoverScan{}, nil
}
func (f *fakeRemover) Remove(_ context.Context, key string, ids []string, _ func(float64, string)) (core.RemoveResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.removed[key] = ids
	f.sessions = append([]core.QuarantineSession{{ID: "s-" + key, Program: "Acme Paint", Created: time.Now(), Mode: "quarantine",
		Count: len(ids), Size: 5 << 20, Restorable: true, Items: []core.QuarantineItem{{Idx: 0, Display: "x", Status: "done", Restorable: true}, {Idx: 1, Display: "y", Status: "done", Restorable: true}}}}, f.sessions...)
	f.history = append([]core.RemoverEvent{{Time: time.Now(), Action: "remove", Title: "Acme Paint", Detail: map[string]any{"ok": float64(len(ids))}}}, f.history...)
	return core.RemoveResult{OK: len(ids), Freed: 5 << 20, Session: "s-" + key}, nil
}
func (f *fakeRemover) ForgetScan(key string) { f.call("forget " + key) }
func (f *fakeRemover) Quarantine() []core.QuarantineSession {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]core.QuarantineSession(nil), f.sessions...)
}
func (f *fakeRemover) Restore(_ context.Context, sid string, only []int, _ func(float64, string)) (core.RestoreResult, error) {
	f.call("restore " + sid)
	f.restored = append(f.restored, sid)
	return core.RestoreResult{OK: 3}, nil
}
func (f *fakeRemover) DeleteSession(sid string) error {
	f.call("delete " + sid)
	f.sessions = nil
	return nil
}
func (f *fakeRemover) EmptyQuarantine() (int, error) {
	f.call("empty")
	f.sessions = nil
	return 3, nil
}
func (f *fakeRemover) WatchStart(_ context.Context, name string) (core.WatchTrace, error) {
	f.call("watch " + name)
	t := core.WatchTrace{ID: "t1", Name: name, Status: "running", Started: time.Now()}
	f.traces = []core.WatchTrace{t}
	return t, nil
}
func (f *fakeRemover) WatchStop(_ context.Context, id string) (core.WatchTrace, error) {
	f.call("stop " + id)
	f.traces[0].Status, f.traces[0].Files, f.traces[0].Keys, f.traces[0].Stopped = "done", 12, 3, time.Now()
	return f.traces[0], nil
}
func (f *fakeRemover) WatchCancel(id string) error { f.traces = nil; return nil }
func (f *fakeRemover) Traces() []core.WatchTrace   { return append([]core.WatchTrace(nil), f.traces...) }
func (f *fakeRemover) DeleteTrace(id string) error {
	f.call("forget-trace " + id)
	f.traces = nil
	return nil
}
func (f *fakeRemover) TraceScan(_ context.Context, id string) (core.LeftoverScan, error) {
	sc := leftovers("trace:" + id)
	sc.Program = core.RemoverProgram{ID: "trace:" + id, Name: "Plugin X"}
	return sc, nil
}
func (f *fakeRemover) History() []core.RemoverEvent {
	return append([]core.RemoverEvent(nil), f.history...)
}
func (f *fakeRemover) ClearHistory() error { f.call("clear"); f.history = nil; return nil }

func bootRemover(t *testing.T, f *fakeRemover) Model {
	t.Helper()
	m := New(Options{ConfigResult: config.Load(filepath.Join(t.TempDir(), "c.yaml")), Monitor: &fakeMonitor{}, Remover: f, RemoverNative: true})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 130, Height: 40})
	m = drain(t, next.(Model), m.Init())
	return open(t, m, nav.ProgramRemover, "Programs")
}

func TestRemoverProgramsList(t *testing.T) {
	f := newFakeRemover()
	m := bootRemover(t, f)
	v := m.View()
	mustShow(t, v, "Acme Paint", "Old Tool", "Visual C++", "protected", "300 MB", "Jan 2, 2026", "4 programs", "Show (f)  All")
	p := leafOf(m, nav.ProgramRemover).(*screens.RemoverPrograms)
	m = press(t, m, "f")
	m = press(t, m, "f")
	m = press(t, m, "f")
	m = press(t, m, "f")
	if p.Filter() != "sys" {
		t.Fatalf("filter %q", p.Filter())
	}
	if v := m.View(); strings.Contains(v, "Acme Paint") || !strings.Contains(v, "Defender") {
		t.Errorf("System shows protected components only:\n%s", v)
	}
	m = press(t, m, "f")
	m = press(t, m, "enter")
	mustShow(t, m.View(), "Acme Paint", "Inno Setup", "Supports silent mode", `unins000.exe`, "It is open (paint.exe)")
	m = press(t, m, "esc")

	// The essential component can't be uninstalled at all.
	m = press(t, m, "/")
	m = typeText(t, m, "defender")
	m = press(t, m, "enter")
	m = press(t, m, "u")
	if m.Data().Remover.Flow != nil || !strings.Contains(m.Status().Text, "essential to Windows") {
		t.Errorf("blocked program: %+v", m.Status())
	}
}

func TestUninstallFlowEndToEnd(t *testing.T) {
	f := newFakeRemover()
	m := bootRemover(t, f)
	m = press(t, m, "u")
	ui := leafOf(m, nav.ProgramRemover).(*screens.RemoverPrograms).Flow()
	_ = m.View()
	if ui.Mode() != "quiet" {
		t.Errorf("silent is the default where the installer supports it, got %q", ui.Mode())
	}
	mustShow(t, m.View(), "Uninstall Acme Paint", "1 Mode", "Normal", "Silent", "Forced", "Leftover search depth", "● Moderate",
		"[x] Create a restore point first", "This program supports silent uninstall.")
	// ←/→ belong to the flow, not the tabs.
	m = press(t, m, "right")
	if m.Screen(nav.ProgramRemover).(*screens.Module).TabName() != "Programs" {
		t.Fatal("the flow must keep the keys")
	}
	m = press(t, m, "l")
	mustShow(t, m.View(), "● Advanced", "COM components")
	m = press(t, m, "l")
	m = press(t, m, "l")
	m = press(t, m, "enter")
	if !m.PreviewOpen() {
		t.Fatal("start previews first")
	}
	mustShow(t, m.View(), "Uninstall Acme Paint", "Creates a Windows restore point first", "Runs the official uninstaller silently", "Press r to go ahead")
	m = press(t, m, "enter")
	if f.Calls() != "" {
		t.Fatal("Enter must never confirm an uninstall")
	}
	m = press(t, m, "r")
	if !strings.HasPrefix(f.Calls(), "uninstall acme quiet") || f.opts.Level != "moderate" || !f.opts.RestorePoint {
		t.Fatalf("calls %q opts %+v", f.Calls(), f.opts)
	}
	fl := m.Data().Remover.Flow
	if fl == nil || fl.Step != screens.FlowReview {
		t.Fatalf("after the uninstaller the leftovers are reviewed: %+v", fl)
	}
	v := m.View()
	mustShow(t, v, "5 Review", "Folders", "Shortcuts", "Registry", "Your data", "Acme.lnk", "Only this program wrote here",
		"3 of 5 selected", "Everything goes to the")
	if ui.Selected() != 3 {
		t.Errorf("high-confidence items are chosen, never personal data or blocked ones: %d", ui.Selected())
	}
	// Blocked items can't be chosen: the Windows key is the fourth row
	// (folders, shortcuts, then registry).
	m = press(t, m, "down")
	m = press(t, m, "down")
	m = press(t, m, "down")
	m = press(t, m, " ")
	if ui.Selected() != 3 || !strings.Contains(m.Status().Text, "protected") {
		t.Error("a blocked item can't be selected")
	}
	m = press(t, m, "r")
	if !m.PreviewOpen() {
		t.Fatal("removing previews first")
	}
	mustShow(t, m.View(), "Move 3 leftovers to the quarantine", "Yes, for 14 days")
	m = press(t, m, "enter") // reversible: Enter confirms
	if got := f.removed["acme"]; len(got) != 3 {
		t.Fatalf("removed %v", f.removed)
	}
	fl = m.Data().Remover.Flow
	if fl.Step != screens.FlowDone || fl.Removed.OK != 3 {
		t.Fatalf("done: %+v", fl)
	}
	mustShow(t, m.View(), "Acme Paint: done", "Moved to the quarantine: 3 leftovers.", "Silent mode", "Press u to undo")
	m = press(t, m, "u")
	if !m.PreviewOpen() {
		t.Fatal("undo previews first")
	}
	m = press(t, m, "enter")
	if !strings.Contains(f.Calls(), "restore s-acme") || !m.Data().Remover.Flow.Undone {
		t.Errorf("undo: %q", f.Calls())
	}
	m = press(t, m, "enter")
	if m.Data().Remover.Flow != nil {
		t.Error("enter closes the flow")
	}
}

func TestForcedModeRules(t *testing.T) {
	f := newFakeRemover()
	m := bootRemover(t, f)
	// The protected runtime: forced is not offered.
	m = press(t, m, "/")
	m = typeText(t, m, "visual")
	m = press(t, m, "enter")
	m = press(t, m, "u")
	mustShow(t, m.View(), "Not available for protected components.", "Protected component.", "This installer does not support silent mode.")
	m = press(t, m, "3")
	if leafOf(m, nav.ProgramRemover).(*screens.RemoverPrograms).Flow().Mode() == "forced" {
		t.Error("forced can't be chosen for a protected component")
	}
	m = press(t, m, "esc")
	if m.Data().Remover.Flow != nil {
		t.Fatal("esc closes the flow")
	}
	m = press(t, m, "esc")

	// A broken uninstaller: forced, which skips it.
	m = press(t, m, "/")
	m = typeText(t, m, "old")
	m = press(t, m, "enter")
	m = press(t, m, "u")
	mustShow(t, m.View(), "The official uninstaller is missing or broken")
	m = press(t, m, "3")
	m = press(t, m, "enter")
	mustShow(t, m.View(), "Skips the official uninstaller", "review the leftovers carefully")
	m = press(t, m, "r")
	if !strings.Contains(f.Calls(), "uninstall old forced") {
		t.Errorf("calls %q", f.Calls())
	}
}

func TestStalledUninstallerAsks(t *testing.T) {
	f := newFakeRemover()
	f.stall = make(chan string, 1)
	m := bootRemover(t, f)
	m = press(t, m, "u")
	m = press(t, m, "enter")
	next, cmd := m.Update(key("r"))
	m = next.(Model)
	// Follow the job until the uninstaller stalls.
	for i := 0; i < 20 && (m.Data().Remover.Flow == nil || m.Data().Remover.Flow.Stalled == 0); i++ {
		msg := cmd()
		if b, ok := msg.(tea.BatchMsg); ok {
			for _, c := range b {
				if c != nil {
					if mm := c(); mm != nil {
						if _, tick := mm.(statusClearMsg); !tick {
							msg = mm
						}
					}
				}
			}
		}
		next, cmd = m.Update(msg)
		m = next.(Model)
	}
	fl := m.Data().Remover.Flow
	if fl == nil || fl.Stalled != 150 || fl.Step != screens.FlowUninstall {
		t.Fatalf("stall not shown: %+v", fl)
	}
	mustShow(t, m.View(), "Uninstalling silently", "has shown no activity for 2 minutes", "w: show window", "t: retry with windows", "x: stop waiting")
	m2, c2 := m.Update(key("w"))
	m = drain(t, m2.(Model), c2)
	m2, c2 = m.Update(key("x"))
	m = drain(t, m2.(Model), c2) // asks the uninstaller to stop
	m = drain(t, m, cmd)         // then the job ends
	if !strings.Contains(f.Calls(), "wait show") || !strings.Contains(f.Calls(), "wait stop") {
		t.Errorf("calls %q", f.Calls())
	}
	if m.Data().Remover.Flow != nil || !strings.Contains(m.Status().Text, "stopped waiting") {
		t.Errorf("stopping leaves it open and closes the flow: %+v", m.Status())
	}
}

func TestBatchUninstall(t *testing.T) {
	f := newFakeRemover()
	m := bootRemover(t, f)
	m = open(t, m, nav.ProgramRemover, "Batch")
	v := m.View()
	mustShow(t, v, "Acme Paint", "Old Tool", "2 protected not listed", "Silent when possible")
	if strings.Contains(v, "Visual C++") {
		t.Error("protected components are left out of batches")
	}
	m = press(t, m, "a")
	m = press(t, m, "u")
	mustShow(t, m.View(), "Uninstall 2 programs", "Uninstalls Acme Paint (silently)", "Uninstalls Old Tool (with its windows)", "Press r to go ahead")
	m = press(t, m, "r")
	if strings.Join(f.batchSeen, ",") != "acme,old" {
		t.Fatalf("batch %v", f.batchSeen)
	}
	mustShow(t, m.View(), "Uninstall queue", "Finished: 2 programs uninstalled", "10 leftovers to review")
	m = press(t, m, "enter")
	fl := m.Data().Remover.Flow
	if fl == nil || fl.Step != screens.FlowReview || len(fl.Scans) != 2 {
		t.Fatalf("one review of everything: %+v", fl)
	}
	mustShow(t, m.View(), "Leftovers from 2 programs", "6 of 10 selected")
	m = press(t, m, "r")
	m = press(t, m, "enter")
	if len(f.removed) != 2 {
		t.Errorf("each search is removed with its own key: %v", f.removed)
	}
}

func TestWatchedInstallQuarantineAndHistory(t *testing.T) {
	f := newFakeRemover()
	m := bootRemover(t, f)
	m = open(t, m, nav.ProgramRemover, "Watched install")
	mustShow(t, m.View(), "takes a snapshot of the system before you install", "The installs you watch will appear here")
	m = press(t, m, "n")
	m = typeText(t, m, "Plugin X")
	m = press(t, m, "enter")
	mustShow(t, m.View(), "Watching: Plugin X", "press f")
	m = press(t, m, "f")
	mustShow(t, m.View(), "Plugin X", "12 files and 3 keys recorded")
	m = press(t, m, "enter")
	fl := m.Data().Remover.Flow
	if fl == nil || fl.Step != screens.FlowReview || fl.Title != "Watched install: Plugin X" {
		t.Fatalf("a watched install's items are reviewed: %+v", fl)
	}
	m = press(t, m, "r")
	m = press(t, m, "enter")
	m = press(t, m, "enter")

	m = open(t, m, nav.ProgramRemover, "Quarantine")
	mustShow(t, m.View(), "kept here for 14 days", "● 14 days", "Acme Paint", "3 items", "14 days left")
	m = press(t, m, "p")
	if f.settings.QuarantineDays != 30 || !strings.Contains(m.Status().Text, "after 30 days") {
		t.Errorf("days: %+v %+v", f.settings, m.Status())
	}
	m = press(t, m, "enter")
	mustShow(t, m.View(), "Leftovers from Acme Paint", "u restores everything")
	m = press(t, m, " ")
	mustShow(t, m.View(), "1 item selected")
	m = press(t, m, "esc")
	m = press(t, m, "u")
	mustShow(t, m.View(), "Restore Acme Paint", "never overwritten")
	m = press(t, m, "enter")
	if !strings.Contains(f.Calls(), "restore s-trace:t1") || !strings.Contains(m.Status().Text, "everything put back in place") {
		t.Errorf("restore: %q %+v", f.Calls(), m.Status())
	}
	m = press(t, m, "d")
	mustShow(t, m.View(), "Delete Acme Paint from the quarantine", "Press r to go ahead")
	m = press(t, m, "enter")
	if strings.Contains(f.Calls(), "delete") {
		t.Fatal("Enter must never delete")
	}
	m = press(t, m, "r")
	if !strings.Contains(f.Calls(), "delete s-trace:t1") {
		t.Errorf("calls %q", f.Calls())
	}

	m = open(t, m, nav.ProgramRemover, "History")
	mustShow(t, m.View(), "At a glance", "Leftovers from Acme Paint", "leftovers to the quarantine")
	m = press(t, m, "c")
	m = press(t, m, "r")
	if !strings.Contains(f.Calls(), "clear") || !strings.Contains(m.View(), "No activity") {
		t.Errorf("clear: %q", f.Calls())
	}
}
