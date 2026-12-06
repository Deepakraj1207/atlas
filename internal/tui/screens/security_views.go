package screens

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/components"
	"github.com/deepakraj1207/atlas/internal/tui/nav"
	"github.com/deepakraj1207/atlas/internal/tui/theme"
)

// The Privacy & Security overview, Tracking and Auto-starts tabs, after
// StellarHub's privacy module.

// --- Overview -------------------------------------------------------------------

// findings is what the overview lists, and the checks that passed.
func (s *Security) findings(ctx Context) ([]core.PrivacyFinding, []string) {
	return core.PrivacyFindings(ctx.Data.Security, ctx.Data.Autostarts)
}

// safeFixes are the tracking settings "Fix what is safe" turns off.
func safeFixes(fs []core.PrivacyFinding) []core.Tweak {
	var out []core.Tweak
	for _, f := range fs {
		out = append(out, f.Fix...)
	}
	return out
}

func (s *Security) overviewKey(k string, ctx Context) tea.Cmd {
	fs, _ := s.findings(ctx)
	moveIdx(&s.ovIdx, k, len(fs))
	switch k {
	case "p":
		s.showPassed = !s.showPassed
	case "f":
		if fix := safeFixes(fs); len(fix) > 0 {
			return send(ShowActionPreviewMsg{Plan: FixTrackingPlan(fix), Confirm: SetTweaksMsg{Tweaks: fix}})
		}
		return send(StatusMsg{Status: components.Status{Text: "Nothing can be fixed automatically; open each finding to see what to do."}})
	case "enter":
		if len(fs) > 0 {
			f := fs[clampIdx(s.ovIdx, len(fs))]
			return send(NavigateMsg{Section: nav.PrivacySecurity, Tab: f.Tab})
		}
	}
	return nil
}

func (s *Security) overviewHints(ctx Context) []components.KeyHint {
	fs, _ := s.findings(ctx)
	var h []components.KeyHint
	if len(fs) > 0 {
		h = append(h, components.KeyHint{Key: "enter", Desc: "open its tab"})
	}
	if n := len(safeFixes(fs)); n > 0 {
		h = append(h, components.KeyHint{Key: "f", Desc: fmt.Sprintf("fix what is safe (%d)…", n)})
	}
	return append(h, components.KeyHint{Key: "p", Desc: "checks passed"}, components.KeyHint{Key: "s", Desc: "check again"})
}

// gauge is the score as 20 cells.
func gauge(t theme.Theme, score int) string {
	lit := score * 20 / 100
	style := t.Success
	switch {
	case score < 55:
		style = t.Danger
	case score < 75:
		style = t.Warning
	}
	return style.Render(strings.Repeat("■", lit)) + t.Subtle.Render(strings.Repeat("□", 20-lit))
}

