package screens

import (
	"fmt"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/components"
	"github.com/deepakraj1207/atlas/internal/updater"
)

// ---- Schedule ---------------------------------------------------------------------

// UpdScheduleTab is the Schedule tab (StellarHub's renderSchedule): when the
// pending updates are prepared on their own, what is included, the
// conditions and the apps never touched.
type UpdScheduleTab struct {
	idx    int
	adding bool
	addIdx int
	// arrows: the focused row is changed with ←/→.
	arrows bool
}

// NewUpdSchedule creates the tab.
func NewUpdSchedule() *UpdScheduleTab { return &UpdScheduleTab{} }

// SelfScrolling: the tab fits itself to the height.
func (s *UpdScheduleTab) SelfScrolling() bool { return true }

// CapturesInput while the app picker is open.
func (s *UpdScheduleTab) CapturesInput() bool { return s.adding }

// CapturesArrows while a value ←/→ changes is focused.
func (s *UpdScheduleTab) CapturesArrows() bool { return s.arrows }

// HandlesBack while the app picker is open.
func (s *UpdScheduleTab) HandlesBack(Context) bool { return s.adding }

var schedFreqs = [][2]string{{"day", "Every day"}, {"week", "Every week"}, {"month", "Every month"}}

var schedInc = []struct{ key, label, sub string }{
	{"apps", "Apps", "The ones winget knows."},
	{"windows", "Windows", "Quality and security. Never the optional ones."},
	{"store", "Store", ""},
	{"runtimes", "Components", ".NET, Visual C++ and Java. Never the BIOS."},
	{"dev", "Development", "Node, Git and packages."},
}

var schedConds = []struct{ key, label string }{
	{"plugged", "Only when the charger is plugged in"},
	{"noGame", "Never while you're gaming or in full screen"},
	{"restore", "Create a restore point first"},
	{"idleReboot", "Restart only if you're not using the PC"},
}

// schedRow is a row the cursor stops on.
type schedRow struct{ kind, key string }

// schedIncShown are the groups this PC has: Windows and the Store only
// on Windows.
func schedIncShown(d UpdaterView) []struct{ key, label, sub string } {
	var out []struct{ key, label, sub string }
	for _, x := range schedInc {
		if d.Status.Windows || (x.key != "windows" && x.key != "store") {
			out = append(out, x)
		}
	}
	return out
}

func (s *UpdScheduleTab) rows(d UpdaterView, sc core.UpdSchedule) []schedRow {
	r := []schedRow{{"on", ""}, {"freq", ""}}
	if sc.Freq == "week" {
		r = append(r, schedRow{"day", ""})
	}
	r = append(r, schedRow{"from", ""}, schedRow{"to", ""})
	for _, x := range schedIncShown(d) {
		r = append(r, schedRow{"inc", x.key})
	}
	for _, x := range schedConds {
		r = append(r, schedRow{"cond", x.key})
	}
	for _, n := range sc.Exclude {
		r = append(r, schedRow{"excl", n})
	}
	return append(r, schedRow{"add", ""})
}

// CopySchedule copies a schedule, its maps and lists included.
func CopySchedule(sc core.UpdSchedule) core.UpdSchedule {
	out := sc
	out.Inc = map[string]bool{}
	for k, v := range sc.Inc {
		out.Inc[k] = v
	}
	out.Exclude = append([]string{}, sc.Exclude...)
	return out
}

func condPtr(sc *core.UpdSchedule, key string) *bool {
	switch key {
	case "plugged":
		return &sc.Plugged
	case "noGame":
		return &sc.NoGame
	case "restore":
		return &sc.Restore
	}
	return &sc.IdleReboot
}

// addable are the apps that can be excluded: updates found and apps
// outside winget, without those already excluded.
func addable(d UpdaterView, sc core.UpdSchedule) []string {
	seen := map[string]bool{}
	for _, n := range sc.Exclude {
		seen[n] = true
	}
	var out []string
	add := func(n string) {
		if n != "" && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	for _, it := range d.Items {
		if it.Cat == "apps" || it.Cat == "store" || it.Cat == "dev" {
			add(it.Name)
		}
	}
	if d.Apps != nil {
		for _, u := range d.Apps.Unknown {
			add(u.Name)
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i]) < strings.ToLower(out[j]) })
	return out
}

