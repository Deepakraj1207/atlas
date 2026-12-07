// Package weekly is StellarHub's weekly report (engine/weekly.py,
// GPL-3.0): once a week, a short summary of what ATLAS did and how the
// PC's health is trending, with one useful tip.
//
// When: on the chosen day (Scheduled Tasks › Notifications, Sunday by
// default) from 18:00 local time, at the first check where you are at the
// PC (input in the last 10 minutes), outside quiet hours, with nothing in
// full screen and no profile with Calm ATLAS on. A PC that was off catches
// up for 3 more days; after that the week is skipped, so a long absence
// brings one report, never several. The id is the ISO week of the day it
// is due ("2026-W48"): one report per id, and a week never starts before
// the end of the last one, so nothing is counted twice. The first report
// waits until ATLAS has checked for 5 days.
//
// What: only existing histories, read once a week: the activity history's
// counts (space freed, apps and drivers updated, programs removed, problems
// fixed), Scheduled Tasks' log, Health over time, the counts Home keeps of
// programs to update and junk, the restore points and the routines.
//
// State: <data>/weekly/state.json {since, last, lastEnd, lastTip, reports:
// the last 8, newest first}.
package weekly

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

const (
	dueHour      = 18                 // the report is due on its day from this hour, local time
	catchUpDays  = 3                  // a PC that was off on the day catches up this many days
	firstWait    = 5 * 24 * time.Hour // ATLAS checks this long before the first report
	activeFor    = 10 * time.Minute   // you touched the PC in the last 10 minutes
	keep         = 8                  // reports kept (only the last one is shown)
	fresh        = 7 * 24 * time.Hour // a pending count older than this is stale
	junkGB       = 2.0                // "About … GB can be cleaned" from this much
	restoreDays  = 30                 // "There's no recent restore point" after this many days
	minGB        = .05                // "Freed 0.0 GB" says nothing
	activityRead = 400                // the activity entries read (a busy week fits)
)

// tips, in order: the first one that applies, never last week's.
var tips = []string{"alert", "updates", "junk", "restore", "boot", "routines"}

// soloTips may carry a report by themselves; standing advice (no recent
// restore point, no routines) only goes with a week that has something
// else to say.
var soloTips = map[string]bool{"alert": true, "updates": true, "junk": true, "boot": true}

// Health is Health over time, as the report reads it. Nil until it has
// data.
type Health interface {
	// Headline is the line for the last days: its level (ok, info, warn,
	// bad) and words.
	Headline(days int) (level, text string, ok bool)
	// Alert is the one thing worth a look, if any.
	Alert() (id, level, text string, ok bool)
	// BootSlower is true when startup got slower in the last 30 days.
	BootSlower() bool
}

// Deps are what the report reads.
type Deps struct {
	Dir string
	// Activity is the recent activity history, newest first.
	Activity func(ctx context.Context, limit int) ([]core.Activity, error)
	// Tasks is what the routines did between two times.
	Tasks  func(start, end time.Time) core.WeekCounts
	Health Health
	// Pending are Home's counts: apps (to update), junk (GB).
	Pending func() map[string]core.PendingEntry
	// RestorePoint is the newest restore point Windows lists (administrator
	// mode only; nil otherwise).
	RestorePoint func(ctx context.Context) (time.Time, bool)
	Routines     func() []core.Routine
	// Settings: whether reports are on, and their day (0 Monday … 6 Sunday).
	Settings func() (on bool, day int)
	// Moment: you are at the PC and free.
	Moment func() bool
	// Notify shows a system notification; Shown is true while ATLAS's
	// window is on screen (it says so itself).
	Notify func(title, body string)
	Shown  func() bool
	Rec    core.ActivityRecorder
	Log    *slog.Logger
	Now    func() time.Time
	Loc    *time.Location
}

// Service makes and keeps the reports.
type Service struct {
	d       Deps
	mu      sync.Mutex
	handled string // the week already decided in this run
}