func (s *Security) overviewView(ctx Context, w, avail int) string {
	t := ctx.Theme
	d := ctx.Data
	fs, passed := s.findings(ctx)
	checking := d.Security == nil && d.SecurityErr == "" && !d.SecurityWaiting
	var head []string
	switch {
	case d.Security == nil && d.Autostarts == nil:
		title, sub := "Checking your PC…", "Read-only: nothing changes while ATLAS looks."
		if d.SecurityErr != "" || d.SecurityWaiting {
			title = "Not checked yet"
		}
		if d.SecurityWaiting {
			sub = "Press s to check. Read-only: nothing changes while ATLAS looks."
		}
		head = append(head, t.Title.Render(title), t.Muted.Render(sub))
	default:
		score := core.PrivacyScore(fs)
		label := "Protection level, out of 100"
		verdict := core.PrivacyVerdict(score)
		if checking || d.CheckingAutostarts && d.Autostarts == nil {
			label, verdict = "checking…", "Checking your PC…"
		}
		sub := "Everything ATLAS checked is fine. Nothing to do."
		if n := len(safeFixes(fs)); n == 1 {
			sub = "1 fix can be applied safely, and undone. Press f."
		} else if n > 1 {
			sub = fmt.Sprintf("%d fixes can be applied safely, and undone. Press f.", n)
		} else if len(fs) > 0 {
			sub = "Nothing can be fixed automatically; open each one to see what to do."
		}
		head = append(head,
			t.Title.Render(fmt.Sprintf("%3d", score))+"  "+t.Title.Render(verdict),
			"     "+gauge(t, score)+"  "+t.Muted.Render(label),
			"     "+t.Muted.Render(components.Truncate(sub, max(w-5, 10))))
	}
	top := strings.Join(head, "\n") + "\n\n"
	inner := max(w-4, 20)
	var lines []string
	selStart, selEnd := 0, 0
	s.ovIdx = clampIdx(s.ovIdx, len(fs))
	for i, f := range fs {
		sel := i == s.ovIdx
		prefix, style := "  ", t.Body.Render
		if sel {
			prefix, style = t.Accent.Render("› "), t.Accent.Bold(true).Render
			selStart = len(lines)
		}
		tab := t.Subtle.Render(f.Tab)
		room := inner - lipgloss.Width(prefix) - 2 - lipgloss.Width(tab) - 2
		lines = append(lines, prefix+stateMark(t, f.Severity)+" "+components.PadRight(style(components.Truncate(f.Title, room)), room)+"  "+tab)
		if sel {
			for _, l := range strings.Split(components.Wrap(f.Desc, max(inner-6, 10)), "\n") {
				lines = append(lines, "    "+t.Muted.Render(l))
			}
			selEnd = len(lines)
		}
	}
	pending := func(what, errText string, busy bool) {
		switch {
		case errText != "":
			lines = append(lines, "  "+t.Warning.Render("! ")+t.Body.Render(what)+"  "+t.Muted.Render(components.Truncate("Couldn't read: "+errText, max(inner-lipgloss.Width(what)-6, 10))))
		case busy:
			lines = append(lines, "  "+t.Subtle.Render("… Checking: "+what))
		}
	}
	if d.Security == nil {
		pending("protection, permissions, network and tracking", d.SecurityErr, d.SecurityErr == "")
	}
	if d.Autostarts == nil {
		pending("auto-starts", d.AutostartsErr, d.AutostartsErr == "")
	}
	if len(fs) == 0 && d.Security != nil && d.Autostarts != nil {
		lines = append(lines, "  "+t.Success.Render("✓ ")+t.Body.Render("Everything is fine")+"  "+
			t.Muted.Render("No problems in protection, permissions, network, tracking or auto-starts."))
	}
	if len(passed) > 0 {
		lines = append(lines, "", "  "+t.Success.Render("✓ ")+t.Muted.Render(components.Plural(len(passed), "check")+" passed")+
			t.Subtle.Render(map[bool]string{true: "  (p hides them)", false: "  (p shows them)"}[s.showPassed]))
		if s.showPassed {
			for _, p := range passed {
				lines = append(lines, "    "+t.Subtle.Render(components.Truncate("✓ "+p, inner-4)))
			}
		}
	}
	bh := min(len(lines)+2, max(avail-strings.Count(top, "\n"), 3))
	return top + components.Box(t, "What ATLAS found", strings.Join(windowLines(lines, selStart, max(selEnd, selStart+1), bh-2), "\n"), w, bh)
}

// FixTrackingPlan previews turning off the tracking settings that share
// more than needed.
func FixTrackingPlan(ts []core.Tweak) core.ActionPlan {
	var names, where []string
	admin := false
	for _, t := range ts {
		names = append(names, "Turn off: "+t.Title)
		where = append(where, t.Title+": "+t.Where)
		admin = admin || t.Admin
	}
	p := core.ActionPlan{
		Title:       fmt.Sprintf("Fix what is safe (%d)", len(ts)),
		Available:   len(ts) > 0,
		Why:         "These Windows features share more than they need to. Turning them off doesn't break anything.",
		WhatChanges: names,
		WhatHappens: "ATLAS notes each setting's current value, then turns the feature off. It stops at the first one that fails.",
		Safety:      "Safe. They are your own privacy settings; nothing is deleted.",
		Reversible:  "Yes: turn any of them back on in Privacy & Security › Tracking.",
		Technical:   where,
	}
	if admin {
		p.Safety = "Safe. Some apply to everyone on this computer and need administrator rights; nothing is deleted."
	}
	return p
}

