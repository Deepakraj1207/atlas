package tui

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/deepakraj1207/atlas/internal/config"
	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/nav"
)

func bootOverview(t *testing.T) (Model, *fakeOptimizer, *fakeJunk, *fakeStartup) {
	t.Helper()
	opt := &fakeOptimizer{}
	junk := &fakeJunk{opts: core.JunkOptions{Days: 7}, tempRoot: t.TempDir()}
	start := &fakeStartup{items: []core.StartupItem{
		{ID: "steam", Name: "Steam", Command: `"C:\Program Files (x86)\Steam\steam.exe" -silent`, Enabled: true, CanToggle: true},
		{ID: "vbs", Name: "Sync script", Command: `wscript.exe "C:\Users\me\sync.vbs"`, Enabled: true, CanToggle: true},
		{ID: "sec", Name: "Windows Security", Command: `C:\Windows\System32\SecurityHealthSystray.exe`, Enabled: true},
	}}
	m := New(Options{ConfigResult: config.Load(filepath.Join(t.TempDir(), "c.yaml")), Monitor: &fakeMonitor{}, Optimizer: opt, Junk: junk, Startup: start})
	m.exec = func(j core.TerminalJob, cb tea.ExecCallback) tea.Cmd {
		return func() tea.Msg { return cb(j.Run()) }
	}
	next, _ := m.Update(tea.WindowSizeMsg{Width: 130, Height: 45})
	return drain(t, next.(Model), m.Init()), opt, junk, start
}

func TestOverviewAnalyzesThenOptimizesEverything(t *testing.T) {
	m, opt, junk, start := bootOverview(t)
	m = open(t, m, nav.SuperOptimizer, "Overview")
	mustShow(t, m.View(), "[Overview]", "Not analyzed yet", "Analyze your PC to see what can be improved")
	if junk.scans != 0 || opt.reads != 0 {
		t.Fatal("the Overview analyzes only when asked")
	}
	if m.PreviewOpen() {
		t.Fatal("no preview for a read-only analysis")
	}

	m = press(t, m, "enter")
	if junk.scans != 1 || opt.reads != 1 || opt.perfReads != 1 {
		t.Fatalf("analysis read: junk %d services %d perf %d", junk.scans, opt.reads, opt.perfReads)
	}
	// StellarHub's calcScore: 100 − 8.4 GB×0.8 − (1 app×4 + 1 script×3) − 2 services×2 = 82.
	mustShow(t, m.View(), "82", "out of 100", "There is room to improve", "about 95 points", "What we found",
		"8.4 GB in 4 categories", "3 of 3 start when you sign in; 1 high-impact scripts", "Review",
		"2 services you don't use", "Power mode when plugged in: Balanced", "Could be better")
	if !strings.Contains(m.Status().Text, "Analysis complete: 82 out of 100") {
		t.Errorf("status %q", m.Status().Text)
	}

	// The plan: StellarHub's steps, each switchable.
	m = press(t, m, "o")
	mustShow(t, m.View(), "Here's what will happen", "Clean 6.1 GB of unneeded files", "Remove 1 apps from startup", "Steam",
		"Services: balanced profile", "2 services you don't use are set to manual or disabled", "Power mode when plugged in: best performance")
	m = press(t, m, "enter")
	mustShow(t, m.View(), "Optimize everything", "Deleted files can't be recovered")
	m = press(t, m, "enter")
	if junk.cleaned != nil {
		t.Fatal("Enter confirmed a plan that deletes files")
	}
	m = press(t, m, "r")
	if !slices.Equal(junk.cleaned, []string{"user_temp", "recycle", "brave"}) || !slices.Equal(start.sets, []bool{false}) ||
		!slices.Equal(opt.set, []string{"ac=best"}) || len(opt.applied) != 2 {
		t.Fatalf("cleaned %v startup %v perf %v services %v", junk.cleaned, start.sets, opt.set, opt.applied)
	}
	mustShow(t, m.View(), "Done · 3.2 GB freed", "3.2 GB freed", "1 apps removed from startup", "Best performance when plugged in", "Recorded services")
	if !strings.Contains(m.Status().Text, "Optimization finished: 3.2 GB freed") {
		t.Errorf("status %q", m.Status().Text)
	}

	// Undo puts back startup, the power mode and the services.
	m = press(t, m, "u")
	mustShow(t, m.View(), "Undo changes", "start with the computer again", "The services start as they did before")
	m = press(t, m, "enter")
	if !slices.Equal(start.sets, []bool{false, true}) || !slices.Equal(opt.set, []string{"ac=best", "ac=balanced"}) || opt.undone != 1 {
		t.Errorf("undo: startup %v perf %v services undone %d", start.sets, opt.set, opt.undone)
	}
	if !strings.Contains(m.Status().Text, "Changes undone. Deleted files can't be recovered.") {
		t.Errorf("status %q", m.Status().Text)
	}
}

func TestOverviewSkipsAdministratorStepsWithoutRights(t *testing.T) {
	m, opt, junk, _ := bootOverview(t)
	opt.blocked = "Changing how Windows services start needs administrator rights. Start ATLAS as administrator."
	m = open(t, m, nav.SuperOptimizer, "Overview")
	m = press(t, m, "enter")
	m = press(t, m, "o")
	mustShow(t, m.View(), "in normal mode some steps are skipped", "Administrator")
	m = press(t, m, "enter")
	mustShow(t, m.View(), "Services: balanced profile: skipped, it needs administrator rights")
	m = press(t, m, "r")
	if opt.applied != nil || junk.cleaned == nil {
		t.Errorf("services changed without rights %v; cleaned %v", opt.applied, junk.cleaned)
	}
	mustShow(t, m.View(), "Skipped: needs administrator rights")
}
