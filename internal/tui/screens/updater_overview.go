package screens

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/components"
	"github.com/deepakraj1207/atlas/internal/tui/nav"
	"github.com/deepakraj1207/atlas/internal/updater"
)

// updEntry is one line the cursor can stop on.
type updEntry struct {
	it    *core.UpdItem
	group string // a group's "and N more": opens its tab
	label string
}

// itemState is what a row says on its right.
func itemState(ctx Context, d UpdaterView, it core.UpdItem) string {
	t := ctx.Theme
	switch {
	case d.Done[it.ID]:
		return t.Success.Render("✓ Updated")
	case d.Pinning[it.ID]:
		return t.Muted.Render("Working…")
	}
	for _, q := range d.Queue {
		if q.It.ID == it.ID && (q.St == "queued" || q.St == "down" || q.St == "inst") {
			if q.St == "queued" {
				return t.Muted.Render("Queued")
			}
			return t.Accent.Render(components.Truncate(qStateText(q), 22))
		}
	}
	return ""
}

// itemLines renders an update: checkbox, name, versions, size, state; its
// release notes under it when open.
func (u *UpdaterUI) itemLines(ctx Context, d UpdaterView, it core.UpdItem, sel, check bool, w int) []string {
	t := ctx.Theme
	prefix, st := "  ", t.Body.Render
	if sel {
		prefix, st = t.Accent.Render("› "), t.Accent.Bold(true).Render
	}
	box := ""
	if check {
		switch {
		case d.Done[it.ID]:
			box = t.Success.Render("[✓]") + " "
		case u.Sel[it.ID]:
			box = t.Accent.Render("[x]") + " "
		default:
			box = t.Muted.Render("[ ]") + " "
		}
	}
	verW, sizeW, stW := 28, 8, 24
	if w < 90 {
		verW, sizeW, stW = 22, 0, 14
	}
	nameW := max(w-lipgloss.Width(prefix+box)-verW-sizeW-stW-6, 12)
	name := st(components.Truncate(updater.DisplayName(it.Name), nameW))
	line := prefix + box + components.PadRight(name, nameW) + "  " + t.Muted.Render(components.PadRight(components.Truncate(UpdVersions(it), verW), verW))
	if sizeW > 0 {
		line += padLeft(t.Muted.Render(UpdMB(it.MB)), sizeW+2)
	}
	line += "  " + itemState(ctx, d, it)
	lines := []string{line}
	indent := strings.Repeat(" ", lipgloss.Width(prefix+box))
	if sub := updSub(it); sub != "" {
		lines = append(lines, indent+t.Subtle.Render(components.Truncate(sub, w-len(indent))))
	}
	if u.Open[it.ID] {
		notes := it.Notes
		url := ""
		if n := d.Notes[it.ID]; n != nil {
			notes, url = append(append([]string(nil), notes...), n.Notes...), n.URL
		}
		switch {
		case len(notes) > 0:
			for _, n := range notes {
				for i, l := range wrapLines(n, w-len(indent)-2) {
					b := "• "
					if i > 0 {
						b = "  "
					}
					lines = append(lines, indent+t.Muted.Render(b+l))
				}
			}
		case d.Notes[it.ID] == nil && it.Kind == "winget":
			lines = append(lines, indent+t.Muted.Render("Looking for the release notes…"))
		default:
			lines = append(lines, indent+t.Muted.Render("No release notes from the publisher."))
		}
		if url != "" {
			lines = append(lines, indent+t.Subtle.Render(url))
		}
	}
	return lines
}

// listKey handles the keys every list of updates shares: notes, select,
// update. ok is false for any other key.
func (u *UpdaterUI) listKey(k string, it *core.UpdItem, ctx Context) (tea.Cmd, bool) {
	d := ctx.Data.Updater
	switch k {
	case "enter":
		if it == nil {
			return nil, true
		}
		u.Open[it.ID] = !u.Open[it.ID]
		if u.Open[it.ID] && it.Kind == "winget" && d.Notes[it.ID] == nil {
			return send(UpdNotesMsg{ID: it.ID}), true
		}
		return nil, true
	case " ":
		if it == nil {
			return nil, true
		}
		if msg := u.toggle(d, *it); msg != "" {
			return status(msg), true
		}
		return nil, true
	case "u":
		if sel := u.Selected(d); len(sel) > 0 {
			return u.confirm("Update selected", sel, ctx), true
		}
		if it == nil {
			return nil, true
		}
		switch {
		case d.Done[it.ID]:
			return status(updater.DisplayName(it.Name) + " is already updated."), true
		case d.InQueue(it.ID):
			return status(updater.DisplayName(it.Name) + " is already in the queue."), true
		}
		return u.confirm("Update "+updater.DisplayName(it.Name), []core.UpdItem{*it}, ctx), true
	}
	return nil, false
}

