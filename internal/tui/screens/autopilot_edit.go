package screens

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/routines"
	"github.com/deepakraj1207/atlas/internal/tui/components"
)

// routineEditor edits one routine. Nothing is saved until you press s.
type routineEditor struct {
	r       core.Routine
	orig    string
	isNew   bool
	idx     int
	typing  bool
	buf     string
	item    *itemEdit
	pick    *catalogPick
	leaving bool
	note    string
}

type itemEdit struct {
	stage  string
	i      int
	idx    int
	typing bool
	buf    string
	note   string
}

type catalogPick struct {
	stage string
	idx   int
}

func newRoutineEditor(r core.Routine, isNew bool) *routineEditor {
	b, _ := json.Marshal(r)
	e := &routineEditor{r: r, isNew: isNew, orig: string(b)}
	if isNew {
		e.orig = ""
	}
	return e
}

func (e *routineEditor) changed() bool {
	b, _ := json.Marshal(e.r)
	return string(b) != e.orig
}

// edRow is one line you can select in the editor.
type edRow struct {
	kind, section, stage string
	i                    int
}

var stageNames = map[string]string{"t": "When", "c": "Only if", "a": "What it does"}

func (e *routineEditor) rows() []edRow {
	rs := []edRow{{kind: "name", section: "Routine"}, {kind: "color", section: "Routine"}}
	for _, st := range []string{"t", "c", "a"} {
		sec := stageNames[st]
		if st == "c" && len(e.r.Conds) > 1 {
			rs = append(rs, edRow{kind: "condMode", section: sec})
		}
		for i := range e.list(st) {
			rs = append(rs, edRow{kind: "item", section: sec, stage: st, i: i})
		}
		rs = append(rs, edRow{kind: "add", section: sec, stage: st})
	}
	a := "Afterwards"
	rs = append(rs, edRow{kind: "onFail", section: a})
	if e.r.After.OnFail == "retry" {
		rs = append(rs, edRow{kind: "retries", section: a})
	}
	rs = append(rs, edRow{kind: "tomorrow", section: a}, edRow{kind: "limit", section: a}, edRow{kind: "okThen", section: a})
	if e.r.After.OkThen == "routine" {
		rs = append(rs, edRow{kind: "okRoutine", section: a})
	}
	rs = append(rs, edRow{kind: "failThen", section: a})
	if e.r.After.FailThen == "routine" {
		rs = append(rs, edRow{kind: "failRoutine", section: a})
	}
	n := "Notifications"
	rs = append(rs, edRow{kind: "notifyWhen", section: n}, edRow{kind: "sound", section: n})
	m := "More"
	rs = append(rs, edRow{kind: "priority", section: m}, edRow{kind: "pause", section: m})
	return rs
}

func (e *routineEditor) list(stage string) []core.RoutineItem {
	switch stage {
	case "t":
		return e.r.Triggers
	case "c":
		return e.r.Conds
	}
	return e.r.Acts
}

func (e *routineEditor) setList(stage string, l []core.RoutineItem) {
	switch stage {
	case "t":
		e.r.Triggers = l
	case "c":
		e.r.Conds = l
	default:
		e.r.Acts = l
	}
}

func cycle(opts []string, cur string, dir int) string {
	i := slices.Index(opts, cur)
	if i < 0 {
		i = 0
		if dir < 0 {
			i = 1
		}
	}
	return opts[((i+dir)%len(opts)+len(opts))%len(opts)]
}

var (
	onFailOpts   = []string{"continue", "stop", "retry"}
	okThenOpts   = []string{"none", "routine", "sleep", "off"}
	failThenOpts = []string{"none", "notify", "routine"}
	whenOpts     = []string{"always", "decide", "errors", "never"}
	limitOpts    = []float64{5, 10, 15, 30, 60, 120, 240, 480}
)

func (e *routineEditor) others(ctx Context) []string {
	var ids []string
	for _, r := range ctx.Data.Autopilot.Routines {
		if r.ID != e.r.ID {
			ids = append(ids, r.ID)
		}
	}
	return ids
}

func routineName(ctx Context, id string) string {
	for _, r := range ctx.Data.Autopilot.Routines {
		if r.ID == id {
			return r.Name
		}
	}
	return "(choose one)"
}

