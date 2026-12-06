package screens

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/components"
)

// RemoverFlowUI is the uninstall flow's own state (the chosen mode and
// leftovers). One is shared by the tabs that open the flow, which shows
// over whichever of them is open.
type RemoverFlowUI struct {
	open  bool
	id    int
	mode  string
	level string
	rp    bool
	idx   int
	sel   map[string]bool
	selOf int
}

// NewRemoverFlowUI creates the flow's state.
func NewRemoverFlowUI() *RemoverFlowUI { return &RemoverFlowUI{} }

// Open reports whether the flow is on screen (as of the last draw).
func (u *RemoverFlowUI) Open() bool { return u != nil && u.open }

// Mode is the chosen mode (for tests).
func (u *RemoverFlowUI) Mode() string { return u.mode }

// Selected counts the chosen leftovers (for tests).
func (u *RemoverFlowUI) Selected() int {
	n := 0
	for _, on := range u.sel {
		if on {
			n++
		}
	}
	return n
}

// modes are the modes offered: StellarHub's three where ATLAS uninstalls
// itself; elsewhere the package manager, or leftovers only.
func flowModes(native bool) []string {
	if native {
		return []string{"normal", "quiet", "forced"}
	}
	return []string{"package", "forced"}
}

// modeOK says whether a mode can be used, and if not why.
func modeOK(f *RemoverFlow, native bool, mode string) (bool, string) {
	switch mode {
	case "quiet":
		for _, p := range f.Programs {
			if !p.CanQuiet && p.Source != "store" {
				return false, "This installer does not support silent mode."
			}
		}
	case "forced":
		for _, p := range f.Programs {
			if p.Protected != nil && (p.Protected.NoForce || p.Protected.Blocked) {
				return false, "Not available for protected components."
			}
		}
	}
	return true, ""
}

func modeText(native bool, mode string, one *core.RemoverProgram) (title, desc string) {
	switch mode {
	case "normal":
		return "Normal", "Opens the official uninstaller, with its windows, as if you ran it from Windows."
	case "quiet":
		return "Silent", "No windows or questions. This installer supports it."
	case "package":
		mgr := "its package manager"
		if one != nil && one.Manager != "" {
			mgr = one.Manager
		}
		return "Package manager", "ATLAS hands this terminal to " + mgr + ", which removes it as usual. Then ATLAS looks for what it left behind."
	}
	if native {
		return "Forced", "For programs with a broken uninstaller: the scanner removes everything."
	}
	return "Leftovers only", "For a program that is already gone: only the leftover search runs."
}

// sync resets the state for a new flow and picks the defaults.
func (u *RemoverFlowUI) sync(d RemoverView) {
	f := d.Flow
	u.open = f != nil
	if f == nil {
		return
	}
	if u.id != f.ID() {
		u.id = f.ID()
		st := d.Settings()
		u.level, u.rp, u.idx, u.sel, u.selOf = st.DefaultLevel, st.RestorePoint, 0, nil, -1
		if u.level == "" {
			u.level = "moderate"
		}
		u.mode = flowModes(d.Native)[0]
		if one := f.One(); d.Native && one != nil && (one.CanQuiet || one.Source == "store") {
			u.mode = "quiet"
		}
		if f.Mode != "" {
			u.mode = f.Mode
		}
	}
	if f.Step == FlowReview && u.selOf != u.id {
		u.selOf, u.sel, u.idx = u.id, map[string]bool{}, 0
		for _, x := range flowItems(f) {
			u.sel[x.id()] = x.item.Selected && x.item.Blocked == ""
		}
	}
}

