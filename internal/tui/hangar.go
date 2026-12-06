package tui

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/hangar"
	"github.com/deepakraj1207/atlas/internal/tui/components"
	"github.com/deepakraj1207/atlas/internal/tui/nav"
	"github.com/deepakraj1207/atlas/internal/tui/screens"
)

// App Hangar's controller (StellarHub's hangar.js): what is installed,
// the winget search, and the queue, which installs one app at a time.

// hgState is App Hangar's running work.
type hgState struct {
	started bool
	scan    context.CancelFunc
	search  context.CancelFunc
	// inst stops the app downloading now.
	inst context.CancelFunc
	// userScan: the user asked for the check (it says how it ended).
	userScan bool
}

type (
	hgWrap struct {
		ch  chan tea.Msg
		msg tea.Msg
	}
	hgScanDoneMsg struct {
		r   core.HangarInstalled
		err error
	}
	hgSearchDoneMsg struct {
		q   string
		r   core.HangarSearch
		err error
	}
	hgInstProgMsg struct {
		id string
		p  core.UpdProgress
	}
	hgInstDoneMsg struct {
		id string
		r  core.HangarResult
	}
	hgHistMsg     struct{ runs []core.HangarRun }
	hgRescanMsg   struct{}
	hgExportedMsg struct {
		path string
		err  error
	}
)

func listenHg(ch chan tea.Msg) tea.Cmd {
	return func() tea.Msg {
		msg, ok := <-ch
		if !ok {
			return nil
		}
		return hgWrap{ch: ch, msg: msg}
	}
}

// hgJob runs work in the background; its messages come back wrapped.
func hgJob(work func(ctx context.Context, ch chan<- tea.Msg)) (tea.Cmd, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan tea.Msg, 64)
	go func() {
		defer close(ch)
		defer cancel()
		work(ctx, ch)
	}()
	return listenHg(ch), cancel
}

// hgScanAge: a kept result older than this is checked again on opening.
const hgScanAge = 10 * time.Minute

// ensureHangar reads the selection, the options, the kits and the last
// check the first time a tab is shown, then checks what is installed when
// that result is old.
func (m Model) ensureHangar() (Model, tea.Cmd) {
	x, d := &m.more, &m.data.Hangar
	svc := x.hangar
	if svc == nil || x.hg.started {
		return m, nil
	}
	x.hg.started = true
	d.Inst = map[string]bool{}
	p := svc.Prefs()
	d.Sel, d.Opts, d.Kits = p.Sel, p.Opts, p.Kits
	d.Status = svc.Status(context.Background())
	d.StatusKnown = true
	if c := svc.Cached(); c != nil {
		applyInstalled(d, *c)
	}
	cmds := []tea.Cmd{m.hgLoadHistory()}
	if d.Status.Winget && (!d.Scanned || m.now().Sub(d.InstAt) > hgScanAge) {
		cmds = append(cmds, m.hgScan(false))
	}
	return m, tea.Batch(cmds...)
}

func applyInstalled(d *screens.HangarView, r core.HangarInstalled) {
	d.Inst = map[string]bool{}
	for _, id := range r.Installed {
		d.Inst[id] = true
	}
	d.InstAt, d.Scanned = r.At, true
	if !r.Winget {
		d.Status.Winget = false
	}
}

func (m *Model) hgScan(user bool) tea.Cmd {
	x, d := &m.more, &m.data.Hangar
	if x.hangar == nil || x.hg.scan != nil {
		return nil
	}
	svc := x.hangar
	d.Scanning, d.ScanErr = true, ""
	x.hg.userScan = user
	cmd, cancel := hgJob(func(ctx context.Context, ch chan<- tea.Msg) {
		ctx, stop := context.WithTimeout(ctx, 5*time.Minute)
		defer stop()
		r, err := svc.ScanInstalled(ctx)
		ch <- hgScanDoneMsg{r: r, err: err}
	})
	x.hg.scan = cancel
	return cmd
}