// AutoUpdatePlan previews turning on automatic updates.
func AutoUpdatePlan(d UpdaterView, sc core.UpdSchedule, now time.Time) core.ActionPlan {
	var inc []string
	for _, x := range schedIncShown(d) {
		if sc.Inc[x.key] {
			inc = append(inc, UpdCatInfo[x.key].Lower)
		}
	}
	changes := []string{"A routine named “" + ScheduleRoutineName + "” is added to Scheduled Tasks.",
		"Next run: " + NextRun(sc, now).Format("Monday, January 2") + fmt.Sprintf(" between %02d:00 and %02d:00.", sc.From, sc.To)}
	if len(inc) > 0 {
		changes = append(changes, "Includes "+joinAnd(inc)+".")
	}
	return core.ActionPlan{Title: "Update automatically",
		WhatHappens: "At that time ATLAS checks for updates and gets what is pending ready. As with every scheduled task, nothing installs until you confirm it in ATLAS.",
		Why:         "So you don't have to remember to update.",
		WhatChanges: changes, Safety: "Only ATLAS's own settings change now.",
		Reversible: "Yes: turn it off here, or in Scheduled Tasks.", Available: true}
}

// ScheduleRoutineName is the routine the Schedule tab keeps in Scheduled
// Tasks.
const ScheduleRoutineName = "Update automatically"

// Update handles keys.
func (s *UpdScheduleTab) Update(msg tea.Msg, ctx Context) (Screen, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return s, nil
	}
	d := ctx.Data.Updater
	k := key.String()
	sc := CopySchedule(d.Schedule)
	save := func() tea.Cmd { return send(UpdScheduleMsg{S: sc}) }
	if s.adding {
		opts := addable(d, sc)
		moveIdx(&s.addIdx, k, len(opts))
		switch k {
		case "esc":
			s.adding = false
		case "enter":
			s.adding = false
			if len(opts) > 0 {
				sc.Exclude = append(sc.Exclude, opts[clampIdx(s.addIdx, len(opts))])
				return s, save()
			}
		}
		return s, nil
	}
	rows := s.rows(d, sc)
	moveIdx(&s.idx, k, len(rows))
	s.idx = clampIdx(s.idx, len(rows))
	r := rows[s.idx]
	step := 0
	switch k {
	case "left":
		step = -1
	case "right":
		step = 1
	}
	defer func() {
		rs := s.rows(d, CopySchedule(ctx.Data.Updater.Schedule))
		k := rs[clampIdx(s.idx, len(rs))].kind
		s.arrows = k == "freq" || k == "day" || k == "from" || k == "to"
	}()
	toggle := k == " " || k == "enter"
	switch r.kind {
	case "on":
		if toggle {
			if sc.On {
				sc.On = false
				return s, save()
			}
			sc.On = true
			return s, send(ShowActionPreviewMsg{Plan: AutoUpdatePlan(d, sc, time.Now()), Confirm: UpdScheduleMsg{S: sc}})
		}
	case "freq":
		if step != 0 || toggle {
			if step == 0 {
				step = 1
			}
			i := 0
			for j, f := range schedFreqs {
				if f[0] == sc.Freq {
					i = j
				}
			}
			sc.Freq = schedFreqs[(i+step+len(schedFreqs))%len(schedFreqs)][0]
			return s, save()
		}
	case "day":
		if step != 0 || toggle {
			if step == 0 {
				step = 1
			}
			sc.Day = (sc.Day + step + 7) % 7
			return s, save()
		}
	case "from":
		if step != 0 {
			v := min(max(sc.From+step, 0), 23)
			if v >= sc.To {
				sc.To = min(24, v+1)
			}
			sc.From = v
			return s, save()
		}
	case "to":
		if step != 0 {
			v := min(max(sc.To+step, 1), 24)
			if v <= sc.From {
				sc.From = max(0, v-1)
			}
			sc.To = v
			return s, save()
		}
	case "inc":
		if toggle {
			sc.Inc[r.key] = !sc.Inc[r.key]
			return s, save()
		}
	case "cond":
		if toggle {
			p := condPtr(&sc, r.key)
			*p = !*p
			return s, save()
		}
	case "excl":
		if toggle || k == "x" || k == "delete" || k == "backspace" {
			var out []string
			for _, n := range sc.Exclude {
				if n != r.key {
					out = append(out, n)
				}
			}
			sc.Exclude = out
			return s, save()
		}
	case "add":
		if toggle {
			if len(addable(d, sc)) == 0 {
				return s, status("Check for updates first.")
			}
			s.adding, s.addIdx = true, 0
		}
	}
	return s, nil
}