// confirm previews installing updates; Enter adds them to the queue.
func (u *UpdaterUI) confirm(title string, items []core.UpdItem, ctx Context) tea.Cmd {
	d := ctx.Data.Updater
	var list []core.UpdItem
	for _, it := range items {
		if !d.InQueue(it.ID) && !d.Done[it.ID] {
			list = append(list, it)
		}
	}
	if len(list) == 0 {
		return status("That's already in the queue.")
	}
	for _, it := range list {
		delete(u.Sel, it.ID)
	}
	return send(ShowActionPreviewMsg{Plan: UpdatePlan(title, list, d.Status.Admin), Confirm: UpdEnqueueMsg{Items: list}})
}

func status(text string) tea.Cmd {
	return send(StatusMsg{Status: components.Status{Text: text}})
}

// updateAll queues everything pending (not optional, not in the queue).
func (u *UpdaterUI) updateAll(title string, list []core.UpdItem, ctx Context) tea.Cmd {
	d := ctx.Data.Updater
	if !d.Checked() {
		return status("Check for updates first: press c.")
	}
	var ids []core.UpdItem
	for _, it := range list {
		if !it.Optional && d.Live(it) && !d.InQueue(it.ID) {
			ids = append(ids, it)
		}
	}
	if len(ids) == 0 {
		if len(list) > 0 && d.QRunning {
			return status("Everything pending is already in the queue.")
		}
		return status("Everything is up to date.")
	}
	return u.confirm(title, ids, ctx)
}

// Checked: there are results to show (this session's or kept ones).
func (v UpdaterView) Checked() bool { return v.Apps != nil || v.Win != nil }

// queueKey handles the queue's keys.
func queueKey(k string, d UpdaterView) (tea.Cmd, bool) {
	switch k {
	case "p":
		if !d.QRunning {
			if hasQueued(d) {
				return send(UpdQueueMsg{Action: "resume"}), true
			}
			return nil, false
		}
		if d.QPaused {
			return send(UpdQueueMsg{Action: "resume"}), true
		}
		return send(UpdQueueMsg{Action: "pause"}), true
	case "x":
		if d.QRunning {
			return send(UpdQueueMsg{Action: "cancel"}), true
		}
	case "C":
		if !d.QRunning && len(d.Queue) > 0 {
			return send(UpdQueueMsg{Action: "clear"}), true
		}
	case "t":
		for i, q := range d.Queue {
			if q.St == "fail" || q.St == "admin" {
				return send(UpdQueueMsg{Action: "retry", Index: i}), true
			}
		}
	case "i":
		for i, q := range d.Queue {
			if q.St == "fail" && q.Info != nil && q.Info.Interactive && q.It.Kind == "winget" && !strings.EqualFold(q.It.Source, "msstore") {
				return send(UpdQueueMsg{Action: "open", Index: i}), true
			}
		}
	}
	return nil, false
}

func hasQueued(d UpdaterView) bool {
	for _, q := range d.Queue {
		if q.St == "queued" {
			return true
		}
	}
	return false
}

func queueHints(d UpdaterView) []components.KeyHint {
	var h []components.KeyHint
	switch {
	case d.QRunning && d.QPaused:
		h = append(h, components.KeyHint{Key: "p", Desc: "resume"}, components.KeyHint{Key: "x", Desc: "cancel"})
	case d.QRunning:
		h = append(h, components.KeyHint{Key: "p", Desc: "pause"}, components.KeyHint{Key: "x", Desc: "cancel"})
	case len(d.Queue) > 0:
		h = append(h, components.KeyHint{Key: "C", Desc: "clear"})
		if hasQueued(d) {
			h = append(h, components.KeyHint{Key: "p", Desc: "resume"})
		}
	}
	for _, q := range d.Queue {
		if q.St == "fail" || q.St == "admin" {
			h = append(h, components.KeyHint{Key: "t", Desc: "retry"})
			break
		}
	}
	for _, q := range d.Queue {
		if q.St == "fail" && q.Info != nil && q.Info.Interactive {
			h = append(h, components.KeyHint{Key: "i", Desc: "open the installer"})
			break
		}
	}
	return h
}

