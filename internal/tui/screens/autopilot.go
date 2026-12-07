package screens

import (
	"fmt"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/routines"
	"github.com/deepakraj1207/atlas/internal/tui/components"
	"github.com/deepakraj1207/atlas/internal/tui/theme"
)

// Scheduled Tasks (StellarHub's Autopilot): routines made of triggers,
// conditions and actions. When a routine runs on its own, steps that only
// read run; steps that change the PC are prepared and wait here for you.

// Scheduled Tasks' tabs.
const (
	APRoutines = iota
	APCalendar
	APNotify
	APLog
)

var apTabs = []string{"Routines", "Calendar", "Notifications", "Log"}

// AutopilotTabNames are the tabs, in order.
func AutopilotTabNames() []string { return append([]string(nil), apTabs...) }

// Autopilot is one Scheduled Tasks tab.
type Autopilot struct {
	tab    int
	idx    int
	off    int
	ed     *routineEditor
	tmpl   *int // the template picker's selection, while it is open
	week   int  // calendar: weeks from this one
	nIdx   int
	lIdx   int
	lOpen  bool
	filter int
}

// NewAutopilot creates a tab.
func NewAutopilot(tab int) *Autopilot { return &Autopilot{tab: tab} }

// SelfScrolling: each tab fits itself to the height.
func (s *Autopilot) SelfScrolling() bool { return true }

// CapturesInput while the editor or the template picker is open.
func (s *Autopilot) CapturesInput() bool { return s.ed != nil || s.tmpl != nil }

// HandlesBack closes a log entry.
func (s *Autopilot) HandlesBack(Context) bool { return s.lOpen }

func (s *Autopilot) Init(Context) tea.Cmd { return nil }

var routineColors = []string{"#7aa2f7", "#e0af68", "#9ece6a", "#bb9af7", "#7dcfff", "#f7768e"}

func colorDot(c int) string {
	return lipgloss.NewStyle().Foreground(lipgloss.Color(routineColors[((c%len(routineColors))+len(routineColors))%len(routineColors)])).Render("●")
}

func stepMark(t theme.Theme, kind string) string {
	switch kind {
	case "ok":
		return t.Success.Render("✓")
	case "warn", "decide":
		return t.Warning.Render("!")
	case "bad":
		return t.Danger.Render("✗")
	}
	return t.Subtle.Render("–")
}

// ---- keys ---------------------------------------------------------------------

func (s *Autopilot) Update(msg tea.Msg, ctx Context) (Screen, tea.Cmd) {
	k, ok := msg.(tea.KeyMsg)
	if !ok {
		return s, nil
	}
	key := k.String()
	if s.ed != nil {
		return s, s.ed.key(k, ctx, s)
	}
	if s.tmpl != nil {
		return s, s.templateKey(key, ctx)
	}
	switch s.tab {
	case APRoutines:
		return s, s.routinesKey(key, ctx)
	case APCalendar:
		switch key {
		case "[":
			s.week--
		case "]":
			s.week++
		case "w":
			s.week = 0
		case "up", "k":
			s.off--
		case "down", "j":
			s.off++
		}
	case APNotify:
		return s, s.notifyKey(key, ctx)
	case APLog:
		return s, s.logKey(key, ctx)
	}
	return s, nil
}

// rows of the Routines tab: prepared runs first, then the routines.
func (s *Autopilot) rowCount(v AutopilotView) int { return len(v.Decisions) + len(v.Routines) }

