package schedule

import (
	"context"
	"testing"

	"github.com/deepakraj1207/atlas/internal/core"
)

type recorder struct{ acts []core.Activity }

func (r *recorder) AddActivity(_ context.Context, a core.Activity) (int64, error) {
	r.acts = append(r.acts, a)
	return 1, nil
}

type fake struct {
	sup   bool
	tasks map[core.ScheduleJob]taskInfo
}

func (f *fake) supported() (bool, string) { return f.sup, "no scheduler" }
func (f *fake) list(context.Context) (map[core.ScheduleJob]taskInfo, error) {
	return f.tasks, nil
}
func (f *fake) set(_ context.Context, j Job, every, exe string) error {
	f.tasks[j.Job] = taskInfo{exists: true, next: "soon"}
	return nil
}
func (f *fake) remove(_ context.Context, j Job) error {
	delete(f.tasks, j.Job)
	return nil
}

func TestSetAndList(t *testing.T) {
	f := &fake{sup: true, tasks: map[core.ScheduleJob]taskInfo{}}
	rec := &recorder{}
	s := newService(f, "/opt/atlas", t.TempDir(), rec, nil)
	sum, err := s.Set(context.Background(), core.JobUpdates, "weekly")
	if err != nil || sum == "" {
		t.Fatal(sum, err)
	}
	r, _ := s.List(context.Background())
	if !r.Supported || len(r.Tasks) != 3 || r.Tasks[1].Every != "weekly" || r.Tasks[1].NextRun != "soon" || r.Tasks[0].Every != "" {
		t.Fatalf("%+v", r)
	}
	if _, err := s.Set(context.Background(), core.JobUpdates, ""); err != nil {
		t.Fatal(err)
	}
	r, _ = s.List(context.Background())
	if r.Tasks[1].Every != "" {
		t.Errorf("still scheduled %+v", r.Tasks[1])
	}
	if len(rec.acts) != 2 || rec.acts[0].Kind != "schedule.set" || rec.acts[1].Kind != "schedule.remove" {
		t.Errorf("%+v", rec.acts)
	}
}

func TestSetRefuses(t *testing.T) {
	rec := &recorder{}
	s := newService(&fake{sup: true, tasks: map[core.ScheduleJob]taskInfo{}}, "/opt/atlas", "", rec, nil)
	for _, c := range []struct {
		job   core.ScheduleJob
		every string
	}{{"format", "daily"}, {core.JobScan, "hourly"}} {
		if _, err := s.Set(context.Background(), c.job, c.every); err == nil {
			t.Errorf("%s %s accepted", c.job, c.every)
		}
	}
	s = newService(&fake{sup: false, tasks: map[core.ScheduleJob]taskInfo{}}, "/opt/atlas", "", rec, nil)
	if _, err := s.Set(context.Background(), core.JobScan, "daily"); err == nil || err.Error() != "no scheduler" {
		t.Errorf("unsupported: %v", err)
	}
	for _, a := range rec.acts {
		if a.Outcome != core.OutcomeFailed {
			t.Errorf("%+v", a)
		}
	}
}

func TestTaskMadeOutsideATLAS(t *testing.T) {
	f := &fake{sup: true, tasks: map[core.ScheduleJob]taskInfo{core.JobTidy: {exists: true}}}
	r, _ := newService(f, "x", t.TempDir(), nil, nil).List(context.Background())
	if r.Tasks[2].Every != "custom" {
		t.Errorf("%+v", r.Tasks[2])
	}
}
