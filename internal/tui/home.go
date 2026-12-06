package tui

import (
	"context"
	"math"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/components"
	"github.com/deepakraj1207/atlas/internal/tui/nav"
	"github.com/deepakraj1207/atlas/internal/tui/screens"
)

// homeState is Home's controller state.
type homeState struct {
	started bool
	reading bool
	// running are the activity keys seen running at the last update.
	running map[string]screens.HomeActivity
}

type (
	homePCMsg struct {
		pc  core.PCInfo
		err error
	}
	homeHealthMsg struct {
		h   core.PCHealth
		err error
	}
	homeRefreshMsg struct{}
)

// homeRefreshAfter is how long after start a saved copy of the PC is
// measured again (StellarHub's START_REFRESH_DELAY; 0: never, for tests).
var homeRefreshAfter = 20 * time.Second

// homeStaleEvery is how often Home checks whether the facts are older than
// 30 minutes while it is open (StellarHub: every 10 minutes).
var homeStaleEvery = 10 * time.Minute

// ensureHome loads the saved PC, the "To review" figures and the routines
// the first time, then measures what is missing or old.
func (m Model) ensureHome() (Model, tea.Cmd) {
	x, d := &m.more, &m.data.Home
	svc := x.pcinfo
	if svc == nil || x.home.started {
		return m, nil
	}
	x.home.started = true
	d.Pending = svc.Pending()
	var cmds []tea.Cmd
	if pc, ok := svc.Cached(); ok {
		d.PC = &pc
		if homeRefreshAfter > 0 {
			cmds = append(cmds, tea.Tick(homeRefreshAfter, func(time.Time) tea.Msg { return homeRefreshMsg{} }))
		}
	} else {
		cmds = append(cmds, m.readPC())
	}
	cmds = append(cmds, func() tea.Msg {
		h, err := svc.Health(context.Background())
		return homeHealthMsg{h, err}
	})
	if x.ap != nil && !m.data.Autopilot.Loaded {
		cmds = append(cmds, func() tea.Msg { return screens.LoadAutopilotMsg{} })
	}
	if homeStaleEvery > 0 {
		cmds = append(cmds, tea.Tick(homeStaleEvery, func(time.Time) tea.Msg { return homeRefreshMsg{} }))
	}
	return m, tea.Batch(cmds...)
}

func (m *Model) readPC() tea.Cmd {
	svc := m.more.pcinfo
	if svc == nil || m.more.home.reading {
		return nil
	}
	m.more.home.reading = true
	m.data.Home.Reading = true
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		pc, err := svc.Read(ctx)
		return homePCMsg{pc, err}
	}
}

// updateHome handles Home's messages.
func (m Model) updateHome(msg tea.Msg) (Model, tea.Cmd, bool) {
	d := &m.data.Home
	switch msg := msg.(type) {
	case homePCMsg:
		m.more.home.reading = false
		d.Reading = false
		if msg.err != nil {
			m.log.Error("read pc info", "error", msg.err)
			if d.PC == nil {
				d.PCErr = msg.err.Error()
			}
			return m, nil, true
		}
		pc := msg.pc
		d.PC, d.PCErr = &pc, ""
		return m, nil, true
	case homeHealthMsg:
		if msg.err != nil {
			m.log.Error("read health", "error", msg.err)
			d.HealthErr = msg.err.Error()
			return m, nil, true
		}
		h := msg.h
		d.Health, d.HealthErr = &h, ""
		return m, nil, true
	case homeRefreshMsg:
		var cmds []tea.Cmd
		if homeStaleEvery > 0 {
			cmds = append(cmds, tea.Tick(homeStaleEvery, func(time.Time) tea.Msg { return homeRefreshMsg{} }))
		}
		if d.PC == nil || time.Since(d.PC.At) > 30*time.Minute {
			cmds = append(cmds, m.readPC())
		}
		return m, tea.Batch(cmds...), true
	case screens.HomeReadMsg:
		return m, m.readPC(), true
	}
	return m, nil, false
}

// trackHome keeps Home's "To review" figures and finished activities up to
// date after every message: StellarHub's setPending and activity.end.
func (m Model) trackHome() (Model, tea.Cmd) {
	svc := m.more.pcinfo
	d := &m.data.Home
	var cmds []tea.Cmd

	// Finished activities.
	now := map[string]screens.HomeActivity{}
	for _, a := range screens.HomeRunning(m.data) {
		now[a.Key] = a
	}
	for k, a := range m.more.home.running {
		if _, still := now[k]; still {
			continue
		}
		if m.nav.Current() == a.Section {
			continue // seen as it finished
		}
		ok := m.status.Kind != components.StatusError
		done := screens.HomeDone{Section: a.Section, Tab: a.Tab, Key: k, OK: ok, Summary: m.status.Text, At: time.Now()}
		d.Done = append([]screens.HomeDone{done}, d.Done...)
		if len(d.Done) > 6 {
			d.Done = d.Done[:6]
		}
	}
	m.more.home.running = now
	if cur := m.nav.Current(); cur != nav.Home && len(d.Done) > 0 {
		kept := d.Done[:0:0]
		for _, x := range d.Done {
			if x.Section != cur {
				kept = append(kept, x)
			}
		}
		d.Done = kept
	}

	// The figures, when a module checked again.
	set := func(key string, n float64, at time.Time) {
		if at.IsZero() {
			return
		}
		old, ok := d.Pending[key]
		if ok && !old.At.Before(at) {
			return
		}
		if d.Pending == nil {
			d.Pending = map[string]core.PendingEntry{}
		}
		e := core.PendingEntry{N: n, At: at}
		d.Pending[key] = e
		if svc == nil {
			return
		}
		cmds = append(cmds, func() tea.Msg {
			if err := svc.SetPending(key, e); err != nil {
				m.log.Error("save home figure", "key", key, "error", err)
			}
			return nil
		})
	}
	if s := m.data.DriverSearch; s != nil && m.data.DriverSearchRun == nil {
		set("drivers", float64(len(s.Updates)), s.At)
	}
	u := m.data.Updater
	if u.Apps != nil && !m.data.Updater.AppsCached && !u.AppsScanning && u.AppsErr == "" && u.Apps.Winget && u.Apps.Failed == "" {
		set("apps", float64(len(u.Pending())), u.Apps.At)
	} else if !u.Available && m.data.UpdateSummary != nil && m.data.Check == nil {
		apps, comps := m.data.PendingUpdates()
		set("apps", float64(apps+comps), m.data.UpdateSummary.FinishedAt)
	}
	if j := m.data.Junk; j != nil && m.data.JunkScanning == "" {
		var b int64
		for _, c := range j.Items {
			if c.Default {
				b += c.Size
			}
		}
		set("junk", math.Round(float64(b)/1e9*10)/10, j.At)
	}
	if len(cmds) == 0 {
		return m, nil
	}
	return m, tea.Batch(cmds...)
}