func (s *Autopilot) routinesKey(k string, ctx Context) tea.Cmd {
	v := ctx.Data.Autopilot
	n := s.rowCount(v)
	moveIdx(&s.idx, k, n)
	s.idx = clampIdx(s.idx, n)
	var dec *core.Decision
	var r *core.Routine
	if s.idx < len(v.Decisions) {
		dec = &v.Decisions[s.idx]
	} else if i := s.idx - len(v.Decisions); i >= 0 && i < len(v.Routines) {
		r = &v.Routines[i]
	}
	save := func(rs []core.Routine, done string) tea.Cmd {
		return send(SaveRoutinesMsg{Routines: rs, Done: done})
	}
	switch k {
	case "s", "f5":
		return send(LoadAutopilotMsg{})
	case "n", "+":
		z := 0
		s.tmpl = &z
	case "b":
		return send(ShowActionPreviewMsg{Plan: RoutinesStartupPlan(!v.Status.Startup), Confirm: SetRoutinesStartupMsg{On: !v.Status.Startup}})
	}
	if dec != nil {
		switch k {
		case "enter", "r":
			return send(PreviewDecisionMsg{D: *dec})
		case "x", "delete":
			return send(DismissDecisionMsg{ID: dec.ID})
		}
		return nil
	}
	if r == nil {
		if k == "enter" {
			z := 0
			s.tmpl = &z
		}
		return nil
	}
	rs := append([]core.Routine(nil), v.Routines...)
	i := s.idx - len(v.Decisions)
	switch k {
	case "enter", "e":
		s.ed = newRoutineEditor(*r, false)
	case " ":
		rs[i].On = !rs[i].On
		return save(rs, map[bool]string{true: "“" + r.Name + "” is on.", false: "“" + r.Name + "” is off: it won’t run on its own."}[rs[i].On])
	case "r":
		if _, busy := v.Running[r.ID]; busy {
			return nil
		}
		return send(PreviewRunMsg{Routine: *r})
	case "d":
		c := *r
		c.ID = routines.NewID()
		c.Name = r.Name + " (copy)"
		c.On = false
		rs = append(rs[:i+1], append([]core.Routine{c}, rs[i+1:]...)...)
		s.idx++
		return save(rs, "Duplicated. The copy is off until you turn it on.")
	case "p":
		if rs[i].PausedUntil != "" {
			rs[i].PausedUntil = ""
			return save(rs, "“"+r.Name+"” isn’t paused any more.")
		}
		rs[i].PausedUntil = ctx.Now.AddDate(0, 0, 1).Format("2006-01-02")
		return save(rs, "“"+r.Name+"” is paused until the end of tomorrow.")
	case "x", "delete":
		rest := append(append([]core.Routine(nil), rs[:i]...), rs[i+1:]...)
		return send(ShowActionPreviewMsg{Plan: DeleteRoutinePlan(*r), Confirm: SaveRoutinesMsg{Routines: rest, Done: "“" + r.Name + "” was deleted."}})
	}
	return nil
}

func (s *Autopilot) templateKey(k string, ctx Context) tea.Cmd {
	n := len(routines.Templates) + 1
	moveIdx(s.tmpl, k, n)
	switch k {
	case "esc", "q":
		s.tmpl = nil
	case "enter":
		i := *s.tmpl
		s.tmpl = nil
		r := routines.New("")
		if i > 0 {
			r = routines.Templates[i-1].Make()
		}
		s.ed = newRoutineEditor(r, true)
	}
	return nil
}

// ---- Routines view --------------------------------------------------------------

func (s *Autopilot) subtitle(ctx Context) string {
	switch {
	case s.ed != nil:
		return "Editing a routine · s saves it, esc twice leaves without saving"
	case s.tmpl != nil:
		return "New routine"
	}
	switch s.tab {
	case APCalendar:
		return "When your timed routines run"
	case APNotify:
		return "When and how routines let you know"
	case APLog:
		return "What your routines did"
	}
	return "Routines that look after this PC on their own"
}

func (s *Autopilot) View(ctx Context) string {
	t := ctx.Theme
	w := ctx.Width()
	title := apTabs[s.tab]
	if s.ed != nil {
		title = "Edit routine"
	}
	head := pageHead(ctx, title, s.subtitle(ctx), w) + "\n\n"
	avail := max(ctx.Height()-strings.Count(head, "\n"), 3)
	v := ctx.Data.Autopilot
	switch {
	case !v.Available:
		return head + components.ErrorState{Title: "Scheduled tasks are unavailable", Summary: "ATLAS has no data folder to keep routines in."}.Render(t, w)
	case v.Err != "" && !v.Loaded:
		return head + components.ErrorState{Title: "Couldn’t read your routines", Details: v.Err, ShowDetails: true, Hint: "Press s to try again."}.Render(t, w)
	case !v.Loaded:
		return head + t.Muted.Render("Reading…")
	}
	if s.ed != nil {
		return head + s.ed.view(ctx, w, avail)
	}
	if s.tmpl != nil {
		return head + s.templateView(ctx, w, avail)
	}
	switch s.tab {
	case APCalendar:
		return head + scrollLines(t, s.calendarView(ctx, w), avail, &s.off)
	case APNotify:
		return head + s.notifyView(ctx, w, avail)
	case APLog:
		return head + s.logView(ctx, w, avail)
	}
	return head + s.routinesView(ctx, w, avail)
}