// Update handles the flow's keys.
func (u *RemoverFlowUI) Update(msg tea.Msg, ctx Context) tea.Cmd {
	key, ok := msg.(tea.KeyMsg)
	d := ctx.Data.Remover
	u.sync(d)
	f := d.Flow
	if !ok || f == nil {
		return nil
	}
	k := key.String()
	if f.Err != "" {
		if k == "enter" || k == "esc" {
			return send(RemoverCloseMsg{})
		}
		return nil
	}
	switch f.Step {
	case FlowMode:
		if f.Handover {
			if k == "esc" {
				return send(RemoverCloseMsg{})
			}
			return nil
		}
		return u.modeKey(k, ctx, f)
	case FlowPrepare, FlowUninstall, FlowScan:
		switch k {
		case "x", "esc":
			if f.Step == FlowUninstall && d.Native {
				return send(RemoverWaitMsg{Action: "stop"})
			}
			return send(RemoverCancelMsg{})
		case "w":
			if f.Stalled > 0 {
				return send(RemoverWaitMsg{Action: "show"})
			}
		case "t":
			if f.Stalled > 0 && f.Mode == "quiet" {
				return send(RemoverWaitMsg{Action: "windows"})
			}
		}
	case FlowReview:
		return u.reviewKey(k, ctx, f)
	case FlowDone:
		switch k {
		case "enter", "esc":
			return send(RemoverCloseMsg{})
		case "u":
			if len(f.Sessions) > 0 && !f.Undone && !f.Running {
				return send(ShowActionPreviewMsg{Plan: undoPlan(f), Confirm: RemoverUndoMsg{}})
			}
		}
	}
	return nil
}

func (u *RemoverFlowUI) modeKey(k string, ctx Context, f *RemoverFlow) tea.Cmd {
	d := ctx.Data.Remover
	modes := flowModes(d.Native)
	i := 0
	for n, m := range modes {
		if m == u.mode {
			i = n
		}
	}
	pick := func(n int) tea.Cmd {
		if n < 0 || n >= len(modes) {
			return nil
		}
		if ok, why := modeOK(f, d.Native, modes[n]); !ok {
			return send(StatusMsg{Status: components.Status{Text: why}})
		}
		u.mode = modes[n]
		return nil
	}
	switch k {
	case "esc":
		return send(RemoverCloseMsg{})
	case "up", "k":
		for n := i - 1; n >= 0; n-- {
			if ok, _ := modeOK(f, d.Native, modes[n]); ok {
				u.mode = modes[n]
				break
			}
		}
	case "down", "j":
		for n := i + 1; n < len(modes); n++ {
			if ok, _ := modeOK(f, d.Native, modes[n]); ok {
				u.mode = modes[n]
				break
			}
		}
	case "1", "2", "3":
		return pick(int(k[0] - '1'))
	case "l":
		for n, l := range Levels {
			if l == u.level {
				u.level = Levels[(n+1)%len(Levels)]
				break
			}
		}
	case "p":
		if d.Native {
			u.rp = !u.rp
		}
	case "enter":
		one := f.One()
		if one == nil {
			return nil
		}
		if ok, why := modeOK(f, d.Native, u.mode); !ok {
			return send(StatusMsg{Status: components.Status{Text: why}})
		}
		if u.mode == "package" {
			return send(RemoverHandoverMsg{Program: *one, Level: u.level})
		}
		if u.mode == "forced" && d.Native && one.Source != "store" && (d.Info == nil || !d.Info.Admin) {
			return send(StatusMsg{Status: components.Status{Text: "Forced uninstall deletes system files: start ATLAS as administrator to use it. ATLAS never asks for more rights by itself.", Kind: components.StatusWarning}})
		}
		opts := core.UninstallOptions{Mode: u.mode, Level: u.level, RestorePoint: u.rp && d.Native}
		return send(ShowActionPreviewMsg{Plan: UninstallPlan(*one, opts, d.Native, d.Prep[one.ID]), Confirm: RemoverStartMsg{Program: *one, Options: opts}})
	}
	return nil
}

func (u *RemoverFlowUI) reviewKey(k string, ctx Context, f *RemoverFlow) tea.Cmd {
	items := flowItems(f)
	if f.Removing != "" {
		return nil
	}
	moveIdx(&u.idx, k, len(items))
	switch k {
	case "esc", "c":
		return send(RemoverKeepMsg{})
	case "enter":
		if len(items) == 0 {
			return send(RemoverKeepMsg{})
		}
	case " ":
		if len(items) == 0 {
			return nil
		}
		x := items[clampIdx(u.idx, len(items))]
		if x.item.Blocked != "" {
			return send(StatusMsg{Status: components.Status{Text: "It is protected: ATLAS will not touch it."}})
		}
		u.sel[x.id()] = !u.sel[x.id()]
	case "a":
		if len(items) == 0 {
			return nil
		}
		typ := items[clampIdx(u.idx, len(items))].typ
		all := true
		for _, x := range items {
			if x.typ == typ && x.item.Blocked == "" && !u.sel[x.id()] {
				all = false
			}
		}
		for _, x := range items {
			if x.typ == typ && x.item.Blocked == "" {
				u.sel[x.id()] = !all
			}
		}
	case "r":
		keys := map[string][]string{}
		var chosen []flowItem
		for _, sc := range f.Scans {
			keys[sc.Key] = nil
		}
		for _, x := range items {
			if u.sel[x.id()] && x.item.Blocked == "" {
				keys[x.key] = append(keys[x.key], x.item.ID)
				chosen = append(chosen, x)
			}
		}
		if len(chosen) == 0 {
			return send(StatusMsg{Status: components.Status{Text: "Nothing is selected. Choose leftovers with space, or press c to keep them all."}})
		}
		st := ctx.Data.Remover.Settings()
		return send(ShowActionPreviewMsg{Plan: RemoveLeftoversPlan(chosen, st), Confirm: RemoverRemoveMsg{Keys: keys}})
	}
	return nil
}

