package screens

import (
	"fmt"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/components"
)

// Optimizer is one of Super Optimizer's Services, Repair and Performance
// tabs, ported from StellarHub. Services and repairs run in the terminal
// after a preview; performance settings are the system's own.
type Optimizer struct {
	tab int
	idx int
	// Services: the chosen profile, the changes waiting to be applied and
	// the list filter (0 all, 1 running, 2 changed).
	profile string
	want    map[string]core.ServiceStart
	filter  int
}

const (
	OptServices = iota
	OptRepair
	OptPerformance
)

var optTabs = []string{"Services", "Repair", "Performance"}

// NewOptimizer creates one of the tabs (OptServices … OptPerformance).
func NewOptimizer(tab int) *Optimizer {
	return &Optimizer{tab: tab, want: map[string]core.ServiceStart{}}
}

// Tab is which tab this is.
func (o *Optimizer) Tab() int { return o.tab }

// SelfScrolling: each tab fits itself to the height.
func (o *Optimizer) SelfScrolling() bool { return true }

// Update handles keys.
func (o *Optimizer) Update(msg tea.Msg, ctx Context) (Screen, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return o, nil
	}
	k := key.String()
	switch o.tab {
	case OptServices:
		return o, o.servicesKey(k, ctx)
	case OptRepair:
		rs := ctx.Data.Repairs
		moveIdx(&o.idx, k, len(rs))
		if (k == "enter" || k == " ") && len(rs) > 0 {
			r := rs[clampIdx(o.idx, len(rs))]
			if r.Blocked != "" {
				return o, send(StatusMsg{Status: components.Status{Text: r.Blocked, Kind: components.StatusWarning}})
			}
			return o, send(ShowActionPreviewMsg{Plan: RepairPlan(r), Confirm: RunRepairMsg{ID: r.ID}})
		}
	case OptPerformance:
		rows := perfRows(ctx.Data.Perf)
		moveIdx(&o.idx, k, len(rows))
		switch k {
		case "s", "f5":
			return o, send(RefreshPerfMsg{})
		case " ", "enter":
			if len(rows) == 0 {
				return o, nil
			}
			r := rows[clampIdx(o.idx, len(rows))]
			if r.blocked != "" {
				return o, send(StatusMsg{Status: components.Status{Text: r.blocked, Kind: components.StatusWarning}})
			}
			next := r.next()
			return o, send(ShowActionPreviewMsg{Plan: PerfPlan(r, next), Confirm: SetPerfMsg{Key: r.key, Value: next}})
		case "o":
			if len(rows) > 0 {
				if r := rows[clampIdx(o.idx, len(rows))]; r.open != "" {
					return o, send(OpenSettingsMsg{Page: r.open})
				}
			}
		}
	}
	return o, nil
}

// Hints lists the keys for the open tab.
func (o *Optimizer) Hints(ctx Context) []components.KeyHint {
	h := []components.KeyHint{{Key: "↑/↓", Desc: "choose"}}
	switch o.tab {
	case OptServices:
		h = append(h, components.KeyHint{Key: "space", Desc: "switch"})
		if len(o.want) > 0 {
			h = append(h, components.KeyHint{Key: "a", Desc: fmt.Sprintf("apply %d…", len(o.want))})
		}
		if r := ctx.Data.Services; r != nil && r.Undo > 0 {
			h = append(h, components.KeyHint{Key: "u", Desc: "undo…"})
		}
		return append(h, components.KeyHint{Key: "p", Desc: "profile"}, components.KeyHint{Key: "v", Desc: "show"}, components.KeyHint{Key: "s", Desc: "read again"})
	case OptRepair:
		return append(h, components.KeyHint{Key: "enter", Desc: "run…"})
	}
	h = append(h, components.KeyHint{Key: "space", Desc: "change…"})
	if rows := perfRows(ctx.Data.Perf); len(rows) > 0 && rows[clampIdx(o.idx, len(rows))].open != "" {
		h = append(h, components.KeyHint{Key: "o", Desc: "open in Settings"})
	}
	return append(h, components.KeyHint{Key: "s", Desc: "read again"})
}