// trackingPlan previews turning a Windows feature off or back on.
func trackingPlan(ctx Context, tw core.Tweak, off bool, p core.ActionPlan) core.ActionPlan {
	if off {
		p.Title = "Turn off: " + tw.Title
		p.Why = tw.Explain
		p.WhatChanges = []string{tw.Title + " is turned off"}
		p.WhatHappens = "ATLAS notes the current value, then turns the feature off the way Settings does."
		p.Reversible = "Yes: turn it back on here and the noted value is put back."
	} else {
		p.Title = "Turn on: " + tw.Title
		p.Why = tw.Explain
		p.WhatChanges = []string{tw.Title + " is turned back on"}
		p.WhatHappens = "ATLAS puts back the value it noted when it turned the feature off, or Windows' own value if it never did."
		p.Reversible = "Yes: you can turn it off again here."
	}
	if tw.Note != "" {
		p.WhatChanges = append(p.WhatChanges, tw.Note)
	}
	if strings.HasPrefix(ctx.Platform, "windows") {
		p.Technical = append(p.Technical, "Some changes appear after you sign out and back in, or restart File Explorer.")
	}
	return p
}

// --- Tracking ---------------------------------------------------------------------

func (s *Security) trackingView(ctx Context, w, avail int) string {
	t := ctx.Theme
	ts := ctx.Data.Security.Tweaks
	s.privIdx = clampIdx(s.privIdx, len(ts))
	inner := w - 4
	nameW := 0
	for _, tw := range ts {
		nameW = max(nameW, lipgloss.Width(tw.Title))
	}
	nameW = min(nameW, inner/2)
	var lines []string
	selStart, selEnd := 0, 0
	section, sharing := "", 0
	more := func(text string, style func(...string) string) {
		for _, l := range strings.Split(components.Wrap(text, max(inner-6, 10)), "\n") {
			lines = append(lines, "    "+style(l))
		}
	}
	for i, tw := range ts {
		if tw.Section != section {
			if section != "" {
				lines = append(lines, "")
			}
			section = tw.Section
			lines = append(lines, t.Muted.Bold(true).Render(section))
		}
		on := !tw.Applied
		if on && tw.Recommend && tw.CanChange {
			sharing++
		}
		sel := i == s.privIdx
		prefix, style := "  ", t.Body.Render
		if sel {
			prefix, style = t.Accent.Render("› "), t.Accent.Bold(true).Render
			selStart = len(lines)
		}
		state := t.Success.Render("Off")
		switch {
		case on && tw.Recommend:
			state = t.Warning.Render("On ")
		case on:
			state = t.Muted.Render("On ")
		}
		extra := ""
		switch {
		case !tw.CanChange && strings.Contains(tw.Note, "organization"):
			extra = t.Subtle.Render(" · managed by your organization")
		case !tw.CanChange:
			extra = t.Subtle.Render(" · needs administrator")
		case on && tw.Recommend:
			extra = t.Subtle.Render(" · recommended off")
		}
		lines = append(lines, components.Truncate(prefix+style(components.PadRight(components.Truncate(tw.Title, nameW), nameW))+"  "+state+extra, inner))
		if sel {
			more(tw.Explain, t.Muted.Render)
			switch {
			case !tw.CanChange:
				more(tw.Note, t.Subtle.Render)
			case on:
				more("Space turns it off. Nothing changes until you confirm.", t.Accent.Render)
			default:
				more("Space turns it back on.", t.Accent.Render)
			}
			if tw.CanChange && tw.Note != "" {
				more(tw.Note, t.Subtle.Render)
			}
			if ctx.Advanced() {
				more(tw.Where, t.Subtle.Render)
			}
			selEnd = len(lines)
		}
	}
	title := "Windows shares only what it needs"
	if sharing > 0 {
		title = fmt.Sprintf("Windows privacy settings · %s sharing more than needed", components.Plural(sharing, "setting"))
	}
	bh := min(len(lines)+2, max(avail, 3))
	return components.Box(t, title, strings.Join(windowLines(lines, selStart, max(selEnd, selStart+1), bh-2), "\n"), w, bh)
}

// --- Auto-starts ------------------------------------------------------------------

