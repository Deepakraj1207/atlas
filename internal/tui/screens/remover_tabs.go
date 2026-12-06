package screens

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/components"
)

// ---- Watch ------------------------------------------------------------------------

// RemoverWatch is the Watch tab: a snapshot before an install and another
// after it, so what the installer created can be removed exactly.
type RemoverWatch struct {
	flow   *RemoverFlowUI
	name   textinput.Model
	naming bool
	idx    int
}

// NewRemoverWatch creates the tab.
func NewRemoverWatch(flow *RemoverFlowUI) *RemoverWatch {
	in := textinput.New()
	in.Prompt = ""
	in.Placeholder = "What are you installing (for example, a plugin)"
	in.CharLimit = 80
	in.Cursor.SetMode(cursor.CursorStatic)
	return &RemoverWatch{flow: flow, name: in}
}

// SelfScrolling: the tab fits itself to the height.
func (s *RemoverWatch) SelfScrolling() bool { return true }

// CapturesInput while the name is typed or the flow is open.
func (s *RemoverWatch) CapturesInput() bool { return s.naming || s.flow.Open() }

// HandlesBack while the flow is open.
func (s *RemoverWatch) HandlesBack(ctx Context) bool { return ctx.Data.Remover.Flow != nil }

func running(d RemoverView) *core.WatchTrace {
	for i := range d.Traces {
		if d.Traces[i].Status == "running" {
			return &d.Traces[i]
		}
	}
	return nil
}

func doneTraces(d RemoverView) []core.WatchTrace {
	var out []core.WatchTrace
	for _, t := range d.Traces {
		if t.Status != "running" {
			out = append(out, t)
		}
	}
	return out
}

// Update handles keys.
func (s *RemoverWatch) Update(msg tea.Msg, ctx Context) (Screen, tea.Cmd) {
	d := ctx.Data.Remover
	if d.Flow != nil {
		return s, s.flow.Update(msg, ctx)
	}
	s.flow.sync(d)
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return s, nil
	}
	k := key.String()
	if s.naming {
		switch k {
		case "esc":
			s.naming = false
			s.name.Blur()
		case "enter":
			s.naming = false
			s.name.Blur()
			name := strings.TrimSpace(s.name.Value())
			s.name.SetValue("")
			return s, send(RemoverWatchStartMsg{Name: name})
		default:
			var cmd tea.Cmd
			s.name, cmd = s.name.Update(msg)
			return s, cmd
		}
		return s, nil
	}
	if d.Busy != "" {
		return s, nil
	}
	if r := running(d); r != nil {
		switch k {
		case "f", "enter":
			return s, send(RemoverWatchStopMsg{ID: r.ID})
		case "x":
			return s, send(RemoverWatchCancelMsg{ID: r.ID})
		}
		return s, nil
	}
	list := doneTraces(d)
	moveIdx(&s.idx, k, len(list))
	switch k {
	case "n":
		s.naming = true
		return s, s.name.Focus()
	case "enter":
		if len(list) > 0 {
			tr := list[clampIdx(s.idx, len(list))]
			return s, send(RemoverTraceScanMsg{ID: tr.ID, Name: tr.Name})
		}
	case "d":
		if len(list) > 0 {
			tr := list[clampIdx(s.idx, len(list))]
			return s, send(ShowActionPreviewMsg{Plan: core.ActionPlan{
				Title:       "Forget the watched install " + tr.Name,
				WhatHappens: "ATLAS deletes its record of what this installer created. Nothing on the computer is touched.",
				WhatChanges: []string{"Deletes the record of " + tr.Name},
				Safety:      "Only ATLAS's own record is deleted.",
				Reversible:  "No: the record can't be made again without installing it again.",
				Available:   true, Destructive: true,
			}, Confirm: RemoverTraceDeleteMsg{ID: tr.ID, Name: tr.Name}})
		}
	}
	return s, nil
}

// Hints lists the keys.
func (s *RemoverWatch) Hints(ctx Context) []components.KeyHint {
	d := ctx.Data.Remover
	switch {
	case d.Flow != nil:
		return s.flow.Hints(ctx)
	case s.naming:
		return []components.KeyHint{{Key: "enter", Desc: "take the initial snapshot"}, {Key: "esc", Desc: "cancel"}}
	case d.Busy != "":
		return nil
	case running(d) != nil:
		return []components.KeyHint{{Key: "f", Desc: "finish"}, {Key: "x", Desc: "cancel"}}
	}
	h := []components.KeyHint{{Key: "n", Desc: "watch an install"}}
	if len(doneTraces(d)) > 0 {
		h = append(h, components.KeyHint{Key: "enter", Desc: "remove what it installed"}, components.KeyHint{Key: "d", Desc: "forget…"})
	}
	return h
}

