package bench

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

type recorder struct{ acts []core.Activity }

func (r *recorder) AddActivity(_ context.Context, a core.Activity) (int64, error) {
	r.acts = append(r.acts, a)
	return 1, nil
}

func quick(dir string, rec core.ActivityRecorder) *Service {
	s := New(dir, rec, nil)
	s.span, s.diskBytes = 50*time.Millisecond, 8<<20
	return s
}

func TestRunSavesHistoryAndCleansUp(t *testing.T) {
	dir := t.TempDir()
	rec := &recorder{}
	s := quick(dir, rec)
	var steps []core.BenchProgress
	run, err := s.Run(context.Background(), func(p core.BenchProgress) { steps = append(steps, p) })
	if err != nil {
		t.Fatal(err)
	}
	if len(run.Results) != 5 || len(steps) != 5 || steps[4].Step != 5 {
		t.Fatalf("results %+v steps %+v", run.Results, steps)
	}
	for _, r := range run.Results {
		if r.Err != "" || r.Value <= 0 || r.Score <= 0 {
			t.Errorf("%s: %+v", r.Title, r)
		}
	}
	if run.Score <= 0 {
		t.Error("no overall score")
	}
	if _, err := os.Stat(filepath.Join(dir, "atlas-benchmark.tmp")); !os.IsNotExist(err) {
		t.Error("test file left behind")
	}
	if _, err := s.Run(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	h, err := s.History(context.Background())
	if err != nil || len(h) != 2 || !h[0].At.After(h[1].At) {
		t.Fatalf("history %d %v", len(h), err)
	}
	if len(rec.acts) != 2 || rec.acts[0].Kind != "bench.run" {
		t.Errorf("activity %+v", rec.acts)
	}
}

func TestDiskSkippedWhenFull(t *testing.T) {
	s := quick(t.TempDir(), nil)
	s.freeSpace = func(string) (int64, bool) { return 1 << 20, true }
	run, _ := s.Run(context.Background(), nil)
	if run.Results[3].Err == "" || run.Results[3].Score != 0 || run.Results[4].Err == "" {
		t.Errorf("disk tests ran on a full drive: %+v", run.Results[3:])
	}
	if run.Score <= 0 {
		t.Error("overall should use the tests that ran")
	}
}

func TestRunCancels(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := quick(t.TempDir(), nil).Run(ctx, nil); err == nil {
		t.Error("cancelled run reported success")
	}
}

func TestStressStops(t *testing.T) {
	rec := &recorder{}
	s := quick(t.TempDir(), rec)
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(50 * time.Millisecond); cancel() }()
	start := time.Now()
	if err := s.Stress(ctx, time.Hour); err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > 5*time.Second || len(rec.acts) != 1 {
		t.Errorf("stress didn't stop or record: %v %+v", time.Since(start), rec.acts)
	}
}

func TestScore(t *testing.T) {
	if Score(core.BenchMemory, 12) != 1000 || Score(core.BenchMemory, 24) != 2000 || Score(core.BenchMemory, 0) != 0 {
		t.Error("score")
	}
	if overall([]core.BenchResult{{Score: 500}, {Score: 2000}, {Score: 0}}) != 1000 {
		t.Error("geometric mean")
	}
}