var autostartKinds = map[string]string{
	"task": "Scheduled task", "service": "Service", "run": "Run entry", "hook": "Sign-in hook", "ext": "Browser extension",
	"unit": "systemd unit", "cron": "cron job", "autostart": "Autostart entry", "preload": "Preloaded library",
}

func (s *Security) autostartRows(ctx Context) []core.Autostart {
	r := ctx.Data.Autostarts
	if r == nil {
		return nil
	}
	if !s.onlyRisky {
		return r.Items
	}
	var out []core.Autostart
	for _, a := range r.Items {
		if a.Risk != core.RiskLow {
			out = append(out, a)
		}
	}
	return out
}

func (s *Security) autostartKey(k string, ctx Context) tea.Cmd {
	rows := s.autostartRows(ctx)
	moveIdx(&s.autoIdx, k, len(rows))
	switch k {
	case "v":
		s.onlyRisky = !s.onlyRisky
		s.autoIdx = 0
	case " ", "enter":
		if len(rows) == 0 {
			return nil
		}
		a := rows[clampIdx(s.autoIdx, len(rows))]
		if !a.CanToggle {
			return send(StatusMsg{Status: components.Status{Text: a.Name + ": " + a.Note, Kind: components.StatusWarning}})
		}
		return send(ShowActionPreviewMsg{Plan: AutostartPlan(a, !a.Enabled), Confirm: SetAutostartMsg{Item: a, On: !a.Enabled}})
	}
	return nil
}

func (s *Security) autostartHints(ctx Context) []components.KeyHint {
	var h []components.KeyHint
	if rows := s.autostartRows(ctx); len(rows) > 0 {
		if a := rows[clampIdx(s.autoIdx, len(rows))]; a.CanToggle {
			h = append(h, components.KeyHint{Key: "space", Desc: map[bool]string{true: "turn off…", false: "turn on…"}[a.Enabled]})
		}
	}
	return append(h, components.KeyHint{Key: "v", Desc: map[bool]string{true: "show everything", false: "only worth a look"}[s.onlyRisky]},
		components.KeyHint{Key: "s", Desc: "check again"})
}

func riskMark(t theme.Theme, r core.Risk) string {
	switch r {
	case core.RiskHigh:
		return t.Danger.Render("✗")
	case core.RiskMedium:
		return t.Warning.Render("!")
	}
	return t.Success.Render("✓")
}