// View renders the tab.
func (s *RemoverWatch) View(ctx Context) string {
	t := ctx.Theme
	d := ctx.Data.Remover
	w := ctx.Width()
	head := pageHead(ctx, "Watched installs", "Record what an installer creates", w) + "\n\n"
	s.flow.sync(d)
	switch {
	case !d.Available:
		return removerUnavailable(ctx, head, w)
	case d.Flow != nil:
		return s.flow.View(ctx, head)
	case !d.TracesRead:
		return head + t.Muted.Render("Reading…")
	}
	intro := t.Muted.Render(components.Wrap("ATLAS takes a snapshot of the system before you install something and another when it finishes. Then you can remove exactly what it created, without relying on its uninstaller.", w))
	var top []string
	top = append(top, intro, "")
	switch r := running(d); {
	case d.Busy != "":
		top = append(top, t.Accent.Render(d.Busy))
	case r != nil:
		top = append(top, t.Accent.Bold(true).Render("Watching: "+r.Name),
			t.Muted.Render(components.Wrap("Install the program as usual. When it finishes (and you have opened it once, if you want to capture its settings), come back and press f.", w)),
			t.Subtle.Render("Started "+agoText(r.Started, ctx.Now)+". Use the installer as usual; ATLAS only watches."))
	case s.naming:
		top = append(top, t.Subtle.Render("Name  ")+s.name.View(), t.Subtle.Render(components.Wrap("Files, registry, services and tasks as they are now are recorded. This takes a few seconds.", w)))
	default:
		top = append(top, t.Body.Render("Press n to watch an install."))
	}
	headTop := strings.Join(top, "\n") + "\n\n"
	list := doneTraces(d)
	if len(list) == 0 {
		return head + headTop + components.EmptyState{Title: "Watched installs", Message: "The installs you watch will appear here."}.Render(t, w)
	}
	s.idx = clampIdx(s.idx, len(list))
	inner := max(w-4, 20)
	var lines []string
	for i, tr := range list {
		prefix, style := "  ", t.Body.Render
		if i == s.idx && running(d) == nil && !s.naming {
			prefix, style = t.Accent.Render("› "), t.Accent.Bold(true).Render
		}
		left := prefix + style(or(tr.Name, "Unnamed")) + "  " + t.Subtle.Render(shortDate(tr.Stopped))
		right := t.Muted.Render(fmt.Sprintf("%d files and %d keys recorded", tr.Files, tr.Keys)) + "  " + padLeft(t.Muted.Render(MB(tr.Size)), 8)
		gap := max(inner-lipgloss.Width(left)-lipgloss.Width(right), 1)
		lines = append(lines, components.Truncate(left+strings.Repeat(" ", gap)+right, inner))
	}
	avail := max(ctx.Height()-strings.Count(head+headTop, "\n")-1, 4)
	bh := min(len(lines)+2, avail)
	return head + headTop + components.Box(t, fmt.Sprintf("Watched installs · %d", len(list)), strings.Join(windowLines(lines, s.idx, s.idx+1, bh-2), "\n"), w, bh)
}

// ---- Quarantine -------------------------------------------------------------------

// RemoverQuarantine is the Quarantine tab: what uninstalls removed, kept
// for a while so it can be put back.
type RemoverQuarantine struct {
	idx  int
	open string
	row  int
	sel  map[int]bool
}

// NewRemoverQuarantine creates the tab.
func NewRemoverQuarantine() *RemoverQuarantine { return &RemoverQuarantine{sel: map[int]bool{}} }

// SelfScrolling: the tab fits itself to the height.
func (q *RemoverQuarantine) SelfScrolling() bool { return true }

// HandlesBack while a session is open.
func (q *RemoverQuarantine) HandlesBack(ctx Context) bool { return q.open != "" }

// QuarantineDays are StellarHub's choices.
var QuarantineDays = []int{7, 14, 30}

func daysLeft(s core.QuarantineSession, days int, now time.Time) int {
	if now.IsZero() {
		now = time.Now()
	}
	return max(days-int(now.Sub(s.Created).Hours()/24), 0)
}

func (q *RemoverQuarantine) session(d RemoverView) *core.QuarantineSession {
	for i := range d.Sessions {
		if d.Sessions[i].ID == q.open {
			return &d.Sessions[i]
		}
	}
	return nil
}

