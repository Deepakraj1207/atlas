package bench

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/deepakraj1207/atlas/internal/core"
)

// SizesMB are the test file sizes the disk test accepts.
var SizesMB = []int{64, 256, 1024, 4096}

// DiskTests are StellarHub's four access patterns, in order.
var DiskTests = core.BenchDiskTests

// tmpPrefix starts the name of every test file, so a file left by a run
// that crashed can be found and removed.
const tmpPrefix = "ATLAS-bench-"

// ioFile is one handle on the test file, without the system's cache.
type ioFile interface {
	ReadAt(p []byte, off int64) (int, error)
	WriteAt(p []byte, off int64) (int, error)
	Close() error
}

// aligned returns n bytes starting on a 4 KB boundary, as unbuffered I/O
// needs.
func aligned(n int) []byte {
	b := make([]byte, n+4096)
	off := int(-uintptr(unsafe.Pointer(&b[0])) & 4095)
	return b[off : off+n : off+n]
}

var errDisk = errors.New("the disk returned an error during the test")

// qdRun keeps depth requests in flight for secs, each on its own handle.
// It returns MB/s, operations a second and the average request time in µs.
func qdRun(ctx context.Context, tf *testFile, size int64, block, depth int, random, write bool, secs float64, src []byte, report func(rate, frac float64)) (float64, float64, float64, error) {
	nblk := size / int64(block)
	var done, latNs, seq atomic.Int64
	var stop atomic.Bool
	var wg sync.WaitGroup
	var errOnce sync.Once
	var firstErr error
	fail := func(err error) {
		errOnce.Do(func() { firstErr = err })
		stop.Store(true)
	}
	handles := make([]ioFile, 0, depth)
	defer func() {
		for _, h := range handles {
			h.Close()
		}
	}()
	for range depth {
		h, err := tf.open()
		if err != nil {
			return 0, 0, 0, err
		}
		handles = append(handles, h)
	}
	start := make(chan struct{})
	for i, h := range handles {
		wg.Add(1)
		go func() {
			defer wg.Done()
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			fullSpeed()
			buf := aligned(block)
			copy(buf, src)
			rng := rand.New(rand.NewPCG(uint64(1234+depth), uint64(i)))
			<-start
			for !stop.Load() {
				var off int64
				if random {
					off = rng.Int64N(nblk) * int64(block)
				} else {
					off = (seq.Add(1) - 1) % nblk * int64(block)
				}
				t := time.Now()
				var err error
				if write {
					_, err = h.WriteAt(buf, off)
				} else {
					_, err = h.ReadAt(buf, off)
				}
				if err != nil {
					fail(fmt.Errorf("%w: %v", errDisk, err))
					return
				}
				latNs.Add(int64(time.Since(t)))
				done.Add(1)
			}
		}()
	}
	t0 := time.Now()
	close(start)
	tick := time.NewTicker(200 * time.Millisecond)
	lastT, lastN := t0, int64(0)
loop:
	for {
		select {
		case <-ctx.Done():
			break loop
		case now := <-tick.C:
			n := done.Load()
			report(float64(n-lastN)*float64(block)/1e6/max(now.Sub(lastT).Seconds(), 1e-6), min(1, now.Sub(t0).Seconds()/secs))
			lastT, lastN = now, n
			if stop.Load() || now.Sub(t0).Seconds() >= secs {
				break loop
			}
		}
	}
	tick.Stop()
	stop.Store(true)
	wg.Wait()
	dt := time.Since(t0).Seconds()
	if firstErr != nil {
		return 0, 0, 0, firstErr
	}
	if err := ctx.Err(); err != nil {
		return 0, 0, 0, err
	}
	n := done.Load()
	lat := 0.0
	if n > 0 {
		lat = float64(latNs.Load()) / float64(n) / 1e3
	}
	return float64(n) * float64(block) / 1e6 / dt, float64(n) / dt, lat, nil
}

// Drives lists the drives the disk test can use, the system's first.
func (s *Service) Drives(context.Context) []core.BenchDrive {
	ds := listDrives()
	slices.SortStableFunc(ds, func(a, b core.BenchDrive) int {
		if a.System != b.System {
			if a.System {
				return -1
			}
			return 1
		}
		return 0
	})
	return ds
}

// sweep removes test files left by a run that crashed.
func sweep(dir string) {
	ms, _ := filepath.Glob(filepath.Join(dir, tmpPrefix+"*.tmp"))
	for _, p := range ms {
		os.Remove(p)
	}
}

