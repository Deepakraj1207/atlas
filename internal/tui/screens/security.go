package screens

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/components"
	"github.com/deepakraj1207/atlas/internal/tui/theme"
)

// Security is one of the security tabs: how well the computer is
// protected, which apps used the camera, microphone or location, what is
// open to other computers, privacy settings, and preinstalled apps and
// ads. Checking changes nothing; every setting and removal is previewed
// and recorded.
type Security struct {
	tab                     int
	secIdx, privIdx, debIdx int
	ovIdx, autoIdx          int
	// showPassed opens the overview's list of checks that passed;
	// onlyRisky hides the auto-starts with nothing odd about them.
	showPassed, onlyRisky bool
}

const (
	SecOverview = iota
	SecApps
	SecProtection
	SecNetwork
	SecPrivacy
	SecAutostarts
	SecDebloat
)

var secTabs = []string{"Overview", "App permissions", "Protection", "Network", "Tracking", "Auto-starts", "Debloat"}

// NewSecurity creates one of the security tabs (SecOverview …
// SecDebloat), which a module shows as one of its tabs.
func NewSecurity(tab int) *Security { return &Security{tab: tab} }

// checks reports whether this tab shows results of the security checks.
func (s *Security) checks() bool {
	return s.tab == SecApps || s.tab == SecProtection || s.tab == SecNetwork
}

// SelfScrolling: each tab fits itself to the height.
func (s *Security) SelfScrolling() bool { return true }

// Tab is which tab this is: SecOverview … SecDebloat.
func (s *Security) Tab() int { return s.tab }

// Update handles keys.
func (s *Security) Update(msg tea.Msg, ctx Context) (Screen, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return s, nil
	}
	k := key.String()
	switch k {
	case "s", "f5":
		switch s.tab {
		case SecDebloat:
			return s, send(RefreshDebloatMsg{})
		case SecAutostarts:
			return s, send(RefreshAutostartsMsg{})
		case SecOverview:
			return s, tea.Batch(send(RefreshSecurityMsg{}), send(RefreshAutostartsMsg{}))
		}
		return s, send(RefreshSecurityMsg{})
	}
	switch s.tab {
	case SecOverview:
		return s, s.overviewKey(k, ctx)
	case SecAutostarts:
		return s, s.autostartKey(k, ctx)
	case SecApps, SecProtection, SecNetwork:
		moveIdx(&s.secIdx, k, len(s.checkRows(ctx)))
	case SecPrivacy:
		var ts []core.Tweak
		if r := ctx.Data.Security; r != nil {
			ts = r.Tweaks
		}
		moveIdx(&s.privIdx, k, len(ts))
		if (k == " " || k == "enter") && len(ts) > 0 {
			return s, tweakRequest(ctx, ts[clampIdx(s.privIdx, len(ts))])
		}
	case SecDebloat:
		rows := s.debloatRows(ctx)
		moveIdx(&s.debIdx, k, len(rows))
		if (k == " " || k == "enter") && len(rows) > 0 {
			r := rows[clampIdx(s.debIdx, len(rows))]
			if r.tweak != nil {
				return s, tweakRequest(ctx, *r.tweak)
			}
			if r.app != nil && r.app.CanRemove {
				return s, send(ShowActionPreviewMsg{Plan: RemoveAppPlan(*r.app), Confirm: RemoveAppMsg{App: *r.app}})
			}
		}
	}
	return s, nil
}

// moveIdx moves a list selection with the usual keys.
func moveIdx(idx *int, k string, n int) {
	switch k {
	case "up", "k":
		*idx = max(*idx-1, 0)
	case "down", "j":
		*idx = min(*idx+1, max(n-1, 0))
	case "home", "g":
		*idx = 0
	case "end", "G":
		*idx = max(n-1, 0)
	case "pgdown", "ctrl+d":
		*idx = min(*idx+10, max(n-1, 0))
	case "pgup", "ctrl+u":
		*idx = max(*idx-10, 0)
	}
}

func clampIdx(i, n int) int { return min(max(i, 0), max(n-1, 0)) }

func tweakRequest(ctx Context, t core.Tweak) tea.Cmd {
	if !t.CanChange {
		return send(StatusMsg{Status: components.Status{Text: t.Title + ": " + t.Note, Kind: components.StatusWarning}})
	}
	return send(ShowActionPreviewMsg{Plan: TweakPlan(ctx, t, !t.Applied), Confirm: SetTweakMsg{Tweak: t, Apply: !t.Applied}})
}

