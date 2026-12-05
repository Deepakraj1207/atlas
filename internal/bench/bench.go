// Package bench is ATLAS's port of StellarHub's benchmark
// (engine/benchmark.py, GPL-3.0): it measures each part of the computer and
// scores it, runs an internet speed test when asked, a processor stress test
// that checks every result, and keeps a history of runs.
//
//   - Processor: SHA-256, BLAKE2b and zlib compression and decompression,
//     first on one thread and then on one thread per logical processor (each
//     pinned to its processor), so the result also shows what each delivers.
//   - Memory: copy, read and write over buffers much larger than the caches,
//     on several threads; latency by a dependent random walk over 64 MB,
//     minus the same walk inside the first-level cache.
//   - Disk: CrystalDiskMark-style SEQ1M Q8, SEQ1M Q1, RND4K Q32 and RND4K Q1,
//     reading and writing a temporary file without the system's cache. The
//     file is deleted when the test ends, also when it is cancelled.
//   - Network, only when asked: speed.cloudflare.com, and TCP connection
//     times to it.
//
// Scores: 1000 points is StellarHub's estimate of a typical 2023 mid-range
// desktop. Each part's score is a geometric mean of its measurements against
// that reference, so twice as fast is twice the points. The overall score is
// StellarHub's weighted geometric mean of the parts; ATLAS can't measure the
// graphics card in a terminal, so its weight is left out.
package bench

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

const mb = 1 << 20

// StellarHub's references: what scores 1000.
var (
	refCPU = map[string]map[string]float64{ // MB/s
		"st": {"sha256": 1330, "blake2b": 495, "zlib_c": 11.2, "zlib_d": 246},
		"mt": {"sha256": 8300, "blake2b": 1830, "zlib_c": 59.5, "zlib_d": 890},
	}
	refMem  = map[string]float64{"copy": 24, "read": 52, "write": 31, "latency": 78} // GB/s, ns
	refDisk = map[string]float64{"seq_q8 read": 6000, "seq_q8 write": 5000, "rnd_q32 read": 300,
		"rnd_q1 read": 42, "rnd_q1 write": 75} // MB/s
	diskW    = map[string]float64{"seq_q8 read": .2, "seq_q8 write": .15, "rnd_q32 read": .15, "rnd_q1 read": .3, "rnd_q1 write": .2}
	overallW = map[string]float64{"cpu": .30, "gpu": .30, "disk": .25, "memory": .15}
	cpuW     = [2]float64{.35, .65} // single, multi
)

// Kernels are the processor test's four workloads, in order.
var Kernels = core.BenchKernels

type pair struct{ ratio, weight float64 }

// geo is a weighted geometric mean; ratios ≤ 0 are skipped.
func geo(ps []pair) float64 {
	num, den := 0.0, 0.0
	for _, p := range ps {
		if p.ratio > 0 && p.weight > 0 {
			num += p.weight * math.Log(p.ratio)
			den += p.weight
		}
	}
	if den == 0 {
		return 0
	}
	return math.Exp(num / den)
}

func pts(x float64) int { return int(math.Round(x * 1000)) }

// ScoreCPUPart scores one thread ("st") or all threads ("mt").
func ScoreCPUPart(rates map[string]float64, mode string) int {
	var ps []pair
	for k, v := range refCPU[mode] {
		ps = append(ps, pair{rates[k] / v, 1})
	}
	return pts(geo(ps))
}

// ScoreCPU joins the single- and multi-thread scores.
func ScoreCPU(single, multi int) int {
	if single == 0 || multi == 0 {
		return max(single, multi)
	}
	return int(math.Round(math.Pow(float64(single), cpuW[0]) * math.Pow(float64(multi), cpuW[1])))
}

// ScoreMemory scores bandwidth (GB/s) and latency (ns).
func ScoreMemory(copyBW, read, write, latency float64) int {
	bw := geo([]pair{{copyBW / refMem["copy"], 1}, {read / refMem["read"], 1}, {write / refMem["write"], 1}})
	if bw == 0 {
		return 0
	}
	if latency > 0 {
		return pts(math.Pow(bw, .8) * math.Pow(refMem["latency"]/latency, .2))
	}
	return pts(bw)
}

