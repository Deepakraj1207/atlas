package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/deepakraj1207/atlas/internal/analysis"
	"github.com/deepakraj1207/atlas/internal/cleanup"
	"github.com/deepakraj1207/atlas/internal/config"
	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/database"
	"github.com/deepakraj1207/atlas/internal/inventory"
	"github.com/deepakraj1207/atlas/internal/tui/components"
	"github.com/deepakraj1207/atlas/internal/tui/nav"
	"github.com/deepakraj1207/atlas/internal/tui/screens"
)

// analysisSource is a test double; its data is test data only.
type analysisSource struct {
	id    string
	in    analysis.Input
	err   error
	block chan struct{}
}

func (s analysisSource) ID() string     { return s.id }
func (s analysisSource) Label() string  { return "Data " + s.id }
func (s analysisSource) Detail() string { return "test" }
func (s analysisSource) Read(ctx context.Context) (analysis.Input, error) {
	if s.block != nil {
		select {
		case <-s.block:
		case <-ctx.Done():
			return analysis.Input{}, ctx.Err()
		}
	}
	return s.in, s.err
}

func runtimeItems() []core.SoftwareItem {
	reg := inventory.SourceRegistry
	return []core.SoftwareItem{
		{Name: "Python 3.8.10 (64-bit)", Version: "3.8.10", Source: reg, Kind: core.KindApp},
		{Name: "Git", Version: "2.44.0", Source: reg, Kind: core.KindApp},
		{Name: "git", Version: "2.45.1", Source: "scoop", Kind: core.KindApp},
		{Name: "Editor", Version: "1.0", Source: reg, Kind: core.KindApp},
	}
}

func bootAnalysis(t *testing.T, items []core.SoftwareItem, sources ...analysis.Source) Model {
	t.Helper()
	db, err := database.Open(context.Background(), filepath.Join(t.TempDir(), "atlas.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	inv := inventory.NewService([]core.Scanner{testScanner{id: "one", items: items}}, db, nil, nil)
	ana := analysis.NewService(sources, db, nil, false)
	cln := cleanup.NewService(cleanup.Config{}, db, nil) // analysis is offered from Cleanup
	m := New(Options{ConfigResult: config.Load(filepath.Join(t.TempDir(), "c.yaml")), Inventory: inv, Analysis: ana, Cleanup: cln, DBPath: "test.db"})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	return drain(t, next.(Model), m.Init())
}

// analyzeFromHome analyzes from Super Optimizer › Cleanup, where analysis
// lives now, and comes back Home.
func analyzeFromHome(t *testing.T, m Model) Model {
	t.Helper()
	m = open(t, m, nav.SuperOptimizer, "Cleanup")
	m = press(t, m, "a")
	if !m.PreviewOpen() || !strings.Contains(m.View(), "Analyze your software") || !strings.Contains(m.View(), "Analysis only reads information") {
		t.Fatalf("analysis must preview first:\n%s", m.View())
	}
	m = press(t, m, "enter")
	return press(t, m, "1")
}

func TestAnalysisNeedsAScanFirst(t *testing.T) {
	m := bootAnalysis(t, runtimeItems())
	m = open(t, m, nav.SuperOptimizer, "Cleanup")
	if !strings.Contains(m.View(), "Scan your system and analyze it to get suggestions") {
		t.Errorf("Cleanup should ask for a scan first:\n%s", m.View())
	}
	m = press(t, m, "a")
	if !strings.Contains(m.View(), "Not available: there is no software list to analyze yet") {
		t.Errorf("analyze preview should explain it needs a scan:\n%s", m.View())
	}
	m = press(t, m, "enter")
	if m.Analyzing() {
		t.Error("an unavailable analysis must not start")
	}
}

func TestAnalysisFlowAcrossScreens(t *testing.T) {
	m := scanFromHome(t, bootAnalysis(t, runtimeItems()))
	if !strings.Contains(dashboardText(m), "— runtimes") || !strings.Contains(strings.Join(screens.NextSteps(m.ctx()), "\n"), "Press a in Super Optimizer › Cleanup (8)") {
		t.Error("Home should invite an analysis after a scan")
	}
	m = analyzeFromHome(t, m)
	if m.Analyzing() {
		t.Fatal("analysis should have finished")
	}
	if st := m.Status(); st.Kind != components.StatusWarning || !strings.Contains(st.Text, "Analysis complete: 1 needs attention, 2 worth knowing. Suggestions to remove are in Super Optimizer › Cleanup (8).") {
		t.Errorf("status = %+v", st)
	}
	steps := screens.NextSteps(m.ctx())
	if !strings.HasPrefix(steps[0], "Analysis suggests removing 2 apps") {
		t.Errorf("Home should say what analysis suggests, first: %v", steps)
	}

	m = open(t, m, nav.SuperOptimizer, "Cleanup")
	mustShow(t, m.View(), "Suggested by analysis", "Git 2.44.0", "installed more than once")

	m = open(t, m, nav.ScheduledTasks, "Log")
	if !strings.Contains(m.View(), "Analyzed your software") {
		t.Error("analysis should be in the log")
	}
}

func TestStaleAnalysisAndClearing(t *testing.T) {
	m := scanFromHome(t, bootAnalysis(t, runtimeItems()))
	m = analyzeFromHome(t, m)
	m = scanFromHome(t, m) // the list changes after the analysis
	if !m.Data().AnalysisStale() {
		t.Error("AnalysisStale should be true")
	}
	m = open(t, m, nav.SuperOptimizer, "Cleanup")
	if !strings.Contains(m.View(), "press a to refresh these") {
		t.Errorf("a stale analysis should say so:\n%s", m.View())
	}
	m = press(t, m, ",")
	for i := 0; i < 4; i++ {
		m = press(t, m, "down")
	}
	m = press(t, m, "enter")
	if !strings.Contains(m.View(), "Analysis results based on the list are removed too") {
		t.Errorf("clear preview should mention the analysis:\n%s", m.View())
	}
	m = press(t, m, "enter")
	if m.Data().Analysis != nil {
		t.Error("clearing the list must clear the analysis")
	}
}

func TestAnalysisCanBeStopped(t *testing.T) {
	block := make(chan struct{})
	defer close(block)
	m := scanFromHome(t, bootAnalysis(t, runtimeItems(), analysisSource{id: "slow", block: block}))
	next, _ := m.Update(screens.StartAnalysisMsg{})
	m = next.(Model)
	if !m.Analyzing() || !strings.Contains(m.View(), "Analyzing your software") {
		t.Fatal("analysis should be running and visible")
	}
	next, _ = m.Update(screens.StartScanMsg{})
	m = next.(Model)
	if m.Scanning() {
		t.Error("no scan during an analysis")
	}
	next, _ = m.Update(key("x"))
	m = next.(Model)
	m = drain(t, m, listen(m.analysis.events))
	if m.Analyzing() || !strings.Contains(m.Status().Text, "Analysis stopped") || m.Data().Analysis != nil {
		t.Errorf("stopped analysis: status %+v, saved %v", m.Status(), m.Data().Analysis != nil)
	}
}

func writeFile(p, body string) error { return os.WriteFile(p, []byte(body), 0o644) }