// New creates the service.
func New(d Deps) *Service {
	if d.Log == nil {
		d.Log = slog.New(slog.DiscardHandler)
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Loc == nil {
		d.Loc = time.Local
	}
	return &Service{d: d}
}

type state struct {
	Since   float64             `json:"since,omitempty"`
	Last    string              `json:"last,omitempty"`
	LastEnd float64             `json:"lastEnd,omitempty"`
	LastTip string              `json:"lastTip,omitempty"`
	Reports []core.WeeklyReport `json:"reports,omitempty"`
}

func (s *Service) file() string { return filepath.Join(s.d.Dir, "state.json") }

func (s *Service) load() state {
	var st state
	if b, err := os.ReadFile(s.file()); err == nil {
		_ = json.Unmarshal(b, &st)
	}
	var rs []core.WeeklyReport
	for _, r := range st.Reports {
		if r.ID != "" {
			rs = append(rs, r)
		}
	}
	st.Reports = rs
	return st
}

func (s *Service) save(st state) {
	if err := writeJSON(s.file(), st); err != nil {
		s.d.Log.Error("weekly state", "error", err) // a full disk: nothing breaks
	}
}

// ---------------------------------------------------------------- when

// Slot is the week whose report is due at or before now: Day its date, Due
// the chosen weekday at 18:00 local time, Start a week of wall-clock time
// before it and Until the end of the catch-up days.
type Slot struct {
	ID                string
	Day               time.Time
	Due, Start, Until time.Time
}

// SlotOf is the week whose report is due at or before now. day: 0 Monday …
// 6 Sunday.
func SlotOf(now time.Time, day int, loc *time.Location) Slot {
	loc0 := now.In(loc)
	wd := (int(loc0.Weekday()) + 6) % 7 // Monday 0
	d := time.Date(loc0.Year(), loc0.Month(), loc0.Day()-((wd-day)%7+7)%7, 0, 0, 0, 0, loc)
	due := time.Date(d.Year(), d.Month(), d.Day(), dueHour, 0, 0, 0, loc)
	if due.After(loc0) {
		d = d.AddDate(0, 0, -7)
		due = time.Date(d.Year(), d.Month(), d.Day(), dueHour, 0, 0, 0, loc)
	}
	y, w := d.ISOWeek()
	return Slot{ID: fmt.Sprintf("%d-W%02d", y, w), Day: d, Due: due,
		Start: time.Date(d.Year(), d.Month(), d.Day()-7, dueHour, 0, 0, 0, loc),
		Until: time.Date(d.Year(), d.Month(), d.Day()+catchUpDays+1, 0, 0, 0, 0, loc)}
}

// ---------------------------------------------------------------- what

type actCounts struct {
	b                   float64
	upd, drv, rm, fixed int
}

// activityCounts is what the activity history counts between start and
// end. Only entries with a tally count.
func activityCounts(acts []core.Activity, start, end time.Time) actCounts {
	var out actCounts
	for _, a := range acts {
		if a.X.K == "" || a.At.Before(start) || !a.At.Before(end) {
			continue
		}
		switch a.X.K {
		case "freed":
			if a.X.B > 0 {
				out.b += float64(a.X.B)
			}
		case "upd":
			out.upd += max(a.X.N, 0)
		case "drv":
			out.drv += max(a.X.N, 0)
		case "rm":
			out.rm += max(a.X.N, 0)
		case "fixed":
			out.fixed += max(a.X.N, 0)
		}
	}
	return out
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }

// linesFor are the report's lines, in their order, each only when it is
// not zero. Scheduled Tasks' updates are programs except the drivers its
// steps installed.
func linesFor(a actCounts, t core.WeekCounts) []core.WeeklyLine {
	gb := a.b/(1<<30) + math.Max(t.GB, 0)
	tUpd, tDrv := max(t.Upd, 0), max(t.Drv, 0)
	apps := a.upd + max(0, tUpd-tDrv)
	drv := a.drv + min(tDrv, tUpd)
	var out []core.WeeklyLine
	if gb >= minGB {
		out = append(out, core.WeeklyLine{K: "freed", GB: math.Max(.1, round1(gb))})
	}
	if apps > 0 || drv > 0 {
		out = append(out, core.WeeklyLine{K: "upd", Apps: apps, Drv: drv})
	}
	if a.rm > 0 {
		out = append(out, core.WeeklyLine{K: "rm", N: a.rm})
	}
	if a.fixed > 0 {
		out = append(out, core.WeeklyLine{K: "fixed", N: a.fixed})
	}
	if t.Runs > 0 {
		out = append(out, core.WeeklyLine{K: "runs", N: t.Runs})
	}
	return out
}

var levels = map[string]bool{"ok": true, "info": true, "warn": true, "bad": true}

func (s *Service) healthHeadline() *core.WeeklyHealth {
	if s.d.Health == nil {
		return nil
	}
	lv, text, ok := s.d.Health.Headline(7)
	if !ok || !levels[lv] {
		return nil
	}
	return &core.WeeklyHealth{Level: lv, Text: strings.TrimSpace(text)}
}

func (s *Service) pending(key string, now time.Time) float64 {
	if s.d.Pending == nil {
		return 0
	}
	e, ok := s.d.Pending()[key]
	if !ok || now.Sub(e.At) > fresh || math.IsNaN(e.N) || math.IsInf(e.N, 0) || e.N <= 0 {
		return 0
	}
	return e.N
}

// restoreAge is the days since the newest restore point; false when it
// can't be known (Windows lists them only to administrators). A point
// ATLAS created (in the activity history) counts in any mode.
func (s *Service) restoreAge(ctx context.Context, acts []core.Activity, now time.Time) (float64, bool) {
	for _, a := range acts { // newest first
		if (a.Kind == "optimizer.restorepoint" || a.Kind == "backups.restorepoint") && a.Outcome == core.OutcomeSuccess {
			return math.Max(0, now.Sub(a.At).Hours()/24), true
		}
	}
	if s.d.RestorePoint == nil {
		return 0, false
	}
	newest, ok := s.d.RestorePoint(ctx)
	if !ok {
		return math.Inf(1), true // none at all
	}
	return math.Max(0, now.Sub(newest).Hours()/24), true
}

// pickTip is the first tip that applies, skipping last week's.
func (s *Service) pickTip(ctx context.Context, acts []core.Activity, now time.Time, last string) *core.WeeklyTip {
	for _, k := range tips {
		if k == last {
			continue
		}
		if t := s.tip(ctx, k, acts, now); t != nil {
			return t
		}
	}
	return nil
}

func (s *Service) tip(ctx context.Context, k string, acts []core.Activity, now time.Time) *core.WeeklyTip {
	switch k {
	case "alert":
		if s.d.Health != nil {
			if id, lv, text, ok := s.d.Health.Alert(); ok && (lv == "warn" || lv == "bad") {
				return &core.WeeklyTip{K: k, ID: id, Level: lv, Text: text}
			}
		}
	case "updates":
		if n := int(s.pending("apps", now)); n > 0 {
			return &core.WeeklyTip{K: k, N: n}
		}
	case "junk":
		if gb := s.pending("junk", now); gb >= junkGB {
			return &core.WeeklyTip{K: k, GB: round1(gb)}
		}
	case "restore":
		if age, ok := s.restoreAge(ctx, acts, now); ok && age > restoreDays {
			return &core.WeeklyTip{K: k}
		}
	case "boot":
		if s.d.Health != nil && s.d.Health.BootSlower() {
			return &core.WeeklyTip{K: k}
		}
	case "routines":
		if s.d.Routines == nil {
			return nil
		}
		for _, r := range s.d.Routines() {
			if r.On && len(r.Acts) > 0 {
				return nil
			}
		}
		return &core.WeeklyTip{K: k}
	}
	return nil
}

func date(t time.Time) string { return t.Format("2006-01-02") }

// build is the report for [start, end), or false when the week has nothing
// worth saying: no line, no health worth a look and no tip about this PC's
// own data.
func (s *Service) build(ctx context.Context, start, end, now time.Time, lastTip, id string, day, first time.Time) (core.WeeklyReport, bool) {
	var acts []core.Activity
	if s.d.Activity != nil {
		var err error
		if acts, err = s.d.Activity(ctx, activityRead); err != nil {
			s.d.Log.Warn("weekly: activity", "error", err)
		}
	}
	var tc core.WeekCounts
	if s.d.Tasks != nil {
		tc = s.d.Tasks(start, end)
	}
	lines := linesFor(activityCounts(acts, start, end), tc)
	health := s.healthHeadline()
	tip := s.pickTip(ctx, acts, now, lastTip)
	if len(lines) == 0 && (health == nil || (health.Level != "warn" && health.Level != "bad")) && (tip == nil || !soloTips[tip.K]) {
		return core.WeeklyReport{}, false
	}
	if first.IsZero() {
		first = day.AddDate(0, 0, -6)
	}
	return core.WeeklyReport{ID: id, From: date(first), To: date(day), At: now.Unix(), Lines: lines, Health: health, Tip: tip}, true
}

// ---------------------------------------------------------------- the notification

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return fmt.Sprintf(many, n)
}