func (m Model) hgLoadHistory() tea.Cmd {
	svc := m.more.hangar
	if svc == nil {
		return nil
	}
	return func() tea.Msg { return hgHistMsg{runs: svc.History()} }
}

func (m *Model) hgSavePrefs() tea.Cmd {
	d := &m.data.Hangar
	if err := m.more.hangar.SavePrefs(core.HangarPrefs{Sel: d.Sel, Opts: d.Opts, Kits: d.Kits}); err != nil {
		return m.setStatus(components.Status{Text: "Couldn't save App Hangar's settings: " + core.Sentence(err.Error()), Kind: components.StatusError})
	}
	return nil
}

func (m *Model) hgSay(text string, kind components.StatusKind) tea.Cmd {
	return m.setStatus(components.Status{Text: text, Kind: kind})
}

// updateHangar handles App Hangar's messages; ok is false for every other
// message.
func (m Model) updateHangar(msg tea.Msg) (Model, tea.Cmd, bool) {
	if w, ok := msg.(hgWrap); ok {
		next, cmd, _ := m.updateHangar(w.msg)
		return next, tea.Batch(cmd, listenHg(w.ch)), true
	}
	x, d := &m.more, &m.data.Hangar
	svc := x.hangar
	switch msg.(type) {
	case screens.HgLoadMsg, screens.HgScanMsg, screens.HgSelectMsg, screens.HgClearSelMsg, screens.HgUndoMsg, screens.HgOptsMsg,
		screens.HgSearchMsg, screens.HgEnqueueMsg, screens.HgQueueMsg, screens.HgKitSaveMsg, screens.HgKitDeleteMsg,
		screens.HgKitExportMsg, screens.HgKitImportMsg, screens.HgHistClearMsg:
		if svc == nil {
			return m, nil, true
		}
	}
	switch msg := msg.(type) {
	case screens.HgLoadMsg:
		next, cmd := m.ensureHangar()
		return next, cmd, true
	case screens.HgScanMsg:
		return m, m.hgScan(true), true
	case hgRescanMsg:
		return m, m.hgScan(false), true
	case hgScanDoneMsg:
		x.hg.scan = nil
		d.Scanning = false
		if msg.err != nil {
			d.ScanErr = core.Sentence(msg.err.Error())
			if x.hg.userScan {
				return m, m.hgSay("Couldn't check what's installed: "+d.ScanErr, components.StatusError), true
			}
			return m, nil, true
		}
		applyInstalled(d, msg.r)
		if x.hg.userScan && msg.r.Winget {
			return m, m.hgSay(fmt.Sprintf("%d apps from the catalog are installed.", d.CatalogInstalled()), components.StatusInfo), true
		}
		return m, nil, true

	case screens.HgSelectMsg:
		changed := 0
		if msg.On {
			for _, a := range msg.Apps {
				if !d.IsSel(a.ID) {
					d.Sel = append(d.Sel, hangar.AppOf(a))
					changed++
				}
			}
		} else {
			out := d.Sel[:0:0]
			drop := map[string]bool{}
			for _, a := range msg.Apps {
				drop[a.ID] = true
			}
			for _, a := range d.Sel {
				if drop[a.ID] {
					changed++
					continue
				}
				out = append(out, a)
			}
			d.Sel = out
		}
		cmds := []tea.Cmd{m.hgSavePrefs()}
		if msg.Say != "" {
			cmds = append(cmds, m.hgSay(msg.Say, components.StatusInfo))
		}
		return m, tea.Batch(cmds...), true
	case screens.HgClearSelMsg:
		if len(d.Sel) == 0 {
			return m, nil, true
		}
		d.SelUndo, d.Sel = d.Sel, nil
		return m, tea.Batch(m.hgSavePrefs(), m.hgSay("Selection cleared. Press u to undo.", components.StatusInfo)), true
	case screens.HgUndoMsg:
		switch msg.What {
		case "sel":
			for _, a := range d.SelUndo {
				if !d.IsSel(a.ID) {
					d.Sel = append(d.Sel, a)
				}
			}
			d.SelUndo = nil
			return m, m.hgSavePrefs(), true
		case "kit":
			if d.KitUndo != nil {
				d.Kits = append([]core.HangarKit{*d.KitUndo}, d.Kits...)
				d.KitUndo = nil
			}
			return m, m.hgSavePrefs(), true
		case "hist":
			if len(d.HistUndo) == 0 {
				return m, nil, true
			}
			if err := svc.RestoreHistory(d.HistUndo); err != nil {
				return m, m.hgSay("Couldn't put the history back: "+core.Sentence(err.Error()), components.StatusError), true
			}
			d.Hist, d.HistUndo = d.HistUndo, nil
			return m, nil, true
		}
		return m, nil, true
	case screens.HgOptsMsg:
		was := d.Opts
		d.Opts = msg.Opts
		text := ""
		switch {
		case was.Scope != msg.Opts.Scope:
			text = map[string]string{"": "Each app installs the way it prefers.", "user": "Apps install only for your account.",
				"machine": "Apps install for everyone on this PC."}[msg.Opts.Scope]
		case msg.Opts.Skip:
			text = "Apps that are already installed are skipped."
		default:
			text = "Apps that are already installed are installed again (updated)."
		}
		return m, tea.Batch(m.hgSavePrefs(), m.hgSay(text, components.StatusInfo)), true

	case screens.HgSearchMsg:
		if x.hg.search != nil {
			x.hg.search()
		}
		q := msg.Q
		d.Searching, d.SearchErr = q, ""
		cmd, cancel := hgJob(func(ctx context.Context, ch chan<- tea.Msg) {
			ctx, stop := context.WithTimeout(ctx, 2*time.Minute)
			defer stop()
			r, err := svc.Search(ctx, q)
			ch <- hgSearchDoneMsg{q: q, r: r, err: err}
		})
		x.hg.search = cancel
		return m, cmd, true
	case hgSearchDoneMsg:
		if msg.q != d.Searching {
			return m, nil, true // a newer search took over
		}
		x.hg.search = nil
		d.Searching = ""
		if msg.err != nil {
			d.Search, d.SearchErr = core.HangarSearch{Q: msg.q}, core.Sentence(msg.err.Error())
			return m, nil, true
		}
		d.Search = msg.r
		for _, f := range msg.r.Items {
			if f.Installed {
				d.Inst[f.ID] = true
			}
		}
		return m, nil, true

	case screens.HgEnqueueMsg:
		run := strconv.FormatInt(m.now().UnixMilli(), 10)
		added := 0
		for _, a := range msg.Apps {
			if d.InQueue(a.ID) {
				continue
			}
			row := screens.HgQueueRow{A: hangar.AppOf(a), St: "queued", Run: run, O: msg.Opts}
			if msg.Opts.Skip && d.Inst[a.ID] {
				row.St, row.Msg, row.Told = "skip", "Already installed", true
			} else {
				added++
			}
			d.Queue = append(d.Queue, row)
		}
		var cmds []tea.Cmd
		if msg.FromSel {
			drop := map[string]bool{}
			for _, a := range msg.Apps {
				drop[a.ID] = true
			}
			keep := d.Sel[:0:0]
			for _, a := range d.Sel {
				if !drop[a.ID] {
					keep = append(keep, a)
				}
			}
			d.Sel = keep
			cmds = append(cmds, m.hgSavePrefs())
		}
		if mod, ok := m.screens[nav.AppHangar].(*screens.Module); ok {
			mod.Open("Queue")
		}
		cmds = append(cmds, m.hgStart(), m.hgSay(screens.HgPlural(added, "1 app is on its way.", "%d apps are on their way."), components.StatusInfo))
		return m, tea.Batch(cmds...), true
	case hgInstProgMsg:
		if q := hgActive(d, msg.id); q != nil {
			if msg.p.St == "down" || msg.p.St == "inst" {
				q.St = msg.p.St
			}
			if msg.p.P >= 0 {
				q.P = msg.p.P
			}
			if msg.p.MB > 0 {
				q.MB = msg.p.MB
			}
			q.Wait = msg.p.Wait
			if l := strings.TrimSpace(msg.p.Line); l != "" && strings.Trim(l, " -\\|/█▒") != "" {
				q.Last = l
			}
		}
		return m, nil, true
	case hgInstDoneMsg:
		x.hg.inst = nil
		var cmds []tea.Cmd
		if q := hgActive(d, msg.id); q != nil {
			st := msg.r.St
			if st == "" || st == "queued" {
				st = "fail"
			}
			q.St, q.Msg, q.Info, q.Wait = st, msg.r.Msg, msg.r.Info, false
			if msg.r.MB > 0 {
				q.MB = msg.r.MB
			}
			if q.CancelAfter && q.St != "done" {
				q.St = "cancel"
			}
			if q.St == "done" {
				q.P = 1
				d.Inst[q.A.ID] = true
			}
			if msg.r.Reboot {
				d.Reboot = true
			}
			if q.CancelAfter {
				for i := range d.Queue {
					if d.Queue[i].St == "queued" {
						d.Queue[i].St = "cancel"
					}
				}
			}
		}
		cmds = append(cmds, m.hgPump())
		return m, tea.Batch(cmds...), true
	case screens.HgQueueMsg:
		return m.hgQueueAction(msg)

	case screens.HgKitSaveMsg:
		k := m.hgSaveKit(msg.Name, msg.Apps)
		return m, tea.Batch(m.hgSavePrefs(), m.hgSay("Kit “"+k.Name+"” saved. It's in App Hangar › Kits.", components.StatusSuccess)), true
	case screens.HgKitDeleteMsg:
		for i, k := range d.Kits {
			if k.ID == msg.ID {
				kk := k
				d.KitUndo = &kk
				d.Kits = append(d.Kits[:i:i], d.Kits[i+1:]...)
				return m, tea.Batch(m.hgSavePrefs(), m.hgSay("Kit “"+k.Name+"” deleted. Press u to undo.", components.StatusInfo)), true
			}
		}
		return m, nil, true
	case screens.HgKitExportMsg:
		k := msg.Kit
		return m, func() tea.Msg {
			path, err := svc.ExportKit(k)
			return hgExportedMsg{path: path, err: err}
		}, true
	case hgExportedMsg:
		if msg.err != nil {
			return m, m.hgSay("Couldn't save the file: "+core.Sentence(msg.err.Error()), components.StatusError), true
		}
		return m, m.hgSay("Kit saved to "+msg.path, components.StatusSuccess), true
	case screens.HgKitImportMsg:
		var name string
		var apps []core.HangarApp
		if strings.Contains(msg.Text, "HG1.") {
			n, a, ok := hangar.ParseCode(msg.Text)
			if !ok {
				return m, m.hgSay("That doesn't look like an App Hangar code.", components.StatusError), true
			}
			name, apps = n, a
		} else {
			k, err := svc.ImportKit(msg.Text)
			if err != nil {
				return m, m.hgSay("Couldn't import it: "+core.Sentence(err.Error()), components.StatusError), true
			}
			name, apps = k.Name, k.Apps
		}
		k := m.hgSaveKit(firstNonEmpty(name, "Imported kit"), apps)
		d.Imported = k.ID
		return m, tea.Batch(m.hgSavePrefs(), m.hgSay(fmt.Sprintf("Kit “%s” imported with %s. Untick what you don't want, then press Enter.", k.Name,
			screens.HgPlural(len(apps), "1 app", "%d apps")), components.StatusSuccess)), true

	case hgHistMsg:
		d.Hist, d.HistLoaded = msg.runs, true
		return m, nil, true
	case screens.HgHistClearMsg:
		old, err := svc.ClearHistory()
		if err != nil {
			return m, m.hgSay("Couldn't clear the history: "+core.Sentence(err.Error()), components.StatusError), true
		}
		d.HistUndo, d.Hist = old, nil
		return m, m.hgSay("History cleared. Press u to undo.", components.StatusInfo), true
	}
	return m, nil, false
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

// hgSaveKit adds a kit of the user's, newest first.
func (m *Model) hgSaveKit(name string, apps []core.HangarApp) core.HangarKit {
	d := &m.data.Hangar
	now := m.now()
	if r := []rune(strings.TrimSpace(name)); len(r) > 60 {
		name = string(r[:60])
	}
	k := core.HangarKit{ID: "k" + strconv.FormatInt(now.UnixMilli(), 36), Name: strings.TrimSpace(name), At: now}
	for _, a := range apps {
		a = hangar.AppOf(a)
		k.Apps = append(k.Apps, core.HangarApp{ID: a.ID, Name: a.Name, Source: a.Source})
	}
	for _, x := range d.Kits {
		if x.ID == k.ID {
			k.ID += "x"
		}
	}
	d.Kits = append([]core.HangarKit{k}, d.Kits...)
	return k
}

// hgActive is the queue row installing or waiting for an app.
func hgActive(d *screens.HangarView, id string) *screens.HgQueueRow {
	for i := len(d.Queue) - 1; i >= 0; i-- {
		if q := &d.Queue[i]; q.A.ID == id && q.Active() {
			return q
		}
	}
	return nil
}

// hgStart starts the queue (or keeps it going).
func (m *Model) hgStart() tea.Cmd {
	d := &m.data.Hangar
	d.QRunning, d.QPaused = true, false
	return m.hgPump()
}

// hgPump starts the next app when none is installing; with nothing left,
// the queue ends.
func (m *Model) hgPump() tea.Cmd {
	d := &m.data.Hangar
	running := false
	for _, q := range d.Queue {
		running = running || q.St == "down" || q.St == "inst"
	}
	if running {
		return nil
	}
	if d.QPaused {
		d.QRunning = false
		return nil
	}
	for i := range d.Queue {
		q := &d.Queue[i]
		if q.St != "queued" {
			continue
		}
		q.St, q.P, q.Wait = "down", 0, false
		return m.hgInstall(*q)
	}
	if d.QRunning {
		return m.hgEnded()
	}
	return nil
}

func (m *Model) hgInstall(q screens.HgQueueRow) tea.Cmd {
	svc := m.more.hangar
	a, o, run, inter := q.A, q.O, q.Run, q.Interactive
	cmd, cancel := hgJob(func(ctx context.Context, ch chan<- tea.Msg) {
		r := svc.Install(ctx, a, o, run, inter, func(p core.UpdProgress) { emit(ch, hgInstProgMsg{id: a.ID, p: p}) })
		if ctx.Err() != nil && r.St != "done" {
			r = core.HangarResult{St: "cancel", Msg: "Cancelled"}
		}
		ch <- hgInstDoneMsg{id: a.ID, r: r}
	})
	m.more.hg.inst = cancel
	return cmd
}

// hgEnded says how this run went, reads the history again and, when
// something was installed, checks again what is installed.
func (m *Model) hgEnded() tea.Cmd {
	d := &m.data.Hangar
	d.QRunning = false
	c := map[string]int{}
	for i := range d.Queue {
		q := &d.Queue[i]
		if q.Told {
			continue
		}
		switch q.St {
		case "done", "skip", "fail":
			c[q.St]++
			q.Told = true
		case "cancel":
			q.Told = true
		}
	}
	cmds := []tea.Cmd{m.hgLoadHistory()}
	if c["done"]+c["skip"]+c["fail"] > 0 {
		var msg []string
		if c["done"] > 0 || c["skip"] == 0 {
			msg = append(msg, screens.HgPlural(c["done"], "1 app installed.", "%d apps installed."))
		} else {
			msg = append(msg, screens.HgPlural(c["skip"], "1 was already installed.", "%d were already installed."))
		}
		if c["fail"] > 0 {
			msg = append(msg, screens.HgPlural(c["fail"], "1 failed.", "%d failed.")+" Press t in the queue to retry.")
		}
		if d.Reboot && c["done"] > 0 {
			msg = append(msg, "Restart the PC to finish some of them.")
		}
		kind := components.StatusSuccess
		switch {
		case c["fail"] > 0 && c["done"] == 0:
			kind = components.StatusError
		case c["fail"] > 0:
			kind = components.StatusWarning
		}
		cmds = append(cmds, m.hgSay(strings.Join(msg, " "), kind))
	}
	if c["done"] > 0 {
		cmds = append(cmds, tea.Tick(1200*time.Millisecond, func(time.Time) tea.Msg { return hgRescanMsg{} }))
	}
	return tea.Batch(cmds...)
}

// hgQueueAction pauses, resumes, cancels, clears, retries, opens an
// installer or removes a queued app.
func (m Model) hgQueueAction(msg screens.HgQueueMsg) (Model, tea.Cmd, bool) {
	d := &m.data.Hangar
	say := func(text string) tea.Cmd { return m.hgSay(text, components.StatusInfo) }
	row := func() *screens.HgQueueRow {
		if msg.Index < 0 || msg.Index >= len(d.Queue) {
			return nil
		}
		return &d.Queue[msg.Index]
	}
	reset := func(q *screens.HgQueueRow, interactive bool) {
		*q = screens.HgQueueRow{A: q.A, St: "queued", Run: q.Run, O: q.O, MB: q.MB, Interactive: interactive}
	}
	switch msg.Action {
	case "pause":
		d.QPaused = true
		return m, say("Stops after the app installing now finishes."), true
	case "resume":
		cmd := m.hgStart()
		return m, tea.Batch(cmd, say("Resuming.")), true
	case "cancel":
		after := false
		for i := range d.Queue {
			q := &d.Queue[i]
			switch q.St {
			case "queued":
				q.St = "cancel"
			case "down":
				if c := m.more.hg.inst; c != nil {
					c()
				}
			case "inst":
				q.CancelAfter, after = true, true
			}
		}
		text := "Queue cancelled. What was already installed stays."
		if after {
			text = "The app installing now will finish; the rest is cancelled."
		}
		return m, tea.Batch(m.hgPump(), say(text)), true
	case "clear":
		var keep []screens.HgQueueRow
		for _, q := range d.Queue {
			if q.Active() {
				keep = append(keep, q)
			}
		}
		d.Queue = keep
		return m, nil, true
	case "retry", "open":
		q := row()
		if q == nil || (q.St != "fail" && q.St != "cancel") {
			return m, nil, true
		}
		reset(q, msg.Action == "open")
		cmd := m.hgStart()
		if msg.Action == "open" {
			return m, tea.Batch(cmd, say("The installer will open: follow its steps.")), true
		}
		return m, cmd, true
	case "retryall":
		n := 0
		for i := range d.Queue {
			if q := &d.Queue[i]; q.St == "fail" || q.St == "cancel" {
				reset(q, false)
				n++
			}
		}
		if n == 0 {
			return m, nil, true
		}
		return m, m.hgStart(), true
	case "remove":
		q := row()
		if q == nil || q.St != "queued" {
			return m, nil, true
		}
		q.St, q.Told = "cancel", true
		return m, m.hgPump(), true
	}
	return m, nil, true
}