// change moves a choice row by dir.
func (e *routineEditor) change(row edRow, dir int, ctx Context) {
	a := &e.r.After
	switch row.kind {
	case "color":
		e.r.Color = ((e.r.Color+dir)%routines.Colors + routines.Colors) % routines.Colors
	case "condMode":
		e.r.CondMode = cycle([]string{"all", "any"}, e.r.CondMode, dir)
	case "onFail":
		a.OnFail = cycle(onFailOpts, a.OnFail, dir)
	case "retries":
		a.Retries = min(max(a.Retries+dir, 1), 5)
	case "tomorrow":
		a.Tomorrow = !a.Tomorrow
	case "limit":
		i := slices.Index(limitOpts, a.Limit)
		if i < 0 {
			i = 4
		}
		a.Limit = limitOpts[min(max(i+dir, 0), len(limitOpts)-1)]
	case "okThen":
		a.OkThen = cycle(okThenOpts, a.OkThen, dir)
	case "failThen":
		a.FailThen = cycle(failThenOpts, a.FailThen, dir)
	case "okRoutine", "failRoutine":
		ids := e.others(ctx)
		if len(ids) == 0 {
			e.note = "Make another routine first."
			return
		}
		p := &a.OkRoutine
		if row.kind == "failRoutine" {
			p = &a.FailRoutine
		}
		*p = cycle(ids, *p, dir)
	case "notifyWhen":
		e.r.Notify.When = cycle(whenOpts, e.r.Notify.When, dir)
	case "sound":
		e.r.Notify.Sound = !e.r.Notify.Sound
	case "priority":
		e.r.Priority = cycle([]string{"normal", "high"}, e.r.Priority, dir)
	case "pause":
		days := []int{0, 1, 7, 30}
		cur := 0
		if e.r.PausedUntil != "" {
			if t, err := time.ParseInLocation("2006-01-02", e.r.PausedUntil, ctx.Now.Location()); err == nil {
				d := int(t.Sub(time.Date(ctx.Now.Year(), ctx.Now.Month(), ctx.Now.Day(), 0, 0, 0, 0, ctx.Now.Location())).Hours()/24 + 0.5)
				cur = max(slices.Index(days, d), 0)
			}
		}
		n := days[((cur+dir)%len(days)+len(days))%len(days)]
		e.r.PausedUntil = ""
		if n > 0 {
			e.r.PausedUntil = ctx.Now.AddDate(0, 0, n).Format("2006-01-02")
		}
	}
}

func (e *routineEditor) key(k tea.KeyMsg, ctx Context, s *Autopilot) tea.Cmd {
	key := k.String()
	e.note = ""
	if e.pick != nil {
		return e.pickKey(key, ctx)
	}
	if e.item != nil {
		return e.itemKey(k, ctx)
	}
	if e.typing {
		switch key {
		case "enter":
			if n := strings.TrimSpace(e.buf); n != "" {
				e.r.Name = n
			}
			e.typing = false
		case "esc":
			e.typing = false
		case "backspace":
			if r := []rune(e.buf); len(r) > 0 {
				e.buf = string(r[:len(r)-1])
			}
		default:
			if k.Type == tea.KeyRunes || key == " " {
				e.buf += string(k.Runes)
				if key == " " && len(k.Runes) == 0 {
					e.buf += " "
				}
			}
		}
		return nil
	}
	rows := e.rows()
	if key != "esc" {
		e.leaving = false
	}
	moveIdx(&e.idx, key, len(rows))
	e.idx = clampIdx(e.idx, len(rows))
	row := rows[e.idx]
	switch key {
	case "esc", "q":
		if e.changed() && !e.leaving {
			e.leaving = true
			return nil
		}
		s.ed = nil
	case "s", "ctrl+s":
		rs := append([]core.Routine(nil), ctx.Data.Autopilot.Routines...)
		found := false
		for i := range rs {
			if rs[i].ID == e.r.ID {
				rs[i], found = e.r, true
			}
		}
		if !found {
			rs = append(rs, e.r)
			s.idx = len(ctx.Data.Autopilot.Decisions) + len(rs) - 1
		}
		done := "“" + e.r.Name + "” is saved."
		if p := routines.Problems(e.r, rs, ctx.Data.Autopilot.Status.Unavailable, ctx.Now); len(p) > 0 {
			done = "“" + e.r.Name + "” is saved, but it won’t run yet: " + p[0].Text + "."
		}
		s.ed = nil
		return send(SaveRoutinesMsg{Routines: rs, Done: done})
	case "enter":
		switch row.kind {
		case "name":
			e.typing, e.buf = true, e.r.Name
		case "item":
			if d, _ := routines.Find(row.stage, e.list(row.stage)[row.i].K); len(d.Params) > 0 {
				e.item = &itemEdit{stage: row.stage, i: row.i}
			}
		case "add":
			e.pick = &catalogPick{stage: row.stage}
		default:
			e.change(row, 1, ctx)
		}
	case "right", "l", " ":
		e.change(row, 1, ctx)
	case "left", "h":
		e.change(row, -1, ctx)
	case "x", "delete", "backspace":
		if row.kind == "item" {
			l := e.list(row.stage)
			e.setList(row.stage, append(append([]core.RoutineItem{}, l[:row.i]...), l[row.i+1:]...))
		}
	case "[", "]":
		if row.kind == "item" {
			l := e.list(row.stage)
			j := row.i - 1
			if key == "]" {
				j = row.i + 1
			}
			if j >= 0 && j < len(l) {
				l[row.i], l[j] = l[j], l[row.i]
				e.idx += j - row.i
			}
		}
	}
	return nil
}