// Hints are the flow's keys.
func (u *RemoverFlowUI) Hints(ctx Context) []components.KeyHint {
	f := ctx.Data.Remover.Flow
	if f == nil {
		return nil
	}
	if f.Err != "" {
		return []components.KeyHint{{Key: "enter", Desc: "close"}}
	}
	switch f.Step {
	case FlowMode:
		if f.Handover {
			return []components.KeyHint{{Key: "esc", Desc: "close"}}
		}
		h := []components.KeyHint{{Key: "↑/↓", Desc: "mode"}, {Key: "l", Desc: "depth"}}
		if ctx.Data.Remover.Native {
			h = append(h, components.KeyHint{Key: "p", Desc: "restore point"})
		}
		return append(h, components.KeyHint{Key: "enter", Desc: "start…"}, components.KeyHint{Key: "esc", Desc: "cancel"})
	case FlowPrepare, FlowUninstall, FlowScan:
		var h []components.KeyHint
		if f.Stalled > 0 {
			h = append(h, components.KeyHint{Key: "w", Desc: "show window"})
			if f.Mode == "quiet" {
				h = append(h, components.KeyHint{Key: "t", Desc: "retry with windows"})
			}
		}
		if f.Step == FlowUninstall && ctx.Data.Remover.Native {
			return append(h, components.KeyHint{Key: "x", Desc: "stop waiting"})
		}
		return append(h, components.KeyHint{Key: "x", Desc: "cancel"})
	case FlowReview:
		if len(flowItems(f)) == 0 {
			return []components.KeyHint{{Key: "enter", Desc: "finish"}}
		}
		return []components.KeyHint{{Key: "↑/↓", Desc: "choose"}, {Key: "space", Desc: "select"}, {Key: "a", Desc: "whole group"},
			{Key: "r", Desc: "remove selected…"}, {Key: "c", Desc: "keep all"}}
	case FlowDone:
		h := []components.KeyHint{{Key: "enter", Desc: "done"}}
		if len(f.Sessions) > 0 && !f.Undone {
			h = append(h, components.KeyHint{Key: "u", Desc: "undo…"})
		}
		return h
	}
	return nil
}

// View draws the flow under the module's heading.
func (u *RemoverFlowUI) View(ctx Context, head string) string {
	t := ctx.Theme
	d := ctx.Data.Remover
	u.sync(d)
	f := d.Flow
	w := ctx.Width()
	one := f.One()
	title, who := f.Title, ""
	if one != nil {
		if title == "" {
			title = "Uninstall " + one.Name
		}
		who = one.Publisher
		if one.Size > 0 {
			who = strings.TrimPrefix(who+", "+MB(one.Size), ", ")
		}
	} else {
		if title == "" {
			title = fmt.Sprintf("Leftovers from %d programs", len(f.Programs))
		}
		var names []string
		for _, p := range f.Programs {
			names = append(names, p.Name)
		}
		who = strings.Join(names, ", ")
	}
	top := t.Title.Render(components.Truncate(title, w))
	if who != "" {
		top += "\n" + t.Muted.Render(components.Truncate(who, w))
	}
	var steps []string
	for i, s := range FlowSteps {
		switch {
		case i < f.Step:
			steps = append(steps, t.Success.Render("✓ "+s))
		case i == f.Step:
			steps = append(steps, t.Accent.Bold(true).Render(fmt.Sprintf("%d %s", i+1, s)))
		default:
			steps = append(steps, t.Subtle.Render(fmt.Sprintf("%d %s", i+1, s)))
		}
	}
	top += "\n" + components.Truncate(strings.Join(steps, t.Subtle.Render(" › ")), w) + "\n\n"
	avail := max(ctx.Height()-strings.Count(head+top, "\n")-1, 4)
	var body, foot string
	switch {
	case f.Err != "":
		body = components.ErrorState{Title: "Could not uninstall", Summary: f.Err}.Render(t, w)
	case f.Step == FlowMode:
		body, foot = u.modeView(ctx, f, w)
	case f.Step == FlowPrepare || f.Step == FlowUninstall:
		body, foot = u.runView(ctx, f, w)
	case f.Step == FlowScan:
		body, foot = u.scanView(ctx, f, w)
	case f.Step == FlowReview:
		body, foot = u.reviewView(ctx, f, w, avail)
	case f.Step == FlowDone:
		body, foot = u.doneView(ctx, f, w)
	}
	out := head + top + body
	if foot != "" {
		out += "\n\n" + t.Muted.Render(components.Wrap(foot, w))
	}
	return out
}