// Hints lists the keys for the open tab.
func (s *Security) Hints(ctx Context) []components.KeyHint {
	h := []components.KeyHint{{Key: "↑/↓", Desc: "choose"}}
	switch s.tab {
	case SecOverview:
		return append(h, s.overviewHints(ctx)...)
	case SecAutostarts:
		return append(h, s.autostartHints(ctx)...)
	case SecPrivacy:
		if r := ctx.Data.Security; r != nil && len(r.Tweaks) > 0 {
			t := r.Tweaks[clampIdx(s.privIdx, len(r.Tweaks))]
			if t.CanChange {
				h = append(h, components.KeyHint{Key: "space", Desc: tweakVerb(t)})
			}
		}
	case SecDebloat:
		rows := s.debloatRows(ctx)
		if len(rows) > 0 {
			r := rows[clampIdx(s.debIdx, len(rows))]
			switch {
			case r.tweak != nil && r.tweak.CanChange:
				h = append(h, components.KeyHint{Key: "space", Desc: tweakVerb(*r.tweak)})
			case r.app != nil && r.app.CanRemove:
				h = append(h, components.KeyHint{Key: "enter", Desc: "remove…"})
			}
		}
	}
	return append(h, components.KeyHint{Key: "s", Desc: "check again"})
}

// tweakVerb is what space does to a setting.
func tweakVerb(t core.Tweak) string {
	switch {
	case t.Tracking && t.Applied:
		return "turn on…"
	case t.Tracking:
		return "turn off…"
	case t.Applied:
		return "undo…"
	}
	return "turn on…"
}

// View renders the open tab.
func (s *Security) View(ctx Context) string {
	t := ctx.Theme
	w := ctx.Width()
	var sub string
	switch s.tab {
	case SecOverview:
		sub = "Every tab's findings in one place, with a score. Checking changes nothing"
	case SecProtection:
		sub = securitySubtitle(ctx)
	case SecApps:
		sub = "Apps that used the camera, microphone or location"
	case SecNetwork:
		sub = "What other computers can reach on this one"
	case SecPrivacy:
		sub = "Settings that share less about you. Each one can be undone"
		if r := ctx.Data.Security; r != nil && len(r.Tweaks) > 0 && r.Tweaks[0].Tracking {
			sub = "What Windows shares about you. Each one can be turned back on"
		}
	case SecAutostarts:
		sub = "What starts by itself outside the usual startup list, and how it looks"
	default:
		sub = "Preinstalled apps and adverts you can remove or turn off"
	}
	head := pageHead(ctx, secTabs[s.tab], sub, w) + "\n\n"
	avail := max(ctx.Height()-strings.Count(head, "\n"), 3)
	d := ctx.Data
	if !d.SecurityAvailable {
		return head + components.ErrorState{Title: "Security checks are unavailable", Summary: "ATLAS couldn't set them up."}.Render(t, w)
	}
	switch {
	case s.tab == SecOverview:
		return head + s.overviewView(ctx, w, avail)
	case s.tab == SecAutostarts:
		return head + s.autostartView(ctx, w, avail)
	case s.checks():
		return head + s.checksView(ctx, w, avail)
	case s.tab == SecPrivacy:
		return head + s.privacyView(ctx, w, avail)
	}
	return head + s.debloatView(ctx, w, avail)
}

// tabStrip names the tabs; when they don't fit, it shows a window around
// the open one with ‹ › marking more.
func tabStrip(t theme.Theme, names []string, cur, w int) string {
	render := func(from, to int) string {
		var parts []string
		if from > 0 {
			parts = append(parts, t.Subtle.Render("‹"))
		}
		for i := from; i < to; i++ {
			if i == cur {
				parts = append(parts, t.Accent.Bold(true).Render("["+names[i]+"]"))
			} else {
				parts = append(parts, t.Muted.Render(names[i]))
			}
		}
		if to < len(names) {
			parts = append(parts, t.Subtle.Render("›"))
		}
		return strings.Join(parts, "  ")
	}
	from, to := 0, len(names)
	for lipgloss.Width(render(from, to)) > w && to-from > 1 {
		// Drop the tab furthest from the open one.
		if cur-from > to-1-cur {
			from++
		} else {
			to--
		}
	}
	return components.Truncate(render(from, to), w)
}

