package screens

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/components"
	"github.com/deepakraj1207/atlas/internal/tui/theme"
)

// startupRec are StellarHub's apps that are fine to start later by hand.
var startupRec = []string{"steam", "discord", "spotify", "epicgames", "onedrive", "teams", "skype", "adobe", "creative cloud",
	"battle.net", "origin", "ea desktop", "ubisoft", "dropbox", "googledrive", "zoom", "riot", "roblox"}

// startupReview are script hosts: what they run may be the user's own.
var startupReview = []string{"wscript.exe", "cscript.exe", "powershell.exe", "pwsh.exe", "cmd.exe", "mshta.exe", "rundll32.exe"}

func startupExe(s core.StartupItem) string {
	cmd := strings.TrimSpace(s.Command)
	if strings.HasPrefix(cmd, `"`) {
		if i := strings.Index(cmd[1:], `"`); i >= 0 {
			cmd = cmd[1 : i+1]
		}
	} else if i := strings.IndexAny(cmd, " \t"); i > 0 && !strings.Contains(strings.ToLower(cmd[:i]), `\program`) {
		cmd = cmd[:i]
	}
	return strings.ToLower(filepath.Base(strings.ReplaceAll(cmd, `\`, "/")))
}

// StartupRecommended: on, and one of StellarHub's apps that needn't start
// with the computer.
func StartupRecommended(s core.StartupItem) bool {
	if !s.Enabled || !s.CanToggle {
		return false
	}
	hay := strings.ToLower(s.Name + " " + startupExe(s))
	return slices.ContainsFunc(startupRec, func(r string) bool { return strings.Contains(hay, r) })
}

// StartupReview: on, and a script host (check what it runs first).
func StartupReview(s core.StartupItem) bool {
	return s.Enabled && slices.Contains(startupReview, startupExe(s))
}

// OptArea is one row of the Overview's "What we found".
type OptArea struct {
	ID, Name, Text, Value string
	// Tone: "ok", "warn" or "bad"; Ready is false while it is measured.
	Tone  string
	Ready bool
	Fill  float64
	Tab   string
}

func countIf[T any](xs []T, f func(T) bool) int {
	n := 0
	for _, x := range xs {
		if f(x) {
			n++
		}
	}
	return n
}

// OptAreas is StellarHub's areas, from what was measured.
func OptAreas(d DataView) []OptArea {
	var out []OptArea
	clean := OptArea{ID: "clean", Name: "Cleanup", Tab: "Cleanup"}
	switch {
	case d.Junk != nil:
		total := d.Junk.Bytes()
		clean.Ready, clean.Text, clean.Tone, clean.Fill = true, "Nothing to clean", "ok", 1
		if total > 1e8 {
			clean.Text = fmt.Sprintf("%s in %s", GB(total), categories(countIf(d.Junk.Items, func(c core.JunkCategory) bool { return c.Size > 0 })))
			clean.Value, clean.Tone, clean.Fill = GB(total), "warn", 0.7
		}
		if total > 3e9 {
			clean.Tone, clean.Fill = "bad", 0.45
		}
	case d.JunkErr != "":
		clean.Ready, clean.Text, clean.Value, clean.Tone = true, "Couldn't measure: "+d.JunkErr, "—", "warn"
	}
	out = append(out, clean)

	st := OptArea{ID: "startup", Name: "Startup", Tab: "Startup"}
	switch {
	case d.Startup != nil:
		items := d.Startup.Items
		on := countIf(items, func(s core.StartupItem) bool { return s.Enabled })
		rv := countIf(items, StartupReview)
		st.Ready, st.Tone, st.Fill = true, "ok", 1
		st.Text = fmt.Sprintf("%d of %d start when you sign in", on, len(items))
		if rv > 0 {
			st.Text += fmt.Sprintf("; %d high-impact scripts", rv)
			st.Value, st.Tone, st.Fill = "Review", "warn", 0.7
		}
	case d.StartupErr != "":
		st.Ready, st.Text, st.Value, st.Tone = true, "Couldn't measure: "+d.StartupErr, "—", "warn"
	}
	out = append(out, st)

	sv := OptArea{ID: "services", Name: "Services", Tab: "Services"}
	switch {
	case d.Services != nil:
		n := len(d.Services.Pending("bal"))
		sv.Ready, sv.Text, sv.Tone, sv.Fill = true, "No recommended changes", "ok", 1
		if n > 0 {
			sv.Text, sv.Value, sv.Tone, sv.Fill = fmt.Sprintf("%d services you don't use", n), fmt.Sprint(n), "warn", 0.7
		}
	case d.ServicesErr != "":
		sv.Ready, sv.Text, sv.Value, sv.Tone = true, "Couldn't measure: "+d.ServicesErr, "—", "warn"
	}
	out = append(out, sv)

	// The registry, only while the opt-in cleaner is on. It is never
	// part of the score or of "Optimize everything".
	if d.RegistryOn {
		rg := OptArea{ID: "registry", Name: "Registry", Tab: "Registry"}
		switch {
		case d.RegistryScanned:
			n := 0
			for _, g := range d.Registry {
				n += len(g.Items)
			}
			rg.Ready, rg.Text, rg.Tone, rg.Fill = true, "No broken entries", "ok", 1
			if n > 0 {
				rg.Text, rg.Value, rg.Tone, rg.Fill = fmt.Sprintf("%d broken entries", n), fmt.Sprint(n), "warn", 0.7
			}
		case d.RegistryErr != "":
			rg.Ready, rg.Text, rg.Value, rg.Tone = true, "Couldn't measure: "+d.RegistryErr, "—", "warn"
		}
		out = append(out, rg)
	}

	pf := OptArea{ID: "performance", Name: "Performance", Tab: "Performance"}
	switch {
	case d.Perf != nil && d.Perf.AC == "":
		pf.Ready, pf.Text, pf.Tone, pf.Fill = true, "This system has no power modes to choose from", "ok", 1
	case d.Perf != nil:
		pf.Ready, pf.Tone, pf.Fill = true, "ok", 1
		pf.Text = "Power mode when plugged in: " + powerName(d.Perf.AC)
		if d.Perf.AC != "best" {
			pf.Value, pf.Tone, pf.Fill = "Could be better", "warn", 0.7
		}
	case d.PerfErr != "":
		pf.Ready, pf.Text, pf.Value, pf.Tone = true, "Couldn't measure: "+d.PerfErr, "—", "warn"
	}
	out = append(out, pf)
	for i := range out {
		if d.OptPending[out[i].ID] {
			out[i].Ready = false
		}
		if out[i].Ready && out[i].Value == "" {
			out[i].Value = "Good"
		}
	}
	return out
}

func powerName(v string) string {
	switch v {
	case "best":
		return "Best performance"
	case "efficiency":
		return "Best power efficiency"
	}
	return "Balanced"
}

// OptScore is StellarHub's calcScore: junk, heavy startup and services
// you don't use.
func OptScore(d DataView) int {
	var junk float64
	if d.Junk != nil {
		junk = float64(d.Junk.Bytes()) / 1e9
	}
	heavy, rv, svc := 0, 0, 0
	if d.Startup != nil {
		heavy = countIf(d.Startup.Items, StartupRecommended)
		rv = countIf(d.Startup.Items, StartupReview)
	}
	if d.Services != nil {
		svc = len(d.Services.Pending("bal"))
	}
	s := 100 - min(25, junk*0.8) - min(15, float64(heavy*4+rv*3)) - min(10, float64(svc*2))
	return max(25, min(99, int(s+0.5)))
}

// junkPlan are the categories "Optimize everything" cleans: the
// recommended ones that aren't open.
func junkPlan(d DataView) (ids []string, size int64) {
	if d.Junk == nil {
		return nil, 0
	}
	for _, c := range d.Junk.Items {
		if c.Default && c.Busy == "" && !c.NeedsAdmin && c.Size > 0 {
			ids = append(ids, c.ID)
			size += c.Size
		}
	}
	return ids, size
}

// OptProjected is about what "Optimize everything" would get to.
func OptProjected(d DataView) int {
	_, sel := junkPlan(d)
	rec, svc := 0, 0
	if d.Startup != nil {
		rec = countIf(d.Startup.Items, StartupRecommended)
	}
	if d.Services != nil {
		svc = len(d.Services.Pending("bal"))
	}
	return min(99, OptScore(d)+int(min(25, float64(sel)/1e9*0.8)+0.5)+min(15, rec*4)+min(10, svc*2))
}

// OptStep is one step of "Optimize everything".
type OptStep struct {
	ID, Title, Desc string
	Admin, Lock     bool
	Disabled        bool
}

// OptPlanSteps are StellarHub's steps, from what was measured.
func OptPlanSteps(d DataView) []OptStep {
	var out []OptStep
	if d.RestorePoints {
		out = append(out, OptStep{ID: "restore", Title: "Create a restore point", Desc: "To go back if you don't like something.", Admin: true, Lock: true})
	}
	ids, size := junkPlan(d)
	out = append(out, OptStep{ID: "clean", Title: "Clean " + GB(size) + " of unneeded files",
		Desc: categories(len(ids)) + ": temporary files, caches, dumps and the Recycle Bin.", Disabled: len(ids) == 0})
	var rec []string
	if d.Startup != nil {
		for _, s := range d.Startup.Items {
			if StartupRecommended(s) {
				rec = append(rec, s.Name)
			}
		}
	}
	desc := strings.Join(rec, ", ")
	if desc == "" {
		desc = "Nothing recommended"
	}
	out = append(out, OptStep{ID: "startup", Title: fmt.Sprintf("Remove %d apps from startup", len(rec)), Desc: desc, Disabled: len(rec) == 0})
	svc := 0
	if d.Services != nil {
		svc = len(d.Services.Pending("bal"))
	}
	out = append(out, OptStep{ID: "services", Title: "Services: balanced profile", Admin: true, Disabled: svc == 0,
		Desc: fmt.Sprintf("%d services you don't use are set to manual or disabled.", svc)})
	best := d.Perf == nil || d.Perf.AC == "" || d.Perf.AC == "best"
	out = append(out, OptStep{ID: "power", Title: "Power mode when plugged in: best performance", Disabled: best,
		Desc: "The same setting as the system's power settings. Battery mode stays as it is."})
	return out
}

// OptRunStep is one step of a running or finished "Optimize everything".
type OptRunStep struct {
	ID, Title string
	// State is "wait", "run", "done" or "skip".
	State, Msg string
}

// OptRun is "Optimize everything" as it runs, and its result.
type OptRun struct {
	Steps []OptRunStep
	Freed int64
	Done  bool
	// Undoing while its changes are put back; CanUndo once it is done.
	Undoing, CanUndo bool
	Before           int
}

// Overview is Super Optimizer's Overview: StellarHub's score, what was
// found in each area, and "Optimize everything".
type Overview struct {
	idx int
	// plan is true while the steps are being chosen; on holds them.
	plan bool
	on   map[string]bool
}

// NewOverview creates the tab.
func NewOverview() *Overview { return &Overview{} }

// SelfScrolling: the tab fits itself to the height.
func (o *Overview) SelfScrolling() bool { return true }

// HandlesBack: Esc closes the plan.
func (o *Overview) HandlesBack(Context) bool { return o.plan }

func ready(d DataView) bool {
	for _, a := range OptAreas(d) {
		if !a.Ready {
			return false
		}
	}
	return true
}

// Update handles keys.
func (o *Overview) Update(msg tea.Msg, ctx Context) (Screen, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return o, nil
	}
	d := ctx.Data
	k := key.String()
	if r := d.OptRun; (r != nil && !r.Done) || (!d.OptimizerAvailable && !d.JunkAvailable) {
		return o, nil
	}
	if o.plan {
		steps := OptPlanSteps(d)
		moveIdx(&o.idx, k, len(steps))
		switch k {
		case "esc", "backspace":
			o.plan = false
		case " ":
			s := steps[clampIdx(o.idx, len(steps))]
			if !s.Lock && !s.Disabled {
				o.on[s.ID] = !o.on[s.ID]
			}
		case "enter":
			var chosen []OptStep
			for _, s := range steps {
				if o.on[s.ID] {
					chosen = append(chosen, s)
				}
			}
			if !slices.ContainsFunc(chosen, func(s OptStep) bool { return !s.Lock }) {
				return o, send(StatusMsg{Status: components.Status{Text: "Nothing is chosen. Pick steps with space."}})
			}
			o.plan = false
			var ids []string
			for _, s := range chosen {
				ids = append(ids, s.ID)
			}
			return o, send(ShowActionPreviewMsg{Plan: OptimizePlan(d, chosen), Confirm: RunOptimizeMsg{Steps: ids}})
		}
		return o, nil
	}
	switch k {
	case "enter", "s", "f5":
		if d.OptAnalyzing {
			return o, nil
		}
		return o, send(AnalyzeOptimizerMsg{})
	case "o":
		if !d.OptAsked || !ready(d) {
			return o, send(StatusMsg{Status: components.Status{Text: "Analyze first (Enter): it is read-only and tells what can be improved."}})
		}
		o.plan, o.idx, o.on = true, 0, map[string]bool{}
		for _, s := range OptPlanSteps(d) {
			o.on[s.ID] = !s.Disabled
		}
	case "u":
		if r := d.OptRun; r != nil && r.CanUndo {
			return o, send(ShowActionPreviewMsg{Plan: UndoOptimizePlan(r), Confirm: UndoOptimizeMsg{}})
		}
	}
	return o, nil
}

// Hints lists the keys.
func (o *Overview) Hints(ctx Context) []components.KeyHint {
	d := ctx.Data
	if r := d.OptRun; (r != nil && !r.Done) || (!d.OptimizerAvailable && !d.JunkAvailable) {
		return nil
	}
	if o.plan {
		return []components.KeyHint{{Key: "↑/↓", Desc: "choose"}, {Key: "space", Desc: "include"}, {Key: "enter", Desc: "start…"}, {Key: "esc", Desc: "cancel"}}
	}
	h := []components.KeyHint{{Key: "enter", Desc: "analyze"}}
	if d.OptAsked && ready(d) {
		h = []components.KeyHint{{Key: "o", Desc: "optimize everything…"}, {Key: "enter", Desc: "analyze again"}}
	}
	if r := d.OptRun; r != nil && r.CanUndo {
		h = append(h, components.KeyHint{Key: "u", Desc: "undo changes…"})
	}
	return h
}

// View renders the tab.
func (o *Overview) View(ctx Context) string {
	t := ctx.Theme
	d := ctx.Data
	w := ctx.Width()
	head := pageHead(ctx, "Overview", "Your PC's score and what can be improved", w) + "\n\n"
	if !d.OptimizerAvailable && !d.JunkAvailable {
		return head + components.ErrorState{Title: "Super Optimizer is unavailable", Summary: "ATLAS couldn't set it up."}.Render(t, w)
	}
	var left []string
	score := OptScore(d)
	switch {
	case d.OptRun != nil && !d.OptRun.Done:
		left = append(left, t.Accent.Bold(true).Render("Working…"), t.Muted.Render("You can keep using your PC in the meantime."))
	case !d.OptAsked:
		left = append(left, t.Title.Render("—")+t.Subtle.Render("  not analyzed yet"), t.Body.Render("Not analyzed yet"),
			t.Muted.Render(components.Wrap("The analysis measures junk files, startup apps, services and power settings. It is read-only; nothing changes.", w)))
	case d.OptAnalyzing || !ready(d):
		left = append(left, t.Title.Render("…")+t.Subtle.Render("  analyzing…"), t.Body.Render("Checking your system"), t.Muted.Render("This is read-only; nothing changes."))
	default:
		tone := theme.ToneOK
		state, sub := "Your PC is in good shape", "Nothing urgent. Analyze again whenever you like."
		if score < 85 {
			tone, state = theme.ToneWarn, "There is room to improve"
			sub = fmt.Sprintf("“Optimize everything” would get you to about %d points.", OptProjected(d))
		}
		if r := d.OptRun; r != nil && r.Done {
			sub = "Changes can be undone from here (u) or with the restore point."
		}
		left = append(left, t.ToneStyle(tone).Bold(true).Render(fmt.Sprint(score))+t.Subtle.Render("  out of 100")+"  "+meterBar(t, float64(score), 20, tone),
			t.Body.Bold(true).Render(state), t.Muted.Render(components.Wrap(sub, w)))
	}
	top := strings.Join(left, "\n") + "\n\n"
	avail := max(ctx.Height()-strings.Count(head+top, "\n")-1, 3)
	switch {
	case o.plan:
		return head + top + o.planView(ctx, w, avail)
	case d.OptRun != nil:
		return head + top + runView(ctx, d.OptRun, w, avail)
	}
	return head + top + findingsView(ctx, w, avail)
}

func findingsView(ctx Context, w, avail int) string {
	t := ctx.Theme
	d := ctx.Data
	if !d.OptAsked {
		msg := "Press Enter to analyze your PC and see what can be improved. Each area gets a result: cleanup, startup, services and performance. Then “Optimize everything” (o) does what is safe" + map[bool]string{true: ", with a restore point first.", false: "."}[d.RestorePoints]
		return components.EmptyState{Title: "Analyze your PC to see what can be improved", Message: msg}.Render(t, w)
	}
	inner := max(w-4, 20)
	var lines []string
	for _, a := range OptAreas(d) {
		val, txt := "", t.Subtle.Render("Measuring…")
		bar := strings.Repeat(" ", 10)
		if a.Ready {
			tone := map[string]theme.Tone{"ok": theme.ToneOK, "warn": theme.ToneWarn, "bad": theme.ToneBad}[a.Tone]
			val = t.ToneStyle(tone).Render(a.Value)
			txt = t.Muted.Render(a.Text)
			bar = meterBar(t, a.Fill*100, 10, tone)
		}
		name := t.Body.Bold(true).Render(components.PadRight(a.Name, 12))
		right := bar + "  " + padLeft(val, 15)
		gap := max(inner-lipgloss.Width(name)-lipgloss.Width(right)-1, 1)
		lines = append(lines, components.Truncate(name+components.PadRight(components.Truncate(" "+txt, gap), gap)+right, inner))
	}
	lines = append(lines, "", t.Subtle.Render(components.Truncate("Each area has its own tab (←/→) to review it.", inner)))
	return components.Box(t, "What we found", strings.Join(lines, "\n"), w, min(len(lines)+2, avail))
}

func (o *Overview) planView(ctx Context, w, avail int) string {
	t := ctx.Theme
	d := ctx.Data
	steps := OptPlanSteps(d)
	o.idx = clampIdx(o.idx, len(steps))
	admin := d.Services != nil && d.Services.Admin
	inner := max(w-4, 20)
	var lines []string
	selStart, selEnd := 0, 0
	for i, s := range steps {
		focus := i == o.idx
		prefix, style := "  ", t.Body.Render
		if focus {
			prefix, style = t.Accent.Render("› "), t.Accent.Bold(true).Render
			selStart = len(lines)
		}
		box := "[ ]"
		switch {
		case s.Disabled:
			box, style = t.Subtle.Render("[-]"), t.Subtle.Render
		case o.on[s.ID]:
			box = t.Accent.Render("[x]")
		}
		chips := ""
		if s.Admin && !admin {
			chips += " " + t.Warning.Render("Administrator")
		}
		if s.Lock {
			chips += " " + t.Subtle.Render("Always")
		}
		lines = append(lines, components.Truncate(prefix+box+" "+style(s.Title)+chips, inner))
		lines = append(lines, "      "+t.Muted.Render(components.Truncate(s.Desc, max(inner-8, 10))))
		if focus {
			selEnd = len(lines)
		}
	}
	title := "Here's what will happen · administrator mode"
	if !admin {
		title = "Here's what will happen · in normal mode some steps are skipped"
	}
	return components.Box(t, title, strings.Join(windowLines(lines, selStart, max(selEnd, selStart+1), avail-2), "\n"), w, min(len(lines)+2, avail))
}

func runView(ctx Context, r *OptRun, w, avail int) string {
	t := ctx.Theme
	inner := max(w-4, 20)
	var lines []string
	for _, s := range r.Steps {
		dot, msg := t.Subtle.Render("○"), t.Subtle.Render(s.Msg)
		switch s.State {
		case "run":
			dot, msg = t.Accent.Render("●"), t.Accent.Render(s.Msg)
		case "done":
			dot, msg = t.Success.Render("✓"), t.Muted.Render(s.Msg)
		case "skip":
			dot, msg = t.Warning.Render("!"), t.Warning.Render(s.Msg)
		}
		lines = append(lines, components.Truncate(dot+" "+t.Body.Bold(true).Render(s.Title), inner), "  "+components.Truncate(msg, max(inner-2, 10)))
	}
	title := "Optimizing · " + GB(r.Freed) + " freed"
	if r.Done {
		title = "Done · " + GB(r.Freed) + " freed"
	}
	if r.Undoing {
		title = "Undoing changes…"
	}
	return components.Box(t, title, strings.Join(windowLines(lines, 0, 1, avail-2), "\n"), w, min(len(lines)+2, avail))
}

// OptimizePlan previews "Optimize everything".
func OptimizePlan(d DataView, steps []OptStep) core.ActionPlan {
	admin := d.Services != nil && d.Services.Admin
	var what []string
	destructive := false
	for _, s := range steps {
		line := s.Title + ". " + s.Desc
		if s.Admin && !admin {
			line = s.Title + ": skipped, it needs administrator rights. Start ATLAS as administrator to include it"
		}
		if s.ID == "clean" {
			destructive = true
			line += " Deleted files can't be recovered."
		}
		what = append(what, line)
	}
	return core.ActionPlan{
		Title:       "Optimize everything",
		WhatHappens: "ATLAS does these steps one after another, showing each one here. Changing services hands the terminal to the system's own tool.",
		Why:         "Junk files, apps that start with the computer and services you don't use slow it down.",
		WhatChanges: what,
		Safety:      "Only what was measured and listed here is touched. Steps that need administrator rights are skipped without them.",
		Reversible:  "Startup apps, services and the power mode can be put back with u afterwards. Deleted files can't be recovered.",
		Available:   true,
		Destructive: destructive,
	}
}

// UndoOptimizePlan previews undoing the last "Optimize everything".
func UndoOptimizePlan(r *OptRun) core.ActionPlan {
	var what []string
	for _, s := range r.Steps {
		if s.State != "done" {
			continue
		}
		switch s.ID {
		case "startup":
			what = append(what, "The startup apps it removed start with the computer again.")
		case "services":
			what = append(what, "The services start as they did before.")
		case "power":
			what = append(what, "The power mode when plugged in goes back to what it was.")
		}
	}
	if len(what) == 0 {
		what = []string{"Nothing that can be put back was changed."}
	}
	return core.ActionPlan{
		Title:       "Undo changes",
		WhatHappens: "ATLAS puts back what the last “Optimize everything” changed, one step at a time.",
		WhatChanges: what,
		Safety:      "Deleted files can't be recovered; the rest is put back as it was.",
		Reversible:  "Yes: run “Optimize everything” again.",
		Available:   true,
	}
}
