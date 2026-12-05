package bench

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

type fakeRec struct {
	mu   sync.Mutex
	acts []core.Activity
}

func (f *fakeRec) AddActivity(_ context.Context, a core.Activity) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.acts = append(f.acts, a)
	return int64(len(f.acts)), nil
}

func newTest(t *testing.T) (*Service, *fakeRec) {
	rec := &fakeRec{}
	s := New(t.TempDir(), rec, nil)
	s.scale = .04
	return s, rec
}

func TestScoresFollowStellarHub(t *testing.T) {
	if got := ScoreCPUPart(refCPU["st"], "st"); got != 1000 {
		t.Errorf("reference single thread = %d", got)
	}
	twice := map[string]float64{}
	for k, v := range refCPU["mt"] {
		twice[k] = 2 * v
	}
	if got := ScoreCPUPart(twice, "mt"); got != 2000 {
		t.Errorf("twice the reference = %d", got)
	}
	if got := ScoreCPU(1000, 2000); got != 1569 { // 1000^.35 × 2000^.65
		t.Errorf("ScoreCPU = %d", got)
	}
	if got := ScoreMemory(24, 52, 31, 78); got != 1000 {
		t.Errorf("reference memory = %d", got)
	}
	if got := ScoreMemory(48, 104, 62, 78); got != 1741 { // 2^.8
		t.Errorf("twice the bandwidth = %d", got)
	}
	ref := map[string]core.DiskTest{"seq_q8": {Read: 6000, Write: 5000}, "rnd_q32": {Read: 300}, "rnd_q1": {Read: 42, Write: 75}}
	if got := ScoreDisk(ref); got != 1000 {
		t.Errorf("reference disk = %d", got)
	}
	// the graphics card isn't measured: its weight is shared out
	if got := Overall(map[string]int{"cpu": 2000, "memory": 1000, "disk": 1000}); got != 1346 { // 2^(.3/.7)
		t.Errorf("Overall = %d", got)
	}
	if got := Overall(map[string]int{"cpu": 1000, "disk": 0}); got != 1000 {
		t.Errorf("a missing part = %d", got)
	}
	for score, want := range map[int]string{1700: "Enthusiast", 1699: "High end", 1200: "High end", 800: "Strong", 450: "Everyday", 449: "Entry level"} {
		if got := Tier(score); got != want {
			t.Errorf("Tier(%d) = %q, want %q", score, got, want)
		}
	}
}

func TestProcessorTestMeasuresEveryKernelAndCore(t *testing.T) {
	s, rec := newTest(t)
	var last core.BenchProgress
	var mu sync.Mutex
	run, err := s.Run(context.Background(), core.BenchRequest{Kind: core.BenchCPU}, func(p core.BenchProgress) {
		mu.Lock()
		last = p
		mu.Unlock()
	})
	if err != nil {
		t.Fatal(err)
	}
	c := run.CPU
	for _, k := range Kernels {
		if c.Single[k] <= 0 || c.Multi[k] <= 0 {
			t.Errorf("%s: single %v, multi %v", k, c.Single[k], c.Multi[k])
		}
	}
	if c.Score <= 0 || run.Score != c.Score || c.Threads < 1 || len(c.PerCore) != c.Cores {
		t.Errorf("result %+v", c)
	}
	n := 0
	for _, pc := range c.PerCore {
		n += len(pc.Threads)
	}
	if n != c.Threads {
		t.Errorf("per core covers %d threads of %d", n, c.Threads)
	}
	if last.Frac != 1 || len(last.Done) != 8 {
		t.Errorf("last progress %+v", last)
	}
	hist, _ := s.History(context.Background())
	if len(hist) != 1 || hist[0].ID == "" || hist[0].CPU == nil {
		t.Fatalf("history %+v", hist)
	}
	if len(rec.acts) != 1 || rec.acts[0].Title != "Benchmark: Processor" {
		t.Errorf("activity %+v", rec.acts)
	}
	t.Logf("%s; %d threads, %d cores, scaling %.2f", Summary(run), c.Threads, c.Cores, c.Scaling)
}

func TestMemoryTest(t *testing.T) {
	s, _ := newTest(t)
	run, err := s.Run(context.Background(), core.BenchRequest{Kind: core.BenchMemory}, nil)
	if err != nil {
		t.Fatal(err)
	}
	m := run.Memory
	if m.Copy <= 0 || m.Read <= 0 || m.Write <= 0 || m.Latency < 1 || m.Score <= 0 || m.SizeMB < 128 {
		t.Errorf("memory %+v", m)
	}
	t.Log(Summary(run), m)
}

