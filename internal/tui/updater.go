package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/routines"
	"github.com/deepakraj1207/atlas/internal/tui/components"
	"github.com/deepakraj1207/atlas/internal/tui/screens"
	"github.com/deepakraj1207/atlas/internal/updater"
)

// Program Updater's controller (StellarHub's updater.js): checks run in
// the background, and the install queue installs up to three winget
// updates at once.

// updPar is how many winget updates install at once.
const updPar = 3

// updState is Program Updater's running work.
type updState struct {
	started bool
	scans   map[string]context.CancelFunc
	// inst stops an update's download, by update ID.
	inst map[string]context.CancelFunc
	// askedAdmin: the queue already said updates wait for administrator
	// rights.
	askedAdmin bool
	// user marks the checks the user started (they say how they ended).
	user map[string]bool
}

type (
	// updWrap is a message from a background job, with its channel.
	updWrap struct {
		ch  chan tea.Msg
		msg tea.Msg
	}
	updStatusMsg   struct{ s core.UpdaterStatus }
	updScanProgMsg struct {
		what string
		p    float64
		text string
	}
	updAppsMsg struct {
		r   core.AppsScan
		err error
	}
	updWinMsg struct {
		r   core.WinScan
		err error
	}
	updDevMsg struct {
		r   core.DevScan
		err error
	}
	updInstProgMsg struct {
		id string
		p  core.UpdProgress
	}
	updInstDoneMsg struct {
		id string
		r  core.UpdResult
	}
	updNotesDoneMsg struct {
		id string
		n  core.UpdNotes
	}
	updPinDoneMsg struct {
		id  string
		pin bool
		err error
	}
	updPauseDoneMsg struct {
		weeks int
		until time.Time
		err   error
	}
	updStoreDoneMsg struct {
		s   core.StoreAuto
		set bool
		err error
	}
	updRunsMsg   struct{ runs []core.RunEntry }
	updRescanMsg struct{ what string }
)

func listenUpd(ch chan tea.Msg) tea.Cmd {
	return func() tea.Msg {
		msg, ok := <-ch
		if !ok {
			return nil
		}
		return updWrap{ch: ch, msg: msg}
	}
}

// updJob runs work in the background; its messages come back wrapped.
func updJob(work func(ctx context.Context, ch chan<- tea.Msg)) (tea.Cmd, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan tea.Msg, 64)
	go func() {
		defer close(ch)
		defer cancel()
		work(ctx, ch)
	}()
	return listenUpd(ch), cancel
}

// ensureUpdater reads the PC's status, the results kept from the last
// check, the ignored versions and the schedule, the first time a tab is
// shown. Like StellarHub, it doesn't check on its own.
func (m Model) ensureUpdater() (Model, tea.Cmd) {
	x, d := &m.more, &m.data.Updater
	svc := x.updater
	if svc == nil || x.us.started {
		return m, nil
	}
	x.us.started = true
	x.us.scans, x.us.inst, x.us.user = map[string]context.CancelFunc{}, map[string]context.CancelFunc{}, map[string]bool{}
	c := svc.Cached()
	if c.Apps != nil {
		d.Apps, d.AppsCached = c.Apps, true
	}
	if c.Win != nil {
		d.Win, d.WinCached = c.Win, true
		d.Reboot = c.Win.Reboot
	}
	if c.Dev != nil {
		d.Dev, d.DevCached = c.Dev, true
	}
	d.Ignored = svc.Ignored()
	d.Schedule = svc.Schedule()
	d.Prog = map[string]string{}
	d.Done = map[string]bool{}
	d.Pinning = map[string]bool{}
	d.Notes = map[string]*core.UpdNotes{}
	d.SetItems()
	return m, tea.Batch(func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		return updStatusMsg{s: svc.Status(ctx)}
	}, m.updRuns())
}

// updRuns reads the schedule's latest runs from Scheduled Tasks' log.
func (m Model) updRuns() tea.Cmd {
	ap := m.more.ap
	if ap == nil {
		return nil
	}
	return func() tea.Msg {
		var out []core.RunEntry
		for _, e := range ap.Log() {
			if e.RID == routines.UpdaterRoutineID {
				out = append(out, e)
			}
		}
		return updRunsMsg{runs: out}
	}
}

