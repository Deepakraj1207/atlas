package tui

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/nav"
	"github.com/deepakraj1207/atlas/internal/tui/screens"
)

type fakeBench struct {
	mu      sync.Mutex
	runs    []core.BenchRun
	reqs    []core.BenchRequest
	fail    error
	cleared int
}

var benchAt = time.Date(2026, 12, 4, 10, 0, 0, 0, time.Local)

func fakeCPU(score int) *core.CPUBench {
	c := &core.CPUBench{Single: map[string]float64{}, Multi: map[string]float64{}, ScoreSingle: 1100, ScoreMulti: 1500, Score: score, Threads: 4, Cores: 2, Scaling: 3.4,
		PerCore: []core.CPUCore{{Eff: 1, Rel: 1.9, Threads: []float64{1, .9}}, {Eff: 0, Rel: 1.5, Threads: []float64{.8, .7}}}}
	for _, k := range core.BenchKernels {
		c.Single[k], c.Multi[k] = 1000, 3400
	}
	return c
}

func (f *fakeBench) Run(_ context.Context, req core.BenchRequest, progress func(core.BenchProgress)) (core.BenchRun, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reqs = append(f.reqs, req)
	progress(core.BenchProgress{Frac: .5, Title: "Measuring…", Rate: 100, Unit: "MB/s"})
	if f.fail != nil {
		return core.BenchRun{}, f.fail
	}
	r := core.BenchRun{ID: "r" + string(rune('a'+len(f.runs))), At: benchAt.Add(time.Duration(len(f.runs)) * time.Hour), Kind: req.Kind}
	switch req.Kind {
	case core.BenchFull:
		r.CPU, r.Memory = fakeCPU(1300), &core.MemBench{Copy: 20, Read: 40, Write: 30, Latency: 90, Score: 500}
		r.Disk = &core.DiskBench{Drive: "C:", SizeMB: 256, Score: 1200, Tests: map[string]core.DiskTest{"seq_q8": {Read: 3500, Write: 3000}, "rnd_q1": {Read: 50, Write: 120, ReadLat: 80, WriteLat: 30, ReadIOPS: 12000, WriteIOPS: 29000}}}
		r.Scores = map[string]int{"cpu": 1300, "memory": 500, "disk": 1200}
		r.Score = 1000
	case core.BenchCPU:
		r.CPU = fakeCPU(1400)
		r.Score = 1400
	case core.BenchDisk:
		r.Disk = &core.DiskBench{Drive: req.Drive, SizeMB: req.SizeMB, Score: 900, Tests: map[string]core.DiskTest{"seq_q8": {Read: 2000, Write: 1500}}}
		r.Score = 900
	case core.BenchNetwork:
		r.Network = &core.NetBench{Host: "speed.cloudflare.com", Server: "Amsterdam (AMS)", Latency: 12, Jitter: 2, Down: 240, Up: 40, DownMB: 180, UpMB: 30}
	case core.BenchStress:
		t, _ := req.Temp()
		r.Stress = &core.StressBench{Minutes: int(req.Duration / time.Minute), Elapsed: req.Duration.Seconds(), Threads: 4, CPUTempMax: t, RateStart: 900, RateEnd: 880, ClockStart: 4000, ClockEnd: 3900}
	}
	f.runs = append([]core.BenchRun{r}, f.runs...)
	return r, nil
}

func (f *fakeBench) Drives(context.Context) []core.BenchDrive {
	return []core.BenchDrive{{Path: "C:", Label: "Windows", Free: 200 << 30, Total: 500 << 30, System: true}, {Path: "D:", Label: "Games", Free: 50 << 30}}
}
func (f *fakeBench) History(context.Context) ([]core.BenchRun, error) { return f.runs, nil }
func (f *fakeBench) Delete(_ context.Context, id string) error {
	for i, r := range f.runs {
		if r.ID == id {
			f.runs = append(f.runs[:i], f.runs[i+1:]...)
			return nil
		}
	}
	return errors.New("gone")
}
func (f *fakeBench) Clear(context.Context) (int, error) {
	n := len(f.runs)
	f.runs, f.cleared = nil, n
	return n, nil
}