// ScoreDisk scores the disk tests.
func ScoreDisk(tests map[string]core.DiskTest) int {
	var ps []pair
	for key, w := range diskW {
		var test, kind string
		fmt.Sscanf(key, "%s %s", &test, &kind)
		t := tests[test]
		v := t.Read
		if kind == "write" {
			v = t.Write
		}
		ps = append(ps, pair{v / refDisk[key], w})
	}
	return pts(geo(ps))
}

// Overall is StellarHub's weighted score of the parts measured; the
// weights of missing parts are shared out.
func Overall(scores map[string]int) int {
	var ps []pair
	for k, w := range overallW {
		ps = append(ps, pair{float64(scores[k]) / 1000, w})
	}
	return pts(geo(ps))
}

// Tier is StellarHub's name for a score.
func Tier(score int) string { return core.BenchTier(score) }

// maxRuns is how many runs the history keeps.
const maxRuns = 300

// Service implements core.BenchService.
type Service struct {
	tls *tls.Config // for tests: the speed test server's certificate
	dir string      // the history and, on Linux, nothing else
	rec core.ActivityRecorder
	log *slog.Logger
	// scale shortens every timed test (tests use a small one).
	scale float64
	host  string // the speed test server
	now   func() time.Time

	run  sync.Mutex // one test at a time
	hist sync.Mutex
}

// New creates the service. dataDir holds the history; rec may be nil.
func New(dataDir string, rec core.ActivityRecorder, log *slog.Logger) *Service {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Service{dir: dataDir, rec: rec, log: log, scale: 1, host: netHost, now: time.Now}
}

// ErrBusy is returned while another test runs.
var ErrBusy = errors.New("another test is running. Wait for it to finish or cancel it")

// Run runs one test, or the full benchmark, saves it and records it in the
// activity log. A cancelled test returns the context's error and saves
// nothing, except the stress test, whose summary is still useful.
func (s *Service) Run(ctx context.Context, req core.BenchRequest, progress func(core.BenchProgress)) (core.BenchRun, error) {
	if !s.run.TryLock() {
		return core.BenchRun{}, ErrBusy
	}
	defer s.run.Unlock()
	if progress == nil {
		progress = func(core.BenchProgress) {}
	}
	run := core.BenchRun{At: s.now(), Kind: req.Kind}
	var err error
	switch req.Kind {
	case core.BenchFull:
		err = s.full(ctx, &run, progress)
	case core.BenchCPU:
		var r core.CPUBench
		r, err = s.cpu(ctx, s.scale, func(p core.BenchProgress) { progress(p) })
		run.CPU, run.Score = &r, r.Score
	case core.BenchMemory:
		var r core.MemBench
		r, err = s.memory(ctx, s.scale, progress)
		run.Memory, run.Score = &r, r.Score
	case core.BenchDisk:
		var r core.DiskBench
		r, err = s.disk(ctx, req.Drive, req.SizeMB, s.scale, progress)
		run.Disk, run.Score = &r, r.Score
	case core.BenchNetwork:
		var r core.NetBench
		r, err = s.network(ctx, s.scale, progress)
		run.Network = &r
	case core.BenchStress:
		var r core.StressBench
		r = s.stress(ctx, req, progress)
		run.Stress = &r
	default:
		return run, fmt.Errorf("unknown test %q", req.Kind)
	}
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			s.record(ctx, "bench."+string(req.Kind), "Benchmark failed: "+kindName(req.Kind), "", err)
		}
		return run, err
	}
	saved, serr := s.save(run)
	if serr != nil {
		s.log.Error("save benchmark", "error", serr)
	} else {
		run = saved
	}
	s.record(ctx, "bench."+string(req.Kind), "Benchmark: "+kindName(req.Kind), Summary(run), nil)
	return run, nil
}

