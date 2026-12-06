package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/components"
	"github.com/deepakraj1207/atlas/internal/tui/screens"
)

// Program Remover's controller: it runs the remover engine's work in the
// background and keeps data.Remover up to date.

// rmState is Program Remover's running work.
type rmState struct {
	ch     chan tea.Msg
	cancel context.CancelFunc
	seq    int
	// items are the saved list's entries behind the programs (Linux), by
	// program ID: the package manager removes those.
	items map[string]core.SoftwareItem
	// handover is the program the package manager is removing, with the
	// depth of the search that follows.
	handover *core.RemoverProgram
	level    string
	// listGen is the saved list the programs were made from.
	listGen int
}

type (
	rmInitMsg     struct{ info core.RemoverInfo }
	rmProgramsMsg struct {
		ps    []core.RemoverProgram
		items map[string]core.SoftwareItem
		err   error
	}
	rmPrepMsg struct {
		id   string
		prep core.UninstallPrep
	}
	rmProgressMsg    struct{ u core.UninstallProgress }
	rmUninstalledMsg struct {
		r   core.UninstallResult
		err error
	}
	rmScannedMsg struct {
		s   core.LeftoverScan
		err error
	}
	rmRemoveProgressMsg struct{ label string }
	rmRemovedMsg        struct {
		r   core.RemoveResult
		err error
	}
	rmUndoneMsg struct {
		ok, failed int
		why        string
	}
	rmBatchProgressMsg struct{ u core.UninstallProgress }
	rmBatchDoneMsg     struct {
		r   []core.UninstallResult
		err error
	}
	rmSessionsMsg struct{ s []core.QuarantineSession }
	rmTracesMsg   struct{ t []core.WatchTrace }
	rmHistoryMsg  struct{ h []core.RemoverEvent }
	// rmDoneMsg ends a quarantine, watch or history action.
	rmDoneMsg struct {
		st     components.Status
		reload bool
		trace  *core.LeftoverScan
		name   string
	}
	rmSettingsMsg struct {
		s    core.RemoverSettings
		note string
		err  error
	}
)

func (x *more) listenRemover() tea.Cmd {
	if x.rm.ch == nil {
		return nil
	}
	return listen(x.rm.ch)
}

// ensureRemover reads what a Program Remover tab needs the first time it
// is shown.
func (m Model) ensureRemover(what string) (Model, tea.Cmd) {
	x, d := &m.more, &m.data.Remover
	if x.remover == nil {
		return m, nil
	}
	var cmds []tea.Cmd
	if d.Info == nil && !x.loading.rmInit {
		x.loading.rmInit = true
		svc := x.remover
		cmds = append(cmds, func() tea.Msg { return rmInitMsg{info: svc.Init(context.Background())} })
	}
	switch what {
	case "programs", "batch":
		if !d.Read && !d.Loading || (!d.Native && x.rm.listGen != m.listGen()) {
			cmds = append(cmds, m.readPrograms())
		}
	case "quarantine":
		if !d.SessionsRead {
			cmds = append(cmds, loadSessions(x.remover))
		}
	case "watch":
		if !d.TracesRead {
			cmds = append(cmds, loadTraces(x.remover))
		}
	case "history":
		if !d.HistoryRead {
			cmds = append(cmds, loadRmHistory(x.remover), loadSessions(x.remover))
		}
	}
	return m, tea.Batch(cmds...)
}

// listGen tells one saved software list from the next.
func (m Model) listGen() int {
	if m.data.Summary == nil {
		return len(m.data.Items)
	}
	return int(m.data.Summary.ID)*100000 + len(m.data.Items)
}

// readPrograms reads the program list: Windows' own, or on Linux the
// saved list's packages.
func (m *Model) readPrograms() tea.Cmd {
	x, d := &m.more, &m.data.Remover
	svc := x.remover
	d.Loading = true
	if d.Native {
		return func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
			defer cancel()
			ps, err := svc.Programs(ctx)
			return rmProgramsMsg{ps: ps, err: err}
		}
	}
	items := m.data.Items
	x.rm.listGen = m.listGen()
	return func() tea.Msg {
		ctx := context.Background()
		var ps []core.RemoverProgram
		byID := map[string]core.SoftwareItem{}
		for _, it := range items {
			p, ok := svc.Find(ctx, it)
			if !ok {
				continue
			}
			if it.Kind == core.KindComponent && p.Protected == nil {
				p.Protected = &core.ProgramProtection{Category: "component", Label: "System component", ScanLevelMax: "safe"}
			}
			ps = append(ps, p)
			byID[p.ID] = it
		}
		return rmProgramsMsg{ps: ps, items: byID}
	}
}

