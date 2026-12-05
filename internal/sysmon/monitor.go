// Package sysmon reads the computer's live state: processor and memory
// load, drives, network traffic, battery, temperatures and running
// programs. Each platform reads raw counters (raw.go); this file turns two
// samples into rates and percentages. Reading never changes anything; the
// one change it can make, ending a program, is checked first.
package sysmon

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

// cpuTimes are processor time counters in any unit: busy and total.
type cpuTimes struct{ busy, total uint64 }

// rawProc is one process's counters.
type rawProc struct {
	pid   int
	name  string
	cpu   uint64 // processor time used, in raw.procUnits per second
	mem   uint64
	start uint64 // start time, to tell a reused process ID apart
}

// raw is what a platform reads in one go.
type raw struct {
	at       time.Time
	cpu      cpuTimes
	cores    []cpuTimes
	cpuName  string
	mhz      int
	mem      core.MemStats
	disks    []core.DiskStats
	rx, tx   uint64
	ifaces   []string
	battery  *core.BatteryStats
	temps    []core.TempStats
	uptime   time.Duration
	procs    []rawProc
	procsErr string
	// diskRead and diskWrite are bytes since start (diskKnown); a platform
	// that reads rates directly sets diskRates instead.
	diskRead, diskWrite uint64
	diskKnown           bool
	diskRates           *[2]float64
	// gpus are read as they are now.
	gpus []core.GPUStats
	// procUnits is how many rawProc.cpu units make one second.
	procUnits float64
}

// reader reads raw counters; each platform provides one.
type reader interface {
	read() raw
	end(pid int) error
}

// Service implements core.MonitorService.
type Service struct {
	r    reader
	mu   sync.Mutex
	prev *raw
	self int
	rec  core.ActivityRecorder // may be nil
}

// New creates the monitor for this computer. rec records ended programs
// in Activity History; it may be nil.
func New(rec core.ActivityRecorder) *Service {
	return &Service{r: newReader(), self: os.Getpid(), rec: rec}
}

// Sample reads the current state and compares it with the previous sample.
func (s *Service) Sample(ctx context.Context) (core.SystemSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return core.SystemSnapshot{}, err
	}
	cur := s.r.read()
	if cur.at.IsZero() {
		cur.at = time.Now()
	}
	s.mu.Lock()
	prev := s.prev
	s.prev = &cur
	s.mu.Unlock()
	return compute(prev, &cur), nil
}

// compute turns two raw samples into a snapshot. prev may be nil.
func compute(prev, cur *raw) core.SystemSnapshot {
	snap := core.SystemSnapshot{
		At:       cur.at,
		Uptime:   cur.uptime,
		Mem:      cur.mem,
		Disks:    cur.disks,
		Battery:  cur.battery,
		Temps:    cur.temps,
		ProcsErr: cur.procsErr,
		CPU:      core.CPUStats{Name: cur.cpuName, MHz: cur.mhz, Threads: len(cur.cores)},
		Net:      core.NetStats{RxTotal: cur.rx, TxTotal: cur.tx, Interfaces: cur.ifaces},
		GPUs:     cur.gpus,
	}
	if r := cur.diskRates; r != nil {
		snap.DiskIO = core.DiskIO{Known: true, ReadRate: r[0], WriteRate: r[1]}
	}
	snap.Procs = make([]core.ProcessStats, 0, len(cur.procs))
	if prev == nil {
		for _, p := range cur.procs {
			snap.Procs = append(snap.Procs, core.ProcessStats{PID: p.pid, Name: p.name, Mem: p.mem})
		}
		return snap
	}
	snap.Warm = true
	snap.CPU.Percent = percent(prev.cpu, cur.cpu)
	if len(prev.cores) == len(cur.cores) {
		snap.CPU.PerCore = make([]float64, len(cur.cores))
		for i := range cur.cores {
			snap.CPU.PerCore[i] = percent(prev.cores[i], cur.cores[i])
		}
	}
	secs := cur.at.Sub(prev.at).Seconds()
	if secs > 0 {
		if cur.rx >= prev.rx {
			snap.Net.RxRate = float64(cur.rx-prev.rx) / secs
		}
		if cur.tx >= prev.tx {
			snap.Net.TxRate = float64(cur.tx-prev.tx) / secs
		}
		if cur.diskKnown && prev.diskKnown && cur.diskRead >= prev.diskRead && cur.diskWrite >= prev.diskWrite {
			snap.DiskIO = core.DiskIO{Known: true, ReadRate: float64(cur.diskRead-prev.diskRead) / secs, WriteRate: float64(cur.diskWrite-prev.diskWrite) / secs}
		}
	}
	before := make(map[[2]uint64]uint64, len(prev.procs))
	for _, p := range prev.procs {
		before[[2]uint64{uint64(p.pid), p.start}] = p.cpu
	}
	threads := float64(max(len(cur.cores), 1))
	for _, p := range cur.procs {
		ps := core.ProcessStats{PID: p.pid, Name: p.name, Mem: p.mem}
		if was, ok := before[[2]uint64{uint64(p.pid), p.start}]; ok && p.cpu >= was && secs > 0 && cur.procUnits > 0 {
			used := float64(p.cpu-was) / cur.procUnits
			ps.CPU = min(used/(secs*threads)*100, 100)
		}
		snap.Procs = append(snap.Procs, ps)
	}
	return snap
}