// queueView is the install queue: the total and each update's state.
func queueView(ctx Context, d UpdaterView, w, maxRows int) []string {
	t := ctx.Theme
	var live []UpdQueueRow
	done := 0
	for _, q := range d.Queue {
		if q.St != "cancel" {
			live = append(live, q)
			if q.St == "done" {
				done++
			}
		}
	}
	head := "Nothing queued"
	if len(live) > 0 {
		head = fmt.Sprintf("%.0f%% · %d of %d done", QProgress(d.Queue)*100, done, len(live))
	}
	if d.QPaused {
		head += " · paused: stops after what is installing now"
	}
	lines := []string{t.Strong.Render("Install queue") + "  " + t.Muted.Render(head)}
	if len(d.Queue) == 0 {
		lines = append(lines, t.Muted.Render("  The queue is empty. Check what you want to update or press U to update all."))
		var recent []string
		if d.Win != nil {
			for _, h := range d.Win.History {
				if h.OK && len(recent) < 3 {
					recent = append(recent, "  "+t.Success.Render("✓ ")+components.Truncate(h.Title, w-20)+"  "+t.Subtle.Render(h.Date.Format("Jan 2")))
				}
			}
		}
		if len(recent) > 0 {
			lines = append(lines, t.Subtle.Render("  Recently installed"))
			lines = append(lines, recent...)
		}
		return lines
	}
	if len(live) > 0 {
		lines = append(lines, "  "+bar(w-4, QProgress(d.Queue)))
	}
	shown := 0
	for _, q := range d.Queue {
		if shown == maxRows {
			lines = append(lines, t.Subtle.Render(fmt.Sprintf("  and %d more", len(d.Queue)-shown)))
			break
		}
		shown++
		icon := t.Muted.Render("·")
		switch q.St {
		case "done":
			icon = t.Success.Render("✓")
		case "fail":
			icon = t.Danger.Render("✗")
		case "admin":
			icon = t.Warning.Render("!")
		case "down", "inst":
			icon = t.Accent.Render("↓")
		case "cancel":
			icon = t.Subtle.Render("–")
		}
		name := components.Truncate(updater.DisplayName(q.It.Name), max(w/3, 16))
		lines = append(lines, "  "+icon+" "+components.PadRight(name, max(w/3, 16))+"  "+t.Muted.Render(components.Truncate(qStateText(q), w-max(w/3, 16)-8)))
		if q.St == "fail" && q.Info != nil && ctx.Advanced() {
			var det []string
			for _, kv := range [][2]string{{"winget code", q.Info.Code}, {"Installer code", q.Info.ICode}, {"Log", q.Info.Log}} {
				if kv[1] != "" {
					det = append(det, kv[0]+" "+kv[1])
				}
			}
			if len(det) > 0 {
				lines = append(lines, "      "+t.Subtle.Render(components.Truncate(strings.Join(det, " · "), w-8)))
			}
		}
	}
	return lines
}

func bar(w int, p float64) string {
	n := int(float64(w) * min(max(p, 0), 1))
	return strings.Repeat("█", n) + strings.Repeat("░", max(w-n, 0))
}

// ---- Overview ---------------------------------------------------------------------

// UpdOverview is the Overview tab: the pending count, the groups and the
// install queue.
type UpdOverview struct {
	ui  *UpdaterUI
	idx int
}

// NewUpdOverview creates the tab.
func NewUpdOverview(ui *UpdaterUI) *UpdOverview { return &UpdOverview{ui: ui} }

// SelfScrolling: the tab fits itself to the height.
func (s *UpdOverview) SelfScrolling() bool { return true }

