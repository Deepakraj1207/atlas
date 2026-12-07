package tui

import (
	"context"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/routines"
	"github.com/deepakraj1207/atlas/internal/tui/components"
	"github.com/deepakraj1207/atlas/internal/tui/screens"
)

// Scheduled Tasks: the root reads and saves routines through the service,
// checks a routine before the preview, and runs it with progress. The
// engine itself runs beside the interface (app.Run starts it).

type apState struct {
	loading  bool
	loadedAt time.Time
}

type (
	apLoadedMsg struct {
		rs  []core.Routine
		n   core.NotifySettings
		log []core.RunEntry
		ds  []core.Decision
		st  core.AutopilotStatus
		dr  []string
		err error
	}
	apCheckedMsg struct {
		r   core.Routine
		chk core.CheckResult
		dec *core.Decision
	}
	apSavedMsg struct {
		done string
		err  error
	}
	apStreamMsg struct {
		msg tea.Msg
		ch  chan tea.Msg
	}
	apProgressMsg struct{ p core.RunProgress }
	apDoneMsg     struct {
		rid string
		e   core.RunEntry
		err error
	}
)

// apReloadEvery: reading again when you come back to the tab, since the
// background process may have run something meanwhile.
const apReloadEvery = 5 * time.Second

func autopilotModule() *screens.Module {
	var tabs []screens.ModuleTab
	for i, name := range screens.AutopilotTabNames() {
		tabs = append(tabs, screens.ModuleTab{Name: name, Screen: screens.NewAutopilot(i)})
	}
	return screens.NewModule("Scheduled Tasks", tabs...)
}

func (m Model) ensureAutopilot() (Model, tea.Cmd) {
	x := &m.more
	if x.ap == nil || x.aps.loading {
		return m, nil
	}
	if m.data.Autopilot.Loaded && m.now().Sub(x.aps.loadedAt) < apReloadEvery {
		return m, nil
	}
	x.aps.loading = true
	return m, loadAutopilot(x.ap)
}

func loadAutopilot(ap core.AutopilotService) tea.Cmd {
	return func() tea.Msg {
		rs, err := ap.Routines()
		return apLoadedMsg{rs: rs, n: ap.Notify(), log: ap.Log(), ds: ap.Decisions(), st: ap.Status(), dr: ap.Drives(context.Background()), err: err}
	}
}

func apWait(ch chan tea.Msg) tea.Cmd {
	return func() tea.Msg {
		msg, ok := <-ch
		if !ok {
			return nil
		}
		return apStreamMsg{msg: msg, ch: ch}
	}
}

// startRoutine runs f in the background; its progress comes back one step
// at a time.
func startRoutine(rid string, f func(ctx context.Context, progress func(core.RunProgress)) (core.RunEntry, error)) tea.Cmd {
	ch := make(chan tea.Msg, 64)
	go func() {
		e, err := f(context.Background(), func(p core.RunProgress) {
			select {
			case ch <- apProgressMsg{p}:
			default:
			}
		})
		ch <- apDoneMsg{rid: rid, e: e, err: err}
		close(ch)
	}()
	return apWait(ch)
}