func (u *RemoverFlowUI) modeView(ctx Context, f *RemoverFlow, w int) (string, string) {
	t := ctx.Theme
	d := ctx.Data.Remover
	one := f.One()
	if f.Handover {
		mgr := "its package manager"
		if one != nil && one.Manager != "" {
			mgr = one.Manager
		}
		return t.Accent.Render("Waiting for "+mgr+"…") + "\n" + t.Muted.Render(components.Wrap("Confirm the removal in the preview. ATLAS hands this terminal to "+mgr+"; when it finishes, ATLAS looks for what it left behind.", w)), ""
	}
	var lines []string
	for n, m := range flowModes(d.Native) {
		name, desc := modeText(d.Native, m, one)
		ok, why := modeOK(f, d.Native, m)
		if !ok {
			desc = why
		}
		box, style := "( )", t.Body.Render
		prefix := "  "
		if m == u.mode {
			box, style, prefix = t.Accent.Render("(•)"), t.Accent.Bold(true).Render, t.Accent.Render("› ")
		}
		if !ok {
			box, style = t.Subtle.Render("( )"), t.Subtle.Render
		}
		lines = append(lines, prefix+box+" "+style(fmt.Sprintf("%d  %s", n+1, name)))
		for _, l := range strings.Split(components.Wrap(desc, max(w-8, 10)), "\n") {
			st := t.Muted.Render
			if !ok {
				st = t.Subtle.Render
			}
			lines = append(lines, "        "+st(l))
		}
	}
	var lv []string
	for _, l := range Levels {
		if l == u.level {
			lv = append(lv, t.Accent.Bold(true).Render("● "+LevelNames[l]))
		} else {
			lv = append(lv, t.Muted.Render("○ "+LevelNames[l]))
		}
	}
	lines = append(lines, "", t.Subtle.Render("Leftover search depth (l)  ")+strings.Join(lv, "   "),
		t.Muted.Render(components.Wrap(LevelHint[u.level], w)))
	if d.Native {
		box := "[ ]"
		if u.rp {
			box = t.Accent.Render("[x]")
		}
		lines = append(lines, "", box+" "+t.Body.Render("Create a restore point first")+t.Subtle.Render(" (p)"))
	}
	if one != nil {
		if pr, ok := d.Prep[one.ID]; ok {
			if cmd := pr.Command; cmd != "" && d.Native {
				lines = append(lines, "", t.Subtle.Render("Uninstaller  ")+t.Muted.Render(components.Truncate(cmd, max(w-13, 10))))
			}
			if len(pr.Processes) > 0 {
				lines = append(lines, t.Warning.Render(components.Wrap(fmt.Sprintf("It is open (%s). It will be closed gently before uninstalling.", strings.Join(firstN(pr.Processes, 3), ", ")), w)))
			}
		}
		if one.Broken || one.NoUninstaller {
			lines = append(lines, t.Warning.Render(components.Wrap("The official uninstaller is missing or broken: use forced mode, which removes everything with the leftover scanner.", w)))
		}
	}
	for _, p := range f.Programs {
		if p.Protected != nil {
			lines = append(lines, "", t.Warning.Render("Protected component.")+" "+t.Muted.Render(components.Wrap("Other programs may need it. The leftover search is limited to what is safe.", max(w-22, 10))))
			break
		}
	}
	foot := "A restore point is created before anything is touched."
	switch {
	case !d.Native:
		foot = "Nothing is removed until you confirm."
	case one != nil && one.CanQuiet:
		foot = "This program supports silent uninstall."
	case !u.rp:
		foot = "Nothing is touched until you confirm."
	}
	return strings.Join(lines, "\n"), foot
}