func percent(a, b cpuTimes) float64 {
	if b.total <= a.total || b.busy < a.busy {
		return 0
	}
	p := float64(b.busy-a.busy) / float64(b.total-a.total) * 100
	return min(max(p, 0), 100)
}

// EndProcess ends a program after checking it is still the one the user
// chose. It refuses ATLAS itself and the system's own core processes.
func (s *Service) EndProcess(ctx context.Context, p core.ProcessStats) (string, error) {
	summary, err := s.endProcess(ctx, p)
	if s.rec != nil {
		a := core.Activity{At: time.Now(), Kind: "process.end", Title: "Ended " + p.Name, Outcome: core.OutcomeSuccess, Summary: summary,
			Details: fmt.Sprintf("Process ID: %d", p.PID)}
		if err != nil {
			a.Outcome, a.Summary = core.OutcomeFailed, "Not ended: "+err.Error()
		}
		_, _ = s.rec.AddActivity(context.WithoutCancel(ctx), a)
	}
	return summary, err
}

func (s *Service) endProcess(ctx context.Context, p core.ProcessStats) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if p.PID == s.self {
		return "", errors.New("that is ATLAS itself; quit it with q instead")
	}
	if p.PID <= 4 {
		return "", fmt.Errorf("%s is part of the system and can't be ended", p.Name)
	}
	s.mu.Lock()
	var known *rawProc
	if s.prev != nil {
		for i := range s.prev.procs {
			if s.prev.procs[i].pid == p.PID {
				known = &s.prev.procs[i]
			}
		}
	}
	s.mu.Unlock()
	if known == nil || known.name != p.Name {
		return "", fmt.Errorf("%s (process %d) isn't running any more", p.Name, p.PID)
	}
	if err := s.r.end(p.PID); err != nil {
		return "", fmt.Errorf("couldn't end %s: %w", p.Name, err)
	}
	return endedSummary(p.Name), nil
}

var _ core.MonitorService = (*Service)(nil)

// cleanCPUName drops the trademark noise from a processor name.
func cleanCPUName(s string) string {
	for _, junk := range []string{"(R)", "(TM)", "(tm)", "CPU ", " Processor"} {
		s = strings.ReplaceAll(s, junk, "")
	}
	if i := strings.Index(s, " w/ "); i > 0 {
		s = s[:i]
	}
	if i := strings.Index(s, "-Core"); i > 0 {
		if j := strings.LastIndex(s[:i], " "); j > 0 {
			s = s[:j]
		}
	}
	return strings.Join(strings.Fields(s), " ")
}

// Drives lists the mounted drives (Windows) or real file systems (Linux).
func Drives() []core.DiskStats { return readDrivesNow() }
