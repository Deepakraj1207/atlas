package bench

import (
	"bytes"
	"context"
	"math/rand/v2"
	"runtime"
	"sort"
	"sync"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

// par runs fn(offset, length) split across threads and returns the best
// GB/s over reps passes.
func par(ctx context.Context, fn func(o, n int), size, threads, reps int) (float64, error) {
	best := 0.0
	sl := (size / threads) &^ 4095
	for range reps {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		var ready, done sync.WaitGroup
		start := make(chan struct{})
		for i := range threads {
			ready.Add(1)
			done.Add(1)
			go func() {
				defer done.Done()
				runtime.LockOSThread()
				defer runtime.UnlockOSThread()
				fullSpeed()
				ready.Done()
				<-start
				fn(i*sl, sl)
			}()
		}
		ready.Wait()
		t0 := time.Now()
		close(start)
		done.Wait()
		dt := time.Since(t0).Seconds()
		best = max(best, float64(sl*threads)/dt/1e9)
	}
	return best, nil
}

// chaseBuild makes a random cycle through every 64-byte line of a buffer:
// each step depends on the previous load.
func chaseBuild(nbytes int, rnd *rand.Rand) []uint64 {
	n := nbytes / 64
	buf := make([]uint64, nbytes/8)
	order := rnd.Perm(n)
	for i := range n {
		buf[order[i]*8] = uint64(order[(i+1)%n] * 8)
	}
	return buf
}

// chase walks the cycle and returns the time of one step in ns.
func chase(buf []uint64, steps int) float64 {
	p := uint64(0)
	t0 := time.Now()
	for range steps {
		p = buf[p]
	}
	d := time.Since(t0)
	sink.Add(p)
	return float64(d.Nanoseconds()) / float64(steps)
}

// memory is StellarHub's memory test.
func (s *Service) memory(ctx context.Context, scale float64, progress func(core.BenchProgress)) (core.MemBench, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	fullSpeed()
	t0 := time.Now()
	size := 128 * mb
	if avail, ok := memAvailable(); ok && avail > 3*1024*mb {
		size = 256 * mb
	}
	threads := max(1, min(8, runtime.NumCPU()))
	reps := max(2, int(8*scale+.5))
	r := core.MemBench{SizeMB: size / mb, Threads: threads}
	rep := newReporter(progress)
	const bwTitle, latTitle = "Measuring memory bandwidth…", "Measuring memory latency…"
	rep.send(core.BenchProgress{Frac: .02, Title: "Preparing the memory test…"}, true)
	a, b := make([]byte, size), make([]byte, size)
	for i := range a { // commits every page before measuring
		a[i] = 0x5A
	}
	copy(b, a)
	tests := []struct {
		name string
		fn   func(o, n int)
		mult float64
		out  *float64
	}{
		{"copy", func(o, n int) { copy(b[o:o+n], a[o:o+n]) }, 1, &r.Copy},
		// equal buffers: reads two bytes per byte compared
		{"read", func(o, n int) {
			if !bytes.Equal(a[o:o+n], b[o:o+n]) {
				sink.Add(1)
			}
		}, 2, &r.Read},
		{"write", func(o, n int) { clear(b[o : o+n]) }, 1, &r.Write},
	}
	for i, t := range tests {
		rep.send(core.BenchProgress{Frac: (float64(i) + .1) / 4, Title: bwTitle, Unit: "GB/s"}, true)
		v, err := par(ctx, t.fn, size, threads, reps)
		if err != nil {
			return r, err
		}
		*t.out = round2(v * t.mult)
		rep.done[t.name] = *t.out
		rep.send(core.BenchProgress{Frac: float64(i+1) / 4, Title: bwTitle, Rate: *t.out, Unit: "GB/s"}, true)
	}
	a, b = nil, nil
	rep.send(core.BenchProgress{Frac: .78, Title: latTitle, Unit: "ns"}, true)
	rnd := rand.New(rand.NewPCG(7, 7))
	big, small := chaseBuild(64*mb, rnd), chaseBuild(16*1024, rnd)
	rounds := max(4, int(12*scale+.5))
	var diffs []float64
	for i := range rounds {
		if err := ctx.Err(); err != nil {
			return r, err
		}
		sm := chase(small, 60000)
		diffs = append(diffs, chase(big, 60000)-sm)
		cur := median(diffs)
		rep.send(core.BenchProgress{Frac: .8 + .2*float64(i+1)/float64(rounds), Title: latTitle, Rate: round1(max(1, cur)), Unit: "ns"}, i == rounds-1)
	}
	r.Latency = round1(max(1, median(diffs)))
	r.Score = ScoreMemory(r.Copy, r.Read, r.Write, r.Latency)
	r.Secs = round1(time.Since(t0).Seconds())
	return r, nil
}

// median is the upper middle of the values, as StellarHub takes it.
func median(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	s := append([]float64(nil), v...)
	sort.Float64s(s)
	return s[len(s)/2]
}