// View renders the open tab.
func (o *Optimizer) View(ctx Context) string {
	t := ctx.Theme
	w := ctx.Width()
	sub := map[int]string{
		OptServices:    "Services you probably don't use. Each change is saved first and can be undone",
		OptRepair:      "The system's own repair tools, with their output live in the terminal",
		OptPerformance: "The system's own settings, read and changed where the system keeps them",
	}[o.tab]
	head := pageHead(ctx, optTabs[o.tab], sub, w) + "\n\n"
	avail := max(ctx.Height()-strings.Count(head, "\n"), 3)
	if !ctx.Data.OptimizerAvailable {
		return head + components.ErrorState{Title: "Super Optimizer is unavailable", Summary: "ATLAS couldn't set it up."}.Render(t, w)
	}
	switch o.tab {
	case OptServices:
		return head + o.servicesView(ctx, w, avail)
	case OptRepair:
		return head + o.repairView(ctx, w, avail)
	}
	return head + o.perfView(ctx, w, avail)
}

// --- Services -----------------------------------------------------------------------

var startNames = map[core.ServiceStart]string{core.StartAuto: "Automatic", core.StartManual: "Manual", core.StartDisabled: "Disabled"}

// serviceProfiles are StellarHub's three profiles and what each does.
var serviceProfiles = []struct{ id, name, desc string }{
	{"", "No changes", "Everything as the system left it."},
	{"bal", "Balanced", "Turns off what you surely don't use: fax, retail demo, telemetry, offline maps and remote registry. Printing only if you have no printers."},
	{"max", "Maximum", "Also sets indexing, app preloading, Xbox and location to manual. Read the warnings: each one has a cost."},
}

var serviceFilters = []string{"All", "Running", "Changed"}

func (o *Optimizer) serviceRows(ctx Context) []core.OptService {
	r := ctx.Data.Services
	if r == nil {
		return nil
	}
	var out []core.OptService
	for _, s := range r.Items {
		want, changed := o.want[s.ID]
		switch {
		case o.filter == 1 && !s.Running:
		case o.filter == 2 && (!changed || want == s.Start):
		default:
			out = append(out, s)
		}
	}
	return out
}

func (o *Optimizer) servicesKey(k string, ctx Context) tea.Cmd {
	r := ctx.Data.Services
	rows := o.serviceRows(ctx)
	moveIdx(&o.idx, k, len(rows))
	switch k {
	case "s", "f5":
		return send(RefreshServicesMsg{})
	case "v":
		o.filter = (o.filter + 1) % len(serviceFilters)
		o.idx = 0
	case "p":
		if r == nil {
			return nil
		}
		i := slices.IndexFunc(serviceProfiles, func(p struct{ id, name, desc string }) bool { return p.id == o.profile })
		o.profile = serviceProfiles[(i+1)%len(serviceProfiles)].id
		clear(o.want)
		for _, s := range r.Items {
			if t := s.Target(o.profile); t != "" && t != s.Start {
				o.want[s.ID] = t
			}
		}
	case " ", "enter":
		if len(rows) == 0 {
			return nil
		}
		// StellarHub's switch: off is Disabled; on again is how it started.
		s := rows[clampIdx(o.idx, len(rows))]
		cur := s.Start
		if w, ok := o.want[s.ID]; ok {
			cur = w
		}
		next := core.StartDisabled
		if cur == core.StartDisabled {
			next = s.Start
			if next == core.StartDisabled {
				next = core.StartManual
			}
		}
		if next == s.Start {
			delete(o.want, s.ID)
		} else {
			o.want[s.ID] = next
		}
	case "a":
		if r == nil || len(o.want) == 0 {
			return send(StatusMsg{Status: components.Status{Text: "There are no changes to apply. Pick a profile (p) or use space."}})
		}
		if r.Blocked != "" {
			return send(StatusMsg{Status: components.Status{Text: r.Blocked, Kind: components.StatusWarning}})
		}
		changes := map[string]core.ServiceStart{}
		var items []core.OptService
		for _, s := range r.Items {
			if w, ok := o.want[s.ID]; ok {
				changes[s.ID] = w
				items = append(items, s)
			}
		}
		return send(ShowActionPreviewMsg{Plan: ServicesPlan(items, changes), Confirm: ApplyServicesMsg{Changes: changes}})
	case "u":
		if r == nil || r.Undo == 0 {
			return send(StatusMsg{Status: components.Status{Text: "There are no service changes to undo."}})
		}
		if r.Blocked != "" {
			return send(StatusMsg{Status: components.Status{Text: r.Blocked, Kind: components.StatusWarning}})
		}
		return send(ShowActionPreviewMsg{Plan: UndoServicesPlan(r.Undo), Confirm: UndoServicesMsg{}})
	}
	return nil
}

