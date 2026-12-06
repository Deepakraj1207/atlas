package screens

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/components"
)

// This file holds System's Schedule tab.

// CapturesInput is true while the schedule chooser is open: it needs
// every key, including the ones that usually switch sections.
func (s *System) CapturesInput() bool { return s.choosing || s.searching }

func (s *System) moreSubtitle(ctx Context) string {
	return "Let ATLAS look for updates and things to tidy on its own"
}

// moreHints returns the keys for the new tabs, or nil for the others.
func (s *System) moreHints(ctx Context) []components.KeyHint {
	switch {
	case s.choosing:
		return []components.KeyHint{{Key: "↑/↓", Desc: "choose"}, {Key: "enter", Desc: "continue…"}, {Key: "esc", Desc: "cancel"}}
	}
	var h []components.KeyHint
	switch s.tab {
	case SysSchedule:
		h = append(h, components.KeyHint{Key: "↑/↓", Desc: "choose"}, components.KeyHint{Key: "enter", Desc: "change…"}, components.KeyHint{Key: "s", Desc: "read again"})
	default:
		return nil
	}
	return h
}

// --- Schedule -----------------------------------------------------------------

var scheduleChoices = []struct{ every, label string }{
	{"daily", "Every day"}, {"weekly", "Every week"}, {"monthly", "Every month"}, {"", "Don't run it on its own"},
}

func (s *System) scheduleKey(k string, ctx Context) tea.Cmd {
	r := ctx.Data.Schedule
	n := 0
	if r != nil {
		n = len(r.Tasks)
	}
	moveIdx(&s.schedIdx, k, n)
	switch k {
	case "s", "f5":
		return send(RefreshScheduleMsg{})
	case "enter", " ":
		if r != nil && r.Supported && n > 0 {
			s.choosing = true
			cur := r.Tasks[clampIdx(s.schedIdx, n)].Every
			s.choice = 1 // weekly suits most people
			for i, c := range scheduleChoices {
				if c.every == cur && cur != "" {
					s.choice = i
				}
			}
		}
	}
	return nil
}

func (s *System) chooseKey(k string, ctx Context) tea.Cmd {
	switch k {
	case "esc", "q":
		s.choosing = false
	case "up", "k":
		s.choice = max(s.choice-1, 0)
	case "down", "j":
		s.choice = min(s.choice+1, len(scheduleChoices)-1)
	case "enter", " ":
		s.choosing = false
		r := ctx.Data.Schedule
		if r == nil || len(r.Tasks) == 0 {
			return nil
		}
		task := r.Tasks[clampIdx(s.schedIdx, len(r.Tasks))]
		every := scheduleChoices[s.choice].every
		if every == task.Every {
			return nil
		}
		return send(ShowActionPreviewMsg{Plan: SchedulePlan(ctx, task, every), Confirm: SetScheduleMsg{Job: task.Job, Every: every}})
	}
	return nil
}

func everyText(every string) string {
	for _, c := range scheduleChoices {
		if c.every == every && every != "" {
			return c.label
		}
	}
	if every == "custom" {
		return "Set up outside ATLAS"
	}
	return "Not scheduled"
}

