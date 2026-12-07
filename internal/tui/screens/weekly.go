package screens

import (
	"fmt"
	"runtime"
	"strings"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/components"
	"github.com/deepakraj1207/atlas/internal/tui/nav"
	"github.com/deepakraj1207/atlas/internal/tui/theme"
)

// The weekly report's sheet and texts are StellarHub's (ui/js/weekly.js,
// GPL-3.0): the lines, the health line, the one tip with its button, and
// "Don't send weekly reports".

// WeeklyView is what the screens know about the weekly report.
type WeeklyView struct {
	Available bool
	// On is Scheduled Tasks › Notifications' Weekly report switch.
	On bool
	// Latest is the last report, if any.
	Latest *core.WeeklyReport
}

type (
	// OpenWeeklyMsg opens the last report (Home › Recently, the palette).
	OpenWeeklyMsg struct{}
	// SetWeeklyReportMsg turns the reports on or off.
	SetWeeklyReportMsg struct{ On bool }
)

// WeeklyRange is "23 Nov – 29 Nov".
func WeeklyRange(r core.WeeklyReport) string {
	day := func(s string) string {
		t, err := time.Parse("2006-01-02", s)
		if err != nil {
			return ""
		}
		return t.Format("2 Jan")
	}
	return day(r.From) + " – " + day(r.To)
}

func wkN(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return fmt.Sprintf(many, n)
}

// WeeklyLineText is one line of the report.
func WeeklyLineText(l core.WeeklyLine) string {
	switch l.K {
	case "freed":
		return fmt.Sprintf("Freed %.1f GB of space.", l.GB)
	case "upd":
		a, d := l.Apps, l.Drv
		switch {
		case a > 0 && d > 0:
			return "Updated " + wkN(a, "1 app", "%d apps") + " and " + wkN(d, "1 driver", "%d drivers") + "."
		case a > 0:
			return "Updated " + wkN(a, "1 app", "%d apps") + "."
		case d > 0:
			return "Updated " + wkN(d, "1 driver", "%d drivers") + "."
		}
	case "rm":
		return wkN(l.N, "Removed 1 program.", "Removed %d programs.")
	case "fixed":
		return wkN(l.N, "Fixed 1 problem.", "Fixed %d problems.")
	case "runs":
		return wkN(l.N, "Scheduled tasks ran once.", "Scheduled tasks ran %d times.")
	}
	return ""
}

// WeeklyHealthText is the health line. When the tip is that same alert it
// keeps to its first sentence, so the alert's words are not said twice.
func WeeklyHealthText(h *core.WeeklyHealth, tip *core.WeeklyTip) string {
	if h == nil {
		return ""
	}
	if h.Level != "warn" && h.Level != "bad" {
		return "Health: steady."
	}
	if tip != nil && tip.K == "alert" || h.Text == "" {
		return "Health: one thing to look at."
	}
	return h.Text
}

// WeeklyTipView is a tip's words, its button and where the button goes.
type WeeklyTipView struct {
	Text, Label string
	Section     nav.Section
	Tab         string
}

// WeeklyTipOf is the report's tip, if any.
func WeeklyTipOf(r core.WeeklyReport) (WeeklyTipView, bool) {
	tp := r.Tip
	if tp == nil {
		return WeeklyTipView{}, false
	}
	win := runtime.GOOS == "windows"
	switch tp.K {
	case "alert":
		text := tp.Text
		if text == "" {
			text = "Health over time found something worth a look."
		}
		return WeeklyTipView{Text: text, Label: "Take a look", Section: nav.LiveMonitor, Tab: "Health"}, true
	case "updates":
		tab := "Programs"
		if win {
			tab = "Overview"
		}
		return WeeklyTipView{Text: fmt.Sprintf("Programs to update: %d.", tp.N), Label: "See updates", Section: nav.ProgramUpdater, Tab: tab}, true
	case "junk":
		return WeeklyTipView{Text: fmt.Sprintf("About %.1f GB can be cleaned.", tp.GB), Label: "Clean up", Section: nav.SuperOptimizer, Tab: "Cleanup"}, true
	case "restore":
		return WeeklyTipView{Text: "There’s no recent restore point. Create one in a minute.", Label: "Create a restore point", Section: nav.Settings, Tab: "Backups"}, true
	case "boot":
		text := "Startup got slower. See which apps start with the system."
		if win {
			text = "Startup got slower. See which apps start with Windows."
		}
		return WeeklyTipView{Text: text, Label: "Review startup apps", Section: nav.SuperOptimizer, Tab: "Startup"}, true
	case "routines":
		return WeeklyTipView{Text: "ATLAS can clean up every week by itself.", Label: "Set it up", Section: nav.ScheduledTasks, Tab: "Routines"}, true
	}
	return WeeklyTipView{}, false
}

// WeeklySheet is the report as StellarHub's sheet "Your week".
func WeeklySheet(t theme.Theme, w int, r core.WeeklyReport) string {
	lines := []string{t.Heading.Render("Your week"), t.Muted.Render(WeeklyRange(r)), ""}
	var said []string
	for _, l := range r.Lines {
		if s := WeeklyLineText(l); s != "" {
			said = append(said, s)
		}
	}
	if len(said) == 0 {
		lines = append(lines, t.Body.Render(components.Wrap("A quiet week: nothing needed your attention.", w)))
	}
	for _, s := range said {
		lines = append(lines, t.Body.Render("• "+s))
	}
	if h := WeeklyHealthText(r.Health, r.Tip); h != "" {
		st := t.Success
		if r.Health.Level == "warn" || r.Health.Level == "bad" {
			st = t.Warning
		}
		lines = append(lines, "", st.Render(components.Wrap(h, w)))
	}
	if tip, ok := WeeklyTipOf(r); ok {
		lines = append(lines, "", t.Body.Render(components.Wrap(tip.Text, w)), t.Accent.Render("enter")+" "+t.Body.Render(tip.Label))
	}
	lines = append(lines, "", t.Subtle.Render("d  Don’t send weekly reports    esc  Close"))
	return strings.Join(lines, "\n")
}