func (e *routineEditor) pickKey(k string, ctx Context) tea.Cmd {
	defs := routines.Catalog(e.pick.stage)
	moveIdx(&e.pick.idx, k, len(defs))
	switch k {
	case "esc", "q":
		e.pick = nil
	case "enter":
		d := defs[clampIdx(e.pick.idx, len(defs))]
		st := e.pick.stage
		e.pick = nil
		it := routines.NewItem(st, d.K)
		if p, ok := it.P["drive"]; ok && len(ctx.Data.Autopilot.Drives) > 0 && !slices.Contains(ctx.Data.Autopilot.Drives, fmt.Sprint(p)) {
			it.P["drive"] = ctx.Data.Autopilot.Drives[0]
		}
		e.setList(st, append(e.list(st), it))
		for i, r := range e.rows() {
			if r.kind == "item" && r.stage == st && r.i == len(e.list(st))-1 {
				e.idx = i
			}
		}
		if len(d.Params) > 0 {
			e.item = &itemEdit{stage: st, i: len(e.list(st)) - 1}
		}
	}
	return nil
}

// ---- one item's options ------------------------------------------------------

type paramRow struct {
	p   routines.Param
	opt string // for a "multi" option: which one
}

func (e *routineEditor) paramRows(ctx Context) (routines.Def, core.RoutineItem, []paramRow) {
	it := e.list(e.item.stage)[e.item.i]
	d, _ := routines.Find(e.item.stage, it.K)
	var rows []paramRow
	for _, p := range d.Params {
		if p.Show != nil && !p.Show(it.P) {
			continue
		}
		if p.Type == "multi" {
			for _, o := range p.Opts {
				rows = append(rows, paramRow{p: p, opt: o[0]})
			}
			continue
		}
		rows = append(rows, paramRow{p: p})
	}
	return d, it, rows
}

func paramOpts(p routines.Param, ctx Context) []string {
	if p.Type == "drive" {
		if len(ctx.Data.Autopilot.Drives) > 0 {
			return ctx.Data.Autopilot.Drives
		}
		return []string{routines.DefaultDrive}
	}
	var out []string
	for _, o := range p.Opts {
		out = append(out, o[0])
	}
	return out
}

func optLabel(p routines.Param, v string) string {
	for _, o := range p.Opts {
		if o[0] == v {
			return o[1]
		}
	}
	return v
}

