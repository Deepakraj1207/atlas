// Package bench measures the processor, memory and drive with short,
// repeatable tests, keeps the results so runs can be compared, and runs a
// stress test that keeps every processor thread busy. The drive tests
// write a temporary file in ATLAS's data folder and delete it afterwards;
// nothing else is written.
package bench

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

// Reference figures score 1000: roughly a mid-range laptop from 2023.
var reference = map[core.BenchKind]float64{
	core.BenchCPUSingle: 1500,  // MB/s of SHA-256 on one thread
	core.BenchCPUMulti:  10000, // MB/s on every thread
	core.BenchMemory:    12,    // GB/s copied
	core.BenchDisk:      1200,  // MB/s written and flushed
	core.BenchDiskIOPS:  20000, // 4 KB random writes per second, flushed every 16
}

// keepRuns is how many runs the history keeps.
const keepRuns = 30

// Service implements core.BenchService.
type Service struct {
	dir string // where the test file and history go
	rec core.ActivityRecorder
	log *slog.Logger
	// span is how long each timed test runs.
	span time.Duration
	// diskBytes is the size of the sequential test file.
	diskBytes int64
	freeSpace func(dir string) (int64, bool)
	mu        sync.Mutex
}

// New creates the service. dataDir holds the history and the temporary
// test file; rec may be nil.
func New(dataDir string, rec core.ActivityRecorder, log *slog.Logger) *Service {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Service{dir: dataDir, rec: rec, log: log, span: 2 * time.Second, diskBytes: 512 << 20, freeSpace: freeSpace}
}

type test struct {
	kind  core.BenchKind
	title string
	unit  string
	run   func(ctx context.Context) (float64, error)
}

func (s *Service) tests() []test {
	threads := runtime.NumCPU()
	return []test{
		{core.BenchCPUSingle, "Processor, one thread", "MB/s", func(ctx context.Context) (float64, error) { return s.hash(ctx, 1), nil }},
		{core.BenchCPUMulti, fmt.Sprintf("Processor, all %d threads", threads), "MB/s", func(ctx context.Context) (float64, error) { return s.hash(ctx, threads), nil }},
		{core.BenchMemory, "Memory speed", "GB/s", func(ctx context.Context) (float64, error) { return s.memory(ctx), nil }},
		{core.BenchDisk, "Drive, large files", "MB/s", s.diskSeq},
		{core.BenchDiskIOPS, "Drive, small random writes", "writes/s", s.diskRandom},
	}
}

// Run runs every test, saves the result and records it in the activity log.
func (s *Service) Run(ctx context.Context, progress func(core.BenchProgress)) (core.BenchRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	run := core.BenchRun{At: time.Now(), Threads: runtime.NumCPU()}
	ts := s.tests()
	for i, t := range ts {
		if progress != nil {
			progress(core.BenchProgress{Step: i + 1, Steps: len(ts), Title: t.title})
		}
		if ctx.Err() != nil {
			return run, ctx.Err()
		}
		v, err := t.run(ctx)
		if ctx.Err() != nil {
			return run, ctx.Err()
		}
		r := core.BenchResult{Kind: t.kind, Title: t.title, Unit: t.unit, Value: v, Score: Score(t.kind, v)}
		if err != nil {
			r.Err, r.Score, r.Value = err.Error(), 0, 0
		}
		run.Results = append(run.Results, r)
	}
	run.Score = overall(run.Results)
	if err := s.save(run); err != nil {
		s.log.Error("save benchmark", "error", err)
	}
	s.record(ctx, "bench.run", "Ran the benchmark", fmt.Sprintf("Overall score %d (1000 is a typical recent laptop).", run.Score), nil)
	return run, nil
}

// Score turns a figure into points where 1000 is the reference computer.
func Score(k core.BenchKind, v float64) int {
	ref := reference[k]
	if ref == 0 || v <= 0 {
		return 0
	}
	return int(math.Round(v / ref * 1000))
}

// overall is the geometric mean of the scores that worked, so one very
// fast part doesn't hide a slow one.
func overall(rs []core.BenchResult) int {
	sum, n := 0.0, 0
	for _, r := range rs {
		if r.Score > 0 {
			sum += math.Log(float64(r.Score))
			n++
		}
	}
	if n == 0 {
		return 0
	}
	return int(math.Round(math.Exp(sum / float64(n))))
}

// hash measures SHA-256 throughput on n threads in MB/s.
func (s *Service) hash(ctx context.Context, n int) float64 {
	var total atomic.Int64
	ctx, cancel := context.WithTimeout(ctx, s.span)
	defer cancel()
	start := time.Now()
	var wg sync.WaitGroup
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			buf := make([]byte, 64<<10)
			for i := range buf {
				buf[i] = byte(i)
			}
			for ctx.Err() == nil {
				for range 16 {
					sum := sha256.Sum256(buf)
					buf[0] = sum[0]
				}
				total.Add(16 * int64(len(buf)))
			}
		}()
	}
	wg.Wait()
	return float64(total.Load()) / time.Since(start).Seconds() / 1e6
}

