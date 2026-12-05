// Package schedule registers ATLAS's maintenance jobs with the system's own
// scheduler: Task Scheduler on Windows, systemd user timers on Linux. A job
// runs "atlas -run <job>", which only reads and records: it looks for
// software, checks for updates or finds things to tidy, and the results
// wait in ATLAS and Activity History. Nothing is installed, updated or
// removed without you.
package schedule

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

// Job describes one job.
type Job struct {
	Job   core.ScheduleJob
	Title string
	// Done is what "atlas -run" prints when it worked.
	Explain string
}

// Jobs are the jobs ATLAS can schedule, in display order.
var Jobs = []Job{
	{core.JobScan, "Look for installed software", "Keeps the Software list and Insights current."},
	{core.JobUpdates, "Check for updates", "Finds updates; installing them still waits for you."},
	{core.JobTidy, "Look for things to tidy", "Finds caches and leftovers; nothing is removed."},
}

// JobByName finds a job.
func JobByName(name string) (Job, bool) {
	for _, j := range Jobs {
		if string(j.Job) == name {
			return j, true
		}
	}
	return Job{}, false
}

// taskInfo is what the scheduler says about one job.
type taskInfo struct {
	exists     bool
	next, last string
	where      string
}

type platform interface {
	supported() (bool, string)
	list(ctx context.Context) (map[core.ScheduleJob]taskInfo, error)
	set(ctx context.Context, j Job, every, exe string) error
	remove(ctx context.Context, j Job) error
}

// Service implements core.ScheduleService.
type Service struct {
	p        platform
	exe      string
	settings string // remembers how often each job runs
	rec      core.ActivityRecorder
	log      *slog.Logger
	mu       sync.Mutex
}

// New creates the service. exe is the ATLAS program the jobs run.
func New(exe, dataDir string, rec core.ActivityRecorder, log *slog.Logger) *Service {
	return newService(newPlatform(), exe, dataDir, rec, log)
}

func newService(p platform, exe, dataDir string, rec core.ActivityRecorder, log *slog.Logger) *Service {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	s := &Service{p: p, exe: exe, rec: rec, log: log}
	if dataDir != "" {
		s.settings = filepath.Join(dataDir, "schedule.json")
	}
	return s
}

// List reads every job's schedule. It only reads.
func (s *Service) List(ctx context.Context) (core.ScheduleReport, error) {
	r := core.ScheduleReport{At: time.Now()}
	r.Supported, r.Note = s.p.supported()
	infos := map[core.ScheduleJob]taskInfo{}
	var err error
	if r.Supported {
		infos, err = s.p.list(ctx)
	}
	every := s.load()
	for _, j := range Jobs {
		t := core.ScheduledTask{Job: j.Job, Title: j.Title}
		if in, ok := infos[j.Job]; ok && in.exists {
			t.Every, t.NextRun, t.LastRun, t.Where = every[string(j.Job)], in.next, in.last, in.where
			if t.Every == "" {
				t.Every = "custom"
			}
		}
		r.Tasks = append(r.Tasks, t)
	}
	return r, err
}

// ValidEvery reports whether every is a schedule ATLAS offers.
func ValidEvery(every string) bool {
	return every == "" || every == "daily" || every == "weekly" || every == "monthly"
}

// Set schedules a job, or removes its schedule when every is "".
func (s *Service) Set(ctx context.Context, job core.ScheduleJob, every string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j, ok := JobByName(string(job))
	summary, err := "", error(nil)
	switch {
	case !ok:
		err = fmt.Errorf("ATLAS has no job called %q", job)
	case !ValidEvery(every):
		err = fmt.Errorf("%q isn't daily, weekly or monthly", every)
	case s.exe == "":
		err = fmt.Errorf("ATLAS couldn't find its own program file")
	default:
		if sup, note := s.p.supported(); !sup {
			err = fmt.Errorf("%s", note)
			break
		}
		if every == "" {
			err = s.p.remove(ctx, j)
			summary = j.Title + " will no longer run on its own."
		} else {
			err = s.p.set(ctx, j, every, s.exe)
			summary = fmt.Sprintf("%s will run %s. Results wait in ATLAS; nothing is changed without you.", j.Title, phrase(every))
		}
		if err == nil {
			all := s.load()
			if every == "" {
				delete(all, string(j.Job))
			} else {
				all[string(j.Job)] = every
			}
			if serr := s.store(all); serr != nil {
				s.log.Error("save schedule", "error", serr)
			}
		}
	}
	title := "Scheduled: " + j.Title
	kind := "schedule.set"
	if every == "" {
		title, kind = "Unscheduled: "+j.Title, "schedule.remove"
	}
	if j.Title == "" {
		title = "Scheduled: " + string(job)
	}
	a := core.Activity{At: time.Now(), Kind: kind, Title: title, Outcome: core.OutcomeSuccess, Summary: summary,
		Details: "Runs: " + s.exe + " -run " + string(job)}
	if err != nil {
		a.Outcome, a.Summary = core.OutcomeFailed, "Not changed: "+err.Error()
		summary = ""
	}
	if s.rec != nil {
		if _, rerr := s.rec.AddActivity(context.WithoutCancel(ctx), a); rerr != nil {
			s.log.Error("record activity", "error", rerr)
		}
	}
	return summary, err
}

func phrase(every string) string {
	switch every {
	case "daily":
		return "every day"
	case "weekly":
		return "every week"
	case "monthly":
		return "every month"
	}
	return every
}

func (s *Service) load() map[string]string {
	out := map[string]string{}
	if s.settings != "" {
		if b, err := os.ReadFile(s.settings); err == nil {
			_ = json.Unmarshal(b, &out)
		}
	}
	return out
}

func (s *Service) store(all map[string]string) error {
	if s.settings == "" {
		return nil
	}
	b, _ := json.MarshalIndent(all, "", "  ")
	if err := os.MkdirAll(filepath.Dir(s.settings), 0o700); err != nil {
		return err
	}
	return os.WriteFile(s.settings, b, 0o600)
}

var _ core.ScheduleService = (*Service)(nil)