func (e *routineEditor) itemKey(k tea.KeyMsg, ctx Context) tea.Cmd {
	key := k.String()
	ie := e.item
	_, it, rows := e.paramRows(ctx)
	if len(rows) == 0 {
		e.item = nil
		return nil
	}
	ie.idx = clampIdx(ie.idx, len(rows))
	pr := rows[ie.idx]
	p := pr.p
	if ie.typing {
		switch key {
		case "enter":
			v := strings.TrimSpace(ie.buf)
			switch p.Type {
			case "time":
				var h, m int
				if n, _ := fmt.Sscanf(v, "%d:%d", &h, &m); n != 2 || h > 23 || m > 59 || h < 0 || m < 0 {
					ie.note = "Type a time like 09:30."
					return nil
				}
				v = fmt.Sprintf("%02d:%02d", h, m)
			case "date":
				if _, err := time.Parse("2006-01-02", v); err != nil {
					ie.note = "Type a date like " + ctx.Now.Format("2006-01-02") + "."
					return nil
				}
			case "num":
				var n int
				if _, err := fmt.Sscan(v, &n); err != nil {
					ie.note = "Type a number."
					return nil
				}
				it.P[p.Name] = float64(min(max(n, p.Min), p.Max))
				ie.typing = false
				return nil
			}
			it.P[p.Name] = v
			ie.typing = false
		case "esc":
			ie.typing = false
		case "backspace":
			if r := []rune(ie.buf); len(r) > 0 {
				ie.buf = string(r[:len(r)-1])
			}
		default:
			if k.Type == tea.KeyRunes {
				ie.buf += string(k.Runes)
			} else if key == " " {
				ie.buf += " "
			}
		}
		return nil
	}
	ie.note = ""
	moveIdx(&ie.idx, key, len(rows))
	dir := 0
	switch key {
	case "esc", "q":
		e.item = nil
		return nil
	case "right", "l":
		dir = 1
	case "left", "h":
		dir = -1
	case "enter", " ":
		switch p.Type {
		case "text", "time", "date", "num":
			if key == "enter" {
				ie.typing, ie.buf = true, routines.Str(it.P, p.Name)
				return nil
			}
		case "multi":
			cur := routines.Strs(it.P, p.Name)
			if i := slices.Index(cur, pr.opt); i >= 0 {
				cur = append(cur[:i], cur[i+1:]...)
			} else {
				cur = append(cur, pr.opt)
			}
			l := make([]any, len(cur))
			for i, x := range cur {
				l[i] = x
			}
			it.P[p.Name] = l
			return nil
		default:
			if key == "enter" && p.Type != "select" && p.Type != "drive" {
				e.item = nil
				return nil
			}
			dir = 1
		}
	}
	if p.Type == "days" && len(key) == 1 && key[0] >= '1' && key[0] <= '7' {
		d := int(key[0] - '1')
		cur := routines.Days(it.P, p.Name)
		if i := slices.Index(cur, d); i >= 0 {
			cur = append(cur[:i], cur[i+1:]...)
		} else {
			cur = append(cur, d)
		}
		slices.Sort(cur)
		l := make([]any, len(cur))
		for i, x := range cur {
			l[i] = float64(x)
		}
		it.P[p.Name] = l
		return nil
	}
	if dir == 0 {
		return nil
	}
	switch p.Type {
	case "num":
		step := max(p.Step, 1)
		it.P[p.Name] = float64(min(max(routines.Int(it.P, p.Name)+dir*step, p.Min), p.Max))
	case "select", "drive":
		if opts := paramOpts(p, ctx); len(opts) > 0 {
			it.P[p.Name] = cycle(opts, routines.Str(it.P, p.Name), dir)
		}
	case "time":
		it.P[p.Name] = shiftTime(routines.Str(it.P, p.Name), 15*dir)
	case "date":
		t, err := time.Parse("2006-01-02", routines.Str(it.P, p.Name))
		if err != nil {
			t = ctx.Now
		}
		it.P[p.Name] = t.AddDate(0, 0, dir).Format("2006-01-02")
	}
	return nil
}

// ---- views ----------------------------------------------------------------------