func TestBenchmarkOverviewScoresAndExplains(t *testing.T) {
	m, f := bootMore(t)
	m = open(t, m, nav.BenchmarkTesting, "Overview")
	mustShow(t, m.View(), "Benchmark Testing", "[Overview]", "Processor", "Graphics", "Stress test", "History",
		"Not measured yet", "The full benchmark measures the processor, memory and disk", "Not measured in a terminal", "Press Enter")
	m = press(t, m, "enter")
	if !m.PreviewOpen() {
		t.Fatal("the full benchmark writes a test file: it needs a preview")
	}
	mustShow(t, m.View(), "Run the full benchmark", "256 MB")
	m = press(t, m, "enter")
	if len(f.bench.reqs) != 1 || f.bench.reqs[0].Kind != core.BenchFull {
		t.Fatalf("requests %+v", f.bench.reqs)
	}
	mustShow(t, m.View(), "1,000 points", "Strong", "A solid PC for everyday use and most games.",
		"Memory is the bottleneck: it is slower than the rest of the PC.", "1,300", "Enthusiast"[:0])
	if !strings.Contains(m.Status().Text, "Benchmark finished: 1,000 points (Strong).") {
		t.Errorf("status %q", m.Status().Text)
	}
	// a second run is compared with the first
	m = press(t, m, "enter")
	m = press(t, m, "enter")
	mustShow(t, m.View(), "Same result as the previous run")
}

func TestBenchmarkReading(t *testing.T) {
	r := core.BenchRun{Score: 1000, Scores: map[string]int{"cpu": 1300, "memory": 500, "disk": 1200}}
	got := screens.Reading(r, nil, true)
	if len(got) != 2 || !strings.HasPrefix(got[1], "Memory is the bottleneck: a single module works in single channel") {
		t.Errorf("one module: %q", got)
	}
	r.Scores["memory"] = 900
	prev := core.BenchRun{Score: 800, At: time.Date(2026, 11, 30, 0, 0, 0, 0, time.Local)}
	got = screens.Reading(r, &prev, false)
	if got[1] != "Well balanced: no component holds the others back." || got[2] != "25% faster than the previous run (30 Nov)." {
		t.Errorf("%q", got)
	}
	prev.Score = 1250
	got = screens.Reading(r, &prev, false)
	if !strings.HasPrefix(got[2], "20% slower than the previous run (30 Nov). Heat") {
		t.Errorf("%q", got)
	}
	for score, want := range map[int]string{1700: "A top-tier PC", 1200: "A high-end PC", 450: "A modest PC", 449: "An entry-level PC"} {
		if !strings.HasPrefix(screens.TierSentence(score), want) {
			t.Errorf("%d: %q", score, screens.TierSentence(score))
		}
	}
}

func TestBenchmarkComponentTabs(t *testing.T) {
	m, f := bootMore(t)
	m = open(t, m, nav.BenchmarkTesting, "Processor")
	mustShow(t, m.View(), "Single-thread and multi-thread speed", "About 15 seconds", "Hashing (SHA-256, BLAKE2b)")
	m = press(t, m, "enter") // changes nothing: no preview
	if m.PreviewOpen() || len(f.bench.reqs) != 1 || f.bench.reqs[0].Kind != core.BenchCPU {
		t.Fatalf("processor test %+v", f.bench.reqs)
	}
	mustShow(t, m.View(), "1,400 points", "High end", "Compression (zlib)", "3,400 MB/s", "3.4×", "4 threads vs one",
		"What each core delivered", "P1", "E1", "1.9×")
	if m.Status().Text != "Processor benchmark finished: 1,400 points." {
		t.Errorf("status %q", m.Status().Text)
	}
	m = open(t, m, nav.BenchmarkTesting, "Graphics")
	mustShow(t, m.View(), "Not measured in a terminal", "nebula", "frame rate")
	m = open(t, m, nav.BenchmarkTesting, "Memory")
	mustShow(t, m.View(), "Bandwidth and latency", "A few seconds")

	m = open(t, m, nav.BenchmarkTesting, "Disks")
	mustShow(t, m.View(), "› C: Windows, 200 GB free", "D: Games", "1 GB", "SEQ1M Q8T1", "Sequential, 8 requests in flight", "RND4K Q1T1", "CrystalDiskMark")
	m = press(t, m, "down")
	m = press(t, m, "s")
	m = press(t, m, "enter")
	if !m.PreviewOpen() {
		t.Fatal("the disk test writes a file: it needs a preview")
	}
	mustShow(t, m.View(), "Test the speed of D:", "4 GB")
	m = press(t, m, "enter")
	if r := f.bench.reqs[len(f.bench.reqs)-1]; r.Kind != core.BenchDisk || r.Drive != "D:" || r.SizeMB != 4096 {
		t.Fatalf("disk request %+v", r)
	}
	mustShow(t, m.View(), "900 points", "2,000 MB/s")

	m = open(t, m, nav.BenchmarkTesting, "Network")
	mustShow(t, m.View(), "Nothing runs until you press Enter", "speed.cloudflare.com, Cloudflare's public speed test")
	m = press(t, m, "enter")
	if !m.PreviewOpen() {
		t.Fatal("the network test talks to Cloudflare: it needs a preview")
	}
	mustShow(t, m.View(), "speed.cloudflare.com", "600 MB")
	m = press(t, m, "enter")
	mustShow(t, m.View(), "240 Mbps", "Fast: comfortable for streaming, gaming and video calls.", "Low latency: great for online gaming and calls.",
		"Cloudflare server in Amsterdam (AMS). Data used: 210 MB.")
}

