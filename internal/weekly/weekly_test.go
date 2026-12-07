package weekly

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

type fakeRec struct{ acts []core.Activity }

func (f *fakeRec) AddActivity(_ context.Context, a core.Activity) (int64, error) {
	f.acts = append(f.acts, a)
	return int64(len(f.acts)), nil
}

type fakeHealth struct {
	level, text string
	alert       bool
	boot        bool
}

func (h fakeHealth) Headline(int) (string, string, bool) { return h.level, h.text, h.level != "" }
func (h fakeHealth) Alert() (string, string, string, bool) {
	return "S1", "warn", "Startup takes longer than it used to.", h.alert
}
func (h fakeHealth) BootSlower() bool { return h.boot }

type world struct {
	now      time.Time
	on       bool
	day      int
	moment   bool
	acts     []core.Activity
	tasks    core.WeekCounts
	pending  map[string]core.PendingEntry
	routines []core.Routine
	notes    []string
	shown    bool
	health   Health
	rec      *fakeRec
}

func newWorld(t *testing.T, now time.Time) (*world, *Service) {
	w := &world{now: now, on: true, day: 6, moment: true, rec: &fakeRec{},
		routines: []core.Routine{{ID: "r", On: true, Acts: []core.RoutineItem{{K: "clean"}}}}}
	s := New(Deps{
		Dir:      t.TempDir(),
		Activity: func(context.Context, int) ([]core.Activity, error) { return w.acts, nil },
		Tasks:    func(time.Time, time.Time) core.WeekCounts { return w.tasks },
		Pending:  func() map[string]core.PendingEntry { return w.pending },
		Routines: func() []core.Routine { return w.routines },
		Settings: func() (bool, int) { return w.on, w.day },
		Moment:   func() bool { return w.moment },
		Notify:   func(title, body string) { w.notes = append(w.notes, title+": "+body) },
		Shown:    func() bool { return w.shown },
		Rec:      w.rec,
		Now:      func() time.Time { return w.now },
		Loc:      time.UTC,
	})
	s.d.Health = nil
	return w, s
}

func at(y int, m time.Month, d, h int) time.Time { return time.Date(y, m, d, h, 0, 0, 0, time.UTC) }

func TestSlot(t *testing.T) {
	// Sunday 29 Nov 2026 is week 48.
	sl := SlotOf(at(2026, 11, 29, 19), 6, time.UTC)
	if sl.ID != "2026-W48" || !sl.Due.Equal(at(2026, 11, 29, 18)) || !sl.Start.Equal(at(2026, 11, 22, 18)) || !sl.Until.Equal(at(2026, 12, 3, 0)) {
		t.Fatalf("%+v", sl)
	}
	// Before 18:00 on Sunday: last week's.
	if sl := SlotOf(at(2026, 11, 29, 17), 6, time.UTC); sl.ID != "2026-W47" {
		t.Fatalf("%+v", sl)
	}
	// Wednesday, Monday as the day.
	if sl := SlotOf(at(2026, 12, 2, 9), 0, time.UTC); !sl.Due.Equal(at(2026, 11, 30, 18)) || sl.ID != "2026-W49" {
		t.Fatalf("%+v", sl)
	}
}