func (e *routineEditor) rowText(ctx Context, row edRow, w int) (string, string) {
	a := e.r.After
	switch row.kind {
	case "name":
		if e.typing {
			return "Name", e.buf + "▏"
		}
		return "Name", e.r.Name
	case "color":
		return "Colour", colorDot(e.r.Color)
	case "condMode":
		return "Needs", map[string]string{"all": "all of these", "any": "any one of these"}[e.r.CondMode]
	case "item":
		it := e.list(row.stage)[row.i]
		txt := routinesCap(routines.Say(row.stage, it))
		if row.stage == "a" {
			txt = fmt.Sprintf("%d. %s", row.i+1, txt)
		}
		tag := ""
		if row.stage == "a" && routines.Changes(it) {
			tag = "waits for you when it runs on its own"
		}
		return txt, tag
	case "add":
		return map[string]string{"t": "+ Add a trigger", "c": "+ Add a condition", "a": "+ Add an action"}[row.stage], ""
	case "onFail":
		return "If a step fails", map[string]string{"continue": "carry on with the rest", "stop": "stop", "retry": "try it again"}[a.OnFail]
	case "retries":
		return "Tries", plural2(a.Retries, "more time", "more times")
	case "tomorrow":
		return "If a run on its own fails", map[bool]string{true: "try again tomorrow", false: "wait for its next time"}[a.Tomorrow]
	case "limit":
		return "Time limit", fmt.Sprintf("%d min", int(a.Limit))
	case "okThen":
		return "When it finishes", map[string]string{"none": "nothing else", "routine": "run another routine", "sleep": "put the PC to sleep (60 s to cancel)", "off": "shut down (60 s to cancel)"}[a.OkThen]
	case "okRoutine":
		return "Then run", routineName(ctx, a.OkRoutine)
	case "failThen":
		return "If something fails", map[string]string{"none": "nothing else", "notify": "always notify me", "routine": "run another routine"}[a.FailThen]
	case "failRoutine":
		return "Then run", routineName(ctx, a.FailRoutine)
	case "notifyWhen":
		return "Notify me", whenLabel(e.r.Notify.When)
	case "sound":
		return "With a sound", apOnOff(e.r.Notify.Sound)
	case "priority":
		return "Priority", map[string]string{"normal": "normal", "high": "high (runs first when several are due)"}[e.r.Priority]
	case "pause":
		if e.r.PausedUntil == "" {
			return "Paused", "no"
		}
		return "Paused", "until " + routines.DateText(e.r.PausedUntil)
	}
	return row.kind, ""
}

