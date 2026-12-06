package routines

import (
	"strings"
	"testing"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

var sunday = time.Date(2026, 12, 6, 9, 0, 0, 0, time.Local) // a Sunday

func TestCatalogsAreStellarHubs(t *testing.T) {
	if len(Triggers) != 23 || len(Conds) != 15 || len(Acts) != 26 {
		t.Fatalf("catalog sizes %d/%d/%d", len(Triggers), len(Conds), len(Acts))
	}
	for _, st := range []string{"t", "c", "a"} {
		for _, d := range Catalog(st) {
			if d.Say == nil || d.Title == "" || d.Group == "" {
				t.Errorf("%s:%s is incomplete", st, d.K)
			}
			if s := Say(st, NewItem(st, d.K)); s == "" || strings.Contains(s, "%!") {
				t.Errorf("%s:%s says %q", st, d.K, s)
			}
		}
	}
	if len(Templates) != 8 {
		t.Errorf("%d templates", len(Templates))
	}
}

func TestSummary(t *testing.T) {
	r := Templates[0].Make()
	got := Summary(r)
	want := "Every Sunday at 10:00, if it’s plugged in and no game or video is in full screen: create a restore point, " +
		"clean 6 categories, check for new drivers and 1 more. Notifies you only when there’s something to decide."
	if got != want {
		t.Errorf("Summary =\n%s\nwant\n%s", got, want)
	}
	if s := Summary(New("")); !strings.HasPrefix(s, "This routine is still empty") {
		t.Errorf("empty: %s", s)
	}
}

func TestProblems(t *testing.T) {
	r := New("x")
	if p := Problems(r, nil, nil, sunday); len(p) != 2 {
		t.Errorf("empty routine: %+v", p)
	}
	r.Triggers = []core.RoutineItem{{K: "once", P: map[string]any{"date": "2026-12-01", "time": "10:00"}}, NewItem("t", "shutdown")}
	r.Acts = []core.RoutineItem{{K: "cmd", P: map[string]any{"cmd": " "}}}
	r.After.OkThen = "routine"
	p := Problems(r, []core.Routine{r}, map[string]string{"t:shutdown": "can't"}, sunday)
	var got []string
	for _, x := range p {
		got = append(got, x.Text)
	}
	want := "The “Just once” date has already passed|can't|Type the command to run|Choose which routine runs when it finishes"
	if strings.Join(got, "|") != want {
		t.Errorf("problems = %q", got)
	}
}

func TestTimetable(t *testing.T) {
	r := New("m")
	r.Triggers = []core.RoutineItem{{K: "monthly", P: map[string]any{"mode": "first", "weekday": "0", "time": "09:00"}}}
	at, ok := Next(r, sunday)
	if !ok || at.Format("2006-01-02 15:04") != "2026-12-07 09:00" {
		t.Errorf("first Monday: %v %v", at, ok)
	}
	if NextText(r, sunday) != "Next: tomorrow at 09:00" {
		t.Errorf("NextText = %q", NextText(r, sunday))
	}
	r.Triggers = []core.RoutineItem{{K: "monthly", P: map[string]any{"mode": "last", "weekday": "6", "time": "09:00"}}}
	if at, _ := Next(r, sunday); at.Format("2006-01-02") != "2026-12-27" {
		t.Errorf("last Sunday: %v", at)
	}
	r.Triggers = []core.RoutineItem{{K: "weekdays", P: map[string]any{"days": []any{2.0, 6.0}, "time": "08:30"}}}
	occ := Occurrences(r, sunday, sunday.AddDate(0, 0, 7))
	if len(occ) != 2 || occ[0].At.Format("Mon 2 15:04") != "Wed 9 08:30" || occ[1].At.Format("Mon 2") != "Sun 13" {
		t.Errorf("occurrences %+v", occ) // today's 08:30 has passed
	}
	if l := LastOccurrence(r.Triggers[0], sunday); l.Format("Mon 2006-01-02 15:04") != "Sun 2026-12-06 08:30" {
		t.Errorf("last = %v", l)
	}
	r.PausedUntil = "2026-12-10"
	if occ := Occurrences(r, sunday, sunday.AddDate(0, 0, 7)); len(occ) != 1 || occ[0].At.Day() != 13 {
		t.Errorf("paused: %+v", occ)
	}
	e := New("e")
	e.Triggers = []core.RoutineItem{{K: "everyN", P: map[string]any{"hours": 6.0}}}
	if l := LastOccurrence(e.Triggers[0], sunday); l.Hour() != 6 {
		t.Errorf("every 6 h: %v", l)
	}
}

func TestChangesAndDefaults(t *testing.T) {
	if Changes(NewItem("a", "drvScan")) || !Changes(NewItem("a", "clean")) || Changes(NewItem("a", "scanDisk")) {
		t.Error("Changes")
	}
	if !Changes(core.RoutineItem{K: "winUpd", P: map[string]any{"mode": "install"}}) {
		t.Error("installing Windows updates changes the PC")
	}
	it := NewItem("t", "diskBelow")
	if Str(it.P, "drive") != DefaultDrive || Int(it.P, "gb") != 50 {
		t.Errorf("defaults %+v", it.P)
	}
}