// stateMark is a check's symbol in its colour.
func stateMark(t theme.Theme, st core.CheckState) string {
	switch st {
	case core.CheckGood:
		return t.Success.Render("✓")
	case core.CheckWarn:
		return t.Warning.Render("!")
	case core.CheckBad:
		return t.Danger.Render("✗")
	case core.CheckInfo:
		return t.Accent.Render("i")
	}
	return t.Subtle.Render("?")
}

func securitySubtitle(ctx Context) string {
	r := ctx.Data.Security
	if r == nil {
		return "How well this computer is protected. Checking changes nothing"
	}
	good, warn, bad := 0, 0, 0
	for _, c := range r.Checks {
		switch c.State {
		case core.CheckGood:
			good++
		case core.CheckWarn:
			warn++
		case core.CheckBad:
			bad++
		}
	}
	parts := []string{fmt.Sprintf("%d fine", good)}
	if warn > 0 {
		parts = append(parts, fmt.Sprintf("%d to look at", warn))
	}
	if bad > 0 {
		parts = append(parts, components.Plural(bad, "problem"))
	}
	return strings.Join(parts, " · ") + " · checked " + components.HumanTime(r.At, ctx.Now)
}

// secRow is one selectable line on the Security tab.
type secRow struct {
	check    *core.SecurityCheck
	use      *core.CapabilityUse
	listener *core.Listener
}

func (s *Security) checkRows(ctx Context) []secRow {
	r := ctx.Data.Security
	if r == nil {
		return nil
	}
	var rows []secRow
	switch s.tab {
	case SecProtection:
		for i := range r.Checks {
			if core.CheckArea(r.Checks[i].ID) == "protection" {
				rows = append(rows, secRow{check: &r.Checks[i]})
			}
		}
	case SecApps:
		for i := range r.Uses {
			rows = append(rows, secRow{use: &r.Uses[i]})
		}
	case SecNetwork:
		for i := range r.Checks {
			if core.CheckArea(r.Checks[i].ID) == "network" {
				rows = append(rows, secRow{check: &r.Checks[i]})
			}
		}
		for i := range r.Listeners {
			if r.Listeners[i].Public || ctx.Advanced() {
				rows = append(rows, secRow{listener: &r.Listeners[i]})
			}
		}
	}
	return rows
}

