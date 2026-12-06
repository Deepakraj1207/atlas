package tui

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/routines"
	"github.com/deepakraj1207/atlas/internal/tui/nav"
	"github.com/deepakraj1207/atlas/internal/tui/screens"
)

// fakeAutopilot keeps routines in memory and records what ran.
type fakeAutopilot struct {
	mu      sync.Mutex
	rs      []core.Routine
	n       core.NotifySettings
	log     []core.RunEntry
	decs    []core.Decision
	st      core.AutopilotStatus
	ran     []string
	decided []string
	saves   int
}

func newFakeAutopilot() *fakeAutopilot {
	return &fakeAutopilot{n: routines.DefaultNotifySettings(), st: core.AutopilotStatus{Engine: "here"}}
}

func (f *fakeAutopilot) Routines() ([]core.Routine, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]core.Routine(nil), f.rs...), nil
}
func (f *fakeAutopilot) SaveRoutines(rs []core.Routine) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rs = append([]core.Routine(nil), rs...)
	f.saves++
	return nil
}
func (f *fakeAutopilot) Notify() core.NotifySettings { return f.n }
func (f *fakeAutopilot) SaveNotify(n core.NotifySettings) error {
	f.n = n
	return nil
}
func (f *fakeAutopilot) Log() []core.RunEntry       { return append([]core.RunEntry(nil), f.log...) }
func (f *fakeAutopilot) ClearLog() error            { f.log = nil; return nil }
func (f *fakeAutopilot) Decisions() []core.Decision { return append([]core.Decision(nil), f.decs...) }
func (f *fakeAutopilot) Dismiss(id string) error {
	for i, d := range f.decs {
		if d.ID == id {
			f.decs = append(f.decs[:i], f.decs[i+1:]...)
			break
		}
	}
	return nil
}
func (f *fakeAutopilot) entry(rid, name string) core.RunEntry {
	return core.RunEntry{ID: "e" + rid, RID: rid, When: time.Now(), Name: name, St: "ok", Manual: true, Res: []string{"all done"},
		Steps: []core.RunStep{{Kind: "ok", Text: "Cleaned 1.2 GB"}}}
}
func (f *fakeAutopilot) Run(ctx context.Context, rid string, progress func(core.RunProgress)) (core.RunEntry, error) {
	progress(core.RunProgress{RID: rid, Step: 1, Total: 1, Text: "Step 1 of 1"})
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ran = append(f.ran, rid)
	name := rid
	for _, r := range f.rs {
		if r.ID == rid {
			name = r.Name
		}
	}
	e := f.entry(rid, name)
	f.log = append([]core.RunEntry{e}, f.log...)
	return e, nil
}
func (f *fakeAutopilot) RunDecision(ctx context.Context, id string, progress func(core.RunProgress)) (core.RunEntry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.decided = append(f.decided, id)
	for i, d := range f.decs {
		if d.ID == id {
			f.decs = append(f.decs[:i], f.decs[i+1:]...)
			e := f.entry(d.RID, d.Name)
			f.log = append([]core.RunEntry{e}, f.log...)
			return e, nil
		}
	}
	return core.RunEntry{}, nil
}
func (f *fakeAutopilot) Check(ctx context.Context, r core.Routine) core.CheckResult {
	res := core.CheckResult{CondsOK: true}
	for _, a := range r.Acts {
		res.Acts = append(res.Acts, core.CheckLine{OK: true, Text: routines.Say("a", a), Changes: routines.Changes(a)})
	}
	return res
}
func (f *fakeAutopilot) Status() core.AutopilotStatus        { return f.st }
func (f *fakeAutopilot) Drives(ctx context.Context) []string { return []string{routines.DefaultDrive} }
func (f *fakeAutopilot) SetStartup(ctx context.Context, on bool) error {
	f.st.Startup = on
	return nil
}
func (f *fakeAutopilot) Engine(ctx context.Context) {}

// routine makes a routine from a template, on.
func routine(name string, acts ...string) core.Routine {
	r := routines.New(name)
	r.Triggers = []core.RoutineItem{routines.NewItem("t", "daily")}
	for _, a := range acts {
		r.Acts = append(r.Acts, routines.NewItem("a", a))
	}
	return r
}

