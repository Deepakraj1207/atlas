package bench

import (
	"bytes"
	"compress/zlib"
	"context"
	"crypto/sha256"
	"io"
	"math/rand/v2"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/blake2b"

	"github.com/deepakraj1207/atlas/internal/core"
)

// KernelName is how a kernel is shown.
func KernelName(k string) string { return core.BenchKernelName(k) }

var words = strings.Fields("orbit nebula comet planet stellar quasar pulsar galaxy photon gravity rocket cosmos signal " +
	"moon dust light vector matrix kernel thread cache memory engine drive score system window " +
	"the of and to in is it that for on with as at by from this be or an are")

type kernel struct {
	fn func()
	n  int // bytes processed by one call
}

var sink atomic.Uint64

// cpuData builds StellarHub's inputs: 1 MiB of random bytes to hash, and
// 256 KiB of word-like text to compress.
func cpuData() map[string]kernel {
	rnd := rand.New(rand.NewPCG(42, 42))
	hbuf := make([]byte, mb)
	fillRandom(hbuf, rnd)
	var tb strings.Builder
	for i := 0; i < 60000 && tb.Len() < 256*1024+64; i++ {
		if i > 0 {
			tb.WriteByte(' ')
		}
		tb.WriteString(words[rnd.IntN(len(words))])
		if rnd.Float64() < .15 {
			tb.WriteString(strconv.Itoa(rnd.IntN(1000)))
		}
	}
	text := []byte(tb.String())[:min(tb.Len(), 256*1024)]
	comp := compress(text, 6)
	return map[string]kernel{
		"sha256":  {func() { h := sha256.Sum256(hbuf); sink.Add(uint64(h[0])) }, len(hbuf)},
		"blake2b": {func() { h := blake2b.Sum512(hbuf); sink.Add(uint64(h[0])) }, len(hbuf)},
		"zlib_c":  {func() { sink.Add(uint64(len(compress(text, 6)))) }, len(text)},
		"zlib_d": {func() {
			r, _ := zlib.NewReader(bytes.NewReader(comp))
			n, _ := io.Copy(io.Discard, r)
			sink.Add(uint64(n))
		}, len(text)},
	}
}

func compress(b []byte, level int) []byte {
	var buf bytes.Buffer
	w, _ := zlib.NewWriterLevel(&buf, level)
	w.Write(b)
	w.Close()
	return buf.Bytes()
}

// runKernel runs fn on one thread per entry of lps (pinned to that logical
// processor; -1 is not pinned) for secs, and returns the total MB/s and each thread's.
func runKernel(ctx context.Context, fn func(), nbytes int, lps []int, secs float64, report func(rate float64, per []float64)) (float64, []float64) {
	n := len(lps)
	counts := make([]atomic.Int64, n)
	var stop atomic.Bool
	var ready, done sync.WaitGroup
	start := make(chan struct{})
	for i := range n {
		ready.Add(1)
		done.Add(1)
		go func() {
			defer done.Done()
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			pin(lps[i])
			ready.Done()
			<-start
			for !stop.Load() {
				fn()
				counts[i].Add(1)
			}
		}()
	}
	ready.Wait()
	t0 := time.Now()
	close(start)
	lastT, lastC := t0, int64(0)
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	perOf := func(dt float64) []float64 {
		per := make([]float64, n)
		for i := range counts {
			per[i] = float64(counts[i].Load()) * float64(nbytes) / mb / max(dt, 1e-6)
		}
		return per
	}
loop:
	for {
		select {
		case <-ctx.Done():
			break loop
		case now := <-tick.C:
			tot := int64(0)
			for i := range counts {
				tot += counts[i].Load()
			}
			report(float64(tot-lastC)*float64(nbytes)/mb/max(now.Sub(lastT).Seconds(), 1e-6), perOf(now.Sub(t0).Seconds()))
			lastT, lastC = now, tot
			if now.Sub(t0).Seconds() >= secs {
				break loop
			}
		}
	}
	stop.Store(true)
	dt := time.Since(t0).Seconds()
	done.Wait()
	per := perOf(dt)
	total := 0.0
	for _, v := range per {
		total += v
	}
	return total, per
}