// updCheck starts a check: "apps", "win" or "dev".
func (m *Model) updCheck(what string, user bool) tea.Cmd {
	x, d := &m.more, &m.data.Updater
	svc := x.updater
	if svc == nil {
		return nil
	}
	if _, running := x.us.scans[what]; running {
		return nil
	}
	x.us.user[what] = user
	prog := func(ch chan<- tea.Msg) func(float64, string) {
		return func(p float64, text string) { emit(ch, updScanProgMsg{what: what, p: p, text: text}) }
	}
	var cmd tea.Cmd
	var cancel context.CancelFunc
	switch what {
	case "apps":
		d.AppsScanning = true
		d.Prog["apps"] = "Looking for updates…"
		cmd, cancel = updJob(func(ctx context.Context, ch chan<- tea.Msg) {
			r, err := svc.ScanApps(ctx, prog(ch))
			ch <- updAppsMsg{r: r, err: err}
		})
	case "win":
		if !d.Status.Windows {
			return nil
		}
		d.WinScanning, d.WinPct = true, .05
		d.Prog["win"] = "Searching Windows Update…"
		cmd, cancel = updJob(func(ctx context.Context, ch chan<- tea.Msg) {
			r, err := svc.ScanWindows(ctx, prog(ch))
			ch <- updWinMsg{r: r, err: err}
		})
	case "dev":
		d.DevScanning = true
		d.Prog["dev"] = "Checking development tools…"
		cmd, cancel = updJob(func(ctx context.Context, ch chan<- tea.Msg) {
			r, err := svc.ScanDev(ctx, prog(ch))
			ch <- updDevMsg{r: r, err: err}
		})
	default:
		return nil
	}
	x.us.scans[what] = cancel
	return cmd
}

