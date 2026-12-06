package routines

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

// Colors is how many colours a routine can have.
const Colors = 6

// DefaultAfter and DefaultNotify are a new routine's settings.
func DefaultAfter() core.RoutineAfter {
	return core.RoutineAfter{OnFail: "continue", Retries: 2, Tomorrow: true, Limit: 60, Report: true, OkThen: "none", FailThen: "none"}
}

func DefaultNotify() core.RoutineNotify {
	return core.RoutineNotify{When: "decide", Toast: true, Tray: true, Weekly: true}
}

// DefaultNotifySettings are the Notifications tab's defaults.
func DefaultNotifySettings() core.NotifySettings {
	return core.NotifySettings{Toast: true, Tray: true, When: "decide", Quiet: true, QFrom: "23:00", QTo: "08:00", NoGame: true, Weekly: true, WeeklyDay: 6, BatterySaver: true}
}

func NewID() string { return fmt.Sprintf("r%06d", rand.IntN(1000000)) }

// New is a blank routine.
func New(name string) core.Routine {
	if name == "" {
		name = "New routine"
	}
	return core.Routine{ID: NewID(), On: true, Name: name, Priority: "normal", CondMode: "all",
		Triggers: []core.RoutineItem{}, Conds: []core.RoutineItem{}, Acts: []core.RoutineItem{},
		After: DefaultAfter(), Notify: DefaultNotify()}
}

func item(stage, k string, over map[string]any) core.RoutineItem {
	it := NewItem(stage, k)
	for key, v := range over {
		it.P[key] = v
	}
	return it
}

func t(k string, over ...map[string]any) core.RoutineItem { return item("t", k, first(over)) }
func c(k string, over ...map[string]any) core.RoutineItem { return item("c", k, first(over)) }
func a(k string, over ...map[string]any) core.RoutineItem { return item("a", k, first(over)) }

func first(m []map[string]any) map[string]any {
	if len(m) > 0 {
		return m[0]
	}
	return nil
}

func days(d ...int) []any {
	out := make([]any, len(d))
	for i, x := range d {
		out[i] = float64(x)
	}
	return out
}

func allCats() []any {
	out := make([]any, len(CleanCats))
	for i, x := range CleanCats {
		out[i] = x
	}
	return out
}

// Template is one of StellarHub's ready routines.
type Template struct {
	Name, Explain string
	Make          func() core.Routine
}

