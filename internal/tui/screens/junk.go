package screens

import (
	"fmt"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/components"
	"github.com/deepakraj1207/atlas/internal/tui/theme"
)

// Junk is Super Optimizer's Cleanup, ported from StellarHub: junk files in
// a closed list of places, grouped, measured, and deleted after a preview.
type Junk struct {
	idx int
	// sel holds the chosen categories; nil until the first measurement.
	sel map[string]bool
	// open is the category whose details are shown ("" for the list).
	open   string
	rowIdx int
	// skip are temporary folders kept this time only.
	skip map[string]bool
}

// NewJunk creates the tab.
func NewJunk() *Junk { return &Junk{skip: map[string]bool{}} }

// SelfScrolling: the tab fits itself to the height.
func (j *Junk) SelfScrolling() bool { return true }

// HandlesBack: Esc closes the details, or cancels a running cleanup.
func (j *Junk) HandlesBack(ctx Context) bool { return j.open != "" || ctx.Data.Cleaning != nil }

// Selected lists the chosen category IDs (for tests).
func (j *Junk) Selected() []string {
	var out []string
	for id, on := range j.sel {
		if on {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

// DayChoices are StellarHub's ages for temporary folders.
var DayChoices = []int{1, 7, 30}

func dayText(d int) string {
	if d == 1 {
		return "1 day"
	}
	return fmt.Sprintf("%d days", d)
}

// GB is StellarHub's size: "2.8 GB" from 1 GB, else whole MB.
func GB(n int64) string {
	if n >= 1e9 {
		return fmt.Sprintf("%.1f GB", float64(n)/1e9)
	}
	return fmt.Sprintf("%d MB", (max(n, 0)+5e5)/1e6)
}

// junkList is the categories in StellarHub's group order.
func junkList(s *core.JunkScan) []core.JunkCategory {
	if s == nil {
		return nil
	}
	var groups []string
	for _, c := range s.Items {
		if !slices.Contains(groups, c.Group) {
			groups = append(groups, c.Group)
		}
	}
	var out []core.JunkCategory
	for _, g := range groups {
		for _, c := range s.Items {
			if c.Group == g {
				out = append(out, c)
			}
		}
	}
	return out
}

// sync chooses StellarHub's recommended categories after the first
// measurement, and drops categories with nothing left.
func (j *Junk) sync(s *core.JunkScan) {
	if s == nil {
		return
	}
	if j.sel == nil {
		j.sel = map[string]bool{}
		for _, c := range s.Items {
			j.sel[c.ID] = c.Default
		}
	}
	for _, c := range s.Items {
		if c.Size == 0 {
			j.sel[c.ID] = false
		}
	}
}

func (j *Junk) totals(s *core.JunkScan) (sel int64, n int, all int64) {
	for _, c := range junkList(s) {
		all += c.Size
		if j.sel[c.ID] && c.Size > 0 {
			sel += j.size(c)
			n++
		}
	}
	return sel, n, all
}

// size is what a category frees, without the folders skipped this time.
func (j *Junk) size(c core.JunkCategory) int64 {
	n := c.Size
	for _, r := range c.Rows {
		if r.Status == "clean" && j.skip[r.Key()] {
			n -= r.Size
		}
	}
	return max(n, 0)
}

// Update handles keys.
func (j *Junk) Update(msg tea.Msg, ctx Context) (Screen, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return j, nil
	}
	d := ctx.Data
	k := key.String()
	if d.Cleaning != nil {
		if k == "x" || k == "esc" {
			return j, send(CancelCleanMsg{})
		}
		return j, nil
	}
	s := d.Junk
	j.sync(s)
	list := junkList(s)
	if j.open != "" {
		return j, j.detailKey(k, ctx, list)
	}
	moveIdx(&j.idx, k, len(list))
	switch k {
	case "s", "f5":
		return j, send(RefreshJunkMsg{})
	case "d":
		o := d.JunkOptions
		i := slices.Index(DayChoices, o.Days)
		o.Days = DayChoices[(i+1)%len(DayChoices)]
		return j, send(SetJunkOptionsMsg{Options: o})
	case "a":
		for _, c := range list {
			j.sel[c.ID] = c.Default && c.Busy == "" && c.Size > 0
		}
	case "n":
		clear(j.sel)
	case " ":
		if len(list) == 0 {
			return j, nil
		}
		c := list[clampIdx(j.idx, len(list))]
		if c.Size == 0 {
			return j, send(StatusMsg{Status: components.Status{Text: c.Label + " is already clean."}})
		}
		j.sel[c.ID] = !j.sel[c.ID]
	case "enter":
		if len(list) > 0 {
			j.open = list[clampIdx(j.idx, len(list))].ID
			j.rowIdx = 0
		}
	case "c":
		var chosen []core.JunkCategory
		for _, c := range list {
			if j.sel[c.ID] && c.Size > 0 {
				chosen = append(chosen, c)
			}
		}
		if len(chosen) == 0 {
			return j, send(StatusMsg{Status: components.Status{Text: "Nothing is selected. Pick categories with space, or a for the recommended ones."}})
		}
		var ids, skip []string
		for _, c := range chosen {
			ids = append(ids, c.ID)
		}
		for k, on := range j.skip {
			if on {
				skip = append(skip, k)
			}
		}
		slices.Sort(skip)
		return j, send(ShowActionPreviewMsg{Plan: CleanPlan(chosen, j.size, d.JunkOptions.Days), Confirm: CleanJunkMsg{IDs: ids, Skip: skip}})
	}
	return j, nil
}

func (j *Junk) detailKey(k string, ctx Context, list []core.JunkCategory) tea.Cmd {
	i := slices.IndexFunc(list, func(c core.JunkCategory) bool { return c.ID == j.open })
	if i < 0 || k == "esc" || k == "backspace" || k == "enter" {
		j.open = ""
		return nil
	}
	c := list[i]
	moveIdx(&j.rowIdx, k, len(c.Rows))
	if len(c.Rows) == 0 {
		return nil
	}
	r := c.Rows[clampIdx(j.rowIdx, len(c.Rows))]
	o := ctx.Data.JunkOptions
	switch k {
	case " ":
		if r.Status != "clean" {
			return send(StatusMsg{Status: components.Status{Text: r.Name + " is kept: " + strings.ToLower(r.Reason[:1]) + r.Reason[1:] + "."}})
		}
		j.skip[r.Key()] = !j.skip[r.Key()]
	case "x":
		key := r.Key()
		if slices.Contains(o.Exclude, key) {
			o.Exclude = slices.DeleteFunc(slices.Clone(o.Exclude), func(x string) bool { return x == key })
			return send(SetJunkOptionsMsg{Options: o, Note: "It will be cleaned again when it is old enough."})
		}
		if r.Status == "link" || r.Status == "other" {
			return nil
		}
		o.Exclude = append(slices.Clone(o.Exclude), key)
		delete(j.skip, key)
		return send(SetJunkOptionsMsg{Options: o, Note: "It will always be skipped. You can undo it here (x)."})
	}
	return nil
}

// Hints lists the keys.
func (j *Junk) Hints(ctx Context) []components.KeyHint {
	if ctx.Data.Cleaning != nil {
		return []components.KeyHint{{Key: "x", Desc: "cancel"}}
	}
	if j.open != "" {
		h := []components.KeyHint{{Key: "↑/↓", Desc: "choose"}, {Key: "space", Desc: "keep this time"}, {Key: "x", Desc: "always skip"}}
		return append(h, components.KeyHint{Key: "esc", Desc: "back"})
	}
	h := []components.KeyHint{{Key: "↑/↓", Desc: "choose"}, {Key: "space", Desc: "select"}, {Key: "enter", Desc: "details"}}
	if _, n, _ := j.totals(ctx.Data.Junk); n > 0 {
		h = append(h, components.KeyHint{Key: "c", Desc: "clean selected…"})
	}
	return append(h, components.KeyHint{Key: "a", Desc: "recommended"}, components.KeyHint{Key: "n", Desc: "none"},
		components.KeyHint{Key: "d", Desc: "days"}, components.KeyHint{Key: "s", Desc: "measure again"})
}

// View renders the tab.
func (j *Junk) View(ctx Context) string {
	t := ctx.Theme
	d := ctx.Data
	w := ctx.Width()
	head := pageHead(ctx, "Cleanup", "Junk files in a closed list of places. Nothing is deleted until you confirm", w) + "\n\n"
	avail := max(ctx.Height()-strings.Count(head, "\n"), 3)
	s := d.Junk
	switch {
	case !d.JunkAvailable:
		return head + components.ErrorState{Title: "Cleanup is unavailable", Summary: "ATLAS couldn't set it up."}.Render(t, w)
	case s == nil && d.JunkErr != "":
		return head + components.ErrorState{Title: "Couldn't measure", Summary: d.JunkErr, Hint: "Press s to try again."}.Render(t, w)
	case s == nil && d.JunkWaiting:
		return head + t.Title.Render("Not checked yet") + "\n" + t.Muted.Render("Press s to measure what can be cleaned. Read-only; nothing changes.")
	case s == nil:
		text := d.JunkScanning
		if text == "" {
			text = "Measuring…"
		}
		return head + t.Muted.Render(text) + "\n" + t.Subtle.Render("Read-only; nothing changes.")
	}
	j.sync(s)
	list := junkList(s)
	if j.open != "" {
		if i := slices.IndexFunc(list, func(c core.JunkCategory) bool { return c.ID == j.open }); i >= 0 {
			return head + j.detailView(ctx, list[i], w, avail)
		}
		j.open = ""
	}
	sel, n, all := j.totals(s)
	top := t.Subtle.Render("Selected  ") + t.Accent.Bold(true).Render(GB(sel)) + t.Muted.Render(fmt.Sprintf("  ·  %s · of %s that can be cleaned", categories(n), GB(all)))
	var days []string
	for _, dd := range DayChoices {
		if dd == d.JunkOptions.Days {
			days = append(days, t.Accent.Bold(true).Render("● "+dayText(dd)))
		} else {
			days = append(days, t.Muted.Render("○ "+dayText(dd)))
		}
	}
	top += "\n" + t.Subtle.Render("Keep temp files from the last (d)  ") + strings.Join(days, "   ")
	if d.JunkScanning != "" {
		top += "\n" + t.Muted.Render(d.JunkScanning)
	}
	if p := d.Cleaning; p != nil {
		top += "\n\n" + cleaningView(ctx, p, w)
	} else if r := d.Cleaned; r != nil {
		top += "\n\n" + cleanedView(ctx, r, w)
	}
	top += "\n"

	inner := max(w-4, 20)
	sizeW := 8
	var lines []string
	selStart, selEnd := 0, 0
	group := ""
	for i, c := range list {
		if c.Group != group {
			group = c.Group
			var gs int64
			for _, x := range list {
				if x.Group == group {
					gs += x.Size
				}
			}
			if len(lines) > 0 {
				lines = append(lines, "")
			}
			lines = append(lines, components.Truncate(t.Title.Render(group)+"  "+t.Subtle.Render(GB(gs)), inner))
		}
		focus := i == clampIdx(j.idx, len(list))
		prefix, style := "  ", t.Body.Render
		if focus {
			prefix, style = t.Accent.Render("› "), t.Accent.Bold(true).Render
			selStart = len(lines)
		}
		box := "[ ]"
		if j.sel[c.ID] && c.Size > 0 {
			box = t.Accent.Render("[x]")
		}
		label := style(c.Label)
		if c.Busy != "" {
			label += " " + t.Warning.Render("Open")
		}
		if c.NeedsAdmin {
			label += " " + t.Subtle.Render("Administrator")
		}
		size := t.Body.Render(GB(j.size(c)))
		if c.Size == 0 {
			size = t.Success.Render("Clean")
		}
		left := prefix + box + " " + label
		gap := max(inner-lipgloss.Width(left)-sizeW, 1)
		lines = append(lines, components.Truncate(left+strings.Repeat(" ", gap)+padLeft(size, sizeW), inner))
		if focus {
			more := func(text string, st func(...string) string) {
				for _, l := range strings.Split(components.Wrap(text, max(inner-8, 10)), "\n") {
					lines = append(lines, "      "+st(l))
				}
			}
			if c.Desc != "" {
				more(c.Desc, t.Muted.Render)
			}
			if c.Busy != "" {
				more(c.Busy+" is open. Close it to clean its cache; otherwise it's skipped.", t.Warning.Render)
			}
			if c.NeedsAdmin {
				more("Needs administrator rights: it is skipped. Start ATLAS as administrator to clean it.", t.Subtle.Render)
			}
			if c.Temp && c.KeptCount > 0 {
				more(fmt.Sprintf("Keeping %s (%s). Enter shows each one.", components.Plural(c.KeptCount, "folder"), GB(c.KeptSize)), t.Subtle.Render)
			}
			selEnd = len(lines)
		}
	}
	title := fmt.Sprintf("Categories · %d", len(list))
	bh := min(len(lines)+2, max(avail-strings.Count(top, "\n")-1, 3))
	return head + top + components.Box(t, title, strings.Join(windowLines(lines, selStart, max(selEnd, selStart+1), bh-2), "\n"), w, bh)
}

func (j *Junk) detailView(ctx Context, c core.JunkCategory, w, avail int) string {
	t := ctx.Theme
	d := ctx.Data
	inner := max(w-4, 20)
	var top []string
	top = append(top, t.Title.Render(c.Label)+"  "+t.Subtle.Render(GB(j.size(c))+" · "+components.Plural(int(c.Files), "file")))
	if c.Busy != "" {
		top = append(top, t.Warning.Render(components.Wrap(c.Busy+" is open. Close it to clean its cache; otherwise it's skipped.", w)))
	}
	var lines []string
	selStart, selEnd := 0, 0
	if !c.Temp {
		for _, p := range c.Paths {
			lines = append(lines, components.Truncate(t.Muted.Render("▸ ")+p, inner))
		}
		return strings.Join(top, "\n") + "\n\n" + components.Box(t, "Folders", strings.Join(lines, "\n"), w, min(len(lines)+2, avail-len(top)-1))
	}
	rule := fmt.Sprintf("Folders changed in the last %s, folders a running program uses and links to other places are kept whole.", dayText(d.JunkOptions.Days))
	if c.KeptCount > 0 {
		rule += fmt.Sprintf(" Keeping %s (%s).", components.Plural(c.KeptCount, "folder"), GB(c.KeptSize))
	}
	rule += " Uncheck a folder (space) to keep it this time."
	top = append(top, t.Muted.Render(components.Wrap(rule, w)))
	j.rowIdx = clampIdx(j.rowIdx, len(c.Rows))
	chips := map[string]string{"in_use": "in use", "recent": "recent", "excluded": "skipped", "link": "link", "other": "not yours"}
	for i, r := range c.Rows {
		focus := i == j.rowIdx
		prefix, style := "  ", t.Body.Render
		if focus {
			prefix, style = t.Accent.Render("› "), t.Accent.Bold(true).Render
			selStart = len(lines)
		}
		box := t.Subtle.Render("[-]")
		if r.Status == "clean" {
			box = "[ ]"
			if !j.skip[r.Key()] {
				box = t.Accent.Render("[x]")
			}
		}
		name := style(r.Name)
		if ch := chips[r.Status]; ch != "" {
			name += " " + t.Subtle.Render(ch)
		}
		right := ""
		if r.Kind != "link" {
			right = t.Subtle.Render(components.Plural(int(r.Files), "file")) + "  " + padLeft(GB(r.Size), 8)
		}
		left := prefix + box + " " + name
		gap := max(inner-lipgloss.Width(left)-lipgloss.Width(right), 1)
		lines = append(lines, components.Truncate(left+strings.Repeat(" ", gap)+right, inner))
		if focus {
			reason := r.Reason
			if reason == "" {
				reason = "Nothing inside changed recently"
				if r.Kind == "files" {
					reason = "Loose files older than the limit"
				}
			}
			act := "x: always skip"
			if slices.Contains(d.JunkOptions.Exclude, r.Key()) {
				act = "x: stop skipping"
			} else if r.Status == "link" || r.Status == "other" {
				act = ""
			}
			line := reason
			if act != "" {
				line += " · " + act
			}
			lines = append(lines, "      "+t.Muted.Render(components.Truncate(line, max(inner-8, 10))))
			lines = append(lines, "      "+t.Subtle.Render(components.Truncate(r.Path, max(inner-8, 10))))
			selEnd = len(lines)
		}
	}
	if len(c.Rows) == 0 {
		lines = append(lines, t.Muted.Render("Nothing here."))
	}
	head := strings.Join(top, "\n") + "\n"
	bh := min(len(lines)+2, max(avail-strings.Count(head, "\n")-1, 3))
	return head + components.Box(t, "Folders · "+fmt.Sprint(len(c.Rows)), strings.Join(windowLines(lines, selStart, max(selEnd, selStart+1), bh-2), "\n"), w, bh)
}

func fmtInt(n int64) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

func dur(x time.Duration) string {
	s := int(max(x.Round(time.Second).Seconds(), 1))
	switch {
	case s < 60:
		return fmt.Sprintf("%d s", s)
	case s < 3600:
		return fmt.Sprintf("%d min %d s", s/60, s%60)
	}
	return fmt.Sprintf("%d h %d min", s/3600, s%3600/60)
}

func cleaningView(ctx Context, p *core.CleanProgress, w int) string {
	t := ctx.Theme
	if p.Total == 0 {
		return t.Accent.Render("Cleaning…") + "  " + t.Muted.Render(components.Truncate(p.Current, max(w-12, 10)))
	}
	pct := float64(p.Deleted+p.Skipped) / float64(p.Total)
	head := fmt.Sprintf("Deleted %s of %s files", fmtInt(p.Deleted), fmtInt(p.Total))
	if p.Left > 0 && pct < 1 {
		head += t.Subtle.Render("  about " + dur(p.Left) + " left")
	}
	parts := []string{fmt.Sprintf("%s of %s freed", GB(p.Freed), GB(p.TotalBytes))}
	if p.Rate > 0 {
		parts = append(parts, fmtInt(p.Rate)+" files/s")
	}
	if p.Skipped > 0 {
		parts = append(parts, fmtInt(p.Skipped)+" in use, skipped")
	}
	out := t.Accent.Bold(true).Render(head) + "\n" + meterBar(t, pct*100, max(min(w, 60), 10), theme.ToneOK) + "\n" + t.Muted.Render(strings.Join(parts, " · "))
	if p.Current != "" {
		out += "\n" + t.Subtle.Render(components.Truncate("Now: "+p.Current, w))
	}
	return out
}

func cleanedView(ctx Context, r *core.CleanResult, w int) string {
	t := ctx.Theme
	head := "Done. " + GB(r.Freed) + " freed"
	if r.Cancelled {
		head = "Stopped. " + GB(r.Freed) + " freed before cancelling"
	}
	parts := []string{fmtInt(r.Deleted) + " files deleted"}
	if r.Skipped > 0 {
		parts = append(parts, fmtInt(r.Skipped)+" files in use were skipped")
	}
	out := t.Success.Render(head) + "  " + t.Muted.Render(strings.Join(parts, " · "))
	if len(r.Busy) > 0 {
		out += "\n" + t.Warning.Render(components.Wrap("Skipped because they're open: "+strings.Join(r.Busy, ", "), w))
	}
	if len(r.SkippedAdmin) > 0 {
		out += "\n" + t.Subtle.Render(components.Wrap("Needed administrator rights: "+strings.Join(r.SkippedAdmin, ", "), w))
	}
	return out
}

// CleanPlan previews a cleanup.
func CleanPlan(cats []core.JunkCategory, size func(core.JunkCategory) int64, days int) core.ActionPlan {
	var what []string
	var total int64
	for _, c := range cats {
		n := size(c)
		line := c.Label + ": " + GB(n)
		switch {
		case c.Busy != "":
			line = c.Label + " is open: it is skipped (close it to clean its cache)"
		case c.NeedsAdmin:
			line = c.Label + " needs administrator rights: it is skipped"
		default:
			total += n
		}
		if c.ID == "recycle" && c.Busy == "" {
			line += ". Once emptied, it can't be recovered"
		}
		what = append(what, line)
	}
	return core.ActionPlan{
		Title: "Clean " + categories(len(cats)) + ", about " + GB(total),
		WhatHappens: fmt.Sprintf("ATLAS deletes the files in these places, with the progress shown here. Temporary folders changed in the last %s, "+
			"used by a running program, or that you chose to keep are left whole.", dayText(days)),
		Why:         "Caches, temporary files and crash reports take space and are rebuilt when programs need them.",
		WhatChanges: what,
		Safety:      "Only these places are emptied, never the folders themselves. Links are never followed, and files in use are skipped.",
		Reversible:  "No. Deleted files can't be recovered; programs rebuild their caches when they need them.",
		Available:   true,
		Destructive: true,
	}
}

func categories(n int) string {
	if n == 1 {
		return "1 category"
	}
	return fmt.Sprintf("%d categories", n)
}

func padLeft(s string, w int) string {
	if gap := w - lipgloss.Width(s); gap > 0 {
		return strings.Repeat(" ", gap) + s
	}
	return s
}