// updateUpdater handles Program Updater's messages; ok is false for every
// other message.
func (m Model) updateUpdater(msg tea.Msg) (Model, tea.Cmd, bool) {
	if w, ok := msg.(updWrap); ok {
		next, cmd, _ := m.updateUpdater(w.msg)
		return next, tea.Batch(cmd, listenUpd(w.ch)), true
	}
	x, d := &m.more, &m.data.Updater
	svc := x.updater
	switch msg := msg.(type) {
	case updStatusMsg:
		d.Status = msg.s
		d.SetItems()
		return m, nil, true
	case updRunsMsg:
		d.AutoRuns = msg.runs
		return m, nil, true

	case screens.UpdCheckMsg:
		var cmds []tea.Cmd
		switch msg.What {
		case "all":
			cmds = append(cmds, m.updCheck("apps", true), m.updCheck("win", true))
		default:
			cmds = append(cmds, m.updCheck(msg.What, true))
		}
		return m, tea.Batch(cmds...), true
	case updRescanMsg:
		return m, m.updCheck(msg.what, false), true
	case updScanProgMsg:
		if msg.text != "" {
			d.Prog[msg.what] = msg.text
		}
		if msg.what == "win" && msg.p > 0 {
			d.WinPct = msg.p
		}
		return m, nil, true
	case updAppsMsg:
		delete(x.us.scans, "apps")
		d.AppsScanning = false
		user := x.us.user["apps"]
		var st string
		switch {
		case msg.err != nil:
			d.AppsErr = core.Sentence(msg.err.Error())
			st = "Couldn't look for updates: " + d.AppsErr
		case !msg.r.Winget:
			r := msg.r
			d.Apps, d.AppsCached, d.AppsErr = &r, false, "winget isn't available on this PC."
			st = d.AppsErr
		case msg.r.Failed != "":
			r := msg.r
			d.Apps, d.AppsCached = &r, false
			d.AppsErr = "winget couldn't reach its sources. Check the internet connection and try again."
			st = d.AppsErr
		default:
			r := msg.r
			d.Apps, d.AppsCached, d.AppsErr = &r, false, ""
			st = updPlural(len(pendingAfter(d, r)), "1 pending update.", "%d pending updates.")
		}
		d.SetItems()
		if user {
			return m, m.setStatus(components.Status{Text: st}), true
		}
		return m, nil, true
	case updWinMsg:
		delete(x.us.scans, "win")
		d.WinScanning = false
		user := x.us.user["win"]
		var st string
		if msg.err != nil {
			d.WinErr = core.Sentence(msg.err.Error())
			st = "Couldn't search Windows Update: " + d.WinErr
		} else {
			r := msg.r
			d.Win, d.WinCached, d.WinErr = &r, false, ""
			d.Reboot = r.Reboot
			n := 0
			for _, u := range r.Updates {
				if !u.Optional {
					n++
				}
			}
			st = "No Windows updates found."
			if n > 0 {
				st = updPlural(n, "1 Windows update found.", "%d Windows updates found.")
			}
		}
		d.SetItems()
		if user {
			return m, m.setStatus(components.Status{Text: st}), true
		}
		return m, nil, true
	case updDevMsg:
		delete(x.us.scans, "dev")
		d.DevScanning = false
		if msg.err != nil {
			d.DevErr = core.Sentence(msg.err.Error())
		} else {
			r := msg.r
			d.Dev, d.DevCached, d.DevErr = &r, false, ""
		}
		return m, nil, true

	case screens.UpdEnqueueMsg:
		added := 0
		for _, it := range msg.Items {
			if d.Done[it.ID] || d.InQueue(it.ID) {
				continue
			}
			d.Queue = append(d.Queue, screens.UpdQueueRow{It: it, St: "queued"})
			added++
		}
		if added == 0 {
			return m, nil, true
		}
		text := updater.DisplayName(msg.Items[0].Name) + " added to the queue."
		if added > 1 {
			text = fmt.Sprintf("%d updates added to the queue.", added)
		}
		cmd := m.startQueue()
		return m, tea.Batch(cmd, m.setStatus(components.Status{Text: text})), true
	case updInstProgMsg:
		if q := activeRow(d, msg.id); q != nil {
			if msg.p.St == "down" || msg.p.St == "inst" {
				q.St = msg.p.St
			}
			if msg.p.P >= 0 { // -1: a line of output without a figure
				q.P = msg.p.P
			}
			if msg.p.MB > 0 {
				q.MB = msg.p.MB
			}
			q.Wait = msg.p.Wait
			if l := strings.TrimSpace(msg.p.Line); l != "" {
				q.Last = l
			}
		}
		return m, nil, true
	case updInstDoneMsg:
		delete(x.us.inst, msg.id)
		if q := activeRow(d, msg.id); q != nil {
			st := msg.r.St
			if st == "" || st == "queued" {
				st = "fail"
			}
			q.St, q.Msg, q.Info, q.Wait = st, msg.r.Msg, msg.r.Info, false
			if q.CancelAfter && q.St != "done" {
				q.St = "cancel"
			}
			if q.St == "done" {
				d.Done[msg.id] = true
			}
			if msg.r.Reboot {
				d.Reboot = true
			}
		}
		return m, m.pumpQueue(), true
	case screens.UpdQueueMsg:
		return m.queueAction(msg)

	case screens.UpdNotesMsg:
		it, ok := d.Item(msg.ID)
		if !ok || svc == nil || it.WID == "" {
			return m, nil, true
		}
		return m, func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			n, _ := svc.Notes(ctx, it.WID)
			return updNotesDoneMsg{id: msg.ID, n: n}
		}, true
	case updNotesDoneMsg:
		n := msg.n
		d.Notes[msg.id] = &n
		return m, nil, true
	case screens.UpdPinMsg:
		it, ok := d.Item(msg.ID)
		if !ok || svc == nil || d.Pinning[msg.ID] {
			return m, nil, true
		}
		d.Pinning[msg.ID] = true
		return m, func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			var err error
			if msg.Pin {
				err = svc.Pin(ctx, it.WID)
			} else {
				err = svc.Unpin(ctx, it.WID)
			}
			return updPinDoneMsg{id: msg.ID, pin: msg.Pin, err: err}
		}, true
	case updPinDoneMsg:
		delete(d.Pinning, msg.id)
		it, _ := d.Item(msg.id)
		name := updater.DisplayName(it.Name)
		if msg.err != nil {
			verb := "pin"
			if !msg.pin {
				verb = "unpin"
			}
			return m, m.setStatus(components.Status{Text: "winget couldn't " + verb + " the version: " + core.Sentence(msg.err.Error()), Kind: components.StatusError}), true
		}
		setPinned(d, msg.id, msg.pin)
		text := name + " stays on " + updater.CleanVersion(it.From) + "."
		if !msg.pin {
			text = name + " is shown again."
		}
		return m, m.setStatus(components.Status{Text: text}), true
	case screens.UpdIgnoreMsg:
		if svc == nil {
			return m, nil, true
		}
		it, _ := d.Item(msg.ID)
		var err error
		text := updater.DisplayName(it.Name) + ": version " + updater.CleanVersion(msg.Version) + " is ignored."
		if msg.Ignore {
			err = svc.Ignore(msg.ID, msg.Version)
		} else {
			err = svc.Unignore(msg.ID)
			text = updater.DisplayName(it.Name) + " is shown again."
		}
		if err != nil {
			return m, m.setStatus(components.Status{Text: "Couldn't save that: " + core.Sentence(err.Error()), Kind: components.StatusError}), true
		}
		d.Ignored = svc.Ignored()
		return m, m.setStatus(components.Status{Text: text}), true
	case screens.UpdPauseMsg:
		if svc == nil {
			return m, nil, true
		}
		return m, func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			until, err := svc.SetPause(ctx, msg.Weeks)
			return updPauseDoneMsg{weeks: msg.Weeks, until: until, err: err}
		}, true
	case updPauseDoneMsg:
		if msg.err != nil {
			return m, m.setStatus(components.Status{Text: "Windows Update wasn't changed: " + core.Sentence(msg.err.Error()), Kind: components.StatusError}), true
		}
		if d.Win != nil {
			d.Win.Pause = msg.until
		}
		text := "Windows updates resumed."
		if msg.weeks > 0 {
			text = "Windows updates paused until " + msg.until.Format("Monday, January 2") + "."
		}
		return m, m.setStatus(components.Status{Text: text, Kind: components.StatusSuccess}), true
	case screens.UpdLoadMsg:
		if svc == nil {
			return m, nil, true
		}
		return m, tea.Batch(func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			s, err := svc.StoreAuto(ctx)
			return updStoreDoneMsg{s: s, err: err}
		}, m.updRuns()), true
	case screens.UpdStoreAutoMsg:
		if svc == nil {
			return m, nil, true
		}
		return m, func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			s, err := svc.SetStoreAuto(ctx, msg.On)
			return updStoreDoneMsg{s: s, set: true, err: err}
		}, true
	case updStoreDoneMsg:
		if msg.err != nil {
			if msg.set {
				return m, m.setStatus(components.Status{Text: "The Store setting wasn't changed: " + core.Sentence(msg.err.Error()), Kind: components.StatusError}), true
			}
			return m, nil, true
		}
		s := msg.s
		d.StoreAuto = &s
		if msg.set {
			text := "The Store no longer updates apps on its own."
			if s.On {
				text = "The Store updates apps on its own again."
			}
			return m, m.setStatus(components.Status{Text: text, Kind: components.StatusSuccess}), true
		}
		return m, nil, true
	case screens.UpdScheduleMsg:
		if svc == nil {
			return m, nil, true
		}
		was := d.Schedule.On
		if err := svc.SaveSchedule(msg.S); err != nil {
			return m, m.setStatus(components.Status{Text: "The schedule wasn't saved: " + core.Sentence(err.Error()), Kind: components.StatusError}), true
		}
		d.Schedule = msg.S
		switch {
		case msg.S.On && !was:
			return m, m.setStatus(components.Status{Text: "Automatic updates are on. Next: " + screens.NextRun(msg.S, m.now()).Format("Monday, January 2") + ".", Kind: components.StatusSuccess}), true
		case !msg.S.On && was:
			return m, m.setStatus(components.Status{Text: "Automatic updates are off."}), true
		}
		return m, nil, true
	}
	return m, nil, false
}