// Hints lists the keys.
func (s *UpdScheduleTab) Hints(ctx Context) []components.KeyHint {
	if s.adding {
		return updHint("↑/↓", "choose", "enter", "never touch it", "esc", "cancel")
	}
	d := ctx.Data.Updater
	rows := s.rows(d, d.Schedule)
	switch rows[clampIdx(s.idx, len(rows))].kind {
	case "freq", "day", "from", "to":
		return updHint("↑/↓", "choose", "←/→", "change")
	case "excl":
		return updHint("↑/↓", "choose", "x", "remove")
	case "add":
		return updHint("↑/↓", "choose", "enter", "add an app")
	}
	return updHint("↑/↓", "choose", "space", "turn on/off")
}

func hh2(h int) string { return fmt.Sprintf("%02d:00", h) }

// View renders the tab.
func (s *UpdScheduleTab) View(ctx Context) string {
	return headed(ctx, "Program Updater", "Programs, Windows, Store and components up to date, in a single queue.", s.body)
}

func (s *UpdScheduleTab) body(ctx Context) string {
	t := ctx.Theme
	d := ctx.Data.Updater
	w := ctx.Width()
	sc := d.Schedule
	if sc.Inc == nil {
		sc = core.DefaultUpdSchedule()
	}
	rows := s.rows(d, sc)
	s.idx = clampIdx(s.idx, len(rows))
	var lines []string
	selStart, selEnd, ri := 0, 0, 0
	dim := !sc.On
	row := func(left, right string) {
		cur := ri == s.idx
		if cur {
			selStart = len(lines)
		}
		prefix, st := "  ", t.Body.Render
		switch {
		case cur:
			prefix, st = t.Accent.Render("› "), t.Accent.Bold(true).Render
		case dim && ri > 0:
			st = t.Muted.Render
		}
		lw := max(w/2, 24)
		lines = append(lines, prefix+components.PadRight(st(components.Truncate(left, lw-2)), lw)+right)
		if cur {
			selEnd = len(lines)
		}
		ri++
	}
	sw := func(on bool) string {
		if on {
			return t.Success.Render("● On")
		}
		return t.Muted.Render("○ Off")
	}
	seg := func(opts []string, cur int) string {
		var p []string
		for i, o := range opts {
			if i == cur {
				p = append(p, t.Accent.Bold(true).Render(o))
			} else {
				p = append(p, t.Muted.Render(o))
			}
		}
		return strings.Join(p, t.Subtle.Render(" · "))
	}

	row("Update automatically", sw(sc.On))
	lines = append(lines, "    "+t.Subtle.Render(components.Truncate("A scheduled task gets what's pending ready so you don't have to remember.", w-6)))

	lines = append(lines, "", t.Strong.Render("When"))
	fi := 0
	var fl []string
	for i, f := range schedFreqs {
		fl = append(fl, f[1])
		if f[0] == sc.Freq {
			fi = i
		}
	}
	row("Frequency", seg(fl, fi))
	if sc.Freq == "week" {
		var dl []string
		for _, x := range UpdDays {
			dl = append(dl, x[:2])
		}
		row("Day", seg(dl, sc.Day)+"  "+t.Muted.Render(UpdDays[sc.Day]))
	}
	row("From", t.Strong.Render(hh2(sc.From)))
	row("To", t.Strong.Render(hh2(sc.To)))
	lines = append(lines, "    "+t.Subtle.Render(timeBand(sc.From, sc.To, min(48, w-8))))

	lines = append(lines, "", t.Strong.Render("What gets updated"))
	for _, x := range schedIncShown(d) {
		label := x.label
		if x.sub != "" {
			label += "  " + x.sub
		}
		row(label, sw(sc.Inc[x.key]))
	}

	lines = append(lines, "", t.Strong.Render("Conditions"))
	for _, x := range schedConds {
		row(x.label, sw(*condPtr(&sc, x.key)))
	}

	lines = append(lines, "", t.Strong.Render("Never touch"))
	if len(sc.Exclude) == 0 {
		lines = append(lines, t.Muted.Render("  You aren't excluding any app."))
	}
	for _, n := range sc.Exclude {
		row(updater.DisplayName(n), t.Subtle.Render("x removes"))
	}
	row("+ Add an app", "")
	if s.adding {
		opts := addable(d, sc)
		s.addIdx = clampIdx(s.addIdx, len(opts))
		for i, n := range opts {
			p := "      "
			st := t.Body.Render
			if i == s.addIdx {
				p, st = "    "+t.Accent.Render("› "), t.Accent.Bold(true).Render
				selStart, selEnd = len(lines), len(lines)+1
			}
			lines = append(lines, p+st(components.Truncate(updater.DisplayName(n), w-8)))
		}
	}

	// Next automatic update
	lines = append(lines, "", t.Strong.Render("Next automatic update"))
	now := time.Now()
	if sc.On {
		var inc []string
		for _, x := range schedIncShown(d) {
			if sc.Inc[x.key] {
				inc = append(inc, UpdCatInfo[x.key].Lower)
			}
		}
		lines = append(lines, "  "+t.Strong.Render(NextRun(sc, now).Format("Monday, January 2"))+"  "+t.Muted.Render("between "+hh2(sc.From)+" and "+hh2(sc.To)))
		txt := "You haven't picked anything to update."
		if len(inc) > 0 {
			txt = "Includes " + joinAnd(inc) + "."
		}
		if sc.Plugged {
			txt += " Only when plugged in."
		}
		lines = append(lines, indented(t.Muted, txt, w)...)
	} else {
		lines = append(lines, "  "+t.Strong.Render("Off"))
		lines = append(lines, indented(t.Muted, "You start updates yourself from the Overview. Turn it on above so a scheduled task does it for you.", w)...)
	}
	lines = append(lines, "  "+weekStrip(ctx, sc, now))
	lines = append(lines, indented(t.Subtle, "If the PC is off at that time, it runs the next time you turn it on within the window.", w)...)

	lines = append(lines, "", t.Strong.Render("Latest automatic runs"))
	if len(d.AutoRuns) == 0 {
		lines = append(lines, t.Muted.Render("  None yet. They'll show up here when a scheduled task runs them."))
	}
	for i, r := range d.AutoRuns {
		if i == 8 {
			break
		}
		icon := t.Success.Render("✓")
		switch r.St {
		case "warn":
			icon = t.Warning.Render("!")
		case "bad":
			icon = t.Danger.Render("✗")
		}
		sub := r.When.Format("Mon Jan 2, 15:04")
		if r.Upd > 0 {
			sub += ", " + plural(r.Upd, "1 update", fmt.Sprintf("%d updates", r.Upd))
		}
		lines = append(lines, "  "+icon+" "+components.Truncate(r.Name, w/2)+"  "+t.Muted.Render(sub))
	}
	avail := max(ctx.Height(), 4)
	return strings.Join(windowLines(lines, selStart, selEnd, avail), "\n")
}