// recorded is ATLAS's activity as text: title, outcome, summary and
// technical details. The Activity History screen is gone, but everything
// is still recorded.
func recorded(m Model) string {
	words := map[core.Outcome]string{core.OutcomeSuccess: "Done", core.OutcomePartial: "Partly done", core.OutcomeFailed: "Failed",
		core.OutcomeCancelled: "Cancelled", core.OutcomeStarted: "Unfinished"}
	var b strings.Builder
	for _, a := range m.Data().Activity {
		b.WriteString(a.Title + " | " + words[a.Outcome] + " | " + a.Summary + " | " + a.Details + "\n")
	}
	return b.String()
}

func TestRoutinesEmptyAndTemplates(t *testing.T) {
	m, f := bootMore(t)
	m = open(t, m, nav.ScheduledTasks, "Routines")
	mustShow(t, m.View(), "Scheduled Tasks", "No routines yet", "Routines run while ATLAS is open")
	m = press(t, m, "n")
	mustShow(t, m.View(), "Start a routine", "Blank routine", "Weekly maintenance", "Night mode")
	// The picker takes the keys: "-" doesn't leave the module.
	m = press(t, m, "-")
	if m.Section() != nav.ScheduledTasks {
		t.Fatal("the template picker let a shortcut through")
	}
	m = press(t, m, "down")
	m = press(t, m, "enter")
	mustShow(t, m.View(), "Editing a routine", "Weekly maintenance")
	if f.ap.saves != 0 {
		t.Fatal("nothing is saved before s")
	}
	m = press(t, m, "s")
	rs, _ := f.ap.Routines()
	if len(rs) != 1 || rs[0].Name != "Weekly maintenance" || len(rs[0].Acts) != 4 {
		t.Fatalf("saved %+v", rs)
	}
	mustShow(t, m.View(), "YOUR ROUTINES", "Weekly maintenance")
	if !strings.Contains(m.Status().Text, "is saved") {
		t.Errorf("status = %+v", m.Status())
	}
}

func TestRoutineRunNeedsRWhenItChangesThePC(t *testing.T) {
	m, f := bootMore(t)
	f.ap.rs = []core.Routine{routine("Tidy up", "clean", "drvScan")}
	m = open(t, m, nav.ScheduledTasks, "Routines")
	m = press(t, m, "s")
	m = press(t, m, "r")
	if !m.PreviewOpen() {
		t.Fatal("running a routine needs a preview")
	}
	mustShow(t, m.View(), "Run “Tidy up” now")
	m = press(t, m, "enter")
	if len(f.ap.ran) != 0 {
		t.Fatal("Enter ran a routine that changes the PC")
	}
	m = press(t, m, "r")
	if len(f.ap.ran) != 1 {
		t.Fatalf("r didn't run it: %v", f.ap.ran)
	}
	if !strings.Contains(m.Status().Text, "“Tidy up” finished") {
		t.Errorf("status = %+v", m.Status())
	}
	m = open(t, m, nav.ScheduledTasks, "Log")
	m = press(t, m, "s")
	mustShow(t, m.View(), "Tidy up")
	m = press(t, m, "enter")
	mustShow(t, m.View(), "Cleaned 1.2 GB", "you ran it")
}

func TestReadOnlyRoutineConfirmsWithEnter(t *testing.T) {
	m, f := bootMore(t)
	f.ap.rs = []core.Routine{routine("Look around", "drvScan")}
	m = open(t, m, nav.ScheduledTasks, "Routines")
	m = press(t, m, "s")
	m = press(t, m, "r")
	mustShow(t, m.View(), "Every step only reads")
	m = press(t, m, "enter")
	if len(f.ap.ran) != 1 {
		t.Fatal("a read-only routine runs with Enter")
	}
}

func TestPreparedStepsWaitForYou(t *testing.T) {
	m, f := bootMore(t)
	r := routine("Night mode", "clean")
	f.ap.rs = []core.Routine{r}
	f.ap.decs = []core.Decision{{ID: "d1", RID: r.ID, Name: r.Name, When: time.Now(), Reason: "it changes the PC", Acts: r.Acts},
		{ID: "d2", RID: r.ID, Name: r.Name, When: time.Now(), Acts: r.Acts}}
	m = open(t, m, nav.ScheduledTasks, "Routines")
	m = press(t, m, "s")
	mustShow(t, m.View(), "Waiting for you (2)", "Nothing was")
	m = press(t, m, "enter")
	mustShow(t, m.View(), "Run what “Night mode” prepared")
	m = press(t, m, "enter")
	if len(f.ap.decided) != 0 {
		t.Fatal("Enter ran prepared steps that change the PC")
	}
	m = press(t, m, "r")
	if len(f.ap.decided) != 1 || f.ap.decided[0] != "d1" {
		t.Fatalf("ran %v", f.ap.decided)
	}
	mustShow(t, m.View(), "Waiting for you (1)")
	m = press(t, m, "x")
	if len(f.ap.decs) != 0 || len(f.ap.ran)+len(f.ap.decided) != 1 {
		t.Fatal("x forgets without running")
	}
	if strings.Contains(m.View(), "Waiting for you") {
		t.Error("the forgotten decision is still shown")
	}
}