// disk is StellarHub's disk test: a test file filled first, then each
// access pattern read and written for secs.
func (s *Service) disk(ctx context.Context, drive string, sizeMB int, scale float64, progress func(core.BenchProgress)) (core.DiskBench, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	fullSpeed()
	t0 := time.Now()
	if drive == "" {
		if ds := s.Drives(ctx); len(ds) > 0 {
			drive = ds[0].Path
		} else {
			drive = os.TempDir()
		}
	}
	if sizeMB == 0 {
		sizeMB = 1024
	}
	r := core.DiskBench{Drive: drive, SizeMB: sizeMB, Tests: map[string]core.DiskTest{}}
	if !slices.Contains(SizesMB, sizeMB) {
		return r, fmt.Errorf("a test file of %d MB is not offered", sizeMB)
	}
	size := int64(sizeMB) * mb
	dir, own := tmpDir(drive)
	free, _, ok := diskSpace(drive)
	if !ok {
		return r, fmt.Errorf("%s is not available", drive)
	}
	if need := uint64(size) + 1024*mb; free < need {
		return r, fmt.Errorf("%s needs at least %.1f GB free for this test", drive, float64(need)/(1<<30))
	}
	if own {
		if _, err := os.Stat(dir); err != nil {
			if err := os.MkdirAll(dir, 0o700); err != nil {
				return r, fmt.Errorf("ATLAS can't write on %s", drive)
			}
			defer os.Remove(dir) // only removed if empty
		}
	}
	sweep(dir)
	src := aligned(mb)
	fillRandom(src, rand.New(rand.NewPCG(9, 9)))
	tf, err := createTestFile(dir)
	if err != nil {
		return r, fmt.Errorf("the system didn't let ATLAS create the test file: %w", err)
	}
	defer tf.close()
	secs := 3 * scale
	steps := float64(1 + len(DiskTests)*2)
	rep := newReporter(progress)
	title := fmt.Sprintf("Preparing a %s test file…", sizeText(sizeMB))
	// fill the whole file first: reads past the written part never reach the disk
	nchunks := size / mb
	tf0 := time.Now()
	for i := range nchunks {
		if err := ctx.Err(); err != nil {
			return r, err
		}
		if _, err := tf.keeper.WriteAt(src, i*mb); err != nil {
			return r, fmt.Errorf("%w: %v", errDisk, err)
		}
		if i%16 == 0 {
			p := core.BenchProgress{Frac: float64(i) / float64(nchunks) / steps, Title: title, Unit: "MB/s"}
			if el := time.Since(tf0).Seconds(); el > .05 {
				p.Rate = round1(float64(i) * mb / 1e6 / el)
			}
			rep.send(p, false)
		}
	}
	step := 1.0
	for _, t := range DiskTests {
		res := core.DiskTest{}
		for _, write := range []bool{false, true} {
			kind := "read"
			if write {
				kind = "write"
			}
			title := "Measuring the disk…"
			mbs, iops, lat, err := qdRun(ctx, tf, size, t.Block, t.Depth, t.Random, write, secs, src, func(rate, frac float64) {
				rep.send(core.BenchProgress{Frac: (step + frac) / steps, Title: title, Part: t.Key + " " + kind, Rate: round1(rate), Unit: "MB/s"}, false)
			})
			if err != nil {
				return r, err
			}
			mbs = round1(mbs)
			if write {
				res.Write = mbs
			} else {
				res.Read = mbs
			}
			if t.Random {
				if write {
					res.WriteIOPS = int(iops + .5)
				} else {
					res.ReadIOPS = int(iops + .5)
				}
			}
			if t.Depth == 1 {
				if write {
					res.WriteLat = round1(lat)
				} else {
					res.ReadLat = round1(lat)
				}
			}
			rep.done[t.Key+" "+kind] = mbs
			rep.send(core.BenchProgress{Frac: (step + 1) / steps, Title: title, Part: t.Key + " " + kind, Rate: mbs, Unit: "MB/s"}, true)
			step++
		}
		r.Tests[t.Key] = res
	}
	r.Score = ScoreDisk(r.Tests)
	r.Secs = round1(time.Since(t0).Seconds())
	return r, nil
}

func sizeText(sizeMB int) string {
	if sizeMB >= 1024 {
		return fmt.Sprintf("%d GB", sizeMB/1024)
	}
	return fmt.Sprintf("%d MB", sizeMB)
}