// NoteText is the notification's words: "4.2 GB freed, 6 apps updated,
// health steady.", at most 3 parts and the health word.
func NoteText(r core.WeeklyReport) string {
	var parts []string
	for _, l := range r.Lines {
		switch l.K {
		case "freed":
			parts = append(parts, fmt.Sprintf("%.1f GB freed", l.GB))
		case "upd":
			if l.Apps > 0 {
				parts = append(parts, plural(l.Apps, "1 app updated", "%d apps updated"))
			}
			if l.Drv > 0 {
				parts = append(parts, plural(l.Drv, "1 driver updated", "%d drivers updated"))
			}
		case "rm":
			parts = append(parts, plural(l.N, "1 program removed", "%d programs removed"))
		case "fixed":
			parts = append(parts, plural(l.N, "1 problem fixed", "%d problems fixed"))
		case "runs":
			parts = append(parts, plural(l.N, "1 scheduled task run", "%d scheduled task runs"))
		}
	}
	if len(parts) > 3 {
		parts = parts[:3]
	}
	if h := r.Health; h != nil {
		if h.Level == "ok" || h.Level == "info" {
			parts = append(parts, "health steady")
		} else {
			parts = append(parts, "health: one thing to look at")
		}
	}
	if len(parts) == 0 {
		return "Weekly report ready"
	}
	return strings.Join(parts, ", ") + "."
}

