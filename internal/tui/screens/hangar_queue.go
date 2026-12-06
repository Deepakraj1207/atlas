package screens

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/hangar"
	"github.com/deepakraj1207/atlas/internal/tui/components"
)

// HgQueue is App Hangar's Queue tab: apps install one at a time.
type HgQueue struct {
	idx   int
	namer kitNamer
}

// NewHgQueue creates the tab.
func NewHgQueue() *HgQueue { return &HgQueue{namer: newKitNamer()} }

// SelfScrolling: the tab fits itself to the height.
func (s *HgQueue) SelfScrolling() bool { return true }

// CapturesInput while typing a kit's name.
func (s *HgQueue) CapturesInput() bool { return s.namer.open }

// HandlesBack: Esc closes the name box.
func (s *HgQueue) HandlesBack(Context) bool { return s.namer.open }

// Update handles keys.
func (s *HgQueue) Update(msg tea.Msg, ctx Context) (Screen, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return s, nil
	}
	if s.namer.open {
		return s, s.namer.update(key)
	}
	d := ctx.Data.Hangar
	k := key.String()
	moveIdx(&s.idx, k, len(d.Queue))
	s.idx = clampIdx(s.idx, len(d.Queue))
	var cur *HgQueueRow
	if len(d.Queue) > 0 {
		cur = &d.Queue[s.idx]
	}
	c := HgCounts(d.Queue)
	q := func(a string) tea.Cmd { return send(HgQueueMsg{Action: a, Index: s.idx}) }
	switch k {
	case "p":
		switch {
		case d.QRunning && d.QPaused, !d.QRunning && c["queued"] > 0:
			return s, q("resume")
		case d.QRunning:
			return s, q("pause")
		}
	case "x":
		if d.QRunning {
			return s, q("cancel")
		}
	case "C":
		if !d.QRunning && len(d.Queue) > 0 {
			return s, q("clear")
		}
	case "enter":
		if cur != nil && (cur.St == "fail" || cur.St == "cancel") {
			return s, q("retry")
		}
	case "t":
		if c["fail"]+c["cancel"] > 0 {
			return s, q("retryall")
		}
	case "i":
		if cur != nil && cur.St == "fail" && cur.Info != nil && cur.Info.Interactive && cur.A.Source != "msstore" {
			return s, q("open")
		}
	case "backspace", "delete":
		if cur != nil && cur.St == "queued" {
			return s, q("remove")
		}
	case "K":
		var apps []core.HangarApp
		for _, r := range d.Queue {
			if r.St != "cancel" {
				apps = append(apps, r.A)
			}
		}
		return s, s.namer.start(apps)
	}
	return s, nil
}

// Hints lists the keys.
func (s *HgQueue) Hints(ctx Context) []components.KeyHint {
	if s.namer.open {
		return updHint("enter", "save", "esc", "cancel")
	}
	d := ctx.Data.Hangar
	c := HgCounts(d.Queue)
	var h []components.KeyHint
	switch {
	case d.QRunning && d.QPaused:
		h = updHint("p", "resume", "x", "cancel")
	case d.QRunning:
		h = updHint("p", "pause", "x", "cancel")
	case len(d.Queue) > 0:
		h = updHint("C", "clear the list")
		if c["queued"] > 0 {
			h = append(h, updHint("p", "resume")...)
		}
	}
	if len(d.Queue) > 0 {
		cur := d.Queue[clampIdx(s.idx, len(d.Queue))]
		switch cur.St {
		case "fail", "cancel":
			h = append(h, updHint("enter", "retry")...)
			if cur.Info != nil && cur.Info.Interactive && cur.A.Source != "msstore" {
				h = append(h, updHint("i", "open the installer")...)
			}
		case "queued":
			h = append(h, updHint("del", "remove from the queue")...)
		}
		if c["fail"]+c["cancel"] > 0 {
			h = append(h, updHint("t", "retry failed")...)
		}
		h = append(h, updHint("K", "save as a kit")...)
	}
	return h
}