// pendingAfter counts a fresh result's pending updates.
func pendingAfter(v *screens.UpdaterView, r core.AppsScan) []core.UpdItem {
	var out []core.UpdItem
	for _, it := range r.Items {
		if v.Live(it) && !it.Optional {
			out = append(out, it)
		}
	}
	return out
}

// activeRow is the queue row installing or waiting for an update.
func activeRow(v *screens.UpdaterView, id string) *screens.UpdQueueRow {
	for i := len(v.Queue) - 1; i >= 0; i-- {
		q := &v.Queue[i]
		if q.It.ID == id && (q.St == "queued" || q.St == "down" || q.St == "inst") {
			return q
		}
	}
	return nil
}

// setPinned marks an update pinned or not, in every list.
func setPinned(v *screens.UpdaterView, id string, pin bool) {
	set := func(l []core.UpdItem) {
		for i := range l {
			if l[i].ID == id {
				l[i].Pinned = pin
			}
		}
	}
	set(v.Items)
	if v.Apps != nil {
		set(v.Apps.Items)
	}
}

// startQueue starts the queue, or starts more of it while it runs.
func (m *Model) startQueue() tea.Cmd {
	d := &m.data.Updater
	if !d.QRunning {
		m.more.us.askedAdmin = false
		d.QRunning = true
	}
	d.QPaused = false
	return m.pumpQueue()
}

