// Package routines is Scheduled Tasks' catalog and timetable: the
// triggers, conditions and actions StellarHub offers (ui/js/modules/
// autopilot.js), their sentences, the ready-made templates, and when timed
// routines run. It only computes; package autopilot runs the routines.
package routines

import (
	"fmt"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

// Param is one option of a trigger, condition or action.
type Param struct {
	Name  string
	Type  string // "num", "select", "time", "date", "days", "text", "multi"
	Label string
	Unit  string
	Def   any
	Min   int
	Max   int
	Step  int
	Opts  [][2]string // value, label
	// Show hides the option unless it applies (a monthly trigger's day).
	Show func(p map[string]any) bool
}

// Def is one kind of trigger, condition or action.
type Def struct {
	K, Title, Group string
	Params          []Param
	Say             func(p map[string]any) string
	// Sched: a trigger with a time of day or date (it shows in the calendar).
	Sched bool
	// Changes: an action that changes the PC. Unattended, it waits for you.
	Changes bool
	Admin   bool
	Module  string
	Est     int // seconds
}

// Apps are StellarHub's app choices, and how each one shows up in the
// process list.
var Apps = []string{"Steam", "Epic Games", "FL Studio", "Brave", "Discord", "OBS Studio", "Medal", "Spotify", "OneDrive", "Any game"}

// AppProcesses are each app's process names, lower case, without ".exe".
var AppProcesses = map[string][]string{
	"Steam":      {"steam"},
	"Epic Games": {"epicgameslauncher"},
	"FL Studio":  {"fl64", "fl", "fl studio"},
	"Brave":      {"brave"},
	"Discord":    {"discord"},
	"OBS Studio": {"obs64", "obs", "obs32"},
	"Medal":      {"medal"},
	"Spotify":    {"spotify"},
	"OneDrive":   {"onedrive"},
}

// CleanCats are StellarHub's cleanup categories.
var CleanCats = []string{"Windows temporary files", "User temporary files", "Browser caches", "Thumbnails", "Crash dumps", "Windows Update leftovers", "Delivery Optimization", "Shader caches", "Old logs", "Program leftovers"}

// System is what the catalog calls the operating system, and DefaultDrive
// the drive a new trigger or action looks at.
var (
	System       = map[bool]string{true: "Windows", false: "Linux"}[runtime.GOOS == "windows"]
	DefaultDrive = map[bool]string{true: "C:", false: "/"}[runtime.GOOS == "windows"]
)

var dayNames = []string{"Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday"}

func opts(vs ...string) [][2]string {
	out := make([][2]string, 0, len(vs)/2)
	for i := 0; i+1 < len(vs); i += 2 {
		out = append(out, [2]string{vs[i], vs[i+1]})
	}
	return out
}

func same(vs []string) [][2]string {
	out := make([][2]string, len(vs))
	for i, v := range vs {
		out[i] = [2]string{v, v}
	}
	return out
}

func num(name string, def, min, max int, unit, label string, step ...int) Param {
	p := Param{Name: name, Type: "num", Def: def, Min: min, Max: max, Unit: unit, Label: label, Step: 1}
	if len(step) > 0 {
		p.Step = step[0]
	}
	return p
}

func timeP(name, def, label string) Param {
	return Param{Name: name, Type: "time", Def: def, Label: label}
}

// Str, Int and Days read an option.
func Str(p map[string]any, k string) string {
	switch v := p[k].(type) {
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case int:
		return strconv.Itoa(v)
	}
	return ""
}

func Int(p map[string]any, k string) int {
	switch v := p[k].(type) {
	case float64:
		return int(v)
	case int:
		return v
	case string:
		n, _ := strconv.Atoi(v)
		return n
	}
	return 0
}

func Days(p map[string]any, k string) []int {
	var out []int
	switch v := p[k].(type) {
	case []any:
		for _, x := range v {
			if f, ok := x.(float64); ok {
				out = append(out, int(f))
			} else if n, ok := x.(int); ok {
				out = append(out, n)
			}
		}
	case []int:
		out = append(out, v...)
	}
	sort.Ints(out)
	return out
}

func Strs(p map[string]any, k string) []string {
	var out []string
	switch v := p[k].(type) {
	case []any:
		for _, x := range v {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
	case []string:
		out = append(out, v...)
	}
	return out
}

// Join is "a, b and c" (or "a, b or c").
func Join(a []string, how string) string {
	switch len(a) {
	case 0:
		return ""
	case 1:
		return a[0]
	}
	return strings.Join(a[:len(a)-1], ", ") + " " + how + " " + a[len(a)-1]
}

func workweek(d []int) bool { return len(d) == 5 && d[0] == 0 && d[4] == 4 }
func weekend(d []int) bool  { return len(d) == 2 && d[0] == 5 && d[1] == 6 }

func dayList(d []int, how string) string {
	var n []string
	for _, i := range d {
		if i >= 0 && i < 7 {
			n = append(n, dayNames[i])
		}
	}
	return Join(n, how)
}

// DaysText is a trigger's days: "every Monday and Wednesday".
func DaysText(d []int) string {
	switch {
	case len(d) == 0:
		return "no day"
	case len(d) == 7:
		return "every day"
	case workweek(d):
		return "Monday to Friday"
	case weekend(d):
		return "on weekends"
	}
	return "every " + dayList(d, "and")
}

func daysCond(d []int) string {
	switch {
	case len(d) == 0:
		return "it’s no day"
	case len(d) == 7:
		return "it’s any day"
	case workweek(d):
		return "it’s Monday to Friday"
	case weekend(d):
		return "it’s the weekend"
	}
	return "it’s " + dayList(d, "or")
}

// DateText is "December 6" for "2026-12-06".
func DateText(s string) string {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return "a date not chosen yet"
	}
	return t.Format("January 2")
}

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf(one, n)
	}
	return fmt.Sprintf(many, n)
}