// Update handles keys.
func (q *RemoverQuarantine) Update(msg tea.Msg, ctx Context) (Screen, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	d := ctx.Data.Remover
	if !ok || d.Busy != "" {
		return q, nil
	}
	k := key.String()
	st := d.Settings()
	if q.open != "" {
		s := q.session(d)
		if s == nil || k == "esc" || k == "backspace" {
			q.open = ""
			return q, nil
		}
		moveIdx(&q.row, k, len(s.Items))
		switch k {
		case " ":
			if len(s.Items) > 0 {
				it := s.Items[clampIdx(q.row, len(s.Items))]
				if it.Status != "done" || !it.Restorable {
					return q, send(StatusMsg{Status: components.Status{Text: "This item can't be put back."}})
				}
				q.sel[it.Idx] = !q.sel[it.Idx]
			}
		case "u":
			var only []int
			for _, it := range s.Items {
				if q.sel[it.Idx] {
					only = append(only, it.Idx)
				}
			}
			return q, restoreCmd(*s, only)
		case "d":
			return q, deleteCmd(*s)
		}
		return q, nil
	}
	moveIdx(&q.idx, k, len(d.Sessions))
	var cur *core.QuarantineSession
	if len(d.Sessions) > 0 {
		cur = &d.Sessions[clampIdx(q.idx, len(d.Sessions))]
	}
	switch k {
	case "enter":
		if cur != nil {
			q.open, q.row, q.sel = cur.ID, 0, map[int]bool{}
		}
	case "u":
		if cur != nil {
			return q, restoreCmd(*cur, nil)
		}
	case "d":
		if cur != nil {
			return q, deleteCmd(*cur)
		}
	case "E":
		n := 0
		for _, s := range d.Sessions {
			n += s.Count
		}
		if n == 0 {
			return q, send(StatusMsg{Status: components.Status{Text: "The quarantine is already empty."}})
		}
		return q, send(ShowActionPreviewMsg{Plan: core.ActionPlan{
			Title:       "Empty the quarantine: " + rplural(n, "{n} item", "{n} items"),
			WhatHappens: "ATLAS deletes everything kept in the quarantine. Uninstalls still waiting for a restart are kept.",
			WhatChanges: []string{"Deletes " + rplural(len(d.Sessions), "{n} saved uninstall", "{n} saved uninstalls") + " permanently"},
			Safety:      "Only the quarantine's copies are deleted; nothing else on the computer changes.",
			Reversible:  "No: this cannot be undone.",
			Available:   true, Destructive: true,
		}, Confirm: RemoverEmptyMsg{}})
	case "p":
		i := 0
		for n, v := range QuarantineDays {
			if v == st.QuarantineDays {
				i = n
			}
		}
		st.QuarantineDays = QuarantineDays[(i+1)%len(QuarantineDays)]
		return q, send(RemoverSettingsMsg{Settings: st, Note: fmt.Sprintf("The quarantine will empty itself after %d days.", st.QuarantineDays)})
	}
	return q, nil
}

func restoreCmd(s core.QuarantineSession, only []int) tea.Cmd {
	if s.Count == 0 {
		return send(StatusMsg{Status: components.Status{Text: "Nothing saved right now."}})
	}
	if !s.Restorable {
		return send(StatusMsg{Status: components.Status{Text: "It was deleted permanently: there is nothing to put back."}})
	}
	n := s.Count
	if only != nil {
		n = len(only)
	}
	what := "Puts back " + rplural(n, "{n} item", "{n} items") + " from " + s.Program
	return send(ShowActionPreviewMsg{Plan: core.ActionPlan{
		Title:       "Restore " + s.Program,
		WhatHappens: "ATLAS puts each item back where it was: files, registry keys, and tasks and services with their settings.",
		WhatChanges: []string{what},
		Safety:      "Something already at an original place is never overwritten.",
		Reversible:  "Yes: uninstall the program again to remove them.",
		Available:   true,
	}, Confirm: RemoverRestoreMsg{Session: s.ID, Only: only, Name: s.Program}})
}