// Range is "23 Nov – 29 Nov".
func Range(r core.WeeklyReport) string {
	day := func(s string) string {
		t, err := time.Parse("2006-01-02", s)
		if err != nil {
			return ""
		}
		return t.Format("2 Jan")
	}
	return day(r.From) + " – " + day(r.To)
}

// announce: off screen, a system notification; either way the row in
// Home › Recently.
func (s *Service) announce(ctx context.Context, r core.WeeklyReport) {
	shown := s.d.Shown != nil && s.d.Shown()
	if !shown && s.d.Notify != nil {
		s.d.Notify("Your week with ATLAS", NoteText(r))
	}
	if s.d.Rec != nil {
		a := core.Activity{At: s.d.Now(), Kind: "weekly.report", Title: "Weekly report ready", Summary: Range(r), Outcome: core.OutcomeSuccess}
		if _, err := s.d.Rec.AddActivity(context.WithoutCancel(ctx), a); err != nil {
			s.d.Log.Warn("weekly: record", "error", err)
		}
	}
}

// ---------------------------------------------------------------- the check

// Tick is called every 10 s on the Scheduled Tasks loop: is a report due?
// It returns the report it made.
func (s *Service) Tick(ctx context.Context) (core.WeeklyReport, bool) {
	if s.d.Settings == nil {
		return core.WeeklyReport{}, false
	}
	on, day := s.d.Settings()
	if !on {
		return core.WeeklyReport{}, false
	}
	now := s.d.Now()
	sl := SlotOf(now, day, s.d.Loc)
	s.mu.Lock()
	if s.handled == sl.ID {
		s.mu.Unlock()
		return core.WeeklyReport{}, false
	}
	st := s.load()
	if st.Since <= 0 {
		st.Since = float64(now.Unix())
		s.save(st)
	}
	lastEnd := time.Unix(int64(st.LastEnd), 0)
	if !now.Before(sl.Until) || st.Last == sl.ID || (st.LastEnd > 0 && !lastEnd.Before(sl.Due)) {
		s.handled = sl.ID // done, skipped, or missed for good: nothing more until next week
		s.mu.Unlock()
		return core.WeeklyReport{}, false
	}
	if now.Sub(time.Unix(int64(st.Since), 0)) < firstWait || s.d.Moment == nil || !s.d.Moment() {
		s.mu.Unlock()
		return core.WeeklyReport{}, false // not yet: the next check looks again
	}
	start := sl.Start
	if st.LastEnd > 0 && lastEnd.After(start) {
		start = lastEnd
	}
	rep, ok := s.build(ctx, start, sl.Due, now, st.LastTip, sl.ID, sl.Day, time.Time{})
	st.Last, st.LastEnd = sl.ID, float64(sl.Due.Unix())
	if ok {
		st.LastTip = ""
		if rep.Tip != nil {
			st.LastTip = rep.Tip.K
		}
		rs := []core.WeeklyReport{rep}
		for _, r := range st.Reports {
			if r.ID != rep.ID {
				rs = append(rs, r)
			}
		}
		if len(rs) > keep {
			rs = rs[:keep]
		}
		st.Reports = rs
	}
	s.save(st)
	s.handled = sl.ID
	s.mu.Unlock()
	if ok {
		s.d.Log.Info("weekly report", "id", rep.ID, "lines", len(rep.Lines))
		s.announce(ctx, rep)
	}
	return rep, ok
}

// ---------------------------------------------------------------- for the interface

// Latest is the last report.
func (s *Service) Latest() (core.WeeklyReport, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rs := s.load().Reports
	if len(rs) == 0 {
		return core.WeeklyReport{}, false
	}
	return rs[0], true
}

// Dismiss marks a report seen (its sheet was closed). False: no such
// report.
func (s *Service) Dismiss(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.load()
	for i := range st.Reports {
		if id == "" || st.Reports[i].ID == id {
			if !st.Reports[i].Seen {
				st.Reports[i].Seen = true
				s.save(st)
			}
			return true
		}
	}
	return false
}

// writeJSON writes a file atomically: its own temporary file, synced, and
// a rename retried while an antivirus or indexer holds the file a moment.
func writeJSON(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	var last error
	for range 5 {
		if last = os.Rename(tmp.Name(), path); last == nil {
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	os.Remove(tmp.Name())
	return last
}
