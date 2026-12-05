package bench

import (
	"bytes"
	"compress/zlib"
	"context"
	"crypto/sha256"
	"io"
	"math/rand/v2"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

const (
	// StressLimit stops the stress test when the processor reaches it, in °C.
	StressLimit = core.StressLimit
	// StressMax is the longest stress test, enforced here and not only in
	// the interface.
	StressMax = time.Hour
	// StressMin is the shortest.
	StressMin = 5 * time.Second
	// throttleHot is the temperature from which a clock drop is put down
	// to heat.
	throttleHot = 92
)

// stressTick is how often the stress test reads the temperature.
var (
	stressTick = 500 * time.Millisecond
	stressMin  = StressMin
)

// stress loads every logical processor and checks every result: a wrong
// hash or a failed compression round trip is a calculation error (an
// unstable processor, overclock or undervolt). It stops at the duration,
// when cancelled, or by itself at StressLimit °C.
func (s *Service) stress(ctx context.Context, req core.BenchRequest, progress func(core.BenchProgress)) core.StressBench {
	dur := min(StressMax, max(stressMin, req.Duration))
	if req.Duration == 0 {
		dur = time.Minute
	}
	var lps []int
	for _, c := range topology() {
		lps = append(lps, c.lps...)
	}
	data := make([]byte, mb)
	fillRandom(data, rand.New(rand.NewPCG(5, 5)))
	want := sha256.Sum256(data)
	text := []byte(strings.Repeat(strings.Join(words, " "), 400))
	text = text[:min(len(text), 128*1024)]
	counts := make([]atomic.Int64, len(lps))
	var errs atomic.Int64
	var stop atomic.Bool
	var wg sync.WaitGroup
	for i, lp := range lps {
		wg.Add(1)
		go func() {
			defer wg.Done()
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			pin(lp)
			for n := int64(0); !stop.Load(); n++ {
				if sha256.Sum256(data) != want {
					errs.Add(1)
				}
				if n%8 == 0 {
					zr, err := zlib.NewReader(bytes.NewReader(compress(text, 1)))
					var out []byte
					if err == nil {
						out, err = io.ReadAll(zr)
					}
					if err != nil || !bytes.Equal(out, text) {
						errs.Add(1)
					}
				}
				counts[i].Store(n + 1)
			}
		}()
	}
	r := core.StressBench{Minutes: int(dur / time.Minute), Threads: len(lps)}
	t0 := time.Now()
	lastT, lastC := t0, int64(0)
	var series []core.StressSample
	tick := time.NewTicker(stressTick)
loop:
	for {
		select {
		case <-ctx.Done():
			r.Stopped = true
			break loop
		case now := <-tick.C:
			smp := core.StressSample{T: round1(now.Sub(t0).Seconds())}
			if req.Temp != nil {
				if t, ok := req.Temp(); ok {
					smp.Temp = t
					r.CPUTempMax = max(r.CPUTempMax, t)
					if t >= StressLimit {
						r.HotStop = t
					}
				}
			}
			if req.Clock != nil {
				if c, ok := req.Clock(); ok {
					smp.Clock = c
				}
			}
			tot := int64(0)
			for i := range counts {
				tot += counts[i].Load()
			}
			smp.Rate = float64(tot-lastC) * mb / 1e6 / max(now.Sub(lastT).Seconds(), 1e-6)
			lastT, lastC = now, tot
			series = append(series, smp)
			throttleCheck(&r, series)
			progress(core.BenchProgress{Frac: min(1, now.Sub(t0).Seconds()/dur.Seconds()), Title: "Stress test running…",
				Rate: float64(int(smp.Rate + .5)), Unit: "MB/s", Errors: int(errs.Load()), Sample: &smp})
			if r.HotStop > 0 {
				r.Stopped = true
				break loop
			}
			if now.Sub(t0) >= dur {
				break loop
			}
		}
	}
	tick.Stop()
	stop.Store(true)
	wg.Wait()
	r.Elapsed = round1(time.Since(t0).Seconds())
	r.Errors = int(errs.Load())
	k := max(1, len(series)/6)
	if len(series) > 0 {
		first, last := series[:min(k, len(series))], series[max(0, len(series)-k):]
		r.RateStart, r.RateEnd = avgRate(first), avgRate(last)
		r.ClockStart, r.ClockEnd = avgClock(first), avgClock(last)
	}
	r.Series = thin(series, 300)
	return r
}

// throttleCheck is StellarHub's: the clock falling 10% or more below its
// level at the start of the run.
func throttleCheck(r *core.StressBench, series []core.StressSample) {
	var S []core.StressSample
	for _, q := range series {
		if q.Clock > 0 {
			S = append(S, q)
		}
	}
	if len(S) < 16 {
		return
	}
	nb := max(8, min(40, len(S)/4))
	base := make([]int, 0, nb)
	for _, q := range S[:nb] {
		base = append(base, q.Clock)
	}
	sort.Ints(base)
	b0 := float64(base[int(float64(len(base))*.75)])
	tail := make([]int, 0, 8)
	hot := 0.0
	for _, q := range S[len(S)-8:] {
		tail = append(tail, q.Clock)
		hot = max(hot, q.Temp)
	}
	sort.Ints(tail)
	now := float64(tail[len(tail)/2])
	drop := (b0 - now) / b0 * 100
	if drop < 10 {
		return
	}
	why := "clock"
	if hot >= throttleHot {
		why = "thermal"
	}
	if r.Throttle == 0 {
		r.ThrottleAt = series[len(series)-1].T
	}
	r.Throttle, r.ThrottleWhy = max(r.Throttle, int(drop+.5)), why
}

func avgRate(s []core.StressSample) float64 {
	sum := 0.0
	for _, q := range s {
		sum += q.Rate
	}
	return float64(int(sum/float64(len(s)) + .5))
}

func avgClock(s []core.StressSample) int {
	sum, n := 0, 0
	for _, q := range s {
		if q.Clock > 0 {
			sum += q.Clock
			n++
		}
	}
	if n == 0 {
		return 0
	}
	return (sum + n/2) / n
}

// thin keeps at most n readings, evenly spread, and always the last.
func thin(s []core.StressSample, n int) []core.StressSample {
	if len(s) <= n {
		return s
	}
	out := make([]core.StressSample, 0, n)
	for i := range n - 1 {
		out = append(out, s[i*len(s)/(n-1)])
	}
	return append(out, s[len(s)-1])
}