func firstN(s []string, n int) []string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// ckRow is one of the prepare/scan checklist's rows.
func ckRow(ctx Context, state, title, sub, note string, w int) string {
	t := ctx.Theme
	mark := t.Subtle.Render("○")
	switch state {
	case "run":
		mark = t.Accent.Render("●")
	case "ok":
		mark = t.Success.Render("✓")
	case "warn":
		mark = t.Warning.Render("!")
	}
	left := mark + " " + t.Body.Render(title)
	if sub != "" {
		left += "  " + t.Subtle.Render(sub)
	}
	if note != "" {
		gap := max(w-lipgloss.Width(left)-lipgloss.Width(note)-2, 1)
		return components.Truncate(left+strings.Repeat(" ", gap)+t.Muted.Render(note), w)
	}
	return components.Truncate(left, w)
}

func stepState(p core.UninstallProgress, ok bool) string {
	if !ok {
		return ""
	}
	switch p.Status {
	case "running":
		return "run"
	case "warn":
		return "warn"
	}
	return "ok"
}

func (u *RemoverFlowUI) runView(ctx Context, f *RemoverFlow, w int) (string, string) {
	t := ctx.Theme
	d := ctx.Data.Remover
	one := f.One()
	name := "the programs"
	if one != nil {
		name = one.Name
	}
	var rows []string
	if d.Native {
		rp, ok := f.Steps["restore"]
		note := map[string]string{"done": "Created", "warn": "Failed", "skipped": "Not needed"}[rp.Status]
		sub := "In case you want to go back"
		if rp.Status == "warn" && rp.Detail != "" {
			sub = rp.Detail
		}
		if rp.Status == "running" {
			sub = "Creating a restore point. This can take a few minutes…"
		}
		rows = append(rows, ckRow(ctx, stepState(rp, ok), "Restore point", sub, note, w))
		cl, ok := f.Steps["close"]
		note = ""
		if cl.Status == "done" {
			note = "Was not open"
			if cl.Detail != "" {
				note = "Closed: " + cl.Detail
			}
		}
		rows = append(rows, ckRow(ctx, stepState(cl, ok), "Close "+name, "If it is open, it is closed gently", note, w))
	}
	un, ok := f.Steps["uninstall"]
	sub := "It runs and all its processes are awaited"
	if one != nil && one.Source == "store" {
		sub = "The Store package is removed"
	}
	note := ""
	if un.Status == "skipped" {
		note = "Forced mode"
	}
	rows = append(rows, ckRow(ctx, stepState(un, ok), "Official uninstaller", sub, note, w))
	body := strings.Join(rows, "\n")
	foot := "Preparing. This takes a few seconds."
	if f.Step == FlowUninstall {
		h, p := "Waiting for the uninstaller", "Follow the steps in the uninstaller window. ATLAS waits for all its processes, not just the first one."
		if f.Mode == "quiet" {
			h, p = "Uninstalling silently", "No windows. You do not need to do anything."
		}
		switch un.Status {
		case "done":
			h, p = "Uninstaller finished", "Now ATLAS looks for what it left behind."
		case "warn":
			h, p = "The uninstaller finished with warnings", un.Detail
		}
		body += "\n\n" + t.Accent.Bold(true).Render(h) + "\n" + t.Muted.Render(components.Wrap(p, w))
		if un.Status == "running" && un.Detail != "" {
			body += "\n" + t.Subtle.Render(components.Truncate(un.Detail, w))
		}
		if f.Stalled > 0 {
			msg := fmt.Sprintf("%s has shown no activity for %s. It may be waiting for an answer in a window you can't see.", name, stallText(f.Stalled))
			keys := "w: show window"
			if f.Mode == "quiet" {
				keys += " · t: retry with windows"
			}
			keys += " · x: stop waiting"
			body += "\n\n" + t.Warning.Render(components.Wrap("! "+msg, w)) + "\n" + t.Subtle.Render(keys)
		}
		foot = ModeName(f.Mode) + " mode."
	}
	if f.Cancelling {
		foot = "Cancelling…"
	}
	return body, foot
}