func (s *UpdOverview) entries(d UpdaterView) []updEntry {
	var out []updEntry
	for _, c := range UpdCats {
		var all []core.UpdItem
		for _, it := range d.Items {
			if it.Cat == c && !it.Optional && !d.IsIgnored(it) && !it.Pinned {
				all = append(all, it)
			}
		}
		if len(all) == 0 {
			continue
		}
		n := 4
		if c == "apps" {
			n = 6
		}
		for i := range all[:min(n, len(all))] {
			it := all[i]
			out = append(out, updEntry{it: &it, group: c})
		}
		if len(all) > n {
			out = append(out, updEntry{group: c, label: fmt.Sprintf("and %d more", len(all)-n)})
		}
	}
	return out
}

// Update handles keys.
func (s *UpdOverview) Update(msg tea.Msg, ctx Context) (Screen, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return s, nil
	}
	d := ctx.Data.Updater
	k := key.String()
	es := s.entries(d)
	moveIdx(&s.idx, k, len(es))
	s.idx = clampIdx(s.idx, len(es))
	var cur *updEntry
	if len(es) > 0 {
		cur = &es[s.idx]
	}
	if cmd, ok := queueKey(k, d); ok {
		return s, cmd
	}
	switch k {
	case "c", "f5":
		if d.AppsScanning || d.WinScanning {
			return s, status("Already looking for updates…")
		}
		return s, send(UpdCheckMsg{What: "all"})
	case "U":
		return s, s.ui.updateAll("Update all", d.Items, ctx)
	case "g":
		if cur != nil {
			return s, s.ui.updateAll(UpdCatInfo[cur.group].Update, d.PendingIn(cur.group), ctx)
		}
	case "a":
		if cur != nil {
			s.ui.toggleGroup(d, d.PendingIn(cur.group))
		}
		return s, nil
	case "enter":
		if cur != nil && cur.it == nil {
			return s, send(NavigateMsg{Section: nav.ProgramUpdater, Tab: UpdCatInfo[cur.group].Tab})
		}
	}
	var it *core.UpdItem
	if cur != nil {
		it = cur.it
	}
	if cmd, ok := s.ui.listKey(k, it, ctx); ok {
		return s, cmd
	}
	return s, nil
}

// Hints lists the keys.
func (s *UpdOverview) Hints(ctx Context) []components.KeyHint {
	d := ctx.Data.Updater
	h := updHint("c", "check for updates")
	if len(d.Pending()) > 0 {
		h = append(h, updHint("↑/↓", "choose", "space", "select", "a", "whole group", "enter", "release notes", "u", "update…", "g", "update group…", "U", "update all…")...)
	}
	return append(h, queueHints(d)...)
}

// View renders the tab.
func (s *UpdOverview) View(ctx Context) string {
	return headed(ctx, "Program Updater", "Programs, Windows, Store and components up to date, in a single queue.", s.body)
}