// ServicesApplied clears the changes once they ran (or were refused).
func (o *Optimizer) ServicesApplied() {
	clear(o.want)
	o.profile = ""
}

func (o *Optimizer) servicesView(ctx Context, w, avail int) string {
	t := ctx.Theme
	d := ctx.Data
	r := d.Services
	switch {
	case d.ServicesErr != "" && r == nil:
		return components.ErrorState{Title: "Couldn't read the services", Summary: d.ServicesErr, Hint: "Press s to try again."}.Render(t, w)
	case r == nil:
		return t.Muted.Render("Reading services…")
	case len(r.Items) == 0:
		return components.EmptyState{Title: "Nothing to adjust", Message: "None of the services Super Optimizer knows about are on this computer."}.Render(t, w)
	}
	inner := max(w-4, 20)
	var top []string
	for _, p := range serviceProfiles {
		if p.id == o.profile {
			top = append(top, t.Accent.Bold(true).Render("● "+p.name))
		} else {
			top = append(top, t.Muted.Render("○ "+p.name))
		}
	}
	running := 0
	for _, s := range r.Items {
		if s.Running {
			running++
		}
	}
	var desc string
	for _, p := range serviceProfiles {
		if p.id == o.profile {
			desc = p.desc
		}
	}
	head := components.Truncate(t.Subtle.Render("Profile (p)  ")+strings.Join(top, "   "), w) + "\n" +
		t.Muted.Render(components.Wrap(desc, w)) + "\n" +
		components.Truncate(fmt.Sprintf("Running now %d · Pending changes %d · Showing %s (v)", running, len(o.want), strings.ToLower(serviceFilters[o.filter])), w) + "\n"
	if r.Blocked != "" {
		head += t.Warning.Render(components.Wrap(r.Blocked, w)) + "\n"
	}
	rows := o.serviceRows(ctx)
	o.idx = clampIdx(o.idx, len(rows))
	nameW := 0
	for _, s := range rows {
		nameW = max(nameW, lipgloss.Width(s.Name))
	}
	nameW = min(nameW, inner/2)
	var lines []string
	selStart, selEnd := 0, 0
	for i, s := range rows {
		sel := i == o.idx
		prefix, style := "  ", t.Body.Render
		if sel {
			prefix, style = t.Accent.Render("› "), t.Accent.Bold(true).Render
			selStart = len(lines)
		}
		now := t.Subtle.Render("Stopped")
		if s.Running {
			now = t.Success.Render("Running")
		}
		start := startNames[s.Start]
		if s.Delayed {
			start += " (delayed)"
		}
		if wnt, ok := o.want[s.ID]; ok && wnt != s.Start {
			start = t.Subtle.Render(startNames[s.Start]+" → ") + t.Warning.Render(startNames[wnt])
		}
		lines = append(lines, components.Truncate(prefix+style(components.PadRight(components.Truncate(s.Name, nameW), nameW))+"  "+components.PadRight(now, 8)+"  "+start, inner))
		if sel {
			more := func(text string, st func(...string) string) {
				for _, l := range strings.Split(components.Wrap(text, max(inner-6, 10)), "\n") {
					lines = append(lines, "    "+st(l))
				}
			}
			more(s.Desc, t.Muted.Render)
			if s.Warn != "" {
				more(s.Warn, t.Warning.Render)
			}
			if ctx.Advanced() {
				more(strings.Join(s.Units, ", "), t.Subtle.Render)
			}
			selEnd = len(lines)
		}
	}
	if len(rows) == 0 {
		lines = append(lines, t.Muted.Render("No services with changes. Pick a profile (p) or use space."))
	}
	title := fmt.Sprintf("Services · %d that can be adjusted safely", len(r.Items))
	bh := min(len(lines)+2, max(avail-strings.Count(head, "\n"), 3))
	return head + components.Box(t, title, strings.Join(windowLines(lines, selStart, max(selEnd, selStart+1), bh-2), "\n"), w, bh)
}