// cpu is StellarHub's processor test: each kernel on one thread, then on
// every thread at once.
func (s *Service) cpu(ctx context.Context, scale float64, progress func(core.BenchProgress)) (core.CPUBench, error) {
	t0 := time.Now()
	fullSpeed()
	cores := topology()
	var lps []int
	for _, c := range cores {
		lps = append(lps, c.lps...)
	}
	threads := len(lps)
	data := cpuData()
	stSecs, mtSecs := 1.25*scale, 2.0*scale
	steps := float64(len(Kernels) * 2)
	r := core.CPUBench{Single: map[string]float64{}, Multi: map[string]float64{}, Threads: threads, Cores: len(cores)}
	perThread := map[string][]float64{}
	rep := newReporter(progress)
	for phase, secs := range []float64{stSecs, mtSecs} {
		multi := phase == 1
		for i, k := range Kernels {
			if err := ctx.Err(); err != nil {
				return r, err
			}
			step := float64(phase*len(Kernels) + i)
			kn := data[k]
			kn.fn() // warm-up
			title := "One thread: " + KernelName(k)
			tgt := []int{-1}
			if multi {
				title, tgt = "All "+strconv.Itoa(threads)+" threads: "+KernelName(k), lps
			}
			t1 := time.Now()
			total, per := runKernel(ctx, kn.fn, kn.n, tgt, secs, func(rate float64, per []float64) {
				p := core.BenchProgress{Frac: (step + min(time.Since(t1).Seconds()/secs, 1)) / steps, Title: title, Rate: rate, Unit: "MB/s"}
				if multi {
					p.PerThread = per
				}
				rep.send(p, false)
			})
			if err := ctx.Err(); err != nil {
				return r, err
			}
			key := "single " + k
			if multi {
				r.Multi[k], perThread[k], key = round1(total), per, "multi "+k
			} else {
				r.Single[k] = round1(total)
			}
			rep.done[key] = round1(total)
			rep.send(core.BenchProgress{Frac: (step + 1) / steps, Title: title, Rate: total, Unit: "MB/s"}, true)
		}
	}
	r.ScoreSingle, r.ScoreMulti = ScoreCPUPart(r.Single, "st"), ScoreCPUPart(r.Multi, "mt")
	r.Score = ScoreCPU(r.ScoreSingle, r.ScoreMulti)
	stSum, mtSum := 0.0, 0.0
	for _, k := range Kernels {
		stSum += r.Single[k]
		mtSum += r.Multi[k]
	}
	if stSum > 0 {
		r.Scaling = round2(mtSum / stSum)
	}
	// each logical processor against one thread alone, averaged over the kernels
	rel := make([]float64, threads)
	for i := range threads {
		sum := 0.0
		for _, k := range Kernels {
			if r.Single[k] > 0 && i < len(perThread[k]) {
				sum += perThread[k][i] / r.Single[k]
			}
		}
		rel[i] = sum / float64(len(Kernels))
	}
	i := 0
	for _, c := range cores {
		pc := core.CPUCore{Eff: c.eff}
		sum := 0.0
		for range c.lps {
			sum += rel[i]
			pc.Threads = append(pc.Threads, round3(rel[i]))
			i++
		}
		pc.Rel = round3(sum)
		r.PerCore = append(r.PerCore, pc)
	}
	r.Secs = round1(time.Since(t0).Seconds())
	return r, nil
}

func round1(v float64) float64 { return float64(int64(v*10+.5)) / 10 }
func round2(v float64) float64 { return float64(int64(v*100+.5)) / 100 }
func round3(v float64) float64 { return float64(int64(v*1000+.5)) / 1000 }

// cpuCore is a physical core: its efficiency class and logical processors.
type cpuCore struct {
	eff int
	lps []int
}

// flatTopology is used when the system doesn't describe its cores: one
// core per logical processor.
func flatTopology() []cpuCore {
	n := runtime.NumCPU()
	out := make([]cpuCore, n)
	for i := range out {
		out[i] = cpuCore{lps: []int{i}}
	}
	return out
}

// fillRandom fills b from rnd.
func fillRandom(b []byte, rnd *rand.Rand) {
	for i := range b {
		b[i] = byte(rnd.Uint32())
	}
}