func TestLines(t *testing.T) {
	a := activityCounts([]core.Activity{
		{At: at(2026, 11, 25, 9), X: core.Tally{K: "freed", B: 3 << 30}},
		{At: at(2026, 11, 25, 9), X: core.Tally{K: "upd", N: 2}},
		{At: at(2026, 11, 26, 9), X: core.Tally{K: "drv", N: 1}},
		{At: at(2026, 11, 26, 9), X: core.Tally{K: "rm", N: 1}},
		{At: at(2026, 11, 27, 9), X: core.Tally{K: "fixed", N: 4}},
		{At: at(2026, 11, 20, 9), X: core.Tally{K: "rm", N: 5}}, // the week before
		{At: at(2026, 11, 27, 9), Kind: "scan"},
	}, at(2026, 11, 22, 18), at(2026, 11, 29, 18))
	lines := linesFor(a, core.WeekCounts{Runs: 3, GB: 1.2, Upd: 5, Drv: 2})
	want := []core.WeeklyLine{{K: "freed", GB: 4.2}, {K: "upd", Apps: 5, Drv: 3}, {K: "rm", N: 1}, {K: "fixed", N: 4}, {K: "runs", N: 3}}
	if len(lines) != len(want) {
		t.Fatalf("%+v", lines)
	}
	for i := range want {
		if lines[i] != want[i] {
			t.Fatalf("line %d: %+v, want %+v", i, lines[i], want[i])
		}
	}
	if got := NoteText(core.WeeklyReport{Lines: lines, Health: &core.WeeklyHealth{Level: "ok"}}); got != "4.2 GB freed, 5 apps updated, 3 drivers updated, health steady." {
		t.Fatal(got)
	}
	if lines := linesFor(actCounts{b: 10 << 20}, core.WeekCounts{}); len(lines) != 0 {
		t.Fatal("0.01 GB freed says nothing")
	}
}

func TestOneReportAWeekAtTheRightMoment(t *testing.T) {
	w, s := newWorld(t, at(2026, 11, 20, 12))
	if _, ok := s.Tick(context.Background()); ok {
		t.Fatal("a report before ATLAS ran 5 days")
	}
	w.acts = []core.Activity{{At: at(2026, 11, 25, 9), X: core.Tally{K: "freed", B: 2 << 30}}}
	w.now = at(2026, 11, 29, 17)
	s.handled = ""
	if _, ok := s.Tick(context.Background()); ok {
		t.Fatal("a report before 18:00")
	}
	w.now, w.moment = at(2026, 11, 29, 18), false
	if _, ok := s.Tick(context.Background()); ok {
		t.Fatal("a report while you were away")
	}
	w.moment = true
	r, ok := s.Tick(context.Background())
	if !ok || r.ID != "2026-W48" || r.From != "2026-11-23" || r.To != "2026-11-29" || len(r.Lines) != 1 || r.Lines[0].GB != 2 {
		t.Fatalf("%+v %v", r, ok)
	}
	if len(w.notes) != 1 || w.notes[0] != "Your week with ATLAS: 2.0 GB freed." {
		t.Fatalf("notes %v", w.notes)
	}
	if len(w.rec.acts) != 1 || w.rec.acts[0].Title != "Weekly report ready" || w.rec.acts[0].Summary != "23 Nov – 29 Nov" {
		t.Fatalf("activity %+v", w.rec.acts)
	}
	// The same week never twice, even after a restart.
	s2 := New(s.d)
	if _, ok := s2.Tick(context.Background()); ok {
		t.Fatal("the same week twice")
	}
	got, ok := s2.Latest()
	if !ok || got.ID != "2026-W48" || got.Seen {
		t.Fatalf("latest %+v", got)
	}
	if !s2.Dismiss("2026-W48") {
		t.Fatal("dismiss")
	}
	if got, _ := s2.Latest(); !got.Seen {
		t.Fatal("not seen")
	}
}

func TestCatchUpThenSkip(t *testing.T) {
	w, s := newWorld(t, at(2026, 11, 10, 12))
	s.Tick(context.Background()) // since
	w.acts = []core.Activity{{At: at(2026, 11, 25, 9), X: core.Tally{K: "rm", N: 1}}}
	w.shown = true
	w.now = at(2026, 12, 2, 10) // Wednesday: still within the catch-up days
	s.handled = ""
	if r, ok := s.Tick(context.Background()); !ok || r.ID != "2026-W48" {
		t.Fatalf("no catch-up: %+v", r)
	}
	if len(w.notes) != 0 {
		t.Fatal("a notification while ATLAS is on screen")
	}
	// Away for two weeks: those weeks are skipped, not caught up.
	w.now = at(2026, 12, 17, 10) // Thursday after week 50's Sunday
	s.handled = ""
	if _, ok := s.Tick(context.Background()); ok {
		t.Fatal("a week caught up after its catch-up days")
	}
}