// indented wraps text two spaces in, every line.
func indented(st lipgloss.Style, text string, w int) []string {
	out := wrapStyled(st, text, max(w-2, 10))
	for i := range out {
		out[i] = "  " + out[i]
	}
	return out
}

// timeBand is the 24-hour bar with the window marked.
func timeBand(from, to, w int) string {
	if w < 24 {
		w = 24
	}
	var b strings.Builder
	for i := 0; i < w; i++ {
		h := float64(i) * 24 / float64(w)
		if h >= float64(from) && h < float64(to) {
			b.WriteString("█")
		} else {
			b.WriteString("·")
		}
	}
	return "00 h " + b.String() + " 24 h"
}

// weekStrip marks the days the schedule runs and the next one.
func weekStrip(ctx Context, sc core.UpdSchedule, now time.Time) string {
	t := ctx.Theme
	on := map[int]bool{}
	switch sc.Freq {
	case "day":
		for i := 0; i < 7; i++ {
			on[i] = true
		}
	case "week":
		on[sc.Day] = true
	}
	next := (int(NextRun(sc, now).Weekday()) + 6) % 7
	var p []string
	for i, d := range UpdDays {
		x := d[:2]
		switch {
		case sc.On && i == next:
			p = append(p, t.Accent.Bold(true).Render("["+x+"]"))
		case sc.On && on[i]:
			p = append(p, t.Accent.Render(" "+x+" "))
		default:
			p = append(p, t.Subtle.Render(" "+x+" "))
		}
	}
	return strings.Join(p, "")
}