func deleteCmd(s core.QuarantineSession) tea.Cmd {
	if s.WaitingRestart {
		return send(StatusMsg{Status: components.Status{Text: "Restart the PC first: some files are still waiting to be moved to the quarantine."}})
	}
	return send(ShowActionPreviewMsg{Plan: core.ActionPlan{
		Title:       "Delete " + s.Program + " from the quarantine",
		WhatHappens: "ATLAS deletes the saved copies of what this uninstall removed.",
		WhatChanges: []string{rplural(s.Count, "{n} item deleted permanently", "{n} items deleted permanently")},
		Safety:      "Only the quarantine's copies are deleted.",
		Reversible:  "No: this cannot be undone.",
		Available:   true, Destructive: true,
	}, Confirm: RemoverDeleteSessionMsg{Session: s.ID, Name: s.Program}})
}

// Hints lists the keys.
func (q *RemoverQuarantine) Hints(ctx Context) []components.KeyHint {
	if ctx.Data.Remover.Busy != "" {
		return nil
	}
	if q.open != "" {
		return []components.KeyHint{{Key: "↑/↓", Desc: "choose"}, {Key: "space", Desc: "select"}, {Key: "u", Desc: "restore…"},
			{Key: "d", Desc: "delete…"}, {Key: "esc", Desc: "back"}}
	}
	return []components.KeyHint{{Key: "↑/↓", Desc: "choose"}, {Key: "enter", Desc: "each item"}, {Key: "u", Desc: "restore…"},
		{Key: "d", Desc: "delete…"}, {Key: "E", Desc: "empty now…"}, {Key: "p", Desc: "days"}}
}

// View renders the tab.
func (q *RemoverQuarantine) View(ctx Context) string {
	t := ctx.Theme
	d := ctx.Data.Remover
	w := ctx.Width()
	head := pageHead(ctx, "Quarantine", "Saved uninstalls", w) + "\n\n"
	switch {
	case !d.Available:
		return removerUnavailable(ctx, head, w)
	case !d.SessionsRead:
		return head + t.Muted.Render("Reading the quarantine…")
	}
	st := d.Settings()
	var top []string
	top = append(top, t.Muted.Render(components.Wrap(fmt.Sprintf("What you remove when uninstalling is kept here for %d days in case you need it back.", st.QuarantineDays), w)))
	var days []string
	for _, n := range QuarantineDays {
		if n == st.QuarantineDays {
			days = append(days, t.Accent.Bold(true).Render(fmt.Sprintf("● %d days", n)))
		} else {
			days = append(days, t.Muted.Render(fmt.Sprintf("○ %d days", n)))
		}
	}
	top = append(top, t.Subtle.Render("Empties itself after (p)  ")+strings.Join(days, "   "))
	waiting, items, size := 0, 0, int64(0)
	for _, s := range d.Sessions {
		if s.WaitingRestart {
			waiting++
		}
		items += s.Count
		size += s.Size
	}
	if waiting > 0 {
		top = append(top, t.Warning.Render(components.Wrap(rplural(waiting, "1 uninstall is kept until the PC restarts: some of its files are still waiting to be moved.",
			"{n} uninstalls are kept until the PC restarts: some of their files are still waiting to be moved."), w)))
	}
	if d.Busy != "" {
		top = append(top, t.Accent.Render(d.Busy))
	}
	headTop := strings.Join(top, "\n") + "\n\n"
	avail := max(ctx.Height()-strings.Count(head+headTop, "\n")-1, 4)
	if len(d.Sessions) == 0 {
		return head + headTop + components.EmptyState{Title: "The quarantine is empty", Message: "Each item is saved exactly as it was: files, registry keys as .reg, and tasks and services with their settings. Restoring puts them back in place."}.Render(t, w)
	}
	if s := q.session(d); s != nil {
		return head + headTop + q.itemsView(ctx, *s, w, avail)
	}
	q.open = ""
	q.idx = clampIdx(q.idx, len(d.Sessions))
	inner := max(w-4, 20)
	var lines []string
	for i, s := range d.Sessions {
		prefix, style := "  ", t.Body.Render
		if i == q.idx {
			prefix, style = t.Accent.Render("› "), t.Accent.Bold(true).Render
		}
		left := prefix + style(s.Program) + "  " + t.Subtle.Render(shortDate(s.Created))
		var chips []string
		switch {
		case s.Mode == "delete":
			chips = append(chips, t.Subtle.Render("Deleted permanently"))
		case s.Restored:
			chips = append(chips, t.Success.Render("Restored"))
		}
		if s.WaitingRestart || s.PendingRestart > 0 {
			chips = append(chips, t.Warning.Render("Restart pending"))
		}
		if len(chips) > 0 {
			left += "  " + strings.Join(chips, " ")
		}
		right := t.Muted.Render(rplural(s.Count, "{n} item", "{n} items") + ", " + MB(s.Size))
		if s.Count > 0 && s.Restorable {
			right += "  " + t.Subtle.Render(rplural(daysLeft(s, st.QuarantineDays, ctx.Now), "{n} day left", "{n} days left"))
		}
		gap := max(inner-lipgloss.Width(left)-lipgloss.Width(right), 1)
		lines = append(lines, components.Truncate(left+strings.Repeat(" ", gap)+right, inner))
	}
	bh := min(len(lines)+2, avail)
	title := fmt.Sprintf("Saved uninstalls · %d · %s, %s", len(d.Sessions), rplural(items, "{n} item", "{n} items"), MB(size))
	return head + headTop + components.Box(t, title, strings.Join(windowLines(lines, q.idx, q.idx+1, bh-2), "\n"), w, bh)
}