func (s *Security) autostartView(ctx Context, w, avail int) string {
	t := ctx.Theme
	d := ctx.Data
	r := d.Autostarts
	switch {
	case d.AutostartsErr != "" && r == nil:
		return components.ErrorState{Title: "Couldn't check the auto-starts", Details: d.AutostartsErr, ShowDetails: ctx.Advanced(), Hint: "Press s to try again."}.Render(t, w)
	case r == nil:
		return t.Muted.Render("Reading scheduled tasks, services, the registry and browser extensions… this can take a minute.")
	}
	rows := s.autostartRows(ctx)
	s.autoIdx = clampIdx(s.autoIdx, len(rows))
	hi, med := 0, 0
	for _, a := range r.Items {
		switch a.Risk {
		case core.RiskHigh:
			hi++
		case core.RiskMedium:
			med++
		}
	}
	sum := components.Plural(len(r.Items), "item")
	if hi > 0 {
		sum += " · " + t.Danger.Render(fmt.Sprintf("%d suspicious", hi))
	}
	if med > 0 {
		sum += " · " + t.Warning.Render(fmt.Sprintf("%d worth a look", med))
	}
	if hi == 0 {
		sum += " · " + t.Success.Render("nothing suspicious")
	}
	sum += t.Subtle.Render(" · checked " + components.HumanTime(r.At, ctx.Now))
	top := components.Truncate(sum, w) + "\n"
	inner := max(w-4, 20)
	nameW := 0
	for _, a := range rows {
		nameW = max(nameW, lipgloss.Width(a.Name))
	}
	nameW = min(nameW, inner/3)
	var lines []string
	selStart, selEnd := 0, 0
	more := func(text string, style func(...string) string) {
		for _, l := range strings.Split(components.Wrap(text, max(inner-6, 10)), "\n") {
			lines = append(lines, "    "+style(l))
		}
	}
	for i, a := range rows {
		sel := i == s.autoIdx
		prefix, style := "  ", t.Body.Render
		if sel {
			prefix, style = t.Accent.Render("› "), t.Accent.Bold(true).Render
			selStart = len(lines)
		}
		kind := autostartKinds[a.Kind]
		state := ""
		if !a.Enabled {
			state = t.Subtle.Render(" · off")
		}
		lines = append(lines, components.Truncate(prefix+riskMark(t, a.Risk)+" "+style(components.PadRight(components.Truncate(a.Name, nameW), nameW))+"  "+
			t.Muted.Render(kind)+t.Subtle.Render(" · "+a.Trigger)+state, inner))
		if sel {
			if len(a.Why) > 0 {
				more(strings.Join(a.Why, ". ")+".", t.Warning.Render)
			}
			who := a.Publisher
			switch {
			case a.Missing:
				who = "its file is missing"
			case who == "" && a.Kind != "ext":
				who = "unknown publisher"
			}
			if a.Signature == "valid" {
				who += ", digitally signed"
			}
			if who != "" {
				more("From: "+who, t.Muted.Render)
			}
			if a.Command != "" {
				more("Runs: "+a.Command, t.Subtle.Render)
			}
			if a.User != "" {
				more("For: "+a.User, t.Subtle.Render)
			}
			if a.CanToggle {
				more(map[bool]string{true: "Space turns it off. Nothing changes until you confirm.", false: "Space turns it back on."}[a.Enabled], t.Accent.Render)
			} else if a.Note != "" {
				more(a.Note, t.Subtle.Render)
			}
			if ctx.Advanced() {
				more(a.Where, t.Subtle.Render)
			}
			selEnd = len(lines)
		}
	}
	if len(rows) == 0 {
		msg := "Nothing starts by itself outside the usual places."
		if s.onlyRisky {
			msg = "Nothing looks odd. Press v to show everything."
		}
		lines = append(lines, "  "+t.Subtle.Render(msg))
	}
	tail := ""
	if len(r.Problems) > 0 {
		msg := "! Some places couldn't be read"
		if ctx.Advanced() {
			msg = "! " + strings.Join(r.Problems, "; ")
		} else {
			msg += " (Advanced mode shows why)"
		}
		tail = "\n" + t.Warning.Render(components.Truncate(msg, w))
	}
	box := "Starts by itself"
	if s.onlyRisky {
		box = "Worth a look"
	}
	bh := min(len(lines)+2, max(avail-1-strings.Count(tail, "\n"), 3))
	return top + components.Box(t, box, strings.Join(windowLines(lines, selStart, max(selEnd, selStart+1), bh-2), "\n"), w, bh) + tail
}

// AutostartPlan previews turning an auto-start off or back on.
func AutostartPlan(a core.Autostart, on bool) core.ActionPlan {
	what := autostartKinds[a.Kind]
	p := core.ActionPlan{
		Available:      a.CanToggle,
		Unavailability: a.Note,
		Why:            strings.Join(a.Why, ". "),
		Technical:      []string{what + ": " + a.Where, "Runs: " + a.Command},
		Safety:         "Safe. Nothing is deleted: the " + strings.ToLower(what) + " stays, it just doesn't run.",
	}
	if on {
		p.Title = "Turn on: " + a.Name
		p.WhatChanges = []string{a.Name + " runs again " + strings.ToLower(a.Trigger)}
		p.WhatHappens = "ATLAS turns the " + strings.ToLower(what) + " back on."
		p.Reversible = "Yes: turn it off again here."
		p.Safety = "It will run again by itself."
	} else {
		p.Title = "Turn off: " + a.Name
		p.WhatChanges = []string{a.Name + " no longer runs by itself", "The program it starts stays installed"}
		p.WhatHappens = "ATLAS turns the " + strings.ToLower(what) + " off, the same as Task Scheduler's Disable."
		if a.Kind == "unit" {
			p.WhatHappens = "ATLAS runs systemctl --user disable on it."
		}
		p.Reversible = "Yes: turn it back on here at any time."
	}
	if p.Why == "" {
		p.Why = "You chose to change whether it starts by itself."
	}
	return p
}
