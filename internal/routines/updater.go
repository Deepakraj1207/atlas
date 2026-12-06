package routines

import (
	"fmt"
	"strings"

	"github.com/deepakraj1207/atlas/internal/core"
)

// Program Updater's Schedule tab is kept as one routine in Scheduled
// Tasks, so the same engine runs it, logs it and asks before it changes
// the PC.

// UpdaterRoutineID is the routine the Schedule tab keeps.
const UpdaterRoutineID = "updater-schedule"

// UpdaterRoutineName is its name in Scheduled Tasks.
const UpdaterRoutineName = "Update automatically"

// UpdaterRoutine turns the Schedule tab's settings into its routine.
// windows says whether Windows Update, Defender and the Store exist.
func UpdaterRoutine(sc core.UpdSchedule, windows bool) core.Routine {
	r := New(UpdaterRoutineName)
	r.ID = UpdaterRoutineID
	at := fmt.Sprintf("%02d:00", sc.From)
	switch sc.Freq {
	case "day":
		r.Triggers = []core.RoutineItem{t("daily", map[string]any{"time": at})}
	case "month":
		r.Triggers = []core.RoutineItem{t("monthly", map[string]any{"mode": "day", "day": float64(1), "time": at})}
	default:
		r.Triggers = []core.RoutineItem{t("weekdays", map[string]any{"days": []any{float64(sc.Day)}, "time": at})}
	}
	to := fmt.Sprintf("%02d:00", sc.To%24)
	r.CondMode = "all"
	r.Conds = []core.RoutineItem{c("window", map[string]any{"from": at, "to": to})}
	if sc.Plugged {
		r.Conds = append(r.Conds, c("plugged"))
	}
	if sc.NoGame {
		r.Conds = append(r.Conds, c("noFull"))
	}
	var acts []core.RoutineItem
	if windows && sc.Inc["windows"] {
		acts = append(acts, a("winUpd", map[string]any{"mode": "install"}), a("defender"))
	}
	var cats []string
	for _, k := range []string{"apps", "runtimes", "dev"} {
		if sc.Inc[k] {
			cats = append(cats, k)
		}
	}
	if len(cats) > 0 {
		p := map[string]any{"scope": "all", "cats": strings.Join(cats, ",")}
		if len(sc.Exclude) > 0 {
			p["skip"] = strings.Join(sc.Exclude, "\n")
		}
		acts = append(acts, a("apps", p))
	}
	if windows && sc.Inc["store"] {
		p := map[string]any{}
		if len(sc.Exclude) > 0 {
			p["skip"] = strings.Join(sc.Exclude, "\n")
		}
		acts = append(acts, a("store", p))
	}
	if sc.Restore && windows && len(acts) > 0 {
		acts = append([]core.RoutineItem{a("restore")}, acts...)
	}
	r.Acts = acts
	r.On = sc.On && len(acts) > 0
	return r
}

// ApplyUpdaterSchedule puts the schedule's routine in the list: replaced
// in place, added at the end when it is on, or taken out when it is off.
func ApplyUpdaterSchedule(list []core.Routine, sc core.UpdSchedule, windows bool) []core.Routine {
	r := UpdaterRoutine(sc, windows)
	out := make([]core.Routine, 0, len(list)+1)
	found := false
	for _, x := range list {
		if x.ID != UpdaterRoutineID {
			out = append(out, x)
			continue
		}
		found = true
		if sc.On {
			r.Color, r.Notify, r.After, r.Priority, r.PausedUntil = x.Color, x.Notify, x.After, x.Priority, x.PausedUntil
			out = append(out, r)
		}
	}
	if !found && sc.On {
		out = append(out, r)
	}
	return out
}

// SkipList is an action's "skip" option: the apps never touched.
func SkipList(p map[string]any) []string {
	var out []string
	for _, l := range strings.Split(Str(p, "skip"), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}
