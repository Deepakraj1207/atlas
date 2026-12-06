package screens

import (
	"fmt"
	"sort"
	"strings"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/components"
)

// RemoverBatch is Program Remover's Batch tab: several programs
// uninstalled in turn (silently when they can), each followed by a safe
// leftover search, then one review of everything they left. Protected
// components are left out on purpose. Where a package manager removes
// programs (Linux), the tab is ATLAS's package-manager cleanup instead.
type RemoverBatchTab struct {
	flow      *RemoverFlowUI
	pm        *Cleanup
	search    textinput.Model
	searching bool
	sel       map[string]bool
	quiet     bool
	cursor    int
}

// NewRemoverBatch creates the tab.
func NewRemoverBatch(flow *RemoverFlowUI) *RemoverBatchTab {
	in := textinput.New()
	in.Prompt = ""
	in.Placeholder = "Filter programs"
	in.CharLimit = 80
	in.Cursor.SetMode(cursor.CursorStatic)
	return &RemoverBatchTab{flow: flow, pm: NewCleanup(), search: in, sel: map[string]bool{}, quiet: true}
}

// SelfScrolling: the tab fits itself to the height.
func (b *RemoverBatchTab) SelfScrolling() bool { return true }

// CapturesInput while filtering or while the flow is open.
func (b *RemoverBatchTab) CapturesInput() bool { return b.searching || b.flow.Open() }

// HandlesBack while the flow is open or a filter is set.
func (b *RemoverBatchTab) HandlesBack(ctx Context) bool {
	if !ctx.Data.Remover.Native {
		return false
	}
	return ctx.Data.Remover.Flow != nil || b.search.Value() != ""
}

// PackageManagers is the tab used where a package manager removes
// programs (for tests).
func (b *RemoverBatchTab) PackageManagers() *Cleanup { return b.pm }

// Chosen counts the ticked programs (for tests).
func (b *RemoverBatchTab) Chosen() int {
	n := 0
	for _, on := range b.sel {
		if on {
			n++
		}
	}
	return n
}