// Templates are StellarHub's templates, in its order.
var Templates = []Template{
	{"Weekly maintenance", "Sundays at 10: restore point, cleanup, drivers and apps.", func() core.Routine {
		r := New("Weekly maintenance")
		r.Triggers = []core.RoutineItem{t("weekdays", map[string]any{"days": days(6), "time": "10:00"})}
		r.Conds = []core.RoutineItem{c("plugged"), c("noFull")}
		r.Acts = []core.RoutineItem{a("restore"), a("clean"), a("drvScan"), a("apps")}
		return r
	}},
	{"When space runs low", "If C: has less than 50 GB left: deep cleanup, Recycle Bin and old downloads.", func() core.Routine {
		r := New("Free up space")
		r.Color = 1
		r.Triggers = []core.RoutineItem{t("diskBelow")}
		r.Acts = []core.RoutineItem{a("clean", map[string]any{"cats": allCats()}), a("recycle"), a("oldDl")}
		r.Notify.When = "always"
		return r
	}},
	{"Night mode", "At 3 a.m. with the PC plugged in: update Windows and apps, then sleep.", func() core.Routine {
		r := New("Night mode")
		r.Color = 4
		r.Triggers = []core.RoutineItem{t("daily", map[string]any{"time": "03:00"})}
		r.Conds = []core.RoutineItem{c("plugged"), c("idle", map[string]any{"min": float64(30)})}
		r.Acts = []core.RoutineItem{a("restore"), a("winUpd", map[string]any{"mode": "install"}), a("apps"), a("power", map[string]any{"what": "sleep", "count": float64(60)})}
		return r
	}},
	{"Before gaming", "When Steam opens: high performance, Game Mode and notifications muted.", func() core.Routine {
		r := New("Before gaming")
		r.Color = 3
		r.Triggers = []core.RoutineItem{t("appOpen", map[string]any{"app": "Steam"})}
		r.Acts = []core.RoutineItem{a("plan", map[string]any{"plan": "high"}), a("game"), a("closeApp", map[string]any{"app": "OneDrive"}), a("mute", map[string]any{"min": float64(180)})}
		r.Notify.When = "never"
		return r
	}},
	{"When unplugged", "Off the charger: power saver plan, and close what drains battery in the background.", func() core.Routine {
		r := New("Battery saver")
		r.Color = 2
		r.Triggers = []core.RoutineItem{t("plugOut")}
		r.Acts = []core.RoutineItem{a("plan", map[string]any{"plan": "saver"}), a("closeApp", map[string]any{"app": "OneDrive"}), a("widget", map[string]any{"st": "close"})}
		r.Notify.When = "never"
		return r
	}},
	{"Drivers on the first Monday", "The first Monday of every month: back up the drivers and check for new ones.", func() core.Routine {
		r := New("Monthly drivers")
		r.Color = 5
		r.Triggers = []core.RoutineItem{t("monthly", map[string]any{"mode": "first", "weekday": "0", "time": "09:00"})}
		r.Conds = []core.RoutineItem{c("plugged")}
		r.Acts = []core.RoutineItem{a("drvBackup"), a("drvScan"), a("drvInstall")}
		return r
	}},
	{"Watch the heat", "If the graphics card goes above 85 °C for 3 minutes, lowers the power plan and lets you know.", func() core.Routine {
		r := New("Watch the heat")
		r.Color = 1
		r.Triggers = []core.RoutineItem{t("temp")}
		r.Acts = []core.RoutineItem{a("plan", map[string]any{"plan": "balanced"})}
		r.Notify.When = "always"
		return r
	}},
	{"Daily light cleanup", "After 15 minutes without using the PC, if there are more than 2 GB of junk.", func() core.Routine {
		r := New("Light cleanup")
		r.Color = 2
		r.Triggers = []core.RoutineItem{t("idle", map[string]any{"min": float64(15)})}
		r.Conds = []core.RoutineItem{c("junk", map[string]any{"gb": float64(2)}), c("notSince", map[string]any{"hours": float64(20)})}
		r.Acts = []core.RoutineItem{a("clean"), a("recycle")}
		r.Notify.When = "never"
		return r
	}},
}

func capFirst(s string) string {
	if s == "" {
		return s
	}
	r := []rune(s)
	if r[0] >= 'a' && r[0] <= 'z' {
		r[0] -= 'a' - 'A'
	}
	return string(r)
}

// Summary is StellarHub's sentence for a whole routine.
func Summary(r core.Routine) string {
	var tg, cs, as []string
	for _, x := range r.Triggers {
		tg = append(tg, Say("t", x))
	}
	for _, x := range r.Conds {
		cs = append(cs, Say("c", x))
	}
	for _, x := range r.Acts {
		if x.K != "wait" {
			as = append(as, Say("a", x))
		}
	}
	if len(tg) == 0 && len(as) == 0 {
		return "This routine is still empty. Start with “When”, then choose “What it does”."
	}
	s := "No time chosen yet"
	if len(tg) > 0 {
		s = capFirst(Join(tg, "or"))
	}
	if len(cs) > 0 {
		how := "and"
		if r.CondMode == "any" {
			how = "or"
		}
		s += ", if " + Join(cs, how)
	}
	what := "it doesn’t do anything yet"
	switch {
	case len(as) > 3:
		what = fmt.Sprintf("%s and %d more", strings.Join(as[:3], ", "), len(as)-3)
	case len(as) > 0:
		what = Join(as, "and")
	}
	s += ": " + what + "."
	s += " " + map[string]string{"always": "Always notifies you.", "decide": "Notifies you only when there’s something to decide.", "errors": "Notifies you only if something fails.", "never": "Doesn’t notify you."}[r.Notify.When]
	if r.PausedUntil != "" {
		s += " Paused until " + DateText(r.PausedUntil) + "."
	}
	return strings.TrimSpace(s)
}

// Problem is why a routine can't run yet, and which part to fix.
type Problem struct{ Stage, Text string }