// summary is StellarHub's box beside the queue: how it works, or how the
// run went.
func hgSummary(ctx Context, d HangarView, w int) []string {
	t := ctx.Theme
	c := HgCounts(d.Queue)
	if len(d.Queue) > 0 && c["queued"]+c["run"] == 0 {
		parts := []string{HgPlural(c["done"], "1 app installed.", "%d apps installed.")}
		if c["skip"] > 0 {
			parts = append(parts, HgPlural(c["skip"], "1 was already installed.", "%d were already installed."))
		}
		if c["fail"] > 0 {
			parts = append(parts, HgPlural(c["fail"], "1 failed.", "%d failed."))
		}
		if c["cancel"] > 0 {
			parts = append(parts, HgPlural(c["cancel"], "1 cancelled.", "%d cancelled."))
		}
		if d.Reboot {
			parts = append(parts, "Restart the PC to finish some of them.")
		}
		title := "Lift-off complete"
		if c["fail"] > 0 {
			title = "Finished, with some errors"
		}
		out := []string{t.Strong.Render(title)}
		out = append(out, wrapStyled(t.Muted, strings.Join(parts, " "), w)...)
		keys := "K saves them as a kit."
		if c["fail"]+c["cancel"] > 0 {
			keys = "t retries the failed ones. " + keys
		}
		return append(out, t.Subtle.Render(components.Truncate(keys, w)))
	}
	out := []string{t.Strong.Render("How it works")}
	out = append(out, wrapStyled(t.Muted, "Each app downloads from its publisher through winget and installs silently, one at a time. You can keep using ATLAS meanwhile.", w)...)
	scope := map[string]string{"machine": "Installing for everyone on this PC.", "user": "Installing only for your account.", "": "Each app installs the way it prefers."}[d.Opts.Scope]
	out = append(out, t.Subtle.Render(components.Truncate(scope, w)))
	if d.Opts.Scope == "machine" && !d.Status.Admin {
		out = append(out, wrapStyled(t.Warning, "Windows may ask for permission on each app. Open ATLAS as administrator to avoid it.", w)...)
	}
	return out
}

// View renders the tab.
func (s *HgQueue) View(ctx Context) string {
	return headed(ctx, "App Hangar", "Pick the apps you want and install them all at once.", s.body)
}

func (s *HgQueue) body(ctx Context) string {
	t := ctx.Theme
	d := ctx.Data.Hangar
	w := ctx.Width()
	if s.namer.open {
		return strings.Join(s.namer.view(ctx, w), "\n")
	}
	if len(d.Queue) == 0 {
		lines := []string{t.Strong.Render("The queue is empty"),
			t.Muted.Render(components.Truncate("Pick apps in the catalog or a kit, then press i to install.", w)), ""}
		lines = append(lines, hgSummary(ctx, d, w)...)
		return strings.Join(lines, "\n")
	}
	c := HgCounts(d.Queue)
	total := len(d.Queue) - c["cancel"]
	fin := c["done"] + c["skip"] + c["fail"]
	var now string
	for _, q := range d.Queue {
		if q.St == "down" {
			now = "Downloading " + q.A.Name + "…"
		}
		if q.St == "inst" {
			now = "Installing " + q.A.Name + "…"
		}
	}
	if now == "" {
		switch {
		case d.QPaused && c["queued"] > 0:
			now = "Paused"
		case total > 0 && c["queued"] == 0:
			now = "All done"
		default:
			now = "Ready for lift-off"
		}
	}
	p := HgProgress(d.Queue)
	head := []string{
		t.Strong.Render("Install queue") + "  " + t.Muted.Render(fmt.Sprintf("%.0f%% · %d of %d finished", p*100, fin, total)) + "  " + t.Accent.Render(components.Truncate(now, max(w-40, 10))),
		"  " + bar(max(w-4, 10), p),
		"  " + t.Success.Render(fmt.Sprintf("Installed %d", c["done"])) + t.Subtle.Render("  ·  ") +
			t.Muted.Render(fmt.Sprintf("Already installed %d", c["skip"])) + t.Subtle.Render("  ·  ") +
			t.Danger.Render(fmt.Sprintf("Failed %d", c["fail"])) + t.Subtle.Render("  ·  ") +
			t.Accent.Render(fmt.Sprintf("Waiting %d", c["queued"]+c["run"])),
		"",
	}
	foot := append([]string{""}, hgSummary(ctx, d, w)...)
	s.idx = clampIdx(s.idx, len(d.Queue))
	var lines []string
	selStart, selEnd := 0, 0
	nameW := min(max(w/3, 18), 30)
	for i, q := range d.Queue {
		if i == s.idx {
			selStart = len(lines)
		}
		icon := t.Muted.Render("·")
		switch q.St {
		case "done":
			icon = t.Success.Render("✓")
		case "fail":
			icon = t.Danger.Render("✗")
		case "skip":
			icon = t.Subtle.Render("–")
		case "cancel":
			icon = t.Subtle.Render("–")
		case "down", "inst":
			icon = t.Accent.Render("↓")
		}
		prefix, name := "  ", components.PadRight(components.Truncate(q.A.Name, nameW), nameW)
		if i == s.idx {
			prefix, name = t.Accent.Render("› "), t.Accent.Bold(true).Render(name)
		}
		mb := ""
		if q.MB > 0 {
			mb = UpdMB(q.MB)
		}
		st := hgState(q)
		stStyle := t.Muted
		if q.St == "fail" {
			stStyle = t.Danger
		}
		lines = append(lines, components.Truncate(prefix+icon+" "+name+"  "+t.Subtle.Render(components.PadRight(mb, 9))+stStyle.Render(st), w))
		if i == s.idx && q.St == "fail" {
			if q.Info != nil && q.Info.Hint != "" && !strings.Contains(st, q.Info.Hint) {
				lines = append(lines, wrapIndent(t.Muted, q.Info.Hint, w, "      ")...)
			}
			if q.Info != nil {
				var det []string
				for _, kv := range [][2]string{{"winget code", q.Info.Code}, {"Installer code", q.Info.ICode}, {"Failed step", q.Info.Step}, {"In use by", q.Info.Held}, {"Log", q.Info.Log}} {
					if kv[1] != "" && kv[1] != "?" {
						det = append(det, kv[0]+" "+kv[1])
					}
				}
				if len(det) > 0 {
					lines = append(lines, wrapIndent(t.Subtle, strings.Join(det, " · "), w, "      ")...)
				}
			}
		}
		if i == s.idx && (q.St == "down" || q.St == "inst") && q.Last != "" && ctx.Advanced() {
			lines = append(lines, "      "+t.Subtle.Render(components.Truncate(q.Last, w-6)))
		}
		if i == s.idx {
			selEnd = len(lines)
		}
	}
	avail := max(ctx.Height()-len(head)-len(foot), 3)
	out := append(head, windowLines(lines, selStart, selEnd, avail)...)
	return strings.Join(append(out, foot...), "\n")
}