// ServicesPlan previews changing how services start.
func ServicesPlan(items []core.OptService, changes map[string]core.ServiceStart) core.ActionPlan {
	var what []string
	for _, s := range items {
		line := fmt.Sprintf("%s: %s → %s", s.Name, startNames[s.Start], startNames[changes[s.ID]])
		if changes[s.ID] == core.StartDisabled && s.Running {
			line += ", and it is stopped now"
		}
		if s.Warn != "" {
			line += ". " + s.Warn
		}
		what = append(what, line)
	}
	return core.ActionPlan{
		Title:       "Change how " + components.Plural(len(items), "service") + " start",
		WhatHappens: "ATLAS saves how each service starts now, then hands the terminal to the system's own tool to change them. You see its messages as it works.",
		Why:         "Services you don't use take memory and start work in the background.",
		WhatChanges: what,
		Safety:      "Only services from StellarHub's list are touched. If the backup can't be saved, nothing is changed.",
		Reversible:  "Yes. Undo (u) puts back exactly how each one started, delayed start included.",
		Available:   true,
	}
}

// UndoServicesPlan previews putting back the newest saved change.
func UndoServicesPlan(saved int) core.ActionPlan {
	p := core.ActionPlan{
		Title:       "Put services back",
		WhatHappens: "ATLAS puts back how the services started before your last change, and starts the ones that were running.",
		WhatChanges: []string{"The services of the last change start as they did before it."},
		Safety:      "Only the services of that change are touched.",
		Reversible:  "Yes: change them again from this tab.",
		Available:   true,
	}
	if saved > 1 {
		p.WhatChanges = append(p.WhatChanges, fmt.Sprintf("%d earlier changes stay saved; press u again to put those back too.", saved-1))
	}
	return p
}

// --- Repair -------------------------------------------------------------------------