func tomorrow() string { return time.Now().AddDate(0, 0, 1).Format("2006-01-02") }

// Triggers, Conds and Acts are StellarHub's catalogs, in its groups and
// order.
var Triggers = []Def{
	{K: "once", Title: "Just once", Group: "Date and time", Sched: true, Params: []Param{{Name: "date", Type: "date", Label: "On"}, timeP("time", "10:00", "at")},
		Say: func(p map[string]any) string { return "on " + DateText(Str(p, "date")) + " at " + Str(p, "time") }},
	{K: "daily", Title: "Every day", Group: "Date and time", Sched: true, Params: []Param{timeP("time", "09:00", "At")},
		Say: func(p map[string]any) string { return "every day at " + Str(p, "time") }},
	{K: "weekdays", Title: "Specific days of the week", Group: "Date and time", Sched: true, Params: []Param{{Name: "days", Type: "days", Def: []int{6}}, timeP("time", "10:00", "at")},
		Say: func(p map[string]any) string { return DaysText(Days(p, "days")) + " at " + Str(p, "time") }},
	{K: "everyN", Title: "Every few hours", Group: "Date and time", Sched: true, Params: []Param{num("hours", 6, 1, 72, "h", "Every")},
		Say: func(p map[string]any) string { return plural(Int(p, "hours"), "every %d hour", "every %d hours") }},
	{K: "monthly", Title: "Once a month", Group: "Date and time", Sched: true, Params: []Param{
		{Name: "mode", Type: "select", Def: "day", Opts: opts("day", "On day", "first", "On the first", "last", "On the last")},
		{Name: "day", Type: "num", Def: 1, Min: 1, Max: 28, Step: 1, Show: func(p map[string]any) bool { return Str(p, "mode") == "day" }},
		{Name: "weekday", Type: "select", Def: "0", Opts: opts("0", "Monday", "1", "Tuesday", "2", "Wednesday", "3", "Thursday", "4", "Friday", "5", "Saturday", "6", "Sunday"), Show: func(p map[string]any) bool { return Str(p, "mode") != "day" }},
		timeP("time", "09:00", "at")},
		Say: func(p map[string]any) string {
			switch Str(p, "mode") {
			case "day":
				return fmt.Sprintf("on day %d of every month at %s", Int(p, "day"), Str(p, "time"))
			case "first":
				return "on the first " + dayNames[Int(p, "weekday")%7] + " of every month at " + Str(p, "time")
			}
			return "on the last " + dayNames[Int(p, "weekday")%7] + " of every month at " + Str(p, "time")
		}},
	{K: "boot", Title: "When " + System + " starts", Group: "Session and system", Params: []Param{num("delay", 2, 0, 30, "min", "Wait")},
		Say: func(p map[string]any) string {
			if Int(p, "delay") > 0 {
				return fmt.Sprintf("when %s starts (after %d min)", System, Int(p, "delay"))
			}
			return "when " + System + " starts"
		}},
	{K: "login", Title: "When you sign in", Group: "Session and system", Say: func(map[string]any) string { return "when you sign in" }},
	{K: "lock", Title: "When you lock the PC", Group: "Session and system", Say: func(map[string]any) string { return "when you lock the PC" }},
	{K: "unlock", Title: "When you unlock the PC", Group: "Session and system", Say: func(map[string]any) string { return "when you unlock the PC" }},
	{K: "idle", Title: "After a while unused", Group: "Session and system", Params: []Param{num("min", 15, 1, 240, "min", "After")},
		Say: func(p map[string]any) string { return fmt.Sprintf("after %d min without using the PC", Int(p, "min")) }},
	{K: "shutdown", Title: "On shutdown", Group: "Session and system", Say: func(map[string]any) string { return "when the PC shuts down" }},
	{K: "plugIn", Title: "When the charger is plugged in", Group: "Power", Say: func(map[string]any) string { return "when the charger is plugged in" }},
	{K: "plugOut", Title: "When the charger is unplugged", Group: "Power", Say: func(map[string]any) string { return "when the charger is unplugged" }},
	{K: "batteryBelow", Title: "Battery below a level", Group: "Power", Params: []Param{num("pct", 20, 5, 95, "%", "Below", 5)},
		Say: func(p map[string]any) string { return fmt.Sprintf("when the battery drops below %d%%", Int(p, "pct")) }},
	{K: "diskBelow", Title: "Low free space on a drive", Group: "Drives and files", Params: []Param{{Name: "drive", Type: "drive", Label: "Drive"}, num("gb", 50, 5, 500, "GB", "with less than", 5)},
		Say: func(p map[string]any) string {
			return fmt.Sprintf("when %s has less than %d GB free", Str(p, "drive"), Int(p, "gb"))
		}},
	{K: "download", Title: "When a download finishes", Group: "Drives and files", Params: []Param{{Name: "folder", Type: "text", Def: "Downloads", Label: "In the folder"}},
		Say: func(p map[string]any) string {
			return "when a download finishes in " + nonEmpty(Str(p, "folder"), "a folder")
		}},
	{K: "newDrivers", Title: "New drivers available", Group: "New versions", Say: func(map[string]any) string { return "when new drivers show up" }},
	{K: "newUpdates", Title: "Apps waiting to update", Group: "New versions", Say: func(map[string]any) string { return "when there are apps to update" }},
	{K: "wifi", Title: "When connecting to a Wi-Fi network", Group: "Network", Params: []Param{{Name: "ssid", Type: "text", Def: "Home", Label: "Network"}},
		Say: func(p map[string]any) string {
			return "when connecting to “" + nonEmpty(Str(p, "ssid"), "a network") + "”"
		}},
	{K: "appOpen", Title: "When an app opens", Group: "Apps", Params: []Param{{Name: "app", Type: "select", Def: "Steam", Opts: same(Apps)}},
		Say: func(p map[string]any) string { return "when " + Str(p, "app") + " opens" }},
	{K: "appClose", Title: "When an app closes", Group: "Apps", Params: []Param{{Name: "app", Type: "select", Def: "Steam", Opts: same(Apps)}},
		Say: func(p map[string]any) string { return "when " + Str(p, "app") + " closes" }},
	{K: "temp", Title: "High temperature", Group: "Performance and temperature", Params: []Param{
		{Name: "sensor", Type: "select", Def: "gpu", Opts: opts("cpu", "Processor", "gpu", "Graphics card")}, num("deg", 85, 60, 100, "°C", "above"), num("min", 3, 1, 30, "min", "for")},
		Say: func(p map[string]any) string {
			what := "the graphics card"
			if Str(p, "sensor") == "cpu" {
				what = "the processor"
			}
			return fmt.Sprintf("if %s goes above %d °C for %d min", what, Int(p, "deg"), Int(p, "min"))
		}},
	{K: "ram", Title: "Memory almost full", Group: "Performance and temperature", Params: []Param{num("pct", 90, 50, 98, "%", "Above"), num("min", 2, 1, 30, "min", "for")},
		Say: func(p map[string]any) string {
			return fmt.Sprintf("if memory use goes above %d%% for %d min", Int(p, "pct"), Int(p, "min"))
		}},
}

