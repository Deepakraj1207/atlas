package sysmon

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

type fakeReader struct {
	samples []raw
	n       int
	ended   []int
	err     error
}

func (f *fakeReader) read() raw {
	r := f.samples[min(f.n, len(f.samples)-1)]
	f.n++
	return r
}

func (f *fakeReader) end(pid int) error {
	f.ended = append(f.ended, pid)
	return f.err
}

func TestComputeRatesAndPercentages(t *testing.T) {
	t0 := time.Unix(1000, 0)
	a := raw{at: t0, cpu: cpuTimes{100, 1000}, cores: []cpuTimes{{50, 500}, {50, 500}}, rx: 1000, tx: 500, procUnits: 100,
		procs: []rawProc{{pid: 10, name: "busy", cpu: 0, start: 1}, {pid: 11, name: "reused", cpu: 500, start: 1}}}
	b := raw{at: t0.Add(2 * time.Second), cpu: cpuTimes{600, 2000}, cores: []cpuTimes{{450, 1000}, {150, 1000}}, rx: 5000, tx: 500, procUnits: 100,
		procs: []rawProc{{pid: 10, name: "busy", cpu: 200, start: 1}, {pid: 11, name: "other", cpu: 10, start: 9}, {pid: 12, name: "new", cpu: 50, start: 3}}}

	first := compute(nil, &a)
	if first.Warm || first.CPU.Percent != 0 || len(first.Procs) != 2 {
		t.Fatalf("first sample = %+v", first)
	}
	s := compute(&a, &b)
	if !s.Warm || s.CPU.Percent != 50 {
		t.Errorf("cpu = %v", s.CPU.Percent)
	}
	if s.CPU.PerCore[0] != 80 || s.CPU.PerCore[1] != 20 {
		t.Errorf("per core = %v", s.CPU.PerCore)
	}
	if s.Net.RxRate != 2000 || s.Net.TxRate != 0 {
		t.Errorf("net = %+v", s.Net)
	}
	got := map[string]float64{}
	for _, p := range s.Procs {
		got[p.Name] = p.CPU
	}
	// 200 ticks = 2 s of processor time over 2 s on 2 threads = 50 %.
	if got["busy"] != 50 {
		t.Errorf("busy = %v", got["busy"])
	}
	if got["other"] != 0 || got["new"] != 0 {
		t.Errorf("a reused or new process has nothing to compare with: %v", got)
	}
}

func TestCountersGoingBackwardsGiveZero(t *testing.T) {
	a := raw{at: time.Unix(1, 0), cpu: cpuTimes{500, 1000}, rx: 100}
	b := raw{at: time.Unix(2, 0), cpu: cpuTimes{100, 900}, rx: 10}
	s := compute(&a, &b)
	if s.CPU.Percent != 0 || s.Net.RxRate != 0 {
		t.Errorf("%+v", s)
	}
}

func TestEndProcessChecksFirst(t *testing.T) {
	f := &fakeReader{samples: []raw{{procs: []rawProc{{pid: 50, name: "editor"}, {pid: 77, name: "atlas"}}}}}
	s := &Service{r: f, self: 77}
	ctx := context.Background()
	if _, err := s.EndProcess(ctx, procStats(50, "editor")); err == nil {
		t.Error("nothing sampled yet: the process can't be confirmed")
	}
	s.Sample(ctx)
	for _, tc := range []struct {
		pid  int
		name string
		want string
	}{
		{77, "atlas", "ATLAS itself"},
		{4, "System", "part of the system"},
		{50, "browser", "isn't running any more"},
		{99, "gone", "isn't running any more"},
	} {
		if _, err := s.EndProcess(ctx, procStats(tc.pid, tc.name)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%d %s: %v", tc.pid, tc.name, err)
		}
	}
	if len(f.ended) != 0 {
		t.Fatalf("nothing should have been ended: %v", f.ended)
	}
	if msg, err := s.EndProcess(ctx, procStats(50, "editor")); err != nil || !strings.Contains(msg, "editor") || len(f.ended) != 1 {
		t.Errorf("%q %v %v", msg, err, f.ended)
	}
	f.err = errors.New("access is denied")
	if _, err := s.EndProcess(ctx, procStats(50, "editor")); err == nil || !strings.Contains(err.Error(), "couldn't end editor: access is denied") {
		t.Errorf("%v", err)
	}
}

func TestCleanCPUName(t *testing.T) {
	for in, want := range map[string]string{
		"Intel(R) Core(TM) i7-1165G7 @ 2.80GHz":      "Intel Core i7-1165G7 @ 2.80GHz",
		"AMD Ryzen 7 7840U w/ Radeon  780M Graphics": "AMD Ryzen 7 7840U",
		"AMD Ryzen 9 5900X 12-Core Processor":        "AMD Ryzen 9 5900X",
		"13th Gen Intel(R) Core(TM) i5-13400F":       "13th Gen Intel Core i5-13400F",
	} {
		if got := cleanCPUName(in); got != want {
			t.Errorf("%q = %q, want %q", in, got, want)
		}
	}
}

func procStats(pid int, name string) core.ProcessStats {
	return core.ProcessStats{PID: pid, Name: name}
}