func TestBenchmarkStressReadsTheLiveTemperature(t *testing.T) {
	m, f := bootMore(t)
	m = open(t, m, nav.BenchmarkTesting, "Stress test")
	mustShow(t, m.View(), "1 min", "› 5 min", "30 min", "Processor 100 °C")
	m = press(t, m, "down")
	m = press(t, m, "enter")
	if !m.PreviewOpen() {
		t.Fatal("the stress test makes the PC hot: it needs a preview")
	}
	mustShow(t, m.View(), "Run a 15-minute stress test", "fans loud")
	m = press(t, m, "enter")
	r := f.bench.reqs[len(f.bench.reqs)-1]
	if r.Kind != core.BenchStress || r.Duration != 15*time.Minute || r.Temp == nil || r.Clock == nil {
		t.Fatalf("stress request %+v", r)
	}
	mustShow(t, m.View(), "Last stress test", "Stable: no errors and no throttling.", "4.0 → 3.9 GHz", "-2%")
	if !strings.HasPrefix(m.Status().Text, "Stress test finished.") {
		t.Errorf("status %q", m.Status().Text)
	}
	// while one runs, the tab draws it, and x stops it
	cancelled := false
	m.more.benchCancel = func() { cancelled = true }
	m.data.BenchRun = &screens.BenchRunView{Req: core.BenchRequest{Kind: core.BenchStress, Duration: 5 * time.Minute}, Started: time.Now().Add(-90 * time.Second),
		Progress: core.BenchProgress{Frac: .3, Rate: 900, Errors: 0, Sample: &core.StressSample{Temp: 71, Clock: 4100}},
		Series:   []core.StressSample{{T: 1, Temp: 70, Clock: 4100}, {T: 2, Temp: 71, Clock: 4100}}}
	mustShow(t, m.View(), "running", "71 °C", "peak 71 °C", "4.1 GHz", "none so far", "Processor 100 °C", "Processor temperature")
	m = press(t, m, "x")
	if !cancelled || !m.Data().BenchRun.Cancelling {
		t.Error("x should stop the stress test")
	}
	m = open(t, m, nav.BenchmarkTesting, "Processor")
	mustShow(t, m.View(), "Running: Stress test")
	m = press(t, m, "enter")
	if !strings.Contains(m.Status().Text, "Another test is running") {
		t.Errorf("status %q", m.Status().Text)
	}
}

func TestBenchmarkStressVerdicts(t *testing.T) {
	for _, c := range []struct {
		s    core.StressBench
		want string
	}{
		{core.StressBench{HotStop: 100}, "Stopped for safety: the processor reached 100 °C."},
		{core.StressBench{Errors: 3}, "Unstable: 3 calculation errors. Check overclocking, undervolting or cooling."},
		{core.StressBench{Throttle: 12, ThrottleWhy: "thermal"}, "The processor throttled from heat: its clock dropped 12%."},
		{core.StressBench{Throttle: 11, ThrottleWhy: "clock"}, "The processor lowered its clock by 11% under load."},
		{core.StressBench{Stopped: true}, "No problems while it ran, but it was stopped early."},
		{core.StressBench{}, "Stable: no errors and no throttling."},
	} {
		if got, _ := screens.StressVerdict(c.s); got != c.want {
			t.Errorf("%+v: %q", c.s, got)
		}
	}
}