var Conds = []Def{
	{K: "plugged", Title: "Plugged in", Group: "Power", Say: func(map[string]any) string { return "it’s plugged in" }},
	{K: "battery", Title: "Enough battery", Group: "Power", Params: []Param{num("pct", 50, 10, 100, "%", "At least", 5)},
		Say: func(p map[string]any) string { return fmt.Sprintf("the battery is at %d%% or more", Int(p, "pct")) }},
	{K: "idle", Title: "You’re not using it", Group: "PC usage", Params: []Param{num("min", 5, 1, 120, "min", "For")},
		Say: func(p map[string]any) string { return fmt.Sprintf("you haven’t used it for %d min", Int(p, "min")) }},
	{K: "noFull", Title: "Nothing in full screen", Group: "PC usage", Say: func(map[string]any) string { return "no game or video is in full screen" }},
	{K: "cpu", Title: "The processor is quiet", Group: "PC usage", Params: []Param{num("pct", 30, 5, 90, "%", "Below", 5)},
		Say: func(p map[string]any) string { return fmt.Sprintf("the processor is below %d%%", Int(p, "pct")) }},
	{K: "noMeeting", Title: "No call in progress", Group: "PC usage", Say: func(map[string]any) string { return "you’re not on a call" }},
	{K: "window", Title: "Within a time window", Group: "Schedule", Params: []Param{timeP("from", "22:00", "From"), timeP("to", "08:00", "to")},
		Say: func(p map[string]any) string { return "it’s between " + Str(p, "from") + " and " + Str(p, "to") }},
	{K: "days", Title: "Only on certain days", Group: "Schedule", Params: []Param{{Name: "days", Type: "days", Def: []int{0, 1, 2, 3, 4}}},
		Say: func(p map[string]any) string { return daysCond(Days(p, "days")) }},
	{K: "unmetered", Title: "The connection isn’t metered", Group: "Network", Say: func(map[string]any) string { return "the connection isn’t metered" }},
	{K: "onWifi", Title: "Connected to a specific Wi-Fi", Group: "Network", Params: []Param{{Name: "ssid", Type: "text", Def: "Home", Label: "Network"}},
		Say: func(p map[string]any) string {
			return "you’re on the “" + nonEmpty(Str(p, "ssid"), "…") + "” Wi-Fi"
		}},
	{K: "junk", Title: "Plenty of junk", Group: "Space", Params: []Param{num("gb", 5, 1, 100, "GB", "At least")},
		Say: func(p map[string]any) string { return fmt.Sprintf("there are %d GB of junk or more", Int(p, "gb")) }},
	{K: "diskFree", Title: "Running low on space", Group: "Space", Params: []Param{{Name: "drive", Type: "drive", Label: "Drive"}, num("gb", 100, 5, 900, "GB", "with less than", 5)},
		Say: func(p map[string]any) string {
			return fmt.Sprintf("%s has less than %d GB free", Str(p, "drive"), Int(p, "gb"))
		}},
	{K: "admin", Title: "Administrator rights available", Group: "System", Say: func(map[string]any) string { return "ATLAS is running as administrator" }},
	{K: "notSince", Title: "Hasn’t run recently", Group: "System", Params: []Param{num("hours", 24, 1, 720, "h", "In the last")},
		Say: func(p map[string]any) string { return fmt.Sprintf("it hasn’t run in the last %d h", Int(p, "hours")) }},
	{K: "app", Title: "An app is open or closed", Group: "System", Params: []Param{{Name: "app", Type: "select", Def: "FL Studio", Opts: same(Apps)}, {Name: "st", Type: "select", Def: "closed", Opts: opts("closed", "is closed", "open", "is open")}},
		Say: func(p map[string]any) string {
			if Str(p, "st") == "open" {
				return Str(p, "app") + " is open"
			}
			return Str(p, "app") + " is closed"
		}},
}

