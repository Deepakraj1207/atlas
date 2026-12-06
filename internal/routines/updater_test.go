package routines

import (
	"testing"

	"github.com/deepakraj1207/atlas/internal/core"
)

func TestUpdaterRoutine(t *testing.T) {
	sc := core.DefaultUpdSchedule()
	sc.On = true
	sc.Exclude = []string{"Steam, by Valve", "VLC media player"}
	r := UpdaterRoutine(sc, true)
	if r.ID != UpdaterRoutineID || r.Name != UpdaterRoutineName || !r.On {
		t.Fatalf("routine = %+v", r)
	}
	tr := r.Triggers[0]
	if tr.K != "weekdays" || Str(tr.P, "time") != "03:00" || len(Days(tr.P, "days")) != 1 || Days(tr.P, "days")[0] != 6 {
		t.Errorf("trigger = %+v", tr)
	}
	var conds []string
	for _, c := range r.Conds {
		conds = append(conds, c.K)
	}
	if got := Join(conds, "and"); got != "window, plugged and noFull" {
		t.Errorf("conds = %s", got)
	}
	if w := r.Conds[0]; Str(w.P, "from") != "03:00" || Str(w.P, "to") != "05:00" {
		t.Errorf("window = %+v", w.P)
	}
	var acts []string
	for _, a := range r.Acts {
		acts = append(acts, a.K)
	}
	if got := Join(acts, "and"); got != "restore, winUpd, defender, apps and store" {
		t.Errorf("acts = %s", got)
	}
	apps := r.Acts[3]
	if Str(apps.P, "cats") != "apps" {
		t.Errorf("cats = %q (runtimes and dev are off by default)", Str(apps.P, "cats"))
	}
	if got := SkipList(apps.P); len(got) != 2 || got[0] != "Steam, by Valve" {
		t.Errorf("skip = %q", got)
	}
	if d, _ := Find("a", "apps"); d.Say(apps.P) != "update apps" {
		t.Errorf("say = %q", d.Say(apps.P))
	}
	// Elsewhere: no Windows Update, Defender, Store or restore point.
	r = UpdaterRoutine(sc, false)
	if len(r.Acts) != 1 || r.Acts[0].K != "apps" {
		t.Errorf("acts elsewhere = %+v", r.Acts)
	}
	// Nothing included: the routine stays off.
	sc.Inc = map[string]bool{}
	if UpdaterRoutine(sc, true).On {
		t.Error("a routine with nothing to do should be off")
	}
	// Monthly at 22:00 until midnight.
	sc = core.DefaultUpdSchedule()
	sc.Freq, sc.From, sc.To = "month", 22, 24
	r = UpdaterRoutine(sc, true)
	if r.Triggers[0].K != "monthly" || Str(r.Conds[0].P, "to") != "00:00" {
		t.Errorf("monthly = %+v %+v", r.Triggers[0], r.Conds[0])
	}
}

func TestApplyUpdaterSchedule(t *testing.T) {
	other := New("Mine")
	sc := core.DefaultUpdSchedule()
	sc.On = true
	list := ApplyUpdaterSchedule([]core.Routine{other}, sc, true)
	if len(list) != 2 || list[1].ID != UpdaterRoutineID {
		t.Fatalf("on: %+v", list)
	}
	// Its color and notifications, changed in Scheduled Tasks, are kept.
	list[1].Color = 5
	sc.Freq = "day"
	list = ApplyUpdaterSchedule(list, sc, true)
	if len(list) != 2 || list[1].Color != 5 || list[1].Triggers[0].K != "daily" {
		t.Errorf("update: %+v", list[1])
	}
	sc.On = false
	list = ApplyUpdaterSchedule(list, sc, true)
	if len(list) != 1 || list[0].Name != "Mine" {
		t.Errorf("off: %+v", list)
	}
}