func TestDiskTestLeavesNothingBehind(t *testing.T) {
	s, _ := newTest(t)
	dir := t.TempDir()
	if _, err := s.Run(context.Background(), core.BenchRequest{Kind: core.BenchDisk, Drive: dir, SizeMB: 100}, nil); err == nil {
		t.Error("a size that isn't offered was accepted")
	}
	var mu sync.Mutex
	var titles []string
	run, err := s.Run(context.Background(), core.BenchRequest{Kind: core.BenchDisk, Drive: dir, SizeMB: 64}, func(p core.BenchProgress) {
		mu.Lock()
		titles = append(titles, p.Title)
		mu.Unlock()
	})
	if errors.Is(err, errDisk) || err != nil && strings.Contains(err.Error(), "needs at least") {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	d := run.Disk
	for _, dt := range DiskTests {
		r := d.Tests[dt.Key]
		if r.Read <= 0 || r.Write <= 0 {
			t.Errorf("%s: %+v", dt.Key, r)
		}
		if dt.Random && (r.ReadIOPS <= 0 || r.WriteIOPS <= 0) {
			t.Errorf("%s: no IOPS %+v", dt.Key, r)
		}
		if dt.Depth == 1 && (r.ReadLat <= 0 || r.WriteLat <= 0) {
			t.Errorf("%s: no latency %+v", dt.Key, r)
		}
	}
	if d.Score <= 0 || !strings.HasPrefix(titles[0], "Preparing a 64 MB test file") {
		t.Errorf("score %d, first step %q", d.Score, titles[0])
	}
	left, _ := filepath.Glob(filepath.Join(dir, tmpPrefix+"*"))
	if len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
	t.Log(Summary(run))
}

func TestDiskTestNeedsSpace(t *testing.T) {
	s, _ := newTest(t)
	free, _, ok := diskSpace(t.TempDir())
	if !ok || free >= 5<<30 {
		t.Skip("free space unknown, or enough for the largest test file")
	}
	_, err := s.Run(context.Background(), core.BenchRequest{Kind: core.BenchDisk, Drive: t.TempDir(), SizeMB: 4096}, nil)
	if err == nil || !strings.Contains(err.Error(), "needs at least 5.0 GB free") {
		t.Errorf("err = %v", err)
	}
}

func TestCancelSavesNothing(t *testing.T) {
	s, rec := newTest(t)
	s.scale = 1
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(300 * time.Millisecond); cancel() }()
	_, err := s.Run(ctx, core.BenchRequest{Kind: core.BenchFull}, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	hist, _ := s.History(context.Background())
	if len(hist) != 0 || len(rec.acts) != 0 {
		t.Errorf("history %d, activity %d", len(hist), len(rec.acts))
	}
}

func TestOneTestAtATime(t *testing.T) {
	s, _ := newTest(t)
	stressMin = 0
	defer func() { stressMin = StressMin }()
	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan struct{})
	done := make(chan struct{})
	go func() {
		s.Run(ctx, core.BenchRequest{Kind: core.BenchStress, Duration: time.Minute}, func(core.BenchProgress) {
			select {
			case <-started:
			default:
				close(started)
			}
		})
		close(done)
	}()
	<-started
	if _, err := s.Run(context.Background(), core.BenchRequest{Kind: core.BenchCPU}, nil); !errors.Is(err, ErrBusy) {
		t.Errorf("err = %v", err)
	}
	cancel()
	<-done
}

