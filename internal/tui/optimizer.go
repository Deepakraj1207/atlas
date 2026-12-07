package tui

import (
	"context"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/components"
	"github.com/deepakraj1207/atlas/internal/tui/nav"
	"github.com/deepakraj1207/atlas/internal/tui/screens"
)

type (
	servicesLoadedMsg struct {
		r   core.ServicesReport
		err error
	}
	perfLoadedMsg struct {
		p   core.PerfState
		err error
	}
	// optStepsMsg carries the steps of a services change, an undo or a
	// repair, ready to hand the terminal over.
	optStepsMsg struct {
		steps []core.UpdateStep
		err   error
		what  string
	}
	optFinishedMsg struct {
		results []core.StepResult
		err     error
	}
	optRecordedMsg struct {
		summary string
		err     error
		repair  bool
	}
)

func loadServices(svc core.OptimizerService) tea.Cmd {
	return run(2*time.Minute, func(ctx context.Context) tea.Msg {
		r, err := svc.Services(ctx)
		return servicesLoadedMsg{r: r, err: err}
	})
}

func loadPerf(svc core.OptimizerService) tea.Cmd {
	return run(2*time.Minute, func(ctx context.Context) tea.Msg {
		p, err := svc.Perf(ctx)
		return perfLoadedMsg{p: p, err: err}
	})
}

// ensureOptimizer reads a Super Optimizer tab's data the first time it
// comes on screen.
func (m Model) ensureOptimizer(s *screens.Optimizer) (Model, tea.Cmd) {
	x, d := &m.more, &m.data
	if x.opt == nil {
		return m, nil
	}
	switch s.Tab() {
	case screens.OptServices:
		if d.Services == nil && d.ServicesErr == "" && !x.loading.svc {
			x.loading.svc = true
			return m, loadServices(x.opt)
		}
	case screens.OptRepair:
		if d.Repairs == nil {
			d.Repairs = x.opt.Repairs()
			if d.Repairs == nil {
				d.Repairs = []core.RepairTool{}
			}
		}
	case screens.OptPerformance:
		if d.Perf == nil && d.PerfErr == "" && !x.loading.perf {
			x.loading.perf = true
			return m, loadPerf(x.opt)
		}
	}
	return m, nil
}

// servicesTab is Super Optimizer's Services screen.
func (m Model) servicesTab() *screens.Optimizer {
	if mod, ok := m.screens[nav.SuperOptimizer].(*screens.Module); ok {
		if o, ok := mod.Tab("Services").(*screens.Optimizer); ok {
			return o
		}
	}
	return nil
}

// updateOptimizer handles Super Optimizer's messages; ok is false for
// every other message.
func (m Model) updateOptimizer(msg tea.Msg) (Model, tea.Cmd, bool) {
	x, d := &m.more, &m.data
	switch msg := msg.(type) {
	case screens.RefreshServicesMsg:
		if x.opt == nil || x.loading.svc {
			return m, nil, true
		}
		x.loading.svc = true
		return m, tea.Batch(loadServices(x.opt), m.setStatus(components.Status{Text: "Reading services…"})), true
	case servicesLoadedMsg:
		x.loading.svc = false
		if msg.err != nil {
			m.log.Error("read services", "error", msg.err)
			d.ServicesErr = msg.err.Error()
			return m, nil, true
		}
		r := msg.r
		d.Services, d.ServicesErr = &r, ""
		return m, nil, true
	case screens.RefreshPerfMsg:
		if x.opt == nil || x.loading.perf {
			return m, nil, true
		}
		x.loading.perf = true
		return m, tea.Batch(loadPerf(x.opt), m.setStatus(components.Status{Text: "Reading the settings…"})), true
	case perfLoadedMsg:
		x.loading.perf = false
		if msg.err != nil {
			m.log.Error("read performance settings", "error", msg.err)
			d.PerfErr = msg.err.Error()
			return m, nil, true
		}
		p := msg.p
		d.Perf, d.PerfErr = &p, ""
		return m, nil, true
	case screens.SetPerfMsg:
		if x.opt == nil {
			return m, nil, true
		}
		svc := x.opt
		return m, run(time.Minute, func(ctx context.Context) tea.Msg {
			s, err := svc.SetPerf(ctx, msg.Key, msg.Value)
			return settingChangedMsg{summary: s, what: "perf", err: err}
		}), true
	case screens.OpenSettingsMsg:
		if x.opt == nil {
			return m, nil, true
		}
		svc := x.opt
		return m, func() tea.Msg { return openedMsg{what: "Settings", err: svc.OpenSettings(msg.Page)} }, true

	case screens.ApplyServicesMsg, screens.UndoServicesMsg, screens.RunRepairMsg:
		if x.opt == nil {
			return m, nil, true
		}
		if m.busy() {
			return m, m.setStatus(components.Status{Text: "Wait for the current task to finish. Nothing was changed.", Kind: components.StatusWarning}), true
		}
		svc := x.opt
		return m, run(2*time.Minute, func(ctx context.Context) tea.Msg {
			switch msg := msg.(type) {
			case screens.ApplyServicesMsg:
				st, err := svc.ServicesSteps(ctx, msg.Changes)
				return optStepsMsg{steps: st, err: err, what: "services"}
			case screens.UndoServicesMsg:
				st, err := svc.UndoSteps(ctx, msg.ID)
				return optStepsMsg{steps: st, err: err, what: "undo"}
			case screens.RunRepairMsg:
				st, err := svc.RepairSteps(msg.ID)
				return optStepsMsg{steps: st, err: err, what: "repair"}
			}
			return nil
		}), true
	case optStepsMsg:
		if msg.err != nil {
			if msg.what == "services" {
				if o := m.servicesTab(); o != nil {
					o.ServicesApplied()
				}
			}
			return m, m.setStatus(components.Status{Text: "Nothing was changed: " + msg.err.Error(), Kind: components.StatusError}), true
		}
		job := x.opt.NewJob(msg.steps)
		m.log.Info("handing terminal to optimizer job", "what", msg.what, "steps", len(msg.steps))
		return m, m.exec(job, func(err error) tea.Msg { return optFinishedMsg{results: job.Results(), err: err} }), true
	case optFinishedMsg:
		if msg.err != nil {
			m.log.Error("optimizer job", "error", msg.err)
		}
		svc := x.opt
		repair := len(msg.results) > 0 && msg.results[0].Step.Action == core.ActionRepair
		if !repair {
			if o := m.servicesTab(); o != nil {
				o.ServicesApplied()
			}
		}
		return m, tea.Batch(tea.ClearScreen, run(time.Minute, func(ctx context.Context) tea.Msg {
			s, err := svc.Record(ctx, msg.results)
			return optRecordedMsg{summary: s, err: err, repair: repair}
		})), true
	case optRecordedMsg:
		kind := components.StatusSuccess
		if msg.err != nil {
			kind = components.StatusError
		}
		cmds := []tea.Cmd{m.setStatus(components.Status{Text: msg.summary, Kind: kind}), loadData(m.inv)}
		if !msg.repair && !x.loading.svc {
			x.loading.svc = true
			cmds = append(cmds, loadServices(x.opt))
		}
		return m, tea.Batch(cmds...), true
	}
	return m, nil, false
}