func TestRoutineToggleDuplicatePauseDelete(t *testing.T) {
	m, f := bootMore(t)
	f.ap.rs = []core.Routine{routine("Tidy up", "clean")}
	m = open(t, m, nav.ScheduledTasks, "Routines")
	m = press(t, m, "s")
	m = press(t, m, " ")
	if f.ap.rs[0].On {
		t.Fatal("space didn't turn it off")
	}
	mustShow(t, m.View(), "Off")
	m = press(t, m, "d")
	if len(f.ap.rs) != 2 || f.ap.rs[1].Name != "Tidy up (copy)" || f.ap.rs[1].On {
		t.Fatalf("duplicate: %+v", f.ap.rs)
	}
	m = press(t, m, "p")
	if f.ap.rs[1].PausedUntil == "" {
		t.Fatal("p didn't pause it")
	}
	m = press(t, m, "x")
	if !m.PreviewOpen() {
		t.Fatal("deleting needs a preview")
	}
	m = press(t, m, "enter")
	if len(f.ap.rs) != 2 {
		t.Fatal("Enter deleted a routine")
	}
	m = press(t, m, "r")
	if len(f.ap.rs) != 1 || f.ap.rs[0].Name != "Tidy up" {
		t.Fatalf("after delete: %+v", f.ap.rs)
	}
}

func TestRoutinesStartWithThePC(t *testing.T) {
	m, f := bootMore(t)
	m = open(t, m, nav.ScheduledTasks, "Routines")
	mustShow(t, m.View(), "b: start with the PC")
	m = press(t, m, "b")
	if !m.PreviewOpen() {
		t.Fatal("starting with the PC needs a preview")
	}
	m = press(t, m, "enter")
	if !f.ap.st.Startup {
		t.Fatal("not turned on")
	}
	mustShow(t, m.View(), "they start with the PC")
}

func TestRoutinesCalendarNotifyAndLog(t *testing.T) {
	m, f := bootMore(t)
	f.ap.rs = []core.Routine{routine("Tidy up", "clean")}
	f.ap.log = []core.RunEntry{f.ap.entry("x", "Old run")}
	m = open(t, m, nav.ScheduledTasks, "Calendar")
	m = press(t, m, "s")
	mustShow(t, m.View(), "Tidy up")
	m = open(t, m, nav.ScheduledTasks, "Notifications")
	before := f.ap.n.Toast
	m = press(t, m, "down")
	m = press(t, m, "enter")
	if f.ap.n.Toast == before {
		t.Error("the notification setting wasn't saved")
	}
	m = open(t, m, nav.ScheduledTasks, "Log")
	mustShow(t, m.View(), "Old run")
	m = press(t, m, "c")
	m = press(t, m, "enter")
	if len(f.ap.log) == 0 {
		t.Fatal("Enter cleared the log")
	}
	m = press(t, m, "r")
	if len(f.ap.log) != 0 {
		t.Fatal("r didn't clear the log")
	}
}

// Messages name what failed rather than pointing to a log screen.
func TestFailuresAreNamedInPlace(t *testing.T) {
	got := failedSteps([]core.StepResult{
		{Step: core.UpdateStep{Label: "Firefox"}, Status: core.StepFailed, ExitCode: 1},
		{Step: core.UpdateStep{Manager: "winget"}, Status: core.StepStopped},
		{Step: core.UpdateStep{Label: "Done one"}, Status: core.StepDone},
	})
	if got != "Firefox (exit code 1), winget (stopped)" {
		t.Errorf("failedSteps = %q", got)
	}
	src := []core.SourceResult{{Label: "winget", Status: core.SourceFailed, Message: "Took longer than 30s and was stopped"},
		{Label: "Scoop", Status: core.SourceFailed, Message: "Couldn't be read"}, {Label: "OK", Status: core.SourceOK}}
	if got := screens.FailedSources(src); got != "winget (Took longer than 30s and was stopped) and Scoop" {
		t.Errorf("FailedSources = %q", got)
	}
}
