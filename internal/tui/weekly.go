package tui

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/components"
	"github.com/deepakraj1207/atlas/internal/tui/nav"
	"github.com/deepakraj1207/atlas/internal/tui/screens"
)

// The weekly report's controller (StellarHub's ui/js/weekly.js, GPL-3.0):
// the status line when a new report is ready, the sheet (Home › Recently or
// the palette), the tip's button, "Don't send weekly reports" and the
// switch in Settings › General. Scheduled Tasks' loop makes the reports.

// weeklyTickEvery is how often ATLAS looks for a new report; 0 in tests.
var weeklyTickEvery = 10 * time.Second

type (
	wkTickMsg   struct{}
	wkLatestMsg struct {
		r  core.WeeklyReport
		ok bool
	}
	wkSavedMsg struct {
		on  bool
		err error
	}
)

// initWeekly reads the last report: one made before this start is no news.
func (m *Model) initWeekly() {
	if m.more.wk == nil {
		return
	}
	m.data.Weekly.Available = true
	if m.more.ap != nil {
		m.data.Weekly.On = m.more.ap.Notify().Weekly
	}
	if r, ok := m.more.wk.Latest(); ok {
		m.data.Weekly.Latest = &r
		m.more.wkKnown = r.ID
	}
}

func (m Model) weeklyTick() tea.Cmd {
	if m.more.wk == nil || weeklyTickEvery <= 0 {
		return nil
	}
	return tea.Tick(weeklyTickEvery, func(time.Time) tea.Msg { return wkTickMsg{} })
}

func readWeekly(svc core.WeeklyService) tea.Cmd {
	return func() tea.Msg {
		r, ok := svc.Latest()
		return wkLatestMsg{r: r, ok: ok}
	}
}

func (m Model) updateWeekly(msg tea.Msg) (Model, tea.Cmd, bool) {
	switch msg := msg.(type) {
	case wkTickMsg:
		if m.more.wk == nil {
			return m, nil, true
		}
		return m, tea.Batch(readWeekly(m.more.wk), m.weeklyTick()), true

	case wkLatestMsg:
		if !msg.ok {
			return m, nil, true
		}
		r := msg.r
		m.data.Weekly.Latest = &r
		if r.ID == m.more.wkKnown || r.Seen {
			return m, nil, true
		}
		m.more.wkKnown = r.ID
		return m, m.setStatus(components.Status{Text: "Your week with ATLAS is ready: Home › Recently, or Ctrl+K and “weekly”.", Kind: components.StatusSuccess}), true

	case screens.OpenWeeklyMsg:
		if m.more.wk == nil {
			return m, nil, true
		}
		r, ok := m.more.wk.Latest()
		if !ok {
			return m, m.setStatus(components.Status{Text: "There is no weekly report yet. The first comes after ATLAS has been in use for a few days."}), true
		}
		m.data.Weekly.Latest = &r
		m.more.wkKnown = r.ID
		m.more.wkSheet = &r
		m.overlayScroll = 0
		return m, nil, true

	case screens.SetWeeklyReportMsg:
		ap := m.more.ap
		if ap == nil {
			return m, nil, true
		}
		m.data.Weekly.On = msg.On
		m.data.Autopilot.Notify.Weekly = msg.On
		on := msg.On
		return m, func() tea.Msg {
			n := ap.Notify()
			n.Weekly = on
			return wkSavedMsg{on: on, err: ap.SaveNotify(n)}
		}, true

	case wkSavedMsg:
		if msg.err != nil {
			m.data.Weekly.On = !msg.on
			return m, m.setStatus(components.Status{Text: "The weekly report switch couldn't be saved: " + msg.err.Error(), Kind: components.StatusError}), true
		}
		if msg.on {
			return m, m.setStatus(components.Status{Text: "Weekly report on (saved)", Kind: components.StatusSuccess}), true
		}
		return m, m.setStatus(components.Status{Text: "Weekly reports are off. You can turn them on again in Settings › General."}), true
	}
	return m, nil, false
}

// weeklyKey handles the open sheet: Enter is the tip's button, d turns the
// reports off, Esc closes it (it was seen).
func (m Model) weeklyKey(k string) (tea.Model, tea.Cmd) {
	r := *m.more.wkSheet
	closeIt := func(m Model) Model {
		m.more.wkSheet = nil
		if !r.Seen && m.more.wk != nil {
			m.more.wk.Dismiss(r.ID)
			r.Seen = true
			m.data.Weekly.Latest = &r
		}
		return m
	}
	switch k {
	case "esc", "q":
		return closeIt(m), nil
	case "down", "j", "pgdown":
		m.overlayScroll++
	case "up", "k", "pgup":
		m.overlayScroll = max(m.overlayScroll-1, 0)
	case "d":
		m = closeIt(m)
		next, cmd, _ := m.updateWeekly(screens.SetWeeklyReportMsg{On: false})
		return next, cmd
	case "enter":
		m = closeIt(m)
		tip, ok := screens.WeeklyTipOf(r)
		if !ok {
			return m, nil
		}
		sec, tab := tip.Section, tip.Tab
		if mod, isMod := m.screens[sec].(*screens.Module); isMod && !hasTab(mod, tab) {
			// Settings › Backups isn't there: Super Optimizer's Overview
			// creates a restore point too.
			sec, tab = nav.SuperOptimizer, "Overview"
		}
		return m.Update(screens.NavigateMsg{Section: sec, Tab: tab})
	}
	return m, nil
}

func hasTab(mod *screens.Module, tab string) bool {
	for _, t := range mod.Tabs() {
		if t == tab {
			return true
		}
	}
	return false
}