func updAlone(q screens.UpdQueueRow) bool { return q.It.Kind != "winget" || q.Interactive }

// pumpQueue starts what can start: up to three winget updates at once;
// Windows Update, Defender, pip, npm and an installer opened for the user
// run alone. When nothing is left, the queue ends.
func (m *Model) pumpQueue() tea.Cmd {
	x, d := &m.more, &m.data.Updater
	var cmds []tea.Cmd
	for !d.QPaused {
		var cur *screens.UpdQueueRow
		var busy []screens.UpdQueueRow
		for i := range d.Queue {
			q := &d.Queue[i]
			switch q.St {
			case "down", "inst":
				busy = append(busy, *q)
			case "queued":
				if cur == nil {
					cur = q
				}
			}
		}
		if cur == nil || len(busy) >= updPar {
			break
		}
		if len(busy) > 0 {
			blocked := updAlone(*cur)
			for _, b := range busy {
				blocked = blocked || updAlone(b)
			}
			if blocked {
				break
			}
		}
		if cur.It.Admin && !d.Status.Admin {
			cur.St = "admin"
			if !x.us.askedAdmin {
				x.us.askedAdmin = true
				cmds = append(cmds, m.setStatus(components.Status{Text: "Open ATLAS as administrator to install Windows updates and system components.", Kind: components.StatusWarning}))
			}
			continue
		}
		cur.St, cur.P, cur.Wait = "down", 0, false
		cmds = append(cmds, m.install(*cur))
	}
	if d.QRunning && !d.QPaused {
		running := false
		for _, q := range d.Queue {
			running = running || q.St == "down" || q.St == "inst" || q.St == "queued"
		}
		if !running {
			cmds = append(cmds, m.queueFinished())
		}
	} else if d.QPaused {
		running := false
		for _, q := range d.Queue {
			running = running || q.St == "down" || q.St == "inst"
		}
		if !running {
			d.QRunning = false
		}
	}
	return tea.Batch(cmds...)
}

func (m *Model) install(q screens.UpdQueueRow) tea.Cmd {
	svc := m.more.updater
	it, inter := q.It, q.Interactive
	cmd, cancel := updJob(func(ctx context.Context, ch chan<- tea.Msg) {
		r := svc.Install(ctx, it, inter, func(p core.UpdProgress) { emit(ch, updInstProgMsg{id: it.ID, p: p}) })
		if ctx.Err() != nil && r.St != "done" {
			r = core.UpdResult{St: "cancel", Msg: "Cancelled"}
		}
		ch <- updInstDoneMsg{id: it.ID, r: r}
	})
	m.more.us.inst[it.ID] = cancel
	return cmd
}