func (s *Security) checksView(ctx Context, w, avail int) string {
	t := ctx.Theme
	d := ctx.Data
	r := d.Security
	switch {
	case d.SecurityErr != "" && r == nil:
		return components.ErrorState{Title: "Couldn't run the checks", Details: d.SecurityErr, ShowDetails: ctx.Advanced(), Hint: "Press s to try again."}.Render(t, w)
	case r == nil && d.SecurityWaiting:
		return t.Title.Render("Not checked yet") + "\n" + t.Muted.Render("Press s to check. Checking changes nothing.")
	case r == nil:
		return t.Muted.Render("Checking… this takes a few seconds.")
	}
	rows := s.checkRows(ctx)
	s.secIdx = clampIdx(s.secIdx, len(rows))
	inner := max(w-4, 20)
	titleW := 0
	for _, c := range r.Checks {
		titleW = max(titleW, lipgloss.Width(c.Title))
	}
	titleW = min(titleW, inner/3)
	var lines []string
	selStart, selEnd := 0, 0
	more := func(text string, style func(...string) string) {
		for _, l := range strings.Split(components.Wrap(text, max(inner-6, 10)), "\n") {
			lines = append(lines, "    "+style(l))
		}
	}
	for i, row := range rows {
		sel := i == s.secIdx
		prefix, style := "  ", t.Body.Render
		if sel {
			prefix, style = t.Accent.Render("› "), t.Accent.Bold(true).Render
		}
		switch {
		case row.check != nil:
			c := row.check
			if sel {
				selStart = len(lines)
			}
			lines = append(lines, components.Truncate(prefix+stateMark(t, c.State)+" "+style(components.PadRight(components.Truncate(c.Title, titleW), titleW))+"  "+t.Muted.Render(c.Summary), inner))
			if sel {
				if c.Fix != "" {
					more(c.Fix, t.Accent.Render)
				}
				if ctx.Advanced() && c.Detail != "" {
					more(c.Detail, t.Subtle.Render)
				}
			}
		case row.use != nil:
			u := row.use
			if sel {
				selStart = len(lines)
			}
			when := t.Muted.Render("last used " + components.HumanTime(u.LastUsed, ctx.Now))
			if u.InUse {
				when = t.Warning.Render("in use now")
			} else if u.LastUsed.IsZero() {
				when = t.Muted.Render("used before")
			}
			lines = append(lines, components.Truncate(prefix+style(u.App)+"  "+t.Subtle.Render(u.Capability)+"  "+when, inner))
			if sel && strings.HasPrefix(ctx.Platform, "windows") {
				more("To stop an app using it, open Settings › Privacy & security › "+capitalise(u.Capability)+".", t.Subtle.Render)
			}
		case row.listener != nil:
			l := row.listener
			if sel {
				selStart = len(lines)
			}
			name := l.Process
			if name == "" {
				name = "a program ATLAS can't see"
			}
			what := core.PortName(l.Port)
			port := fmt.Sprintf("port %d", l.Port)
			if what != "" {
				port += " (" + what + ")"
			}
			reach := t.Warning.Render("other computers")
			if !l.Public {
				reach = t.Subtle.Render("this computer only")
			}
			lines = append(lines, components.Truncate(prefix+style(port)+"  "+t.Muted.Render(name)+"  "+reach, inner))
			if sel && ctx.Advanced() {
				more(fmt.Sprintf("%s %s, process %d", l.Proto, l.Address, l.PID), t.Subtle.Render)
			}
		}
		if sel {
			selEnd = len(lines)
		}
	}
	if len(rows) == 0 && s.tab == SecApps {
		lines = append(lines, t.Subtle.Render(noUses))
	}
	if s.tab == SecNetwork && !hasListener(rows) {
		lines = append(lines, "  "+t.Subtle.Render("Nothing accepts connections from other computers."))
	}
	tail := ""
	if len(r.Problems) > 0 {
		msg := "! Some checks couldn't run"
		if ctx.Advanced() {
			msg = "! " + strings.Join(r.Problems, "; ")
		} else {
			msg += " (Advanced mode shows why)"
		}
		tail = "\n" + t.Warning.Render(components.Truncate(msg, w))
	}
	bh := min(len(lines)+2, max(avail-strings.Count(tail, "\n"), 3))
	box := map[int]string{SecProtection: "Checks", SecApps: "Camera, microphone and location", SecNetwork: "Open to other computers"}[s.tab]
	if s.tab == SecNetwork && ctx.Advanced() {
		box = "Programs listening for connections"
	}
	return components.Box(t, box, strings.Join(windowLines(lines, selStart, max(selEnd, selStart+1), bh-2), "\n"), w, bh) + tail
}

const noUses = "No app has used them, as far as the system records."

func hasListener(rows []secRow) bool {
	for _, r := range rows {
		if r.listener != nil {
			return true
		}
	}
	return false
}