func loadSessions(svc core.RemoverService) tea.Cmd {
	return func() tea.Msg { return rmSessionsMsg{s: svc.Quarantine()} }
}

func loadTraces(svc core.RemoverService) tea.Cmd {
	return func() tea.Msg { return rmTracesMsg{t: svc.Traces()} }
}

func loadRmHistory(svc core.RemoverService) tea.Cmd {
	return func() tea.Msg { return rmHistoryMsg{h: svc.History()} }
}

// reloadRemover reads the lists an action may have changed.
func (m *Model) reloadRemover() tea.Cmd {
	svc := m.more.remover
	return tea.Batch(loadSessions(svc), loadTraces(svc), loadRmHistory(svc))
}

func (m *Model) newFlow(f screens.RemoverFlow) *screens.RemoverFlow {
	m.more.rm.seq++
	f.Seq = m.more.rm.seq
	if f.Steps == nil {
		f.Steps = map[string]core.UninstallProgress{}
	}
	m.data.Remover.Flow = &f
	return m.data.Remover.Flow
}

// startJob runs work in the background with its progress on a channel.
func (m *Model) startJob(work func(ctx context.Context, ch chan<- tea.Msg)) tea.Cmd {
	x := &m.more.rm
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan tea.Msg, 64)
	x.ch, x.cancel = ch, cancel
	go func() {
		defer close(ch)
		defer cancel()
		work(ctx, ch)
	}()
	return listen(ch)
}

func emit(ch chan<- tea.Msg, msg tea.Msg) {
	select {
	case ch <- msg:
	default: // the screen only needs the latest
	}
}

