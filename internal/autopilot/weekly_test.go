package autopilot

import (
	"testing"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/routines"
)

func TestWeekCountsAndMoment(t *testing.T) {
	f := setup(t)
	in, out := routines.New("Kept"), routines.New("Left out")
	out.Notify.Weekly = false
	f.save(t, in, out)
	day := time.Date(2026, 11, 25, 10, 0, 0, 0, time.Local)
	for _, e := range []core.RunEntry{
		{RID: in.ID, When: day, St: "ok", GB: 1.5, Upd: 3, Steps: []core.RunStep{{Kind: "ok", Text: "2 of 2 drivers installed"}}},
		{RID: in.ID, When: day, St: "bad"},
		{RID: in.ID, When: day, St: "skip"},                         // a condition wasn't met: not a run
		{RID: out.ID, When: day, St: "ok", GB: 9},                   // "Include it in the weekly summary" off
		{RID: in.ID, When: day.AddDate(0, 0, -10), St: "ok", GB: 9}, // the week before
	} {
		f.s.appendLog(e)
	}
	got := f.s.WeekCounts(day.AddDate(0, 0, -3), day.AddDate(0, 0, 4))
	if got != (core.WeekCounts{Runs: 2, GB: 1.5, Upd: 3, Drv: 2, Bad: 1}) {
		t.Fatalf("%+v", got)
	}

	f.now = time.Date(2026, 12, 6, 19, 0, 0, 0, time.Local)
	if !f.s.Moment() {
		t.Fatal("at the PC, nothing in full screen: a moment")
	}
	f.p.idleD = 11 * time.Minute
	if f.s.Moment() {
		t.Fatal("away from the PC")
	}
	f.p.idleD, f.p.fs = 0, 3
	if f.s.Moment() {
		t.Fatal("a game in full screen")
	}
	f.p.fs = 0
	f.now = time.Date(2026, 12, 6, 23, 30, 0, 0, time.Local)
	if f.s.Moment() {
		t.Fatal("quiet hours")
	}
}