// queueFinished says how the run went (this run only) and checks again
// for what was updated.
func (m *Model) queueFinished() tea.Cmd {
	d := &m.data.Updater
	d.QRunning = false
	done, fail, adm := 0, 0, 0
	rescanApps, rescanDev := false, false
	for i := range d.Queue {
		q := &d.Queue[i]
		if q.Told {
			continue
		}
		switch q.St {
		case "done":
			done++
			rescanApps = rescanApps || q.It.Kind == "winget"
			rescanDev = rescanDev || q.It.Kind == "pip" || q.It.Kind == "npm"
		case "fail":
			fail++
		case "admin":
			adm++
		}
		if q.St == "done" || q.St == "fail" || q.St == "admin" || q.St == "cancel" {
			q.Told = true
		}
	}
	var cmds []tea.Cmd
	if done+fail+adm > 0 {
		msg := []string{updPlural(done, "1 update installed.", "%d updates installed.")}
		if fail > 0 {
			msg = append(msg, fmt.Sprintf("%d failed.", fail))
		}
		if adm > 0 {
			msg = append(msg, fmt.Sprintf("%d waiting for administrator rights.", adm))
		}
		if d.Reboot && done > 0 {
			msg = append(msg, "Save your work and restart when you can.")
		}
		kind := components.StatusSuccess
		switch {
		case fail > 0 && done == 0:
			kind = components.StatusError
		case fail > 0 || adm > 0:
			kind = components.StatusWarning
		}
		cmds = append(cmds, m.setStatus(components.Status{Text: strings.Join(msg, " "), Kind: kind}))
	}
	later := func(what string) tea.Cmd {
		return tea.Tick(1500*time.Millisecond, func(time.Time) tea.Msg { return updRescanMsg{what: what} })
	}
	if rescanApps {
		cmds = append(cmds, later("apps"))
	}
	if rescanDev && d.Dev != nil {
		cmds = append(cmds, later("dev"))
	}
	return tea.Batch(cmds...)
}

// queueAction pauses, resumes, cancels, clears or retries.
func (m Model) queueAction(msg screens.UpdQueueMsg) (Model, tea.Cmd, bool) {
	x, d := &m.more, &m.data.Updater
	say := func(text string) tea.Cmd { return m.setStatus(components.Status{Text: text}) }
	switch msg.Action {
	case "pause":
		d.QPaused = true
		cmd := m.pumpQueue()
		return m, tea.Batch(cmd, say("Stops after what is installing now finishes.")), true
	case "resume":
		cmd := m.startQueue()
		return m, tea.Batch(cmd, say("Resuming.")), true
	case "cancel":
		after := false
		for i := range d.Queue {
			q := &d.Queue[i]
			switch q.St {
			case "queued":
				q.St = "cancel"
			case "down":
				if c := x.us.inst[q.It.ID]; c != nil {
					c()
				}
			case "inst":
				q.CancelAfter, after = true, true
			}
		}
		cmd := m.pumpQueue()
		text := "Queue cancelled. What was already installed stays."
		if after {
			text = "What is installing now will finish; the rest is cancelled."
		}
		return m, tea.Batch(cmd, say(text)), true
	case "clear":
		var keep []screens.UpdQueueRow
		for _, q := range d.Queue {
			if q.St == "down" || q.St == "inst" {
				keep = append(keep, q)
			}
		}
		d.Queue = keep
		return m, nil, true
	case "retry", "open":
		if msg.Index < 0 || msg.Index >= len(d.Queue) {
			return m, nil, true
		}
		q := &d.Queue[msg.Index]
		if q.St != "fail" && q.St != "cancel" && q.St != "admin" {
			return m, nil, true
		}
		*q = screens.UpdQueueRow{It: q.It, St: "queued", Interactive: msg.Action == "open"}
		cmd := m.startQueue()
		if msg.Action == "open" {
			return m, tea.Batch(cmd, say("The installer will open: follow its steps.")), true
		}
		return m, cmd, true
	}
	return m, nil, true
}

// updPlural picks one or many; many has a %d for n.
func updPlural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return fmt.Sprintf(many, n)
}
