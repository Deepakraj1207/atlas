package tui

import (
	"context"
	"io"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/deepakraj1207/atlas/internal/config"
	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/nav"
)

type fakeOptimizer struct {
	reads, perfReads int
	applied          map[string]core.ServiceStart
	undone, records  int
	repairs          []string
	set              []string
	opened           string
	undo             int
	blocked          string
}

func (f *fakeOptimizer) Services(context.Context) (core.ServicesReport, error) {
	f.reads++
	return core.ServicesReport{Undo: f.undo, Blocked: f.blocked, Admin: f.blocked == "", Items: []core.OptService{
		{ID: "DiagTrack", Name: "Windows telemetry", Desc: "Sends usage and diagnostic data to Microsoft.", Units: []string{"DiagTrack"}, Running: true, Start: core.StartAuto, Balanced: core.StartDisabled, Maximum: core.StartDisabled},
		{ID: "WSearch", Name: "Search indexing", Desc: "Builds the index that makes file search instant.", Warn: "Searching for files from Start will be slower.", Units: []string{"WSearch"}, Running: true, Start: core.StartAuto, Delayed: true, Maximum: core.StartManual},
		{ID: "Fax", Name: "Fax", Desc: "Send and receive faxes.", Units: []string{"Fax"}, Start: core.StartManual, Balanced: core.StartDisabled, Maximum: core.StartDisabled},
	}}, nil
}

func (f *fakeOptimizer) step(action, label string) core.UpdateStep {
	return core.UpdateStep{Label: label, Action: action, Commands: []core.Command{{Program: "true"}}}
}

func (f *fakeOptimizer) ServicesSteps(_ context.Context, ch map[string]core.ServiceStart) ([]core.UpdateStep, error) {
	f.applied = ch
	var out []core.UpdateStep
	for id := range ch {
		out = append(out, f.step(core.ActionServices, id))
	}
	return out, nil
}

func (f *fakeOptimizer) UndoSteps(context.Context, string) ([]core.UpdateStep, error) {
	f.undone++
	return []core.UpdateStep{f.step(core.ActionUndo, "Putting back DiagTrack")}, nil
}

func (f *fakeOptimizer) Repairs() []core.RepairTool {
	return []core.RepairTool{
		{ID: "sfc", Title: "Check Windows files", Desc: "Looks for damaged system files.", When: "Odd errors.", Duration: "5 to 15 min", Command: "sfc /scannow", Admin: true},
		{ID: "net", Title: "Reset the network", Desc: "Fixes connections.", When: "Pages don't load.", Duration: "30 s", Command: "netsh winsock reset", Admin: true, Reboot: true, Warn: "This resets static IP and DNS settings."},
		{ID: "explorer", Title: "Restart File Explorer", Desc: "If the taskbar hangs.", When: "Start won't open.", Duration: "5 s", Command: "taskkill", Blocked: ""},
	}
}

func (f *fakeOptimizer) RepairSteps(id string) ([]core.UpdateStep, error) {
	f.repairs = append(f.repairs, id)
	return []core.UpdateStep{f.step(core.ActionRepair, id)}, nil
}

type fakeJob struct {
	steps   []core.UpdateStep
	results []core.StepResult
}

func (j *fakeJob) Run() error {
	for _, s := range j.steps {
		j.results = append(j.results, core.StepResult{Step: s, Status: core.StepDone})
	}
	return nil
}
func (j *fakeJob) SetStdin(io.Reader)                                {}
func (j *fakeJob) SetStdout(io.Writer)                               {}
func (j *fakeJob) SetStderr(io.Writer)                               {}
func (j *fakeJob) Results() []core.StepResult                        { return j.results }
func (f *fakeOptimizer) NewJob(s []core.UpdateStep) core.TerminalJob { return &fakeJob{steps: s} }

func (f *fakeOptimizer) Record(_ context.Context, r []core.StepResult) (string, error) {
	f.records++
	return "Recorded " + r[0].Step.Action, nil
}

func (f *fakeOptimizer) Perf(context.Context) (core.PerfState, error) {
	f.perfReads++
	on, off := true, false
	return core.PerfState{AC: "balanced", DC: "efficiency", Plugged: true, HasBattery: true, Visual: "auto", GameMode: &on, HAGS: &off, Admin: false,
		Background: []core.BackgroundApp{{ID: "Microsoft.Photos", Name: "Photos", Mode: "opt"}}}, nil
}

func (f *fakeOptimizer) SetPerf(_ context.Context, k, v string) (string, error) {
	f.set = append(f.set, k+"="+v)
	return "Changed " + k + ".", nil
}
func (f *fakeOptimizer) RestorePoint(context.Context, string) error { return nil }
func (f *fakeOptimizer) OpenSettings(p string) error {
	f.opened = p
	return nil
}

func bootOptimizer(t *testing.T, f *fakeOptimizer) Model {
	t.Helper()
	m := New(Options{ConfigResult: config.Load(filepath.Join(t.TempDir(), "c.yaml")), Monitor: &fakeMonitor{}, Optimizer: f})
	m.exec = func(j core.TerminalJob, cb tea.ExecCallback) tea.Cmd {
		return func() tea.Msg { return cb(j.Run()) }
	}
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	return drain(t, next.(Model), m.Init())
}

