package autopilot

import (
	"context"
	"math"
	"strings"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

// probes reads each thing at most once per check (StellarHub's ctx).
type probes struct {
	s   *Service
	ctx context.Context

	snap     *core.SystemSnapshot
	snapDone bool
	memo     map[string]any
}

func (p *probes) once(key string, f func() any) any {
	if p.memo == nil {
		p.memo = map[string]any{}
	}
	if v, ok := p.memo[key]; ok {
		return v
	}
	v := f()
	p.memo[key] = v
	return v
}

type pair[T any] struct {
	v  T
	ok bool
}

func (p *probes) sample() *core.SystemSnapshot {
	if !p.snapDone {
		p.snapDone = true
		if p.s.d.Monitor != nil {
			if sn, err := p.s.d.Monitor.Sample(p.ctx); err == nil {
				p.snap = &sn
			}
		}
	}
	return p.snap
}

func (p *probes) uptime() (time.Duration, bool) {
	sn := p.sample()
	if sn == nil || sn.Uptime == 0 {
		return 0, false
	}
	return sn.Uptime, true
}

// power: plugged in, battery percent; ok false when there's no battery.
func (p *probes) power() (bool, int, bool) {
	sn := p.sample()
	if sn == nil || sn.Battery == nil {
		return true, 0, false
	}
	return sn.Battery.Plugged, sn.Battery.Percent, true
}

func sameDrive(mount, drive string) bool {
	m := strings.TrimRight(strings.ToUpper(mount), `\/`)
	d := strings.TrimRight(strings.ToUpper(drive), `\/`)
	if m == "" {
		m = "/"
	}
	if d == "" {
		d = "/"
	}
	return m == d
}

func (p *probes) freeGB(drive string) (float64, bool) {
	sn := p.sample()
	if sn == nil {
		return 0, false
	}
	for _, d := range sn.Disks {
		if sameDrive(d.Mount, drive) {
			return float64(d.Free) / (1 << 30), true
		}
	}
	return 0, false
}

func (p *probes) memPct() (float64, bool) {
	sn := p.sample()
	if sn == nil || sn.Mem.Total == 0 {
		return 0, false
	}
	return float64(sn.Mem.Used) * 100 / float64(sn.Mem.Total), true
}

func (p *probes) cpu() (float64, bool) {
	r := p.once("cpu", func() any {
		sn := p.sample()
		if sn == nil {
			return pair[float64]{}
		}
		if !sn.Warm && p.s.d.Monitor != nil { // the first sample has nothing to compare with
			time.Sleep(time.Second)
			if again, err := p.s.d.Monitor.Sample(p.ctx); err == nil {
				sn = &again
			}
		}
		return pair[float64]{sn.CPU.Percent, sn.Warm}
	}).(pair[float64])
	return r.v, r.ok
}

// temp: the processor's hottest sensor, or the hottest graphics card.
func (p *probes) temp(sensor string) (float64, bool) {
	sn := p.sample()
	if sn == nil {
		return 0, false
	}
	best := math.Inf(-1)
	if sensor == "cpu" {
		for _, t := range sn.Temps {
			l := strings.ToLower(t.Label)
			if strings.Contains(l, "cpu") || strings.Contains(l, "package") || strings.Contains(l, "tctl") ||
				strings.Contains(l, "core") || strings.Contains(l, "k10temp") || strings.Contains(l, "thermal zone") || strings.Contains(l, "acpi") {
				best = math.Max(best, t.Celsius)
			}
		}
	} else {
		for _, g := range sn.GPUs {
			if g.Celsius > 0 {
				best = math.Max(best, g.Celsius)
			}
		}
	}
	if math.IsInf(best, -1) {
		return 0, false
	}
	return best, true
}

func (p *probes) procs() map[string]bool {
	return p.once("procs", func() any { return p.s.p.procs() }).(map[string]bool)
}

func (p *probes) idle() (time.Duration, bool) {
	r := p.once("idle", func() any { v, ok := p.s.p.idle(); return pair[time.Duration]{v, ok} }).(pair[time.Duration])
	return r.v, r.ok
}

func (p *probes) locked() (bool, bool) {
	r := p.once("locked", func() any { v, ok := p.s.p.locked(p.ctx); return pair[bool]{v, ok} }).(pair[bool])
	return r.v, r.ok
}

func (p *probes) full() int {
	return p.once("full", func() any { return p.s.p.fullscreen() }).(int)
}

func (p *probes) wifi() (string, bool) {
	r := p.once("wifi", func() any { v, ok := p.s.p.wifi(p.ctx); return pair[string]{v, ok} }).(pair[string])
	return r.v, r.ok
}

func (p *probes) metered() (bool, bool) {
	r := p.once("metered", func() any { v, ok := p.s.p.metered(p.ctx); return pair[bool]{v, ok} }).(pair[bool])
	return r.v, r.ok
}

func (p *probes) call() (bool, bool) {
	r := p.once("call", func() any { v, ok := p.s.p.inCall(p.ctx); return pair[bool]{v, ok} }).(pair[bool])
	return r.v, r.ok
}

// pending: when the last driver search or update check ended, and what
// it found.
func (p *probes) pending(kind string) (int64, int) {
	if kind == "newDrivers" {
		if p.s.d.Drivers == nil {
			return 0, 0
		}
		ls := p.s.d.Drivers.LastSearch()
		if ls.At.IsZero() {
			return 0, 0
		}
		return ls.At.Unix(), len(ls.Updates)
	}
	if p.s.d.Updates == nil {
		return 0, 0
	}
	sum, ups, ok, err := p.s.d.Updates.LatestCheck(p.ctx)
	if err != nil || !ok {
		return 0, 0
	}
	n := 0
	for _, u := range ups {
		if !u.Held {
			n++
		}
	}
	return sum.FinishedAt.Unix(), n
}

// junkGB measures the junk, at most once an hour (a measure only reads).
func (p *probes) junkGB(st *state) (float64, bool) {
	now := p.s.now()
	if st.Junk != nil && now.Unix()-st.Junk.At < 3600 {
		return float64(st.Junk.Bytes) / (1 << 30), true
	}
	if p.s.d.Junk == nil {
		return 0, false
	}
	sc, err := p.s.d.Junk.Scan(p.ctx, nil)
	if err != nil {
		return 0, false
	}
	st.Junk = &junkMeasure{At: now.Unix(), Bytes: sc.Bytes()}
	return float64(sc.Bytes()) / (1 << 30), true
}
