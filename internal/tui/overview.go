package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/components"
	"github.com/deepakraj1207/atlas/internal/tui/screens"
)

type (
	// overviewStepMsg updates one step of "Optimize everything".
	overviewStepMsg struct {
		id, state, msg string
		freed          int64
	}
	// overviewInProcMsg: the steps done inside ATLAS have finished.
	overviewInProcMsg struct {
		changed []core.StartupItem
		prevAC  string
	}
	overviewUndoneMsg struct{ errs []string }
)

// optimizeRun is what the running or last "Optimize everything" needs to
// go on and to be undone.
type optimizeRun struct {
	ch       chan tea.Msg
	services bool // the services step is chosen
	waitSvc  bool // its terminal job is running
	changed  []core.StartupItem
	prevAC   string
	undo     bool // an undo is waiting for its services job
	undoErrs []string
}

// restorePointName is what the restore point is called.
const restorePointName = "ATLAS, before optimizing"

// analyzeOptimizer measures every area of the Overview. Read-only.
func (m Model) analyzeOptimizer() (Model, tea.Cmd) {
	x, d := &m.more, &m.data
	d.OptAsked, d.OptAnalyzing = true, true
	x.optPending = map[string]bool{}
	var cmds []tea.Cmd
	if x.junk != nil {
		x.optPending["clean"] = true
		d.Junk, d.JunkErr = nil, ""
		next, cmd := m.measureJunk()
		m = next
		x, d = &m.more, &m.data
		cmds = append(cmds, cmd)
	} else {
		d.JunkErr = "cleanup isn't available"
	}
	if m.start != nil {
		x.optPending["startup"] = true
		d.Startup, d.StartupErr = nil, ""
		cmds = append(cmds, loadStartup(m.start))
	} else {
		d.StartupErr = "startup programs can't be read here"
	}
	if x.opt != nil {
		x.optPending["services"], x.optPending["performance"] = true, true
		d.Services, d.ServicesErr, d.Perf, d.PerfErr = nil, "", nil, ""
		if !x.loading.svc {
			x.loading.svc = true
			cmds = append(cmds, loadServices(x.opt))
		}
		if !x.loading.perf {
			x.loading.perf = true
			cmds = append(cmds, loadPerf(x.opt))
		}
	} else {
		d.ServicesErr, d.PerfErr = "Super Optimizer isn't available", "Super Optimizer isn't available"
	}
	if m.registryOn() && d.RegistryBusy == "" {
		x.optPending["registry"] = true
		d.Registry, d.RegistryScanned, d.RegistryErr = nil, false, ""
		if !x.loading.reg {
			next, cmd := m.scanRegistry()
			m = next
			x, d = &m.more, &m.data
			cmds = append(cmds, cmd)
		}
	}
	m.syncPending()
	return m, tea.Batch(append(cmds, m.setStatus(components.Status{Text: "Analyzing… this is read-only; nothing changes."}))...)
}

func (m *Model) syncPending() {
	m.data.OptPending = map[string]bool{}
	for k, v := range m.more.optPending {
		if v {
			m.data.OptPending[k] = true
		}
	}
	if m.data.OptAnalyzing && len(m.data.OptPending) == 0 {
		m.data.OptAnalyzing = false
	}
}