// full runs the processor, memory and disk tests one after another, shorter
// than alone, as StellarHub's full run does.
func (s *Service) full(ctx context.Context, run *core.BenchRun, progress func(core.BenchProgress)) error {
	// StellarHub's share of the time for each step, without the graphics.
	weights := []float64{.28, .08, .34}
	total := weights[0] + weights[1] + weights[2]
	step := func(i int, part string) func(core.BenchProgress) {
		before := 0.0
		for _, w := range weights[:i] {
			before += w
		}
		return func(p core.BenchProgress) {
			p.Frac = (before + weights[i]*min(max(p.Frac, 0), 1)) / total
			p.Part = part
			progress(p)
		}
	}
	c, err := s.cpu(ctx, .6*s.scale, step(0, "cpu"))
	if err != nil {
		return err
	}
	m, err := s.memory(ctx, .7*s.scale, step(1, "memory"))
	if err != nil {
		return err
	}
	d, err := s.disk(ctx, "", 256, .45*s.scale, step(2, "disk"))
	if err != nil {
		return err
	}
	run.CPU, run.Memory, run.Disk = &c, &m, &d
	run.Scores = map[string]int{"cpu": c.Score, "memory": m.Score, "disk": d.Score}
	run.Score = Overall(run.Scores)
	return nil
}

func kindName(k core.BenchKind) string {
	switch k {
	case core.BenchFull:
		return "Full benchmark"
	case core.BenchCPU:
		return "Processor"
	case core.BenchMemory:
		return "Memory"
	case core.BenchDisk:
		return "Disk"
	case core.BenchNetwork:
		return "Internet speed"
	case core.BenchStress:
		return "Stress test"
	}
	return string(k)
}

// Summary is one line about a run, for the history and the activity log.
func Summary(r core.BenchRun) string {
	switch {
	case r.Kind == core.BenchFull:
		return fmt.Sprintf("%d points (%s): processor %d, memory %d, disk %d", r.Score, Tier(r.Score), r.Scores["cpu"], r.Scores["memory"], r.Scores["disk"])
	case r.CPU != nil:
		return fmt.Sprintf("%d points: %d single, %d multi", r.Score, r.CPU.ScoreSingle, r.CPU.ScoreMulti)
	case r.Memory != nil:
		return fmt.Sprintf("%d points: %.1f GB/s read, %.0f ns", r.Score, r.Memory.Read, r.Memory.Latency)
	case r.Disk != nil:
		return fmt.Sprintf("%d points: %s, %.0f MB/s read", r.Score, r.Disk.Drive, r.Disk.Tests["seq_q8"].Read)
	case r.Network != nil:
		return fmt.Sprintf("%.1f Mbps down, %.1f Mbps up, %.0f ms", r.Network.Down, r.Network.Up, r.Network.Latency)
	case r.Stress != nil:
		st := r.Stress
		switch {
		case st.HotStop > 0:
			return fmt.Sprintf("Stopped for safety at %.0f °C", st.HotStop)
		case st.Errors > 0:
			return fmt.Sprintf("Unstable: %d calculation errors", st.Errors)
		case st.Stopped:
			return fmt.Sprintf("No problems in %s, stopped early", (time.Duration(st.Elapsed) * time.Second).String())
		}
		return fmt.Sprintf("Stable for %d min: no errors", st.Minutes)
	}
	return ""
}

// --- history --------------------------------------------------------------------

func (s *Service) historyPath() string { return filepath.Join(s.dir, "benchmarks.json") }

type historyFile struct {
	V    int             `json:"v"`
	Runs []core.BenchRun `json:"runs"`
}