func (s *System) scheduleView(ctx Context, w, avail int) string {
	t := ctx.Theme
	d := ctx.Data
	r := d.Schedule
	switch {
	case !d.ScheduleAvailable:
		return components.ErrorState{Title: "Scheduling is unavailable", Summary: "ATLAS couldn't find its own program file to schedule."}.Render(t, w)
	case d.ScheduleErr != "" && r == nil:
		return components.ErrorState{Title: "Couldn't read the schedule", Details: d.ScheduleErr, ShowDetails: ctx.Advanced(), Hint: "Press s to try again."}.Render(t, w)
	case r == nil:
		return t.Muted.Render("Reading…")
	case !r.Supported:
		return components.EmptyState{Title: "Can't schedule jobs here", Message: r.Note}.Render(t, w)
	}
	s.schedIdx = clampIdx(s.schedIdx, len(r.Tasks))
	var lines []string
	selStart, selEnd := 0, 0
	for i, task := range r.Tasks {
		prefix, style := "  ", t.Body.Render
		if i == s.schedIdx {
			prefix, style = t.Accent.Render("› "), t.Accent.Bold(true).Render
			selStart = len(lines)
		}
		state := t.Subtle.Render(everyText(task.Every))
		if task.Every != "" {
			state = t.Success.Render(everyText(task.Every))
		}
		lines = append(lines, components.Truncate(prefix+style(task.Title)+"  "+state, w-4))
		var when []string
		if task.NextRun != "" {
			when = append(when, "next "+task.NextRun)
		}
		if task.LastRun != "" {
			when = append(when, "last ran "+task.LastRun)
		}
		if len(when) > 0 {
			lines = append(lines, "    "+t.Muted.Render(components.Truncate(strings.Join(when, " · "), w-8)))
		}
		if i == s.schedIdx {
			if s.choosing {
				for j, c := range scheduleChoices {
					mark := "  ○ "
					st := t.Body.Render
					if j == s.choice {
						mark, st = t.Accent.Render("  ● "), t.Accent.Bold(true).Render
					}
					lines = append(lines, "    "+mark+st(c.label))
				}
			}
			if ctx.Advanced() && task.Where != "" {
				lines = append(lines, "    "+t.Subtle.Render(components.Truncate(task.Where, w-8)))
			}
			selEnd = len(lines)
		}
	}
	lines = append(lines, "", t.Subtle.Render(components.Wrap("Jobs only look and record: what they find waits here and in the Log tab. Nothing is installed, updated or removed without you.", w-4)))
	bh := min(strings.Count(strings.Join(lines, "\n"), "\n")+3, max(avail, 3))
	return components.Box(t, "Scheduled jobs", strings.Join(windowLines(lines, selStart, max(selEnd, selStart+1), bh-2), "\n"), w, bh)
}

// SchedulePlan previews scheduling a job or removing its schedule.
func SchedulePlan(ctx Context, task core.ScheduledTask, every string) core.ActionPlan {
	windows := strings.HasPrefix(ctx.Platform, "windows")
	p := core.ActionPlan{Available: true, Reversible: "Yes: choose \"Don't run it on its own\" here."}
	if every == "" {
		p.Title = "Stop running \"" + task.Title + "\" on its own"
		p.WhatHappens = "ATLAS removes its scheduled job from the system's scheduler."
		p.WhatChanges = []string{"The job won't run by itself any more"}
		p.Why = "You can still run it any time from ATLAS."
		p.Safety = "Safe. Only ATLAS's own job is removed."
		p.Reversible = "Yes: schedule it again here."
		return p
	}
	p.Title = "Run \"" + task.Title + "\" " + strings.ToLower(everyText(every))
	p.Why = "So the information in ATLAS stays current without you starting it."
	p.WhatChanges = []string{"A scheduled job runs ATLAS " + strings.ToLower(everyText(every)) + " in the background"}
	p.Safety = "Safe. The job only looks and records; it never installs, updates or removes anything. It runs as you, without administrator rights."
	if windows {
		p.WhatHappens = "ATLAS adds a task to Task Scheduler (in an ATLAS folder) that starts \"atlas -run " + string(task.Job) + "\" around 12:37, as you. If the computer was off then, it runs soon after it's back on. A window may flash briefly when it starts."
		p.Technical = []string{"schtasks /Create /TN ATLAS\\" + string(task.Job) + " /XML (a " + every + " trigger; powershell.exe runs atlas -run " + string(task.Job) + ")"}
	} else {
		p.WhatHappens = "ATLAS adds a systemd timer for your account that runs \"atlas -run " + string(task.Job) + "\". If the computer was off, it runs soon after it's back on."
		p.Technical = []string{"~/.config/systemd/user/atlas-" + string(task.Job) + ".timer (OnCalendar=" + every + ")"}
	}
	return p
}

// SysTabName is a System tab's name (for tests).
func SysTabName(i int) string { return sysTabs[i] }
