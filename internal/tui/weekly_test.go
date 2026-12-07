package tui

import (
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/deepakraj1207/atlas/internal/config"
	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/nav"
	"github.com/deepakraj1207/atlas/internal/tui/screens"
)

type fakeWeekly struct {
	r         *core.WeeklyReport
	dismissed []string
}

func (f *fakeWeekly) Latest() (core.WeeklyReport, bool) {
	if f.r == nil {
		return core.WeeklyReport{}, false
	}
	return *f.r, true
}

func (f *fakeWeekly) Dismiss(id string) bool {
	f.dismissed = append(f.dismissed, id)
	if f.r != nil && f.r.ID == id {
		f.r.Seen = true
		return true
	}
	return false
}

func sampleWeek() *core.WeeklyReport {
	return &core.WeeklyReport{ID: "2026-W48", From: "2026-11-23", To: "2026-11-29",
		Lines:  []core.WeeklyLine{{K: "freed", GB: 4.2}, {K: "upd", Apps: 6, Drv: 1}, {K: "rm", N: 2}, {K: "fixed", N: 3}, {K: "runs", N: 5}},
		Health: &core.WeeklyHealth{Level: "ok"}, Tip: &core.WeeklyTip{K: "junk", GB: 2.6}}
}

func bootWeekly(t *testing.T, wk *fakeWeekly) (Model, *fakeAutopilot) {
	t.Helper()
	ap := newFakeAutopilot()
	m := New(Options{ConfigResult: config.Load(filepath.Join(t.TempDir(), "c.yaml")), Version: "test", Weekly: wk, Autopilot: ap})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	return drain(t, next.(Model), m.Init()), ap
}

func TestWeeklySheetAndItsTip(t *testing.T) {
	wk := &fakeWeekly{r: sampleWeek()}
	m, _ := bootWeekly(t, wk)
	if strings.Contains(m.Status().Text, "Your week") {
		t.Fatal("a report made before this start was announced")
	}
	m = press(t, m, "ctrl+k")
	m = typeText(t, m, "weekly")
	mustShow(t, m.View(), "Open the last weekly report")
	m = press(t, m, "enter")
	mustShow(t, m.View(), "Your week", "23 Nov – 29 Nov", "Freed 4.2 GB of space.", "Updated 6 apps and 1 driver.",
		"Removed 2 programs.", "Fixed 3 problems.", "Scheduled tasks ran 5 times.", "Health: steady.",
		"About 2.6 GB can be cleaned.", "Clean up", "Don’t send weekly reports")
	m = press(t, m, "enter") // the tip's button
	if m.more.wkSheet != nil || m.Section() != nav.SuperOptimizer || m.Screen(nav.SuperOptimizer).(*screens.Module).TabName() != "Cleanup" {
		t.Fatalf("the tip went to %v", m.Section())
	}
	if strings.Join(wk.dismissed, ",") != "2026-W48" {
		t.Fatalf("dismissed %v", wk.dismissed)
	}
}

func TestWeeklyNewReportAndTurningOff(t *testing.T) {
	wk := &fakeWeekly{}
	m, ap := bootWeekly(t, wk)
	m = drain(t, m, func() tea.Msg { return screens.OpenWeeklyMsg{} })
	if !strings.Contains(m.Status().Text, "no weekly report yet") {
		t.Fatalf("status %q", m.Status().Text)
	}
	m = press(t, m, "ctrl+k")
	m = typeText(t, m, "weekly report")
	if strings.Contains(m.View(), "Open the last weekly report") {
		t.Error("the palette offers a report that doesn't exist")
	}
	m = press(t, m, "esc")

	// A quiet week arrives while ATLAS is open.
	wk.r = &core.WeeklyReport{ID: "2026-W49", From: "2026-11-30", To: "2026-12-06", Tip: &core.WeeklyTip{K: "routines"}}
	m = drain(t, m, func() tea.Msg { return wkTickMsg{} })
	if !strings.Contains(m.Status().Text, "Your week with ATLAS is ready") {
		t.Fatalf("status %q", m.Status().Text)
	}
	m = drain(t, m, func() tea.Msg { return screens.OpenWeeklyMsg{} })
	mustShow(t, m.View(), "A quiet week: nothing needed your attention.", "ATLAS can clean up every week by itself.", "Set it up")
	m = press(t, m, "d")
	if ap.n.Weekly || m.data.Weekly.On || m.more.wkSheet != nil {
		t.Fatal("d didn't turn the reports off")
	}
	if !strings.Contains(m.Status().Text, "turn them on again in Settings › General") {
		t.Fatalf("status %q", m.Status().Text)
	}
	// Settings › General turns them on again.
	m = toSetting(t, m, "General", "weekly")
	mustShow(t, m.View(), "Weekly report", "how your PC’s health is trending")
	m = press(t, m, "enter")
	if !ap.n.Weekly || m.Status().Text != "Weekly report on (saved)" {
		t.Fatalf("on %v, status %q", ap.n.Weekly, m.Status().Text)
	}
}

func TestWeeklyTexts(t *testing.T) {
	cases := map[string]core.WeeklyLine{
		"Updated 1 app.":               {K: "upd", Apps: 1},
		"Updated 3 drivers.":           {K: "upd", Drv: 3},
		"Updated 1 app and 2 drivers.": {K: "upd", Apps: 1, Drv: 2},
		"Removed 1 program.":           {K: "rm", N: 1},
		"Scheduled tasks ran once.":    {K: "runs", N: 1},
	}
	for want, l := range cases {
		if got := screens.WeeklyLineText(l); got != want {
			t.Errorf("%+v: %q, want %q", l, got, want)
		}
	}
	h := &core.WeeklyHealth{Level: "warn", Text: "Health: one thing to look at. Startup is slower."}
	if screens.WeeklyHealthText(h, &core.WeeklyTip{K: "alert"}) != "Health: one thing to look at." || screens.WeeklyHealthText(h, nil) != h.Text {
		t.Error("health line")
	}
}
