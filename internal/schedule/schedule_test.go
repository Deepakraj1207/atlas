package schedule

import (
	"bytes"
	"context"
	"encoding/xml"
	"strings"
	"testing"
	"time"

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

func TestTaskXML(t *testing.T) {
	now := time.Date(2026, 12, 5, 9, 0, 0, 0, time.Local)
	j, _ := JobByName("tidy")
	x := taskXML(j, "weekly", `C:\Users\O'Brien\A&B\atlas.exe`, now)
	var task struct {
		Triggers struct {
			Cal struct {
				Start string `xml:"StartBoundary"`
				Week  *struct {
					Days struct {
						Sunday *struct{} `xml:"Sunday"`
					} `xml:"DaysOfWeek"`
				} `xml:"ScheduleByWeek"`
			} `xml:"CalendarTrigger"`
		}
		Exec struct {
			Command   string
			Arguments string
		} `xml:"Actions>Exec"`
	}
	// encoding/xml refuses a UTF-16 declaration; the body is the same.
	body := strings.Replace(x, `encoding="UTF-16"`, `encoding="UTF-8"`, 1)
	if err := xml.Unmarshal([]byte(body), &task); err != nil {
		t.Fatalf("%v\n%s", err, x)
	}
	if task.Exec.Command != "powershell.exe" {
		t.Errorf("command %q", task.Exec.Command)
	}
	want := `-NoProfile -NonInteractive -WindowStyle Hidden -Command "& 'C:\Users\O''Brien\A&B\atlas.exe' -run tidy"`
	if task.Exec.Arguments != want {
		t.Errorf("arguments\n got %s\nwant %s", task.Exec.Arguments, want)
	}
	if task.Triggers.Cal.Start != "2026-12-05T12:37:00" || task.Triggers.Cal.Week == nil || task.Triggers.Cal.Week.Days.Sunday == nil {
		t.Errorf("trigger %+v", task.Triggers.Cal)
	}
	for every, el := range map[string]string{"daily": "<ScheduleByDay>", "monthly": "<Day>1</Day>"} {
		if !strings.Contains(taskXML(j, every, `C:\a.exe`, now), el) {
			t.Errorf("%s: no %s", every, el)
		}
	}
	b := utf16File("A€")
	if !bytes.Equal(b, []byte{0xFF, 0xFE, 'A', 0, 0xAC, 0x20}) {
		t.Errorf("utf16 % x", b)
	}
}