func engineLine(t theme.Theme, st core.AutopilotStatus) string {
	var a string
	switch st.Engine {
	case "here":
		a = t.Success.Render("● ") + "Routines run while ATLAS is open"
	case "background":
		a = t.Success.Render("● ") + "Routines run in the background"
	case "other":
		a = t.Success.Render("● ") + "Another open ATLAS runs your routines"
	default:
		a = t.Warning.Render("● ") + "Nothing is running your routines"
	}
	if st.Startup {
		a += t.Muted.Render(" · they start with the PC")
	} else {
		a += t.Muted.Render(" · they stop when ATLAS closes (b: start with the PC)")
	}
	return a
}

func (s *Autopilot) routinesView(ctx Context, w, avail int) string {
	t := ctx.Theme
	v := ctx.Data.Autopilot
	lines := []string{components.Truncate(engineLine(t, v.Status), w), ""}
	n := s.rowCount(v)
	s.idx = clampIdx(s.idx, n)
	selStart, selEnd := 0, 0
	if len(v.Decisions) > 0 {
		lines = append(lines, t.Warning.Bold(true).Render(components.Truncate(fmt.Sprintf("Waiting for you (%d)", len(v.Decisions)), w)))
		lines = append(lines, wrapStyled(t.Muted, "These routines ran on their own and prepared steps that change the PC. Nothing was changed: enter shows what they would do, r there runs them, x forgets them.", w)...)
		for i, d := range v.Decisions {
			sel := i == s.idx
			if sel {
				selStart = len(lines)
			}
			var steps []string
			for _, a := range d.Acts {
				steps = append(steps, routines.Say("a", a))
			}
			when := routines.RelDay(d.When, ctx.Now) + " " + d.When.Format("15:04")
			lines = append(lines, row(t, sel, w, d.Name, t.Muted.Render("prepared "+when)))
			lines = append(lines, "    "+t.Body.Render(components.Truncate(routinesCap(routines.Join(steps, "and")), w-4)))
			if sel {
				selEnd = len(lines)
			}
		}
		lines = append(lines, "")
	}
	if len(v.Routines) == 0 {
		lines = append(lines, t.Strong.Render("No routines yet"))
		lines = append(lines, wrapStyled(t.Muted, "A routine runs things for you: when something happens (a time, the PC going idle, an app opening…), if some conditions hold, it does what you chose. Press n to start from a ready-made one.", w)...)
		return strings.Join(windowLines(lines, 0, 0, avail), "\n")
	}
	lines = append(lines, t.Label.Render("YOUR ROUTINES"))
	for i, r := range v.Routines {
		j := len(v.Decisions) + i
		sel := j == s.idx
		if sel {
			selStart = len(lines)
		}
		state := t.Success.Render(routines.NextText(r, ctx.Now))
		probs := routines.Problems(r, v.Routines, v.Status.Unavailable, ctx.Now)
		switch {
		case !r.On:
			state = t.Subtle.Render("Off")
		case len(probs) > 0:
			state = t.Warning.Render("Incomplete")
		case r.PausedUntil != "":
			state = t.Warning.Render("Paused until " + routines.DateText(r.PausedUntil))
		}
		if p, ok := v.Running[r.ID]; ok {
			state = t.Accent.Render(p.Text)
		}
		lines = append(lines, row(t, sel, w, colorDot(r.Color)+" "+r.Name, state))
		if sel || ctx.Advanced() {
			for _, l := range wrapLines(routines.Summary(r), w-4) {
				lines = append(lines, "    "+t.Muted.Render(l))
			}
			for _, p := range probs {
				lines = append(lines, "    "+t.Warning.Render(components.Truncate("! "+p.Text, w-4)))
			}
			if last := lastRun(v.Log, r.ID); last != nil {
				lines = append(lines, "    "+t.Subtle.Render(components.Truncate("Last run "+routines.RelDay(last.When, ctx.Now)+" "+last.When.Format("15:04")+": "+strings.Join(last.Res, ", "), w-4)))
			}
		}
		if sel {
			selEnd = len(lines)
		}
	}
	return strings.Join(windowLines(lines, selStart, selEnd, avail), "\n")
}