// ScanSteps are the leftover search's steps, as the engine reports them.
var ScanSteps = []string{"Files and folders", "Shortcuts", "Registry by name", "Services, tasks, startup and firewall", "File types and COM components"}

func (u *RemoverFlowUI) scanView(ctx Context, f *RemoverFlow, w int) (string, string) {
	rows := ScanSteps
	if f.Level == "safe" {
		rows = rows[:4]
	}
	at := -1
	for i, s := range ScanSteps {
		if strings.HasPrefix(f.ScanLabel, s) {
			at = i
		}
	}
	var out []string
	for i, s := range rows {
		state, sub := "", "Waiting"
		switch {
		case i < at:
			state, sub = "ok", "Checked"
		case i == at:
			state, sub = "run", "Checking…"
		}
		out = append(out, ckRow(ctx, state, s, sub, "", w))
	}
	foot := "Looking for leftovers. Each one has a confidence from 0 to 100 and the reason."
	if f.Cancelling {
		foot = "Cancelling…"
	}
	return strings.Join(out, "\n"), foot
}

func (u *RemoverFlowUI) reviewView(ctx Context, f *RemoverFlow, w, avail int) (string, string) {
	t := ctx.Theme
	items := flowItems(f)
	if len(items) == 0 {
		return components.EmptyState{Title: "Nothing left", Message: "The uninstaller removed everything. No cleanup needed."}.Render(t, w), ""
	}
	inner := max(w-4, 20)
	confW, sizeW := 9, 8
	var lines []string
	selStart, selEnd := 0, 0
	u.idx = clampIdx(u.idx, len(items))
	typ := ""
	for i, x := range items {
		if x.typ != typ {
			typ = x.typ
			n, on, free := 0, 0, 0
			for _, y := range items {
				if y.typ == typ {
					n++
					if y.item.Blocked == "" {
						free++
						if u.sel[y.id()] {
							on++
						}
					}
				}
			}
			box := "[ ]"
			switch {
			case free == 0:
				box = "   "
			case on == free:
				box = t.Accent.Render("[x]")
			case on > 0:
				box = t.Accent.Render("[-]")
			}
			if len(lines) > 0 {
				lines = append(lines, "")
			}
			lines = append(lines, box+" "+t.Title.Render(typeLabel(typ))+"  "+t.Subtle.Render(fmt.Sprint(n)))
		}
		focus := i == u.idx
		prefix, style := "  ", t.Body.Render
		if focus {
			prefix, style = t.Accent.Render("› "), t.Accent.Bold(true).Render
			selStart = len(lines)
		}
		box := "[ ]"
		switch {
		case x.item.Blocked != "":
			box = t.Subtle.Render("[-]")
		case u.sel[x.id()]:
			box = t.Accent.Render("[x]")
		}
		path := x.item.Display
		if path == "" {
			path = x.item.Target
		}
		right := confBar(t, x.item.Score) + "  " + padLeft(MB(x.item.Size), sizeW)
		if x.item.Size == 0 {
			right = confBar(t, x.item.Score) + "  " + strings.Repeat(" ", sizeW)
		}
		left := prefix + box + " "
		room := max(inner-lipgloss.Width(left)-confW-sizeW-4, 8)
		lines = append(lines, left+style(components.PadRight(components.Truncate(path, room), room))+"  "+right)
		if focus {
			why := strings.Join(x.item.Reasons, ". ")
			if x.item.Blocked != "" {
				why = strings.TrimSpace("Blocked for safety: " + x.item.Blocked + ". " + why)
			}
			if why != "" {
				for _, l := range strings.Split(components.Wrap(why, max(inner-8, 10)), "\n") {
					lines = append(lines, "      "+t.Muted.Render(l))
				}
			}
			if path != x.item.Target && x.item.Target != "" {
				lines = append(lines, "      "+t.Subtle.Render(components.Truncate(x.item.Target, max(inner-8, 10))))
			}
			selEnd = len(lines)
		}
	}
	n, size := 0, int64(0)
	for _, x := range items {
		if u.sel[x.id()] && x.item.Blocked == "" {
			n++
			size += x.item.Size
		}
	}
	hdr := t.Subtle.Render(components.PadRight("    Location", inner-confW-sizeW-2) + "Confidence" + padLeft("Size", sizeW-2))
	bh := min(len(lines)+3, max(avail-3, 5))
	body := components.Box(t, fmt.Sprintf("Leftovers · %d", len(items)), hdr+"\n"+strings.Join(windowLines(lines, selStart, max(selEnd, selStart+1), bh-3), "\n"), w, bh)
	where := "Everything goes to the quarantine."
	if ctx.Data.Remover.Settings().DeleteMode == "delete" {
		where = "Everything is deleted permanently (Settings)."
	}
	foot := fmt.Sprintf("%d of %d selected, %s. High-confidence items are selected by default. %s", n, len(items), MB(size), where)
	if f.Removing != "" {
		foot = "Moving to the quarantine: " + f.Removing
	}
	if f.StillRegistered && f.Mode != "forced" {
		foot = "The program is still registered: maybe you cancelled the uninstaller. Review the leftovers carefully.\n" + foot
	}
	return body, foot
}