func TestBenchmarkHistory(t *testing.T) {
	m, f := bootMore(t)
	m = open(t, m, nav.BenchmarkTesting, "History")
	mustShow(t, m.View(), "No results yet", "Every test you run is saved here")
	m = open(t, m, nav.BenchmarkTesting, "Processor")
	m = press(t, m, "enter")
	m = open(t, m, nav.BenchmarkTesting, "Overview")
	m = press(t, m, "enter")
	m = press(t, m, "enter")
	m = open(t, m, nav.BenchmarkTesting, "History")
	mustShow(t, m.View(), "Over time", "Score", "This is your only result so far", "All runs · 2 runs",
		"Full benchmark", "Processor 1,300, Memory 500, Disk 1,200", "1,100 single, 1,500 multi", "1,400")
	m = press(t, m, "v")
	mustShow(t, m.View(), "2 results, oldest on the left")
	m = press(t, m, "down")
	m = press(t, m, "d")
	if !m.PreviewOpen() {
		t.Fatal("deleting a result needs a preview")
	}
	m = press(t, m, "enter")
	if len(f.bench.runs) != 2 {
		t.Fatal("Enter confirmed a deletion: it needs r")
	}
	m = press(t, m, "r")
	if len(f.bench.runs) != 1 || f.bench.runs[0].Kind != core.BenchFull || m.Status().Text != "Result deleted." {
		t.Fatalf("runs %d, status %q", len(f.bench.runs), m.Status().Text)
	}
	m = press(t, m, "c")
	mustShow(t, m.View(), "Clear the benchmark history", "1 result")
	m = press(t, m, "r")
	if f.bench.cleared != 1 || m.Status().Text != "History cleared: 1 result removed." {
		t.Errorf("cleared %d, status %q", f.bench.cleared, m.Status().Text)
	}
	mustShow(t, m.View(), "No results yet")
}

func TestBenchmarkFailureIsShown(t *testing.T) {
	m, f := bootMore(t)
	f.bench.fail = errors.New("C: needs at least 1.3 GB free for this test")
	m = open(t, m, nav.BenchmarkTesting, "Overview")
	m = press(t, m, "enter")
	m = press(t, m, "enter")
	mustShow(t, m.View(), "The test stopped: C: needs at least 1.3 GB free")
	f.bench.fail = context.Canceled
	m = press(t, m, "enter")
	m = press(t, m, "enter")
	if m.Status().Text != "Benchmark cancelled. Nothing was saved." {
		t.Errorf("status %q", m.Status().Text)
	}
}

func TestBenchmarkRunningViews(t *testing.T) {
	m, _ := bootMore(t)
	m = open(t, m, nav.BenchmarkTesting, "Processor")
	m.more.benchCancel = func() {}
	m.data.BenchRun = &screens.BenchRunView{Req: core.BenchRequest{Kind: core.BenchCPU}, Started: time.Now().Add(-5 * time.Second),
		Progress: core.BenchProgress{Frac: .6, Title: "All 4 threads: SHA-256", Rate: 5600, Unit: "MB/s",
			Done:      map[string]float64{"single sha256": 1500, "single blake2b": 820, "single zlib_c": 65, "single zlib_d": 147},
			PerThread: []float64{1400, 1390, 1420, 1380}},
		Rates: []float64{5000, 5500, 5600}}
	mustShow(t, m.View(), "Measuring…", "All 4 threads: SHA-256", "60%", "5,600 MB/s", "One thread", "SHA-256 1,500", "All threads")
	m = open(t, m, nav.BenchmarkTesting, "Disks")
	m.data.BenchRun = &screens.BenchRunView{Req: core.BenchRequest{Kind: core.BenchDisk, Drive: "C:", SizeMB: 1024}, Started: time.Now(),
		Progress: core.BenchProgress{Frac: .3, Title: "Measuring the disk…", Rate: 1800, Unit: "MB/s", Done: map[string]float64{"seq_q8 read": 3500}}}
	mustShow(t, m.View(), "Measuring the disk…", "3,500 MB/s", "SEQ1M Q8T1")
	m = press(t, m, "x")
	if !m.Data().BenchRun.Cancelling {
		t.Error("x should cancel the disk test")
	}
	mustShow(t, m.View(), "Cancelling…")
}