// read loads the history. A file that can't be read is kept aside, never
// overwritten silently; ATLAS's history from before StellarHub's tests is
// kept aside too, as its scores aren't comparable.
func (s *Service) read() ([]core.BenchRun, error) {
	if s.dir == "" {
		return nil, nil
	}
	b, err := os.ReadFile(s.historyPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var f historyFile
	if err := json.Unmarshal(b, &f); err != nil || f.V != 1 {
		aside := s.historyPath() + ".bad"
		var old []json.RawMessage
		if json.Unmarshal(b, &old) == nil {
			aside = filepath.Join(s.dir, "benchmarks-before-0.3.json")
		}
		if rerr := os.Rename(s.historyPath(), aside); rerr != nil {
			return nil, rerr
		}
		s.log.Info("benchmark history kept aside", "file", aside)
		return nil, nil
	}
	return f.Runs, nil
}

func (s *Service) write(runs []core.BenchRun) error {
	if len(runs) > maxRuns {
		runs = runs[:maxRuns]
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(historyFile{V: 1, Runs: runs})
	if err != nil {
		return err
	}
	tmp := s.historyPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.historyPath())
}

func (s *Service) save(run core.BenchRun) (core.BenchRun, error) {
	if s.dir == "" {
		return run, nil
	}
	s.hist.Lock()
	defer s.hist.Unlock()
	runs, err := s.read()
	if err != nil {
		return run, err
	}
	ids := map[string]bool{}
	for _, r := range runs {
		ids[r.ID] = true
	}
	base := fmt.Sprintf("r%d", run.At.UnixMilli())
	run.ID = base
	for n := 1; ids[run.ID]; n++ {
		run.ID = fmt.Sprintf("%s-%d", base, n)
	}
	runs = append([]core.BenchRun{run}, runs...)
	sort.SliceStable(runs, func(i, j int) bool { return runs[i].At.After(runs[j].At) })
	return run, s.write(runs)
}

// History returns the saved runs, newest first.
func (s *Service) History(context.Context) ([]core.BenchRun, error) {
	s.hist.Lock()
	defer s.hist.Unlock()
	return s.read()
}

// Delete removes one run from the history.
func (s *Service) Delete(ctx context.Context, id string) error {
	s.hist.Lock()
	defer s.hist.Unlock()
	runs, err := s.read()
	if err != nil {
		return err
	}
	left := runs[:0:0]
	for _, r := range runs {
		if r.ID != id {
			left = append(left, r)
		}
	}
	if len(left) == len(runs) {
		return errors.New("that run is no longer in the history")
	}
	if err := s.write(left); err != nil {
		return err
	}
	s.record(ctx, "bench.history", "Removed a benchmark run from the history", id, nil)
	return nil
}

// Clear empties the history and says how many runs it held.
func (s *Service) Clear(ctx context.Context) (int, error) {
	s.hist.Lock()
	defer s.hist.Unlock()
	runs, err := s.read()
	if err != nil {
		return 0, err
	}
	if err := s.write(nil); err != nil {
		return 0, err
	}
	s.record(ctx, "bench.history", "Cleared the benchmark history", fmt.Sprintf("%d runs removed.", len(runs)), nil)
	return len(runs), nil
}

func (s *Service) record(ctx context.Context, kind, title, summary string, err error) {
	if s.rec == nil {
		return
	}
	a := core.Activity{At: s.now(), Kind: kind, Title: title, Outcome: core.OutcomeSuccess, Summary: summary}
	if err != nil {
		a.Outcome, a.Summary = core.OutcomeFailed, core.Sentence(err.Error())
	}
	if _, rerr := s.rec.AddActivity(context.WithoutCancel(ctx), a); rerr != nil {
		s.log.Error("record activity", "error", rerr)
	}
}

// reporter limits progress to about five reports a second, plus each
// finished step.
type reporter struct {
	fn   func(core.BenchProgress)
	last time.Time
	done map[string]float64
}

func newReporter(fn func(core.BenchProgress)) *reporter {
	return &reporter{fn: fn, done: map[string]float64{}}
}

func (r *reporter) send(p core.BenchProgress, force bool) {
	if !force && time.Since(r.last) < 180*time.Millisecond {
		return
	}
	r.last = time.Now()
	p.Done = make(map[string]float64, len(r.done))
	for k, v := range r.done {
		p.Done[k] = v
	}
	r.fn(p)
}

var _ core.BenchService = (*Service)(nil)