// updateRemover handles Program Remover's messages; ok is false for every
// other message.
func (m Model) updateRemover(msg tea.Msg) (Model, tea.Cmd, bool) {
	x, d := &m.more, &m.data.Remover
	svc := x.remover
	switch msg := msg.(type) {
	case rmInitMsg:
		x.loading.rmInit = false
		info := msg.info
		d.Info = &info
		var cmd tea.Cmd
		if info.Purged > 0 {
			cmd = m.setStatus(components.Status{Text: fmt.Sprintf("The quarantine emptied %d old uninstalls (older than %d days).", info.Purged, info.Settings.QuarantineDays)})
		}
		return m, cmd, true
	case rmProgramsMsg:
		d.Loading = false
		if msg.err != nil {
			d.Err = msg.err.Error()
			return m, nil, true
		}
		d.Programs, d.Read, d.Err = msg.ps, true, ""
		if msg.items != nil {
			x.rm.items = msg.items
		}
		return m, nil, true
	case rmPrepMsg:
		if d.Prep == nil {
			d.Prep = map[string]core.UninstallPrep{}
		}
		d.Prep[msg.id] = msg.prep
		return m, nil, true
	case rmSessionsMsg:
		d.Sessions, d.SessionsRead = msg.s, true
		return m, nil, true
	case rmTracesMsg:
		d.Traces, d.TracesRead = msg.t, true
		return m, nil, true
	case rmHistoryMsg:
		d.History, d.HistoryRead = msg.h, true
		return m, nil, true
	}
	if svc == nil {
		switch msg.(type) {
		case screens.RemoverRefreshMsg, screens.RemoverOpenMsg, screens.RemoverStartMsg, screens.RemoverBatchMsg,
			screens.RemoverWatchStartMsg, screens.RemoverHandoverMsg:
			return m, m.setStatus(components.Status{Text: "Program Remover is unavailable.", Kind: components.StatusError}), true
		}
		return m, nil, false
	}
	switch msg := msg.(type) {
	case screens.RemoverLoadMsg:
		next, cmd := m.ensureRemover(msg.What)
		return next, cmd, true
	case screens.RemoverRefreshMsg:
		if !d.Native {
			if len(m.data.Items) == 0 {
				return m, m.setStatus(components.Status{Text: "Scan this computer from Home first; the programs it finds appear here."}), true
			}
		}
		if d.Loading {
			return m, nil, true
		}
		return m, m.readPrograms(), true
	case screens.RemoverPrepMsg:
		p := msg.Program
		return m, func() tea.Msg { return rmPrepMsg{id: p.ID, prep: svc.Prepare(context.Background(), p)} }, true

	// ---- the uninstall flow ----
	case screens.RemoverOpenMsg:
		if d.Flow != nil || d.Batch != nil && d.Batch.Running {
			return m, m.setStatus(components.Status{Text: "Finish the uninstall that is open first.", Kind: components.StatusWarning}), true
		}
		m.newFlow(screens.RemoverFlow{Programs: []core.RemoverProgram{msg.Program}})
		p := msg.Program
		if _, ok := d.Prep[p.ID]; ok || !d.Native {
			return m, nil, true
		}
		return m, func() tea.Msg { return rmPrepMsg{id: p.ID, prep: svc.Prepare(context.Background(), p)} }, true
	case screens.RemoverCloseMsg:
		if f := d.Flow; f != nil && f.Running {
			return m, m.setStatus(components.Status{Text: "Wait for this step to finish."}), true
		}
		if f := d.Flow; f != nil && f.Step == screens.FlowReview {
			for _, sc := range f.Scans {
				svc.ForgetScan(sc.Key)
			}
		}
		d.Flow, x.rm.handover = nil, nil
		return m, nil, true
	case screens.RemoverStartMsg:
		f := d.Flow
		if f == nil || f.Running {
			return m, nil, true
		}
		f.Mode, f.Level, f.Running, f.Step = msg.Options.Mode, msg.Options.Level, true, screens.FlowPrepare
		p, opts := msg.Program, msg.Options
		m.log.Info("uninstall started", "program", p.Name, "mode", opts.Mode, "level", opts.Level)
		return m, m.startJob(func(ctx context.Context, ch chan<- tea.Msg) {
			r, err := svc.Uninstall(ctx, p, opts, func(u core.UninstallProgress) {
				if u.Step == "scan" && u.Status == "running" {
					emit(ch, rmProgressMsg{u: u})
					return
				}
				ch <- rmProgressMsg{u: u}
			})
			ch <- rmUninstalledMsg{r: r, err: err}
		}), true
	case screens.RemoverHandoverMsg:
		f := d.Flow
		it, ok := x.rm.items[msg.Program.ID]
		if f == nil || !ok {
			return m, m.setStatus(components.Status{Text: "ATLAS can't find this package in the saved list. Scan again.", Kind: components.StatusWarning}), true
		}
		f.Handover, f.Mode, f.Level = true, "package", msg.Level
		p := msg.Program
		x.rm.handover, x.rm.level = &p, msg.Level
		next, cmd := m.Update(screens.RequestCleanupMsg{Items: []core.SoftwareItem{it}})
		return next.(Model), cmd, true
	case rmProgressMsg:
		f := d.Flow
		if f == nil {
			return m, x.listenRemover(), true
		}
		u := msg.u
		switch u.Step {
		case "restore", "close":
			f.Step = screens.FlowPrepare
		case "uninstall":
			f.Step = screens.FlowUninstall
			f.Stalled = u.Stalled
		case "scan":
			f.Step, f.Stalled = screens.FlowScan, 0
			if u.Detail != "" && u.Status == "running" {
				f.ScanLabel = u.Detail
			}
		}
		if u.Step != "uninstall" || u.Stalled == 0 {
			f.Steps[u.Step] = u
		}
		return m, x.listenRemover(), true
	case screens.RemoverWaitMsg:
		f := d.Flow
		id := ""
		switch {
		case f != nil && f.One() != nil:
			id = f.One().ID
		case d.Batch != nil:
			id = d.Batch.Current
		}
		if id == "" {
			return m, nil, true
		}
		act := msg.Action
		return m, func() tea.Msg {
			ok := svc.StopWaiting(id, act)
			switch {
			case act == "show" && !ok:
				return screens.StatusMsg{Status: components.Status{Text: "The uninstaller has no window to show."}}
			case act == "windows" && ok:
				return screens.StatusMsg{Status: components.Status{Text: "The uninstaller opens again with its windows. Follow its steps."}}
			case act == "stop" && ok:
				return screens.StatusMsg{Status: components.Status{Text: "Stopping… the uninstaller is left open; nothing else is touched."}}
			}
			return nil
		}, true
	case screens.RemoverCancelMsg:
		if x.rm.cancel != nil {
			x.rm.cancel()
			if d.Flow != nil {
				d.Flow.Cancelling = true
			}
			return m, m.setStatus(components.Status{Text: "Cancelling…"}), true
		}
		return m, nil, true
	case rmUninstalledMsg:
		x.rm.ch, x.rm.cancel = nil, nil
		f := d.Flow
		if f == nil {
			return m, nil, true
		}
		f.Running, f.Cancelling, f.Stalled = false, false, 0
		r := msg.r
		if msg.err != nil {
			m.log.Error("uninstall", "error", msg.err)
			f.Err = msg.err.Error()
			return m, nil, true
		}
		if r.Cancelled {
			d.Flow = nil
			text := "Cancelled. The program is still installed."
			if r.Abandoned {
				text = "ATLAS stopped waiting. The uninstaller is still open; nothing else was touched."
			}
			return m, tea.Batch(m.setStatus(components.Status{Text: text}), m.readPrograms(), loadRmHistory(svc)), true
		}
		if r.Scan != nil {
			f.Scans = []core.LeftoverScan{*r.Scan}
		}
		f.StillRegistered = r.StillRegistered
		if r.Run != nil {
			f.Lingering = r.Run.Lingering
		}
		f.Step = screens.FlowReview
		st := components.Status{Text: r.Program.Name + " uninstalled. Nothing was left behind.", Kind: components.StatusSuccess}
		if n := len(f.Scans) > 0 && len(f.Scans[0].Items) > 0; n {
			st.Text = fmt.Sprintf("%s uninstalled. %d leftovers to review.", r.Program.Name, len(f.Scans[0].Items))
		}
		if r.StillRegistered && r.Mode != "forced" {
			st = components.Status{Text: "The program is still registered: maybe you cancelled the uninstaller. Review the leftovers carefully.", Kind: components.StatusWarning}
		}
		if r.Mode == "package" {
			// The package manager's own result stays on show; the flow
			// shows what is left.
			return m, loadRmHistory(svc), true
		}
		return m, tea.Batch(m.setStatus(st), m.readPrograms(), loadRmHistory(svc)), true
	case screens.RemoverKeepMsg:
		f := d.Flow
		if f == nil {
			return m, nil, true
		}
		for _, sc := range f.Scans {
			svc.ForgetScan(sc.Key)
		}
		f.Step = screens.FlowDone
		return m, nil, true
	case screens.RemoverRemoveMsg:
		f := d.Flow
		if f == nil || f.Running {
			return m, nil, true
		}
		f.Running, f.Removing = true, "…"
		keys := msg.Keys
		return m, m.startJob(func(ctx context.Context, ch chan<- tea.Msg) {
			var out core.RemoveResult
			for key, ids := range keys {
				if len(ids) == 0 {
					svc.ForgetScan(key)
					continue
				}
				r, err := svc.Remove(ctx, key, ids, func(_ float64, label string) { emit(ch, rmRemoveProgressMsg{label: label}) })
				if err != nil {
					out.Failed += len(ids)
					out.Errors = append(out.Errors, err.Error())
					continue
				}
				out.OK += r.OK
				out.Failed += r.Failed
				out.Skipped += r.Skipped
				out.Reboot += r.Reboot
				out.RebootUnrestorable += r.RebootUnrestorable
				out.Freed += r.Freed
				out.Errors = append(out.Errors, r.Errors...)
				out.RestartRequired = out.RestartRequired || r.RestartRequired
				if r.Session != "" {
					out.Session = strings.TrimPrefix(out.Session+"\n"+r.Session, "\n")
				}
			}
			ch <- rmRemovedMsg{r: out}
		}), true
	case rmRemoveProgressMsg:
		if f := d.Flow; f != nil && f.Running {
			f.Removing = msg.label
		}
		return m, x.listenRemover(), true
	case rmRemovedMsg:
		x.rm.ch, x.rm.cancel = nil, nil
		f := d.Flow
		if f == nil {
			return m, nil, true
		}
		r := msg.r
		f.Running, f.Removing, f.Removed, f.Step = false, "", &r, screens.FlowDone
		if r.Session != "" {
			f.Sessions = strings.Split(r.Session, "\n")
		}
		if d.Settings().DeleteMode == "delete" {
			f.Sessions = nil
		}
		st := components.Status{Text: "Moved to the quarantine: " + components.Plural(r.OK, "leftover") + ".", Kind: components.StatusSuccess}
		if r.Failed > 0 {
			st = components.Status{Text: fmt.Sprintf("Moved %s; %d could not be moved.", components.Plural(r.OK, "leftover"), r.Failed), Kind: components.StatusWarning}
		}
		return m, tea.Batch(m.setStatus(st), m.reloadRemover()), true
	case screens.RemoverUndoMsg:
		f := d.Flow
		if f == nil || len(f.Sessions) == 0 || f.Running {
			return m, nil, true
		}
		f.Running = true
		sessions := f.Sessions
		return m, func() tea.Msg {
			var out rmUndoneMsg
			for _, sid := range sessions {
				r, err := svc.Restore(context.Background(), sid, nil, nil)
				if err != nil {
					out.failed++
					out.why = err.Error()
					continue
				}
				out.ok += r.OK
				out.failed += r.Failed
				if len(r.Errors) > 0 && out.why == "" {
					out.why = r.Errors[0]
				}
			}
			return out
		}, true
	case rmUndoneMsg:
		f := d.Flow
		if f != nil {
			f.Running = false
		}
		cmds := []tea.Cmd{m.reloadRemover(), m.readPrograms()}
		if msg.failed > 0 {
			cmds = append(cmds, m.setStatus(components.Status{Text: fmt.Sprintf("Could not restore %s: %s", components.Plural(msg.failed, "item"), msg.why), Kind: components.StatusError}))
		} else {
			cmds = append(cmds, m.setStatus(components.Status{Text: "Leftovers put back in place.", Kind: components.StatusSuccess}))
		}
		if f != nil && msg.ok > 0 {
			f.Undone = true
		}
		return m, tea.Batch(cmds...), true

	// ---- batch ----
	case screens.RemoverBatchMsg:
		if d.Flow != nil || d.Batch != nil && d.Batch.Running {
			return m, nil, true
		}
		bt := &screens.RemoverBatch{Programs: msg.Programs, Quiet: msg.Quiet, Status: map[string]string{}, Running: true}
		d.Batch = bt
		ps, quiet := msg.Programs, msg.Quiet
		m.log.Info("batch uninstall started", "programs", len(ps))
		return m, m.startJob(func(ctx context.Context, ch chan<- tea.Msg) {
			r, err := svc.BatchUninstall(ctx, ps, quiet, func(u core.UninstallProgress) { ch <- rmBatchProgressMsg{u: u} })
			ch <- rmBatchDoneMsg{r: r, err: err}
		}), true
	case rmBatchProgressMsg:
		bt := d.Batch
		if bt == nil {
			return m, x.listenRemover(), true
		}
		u := msg.u
		switch u.Step {
		case "restore":
			bt.Restore = map[string]string{"running": "Creating the restore point…", "done": "Restore point created.",
				"warn": "The restore point could not be created: " + u.Detail}[u.Status]
		case "uninstall":
			bt.Current, bt.Stalled = u.ID, u.Stalled
			bt.Status[u.ID] = "running"
		case "scan":
			bt.Status[u.ID], bt.Stalled = "scan", 0
		case "end":
			bt.Status[u.ID], bt.Stalled = u.Status, 0
		}
		return m, x.listenRemover(), true
	case rmBatchDoneMsg:
		x.rm.ch, x.rm.cancel = nil, nil
		bt := d.Batch
		if bt == nil {
			return m, nil, true
		}
		bt.Running, bt.Stalled, bt.Results = false, 0, msg.r
		for _, r := range msg.r {
			if r.Abandoned {
				bt.Status[r.Program.ID] = "abandoned"
			}
		}
		if msg.err != nil {
			bt.Err = msg.err.Error()
		}
		return m, tea.Batch(m.setStatus(components.Status{Text: fmt.Sprintf("%d programs uninstalled in a batch.", len(msg.r)), Kind: components.StatusSuccess}),
			m.readPrograms(), loadRmHistory(svc)), true
	case screens.RemoverBatchReviewMsg:
		bt := d.Batch
		if bt == nil || bt.Running {
			return m, nil, true
		}
		var progs []core.RemoverProgram
		var scans []core.LeftoverScan
		for _, r := range bt.Results {
			if r.Scan != nil {
				progs = append(progs, r.Program)
				scans = append(scans, *r.Scan)
			}
		}
		if len(scans) == 0 {
			d.Batch = nil
			return m, m.setStatus(components.Status{Text: "Nothing was left behind."}), true
		}
		f := m.newFlow(screens.RemoverFlow{Programs: progs, Scans: scans, Mode: "batch", Step: screens.FlowReview})
		if len(progs) > 1 {
			f.Title = fmt.Sprintf("Leftovers from %d programs", len(progs))
		}
		d.Batch = nil
		return m, nil, true
	case screens.RemoverBatchDoneMsg:
		if d.Batch != nil && !d.Batch.Running {
			for _, r := range d.Batch.Results {
				if r.Scan != nil {
					svc.ForgetScan(r.Scan.Key)
				}
			}
			d.Batch = nil
		}
		return m, nil, true

	// ---- quarantine ----
	case screens.RemoverRestoreMsg:
		if d.Busy != "" {
			return m, nil, true
		}
		d.Busy = "Restoring…"
		sid, only, name := msg.Session, msg.Only, msg.Name
		return m, func() tea.Msg {
			r, err := svc.Restore(context.Background(), sid, only, nil)
			switch {
			case err != nil:
				return rmDoneMsg{st: components.Status{Text: "Could not restore: " + err.Error(), Kind: components.StatusError}, reload: true}
			case r.Failed > 0:
				why := ""
				if len(r.Errors) > 0 {
					why = ": " + r.Errors[0]
				}
				return rmDoneMsg{st: components.Status{Text: fmt.Sprintf("Restored %d; %d could not be put back%s", r.OK, r.Failed, why), Kind: components.StatusWarning}, reload: true}
			case only == nil:
				return rmDoneMsg{st: components.Status{Text: name + ": everything put back in place.", Kind: components.StatusSuccess}, reload: true}
			}
			return rmDoneMsg{st: components.Status{Text: "Restored.", Kind: components.StatusSuccess}, reload: true}
		}, true
	case screens.RemoverDeleteSessionMsg:
		sid, name := msg.Session, msg.Name
		return m, func() tea.Msg {
			if err := svc.DeleteSession(sid); err != nil {
				return rmDoneMsg{st: components.Status{Text: err.Error(), Kind: components.StatusError}, reload: true}
			}
			return rmDoneMsg{st: components.Status{Text: name + ": deleted permanently."}, reload: true}
		}, true
	case screens.RemoverEmptyMsg:
		return m, func() tea.Msg {
			n, err := svc.EmptyQuarantine()
			st := components.Status{Text: rplural(n, "Quarantine emptied: 1 item deleted permanently.", "Quarantine emptied: %d items deleted permanently.")}
			if err != nil {
				st = components.Status{Text: st.Text + " " + err.Error(), Kind: components.StatusWarning}
			}
			return rmDoneMsg{st: st, reload: true}
		}, true
	case screens.RemoverSettingsMsg:
		s, note := msg.Settings, msg.Note
		return m, func() tea.Msg {
			n, err := svc.SaveSettings(s)
			return rmSettingsMsg{s: n, note: note, err: err}
		}, true
	case rmSettingsMsg:
		if msg.err != nil {
			return m, m.setStatus(components.Status{Text: "Couldn't save the setting: " + msg.err.Error(), Kind: components.StatusError}), true
		}
		if d.Info == nil {
			d.Info = &core.RemoverInfo{}
		}
		d.Info.Settings = msg.s
		var cmd tea.Cmd
		if msg.note != "" {
			cmd = m.setStatus(components.Status{Text: msg.note})
		}
		return m, cmd, true

	// ---- watched installs ----
	case screens.RemoverWatchStartMsg:
		if d.Busy != "" {
			return m, nil, true
		}
		d.Busy = "Taking the initial snapshot… Files, keys, services and tasks are recorded. This takes a few seconds."
		name := msg.Name
		return m, func() tea.Msg {
			t, err := svc.WatchStart(context.Background(), name)
			if err != nil {
				return rmDoneMsg{st: components.Status{Text: "Could not take the snapshot: " + err.Error(), Kind: components.StatusError}, reload: true}
			}
			return rmDoneMsg{st: components.Status{Text: "Watching: " + t.Name + ". Install it as usual, then come back and press f."}, reload: true}
		}, true
	case screens.RemoverWatchStopMsg:
		if d.Busy != "" {
			return m, nil, true
		}
		d.Busy = "Comparing snapshots… Looking for everything that changed since you started. This may take a while."
		id := msg.ID
		return m, func() tea.Msg {
			t, err := svc.WatchStop(context.Background(), id)
			if err != nil {
				return rmDoneMsg{st: components.Status{Text: "Could not compare the snapshots: " + err.Error(), Kind: components.StatusError}, reload: true}
			}
			return rmDoneMsg{st: components.Status{Text: fmt.Sprintf("Recorded: %d files and %d keys from %s.", t.Files, t.Keys, t.Name), Kind: components.StatusSuccess}, reload: true}
		}, true
	case screens.RemoverWatchCancelMsg:
		id := msg.ID
		return m, func() tea.Msg {
			if err := svc.WatchCancel(id); err != nil {
				return rmDoneMsg{st: components.Status{Text: err.Error(), Kind: components.StatusError}, reload: true}
			}
			return rmDoneMsg{st: components.Status{Text: "Stopped watching. Nothing was recorded."}, reload: true}
		}, true
	case screens.RemoverTraceDeleteMsg:
		id := msg.ID
		return m, func() tea.Msg {
			if err := svc.DeleteTrace(id); err != nil {
				return rmDoneMsg{st: components.Status{Text: err.Error(), Kind: components.StatusError}, reload: true}
			}
			return rmDoneMsg{st: components.Status{Text: "Install forgotten."}, reload: true}
		}, true
	case screens.RemoverTraceScanMsg:
		if d.Busy != "" || d.Flow != nil {
			return m, nil, true
		}
		d.Busy = "Looking for leftovers: " + msg.Name
		id, name := msg.ID, msg.Name
		return m, func() tea.Msg {
			s, err := svc.TraceScan(context.Background(), id)
			if err != nil {
				return rmDoneMsg{st: components.Status{Text: err.Error(), Kind: components.StatusError}}
			}
			return rmDoneMsg{trace: &s, name: name}
		}, true
	case rmDoneMsg:
		d.Busy = ""
		var cmds []tea.Cmd
		if msg.st.Text != "" {
			cmds = append(cmds, m.setStatus(msg.st))
		}
		if msg.reload {
			cmds = append(cmds, m.reloadRemover())
		}
		if sc := msg.trace; sc != nil {
			p := sc.Program
			if p.Name == "" {
				p = core.RemoverProgram{ID: sc.Key, Name: msg.name}
			}
			m.newFlow(screens.RemoverFlow{Title: "Watched install: " + msg.name, Programs: []core.RemoverProgram{p}, Scans: []core.LeftoverScan{*sc},
				Step: screens.FlowReview, Trace: sc.Key})
		}
		return m, tea.Batch(cmds...), true

	// ---- history ----
	case screens.RemoverClearHistoryMsg:
		return m, func() tea.Msg {
			if err := svc.ClearHistory(); err != nil {
				return rmDoneMsg{st: components.Status{Text: "Could not clear the history: " + err.Error(), Kind: components.StatusError}}
			}
			return rmDoneMsg{st: components.Status{Text: "History cleared."}, reload: true}
		}, true
	}
	return m, nil, false
}