func (o *Optimizer) repairView(ctx Context, w, avail int) string {
	t := ctx.Theme
	rs := ctx.Data.Repairs
	if len(rs) == 0 {
		return components.EmptyState{Title: "No repairs here", Message: "None of the repair tools Super Optimizer uses are on this computer."}.Render(t, w)
	}
	o.idx = clampIdx(o.idx, len(rs))
	inner := max(w-4, 20)
	nameW := 0
	for _, r := range rs {
		nameW = max(nameW, lipgloss.Width(r.Title))
	}
	nameW = min(nameW, inner/2)
	var lines []string
	selStart, selEnd := 0, 0
	for i, r := range rs {
		sel := i == o.idx
		prefix, style := "  ", t.Body.Render
		if sel {
			prefix, style = t.Accent.Render("› "), t.Accent.Bold(true).Render
			selStart = len(lines)
		}
		dur := r.Duration
		if r.Blocked != "" {
			dur += ", administrator"
		}
		lines = append(lines, components.Truncate(prefix+style(components.PadRight(r.Title, nameW))+"  "+t.Subtle.Render(dur), inner))
		if sel {
			more := func(label, text string, st func(...string) string) {
				if label != "" {
					text = label + ": " + text
				}
				for _, l := range strings.Split(components.Wrap(text, max(inner-6, 10)), "\n") {
					lines = append(lines, "    "+st(l))
				}
			}
			more("", r.Desc, t.Muted.Render)
			more("When to use it", r.When, t.Muted.Render)
			more("Needs", repairNeeds(r), t.Muted.Render)
			if r.Warn != "" {
				more("", r.Warn, t.Warning.Render)
			}
			if r.Blocked != "" {
				more("", r.Blocked, t.Warning.Render)
			}
			more("Runs", r.Command, t.Subtle.Render)
			selEnd = len(lines)
		}
	}
	bh := min(len(lines)+2, max(avail, 3))
	return components.Box(t, fmt.Sprintf("Tools · %d", len(rs)), strings.Join(windowLines(lines, selStart, max(selEnd, selStart+1), bh-2), "\n"), w, bh)
}

func repairNeeds(r core.RepairTool) string {
	switch {
	case r.Admin && r.Reboot:
		return "Administrator rights, a restart"
	case r.Admin:
		return "Administrator rights"
	case r.Reboot:
		return "A restart"
	}
	return "Nothing special"
}

// RepairPlan previews a repair. One that erases settings needs r.
func RepairPlan(r core.RepairTool) core.ActionPlan {
	p := core.ActionPlan{
		Title:       r.Title,
		WhatHappens: r.Desc + " ATLAS hands the terminal to the tool so you see its own output, live. It usually takes " + r.Duration + ".",
		Why:         r.When,
		WhatChanges: []string{"Runs: " + r.Command},
		Safety:      "These are the system's own repair tools. Press Ctrl+C to stop; nothing further starts after that.",
		Reversible:  "Repairs replace damaged files and caches with good copies; there is nothing to undo.",
		Technical:   []string{r.Command},
		Available:   true,
	}
	if r.Reboot {
		p.WhatChanges = append(p.WhatChanges, "Restart the computer afterwards to finish.")
	}
	if r.Warn != "" {
		p.WhatChanges = append(p.WhatChanges, r.Warn)
		p.Safety = r.Warn
		p.Reversible = "Your settings are saved first; the terminal says where and how to put them back."
		p.Destructive = true
	}
	return p
}

// --- Performance --------------------------------------------------------------------

type perfOpt struct{ value, label string }

type perfRow struct {
	key, card, title, where, desc, open string
	opts                                []perfOpt
	cur                                 string
	chips                               []string
	blocked                             string
}

// next is the choice after the current one.
func (r perfRow) next() string {
	for i, o := range r.opts {
		if o.value == r.cur {
			return r.opts[(i+1)%len(r.opts)].value
		}
	}
	return r.opts[0].value
}

func (r perfRow) label(v string) string {
	for _, o := range r.opts {
		if o.value == v {
			return o.label
		}
	}
	if v == "custom" {
		return "Custom"
	}
	return "—"
}

var powerOpts = []perfOpt{{"efficiency", "Efficiency"}, {"balanced", "Balanced"}, {"best", "Best performance"}}
var onOff = []perfOpt{{"true", "On"}, {"false", "Off"}}

func boolValue(b *bool) string {
	if b != nil && *b {
		return "true"
	}
	return "false"
}