// Problems are what keeps a routine from running (StellarHub's
// "Incomplete"). unavailable are the kinds this PC can't do.
func Problems(r core.Routine, all []core.Routine, unavailable map[string]string, now time.Time) []Problem {
	var p []Problem
	if len(r.Triggers) == 0 {
		p = append(p, Problem{"t", "Choose when it runs"})
	}
	if len(r.Acts) == 0 {
		p = append(p, Problem{"a", "Add at least one action"})
	}
	for _, x := range r.Triggers {
		switch x.K {
		case "weekdays":
			if len(Days(x.P, "days")) == 0 {
				p = append(p, Problem{"t", "Pick at least one day of the week"})
			}
		case "once":
			if at, err := time.ParseInLocation("2006-01-02 15:04", Str(x.P, "date")+" "+Str(x.P, "time"), now.Location()); err == nil && at.Before(now) {
				p = append(p, Problem{"t", "The “Just once” date has already passed"})
			}
		case "wifi":
			if strings.TrimSpace(Str(x.P, "ssid")) == "" {
				p = append(p, Problem{"t", "Type the Wi-Fi network name"})
			}
		case "download":
			if strings.TrimSpace(Str(x.P, "folder")) == "" {
				p = append(p, Problem{"t", "Enter the downloads folder"})
			}
		}
		if why, ok := unavailable["t:"+x.K]; ok {
			p = append(p, Problem{"t", why})
		}
	}
	for _, x := range r.Conds {
		switch x.K {
		case "days":
			if len(Days(x.P, "days")) == 0 {
				p = append(p, Problem{"c", "Pick at least one day in “Only on certain days”"})
			}
		case "onWifi":
			if strings.TrimSpace(Str(x.P, "ssid")) == "" {
				p = append(p, Problem{"c", "Type the Wi-Fi network name"})
			}
		}
		if why, ok := unavailable["c:"+x.K]; ok {
			p = append(p, Problem{"c", why})
		}
	}
	for _, x := range r.Acts {
		switch x.K {
		case "openApp":
			if strings.TrimSpace(Str(x.P, "path")) == "" {
				p = append(p, Problem{"a", "Enter which app or file to open"})
			}
		case "cmd":
			if strings.TrimSpace(Str(x.P, "cmd")) == "" {
				p = append(p, Problem{"a", "Type the command to run"})
			}
		case "clean":
			if len(Strs(x.P, "cats")) == 0 {
				p = append(p, Problem{"a", "Choose at least one category to clean"})
			}
		case "apps":
			if Str(x.P, "scope") == "list" && len(splitList(Str(x.P, "list"))) == 0 {
				p = append(p, Problem{"a", "Choose which apps to update"})
			}
		}
		if why, ok := unavailable["a:"+x.K]; ok {
			p = append(p, Problem{"a", why})
		}
	}
	has := func(id string) bool {
		for _, o := range all {
			if o.ID == id {
				return true
			}
		}
		return false
	}
	if r.After.OkThen == "routine" && !has(r.After.OkRoutine) {
		p = append(p, Problem{"after", "Choose which routine runs when it finishes"})
	}
	if r.After.FailThen == "routine" && !has(r.After.FailRoutine) {
		p = append(p, Problem{"after", "Choose which routine runs if something fails"})
	}
	return p
}

// Occurrence is a timed run in the calendar.
type Occurrence struct {
	At   time.Time
	Item core.RoutineItem
}

func hm(s string) (int, int) {
	var h, m int
	if _, err := fmt.Sscanf(s, "%d:%d", &h, &m); err != nil {
		return 9, 0
	}
	return h, m
}

func dayMatches(x core.RoutineItem, day time.Time) bool {
	wd := (int(day.Weekday()) + 6) % 7
	switch x.K {
	case "daily":
		return true
	case "weekdays":
		for _, d := range Days(x.P, "days") {
			if d == wd {
				return true
			}
		}
		return false
	case "monthly":
		switch Str(x.P, "mode") {
		case "day":
			return day.Day() == Int(x.P, "day")
		case "first":
			return wd == Int(x.P, "weekday") && day.Day() <= 7
		default:
			return wd == Int(x.P, "weekday") && day.AddDate(0, 0, 7).Month() != day.Month()
		}
	}
	return false
}