// ---- History ----------------------------------------------------------------------

// HgHistory is App Hangar's History tab: every batch, with what worked
// and what didn't.
type HgHistory struct {
	idx   int
	namer kitNamer
}

// NewHgHistory creates the tab.
func NewHgHistory() *HgHistory { return &HgHistory{namer: newKitNamer()} }

// SelfScrolling: the tab fits itself to the height.
func (s *HgHistory) SelfScrolling() bool { return true }

// CapturesInput while typing a kit's name.
func (s *HgHistory) CapturesInput() bool { return s.namer.open }

// HandlesBack: Esc closes the name box.
func (s *HgHistory) HandlesBack(Context) bool { return s.namer.open }

func runApps(r core.HangarRun, only string) []core.HangarApp {
	var out []core.HangarApp
	for _, x := range r.Items {
		if only == "fail" && x.St != "fail" || only == "ok" && x.St == "fail" {
			continue
		}
		out = append(out, hangar.AppOf(core.HangarApp{ID: x.ID, Name: x.Name, Source: x.Source}))
	}
	return out
}

func runFails(r core.HangarRun) int {
	n := 0
	for _, x := range r.Items {
		if x.St == "fail" {
			n++
		}
	}
	return n
}

// Update handles keys.
func (s *HgHistory) Update(msg tea.Msg, ctx Context) (Screen, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return s, nil
	}
	if s.namer.open {
		return s, s.namer.update(key)
	}
	d := ctx.Data.Hangar
	k := key.String()
	moveIdx(&s.idx, k, len(d.Hist))
	s.idx = clampIdx(s.idx, len(d.Hist))
	var cur *core.HangarRun
	if len(d.Hist) > 0 {
		cur = &d.Hist[s.idx]
	}
	switch k {
	case "enter", "t":
		if cur != nil {
			apps := runApps(*cur, "fail")
			if len(apps) == 0 {
				apps = runApps(*cur, "")
			}
			return s, hgInstall(ctx, apps, false)
		}
	case "K":
		if cur != nil {
			return s, s.namer.start(runApps(*cur, "ok"))
		}
	case "C":
		if len(d.Hist) > 0 {
			return s, send(HgHistClearMsg{})
		}
	case "u":
		if len(d.HistUndo) > 0 {
			return s, send(HgUndoMsg{What: "hist"})
		}
	}
	return s, nil
}