// updateOverview handles the Overview's messages. It also notes when an
// area it waits for has been read; ok is false for messages others handle.
func (m Model) updateOverview(msg tea.Msg) (Model, tea.Cmd, bool) {
	x, d := &m.more, &m.data
	done := func(area string) {
		if x.optPending[area] {
			delete(x.optPending, area)
			m.syncPending()
			if !d.OptAnalyzing && x.optQuiet {
				x.optQuiet = false
			} else if !d.OptAnalyzing && d.OptAsked && d.OptRun == nil {
				m.status = components.Status{Text: fmt.Sprintf("Analysis complete: %d out of 100.", screens.OptScore(m.data)), Kind: components.StatusSuccess}
			}
		}
	}
	// The areas are stored by their own handlers first, so the score
	// counts them.
	switch msg.(type) {
	case junkScannedMsg, startupLoadedMsg, servicesLoadedMsg, perfLoadedMsg, regScannedMsg:
		var cmd tea.Cmd
		var next Model
		area := ""
		switch msg.(type) {
		case junkScannedMsg:
			next, cmd, _ = m.updateJunk(msg)
			area = "clean"
		case startupLoadedMsg:
			next, cmd, _ = m.updateSystem(msg)
			area = "startup"
		case servicesLoadedMsg:
			next, cmd, _ = m.updateOptimizer(msg)
			area = "services"
		case regScannedMsg:
			next, cmd, _ = m.updateRegistry(msg)
			area = "registry"
		default:
			next, cmd, _ = m.updateOptimizer(msg)
			area = "performance"
		}
		m = next
		done(area)
		return m, cmd, true
	}
	switch msg := msg.(type) {

	case screens.AnalyzeOptimizerMsg:
		if d.OptRun != nil && !d.OptRun.Done {
			return m, nil, true
		}
		next, cmd := m.analyzeOptimizer()
		return next, cmd, true

	case screens.RunOptimizeMsg:
		if m.busy() || d.Cleaning != nil || (d.OptRun != nil && !d.OptRun.Done) {
			return m, m.setStatus(components.Status{Text: "Wait for the current task to finish. Nothing was changed.", Kind: components.StatusWarning}), true
		}
		return m.startOptimize(msg.Steps)
	case overviewStepMsg:
		if r := d.OptRun; r != nil {
			c := *r
			c.Steps = slices.Clone(r.Steps)
			for i := range c.Steps {
				if c.Steps[i].ID == msg.id {
					c.Steps[i].State, c.Steps[i].Msg = msg.state, msg.msg
				}
			}
			c.Freed += msg.freed
			d.OptRun = &c
		}
		return m, m.listenOptimize(), true
	case overviewInProcMsg:
		run := x.optRun
		if run == nil {
			return m, nil, true
		}
		run.changed, run.prevAC = msg.changed, msg.prevAC
		if run.services {
			if d.Services != nil && d.Services.Blocked != "" {
				m.setRunStep("services", "skip", "Skipped: needs administrator rights")
				return m.finishOptimize()
			}
			changes := map[string]core.ServiceStart{}
			if d.Services != nil {
				for _, s := range d.Services.Pending("bal") {
					changes[s.ID] = s.Balanced
				}
			}
			if len(changes) == 0 {
				m.setRunStep("services", "done", "Nothing to change")
				return m.finishOptimize()
			}
			m.setRunStep("services", "run", "Changing services in the terminal…")
			run.waitSvc = true
			next, cmd, _ := m.updateOptimizer(screens.ApplyServicesMsg{Changes: changes})
			return next, cmd, true
		}
		return m.finishOptimize()
	case optStepsMsg:
		if run := x.optRun; run != nil && run.waitSvc && msg.err != nil {
			run.waitSvc = false
			if run.undo {
				run.undoErrs = append(run.undoErrs, "services")
				next, cmd := m.finishUndo()
				return next, cmd, true
			}
			m.setRunStep("services", "skip", "Couldn't do it: "+msg.err.Error())
			next, cmd, _ := m.finishOptimize()
			return next, tea.Batch(cmd, next.setStatus(components.Status{Text: "Services weren't changed: " + msg.err.Error(), Kind: components.StatusWarning})), true
		}
	case optRecordedMsg:
		if run := x.optRun; run != nil && run.waitSvc {
			run.waitSvc = false
			next, cmd, _ := m.updateOptimizer(msg)
			m = next
			if run.undo {
				if msg.err != nil {
					run.undoErrs = append(run.undoErrs, "services")
				}
				n2, c2 := m.finishUndo()
				return n2, tea.Batch(cmd, c2), true
			}
			state, text := "done", msg.summary
			if msg.err != nil {
				state = "skip"
			}
			m.setRunStep("services", state, text)
			n2, c2, _ := m.finishOptimize()
			return n2, tea.Batch(cmd, c2), true
		}
	case screens.UndoOptimizeMsg:
		return m.startUndo()
	case overviewUndoneMsg:
		run := x.optRun
		if run == nil {
			return m, nil, true
		}
		run.undoErrs = append(run.undoErrs, msg.errs...)
		if svcDone(d.OptRun) {
			run.waitSvc = true
			next, cmd, _ := m.updateOptimizer(screens.UndoServicesMsg{})
			return next, cmd, true
		}
		next, cmd := m.finishUndo()
		return next, cmd, true
	}
	return m, nil, false
}