// Occurrences are a routine's timed runs from from (included) to to.
func Occurrences(r core.Routine, from, to time.Time) []Occurrence {
	if !r.On {
		return nil
	}
	var out []Occurrence
	for _, x := range r.Triggers {
		d, ok := Find("t", x.K)
		if !ok || !d.Sched {
			continue
		}
		switch x.K {
		case "everyN":
			h := max(Int(x.P, "hours"), 1)
			s := from.Truncate(time.Hour)
			for at, n := s, 0; at.Before(to) && n < 60; at, n = at.Add(time.Duration(h)*time.Hour), n+1 {
				if !at.Before(from) {
					out = append(out, Occurrence{at, x})
				}
			}
			continue
		case "once":
			if at, err := time.ParseInLocation("2006-01-02 15:04", Str(x.P, "date")+" "+Str(x.P, "time"), from.Location()); err == nil && !at.Before(from) && at.Before(to) {
				out = append(out, Occurrence{at, x})
			}
			continue
		}
		hh, mm := hm(Str(x.P, "time"))
		day := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, from.Location())
		for ; day.Before(to); day = day.AddDate(0, 0, 1) {
			if dayMatches(x, day) {
				at := time.Date(day.Year(), day.Month(), day.Day(), hh, mm, 0, 0, day.Location())
				if !at.Before(from) && at.Before(to) {
					out = append(out, Occurrence{at, x})
				}
			}
		}
	}
	if r.PausedUntil != "" {
		if until, err := time.ParseInLocation("2006-01-02", r.PausedUntil, from.Location()); err == nil {
			end := until.AddDate(0, 0, 1)
			kept := out[:0]
			for _, o := range out {
				if !o.At.Before(end) {
					kept = append(kept, o)
				}
			}
			out = kept
		}
	}
	return out
}

// LastOccurrence is a timed trigger's most recent time at or before now
// (zero when there is none in the last 32 days).
func LastOccurrence(x core.RoutineItem, now time.Time) time.Time {
	switch x.K {
	case "everyN":
		h := time.Duration(max(Int(x.P, "hours"), 1)) * time.Hour
		day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
		return day.Add(now.Sub(day) / h * h)
	case "once":
		at, err := time.ParseInLocation("2006-01-02 15:04", Str(x.P, "date")+" "+Str(x.P, "time"), now.Location())
		if err != nil || at.After(now) {
			return time.Time{}
		}
		return at
	}
	hh, mm := hm(Str(x.P, "time"))
	for i := 0; i < 32; i++ {
		day := time.Date(now.Year(), now.Month(), now.Day()-i, 0, 0, 0, 0, now.Location())
		if !dayMatches(x, day) {
			continue
		}
		at := time.Date(day.Year(), day.Month(), day.Day(), hh, mm, 0, 0, now.Location())
		if !at.After(now) {
			return at
		}
	}
	return time.Time{}
}

// Next is a routine's next timed run, if it has one in the next 40 days.
func Next(r core.Routine, now time.Time) (time.Time, bool) {
	occ := Occurrences(r, now, now.AddDate(0, 0, 40))
	if len(occ) == 0 {
		return time.Time{}, false
	}
	best := occ[0].At
	for _, o := range occ {
		if o.At.Before(best) {
			best = o.At
		}
	}
	return best, true
}

// NextText is the routine card's line: "Next: tomorrow at 10:00".
func NextText(r core.Routine, now time.Time) string {
	if !r.On {
		return "Off"
	}
	if at, ok := Next(r, now); ok {
		return "Next: " + RelDay(at, now) + " at " + at.Format("15:04")
	}
	if len(r.Triggers) > 0 {
		return capFirst(Say("t", r.Triggers[0]))
	}
	return "No time chosen"
}

// RelDay is "today", "tomorrow", a weekday this week, or a date.
func RelDay(d, now time.Time) string {
	a := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	b := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, now.Location())
	switch diff := int(b.Sub(a).Hours() / 24); {
	case diff == 0:
		return "today"
	case diff == 1:
		return "tomorrow"
	case diff > 1 && diff < 7:
		return d.Weekday().String()
	}
	return d.Format("January 2")
}