func capitalise(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// tweakLines renders settings as a list; sel is the selected index or -1.
func tweakLines(ctx Context, ts []core.Tweak, sel, inner int) (lines []string, selStart, selEnd int) {
	t := ctx.Theme
	more := func(text string, style func(...string) string) {
		for _, l := range strings.Split(components.Wrap(text, max(inner-6, 10)), "\n") {
			lines = append(lines, "    "+style(l))
		}
	}
	for i, tw := range ts {
		on := sel == i
		prefix, style := "  ", t.Body.Render
		if on {
			prefix, style = t.Accent.Render("› "), t.Accent.Bold(true).Render
			selStart = len(lines)
		}
		mark := t.Subtle.Render("○")
		state := ""
		if tw.Applied {
			mark, state = t.Success.Render("●"), t.Success.Render(" · done")
		}
		if !tw.CanChange {
			state += t.Subtle.Render(" · can't change here")
		}
		lines = append(lines, components.Truncate(prefix+mark+" "+style(tw.Title)+state, inner))
		if on {
			more(tw.Explain, t.Muted.Render)
			switch {
			case !tw.CanChange:
				more(tw.Note, t.Subtle.Render)
			case tw.Applied:
				more("Space puts it back as it was before.", t.Accent.Render)
			default:
				more("Space turns it on. Nothing changes until you confirm.", t.Accent.Render)
				if tw.Note != "" {
					more(tw.Note, t.Subtle.Render)
				}
			}
			if ctx.Advanced() {
				more(tw.Where, t.Subtle.Render)
			}
			selEnd = len(lines)
		}
	}
	return lines, selStart, selEnd
}

func (s *Security) privacyView(ctx Context, w, avail int) string {
	t := ctx.Theme
	d := ctx.Data
	r := d.Security
	switch {
	case d.SecurityErr != "" && r == nil:
		return components.ErrorState{Title: "Couldn't read the settings", Details: d.SecurityErr, ShowDetails: ctx.Advanced(), Hint: "Press s to try again."}.Render(t, w)
	case r == nil:
		return t.Muted.Render("Reading…")
	case len(r.Tweaks) == 0:
		return components.EmptyState{Title: "No privacy settings here", Message: "ATLAS doesn't know privacy settings for this desktop."}.Render(t, w)
	}
	if r.Tweaks[0].Tracking {
		return s.trackingView(ctx, w, avail)
	}
	if note, none := noneChangeable(r.Tweaks); none {
		return components.EmptyState{Title: "These settings can't be changed here", Message: note}.Render(t, w)
	}
	s.privIdx = clampIdx(s.privIdx, len(r.Tweaks))
	lines, a, b := tweakLines(ctx, r.Tweaks, s.privIdx, w-4)
	done := 0
	for _, tw := range r.Tweaks {
		if tw.Applied {
			done++
		}
	}
	bh := min(len(lines)+2, max(avail, 3))
	return components.Box(t, fmt.Sprintf("Privacy settings (%d of %d done)", done, len(r.Tweaks)), strings.Join(windowLines(lines, a, max(b, a+1), bh-2), "\n"), w, bh)
}

// noneChangeable reports whether no setting can be changed (for example on
// a desktop other than GNOME), with the reason.
func noneChangeable(ts []core.Tweak) (string, bool) {
	for _, t := range ts {
		if t.CanChange {
			return "", false
		}
	}
	note := ts[0].Note
	if note == "This desktop doesn't have this setting." {
		note = "ATLAS changes privacy settings through GNOME's settings, which aren't available in this session."
	}
	return note, true
}

// debRow is one selectable line on the Debloat tab.
type debRow struct {
	tweak *core.Tweak
	app   *core.BloatApp
}

func (s *Security) debloatRows(ctx Context) []debRow {
	r := ctx.Data.Debloat
	if r == nil {
		return nil
	}
	var rows []debRow
	for i := range r.Tweaks {
		rows = append(rows, debRow{tweak: &r.Tweaks[i]})
	}
	for i := range r.Apps {
		rows = append(rows, debRow{app: &r.Apps[i]})
	}
	return rows
}

func (s *Security) debloatView(ctx Context, w, avail int) string {
	t := ctx.Theme
	d := ctx.Data
	r := d.Debloat
	switch {
	case d.DebloatErr != "" && r == nil:
		return components.ErrorState{Title: "Couldn't list the apps", Details: d.DebloatErr, ShowDetails: ctx.Advanced(), Hint: "Press s to try again."}.Render(t, w)
	case r == nil:
		return t.Muted.Render("Looking at the installed apps…")
	case !r.Supported:
		return components.EmptyState{
			Title:   "Nothing to debloat here",
			Message: "Linux doesn't come with advertising apps. To remove software you don't use, see Program Remover and Cleanup.",
		}.Render(t, w)
	}
	rows := s.debloatRows(ctx)
	s.debIdx = clampIdx(s.debIdx, len(rows))
	inner := w - 4
	tl, a, b := tweakLines(ctx, r.Tweaks, s.debIdx, inner)
	lines := []string{t.Muted.Bold(true).Render("Adverts and suggestions")}
	lines = append(lines, tl...)
	a, b = a+1, b+1
	lines = append(lines, "", t.Muted.Bold(true).Render(fmt.Sprintf("Preinstalled apps (%d found)", len(r.Apps))))
	if len(r.Apps) == 0 {
		lines = append(lines, "  "+t.Subtle.Render("None of the usual preinstalled apps are here."))
	}
	nameW := 0
	for _, app := range r.Apps {
		nameW = max(nameW, lipgloss.Width(app.Name))
	}
	nameW = min(nameW, inner/3)
	for i, app := range r.Apps {
		sel := s.debIdx == len(r.Tweaks)+i
		prefix, style := "  ", t.Body.Render
		if sel {
			prefix, style = t.Accent.Render("› "), t.Accent.Bold(true).Render
			a = len(lines)
		}
		lines = append(lines, components.Truncate(prefix+style(components.PadRight(components.Truncate(app.Name, nameW), nameW))+"  "+t.Muted.Render(app.Why), inner))
		if sel {
			if app.CanRemove {
				lines = append(lines, "    "+t.Accent.Render(components.Truncate("Enter removes it for you; you'll see what changes first.", inner-4)))
			} else {
				lines = append(lines, "    "+t.Subtle.Render(components.Truncate("Can't be removed: "+app.Note, inner-4)))
			}
			if ctx.Advanced() {
				lines = append(lines, "    "+t.Subtle.Render(components.Truncate(app.Package, inner-4)))
			}
			b = len(lines)
		}
	}
	tail := ""
	if len(r.Problems) > 0 {
		tail = "\n" + t.Warning.Render(components.Truncate("! "+strings.Join(r.Problems, "; "), w))
	}
	bh := min(len(lines)+2, max(avail-strings.Count(tail, "\n"), 3))
	return components.Box(t, "Debloat", strings.Join(windowLines(lines, a, max(b, a+1), bh-2), "\n"), w, bh) + tail
}

// TweakPlan previews applying or undoing a privacy or ad setting.
func TweakPlan(ctx Context, tw core.Tweak, apply bool) core.ActionPlan {
	windows := strings.HasPrefix(ctx.Platform, "windows")
	p := core.ActionPlan{
		Available:      tw.CanChange,
		Unavailability: tw.Note,
		Technical:      []string{"Setting: " + tw.Where},
		Safety:         "Safe. It's a per-user setting; no administrator rights are used and nothing is deleted.",
	}
	if tw.Admin {
		p.Safety = "Safe. It changes the setting for everyone on this computer, so it needs administrator rights; nothing is deleted."
	}
	if tw.Tracking {
		return trackingPlan(ctx, tw, apply, p)
	}
	if apply {
		p.Title = tw.Title
		p.Why = tw.Explain
		p.WhatChanges = []string{tw.Explain}
		p.WhatHappens = "ATLAS notes the current value, then changes the setting for your account."
		p.Reversible = "Yes: choose it again here to put back exactly what was there."
		if tw.Note != "" {
			p.WhatChanges = append(p.WhatChanges, tw.Note)
		}
	} else {
		p.Title = "Undo: " + tw.Title
		p.Why = "This puts the setting back as it was before ATLAS changed it."
		p.WhatChanges = []string{"The setting goes back to its earlier value"}
		p.WhatHappens = "ATLAS restores the value it noted when the setting was changed (or Windows' default if it never noted one)."
		if !windows {
			p.WhatHappens = "ATLAS restores the value it noted when the setting was changed (or the desktop's default)."
		}
		p.Reversible = "Yes: you can turn it on again here."
	}
	if windows {
		p.Technical = append(p.Technical, "Some changes appear after you sign out and back in, or restart File Explorer.")
	}
	return p
}

// RemoveAppPlan previews removing a preinstalled app.
func RemoveAppPlan(a core.BloatApp) core.ActionPlan {
	return core.ActionPlan{
		Title:          "Remove " + a.Name,
		Destructive:    true,
		Available:      a.CanRemove,
		Unavailability: a.Note,
		WhatHappens:    "Windows removes " + a.Name + " for your account, the same as choosing Uninstall in Start.",
		Why:            a.Why,
		WhatChanges:    []string{a.Name + " is removed for you", "Other people who use this computer keep it"},
		Safety:         "It's a Microsoft Store app, not part of Windows itself. Its own saved data is removed with it.",
		Reversible:     "Yes: install it again from the Microsoft Store.",
		Technical:      []string{"Remove-AppxPackage -Package " + a.Package, "Store link: " + a.StoreURL},
	}
}

var (
	_ Screen        = (*Security)(nil)
	_ SelfScrolling = (*Security)(nil)
)