func (b *RemoverBatchTab) avail(ctx Context) (out []core.RemoverProgram, prot int) {
	terms := strings.Fields(strings.ToLower(b.search.Value()))
	for _, p := range ctx.Data.Remover.Programs {
		if p.Protected != nil {
			prot++
			continue
		}
		hay := strings.ToLower(p.Name + " " + p.Publisher)
		ok := true
		for _, t := range terms {
			if !strings.Contains(hay, t) {
				ok = false
			}
		}
		if ok {
			out = append(out, p)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out, prot
}

func (b *RemoverBatchTab) chosen(ctx Context) []core.RemoverProgram {
	var out []core.RemoverProgram
	for _, p := range ctx.Data.Remover.Programs {
		if b.sel[p.ID] && p.Protected == nil {
			out = append(out, p)
		}
	}
	return out
}

// Update handles keys.
func (b *RemoverBatchTab) Update(msg tea.Msg, ctx Context) (Screen, tea.Cmd) {
	d := ctx.Data.Remover
	if !d.Native {
		scr, cmd := b.pm.Update(msg, ctx)
		b.pm = scr.(*Cleanup)
		return b, cmd
	}
	if d.Flow != nil {
		return b, b.flow.Update(msg, ctx)
	}
	b.flow.sync(d)
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return b, nil
	}
	k := key.String()
	if b.searching {
		switch k {
		case "esc":
			b.searching = false
			b.search.Blur()
			b.search.SetValue("")
		case "enter", "tab", "down":
			b.searching = false
			b.search.Blur()
		default:
			var cmd tea.Cmd
			b.search, cmd = b.search.Update(msg)
			b.cursor = 0
			return b, cmd
		}
		return b, nil
	}
	if bt := d.Batch; bt != nil {
		switch {
		case bt.Running:
			switch k {
			case "x":
				if bt.Stalled > 0 {
					return b, send(RemoverWaitMsg{Action: "stop"})
				}
				return b, send(RemoverCancelMsg{})
			case "w":
				if bt.Stalled > 0 {
					return b, send(RemoverWaitMsg{Action: "show"})
				}
			case "t":
				if bt.Stalled > 0 && bt.Quiet {
					return b, send(RemoverWaitMsg{Action: "windows"})
				}
			}
		case k == "enter":
			return b, send(RemoverBatchReviewMsg{})
		case k == "n" || k == "esc":
			clear(b.sel)
			return b, send(RemoverBatchDoneMsg{})
		}
		return b, nil
	}
	list, _ := b.avail(ctx)
	moveIdx(&b.cursor, k, len(list))
	switch k {
	case "/":
		b.searching = true
		return b, b.search.Focus()
	case "esc":
		b.search.SetValue("")
	case " ":
		if len(list) > 0 {
			id := list[clampIdx(b.cursor, len(list))].ID
			b.sel[id] = !b.sel[id]
		}
	case "a":
		all := len(list) > 0
		for _, p := range list {
			if !b.sel[p.ID] {
				all = false
			}
		}
		for _, p := range list {
			b.sel[p.ID] = !all
		}
	case "m":
		b.quiet = !b.quiet
	case "u":
		ps := b.chosen(ctx)
		if len(ps) == 0 {
			return b, send(StatusMsg{Status: components.Status{Text: "The queue is empty. Select the programs you want to remove with space."}})
		}
		return b, send(ShowActionPreviewMsg{Plan: BatchPlan(ps, b.quiet, d.Settings()), Confirm: RemoverBatchMsg{Programs: ps, Quiet: b.quiet}})
	case "s", "f5":
		return b, send(RemoverRefreshMsg{})
	}
	return b, nil
}

// Hints lists the keys.
func (b *RemoverBatchTab) Hints(ctx Context) []components.KeyHint {
	d := ctx.Data.Remover
	if !d.Native {
		return b.pm.Hints(ctx)
	}
	if d.Flow != nil {
		return b.flow.Hints(ctx)
	}
	if b.searching {
		return []components.KeyHint{{Key: "enter", Desc: "done"}, {Key: "esc", Desc: "clear"}}
	}
	if bt := d.Batch; bt != nil {
		if bt.Running {
			h := []components.KeyHint{}
			if bt.Stalled > 0 {
				h = append(h, components.KeyHint{Key: "w", Desc: "show window"})
				if bt.Quiet {
					h = append(h, components.KeyHint{Key: "t", Desc: "retry with windows"})
				}
				return append(h, components.KeyHint{Key: "x", Desc: "stop waiting"})
			}
			return append(h, components.KeyHint{Key: "x", Desc: "cancel"})
		}
		return []components.KeyHint{{Key: "enter", Desc: "review leftovers"}, {Key: "n", Desc: "new batch"}}
	}
	return []components.KeyHint{{Key: "↑/↓", Desc: "choose"}, {Key: "space", Desc: "select"}, {Key: "a", Desc: "all"},
		{Key: "m", Desc: "mode"}, {Key: "u", Desc: "uninstall…"}, {Key: "/", Desc: "filter"}}
}

// View renders the tab.
func (b *RemoverBatchTab) View(ctx Context) string {
	t := ctx.Theme
	d := ctx.Data.Remover
	if !d.Native {
		return b.pm.View(ctx)
	}
	w := ctx.Width()
	head := pageHead(ctx, "Batch", "Uninstall several programs in turn", w) + "\n\n"
	b.flow.sync(d)
	switch {
	case !d.Available:
		return removerUnavailable(ctx, head, w)
	case d.Flow != nil:
		return b.flow.View(ctx, head)
	case !d.Read && d.Err != "":
		return head + components.ErrorState{Title: "Could not read the list", Summary: d.Err, Hint: "Press s to try again."}.Render(t, w)
	case !d.Read:
		return head + t.Muted.Render("Reading programs…")
	}
	if bt := d.Batch; bt != nil {
		return head + b.queueView(ctx, bt, w)
	}
	list, prot := b.avail(ctx)
	b.cursor = clampIdx(b.cursor, len(list))
	var top []string
	if b.searching || b.search.Value() != "" {
		top = append(top, t.Subtle.Render("Filter  ")+b.search.View())
	}
	cnt := rplural(len(list), "{n} program", "{n} programs")
	if prot > 0 {
		cnt += fmt.Sprintf(" · %d protected not listed", prot)
	}
	mode := "Silent when possible"
	if !b.quiet {
		mode = "With windows"
	}
	ch := b.chosen(ctx)
	var size int64
	for _, p := range ch {
		size += p.Size
	}
	top = append(top, t.Muted.Render(cnt)+t.Subtle.Render("   Mode (m)  ")+t.Body.Render(mode))
	top = append(top, t.Subtle.Render("Uninstall queue  ")+t.Accent.Bold(true).Render(fmt.Sprint(len(ch)))+t.Muted.Render(", "+MB(size)))
	headTop := strings.Join(top, "\n") + "\n"
	avail := max(ctx.Height()-strings.Count(head+headTop, "\n")-1, 4)
	inner := max(w-4, 30)
	var lines []string
	for i, p := range list {
		prefix, style := "  ", t.Body.Render
		if i == b.cursor {
			prefix, style = t.Accent.Render("› "), t.Accent.Bold(true).Render
		}
		box := "[ ]"
		if b.sel[p.ID] {
			box = t.Accent.Render("[x]")
		}
		left := prefix + box + " " + style(p.Name)
		if p.Publisher != "" {
			left += "  " + t.Subtle.Render(p.Publisher)
		}
		right := t.Muted.Render(MB(p.Size)) + "  " + t.Muted.Render(padLeft(shortDate(programDate(p)), 12))
		room := max(inner-lipgloss.Width(right)-2, 10)
		lines = append(lines, components.PadRight(components.Truncate(left, room), room)+"  "+right)
	}
	if len(lines) == 0 {
		lines = append(lines, t.Muted.Render("No program matches."))
	}
	bh := min(len(lines)+2, avail)
	return head + headTop + components.Box(t, "Programs", strings.Join(windowLines(lines, b.cursor, b.cursor+1, bh-2), "\n"), w, bh)
}

func (b *RemoverBatchTab) queueView(ctx Context, bt *RemoverBatch, w int) string {
	t := ctx.Theme
	var lines []string
	label := map[string]string{"waiting": "Waiting", "running": "Uninstalling…", "scan": "Looking for leftovers", "done": "Done",
		"warn": "With warnings", "error": "Failed", "abandoned": "Not waited for"}
	if bt.Restore != "" {
		lines = append(lines, t.Muted.Render(bt.Restore), "")
	}
	done := 0
	for _, p := range bt.Programs {
		st := bt.Status[p.ID]
		if st == "" {
			st = "waiting"
		}
		mark := t.Subtle.Render("○")
		switch st {
		case "running", "scan":
			mark = t.Accent.Render("●")
		case "done":
			mark = t.Success.Render("✓")
			done++
		case "warn", "abandoned":
			mark = t.Warning.Render("!")
			done++
		case "error":
			mark = t.Danger.Render("✗")
			done++
		}
		left := mark + " " + t.Body.Render(p.Name)
		right := t.Muted.Render(label[st])
		for _, r := range bt.Results {
			if r.Program.ID == p.ID && r.Scan != nil && len(r.Scan.Items) > 0 {
				right += t.Subtle.Render(" · " + rplural(len(r.Scan.Items), "{n} leftover", "{n} leftovers"))
			}
			if r.Program.ID == p.ID && r.Err != "" {
				right += t.Subtle.Render(" · " + r.Err)
			}
		}
		gap := max(w-4-lipgloss.Width(left)-lipgloss.Width(right), 1)
		lines = append(lines, components.Truncate(left+strings.Repeat(" ", gap)+right, w-4))
	}
	out := components.Box(t, fmt.Sprintf("Uninstall queue · %d", len(bt.Programs)), strings.Join(lines, "\n"), w, 0)
	if bt.Running && bt.Stalled > 0 {
		name := ""
		for _, p := range bt.Programs {
			if p.ID == bt.Current {
				name = p.Name
			}
		}
		out += "\n\n" + t.Warning.Render(components.Wrap(fmt.Sprintf("! %s has shown no activity for %s. It may be waiting for an answer in a window you can't see.", name, stallText(bt.Stalled)), w))
	}
	switch {
	case bt.Err != "":
		out += "\n\n" + t.Danger.Render(components.Wrap(bt.Err, w))
	case bt.Running:
		out += "\n\n" + t.Muted.Render(fmt.Sprintf("Uninstalling %d of %d. ", min(done+1, len(bt.Programs)), len(bt.Programs))+ModeName(map[bool]string{true: "quiet", false: "normal"}[bt.Quiet])+" mode.")
	default:
		n := 0
		for _, r := range bt.Results {
			if r.Scan != nil {
				n += len(r.Scan.Items)
			}
		}
		out += "\n\n" + t.Success.Render(fmt.Sprintf("Finished: %s uninstalled.", rplural(len(bt.Results), "{n} program", "{n} programs"))) +
			" " + t.Muted.Render(rplural(n, "{n} leftover to review.", "{n} leftovers to review.")+" Press enter to review them.")
	}
	return out
}

// BatchPlan previews a batch uninstall.
func BatchPlan(ps []core.RemoverProgram, quiet bool, st core.RemoverSettings) core.ActionPlan {
	var what []string
	if st.RestorePoint {
		what = append(what, "Creates one Windows restore point first")
	}
	for _, p := range ps {
		how := "with its windows"
		if quiet && p.CanQuiet {
			how = "silently"
		}
		what = append(what, "Uninstalls "+p.Name+" ("+how+")")
	}
	what = append(what, "Looks for each program's leftovers (Safe); nothing is removed until you review them")
	return core.ActionPlan{
		Title:       "Uninstall " + rplural(len(ps), "{n} program", "{n} programs"),
		WhatHappens: "ATLAS runs each program's own uninstaller in turn, silently where the installer supports it, and waits for all its processes. One that fails doesn't stop the others.",
		Why:         "Removing several programs at once, with one review of what they left behind.",
		WhatChanges: what,
		Safety:      "Protected components are never offered here. If an uninstaller stops responding, you choose what to do; nothing is ever killed.",
		Reversible:  "No: the programs have to be installed again. The restore point can bring back system settings.",
		Available:   true,
		Destructive: true,
	}
}