func (u *RemoverFlowUI) doneView(ctx Context, f *RemoverFlow, w int) (string, string) {
	t := ctx.Theme
	one := f.One()
	title := fmt.Sprintf("%d programs: done", len(f.Programs))
	if one != nil {
		title = one.Name + ": done"
	}
	if f.Trace != "" {
		title = f.Title + ": done"
	}
	r := f.Removed
	var lines []string
	lines = append(lines, t.Success.Bold(true).Render("✓ "+title))
	moved := "No leftovers were removed."
	if r != nil && r.OK+r.Failed > 0 {
		verb := "Moved to the quarantine"
		if ctx.Data.Remover.Settings().DeleteMode == "delete" {
			verb = "Deleted permanently"
		}
		moved = verb + ": " + rplural(r.OK, "{n} leftover", "{n} leftovers")
		if r.Failed > 0 {
			moved += fmt.Sprintf(", %d could not be moved", r.Failed)
		}
		moved += "."
	}
	lines = append(lines, t.Body.Render(components.Wrap(moved, w)))
	if r != nil && r.RestartRequired {
		msg := "Some files were in use and leave at the next restart. Restart the PC before installing it again."
		if r.RebootUnrestorable > 0 {
			msg += " " + rplural(r.RebootUnrestorable, "{n} of them is deleted, not kept in the quarantine.", "{n} of them are deleted, not kept in the quarantine.")
		}
		lines = append(lines, t.Warning.Render(components.Wrap("! "+msg, w)))
	}
	if r != nil && len(r.Errors) > 0 {
		lines = append(lines, t.Subtle.Render(components.Wrap(strings.Join(firstN(r.Errors, 3), " · "), w)))
	}
	if len(f.Lingering) > 0 {
		lines = append(lines, t.Muted.Render(components.Wrap(fmt.Sprintf("Its uninstaller left %s open. ATLAS did not wait for it; close it when you like.", strings.Join(firstN(f.Lingering, 3), ", ")), w)))
	}
	ok, freed := 0, int64(0)
	if r != nil {
		ok, freed = r.OK, r.Freed
	}
	stats := []string{t.Strong.Render(fmt.Sprint(ok)) + t.Muted.Render(" leftovers removed"), t.Strong.Render(MB(freed)) + t.Muted.Render(" freed")}
	if f.Mode != "" {
		stats = append(stats, t.Strong.Render(ModeName(f.Mode))+t.Muted.Render(" mode"))
	}
	lines = append(lines, "", strings.Join(stats, t.Subtle.Render("  ·  ")))
	foot := ""
	switch {
	case f.Undone:
		foot = "Leftovers put back in place."
	case f.Running:
		foot = "Restoring…"
	case len(f.Sessions) > 0:
		foot = "Everything is in the quarantine in case something stopped working. Press u to undo."
	}
	return strings.Join(lines, "\n"), foot
}

// ---- previews -----------------------------------------------------------------

