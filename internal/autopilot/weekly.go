package autopilot

import (
	"context"
	"fmt"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

// What the weekly report reads from Scheduled Tasks (StellarHub's
// autopilot.week_counts and weekly._calm_moment).

// activeFor: you touched the PC in the last 10 minutes.
const activeFor = 10 * time.Minute

// WeekCounts is what the routines did between start and end: runs (a run
// skipped because a condition was not met is not one), GB freed, programs
// updated and, of those, drivers (Driver Updater steps), runs that failed.
// A routine with "Include it in the weekly summary" off is left out.
func (s *Service) WeekCounts(start, end time.Time) core.WeekCounts {
	off := map[string]bool{}
	if rs, err := s.loadRoutines(); err == nil {
		for _, r := range rs {
			if !r.Notify.Weekly {
				off[r.ID] = true
			}
		}
	}
	var out core.WeekCounts
	for _, e := range s.loadLog() {
		if e.When.Before(start) || !e.When.Before(end) || e.St == "skip" || off[e.RID] {
			continue
		}
		out.Runs++
		out.GB += e.GB
		out.Upd += e.Upd
		if e.St == "bad" {
			out.Bad++
		}
		for _, st := range e.Steps {
			var n, total int
			if _, err := fmt.Sscanf(st.Text, "%d of %d drivers installed", &n, &total); err == nil {
				out.Drv += n
			}
		}
	}
	out.Drv = min(out.Drv, out.Upd)
	return out
}

// Moment is true when you are at the PC and free: input in the last 10
// minutes, no quiet hours, nothing in full screen, no profile with Calm
// ATLAS on.
func (s *Service) Moment() bool {
	if idle, ok := s.p.idle(); ok && idle >= activeFor {
		return false
	}
	nt := s.Notify()
	if nt.Quiet && inWindow(s.now().Format("15:04"), nt.QFrom, nt.QTo) {
		return false
	}
	if s.p.fullscreen() > 0 {
		return false
	}
	return !s.calm()
}

// Notice shows a system notification (the weekly report's).
func (s *Service) Notice(title, body string) {
	if err := s.p.notify(context.Background(), title, body, false); err != nil {
		s.log.Warn("notification", "error", err)
	}
}