// perfRows are StellarHub's Performance cards, one row per choice, only
// those the system has.
func perfRows(p *core.PerfState) []perfRow {
	if p == nil {
		return nil
	}
	admin := func(r perfRow) perfRow {
		if !p.Admin {
			r.blocked = "Changing this needs administrator rights. Start ATLAS as administrator."
		}
		return r
	}
	var rows []perfRow
	if p.AC != "" {
		desc := "This is the Windows 11 control, not a plan of our own. “Best performance” raises the clock speeds your processor can sustain, at the cost of more heat and noise."
		where, open := "Settings › System › Power & battery", "ms-settings:powersleep"
		title := "Plugged in"
		if p.DC == "" {
			desc = "The system's power profile (power-profiles-daemon). “Best performance” raises the clock speeds your processor can sustain, at the cost of more heat and noise."
			where, open, title = "powerprofilesctl", "", "Power mode"
		}
		r := perfRow{key: "ac", card: "Power mode", title: title, where: where, desc: desc, open: open, opts: powerOpts, cur: p.AC, chips: []string{"no restart"}}
		if p.DC != "" && !p.Plugged {
			r = admin(r) // the other source's mode is a machine-wide value
		}
		rows = append(rows, r)
	}
	if p.DC != "" && p.HasBattery {
		r := perfRow{key: "dc", card: "Power mode", title: "On battery", where: "Settings › System › Power & battery", open: "ms-settings:powersleep",
			desc: "The power mode while the laptop runs on battery.", opts: powerOpts, cur: p.DC, chips: []string{"no restart"}}
		if p.Plugged {
			r = admin(r)
		}
		rows = append(rows, r)
	}
	if len(p.Plans) > 1 {
		r := perfRow{key: "plan", card: "Power mode", title: "Power plan", where: "powercfg /list", desc: "The classic power plans."}
		if p.Standby {
			r.desc += " Your computer uses Modern Standby: Windows only keeps the Balanced plan and the modes above tune it from the inside."
		}
		for _, pl := range p.Plans {
			r.opts = append(r.opts, perfOpt{pl.GUID, pl.Name})
			if pl.Active {
				r.cur = pl.GUID
			}
		}
		rows = append(rows, r)
	}
	if p.Visual != "" {
		rows = append(rows, perfRow{key: "visual", card: "Visual effects", title: "Visual effects", where: "System Properties › Advanced › Performance",
			desc: "“Best performance” removes Windows shadows, window animations and transparency. On most computers the difference is small.",
			opts: []perfOpt{{"auto", "Let Windows choose"}, {"appearance", "Best appearance"}, {"performance", "Best performance"}}, cur: p.Visual, chips: []string{"no restart"}})
	}
	if p.GameMode != nil {
		rows = append(rows, perfRow{key: "gameMode", card: "Game Mode", title: "Game Mode", where: "Settings › Gaming › Game Mode", open: "ms-settings:gaming-gamemode",
			desc: "Windows prioritizes the game in front of you and doesn't install updates or restart while you play. It's on by default.",
			opts: onOff, cur: boolValue(p.GameMode), chips: []string{"no restart"}})
	}
	if p.GameMode != nil {
		r := perfRow{key: "hags", card: "Hardware-accelerated GPU scheduling", title: "GPU scheduling", where: "Settings › System › Display › Graphics", open: "ms-settings:display-advancedgraphics",
			desc: "The graphics card manages its own memory instead of Windows doing it. Slightly lower latency in games; needed for DLSS frame generation.",
			opts: onOff, cur: boolValue(p.HAGS), chips: []string{"needs a restart", "administrator"}}
		if p.HAGS == nil {
			r.desc += " Now: Windows decides (not set)."
		}
		rows = append(rows, admin(r))
	}
	for _, a := range p.Background {
		rows = append(rows, perfRow{key: "bg:" + a.ID, card: "Background apps", title: a.Name, where: "Settings › Apps › Installed apps › Advanced options", open: "ms-settings:privacy-backgroundapps",
			desc: "Windows 11 no longer has a global switch: it's decided app by app. “Power optimized” lets Windows stop it when it needs to save battery.",
			opts: []perfOpt{{"always", "Always"}, {"opt", "Power optimized"}, {"never", "Never"}}, cur: a.Mode, chips: []string{"per app"}})
	}
	return rows
}