// UninstallPlan previews an uninstall.
func UninstallPlan(p core.RemoverProgram, o core.UninstallOptions, native bool, prep core.UninstallPrep) core.ActionPlan {
	var what []string
	if o.RestorePoint {
		what = append(what, "Creates a Windows restore point first")
	}
	if native {
		what = append(what, "Closes "+p.Name+" if it is open")
	}
	how := "ATLAS runs the official uninstaller with its windows; follow its steps."
	switch o.Mode {
	case "quiet":
		how = "ATLAS runs the official uninstaller silently: no windows or questions."
		what = append(what, "Runs the official uninstaller silently")
	case "forced":
		how = "ATLAS skips the uninstaller and only looks for what the program left behind."
		if p.Source == "store" {
			how = "ATLAS removes the Store package, then looks for what it left behind."
			what = append(what, "Removes the Store package")
		} else {
			what = append(what, "Skips the official uninstaller (forced mode)")
		}
	default:
		what = append(what, "Opens the official uninstaller with its windows")
	}
	what = append(what, "Looks for leftovers ("+LevelNames[o.Level]+"); nothing is removed until you choose")
	plan := core.ActionPlan{
		Title:       "Uninstall " + p.Name,
		WhatHappens: how + " ATLAS waits for all its processes, then searches for leftovers and shows them to you.",
		Why:         "Uninstalling removes the program; the leftover search finds what uninstallers usually leave behind.",
		WhatChanges: what,
		Safety:      "Nothing is ever closed or killed except the program itself, gently. If the uninstaller stops responding, you choose what to do.",
		Reversible:  "No: the program has to be installed again. The restore point can bring back system settings.",
		Available:   true,
		Destructive: true,
	}
	if prep.Command != "" {
		plan.Technical = append(plan.Technical, "Uninstaller: "+prep.Command)
	}
	if prep.QuietCommand != "" && o.Mode == "quiet" {
		plan.Technical = append(plan.Technical, "Silent: "+prep.QuietCommand)
	}
	if o.Mode == "forced" && p.Source != "store" {
		plan.WhatChanges = append(plan.WhatChanges, "The official uninstaller is not run: review the leftovers carefully")
	}
	return plan
}

// RemoveLeftoversPlan previews removing the chosen leftovers.
func RemoveLeftoversPlan(chosen []flowItem, st core.RemoverSettings) core.ActionPlan {
	var size int64
	count := map[string]int{}
	for _, x := range chosen {
		size += x.item.Size
		count[x.typ]++
	}
	var what []string
	for _, g := range LeftoverTypes {
		if n := count[g.ID]; n > 0 {
			what = append(what, fmt.Sprintf("%s: %d", g.Label, n))
		}
	}
	for i, x := range chosen {
		if i == 12 {
			what = append(what, fmt.Sprintf("…and %d more", len(chosen)-12))
			break
		}
		what = append(what, "  "+x.item.Display)
	}
	plan := core.ActionPlan{
		Title:       "Move " + rplural(len(chosen), "{n} leftover", "{n} leftovers") + " to the quarantine",
		WhatHappens: "ATLAS saves each item exactly as it was (files, registry keys as .reg, and tasks and services with their settings), then removes it.",
		Why:         "These are what the program left behind: they take space or run for nothing.",
		WhatChanges: what,
		Safety:      "Blocked items and your exclusions are never touched. Files in use are moved at the next restart.",
		Reversible:  fmt.Sprintf("Yes, for %d days: Program Remover › Quarantine puts everything back.", st.QuarantineDays),
		Available:   true,
	}
	if size > 0 {
		plan.Title += ", " + MB(size)
	}
	if st.DeleteMode == "delete" {
		plan.Title = strings.Replace(plan.Title, "Move", "Delete", 1)
		plan.Title = strings.Replace(plan.Title, " to the quarantine", " permanently", 1)
		plan.WhatHappens = "ATLAS deletes each item. Nothing is kept: Settings say to delete permanently."
		plan.Reversible = "No. Nothing is kept in the quarantine."
		plan.Destructive = true
	}
	return plan
}

func undoPlan(f *RemoverFlow) core.ActionPlan {
	n := 0
	if f.Removed != nil {
		n = f.Removed.OK
	}
	return core.ActionPlan{
		Title:       "Put back " + rplural(n, "{n} leftover", "{n} leftovers"),
		WhatHappens: "ATLAS puts back everything this uninstall moved to the quarantine, where it was.",
		WhatChanges: []string{"Restores " + rplural(n, "{n} item", "{n} items") + " from the quarantine"},
		Safety:      "Something already at an original place is never overwritten.",
		Reversible:  "Yes: the program's uninstall can remove them again.",
		Available:   true,
	}
}