func (q *RemoverQuarantine) itemsView(ctx Context, s core.QuarantineSession, w, avail int) string {
	t := ctx.Theme
	inner := max(w-4, 20)
	q.row = clampIdx(q.row, len(s.Items))
	status := map[string]string{"done": "", "restored": "Restored", "failed": "Failed", "skipped": "Skipped", "pending": "Waiting"}
	var lines []string
	for i, it := range s.Items {
		prefix, style := "  ", t.Body.Render
		if i == q.row {
			prefix, style = t.Accent.Render("› "), t.Accent.Bold(true).Render
		}
		box := t.Subtle.Render("[-]")
		if it.Status == "done" && it.Restorable {
			box = "[ ]"
			if q.sel[it.Idx] {
				box = t.Accent.Render("[x]")
			}
		}
		left := prefix + box + " " + style(it.Display)
		right := t.Subtle.Render(status[it.Status])
		if it.PendingRestart {
			right = t.Warning.Render("Restart pending")
		}
		if it.Size > 0 {
			right += "  " + t.Muted.Render(MB(it.Size))
		}
		gap := max(inner-lipgloss.Width(left)-lipgloss.Width(right), 1)
		lines = append(lines, components.Truncate(left+strings.Repeat(" ", gap)+right, inner))
		if i == q.row && it.Error != "" {
			lines = append(lines, "      "+t.Danger.Render(components.Truncate(it.Error, inner-8)))
		}
	}
	n := 0
	for _, on := range q.sel {
		if on {
			n++
		}
	}
	foot := "u restores everything; select items with space to restore only those."
	if n > 0 {
		foot = rplural(n, "{n} item selected: u restores it.", "{n} items selected: u restores them.")
	}
	bh := min(len(lines)+2, max(avail-2, 3))
	return components.Box(t, "Leftovers from "+s.Program, strings.Join(windowLines(lines, q.row, q.row+1, bh-2), "\n"), w, bh) + "\n" + t.Muted.Render(foot)
}

// ---- History ----------------------------------------------------------------------

// RemoverHistoryTab is the History tab: what Program Remover has done.
type RemoverHistoryTab struct{ idx int }

// NewRemoverHistory creates the tab.
func NewRemoverHistory() *RemoverHistoryTab { return &RemoverHistoryTab{} }

// SelfScrolling: the tab fits itself to the height.
func (h *RemoverHistoryTab) SelfScrolling() bool { return true }

func num(d map[string]any, k string) int {
	switch v := d[k].(type) {
	case float64:
		return int(v)
	case int:
		return v
	case int64:
		return int(v)
	}
	return 0
}

// EventText is how the history shows an event (StellarHub's wording).
func EventText(e core.RemoverEvent) (kind, title, sub string) {
	d := e.Detail
	switch e.Action {
	case "uninstall":
		sub = fmt.Sprint(ModeName(fmt.Sprint(d["mode"]))) + " mode"
		if ok, _ := d["ok"].(bool); !ok {
			sub += ", with warnings"
		}
		return "uninstall", e.Title + " uninstalled", sub
	case "remove":
		sub = rplural(num(d, "ok"), "{n} leftover to the quarantine", "{n} leftovers to the quarantine")
		if d["mode"] == "delete" {
			sub = rplural(num(d, "ok"), "{n} leftover deleted", "{n} leftovers deleted")
		}
		if f := num(d, "failed"); f > 0 {
			sub += fmt.Sprintf(", %d failed", f)
		}
		return "uninstall", "Leftovers from " + e.Title, sub
	case "restore":
		title = e.Title + ": everything put back in place."
		if p, _ := d["partial"].(bool); p {
			title = "Restored from the quarantine"
		}
		sub = rplural(num(d, "ok"), "{n} item restored", "{n} items restored")
		if f := num(d, "failed"); f > 0 {
			sub += fmt.Sprintf(", %d failed", f)
		}
		return "restore", title, sub
	case "watch":
		return "watch", "Watched install: " + e.Title, rplural(num(d, "items"), "{n} item recorded", "{n} items recorded")
	case "empty":
		return "empty", "Quarantine emptied", rplural(num(d, "items"), "{n} item deleted permanently", "{n} items deleted permanently")
	case "delete_session":
		return "empty", "Deleted an uninstall from the quarantine", e.Title
	}
	return e.Action, e.Title, ""
}