func (m Model) updateAutopilot(msg tea.Msg) (Model, tea.Cmd, bool) {
	x := &m.more
	v := &m.data.Autopilot
	ap := x.ap
	switch msg := msg.(type) {
	case apLoadedMsg:
		x.aps.loading = false
		x.aps.loadedAt = m.now()
		if msg.err != nil {
			v.Err = msg.err.Error()
			if !v.Loaded {
				return m, nil, true
			}
		} else {
			v.Err = ""
			v.Routines = msg.rs
		}
		v.Loaded = true
		v.Notify, v.Log, v.Decisions, v.Status, v.Drives = msg.n, msg.log, msg.ds, msg.st, msg.dr
		return m, nil, true
	case apSavedMsg:
		var st tea.Cmd
		if msg.err != nil {
			st = m.setStatus(components.Status{Text: "Not saved: " + msg.err.Error(), Kind: components.StatusError})
		} else if msg.done != "" {
			st = m.setStatus(components.Status{Text: msg.done, Kind: components.StatusSuccess})
		}
		x.aps.loading = true
		return m, tea.Batch(st, loadAutopilot(ap)), true
	case apCheckedMsg:
		v.Checking = ""
		plan := screens.RunRoutinePlan(msg.r, msg.chk, msg.dec != nil)
		var confirm tea.Msg = screens.RunRoutineMsg{RID: msg.r.ID}
		if msg.dec != nil {
			confirm = screens.RunDecisionMsg{ID: msg.dec.ID}
		}
		next, cmd := m.Update(screens.ShowActionPreviewMsg{Plan: plan, Confirm: confirm})
		return next.(Model), cmd, true
	case apStreamMsg:
		switch in := msg.msg.(type) {
		case apProgressMsg:
			if v.Running == nil {
				v.Running = map[string]core.RunProgress{}
			}
			v.Running[in.p.RID] = in.p
			return m, apWait(msg.ch), true
		case apDoneMsg:
			delete(v.Running, in.rid)
			var st tea.Cmd
			if in.err != nil {
				st = m.setStatus(components.Status{Text: "The routine didn’t run: " + in.err.Error(), Kind: components.StatusError})
			} else {
				kind := components.StatusSuccess
				switch in.e.St {
				case "bad":
					kind = components.StatusError
				case "warn":
					kind = components.StatusWarning
				}
				st = m.setStatus(components.Status{Text: "“" + in.e.Name + "” finished: " + strings.Join(in.e.Res, ", ") + ". Details in the Log tab.", Kind: kind})
			}
			x.aps.loading = true
			return m, tea.Batch(st, loadAutopilot(ap), apWait(msg.ch)), true
		}
		return m, apWait(msg.ch), true
	}
	if ap == nil {
		switch msg.(type) {
		case screens.LoadAutopilotMsg, screens.SaveRoutinesMsg, screens.SaveRoutineNotifyMsg, screens.PreviewRunMsg, screens.RunRoutineMsg,
			screens.PreviewDecisionMsg, screens.RunDecisionMsg, screens.DismissDecisionMsg, screens.ClearRoutineLogMsg, screens.SetRoutinesStartupMsg:
			return m, nil, true
		}
		return m, nil, false
	}
	switch msg := msg.(type) {
	case screens.LoadAutopilotMsg:
		x.aps.loading = true
		return m, loadAutopilot(ap), true
	case screens.SaveRoutinesMsg:
		v.Routines = msg.Routines // show it at once; the read that follows confirms it
		return m, func() tea.Msg { return apSavedMsg{done: msg.Done, err: ap.SaveRoutines(msg.Routines)} }, true
	case screens.SaveRoutineNotifyMsg:
		v.Notify = msg.N
		m.data.Weekly.On = msg.N.Weekly
		return m, func() tea.Msg { return apSavedMsg{err: ap.SaveNotify(msg.N)} }, true
	case screens.PreviewRunMsg:
		v.Checking = msg.Routine.ID
		r := msg.Routine
		return m, tea.Batch(m.setStatus(components.Status{Text: "Checking “" + r.Name + "”’s conditions…"}),
			func() tea.Msg { return apCheckedMsg{r: r, chk: ap.Check(context.Background(), r)} }), true
	case screens.PreviewDecisionMsg:
		d := msg.D
		r := routines.New(d.Name)
		r.ID, r.Acts = d.RID, d.Acts
		for _, x := range v.Routines {
			if x.ID == d.RID {
				r.Color, r.After, r.Notify = x.Color, x.After, x.Notify
			}
		}
		return m, func() tea.Msg { return apCheckedMsg{r: r, chk: ap.Check(context.Background(), r), dec: &d} }, true
	case screens.RunRoutineMsg:
		if v.Running == nil {
			v.Running = map[string]core.RunProgress{}
		}
		v.Running[msg.RID] = core.RunProgress{RID: msg.RID, Text: "Starting…"}
		rid := msg.RID
		return m, startRoutine(rid, func(ctx context.Context, p func(core.RunProgress)) (core.RunEntry, error) {
			return ap.Run(ctx, rid, p)
		}), true
	case screens.RunDecisionMsg:
		id := msg.ID
		rid := ""
		for _, d := range v.Decisions {
			if d.ID == id {
				rid = d.RID
			}
		}
		if v.Running == nil {
			v.Running = map[string]core.RunProgress{}
		}
		v.Running[rid] = core.RunProgress{RID: rid, Text: "Starting…"}
		return m, startRoutine(rid, func(ctx context.Context, p func(core.RunProgress)) (core.RunEntry, error) {
			return ap.RunDecision(ctx, id, p)
		}), true
	case screens.DismissDecisionMsg:
		id := msg.ID
		return m, func() tea.Msg {
			return apSavedMsg{done: "Forgotten. Nothing was changed; the routine prepares them again next time it runs.", err: ap.Dismiss(id)}
		}, true
	case screens.ClearRoutineLogMsg:
		return m, func() tea.Msg { return apSavedMsg{done: "The log is empty.", err: ap.ClearLog()} }, true
	case screens.SetRoutinesStartupMsg:
		on := msg.On
		done := "Routines now start with the PC, and run in the background from now on."
		if !on {
			done = "Routines no longer start with the PC."
		}
		return m, func() tea.Msg { return apSavedMsg{done: done, err: ap.SetStartup(context.Background(), on)} }, true
	}
	return m, nil, false
}