// handoverDeclined takes the uninstall flow back to its first step when
// the package manager's preview is closed without going ahead.
func (m *Model) handoverDeclined() {
	if m.more.rm.handover == nil {
		return
	}
	m.more.rm.handover = nil
	if f := m.data.Remover.Flow; f != nil {
		f.Handover = false
	}
}

// afterHandover looks for leftovers once the package manager has removed
// the program the flow handed it (Linux).
func (m Model) afterHandover(results []core.StepResult) (Model, tea.Cmd) {
	x, d := &m.more, &m.data.Remover
	p := x.rm.handover
	if p == nil || d.Flow == nil || x.remover == nil {
		return m, nil
	}
	x.rm.handover = nil
	removed := false
	for _, r := range results {
		if r.Step.Action == core.ActionRemove && r.Status == core.StepDone {
			removed = true
		}
	}
	f := d.Flow
	f.Handover = false
	if !removed {
		d.Flow = nil
		return m, nil
	}
	svc, prog, level := x.remover, *p, x.rm.level
	f.Running, f.Step = true, screens.FlowScan
	return m, m.startJob(func(ctx context.Context, ch chan<- tea.Msg) {
		r, err := svc.Uninstall(ctx, prog, core.UninstallOptions{Mode: "package", Level: level}, func(u core.UninstallProgress) {
			if u.Step == "scan" {
				emit(ch, rmProgressMsg{u: u})
			}
		})
		ch <- rmUninstalledMsg{r: r, err: err}
	})
}

func rplural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return fmt.Sprintf(many, n)
}

var _ = errors.New