func TestQuietWeekAndTips(t *testing.T) {
	w, s := newWorld(t, at(2026, 11, 10, 12))
	s.Tick(context.Background())
	w.now = at(2026, 11, 29, 19)
	s.handled = ""
	if _, ok := s.Tick(context.Background()); ok {
		t.Fatal("an empty week made a report")
	}
	// Standing advice alone doesn't make a report; a tip about the PC does.
	w.routines = nil
	w.pending = map[string]core.PendingEntry{"apps": {N: 6, At: at(2026, 12, 4, 9)}, "junk": {N: 2.6, At: at(2026, 12, 4, 9)}}
	w.now = at(2026, 12, 6, 19)
	s.handled = ""
	r, ok := s.Tick(context.Background())
	if !ok || len(r.Lines) != 0 || r.Tip == nil || r.Tip.K != "updates" || r.Tip.N != 6 {
		t.Fatalf("%+v %v", r, ok)
	}
	if NoteText(r) != "Weekly report ready" {
		t.Fatal(NoteText(r))
	}
	// Never the same tip two weeks running.
	w.pending = map[string]core.PendingEntry{"apps": {N: 6, At: at(2026, 12, 12, 9)}, "junk": {N: 2.6, At: at(2026, 12, 12, 9)}}
	w.now = at(2026, 12, 13, 19)
	s.handled = ""
	r, ok = s.Tick(context.Background())
	if !ok || r.Tip == nil || r.Tip.K != "junk" || r.Tip.GB != 2.6 {
		t.Fatalf("%+v %v", r.Tip, ok)
	}
	// A stale count is no tip.
	if s.pending("apps", at(2027, 1, 1, 0)) != 0 {
		t.Fatal("a stale count")
	}
}

func TestHealthAndRestoreTips(t *testing.T) {
	w, s := newWorld(t, at(2026, 11, 10, 12))
	s.d.Health = fakeHealth{level: "warn", text: "Health: one thing to look at.", alert: true}
	r, ok := s.build(context.Background(), at(2026, 11, 22, 18), at(2026, 11, 29, 18), at(2026, 11, 29, 19), "", "x", at(2026, 11, 29, 0), time.Time{})
	if !ok || r.Health == nil || r.Health.Level != "warn" || r.Tip == nil || r.Tip.K != "alert" || r.Tip.ID != "S1" {
		t.Fatalf("%+v", r)
	}
	if NoteText(r) != "health: one thing to look at." {
		t.Fatal(NoteText(r))
	}
	// A restore point ATLAS made 40 days ago: the restore tip (with a line).
	s.d.Health = nil
	w.acts = []core.Activity{
		{At: at(2026, 11, 25, 9), X: core.Tally{K: "fixed", N: 1}},
		{At: at(2026, 10, 20, 9), Kind: "optimizer.restorepoint", Outcome: core.OutcomeSuccess},
	}
	r, ok = s.build(context.Background(), at(2026, 11, 22, 18), at(2026, 11, 29, 18), at(2026, 11, 29, 19), "", "x", at(2026, 11, 29, 0), time.Time{})
	if !ok || r.Tip == nil || r.Tip.K != "restore" {
		t.Fatalf("%+v", r.Tip)
	}
	// Unknown without administrator mode: no restore tip.
	w.acts = w.acts[:1]
	r, _ = s.build(context.Background(), at(2026, 11, 22, 18), at(2026, 11, 29, 18), at(2026, 11, 29, 19), "", "x", at(2026, 11, 29, 0), time.Time{})
	if r.Tip != nil {
		t.Fatalf("%+v", r.Tip)
	}
}

func TestOffMeansNothing(t *testing.T) {
	w, s := newWorld(t, at(2026, 11, 10, 12))
	w.on = false
	if _, ok := s.Tick(context.Background()); ok {
		t.Fatal("report while off")
	}
	if _, err := os.Stat(filepath.Join(s.d.Dir, "state.json")); err == nil {
		t.Fatal("off still wrote its state")
	}
}