func svcDone(r *screens.OptRun) bool {
	if r == nil {
		return false
	}
	for _, s := range r.Steps {
		if s.ID == "services" && s.State == "done" {
			return true
		}
	}
	return false
}

func (m *Model) setRunStep(id, state, text string) {
	r := m.data.OptRun
	if r == nil {
		return
	}
	c := *r
	c.Steps = slices.Clone(r.Steps)
	for i := range c.Steps {
		if c.Steps[i].ID == id {
			c.Steps[i].State, c.Steps[i].Msg = state, text
		}
	}
	m.data.OptRun = &c
}

func (m Model) listenOptimize() tea.Cmd {
	if m.more.optRun == nil || m.more.optRun.ch == nil {
		return nil
	}
	return listen(m.more.optRun.ch)
}

// startOptimize runs the chosen steps: the restore point, the cleanup,
// startup and the power mode inside ATLAS, one after another; then the
// services in the terminal, as the Services tab does.
func (m Model) startOptimize(ids []string) (Model, tea.Cmd, bool) {
	x, d := &m.more, &m.data
	steps := screens.OptPlanSteps(m.data)
	admin := d.Services != nil && d.Services.Admin
	run := &screens.OptRun{Before: screens.OptScore(m.data)}
	for _, s := range steps {
		if s.Lock || slices.Contains(ids, s.ID) {
			run.Steps = append(run.Steps, screens.OptRunStep{ID: s.ID, Title: s.Title, State: "wait", Msg: "Waiting"})
		}
	}
	d.OptRun = run
	ch := make(chan tea.Msg, 64)
	or := &optimizeRun{ch: ch, services: slices.Contains(ids, "services")}
	x.optRun = or
	opt, junk, start := x.opt, x.junk, m.start
	jids, _ := junkIDs(m.data)
	var rec []core.StartupItem
	if d.Startup != nil {
		for _, s := range d.Startup.Items {
			if screens.StartupRecommended(s) {
				rec = append(rec, s)
			}
		}
	}
	prevAC := ""
	if d.Perf != nil {
		prevAC = d.Perf.AC
	}
	has := func(id string) bool {
		return slices.ContainsFunc(run.Steps, func(s screens.OptRunStep) bool { return s.ID == id })
	}
	go func() {
		ctx := context.Background()
		say := func(id, state, text string, freed int64) {
			ch <- overviewStepMsg{id: id, state: state, msg: text, freed: freed}
		}
		var out overviewInProcMsg
		if has("restore") {
			switch {
			case !admin:
				say("restore", "skip", "Skipped: needs administrator rights", 0)
			case opt == nil:
				say("restore", "skip", "Couldn't do it: Super Optimizer isn't available", 0)
			default:
				say("restore", "run", "Creating the restore point… this can take a minute", 0)
				if err := opt.RestorePoint(ctx, restorePointName); err != nil {
					say("restore", "skip", "Couldn't do it: "+err.Error(), 0)
				} else {
					say("restore", "done", "Restore point “"+restorePointName+"” created", 0)
				}
			}
		}
		if has("clean") && junk != nil {
			say("clean", "run", "Checking which folders running programs are using…", 0)
			var last time.Time
			r, err := junk.Clean(ctx, jids, nil, func(p core.CleanProgress) {
				if p.Total == 0 || time.Since(last) < 300*time.Millisecond {
					return
				}
				last = time.Now()
				select {
				case ch <- overviewStepMsg{id: "clean", state: "run", msg: fmt.Sprintf("Deleted %d of %d files · %s freed", p.Deleted, p.Total, screens.GB(p.Freed))}:
				default:
				}
			})
			switch {
			case err != nil:
				say("clean", "skip", "Couldn't do it: "+err.Error(), 0)
			case r.Skipped > 0:
				say("clean", "done", fmt.Sprintf("%s freed; %d files in use were skipped", screens.GB(r.Freed), r.Skipped), r.Freed)
			default:
				say("clean", "done", screens.GB(r.Freed)+" freed", r.Freed)
			}
		}
		if has("startup") && start != nil {
			var failed []string
			for i, s := range rec {
				say("startup", "run", fmt.Sprintf("Removing %s from startup (%d of %d)", s.Name, i+1, len(rec)), 0)
				if _, err := start.SetStartupEnabled(ctx, s, false); err != nil {
					failed = append(failed, s.Name)
				} else {
					out.changed = append(out.changed, s)
				}
			}
			text := fmt.Sprintf("%d apps removed from startup", len(out.changed))
			if len(failed) > 0 {
				text += "; couldn't change " + strings.Join(failed, ", ")
			}
			say("startup", "done", text, 0)
		}
		if has("power") && opt != nil {
			say("power", "run", "Changing the power mode…", 0)
			if _, err := opt.SetPerf(ctx, "ac", "best"); err != nil {
				say("power", "skip", "Couldn't do it: "+err.Error(), 0)
			} else {
				out.prevAC = prevAC
				say("power", "done", "Best performance when plugged in", 0)
			}
		}
		ch <- out
	}()
	m.log.Info("optimize everything started", "steps", ids)
	return m, tea.Batch(listen(ch), m.setStatus(components.Status{Text: "Optimizing… you can keep using your PC."})), true
}