func routinesCap(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func lastRun(log []core.RunEntry, rid string) *core.RunEntry {
	for i := range log {
		if log[i].RID == rid {
			return &log[i]
		}
	}
	return nil
}

// row is a selectable line: a name on the left and a state on the right.
func row(t theme.Theme, sel bool, w int, name, state string) string {
	prefix, st := "  ", t.Body.Render
	if sel {
		prefix, st = t.Accent.Render("› "), t.Accent.Bold(true).Render
	}
	left := prefix + st(components.Truncate(name, max(w/2, 10)))
	gap := w - lipgloss.Width(left) - lipgloss.Width(state)
	if gap < 2 {
		return components.Truncate(left+"  "+state, w)
	}
	return left + strings.Repeat(" ", gap) + state
}

func (s *Autopilot) templateView(ctx Context, w, avail int) string {
	t := ctx.Theme
	lines := []string{t.Strong.Render("Start a routine"), t.Muted.Render("Pick a ready-made one and adjust it, or start blank. Nothing is saved until you press s."), ""}
	selStart, selEnd := 0, 0
	for i := 0; i <= len(routines.Templates); i++ {
		name, ex := "Blank routine", "Choose everything yourself."
		if i > 0 {
			name, ex = routines.Templates[i-1].Name, routines.Templates[i-1].Explain
		}
		sel := i == *s.tmpl
		if sel {
			selStart = len(lines)
		}
		lines = append(lines, row(t, sel, w, name, ""))
		lines = append(lines, "    "+t.Muted.Render(components.Truncate(ex, w-4)))
		if sel {
			selEnd = len(lines)
		}
	}
	return strings.Join(windowLines(lines, selStart, selEnd, avail), "\n")
}

// ---- Calendar ---------------------------------------------------------------------

func (s *Autopilot) calendarView(ctx Context, w int) []string {
	t := ctx.Theme
	v := ctx.Data.Autopilot
	now := ctx.Now
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	monday := today.AddDate(0, 0, -((int(today.Weekday())+6)%7)+7*s.week)
	end := monday.AddDate(0, 0, 7)
	lines := []string{t.Strong.Render(fmt.Sprintf("Week of %s", monday.Format("January 2"))) + t.Muted.Render("  [ ] change week · w this week"), ""}
	type ev struct {
		at   time.Time
		r    core.Routine
		what string
	}
	byDay := map[int][]ev{}
	var untimed []core.Routine
	for _, r := range v.Routines {
		timed := false
		for _, x := range r.Triggers {
			if d, ok := routines.Find("t", x.K); ok && d.Sched {
				timed = true
			}
		}
		if !timed {
			if r.On && len(r.Triggers) > 0 {
				untimed = append(untimed, r)
			}
			continue
		}
		for _, o := range routines.Occurrences(r, monday, end) {
			d := int(o.At.Sub(monday).Hours() / 24)
			byDay[d] = append(byDay[d], ev{o.At, r, routines.Say("t", o.Item)})
		}
	}
	for d := 0; d < 7; d++ {
		day := monday.AddDate(0, 0, d)
		label := day.Format("Monday, January 2")
		st := t.Heading
		if day.Equal(today) {
			label += " · today"
			st = t.Accent.Bold(true)
		}
		lines = append(lines, st.Render(label))
		evs := byDay[d]
		sort.Slice(evs, func(i, j int) bool { return evs[i].at.Before(evs[j].at) })
		if len(evs) == 0 {
			lines = append(lines, "  "+t.Subtle.Render("nothing scheduled"))
		}
		for _, e := range evs {
			mark := ""
			if e.at.Before(now) {
				mark = t.Subtle.Render(" (past)")
			}
			lines = append(lines, components.Truncate("  "+t.Strong.Render(e.at.Format("15:04"))+"  "+colorDot(e.r.Color)+" "+t.Body.Render(e.r.Name)+mark, w))
		}
	}
	lines = append(lines, "", t.Heading.Render("No fixed time"))
	if len(untimed) == 0 {
		lines = append(lines, "  "+t.Subtle.Render("Routines started by something that happens (an app, the charger, the PC going idle…) show here."))
	}
	for _, r := range untimed {
		lines = append(lines, components.Truncate("  "+colorDot(r.Color)+" "+t.Body.Render(r.Name)+t.Muted.Render(" — "+routines.Say("t", r.Triggers[0])), w))
	}
	return lines
}

// ---- Notifications --------------------------------------------------------------------

var notifyWhen = [][2]string{{"always", "Always"}, {"decide", "Only when there’s something to decide"}, {"errors", "Only if something fails"}, {"never", "Never"}}

func whenLabel(v string) string {
	for _, o := range notifyWhen {
		if o[0] == v {
			return o[1]
		}
	}
	return v
}

func apOnOff(b bool) string { return map[bool]string{true: "On", false: "Off"}[b] }

type nRow struct{ label, value, help string }

func (s *Autopilot) notifyRows(ctx Context) []nRow {
	n := ctx.Data.Autopilot.Notify
	st := ctx.Data.Autopilot.Status
	start := "Off: routines run only while ATLAS is open"
	if st.Startup {
		start = "On: routines run in the background from when you sign in"
	}
	return []nRow{
		{"Start with the PC", start, "ATLAS’s background process runs your routines when ATLAS is closed. It has no window."},
		{"Show notifications", apOnOff(n.Toast), "A system notification when a routine has something to tell you."},
		{"Play a sound", apOnOff(n.Sound), ""},
		{"Notify me", whenLabel(n.When), "Each routine can choose its own; this is the default."},
		{"Quiet hours", apOnOff(n.Quiet), "No notifications at night. Routines still run."},
		{"Quiet from", n.QFrom, ""},
		{"Quiet until", n.QTo, ""},
		{"Not while in full screen", apOnOff(n.NoGame), "Wait while a game, video or presentation is in full screen; routines due then run afterwards."},
		{"Not in battery saver", apOnOff(n.BatterySaver), "Only failures and things to decide notify you while the battery saver is on."},
		{"Weekly report", apOnOff(n.Weekly), "Once a week, a short summary of what ATLAS did and how your PC’s health is trending. The same switch as Settings › General."},
		{"Report day", dayName(n.WeeklyDay), "From 18:00, when you are at the PC."},
	}
}

func dayName(d int) string {
	return time.Weekday((d + 1) % 7).String()
}

func shiftTime(hm string, mins int) string {
	var h, m int
	fmt.Sscanf(hm, "%d:%d", &h, &m)
	tot := ((h*60+m+mins)%1440 + 1440) % 1440
	return fmt.Sprintf("%02d:%02d", tot/60, tot%60)
}

func (s *Autopilot) notifyKey(k string, ctx Context) tea.Cmd {
	v := ctx.Data.Autopilot
	rows := s.notifyRows(ctx)
	moveIdx(&s.nIdx, k, len(rows))
	dir := 0
	switch k {
	case "right", "l", "enter", " ":
		dir = 1
	case "left", "h":
		dir = -1
	case "s", "f5":
		return send(LoadAutopilotMsg{})
	}
	if dir == 0 {
		return nil
	}
	n := v.Notify
	switch s.nIdx {
	case 0:
		if k == "left" || k == "right" || k == "h" || k == "l" {
			return nil // a change outside ATLAS: only Enter, after a preview
		}
		return send(ShowActionPreviewMsg{Plan: RoutinesStartupPlan(!v.Status.Startup), Confirm: SetRoutinesStartupMsg{On: !v.Status.Startup}})
	case 1:
		n.Toast = !n.Toast
	case 2:
		n.Sound = !n.Sound
	case 3:
		i := 0
		for j, o := range notifyWhen {
			if o[0] == n.When {
				i = j
			}
		}
		n.When = notifyWhen[(i+dir+len(notifyWhen))%len(notifyWhen)][0]
	case 4:
		n.Quiet = !n.Quiet
	case 5:
		n.QFrom = shiftTime(n.QFrom, 30*dir)
	case 6:
		n.QTo = shiftTime(n.QTo, 30*dir)
	case 7:
		n.NoGame = !n.NoGame
	case 8:
		n.BatterySaver = !n.BatterySaver
	case 9:
		n.Weekly = !n.Weekly
	case 10:
		n.WeeklyDay = (n.WeeklyDay + dir + 7) % 7
	}
	return send(SaveRoutineNotifyMsg{N: n})
}

func (s *Autopilot) notifyView(ctx Context, w, avail int) string {
	t := ctx.Theme
	rows := s.notifyRows(ctx)
	s.nIdx = clampIdx(s.nIdx, len(rows))
	lines := []string{components.Truncate(engineLine(t, ctx.Data.Autopilot.Status), w), ""}
	if e := ctx.Data.Autopilot.Status.StartupErr; e != "" {
		lines = append(lines, wrapStyled(t.Warning, "Couldn’t tell whether routines start with the PC: "+e, w)...)
	}
	selStart, selEnd := 0, 0
	for i, r := range rows {
		sel := i == s.nIdx
		if sel {
			selStart = len(lines)
		}
		lines = append(lines, row(t, sel, w, r.label, t.Strong.Render(r.value)))
		if sel && r.help != "" {
			for _, l := range wrapLines(r.help, w-4) {
				lines = append(lines, "    "+t.Muted.Render(l))
			}
		}
		if sel {
			selEnd = len(lines)
		}
	}
	return strings.Join(windowLines(lines, selStart, selEnd, avail), "\n")
}

// ---- Log ----------------------------------------------------------------------------------

var logFilters = []string{"All", "Done", "With warnings", "Failed", "Skipped"}

func (s *Autopilot) entries(v AutopilotView) []core.RunEntry {
	want := map[int]string{1: "ok", 2: "warn", 3: "bad", 4: "skip"}[s.filter]
	var out []core.RunEntry
	for _, e := range v.Log {
		if want == "" || e.St == want {
			out = append(out, e)
		}
	}
	return out
}

func (s *Autopilot) logKey(k string, ctx Context) tea.Cmd {
	v := ctx.Data.Autopilot
	es := s.entries(v)
	if s.lOpen {
		switch k {
		case "esc", "enter", "q":
			s.lOpen = false
		case "up", "k":
			s.off--
		case "down", "j":
			s.off++
		}
		return nil
	}
	moveIdx(&s.lIdx, k, len(es))
	switch k {
	case "enter":
		if len(es) > 0 {
			s.lOpen, s.off = true, 0
		}
	case "f":
		s.filter = (s.filter + 1) % len(logFilters)
		s.lIdx = 0
	case "s", "f5":
		return send(LoadAutopilotMsg{})
	case "c":
		if len(v.Log) > 0 {
			return send(ShowActionPreviewMsg{Plan: ClearRoutineLogPlan(len(v.Log)), Confirm: ClearRoutineLogMsg{}})
		}
	}
	return nil
}

func (s *Autopilot) logView(ctx Context, w, avail int) string {
	t := ctx.Theme
	v := ctx.Data.Autopilot
	es := s.entries(v)
	s.lIdx = clampIdx(s.lIdx, len(es))
	if s.lOpen && len(es) > 0 {
		e := es[s.lIdx]
		lines := []string{colorDot(e.Color) + " " + t.Strong.Render(e.Name) + "  " + stepMark(t, e.St),
			t.Muted.Render(e.When.Format("Monday, January 2 at 15:04") + map[bool]string{true: " · you ran it", false: " · it ran on its own"}[e.Manual] + fmt.Sprintf(" · %d s", e.Secs)), ""}
		for _, st := range e.Steps {
			for i, l := range wrapLines(st.Text, w-4) {
				m := "  "
				if i == 0 {
					m = stepMark(t, st.Kind) + " "
				}
				lines = append(lines, "  "+m+t.Body.Render(l))
			}
		}
		lines = append(lines, "", t.Muted.Render("Result: "+strings.Join(e.Res, ", ")))
		return scrollLines(t, lines, avail, &s.off)
	}
	weekAgo := ctx.Now.AddDate(0, 0, -7)
	runs, bad := 0, 0
	var gb float64
	upd := 0
	count := map[string]int{}
	for _, e := range v.Log {
		if e.When.Before(weekAgo) || e.St == "skip" {
			continue
		}
		runs++
		gb += e.GB
		upd += e.Upd
		if e.St == "bad" {
			bad++
		}
		count[e.Name]++
	}
	lines := []string{
		t.Muted.Render("This week: ") + t.Strong.Render(fmt.Sprintf("%d runs", runs)) + t.Muted.Render(fmt.Sprintf(" · %.1f GB freed · %d updated · %d failed", gb, upd, bad)),
	}
	if len(count) > 0 {
		var names []string
		for n := range count {
			names = append(names, n)
		}
		sort.Slice(names, func(i, j int) bool {
			return count[names[i]] > count[names[j]] || (count[names[i]] == count[names[j]] && names[i] < names[j])
		})
		var parts []string
		for _, n := range names[:min(len(names), 4)] {
			parts = append(parts, fmt.Sprintf("%s %d", n, count[n]))
		}
		lines = append(lines, t.Subtle.Render(components.Truncate("Most active: "+strings.Join(parts, " · "), w)))
	}
	lines = append(lines, t.Muted.Render("Showing: ")+t.Accent.Render(logFilters[s.filter])+t.Subtle.Render("  (f changes)"), "")
	if len(es) == 0 {
		lines = append(lines, t.Subtle.Render("Nothing here yet. Runs show up as soon as a routine runs."))
		return strings.Join(lines, "\n")
	}
	selStart, selEnd := 0, 0
	lastDay := ""
	for i, e := range es {
		day := routinesCap(routines.RelDay(e.When, ctx.Now))
		if day != lastDay {
			lastDay = day
			lines = append(lines, t.Heading.Render(day))
		}
		sel := i == s.lIdx
		if sel {
			selStart = len(lines)
		}
		name := stepMark(t, e.St) + " " + e.When.Format("15:04") + "  " + colorDot(e.Color) + " " + e.Name
		lines = append(lines, row(t, sel, w, name, t.Muted.Render(components.Truncate(strings.Join(e.Res, ", "), max(w/2-4, 10)))))
		if sel {
			selEnd = len(lines)
		}
	}
	return strings.Join(windowLines(lines, selStart, selEnd, avail), "\n")
}

// ---- hints ------------------------------------------------------------------------------

func (s *Autopilot) Hints(ctx Context) []components.KeyHint {
	h := func(k, d string) components.KeyHint { return components.KeyHint{Key: k, Desc: d} }
	if s.ed != nil {
		return s.ed.hints()
	}
	if s.tmpl != nil {
		return []components.KeyHint{h("↑/↓", "choose"), h("enter", "start"), h("esc", "cancel")}
	}
	switch s.tab {
	case APCalendar:
		return []components.KeyHint{h("[ ]", "week"), h("w", "this week"), h("↑/↓", "scroll")}
	case APNotify:
		return []components.KeyHint{h("↑/↓", "choose"), h("←/→ enter", "change")}
	case APLog:
		if s.lOpen {
			return []components.KeyHint{h("esc", "back"), h("↑/↓", "scroll")}
		}
		return []components.KeyHint{h("↑/↓", "choose"), h("enter", "details"), h("f", "filter"), h("c", "clear…")}
	}
	v := ctx.Data.Autopilot
	if s.idx < len(v.Decisions) {
		return []components.KeyHint{h("enter", "review…"), h("x", "forget"), h("n", "new")}
	}
	return []components.KeyHint{h("↑/↓", "choose"), h("enter", "edit"), h("space", "on/off"), h("r", "run now…"), h("n", "new"),
		h("d", "duplicate"), h("p", "pause"), h("x", "delete…"), h("b", "start with PC…")}
}

// ---- plans --------------------------------------------------------------------------------

// RunRoutinePlan is the preview before a routine runs now: its conditions
// as they are right now, and what each step does.
func RunRoutinePlan(r core.Routine, chk core.CheckResult, prepared bool) core.ActionPlan {
	p := core.ActionPlan{Title: "Run “" + r.Name + "” now", Available: true,
		WhatHappens: "ATLAS runs every step below, in order, and records the run in the log.",
		Why:         routines.Summary(r),
		Safety:      "Steps marked “needs administrator” are skipped unless ATLAS runs as administrator. A step that fails is handled as the routine says.",
		Reversible:  "Files go to the " + core.RecycleBinName() + " where the step allows it; a restore point step lets you go back. Other changes are undone by hand."}
	if prepared {
		p.Title = "Run what “" + r.Name + "” prepared"
		p.WhatHappens = "The routine ran on its own and left these steps for you. ATLAS runs them now, in order."
	}
	for _, a := range chk.Acts {
		line := routinesCap(a.Text)
		if a.Changes {
			p.WhatChanges = append(p.WhatChanges, line)
			p.Destructive = true // a routine can clean, delete or restart: only r confirms it
		} else {
			p.Technical = append(p.Technical, "Only reads: "+line)
		}
	}
	if len(chk.Conds) > 0 && !prepared {
		state := "Its conditions hold right now"
		if !chk.CondsOK {
			state = "Its conditions don’t hold right now (it would wait if it ran on its own), but you asked, so it runs anyway"
		}
		var cs []string
		for _, c := range chk.Conds {
			cs = append(cs, map[bool]string{true: "✓ ", false: "✗ "}[c.OK]+c.Text)
		}
		p.Why += "\n" + state + ": " + strings.Join(cs, "; ") + "."
	}
	if len(p.WhatChanges) == 0 {
		p.Safety = "Safe. Every step only reads."
		p.Reversible = "There is nothing to undo."
	}
	return p
}

// DeleteRoutinePlan is the preview before a routine is deleted.
func DeleteRoutinePlan(r core.Routine) core.ActionPlan {
	return core.ActionPlan{Title: "Delete “" + r.Name + "”", Available: true, Destructive: true,
		WhatHappens: "The routine is deleted and won’t run again. Its past runs stay in the log.",
		WhatChanges: []string{"Deletes the routine “" + r.Name + "” from ATLAS"},
		Safety:      "Only ATLAS’s own list of routines changes. Nothing on the PC is touched.",
		Reversible:  "It can’t be brought back; you can make it again from a template."}
}

// ClearRoutineLogPlan is the preview before the log is emptied.
func ClearRoutineLogPlan(n int) core.ActionPlan {
	return core.ActionPlan{Title: "Clear the log", Available: true, Destructive: true,
		WhatHappens: fmt.Sprintf("The %d runs in the log are forgotten.", n),
		WhatChanges: []string{"Empties Scheduled Tasks’ log"},
		Safety:      "Only ATLAS’s own log changes. Activity History keeps its record.",
		Reversible:  "It can’t be undone."}
}

// RoutinesStartupPlan is the preview before the background process is set to
// start with the PC, or no longer.
func RoutinesStartupPlan(on bool) core.ActionPlan {
	if !on {
		return core.ActionPlan{Title: "Stop starting routines with the PC", Available: true,
			WhatHappens: "ATLAS’s background process no longer starts when you sign in. Routines then run only while ATLAS is open.",
			WhatChanges: []string{startupWhere() + " is removed"},
			Safety:      "Your routines are kept.", Reversible: "Turn it on again here at any time."}
	}
	return core.ActionPlan{Title: "Start routines with the PC", Available: true,
		WhatHappens: "ATLAS’s background process starts when you sign in, with no window, and runs your routines while ATLAS is closed. It starts now too.",
		Why:         "Routines can then run at their time even when ATLAS isn’t open.",
		WhatChanges: []string{startupWhere() + " is created to run “atlas -autopilot” when you sign in"},
		Safety:      "It runs as you, without administrator rights. Steps that change the PC still wait for you in ATLAS.",
		Reversible:  "Turn it off here; the task is removed."}
}

func startupWhere() string {
	if routines.System == "Windows" {
		return "A Task Scheduler task (ATLAS › routines)"
	}
	return "A systemd user service (atlas-routines)"
}