func TestOptimizerServices(t *testing.T) {
	f := &fakeOptimizer{}
	m := bootOptimizer(t, f)
	if f.reads != 0 {
		t.Fatal("services read before the tab was opened")
	}
	m = open(t, m, nav.SuperOptimizer, "Services")
	if f.reads != 1 {
		t.Fatalf("opening Services reads them once: %d", f.reads)
	}
	mustShow(t, m.View(), "[Services]", "● No changes", "Running now 2 · Pending changes 0", "Services · 3 that can be adjusted safely",
		"› Windows telemetry", "Running", "Automatic", "Sends usage and diagnostic data", "Automatic (delayed)")

	// Balanced: telemetry and fax off; indexing stays.
	m = press(t, m, "p")
	mustShow(t, m.View(), "● Balanced", "Pending changes 2", "Automatic → ", "Disabled")
	m = press(t, m, "a")
	if !m.PreviewOpen() {
		t.Fatal("a should preview the change")
	}
	mustShow(t, m.View(), "Change how 2 services start", "Windows telemetry: Automatic → Disabled, and it is stopped now", "Fax: Manual → Disabled", "Undo (u)")
	m = press(t, m, "enter")
	if len(f.applied) != 2 || f.applied["DiagTrack"] != core.StartDisabled || f.records != 1 || f.reads != 2 {
		t.Fatalf("applied %v, records %d, reads %d", f.applied, f.records, f.reads)
	}
	mustShow(t, m.View(), "● No changes", "Pending changes 0")

	// Space switches one service; v shows only the changed ones.
	m = press(t, m, "down")
	m = press(t, m, " ")
	mustShow(t, m.View(), "Pending changes 1", "Searching for files from Start will be slower.")
	m = press(t, m, "v")
	m = press(t, m, "v")
	mustShow(t, m.View(), "Showing changed", "Search indexing")
	if strings.Contains(m.View(), "Windows telemetry") {
		t.Error("the changed filter shows unchanged services")
	}
	m = press(t, m, " ") // back to how it was
	mustShow(t, m.View(), "No services with changes")

	// Undo, once there is something saved.
	f.undo = 1
	m = press(t, m, "s")
	m = press(t, m, "u")
	mustShow(t, m.View(), "Put services back")
	m = press(t, m, "enter")
	if f.undone != 1 || f.records != 2 {
		t.Errorf("undo %d, records %d", f.undone, f.records)
	}
}

func TestOptimizerServicesBlocked(t *testing.T) {
	f := &fakeOptimizer{blocked: "Changing how Windows services start needs administrator rights. Start ATLAS as administrator."}
	m := bootOptimizer(t, f)
	m = open(t, m, nav.SuperOptimizer, "Services")
	mustShow(t, m.View(), "needs administrator rights")
	m = press(t, m, "p")
	m = press(t, m, "a")
	if m.PreviewOpen() || f.applied != nil || !strings.Contains(m.Status().Text, "administrator") {
		t.Errorf("blocked: preview %v, applied %v, status %q", m.PreviewOpen(), f.applied, m.Status().Text)
	}
}

func TestOptimizerRepair(t *testing.T) {
	f := &fakeOptimizer{}
	m := bootOptimizer(t, f)
	m = open(t, m, nav.SuperOptimizer, "Repair")
	mustShow(t, m.View(), "[Repair]", "Tools · 3", "› Check Windows files", "5 to 15 min", "When to use it: Odd errors.", "Needs: Administrator rights", "Runs: sfc /scannow")
	m = press(t, m, "enter")
	mustShow(t, m.View(), "Check Windows files", "live")
	reads := f.reads
	m = press(t, m, "enter")
	if len(f.repairs) != 1 || f.repairs[0] != "sfc" || f.records != 1 {
		t.Fatalf("repairs %v records %d", f.repairs, f.records)
	}
	if f.reads != reads {
		t.Error("a repair doesn't read the services again")
	}
	// The network reset erases settings: Enter doesn't confirm it.
	m = press(t, m, "down")
	m = press(t, m, "enter")
	mustShow(t, m.View(), "This resets static IP and DNS settings.")
	m = press(t, m, "enter")
	if len(f.repairs) != 1 || !m.PreviewOpen() {
		t.Fatal("Enter confirmed the network reset")
	}
	m = press(t, m, "r")
	if len(f.repairs) != 2 || f.repairs[1] != "net" {
		t.Errorf("r runs it: %v", f.repairs)
	}
}

func TestOptimizerPerformance(t *testing.T) {
	f := &fakeOptimizer{}
	m := bootOptimizer(t, f)
	m = open(t, m, nav.SuperOptimizer, "Performance")
	if f.perfReads != 1 {
		t.Fatalf("perf reads: %d", f.perfReads)
	}
	mustShow(t, m.View(), "[Performance]", "not ours", "Power mode", "› Plugged in", "[Balanced]", "On battery", "[Efficiency]",
		"Visual effects", "[Let Windows choose]", "Game Mode", "GPU scheduling", "Background apps", "Photos", "[Power optimized]")
	m = press(t, m, " ")
	mustShow(t, m.View(), "Power mode: Best performance", "Plugged in changes from Balanced to Best performance")
	m = press(t, m, "enter")
	if len(f.set) != 1 || f.set[0] != "ac=best" || f.perfReads != 2 {
		t.Fatalf("set %v reads %d", f.set, f.perfReads)
	}
	m = press(t, m, "o")
	if f.opened != "ms-settings:powersleep" {
		t.Errorf("o opens Settings: %q", f.opened)
	}
	// GPU scheduling needs administrator: it says so and changes nothing.
	for range 4 {
		m = press(t, m, "down")
	}
	mustShow(t, m.View(), "› GPU scheduling")
	m = press(t, m, " ")
	if m.PreviewOpen() || len(f.set) != 1 || !strings.Contains(m.Status().Text, "administrator") {
		t.Errorf("hags without admin: %v %q", f.set, m.Status().Text)
	}
}