func junkIDs(d screens.DataView) ([]string, int64) {
	if d.Junk == nil {
		return nil, 0
	}
	var ids []string
	var n int64
	for _, c := range d.Junk.Items {
		if c.Default && c.Busy == "" && !c.NeedsAdmin && c.Size > 0 {
			ids = append(ids, c.ID)
			n += c.Size
		}
	}
	return ids, n
}

// finishOptimize marks the run done, records it and reads every area again.
func (m Model) finishOptimize() (Model, tea.Cmd, bool) {
	r := m.data.OptRun
	if r == nil {
		return m, nil, true
	}
	c := *r
	c.Done = true
	for _, s := range c.Steps {
		if s.State == "done" && (s.ID == "startup" || s.ID == "services" || s.ID == "power") {
			c.CanUndo = true
		}
	}
	m.data.OptRun = &c
	if m.more.optRun != nil {
		m.more.optRun.ch = nil
	}
	next, cmd := m.analyzeOptimizer()
	return next, tea.Batch(cmd, next.setStatus(components.Status{Text: "Optimization finished: " + screens.GB(c.Freed) + " freed.", Kind: components.StatusSuccess})), true
}

// startUndo puts startup and the power mode back inside ATLAS, then the
// services in the terminal.
func (m Model) startUndo() (Model, tea.Cmd, bool) {
	r, run := m.data.OptRun, m.more.optRun
	if r == nil || !r.CanUndo || run == nil || r.Undoing {
		return m, nil, true
	}
	c := *r
	c.Undoing = true
	m.data.OptRun = &c
	run.undo, run.undoErrs = true, nil
	opt, start, changed, prev := m.more.opt, m.start, run.changed, run.prevAC
	return m, tea.Batch(m.setStatus(components.Status{Text: "Putting startup apps back…"}), func() tea.Msg {
		ctx := context.Background()
		var errs []string
		for _, s := range changed {
			s.Enabled = false
			if _, err := start.SetStartupEnabled(ctx, s, true); err != nil {
				errs = append(errs, s.Name)
			}
		}
		if prev != "" && prev != "best" && opt != nil {
			if _, err := opt.SetPerf(ctx, "ac", prev); err != nil {
				errs = append(errs, "power mode")
			}
		}
		return overviewUndoneMsg{errs: errs}
	}), true
}

func (m Model) finishUndo() (Model, tea.Cmd) {
	errs := m.more.optRun.undoErrs
	m.more.optRun = nil
	m.data.OptRun = nil
	text := "Changes undone. Deleted files can't be recovered."
	if len(errs) > 0 {
		text = "Undone, except: " + strings.Join(errs, ", ") + "."
	}
	next, cmd := m.analyzeOptimizer()
	next.more.optQuiet = true
	return next, tea.Batch(cmd, next.setStatus(components.Status{Text: text}))
}