// Hints lists the keys.
func (s *HgHistory) Hints(ctx Context) []components.KeyHint {
	if s.namer.open {
		return updHint("enter", "save", "esc", "cancel")
	}
	d := ctx.Data.Hangar
	var h []components.KeyHint
	if len(d.Hist) > 0 {
		what := "install again…"
		if runFails(d.Hist[clampIdx(s.idx, len(d.Hist))]) > 0 {
			what = "retry failed…"
		}
		h = updHint("enter", what, "K", "save as a kit", "C", "clear the history")
	}
	if len(d.HistUndo) > 0 {
		h = append(h, updHint("u", "undo")...)
	}
	return h
}

// View renders the tab.
func (s *HgHistory) View(ctx Context) string {
	return headed(ctx, "App Hangar", "Pick the apps you want and install them all at once.", s.body)
}

func (s *HgHistory) body(ctx Context) string {
	t := ctx.Theme
	d := ctx.Data.Hangar
	w := ctx.Width()
	if s.namer.open {
		return strings.Join(s.namer.view(ctx, w), "\n")
	}
	if !d.HistLoaded {
		return t.Muted.Render("Reading the history…")
	}
	ok, fail := 0, 0
	for _, r := range d.Hist {
		for _, x := range r.Items {
			switch x.St {
			case "done":
				ok++
			case "fail":
				fail++
			}
		}
	}
	last := "—"
	if len(d.Hist) > 0 {
		last = hgDate(d.Hist[0].At)
	}
	head := []string{t.Strong.Render("History") + "  " + t.Accent.Bold(true).Render(fmt.Sprint(ok)) + " " +
		t.Muted.Render(plural(ok, "app installed with App Hangar", "apps installed with App Hangar")),
		t.Subtle.Render(components.Truncate(fmt.Sprintf("Batches %d · Failed %d · Last batch %s · The history stays on this PC.", len(d.Hist), fail, last), w)), ""}
	if len(d.Hist) == 0 {
		return strings.Join(append(head, t.Strong.Render("Nothing installed with App Hangar yet"),
			t.Muted.Render(components.Truncate("Every batch you install shows up here, with what worked and what didn't.", w))), "\n")
	}
	s.idx = clampIdx(s.idx, len(d.Hist))
	var lines []string
	selStart, selEnd := 0, 0
	for i, r := range d.Hist {
		if i == s.idx {
			selStart = len(lines)
		}
		c := map[string]int{}
		for _, x := range r.Items {
			c[x.St]++
		}
		when := r.At.Local()
		scope := map[string]string{"machine": ", for everyone", "user": ", only for you"}[r.Scope]
		prefix, title := "  ", when.Format("Monday, January 2")
		if i == s.idx {
			prefix, title = t.Accent.Render("› "), t.Accent.Bold(true).Render(title)
		} else {
			title = t.Strong.Render(title)
		}
		chips := []string{}
		if c["done"] > 0 {
			chips = append(chips, t.Success.Render(fmt.Sprintf("%d installed", c["done"])))
		}
		if c["skip"] > 0 {
			chips = append(chips, t.Muted.Render(fmt.Sprintf("%d skipped", c["skip"])))
		}
		if c["fail"] > 0 {
			chips = append(chips, t.Danger.Render(fmt.Sprintf("%d failed", c["fail"])))
		}
		lines = append(lines, components.Truncate(prefix+title+" "+t.Subtle.Render(when.Format("15:04"))+"  "+
			t.Muted.Render(nApps(len(r.Items))+scope)+"  "+strings.Join(chips, "  "), w))
		var names []string
		for _, x := range r.Items {
			mark := "✓"
			switch x.St {
			case "fail":
				mark = "✗"
			case "skip":
				mark = "–"
			}
			names = append(names, mark+" "+firstNonEmptyS(x.Name, x.ID))
		}
		lines = append(lines, wrapIndent(t.Muted, strings.Join(names, "   "), w, "    ")...)
		for _, x := range r.Items {
			if x.St == "fail" && x.Msg != "" {
				lines = append(lines, wrapIndent(t.Danger, firstNonEmptyS(x.Name, x.ID)+": "+x.Msg, w, "    ")...)
			}
		}
		if i == s.idx {
			selEnd = len(lines)
		}
		lines = append(lines, "")
	}
	avail := max(ctx.Height()-len(head), 4)
	return strings.Join(append(head, windowLines(lines, selStart, selEnd, avail)...), "\n")
}