func (o *Optimizer) perfView(ctx Context, w, avail int) string {
	t := ctx.Theme
	d := ctx.Data
	p := d.Perf
	switch {
	case d.PerfErr != "" && p == nil:
		return components.ErrorState{Title: "Couldn't read the settings", Summary: d.PerfErr, Hint: "Press s to try again."}.Render(t, w)
	case p == nil:
		return t.Muted.Render("Reading the settings…")
	}
	rows := perfRows(p)
	top := t.Muted.Render(components.Wrap("These are the system's own settings, not ours: they're read from where the system keeps them and changed right there. Space moves to the next choice, after a preview.", w)) + "\n"
	for _, pr := range p.Problems {
		top += t.Warning.Render(components.Wrap(pr, w)) + "\n"
	}
	if len(rows) == 0 {
		return top + "\n" + components.EmptyState{Title: "Nothing to tune here", Message: "This system has none of the performance settings Super Optimizer knows about."}.Render(t, w)
	}
	o.idx = clampIdx(o.idx, len(rows))
	inner := max(w-4, 20)
	titleW := 0
	for _, r := range rows {
		titleW = max(titleW, lipgloss.Width(r.title))
	}
	titleW = min(titleW, inner/3)
	var lines []string
	selStart, selEnd, card := 0, 0, ""
	for i, r := range rows {
		if r.card != card {
			if card != "" {
				lines = append(lines, "")
			}
			card = r.card
			lines = append(lines, t.Muted.Bold(true).Render(card))
		}
		sel := i == o.idx
		prefix, style := "  ", t.Body.Render
		if sel {
			prefix, style = t.Accent.Render("› "), t.Accent.Bold(true).Render
			selStart = len(lines)
		}
		var opts []string
		for _, op := range r.opts {
			if op.value == r.cur {
				opts = append(opts, t.Accent.Bold(true).Render("["+op.label+"]"))
			} else {
				opts = append(opts, t.Subtle.Render(op.label))
			}
		}
		if r.cur == "custom" {
			opts = append(opts, t.Accent.Bold(true).Render("[Custom]"))
		}
		lines = append(lines, components.Truncate(prefix+style(components.PadRight(components.Truncate(r.title, titleW), titleW))+"  "+strings.Join(opts, "  "), inner))
		if sel {
			more := func(text string, st func(...string) string) {
				for _, l := range strings.Split(components.Wrap(text, max(inner-6, 10)), "\n") {
					lines = append(lines, "    "+st(l))
				}
			}
			more(r.desc, t.Muted.Render)
			more(r.where+" · "+strings.Join(r.chips, " · "), t.Subtle.Render)
			if r.blocked != "" {
				more(r.blocked, t.Warning.Render)
			}
			selEnd = len(lines)
		}
	}
	bh := min(len(lines)+2, max(avail-strings.Count(top, "\n"), 3))
	return top + components.Box(t, "Performance", strings.Join(windowLines(lines, selStart, max(selEnd, selStart+1), bh-2), "\n"), w, bh)
}

// PerfPlan previews changing one performance setting.
func PerfPlan(r perfRow, next string) core.ActionPlan {
	p := core.ActionPlan{
		Title:       r.card + ": " + r.label(next),
		WhatHappens: fmt.Sprintf("%s changes from %s to %s, in the system's own setting (%s).", r.title, r.label(r.cur), r.label(next), r.where),
		Why:         r.desc,
		WhatChanges: []string{r.title + ": " + r.label(next)},
		Safety:      "This is the same setting the system's own Settings change.",
		Reversible:  "Yes: choose " + r.label(r.cur) + " again here or in " + r.where + ".",
		Available:   true,
	}
	if slices.Contains(r.chips, "needs a restart") {
		p.WhatChanges = append(p.WhatChanges, "It applies after a restart.")
	}
	return p
}