// memory measures how fast a large block can be copied, in GB/s.
func (s *Service) memory(ctx context.Context) float64 {
	const size = 64 << 20
	src, dst := make([]byte, size), make([]byte, size)
	for i := 0; i < size; i += 4096 {
		src[i], dst[i] = 1, 1 // make sure the pages exist before timing
	}
	ctx, cancel := context.WithTimeout(ctx, s.span)
	defer cancel()
	var n int64
	start := time.Now()
	for ctx.Err() == nil {
		copy(dst, src)
		n += size
	}
	return float64(n) / time.Since(start).Seconds() / 1e9
}

func (s *Service) testFile() (string, error) {
	if s.dir == "" {
		return "", errors.New("ATLAS has no data folder to test the drive in")
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return "", err
	}
	if free, ok := s.freeSpace(s.dir); ok && free < 4*s.diskBytes {
		return "", errors.New("skipped: the drive is nearly full")
	}
	return filepath.Join(s.dir, "atlas-benchmark.tmp"), nil
}

// diskSeq writes a large file in 4 MB pieces and waits for the drive to
// confirm it, in MB/s.
func (s *Service) diskSeq(ctx context.Context) (float64, error) {
	path, err := s.testFile()
	if err != nil {
		return 0, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return 0, err
	}
	defer os.Remove(path)
	defer f.Close()
	chunk := make([]byte, 4<<20)
	for i := range chunk {
		chunk[i] = byte(rand.IntN(256)) // not compressible
	}
	start := time.Now()
	var n int64
	for n < s.diskBytes && ctx.Err() == nil && time.Since(start) < 3*s.span {
		w, err := f.Write(chunk)
		n += int64(w)
		if err != nil {
			return 0, err
		}
	}
	if err := f.Sync(); err != nil {
		return 0, err
	}
	return float64(n) / time.Since(start).Seconds() / 1e6, nil
}

// diskRandom writes 4 KB blocks at random places in a 64 MB file, asking
// the drive to confirm every 16 writes, in writes per second.
func (s *Service) diskRandom(ctx context.Context) (float64, error) {
	path, err := s.testFile()
	if err != nil {
		return 0, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_RDWR, 0o600)
	if err != nil {
		return 0, err
	}
	defer os.Remove(path)
	defer f.Close()
	const size = 64 << 20
	if err := f.Truncate(size); err != nil {
		return 0, err
	}
	block := make([]byte, 4096)
	for i := range block {
		block[i] = byte(rand.IntN(256))
	}
	ctx, cancel := context.WithTimeout(ctx, s.span)
	defer cancel()
	start := time.Now()
	n := 0
	for ctx.Err() == nil {
		for range 16 {
			if _, err := f.WriteAt(block, int64(rand.IntN(size/4096))*4096); err != nil {
				return 0, err
			}
			n++
		}
		if err := f.Sync(); err != nil {
			return 0, err
		}
	}
	return float64(n) / time.Since(start).Seconds(), nil
}

// Stress keeps every thread busy until ctx ends or d passes.
func (s *Service) Stress(ctx context.Context, d time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	start := time.Now()
	var wg sync.WaitGroup
	for range runtime.NumCPU() {
		wg.Add(1)
		go func() {
			defer wg.Done()
			buf := make([]byte, 16<<10)
			for ctx.Err() == nil {
				for range 64 {
					sum := sha256.Sum256(buf)
					buf[0] = sum[0]
				}
			}
		}()
	}
	wg.Wait()
	took := time.Since(start).Round(time.Second)
	s.record(context.Background(), "bench.stress", "Ran a stress test",
		fmt.Sprintf("Kept all %d processor threads busy for %s.", runtime.NumCPU(), took), nil)
	return nil
}

func (s *Service) historyPath() string { return filepath.Join(s.dir, "benchmarks.json") }

// History returns earlier runs, newest first.
func (s *Service) History(context.Context) ([]core.BenchRun, error) {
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
	var runs []core.BenchRun
	if err := json.Unmarshal(b, &runs); err != nil {
		return nil, fmt.Errorf("the benchmark history is damaged: %w", err)
	}
	return runs, nil
}

func (s *Service) save(run core.BenchRun) error {
	if s.dir == "" {
		return nil
	}
	runs, _ := s.History(context.Background())
	runs = append([]core.BenchRun{run}, runs...)
	if len(runs) > keepRuns {
		runs = runs[:keepRuns]
	}
	b, err := json.MarshalIndent(runs, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.historyPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.historyPath())
}

func (s *Service) record(ctx context.Context, kind, title, summary string, err error) {
	if s.rec == nil {
		return
	}
	a := core.Activity{At: time.Now(), Kind: kind, Title: title, Outcome: core.OutcomeSuccess, Summary: summary}
	if err != nil {
		a.Outcome, a.Summary = core.OutcomeFailed, err.Error()
	}
	if _, rerr := s.rec.AddActivity(context.WithoutCancel(ctx), a); rerr != nil {
		s.log.Error("record activity", "error", rerr)
	}
}

var _ core.BenchService = (*Service)(nil)