var Acts = []Def{
	{K: "clean", Title: "Clean temporary files and caches", Group: "Cleanup", Module: "Super Optimizer", Est: 90, Changes: true,
		Params: []Param{{Name: "cats", Type: "multi", Def: CleanCats[:6], Opts: same(CleanCats)}},
		Say: func(p map[string]any) string {
			n := len(Strs(p, "cats"))
			if n == len(CleanCats) {
				return "clean up everything that isn’t needed"
			}
			return plural(n, "clean %d category", "clean %d categories")
		}},
	{K: "recycle", Title: "Empty the Recycle Bin", Group: "Cleanup", Module: "Super Optimizer", Est: 10, Changes: true, Say: func(map[string]any) string { return "empty the Recycle Bin" }},
	{K: "oldDl", Title: "Clear out old downloads", Group: "Cleanup", Module: "Super Optimizer", Est: 20, Changes: true,
		Params: []Param{num("days", 30, 7, 365, "days", "Older than"), {Name: "to", Type: "select", Def: "bin", Opts: opts("bin", "to the Recycle Bin", "quar", "to quarantine")}},
		Say: func(p map[string]any) string {
			if Str(p, "to") == "quar" {
				return fmt.Sprintf("move downloads older than %d days to quarantine", Int(p, "days"))
			}
			return fmt.Sprintf("move downloads older than %d days to the Recycle Bin", Int(p, "days"))
		}},
	{K: "quar", Title: "Empty the quarantine", Group: "Cleanup", Module: "Program Remover", Est: 15, Changes: true, Params: []Param{num("age", 14, 0, 90, "days", "Anything older than")},
		Say: func(p map[string]any) string {
			return fmt.Sprintf("remove anything older than %d days from quarantine", Int(p, "age"))
		}},
	{K: "dupes", Title: "Find duplicate files", Group: "Cleanup", Module: "Storage Checker", Est: 240, Params: []Param{num("min", 50, 1, 2000, "MB", "Larger than", 10)},
		Say: func(p map[string]any) string { return fmt.Sprintf("find duplicates larger than %d MB", Int(p, "min")) }},
	{K: "drvScan", Title: "Check for new drivers", Group: "Drivers", Module: "Driver Updater", Est: 60, Say: func(map[string]any) string { return "check for new drivers" }},
	{K: "drvInstall", Title: "Install drivers", Group: "Drivers", Module: "Driver Updater", Admin: true, Est: 300, Changes: true,
		Params: []Param{{Name: "mode", Type: "select", Def: "ask", Opts: opts("ask", "Ask me first", "rec", "Only recommended ones", "all", "All new ones")}},
		Say: func(p map[string]any) string {
			switch Str(p, "mode") {
			case "rec":
				return "install the recommended drivers"
			case "all":
				return "install all new drivers"
			}
			return "get new drivers ready and ask you"
		}},
	{K: "drvBackup", Title: "Back up drivers", Group: "Drivers", Module: "Driver Updater", Est: 120, Changes: true, Params: []Param{num("keep", 3, 1, 20, "copies", "Keep the last")},
		Say: func(p map[string]any) string {
			return plural(Int(p, "keep"), "back up the drivers (keeping %d copy)", "back up the drivers (keeping %d copies)")
		}},
	{K: "apps", Title: "Update apps", Group: "Updates", Module: "Program Updater", Est: 240, Changes: true,
		Params: []Param{{Name: "scope", Type: "select", Def: "all", Label: "Which", Opts: opts("all", "All", "sec", "Security updates only", "list", "Only some")},
			{Name: "list", Type: "text", Def: "", Label: "Apps (separated by commas)", Show: func(p map[string]any) bool { return Str(p, "scope") == "list" }}},
		Say: func(p map[string]any) string {
			if c := Str(p, "cats"); c != "" {
				names := map[string]string{"apps": "apps", "runtimes": "components", "dev": "development tools"}
				var l []string
				for _, k := range strings.Split(c, ",") {
					if n := names[strings.TrimSpace(k)]; n != "" {
						l = append(l, n)
					}
				}
				return "update " + Join(l, "and")
			}
			switch Str(p, "scope") {
			case "sec":
				return "install security updates"
			case "list":
				if l := splitList(Str(p, "list")); len(l) > 0 {
					return "update " + Join(l, "and")
				}
				return "update the apps you choose"
			}
			return "update all apps"
		}},
	{K: "winUpd", Title: "Windows Update", Group: "Updates", Module: "Program Updater", Admin: true, Est: 600,
		Params: []Param{{Name: "mode", Type: "select", Def: "search", Opts: opts("search", "Only check", "download", "Check and download", "install", "Install")}},
		Say: func(p map[string]any) string {
			switch Str(p, "mode") {
			case "download":
				return "download Windows updates"
			case "install":
				return "install Windows updates"
			}
			return "check for Windows updates"
		}},
	{K: "store", Title: "Update Store apps", Group: "Updates", Module: "Program Updater", Est: 120, Changes: true, Say: func(map[string]any) string { return "update Store apps" }},
	{K: "defender", Title: "Update Defender definitions", Group: "Updates", Module: "Program Updater", Est: 30, Changes: true, Say: func(map[string]any) string { return "update Defender definitions" }},
	{K: "restore", Title: "Create a restore point", Group: "Windows maintenance", Module: "Super Optimizer", Admin: true, Est: 45, Changes: true, Say: func(map[string]any) string { return "create a restore point" }},
	{K: "sfc", Title: "Check Windows files", Group: "Windows maintenance", Module: "Super Optimizer", Admin: true, Est: 900, Changes: true,
		Params: []Param{{Name: "kind", Type: "select", Def: "sfc", Opts: opts("sfc", "SFC", "dism", "DISM", "both", "SFC and DISM")}},
		Say: func(p map[string]any) string {
			tool := strings.ToUpper(Str(p, "kind"))
			if Str(p, "kind") == "both" {
				tool = "SFC and DISM"
			}
			return "check Windows with " + tool
		}},
	{K: "net", Title: "Repair the network", Group: "Windows maintenance", Module: "Super Optimizer", Est: 20, Changes: true,
		Params: []Param{{Name: "kind", Type: "select", Def: "dns", Opts: opts("dns", "Flush the DNS cache")}},
		Say:    func(map[string]any) string { return "flush the DNS cache" }},
	{K: "explorer", Title: "Restart File Explorer", Group: "Windows maintenance", Module: "Super Optimizer", Est: 5, Changes: true, Say: func(map[string]any) string { return "restart File Explorer" }},
	{K: "scanDisk", Title: "Analyze a drive", Group: "Windows maintenance", Module: "Storage Checker", Est: 60,
		Params: []Param{{Name: "drive", Type: "drive", Label: "Drive"}, num("gb", 10, 1, 200, "GB", "Warn if it grew by more than")},
		Say: func(p map[string]any) string {
			return fmt.Sprintf("analyze %s and warn if it grew by more than %d GB", Str(p, "drive"), Int(p, "gb"))
		}},
	{K: "plan", Title: "Change the power plan", Group: "Performance", Module: "Super Optimizer", Est: 2, Changes: true,
		Params: []Param{{Name: "plan", Type: "select", Def: "high", Opts: opts("saver", "Power saver", "balanced", "Balanced", "high", "High performance", "max", "Maximum performance")}},
		Say: func(p map[string]any) string {
			return map[string]string{"saver": "switch to the power saver plan", "balanced": "switch to the balanced plan", "high": "switch to the high performance plan", "max": "switch to the maximum plan"}[Str(p, "plan")]
		}},
	{K: "game", Title: "Game Mode", Group: "Performance", Module: "Super Optimizer", Est: 2, Changes: true,
		Params: []Param{{Name: "on", Type: "select", Def: "on", Opts: opts("on", "Turn on", "off", "Turn off")}},
		Say: func(p map[string]any) string {
			if Str(p, "on") == "off" {
				return "turn off Game Mode"
			}
			return "turn on Game Mode"
		}},
	{K: "closeApp", Title: "Close an app", Group: "Performance", Module: "System", Est: 3, Changes: true, Params: []Param{{Name: "app", Type: "select", Def: "OneDrive", Opts: same(Apps)}},
		Say: func(p map[string]any) string { return "close " + Str(p, "app") }},
	{K: "openApp", Title: "Open an app or file", Group: "Performance", Module: "System", Est: 3, Changes: true, Params: []Param{{Name: "path", Type: "text", Def: "", Label: "Path"}},
		Say: func(p map[string]any) string {
			if path := Str(p, "path"); path != "" {
				return "open " + lastPart(path)
			}
			return "open an app or file"
		}},
	{K: "cmd", Title: "Run a command or script", Group: "Performance", Module: "System", Est: 10, Changes: true,
		Params: []Param{{Name: "cmd", Type: "text", Def: "", Label: "Command"}, {Name: "as", Type: "select", Def: "user", Opts: opts("user", "As your user")}},
		Say: func(p map[string]any) string {
			c := Str(p, "cmd")
			if c == "" {
				return "run a command"
			}
			if len([]rune(c)) > 30 {
				c = string([]rune(c)[:30]) + "…"
			}
			return "run “" + c + "”"
		}},
	{K: "widget", Title: "Open or close the widget", Group: "ATLAS and notifications", Module: "ATLAS", Est: 1, Changes: true,
		Params: []Param{{Name: "st", Type: "select", Def: "open", Opts: opts("open", "Open it", "close", "Close it")}},
		Say: func(p map[string]any) string {
			if Str(p, "st") == "close" {
				return "close the widget"
			}
			return "open the widget"
		}},
	{K: "mute", Title: "Mute notifications", Group: "ATLAS and notifications", Module: "Windows", Est: 1, Changes: true, Params: []Param{num("min", 60, 5, 480, "min", "For", 5)},
		Say: func(p map[string]any) string { return fmt.Sprintf("mute notifications for %d min", Int(p, "min")) }},
	{K: "wait", Title: "Wait before continuing", Group: "Control and power", Module: "Control", Params: []Param{num("min", 5, 1, 120, "min", "Wait")},
		Say: func(p map[string]any) string { return fmt.Sprintf("wait %d min", Int(p, "min")) }},
	{K: "power", Title: "Sleep, restart or shut down", Group: "Control and power", Module: "Windows", Changes: true,
		Params: []Param{{Name: "what", Type: "select", Def: "sleep", Opts: opts("sleep", "Sleep", "restart", "Restart", "off", "Shut down")}, num("count", 60, 0, 600, "s", "Countdown")},
		Say: func(p map[string]any) string {
			a := map[string]string{"sleep": "put the PC to sleep", "restart": "restart the PC", "off": "shut down the PC"}[Str(p, "what")]
			if Int(p, "count") > 0 {
				return fmt.Sprintf("%s (with %d s to cancel)", a, Int(p, "count"))
			}
			return a
		}},
}