// Update handles keys.
func (h *RemoverHistoryTab) Update(msg tea.Msg, ctx Context) (Screen, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return h, nil
	}
	evs := ctx.Data.Remover.History
	moveIdx(&h.idx, key.String(), len(evs))
	if key.String() == "c" && len(evs) > 0 {
		return h, send(ShowActionPreviewMsg{Plan: core.ActionPlan{
			Title:       "Clear Program Remover's history",
			WhatHappens: "ATLAS forgets this list. The quarantine and ATLAS's activity log are kept.",
			WhatChanges: []string{"Deletes " + rplural(len(evs), "{n} event", "{n} events") + " from this list"},
			Safety:      "Nothing on the computer changes.",
			Reversible:  "No.",
			Available:   true, Destructive: true,
		}, Confirm: RemoverClearHistoryMsg{}})
	}
	return h, nil
}

// Hints lists the keys.
func (h *RemoverHistoryTab) Hints(ctx Context) []components.KeyHint {
	if len(ctx.Data.Remover.History) == 0 {
		return nil
	}
	return []components.KeyHint{{Key: "↑/↓", Desc: "scroll"}, {Key: "c", Desc: "clear history…"}}
}

// View renders the tab.
func (h *RemoverHistoryTab) View(ctx Context) string {
	t := ctx.Theme
	d := ctx.Data.Remover
	w := ctx.Width()
	head := pageHead(ctx, "History", "What Program Remover has done", w) + "\n\n"
	switch {
	case !d.Available:
		return removerUnavailable(ctx, head, w)
	case !d.HistoryRead:
		return head + t.Muted.Render("Reading the history…")
	case len(d.History) == 0:
		return head + components.EmptyState{Title: "No activity", Message: "Every uninstall, restore and watched install will appear here."}.Render(t, w)
	}
	un, re, wa := 0, 0, 0
	for _, e := range d.History {
		switch e.Action {
		case "uninstall":
			un++
		case "restore":
			re++
		case "watch":
			wa++
		}
	}
	inq := 0
	for _, s := range d.Sessions {
		inq += s.Count
	}
	stat := func(n int, label string) string { return t.Strong.Render(fmt.Sprint(n)) + " " + t.Muted.Render(label) }
	top := t.Subtle.Render("At a glance  ") + strings.Join([]string{stat(un, "programs uninstalled"), stat(inq, "leftovers in quarantine"),
		stat(re, "restores"), stat(wa, "watched installs")}, t.Subtle.Render(" · "))
	top = components.Truncate(top, w) + "\n\n"
	avail := max(ctx.Height()-strings.Count(head+top, "\n")-1, 4)
	inner := max(w-4, 20)
	h.idx = clampIdx(h.idx, len(d.History))
	icon := map[string]string{"uninstall": "−", "restore": "↺", "watch": "◉", "empty": "✗"}
	var lines []string
	for i, e := range d.History {
		kind, title, sub := EventText(e)
		prefix, style := "  ", t.Body.Render
		if i == h.idx {
			prefix, style = t.Accent.Render("› "), t.Accent.Bold(true).Render
		}
		left := prefix + t.Subtle.Render(or(icon[kind], "·")) + " " + style(title)
		if sub != "" {
			left += "  " + t.Muted.Render(sub)
		}
		right := t.Subtle.Render(whenText(e.Time, ctx.Now))
		gap := max(inner-lipgloss.Width(left)-lipgloss.Width(right), 1)
		lines = append(lines, components.Truncate(left+strings.Repeat(" ", gap)+right, inner))
	}
	bh := min(len(lines)+2, avail)
	return head + top + components.Box(t, fmt.Sprintf("Event · %d", len(d.History)), strings.Join(windowLines(lines, h.idx, h.idx+1, bh-2), "\n"), w, bh)
}