func (s *UpdOverview) body(ctx Context) string {
	t := ctx.Theme
	d := ctx.Data.Updater
	w := ctx.Width()
	var head []string
	p := d.Pending()
	switch {
	case !d.Checked() && !d.AppsScanning:
		head = append(head, t.Title.Render("—")+" "+t.Muted.Render("pending updates"), t.Muted.Render("Not checked yet."),
			"", t.Strong.Render("Not checked yet"),
			t.Muted.Render(components.Wrap("Check for updates looks for new versions of your apps (winget), the Microsoft Store and Windows Update. Nothing is installed until you choose.", w)),
			t.Accent.Render("Press c to check for updates."))
	default:
		head = append(head, t.Title.Render(fmt.Sprint(len(p)))+" "+t.Muted.Render(plural(len(p), "pending update", "pending updates")), t.Muted.Render(components.Truncate(s.sub(ctx, d, p), w)))
	}
	if d.AppsCached && d.Apps != nil && !d.AppsScanning {
		head = append(head, t.Subtle.Render(components.Truncate("Last check: "+UpdAgo(ctx.Now, d.Apps.At)+". These results are from then. Check again to see what is new.", w)))
	}
	if d.WinScanning {
		head = append(head, t.Muted.Render(firstNonEmptyS(d.Prog["win"], "Searching Windows Update…"))+"  "+t.Accent.Render(bar(20, d.WinPct)))
	}
	if n := len(s.ui.Selected(d)); n > 0 {
		head = append(head, t.Accent.Render(fmt.Sprintf("%d selected", n))+t.Muted.Render("  u updates them · space unselects"))
	}
	head = append(head, errLines(ctx, d, w)...)
	head = append(head, "")
	q := queueView(ctx, d, w, 6)
	if len(d.Queue) > 0 {
		head = append(head, q...)
		head = append(head, "")
	}
	es := s.entries(d)
	s.idx = clampIdx(s.idx, len(es))
	var lines []string
	selStart, selEnd := 0, 0
	group := ""
	for i, e := range es {
		if e.group != group {
			group = e.group
			n := len(d.PendingIn(group))
			chip := t.Success.Render("Up to date")
			if n > 0 {
				chip = t.Muted.Render(fmt.Sprintf("%d pending", n))
				if group == "security" {
					chip = t.Warning.Render(fmt.Sprintf("%d pending", n)) + "  " + t.Subtle.Render("Best installed first")
				}
			}
			if len(lines) > 0 {
				lines = append(lines, "")
			}
			lines = append(lines, t.Strong.Render(UpdCatInfo[group].Name)+"  "+chip)
		}
		if i == s.idx {
			selStart = len(lines)
		}
		if e.it != nil {
			lines = append(lines, s.ui.itemLines(ctx, d, *e.it, i == s.idx, true, w)...)
		} else {
			pre := "  "
			if i == s.idx {
				pre = t.Accent.Render("› ")
			}
			lines = append(lines, pre+t.Subtle.Render(e.label+" · enter shows them all"))
		}
		if i == s.idx {
			selEnd = len(lines)
		}
	}
	if len(es) == 0 && d.Checked() && !d.AppsScanning && !d.WinScanning && d.AppsErr == "" && d.WinErr == "" {
		lines = append(lines, t.Success.Render("✓ Everything is up to date"), t.Muted.Render("winget, the Store and Windows Update have nothing new for this PC."))
	}
	if d.AppsScanning && d.Apps == nil {
		lines = append(lines, t.Muted.Render(firstNonEmptyS(d.Prog["apps"], "Looking for updates…")))
	}
	if len(d.Queue) == 0 {
		lines = append(lines, "")
		lines = append(lines, q...)
	}
	avail := max(ctx.Height()-len(head), 4)
	return strings.Join(head, "\n") + "\n" + strings.Join(windowLines(lines, selStart, selEnd, avail), "\n")
}

func (s *UpdOverview) sub(ctx Context, d UpdaterView, p []core.UpdItem) string {
	var parts []string
	if d.AppsScanning {
		return firstNonEmptyS(d.Prog["apps"], "Looking for updates…")
	}
	tot, known := 0.0, 0
	for _, it := range p {
		if it.MB >= 0 {
			tot += it.MB
			known++
		}
	}
	switch {
	case len(p) > 0 && known > 0 && tot > 0:
		parts = append(parts, UpdMB(tot)+" known to download.")
	case len(p) == 0 && (d.AppsErr != "" || (d.Apps != nil && !d.Apps.Winget)):
		parts = append(parts, "Your apps couldn't be checked.")
	case len(p) == 0:
		parts = append(parts, "Everything is up to date.")
	}
	if d.Apps != nil {
		parts = append(parts, "Last checked "+UpdAgo(ctx.Now, d.Apps.At)+".")
	}
	if d.WinScanning {
		parts = append(parts, "Windows Update is still searching.")
	}
	return strings.Join(parts, " ")
}

// errLines are the apps and Windows errors, never shown as "up to date".
func errLines(ctx Context, d UpdaterView, w int) []string {
	t := ctx.Theme
	var out []string
	switch {
	case d.Apps != nil && !d.Apps.Winget && d.Status.Windows:
		out = append(out, wrapStyled(t.Warning, "winget isn't available on this PC, so ATLAS can't check your apps for updates. Install or update App Installer from the Microsoft Store, then check again.", w)...)
	case d.AppsErr == "offline":
		out = append(out, wrapStyled(t.Warning, "Couldn't check for updates (no internet?). Press c to retry.", w)...)
	case d.AppsErr != "":
		out = append(out, wrapStyled(t.Warning, "Couldn't ask winget: "+d.AppsErr+". Press c to retry.", w)...)
	}
	if d.WinErr != "" {
		out = append(out, wrapStyled(t.Warning, "Couldn't search Windows Update: "+d.WinErr+". Press c to retry.", w)...)
	}
	return out
}