func nonEmpty(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

func lastPart(p string) string {
	p = strings.TrimRight(p, `\/`)
	if i := strings.LastIndexAny(p, `\/`); i >= 0 {
		return p[i+1:]
	}
	return p
}

func splitList(s string) []string {
	var out []string
	for _, x := range strings.Split(s, ",") {
		if x = strings.TrimSpace(x); x != "" {
			out = append(out, x)
		}
	}
	return out
}

// Catalog is one of the three catalogs: "t", "c" or "a".
func Catalog(stage string) []Def {
	switch stage {
	case "t":
		return Triggers
	case "c":
		return Conds
	}
	return Acts
}

// Find finds a kind in a catalog.
func Find(stage, k string) (Def, bool) {
	for _, d := range Catalog(stage) {
		if d.K == k {
			return d, true
		}
	}
	return Def{}, false
}

// Groups are a catalog's groups, in order.
func Groups(stage string) []string {
	var out []string
	seen := map[string]bool{}
	for _, d := range Catalog(stage) {
		if !seen[d.Group] {
			seen[d.Group] = true
			out = append(out, d.Group)
		}
	}
	return out
}

// Say is an item's sentence.
func Say(stage string, it core.RoutineItem) string {
	d, ok := Find(stage, it.K)
	if !ok || d.Say == nil {
		return it.K
	}
	return d.Say(withDefaults(d, it.P))
}

// NewItem is a kind with its default options.
func NewItem(stage, k string) core.RoutineItem {
	d, _ := Find(stage, k)
	return core.RoutineItem{K: k, P: withDefaults(d, nil)}
}

// withDefaults fills the options an item doesn't have.
func withDefaults(d Def, p map[string]any) map[string]any {
	out := map[string]any{}
	for _, pr := range d.Params {
		switch v := pr.Def.(type) {
		case nil:
			if pr.Type == "date" {
				out[pr.Name] = tomorrow()
			} else if pr.Type == "drive" {
				out[pr.Name] = DefaultDrive
			} else {
				out[pr.Name] = ""
			}
		case []int:
			l := make([]any, len(v))
			for i, x := range v {
				l[i] = float64(x)
			}
			out[pr.Name] = l
		case []string:
			l := make([]any, len(v))
			for i, x := range v {
				l[i] = x
			}
			out[pr.Name] = l
		case int:
			out[pr.Name] = float64(v)
		default:
			out[pr.Name] = v
		}
	}
	for k, v := range p {
		out[k] = v
	}
	return out
}

// Changes reports whether an action changes the PC. "Windows Update"
// only changes it when it downloads or installs.
func Changes(it core.RoutineItem) bool {
	if it.K == "winUpd" {
		return Str(it.P, "mode") != "search" && Str(it.P, "mode") != ""
	}
	d, ok := Find("a", it.K)
	return ok && d.Changes
}