func plural2(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

func (e *routineEditor) view(ctx Context, w, avail int) string {
	t := ctx.Theme
	if e.pick != nil {
		return e.pickView(ctx, w, avail)
	}
	if e.item != nil {
		return e.itemView(ctx, w, avail)
	}
	rows := e.rows()
	e.idx = clampIdx(e.idx, len(rows))
	var lines []string
	selStart, selEnd := 0, 0
	sec := ""
	for i, r := range rows {
		if r.section != sec {
			if sec != "" {
				lines = append(lines, "")
			}
			sec = r.section
			lines = append(lines, t.Label.Render(strings.ToUpper(sec)))
			if r.stage == "c" && len(e.r.Conds) == 0 {
				lines = append(lines, "  "+t.Subtle.Render("No conditions: it runs whenever it’s due."))
			}
		}
		sel := i == e.idx
		if sel {
			selStart = len(lines)
		}
		label, value := e.rowText(ctx, r, w)
		switch r.kind {
		case "item", "add":
			lines = append(lines, row(t, sel, w, label, t.Subtle.Render(value)))
		default:
			lines = append(lines, row(t, sel, w, label, t.Strong.Render(value)))
		}
		if sel {
			selEnd = len(lines)
		}
	}
	lines = append(lines, "", t.Label.Render("IN SHORT"))
	lines = append(lines, wrapStyled(t.Body, routines.Summary(e.r), w)...)
	for _, p := range routines.Problems(e.r, ctx.Data.Autopilot.Routines, ctx.Data.Autopilot.Status.Unavailable, ctx.Now) {
		lines = append(lines, wrapStyled(t.Warning, "! "+p.Text, w)...)
	}
	switch {
	case e.leaving:
		lines = append(lines, "", t.Warning.Render("You have changes that aren’t saved: s saves them, esc again leaves without saving."))
	case e.note != "":
		lines = append(lines, "", t.Warning.Render(e.note))
	}
	return strings.Join(windowLines(lines, selStart, selEnd, avail), "\n")
}

func (e *routineEditor) pickView(ctx Context, w, avail int) string {
	t := ctx.Theme
	defs := routines.Catalog(e.pick.stage)
	e.pick.idx = clampIdx(e.pick.idx, len(defs))
	lines := []string{t.Strong.Render(map[string]string{"t": "Add a trigger: when should it run?", "c": "Add a condition: only if…", "a": "Add an action: what should it do?"}[e.pick.stage]), ""}
	un := ctx.Data.Autopilot.Status.Unavailable
	selStart, selEnd := 0, 0
	group := ""
	for i, d := range defs {
		if d.Group != group {
			group = d.Group
			lines = append(lines, t.Label.Render(strings.ToUpper(group)))
		}
		sel := i == e.pick.idx
		if sel {
			selStart = len(lines)
		}
		note := ""
		if e.pick.stage == "a" && routines.Changes(routines.NewItem("a", d.K)) {
			note = "changes the PC"
		}
		if d.Admin {
			note = strings.TrimPrefix(note+", needs administrator", ", ")
		}
		lines = append(lines, row(t, sel, w, d.Title, t.Subtle.Render(note)))
		if why := un[e.pick.stage+":"+d.K]; why != "" {
			lines = append(lines, "    "+t.Warning.Render(components.Truncate(why, w-4)))
		}
		if sel {
			selEnd = len(lines)
		}
	}
	return strings.Join(windowLines(lines, selStart, selEnd, avail), "\n")
}

func (e *routineEditor) itemView(ctx Context, w, avail int) string {
	t := ctx.Theme
	d, it, rows := e.paramRows(ctx)
	ie := e.item
	ie.idx = clampIdx(ie.idx, len(rows))
	lines := []string{t.Strong.Render(d.Title), wrapStyled(t.Accent, routinesCap(routines.Say(ie.stage, it)), w)[0], ""}
	selStart, selEnd := 0, 0
	for i, pr := range rows {
		p := pr.p
		sel := i == ie.idx
		if sel {
			selStart = len(lines)
		}
		label := p.Label
		if label == "" {
			label = map[string]string{"days": "Days", "mode": "How", "weekday": "Day", "day": "Day of the month", "app": "App", "sensor": "Sensor",
				"st": "", "to": "Send them", "kind": "What", "plan": "Plan", "on": "", "what": "What", "as": "Run it", "cats": "Clean"}[p.Name]
			if label == "" {
				label = "Choice"
			}
		}
		var val string
		switch p.Type {
		case "multi":
			on := slices.Contains(routines.Strs(it.P, p.Name), pr.opt)
			label = map[bool]string{true: "[x] ", false: "[ ] "}[on] + optLabel(p, pr.opt)
		case "days":
			var parts []string
			cur := routines.Days(it.P, p.Name)
			for di, n := range []string{"Mo", "Tu", "We", "Th", "Fr", "Sa", "Su"} {
				if slices.Contains(cur, di) {
					parts = append(parts, t.Accent.Bold(true).Render(fmt.Sprintf("%d %s", di+1, n)))
				} else {
					parts = append(parts, t.Subtle.Render(fmt.Sprintf("%d %s", di+1, n)))
				}
			}
			val = strings.Join(parts, " ")
		case "num":
			val = fmt.Sprintf("%d %s", routines.Int(it.P, p.Name), p.Unit)
		case "select", "drive":
			val = optLabel(p, routines.Str(it.P, p.Name))
		default:
			val = routines.Str(it.P, p.Name)
			if val == "" {
				val = "(empty)"
			}
		}
		if sel && ie.typing {
			val = ie.buf + "▏"
		}
		lines = append(lines, row(t, sel, w, label, t.Strong.Render(strings.TrimSpace(val))))
		if sel {
			selEnd = len(lines)
		}
	}
	if ie.note != "" {
		lines = append(lines, "", t.Warning.Render(ie.note))
	}
	return strings.Join(windowLines(lines, selStart, selEnd, avail), "\n")
}

func (e *routineEditor) hints() []components.KeyHint {
	h := func(k, d string) components.KeyHint { return components.KeyHint{Key: k, Desc: d} }
	switch {
	case e.pick != nil:
		return []components.KeyHint{h("↑/↓", "choose"), h("enter", "add"), h("esc", "back")}
	case e.item != nil && e.item.typing, e.typing:
		return []components.KeyHint{h("enter", "done"), h("esc", "cancel")}
	case e.item != nil:
		return []components.KeyHint{h("↑/↓", "choose"), h("←/→", "change"), h("enter", "type"), h("space", "tick"), h("1-7", "days"), h("esc", "done")}
	}
	return []components.KeyHint{h("↑/↓", "choose"), h("enter", "edit"), h("←/→", "change"), h("[ ]", "move"), h("x", "remove"), h("s", "save"), h("esc", "leave")}
}