func TestStressChecksResultsAndStopsWhenHot(t *testing.T) {
	s, rec := newTest(t)
	stressMin, stressTick = 0, 20*time.Millisecond
	defer func() { stressMin, stressTick = StressMin, 500*time.Millisecond }()
	run, err := s.Run(context.Background(), core.BenchRequest{Kind: core.BenchStress, Duration: 400 * time.Millisecond,
		Temp: func() (float64, bool) { return 70, true }, Clock: func() (int, bool) { return 4000, true }}, nil)
	if err != nil {
		t.Fatal(err)
	}
	st := run.Stress
	if st.Errors != 0 || st.Stopped || st.HotStop != 0 || st.CPUTempMax != 70 || st.ClockStart != 4000 || st.RateStart <= 0 || len(st.Series) == 0 {
		t.Errorf("stress %+v", st)
	}
	if !strings.HasPrefix(Summary(run), "Stable for") {
		t.Errorf("summary %q", Summary(run))
	}
	// it stops by itself at 100 °C, and the run is still saved
	n := 0
	hot, err := s.Run(context.Background(), core.BenchRequest{Kind: core.BenchStress, Duration: time.Minute,
		Temp: func() (float64, bool) { n++; return 90 + float64(n)*4, true }}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !hot.Stress.Stopped || hot.Stress.HotStop < 100 || hot.Stress.Elapsed > 5 {
		t.Errorf("hot %+v", hot.Stress)
	}
	if Summary(hot) != "Stopped for safety at 102 °C" {
		t.Errorf("summary %q", Summary(hot))
	}
	hist, _ := s.History(context.Background())
	if len(hist) != 2 || len(rec.acts) != 2 {
		t.Errorf("history %d, activity %d", len(hist), len(rec.acts))
	}
}

func TestThrottleCheck(t *testing.T) {
	var series []core.StressSample
	for i := range 40 {
		c, temp := 4600, 80.0
		if i >= 30 {
			c, temp = 4000, 95
		}
		series = append(series, core.StressSample{T: float64(i) / 2, Clock: c, Temp: temp})
	}
	var r core.StressBench
	throttleCheck(&r, series[:30])
	if r.Throttle != 0 {
		t.Fatalf("throttled before the drop: %+v", r)
	}
	throttleCheck(&r, series)
	if r.Throttle != 13 || r.ThrottleWhy != "thermal" || r.ThrottleAt != 19.5 {
		t.Errorf("throttle %+v", r)
	}
}

func TestHistoryKeepsAsideWhatItCantRead(t *testing.T) {
	s, rec := newTest(t)
	ctx := context.Background()
	// ATLAS's history from before StellarHub's tests was a JSON array
	os.WriteFile(s.historyPath(), []byte(`[{"Score":5}]`), 0o600)
	if h, err := s.History(ctx); err != nil || len(h) != 0 {
		t.Fatalf("old history: %v %v", h, err)
	}
	if _, err := os.Stat(filepath.Join(s.dir, "benchmarks-before-0.3.json")); err != nil {
		t.Error("the old history wasn't kept")
	}
	os.WriteFile(s.historyPath(), []byte(`{broken`), 0o600)
	s.History(ctx)
	if _, err := os.Stat(s.historyPath() + ".bad"); err != nil {
		t.Error("the damaged history wasn't kept")
	}
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	for i := range 3 {
		s.now = func() time.Time { return at.Add(time.Duration(i) * time.Hour) }
		if _, err := s.save(core.BenchRun{At: s.now(), Kind: core.BenchNetwork, Network: &core.NetBench{Down: float64(i)}}); err != nil {
			t.Fatal(err)
		}
	}
	h, _ := s.History(ctx)
	if len(h) != 3 || h[0].Network.Down != 2 || h[0].ID != "r"+itoa(at.Add(2*time.Hour).UnixMilli()) {
		t.Fatalf("history %+v", h)
	}
	if err := s.Delete(ctx, h[1].ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, h[1].ID); err == nil {
		t.Error("deleted twice")
	}
	if n, err := s.Clear(ctx); err != nil || n != 2 {
		t.Errorf("Clear = %d, %v", n, err)
	}
	b, _ := os.ReadFile(s.historyPath())
	var f historyFile
	if json.Unmarshal(b, &f) != nil || f.V != 1 || len(f.Runs) != 0 {
		t.Errorf("file %s", b)
	}
	if len(rec.acts) != 2 || rec.acts[1].Summary != "2 runs removed." {
		t.Errorf("activity %+v", rec.acts)
	}
}

func itoa(n int64) string { b, _ := json.Marshal(n); return string(b) }

func TestNetworkTest(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/__down":
			w.Header().Set("colo", "AMS")
			w.Header().Set("city", "Amsterdam")
			if r.URL.Query().Get("bytes") == "0" {
				return
			}
			buf := make([]byte, 64*1024)
			for range 50 {
				if _, err := w.Write(buf); err != nil {
					return
				}
			}
		case "/__up":
			io.Copy(io.Discard, r.Body)
		}
	}))
	defer srv.Close()
	s, rec := newTest(t)
	s.host = strings.TrimPrefix(srv.URL, "https://")
	s.tls = srv.Client().Transport.(*http.Transport).TLSClientConfig
	s.scale = .3
	run, err := s.Run(context.Background(), core.BenchRequest{Kind: core.BenchNetwork}, nil)
	if err != nil {
		t.Fatal(err)
	}
	n := run.Network
	// a local server can answer within the clock's resolution (0 ms on Windows)
	if n.Server != "Amsterdam (AMS)" || n.Down <= 0 || n.Up <= 0 || n.Latency < 0 || n.DownMB < 1 {
		t.Errorf("network %+v", n)
	}
	if len(rec.acts) != 1 || !strings.Contains(rec.acts[0].Summary, "Mbps down") {
		t.Errorf("activity %+v", rec.acts)
	}
	srv.Close()
	if _, err := s.Run(context.Background(), core.BenchRequest{Kind: core.BenchNetwork}, nil); err == nil || !strings.HasPrefix(err.Error(), "could not reach") {
		t.Errorf("err = %v", err)
	}
}

func TestFullRunJoinsTheParts(t *testing.T) {
	if testing.Short() {
		t.Skip("slow")
	}
	s, _ := newTest(t)
	free, _, ok := diskSpace(os.TempDir())
	if !ok || free < 2<<30 {
		t.Skip("not enough space for the disk part")
	}
	var mu sync.Mutex
	parts := map[string]bool{}
	prev := 0.0
	run, err := s.Run(context.Background(), core.BenchRequest{Kind: core.BenchFull}, func(p core.BenchProgress) {
		mu.Lock()
		defer mu.Unlock()
		parts[p.Part] = true
		if p.Frac+1e-9 < prev {
			t.Errorf("progress went back: %v after %v", p.Frac, prev)
		}
		prev = p.Frac
	})
	if err != nil {
		t.Fatal(err)
	}
	if run.CPU == nil || run.Memory == nil || run.Disk == nil || run.Score != Overall(run.Scores) || !parts["cpu"] || !parts["memory"] || !parts["disk"] {
		t.Errorf("run %+v, parts %v", run, parts)
	}
	t.Log(Summary(run))
}
