package core

import (
	"context"
	"time"
)

// BenchKind is what a benchmark run measured.
type BenchKind string

const (
	BenchFull    BenchKind = "full"
	BenchCPU     BenchKind = "cpu"
	BenchMemory  BenchKind = "memory"
	BenchDisk    BenchKind = "disk"
	BenchNetwork BenchKind = "network"
	BenchStress  BenchKind = "stress"
)

// CPUBench is the processor test: four kernels on one thread, then on
// every thread at once. Rates are MB/s, keyed by kernel (sha256, blake2b,
// zlib_c, zlib_d).
type CPUBench struct {
	Single, Multi           map[string]float64
	ScoreSingle, ScoreMulti int
	Score                   int
	Threads, Cores          int
	// Scaling is all threads' total against one thread.
	Scaling float64
	// PerCore is what each physical core delivered.
	PerCore []CPUCore
	Secs    float64
}

// CPUCore is one physical core's share of the processor test.
type CPUCore struct {
	// Eff is the core's efficiency class: on hybrid processors a higher
	// class is a faster core; all cores share one class otherwise.
	Eff int
	// Rel is what the core delivered as a multiple of one thread running
	// alone; Threads splits it by logical processor.
	Rel     float64
	Threads []float64
}

// MemBench is the memory test: bandwidth in GB/s, latency in ns.
type MemBench struct {
	Copy, Read, Write, Latency float64
	SizeMB, Threads            int
	Score                      int
	Secs                       float64
}

// DiskTest is one access pattern's result: MB/s, operations a second
// (random tests) and the average time of one request in µs (one at a time).
type DiskTest struct {
	Read, Write         float64
	ReadIOPS, WriteIOPS int
	ReadLat, WriteLat   float64
}

// DiskBench is the disk test on one drive, keyed by test: seq_q8, seq_q1,
// rnd_q32, rnd_q1.
type DiskBench struct {
	Drive  string
	SizeMB int
	Tests  map[string]DiskTest
	Score  int
	Secs   float64
}

// NetBench is the internet speed test: latency and jitter in ms, speeds in
// Mbit/s, data used in MB.
type NetBench struct {
	Host, Server    string
	Latency, Jitter float64
	Down, Up        float64
	DownMB, UpMB    int
	Secs            float64
}

// StressBench is the summary of a stress test.
type StressBench struct {
	Minutes int
	Elapsed float64
	// Errors counts wrong results: an unstable processor.
	Errors, Threads int
	Stopped         bool
	// HotStop is the temperature it stopped at for safety; 0 otherwise.
	HotStop    float64
	CPUTempMax float64
	// RateStart and RateEnd are the work done a second at the start and
	// at the end (MB/s of hashing).
	RateStart, RateEnd float64
	// ClockStart and ClockEnd are the processor's clock in MHz, when the
	// system reports it.
	ClockStart, ClockEnd int
	// Throttle is how far the clock fell below its level at the start,
	// in percent, when it fell 10% or more; ThrottleWhy is "thermal" when
	// the processor was at 92 °C or more, "clock" otherwise; ThrottleAt
	// is when it was seen, in seconds.
	Throttle    int     `json:",omitempty"`
	ThrottleWhy string  `json:",omitempty"`
	ThrottleAt  float64 `json:",omitempty"`
	// Series is the run's readings, thinned, for the charts.
	Series []StressSample `json:",omitempty"`
}

// StressSample is one reading during a stress test; a temperature or
// clock of 0 was not reported.
type StressSample struct {
	T     float64 // seconds since the start
	Temp  float64
	Clock int
	Rate  float64
}

// BenchRun is one saved run.
type BenchRun struct {
	ID   string
	At   time.Time
	Kind BenchKind
	// Score is the overall score for a full run, the part's score for
	// one test, and 0 for the network and stress tests.
	Score int
	// Scores are a full run's parts: cpu, memory, disk.
	Scores  map[string]int `json:",omitempty"`
	CPU     *CPUBench      `json:",omitempty"`
	Memory  *MemBench      `json:",omitempty"`
	Disk    *DiskBench     `json:",omitempty"`
	Network *NetBench      `json:",omitempty"`
	Stress  *StressBench   `json:",omitempty"`
}

// BenchRequest says what to run.
type BenchRequest struct {
	Kind BenchKind
	// Drive and SizeMB are for the disk test (SizeMB: 256, 1024 or 4096).
	Drive  string
	SizeMB int
	// Duration is for the stress test.
	Duration time.Duration
	// Temp reads the processor's temperature during a stress test; nil
	// or false when the system doesn't report it.
	Temp func() (float64, bool)
	// Clock reads the processor's clock in MHz during a stress test.
	Clock func() (int, bool)
}

// BenchProgress is how far a run has got.
type BenchProgress struct {
	// Frac is the share done, 0–1.
	Frac float64
	// Part is the part being measured in a full run ("cpu", "memory",
	// "disk"); Title says what runs now, in words.
	Part, Title string
	// Rate is the live figure, in Unit.
	Rate float64
	Unit string
	// Done holds each finished step's figure, keyed by step ("single
	// sha256", "copy", "seq_q8 read", "latency", "down"…).
	Done map[string]float64
	// PerThread is each thread's MB/s while every thread runs.
	PerThread []float64
	// Errors counts a stress test's wrong results so far; Sample is its
	// latest reading.
	Errors int
	Sample *StressSample
}

// BenchDrive is a drive the disk test can use.
type BenchDrive struct {
	Path, Label string
	Free, Total uint64
	System      bool
}

// BenchService measures the computer and keeps the results. The tests
// only read and write their own temporary file; the network test talks to
// a public speed test server and only runs when asked.
type BenchService interface {
	Run(ctx context.Context, req BenchRequest, progress func(BenchProgress)) (BenchRun, error)
	Drives(ctx context.Context) []BenchDrive
	History(ctx context.Context) ([]BenchRun, error)
	Delete(ctx context.Context, id string) error
	Clear(ctx context.Context) (int, error)
}

// BenchKernels are the processor test's four workloads, in order.
var BenchKernels = []string{"sha256", "blake2b", "zlib_c", "zlib_d"}

// BenchKernelName is how a kernel is shown.
func BenchKernelName(k string) string {
	switch k {
	case "sha256":
		return "SHA-256"
	case "blake2b":
		return "BLAKE2b"
	case "zlib_c":
		return "Compression (zlib)"
	case "zlib_d":
		return "Decompression (zlib)"
	}
	return k
}

// BenchDiskPattern is one of the disk test's access patterns.
type BenchDiskPattern struct {
	Key          string
	Block, Depth int
	Random       bool
}

// BenchDiskTests are StellarHub's four access patterns, in order.
var BenchDiskTests = []BenchDiskPattern{
	{"seq_q8", 1 << 20, 8, false},
	{"seq_q1", 1 << 20, 1, false},
	{"rnd_q32", 4096, 32, true},
	{"rnd_q1", 4096, 1, true},
}

// StressLimit is the processor temperature at which the stress test stops
// by itself, in °C.
const StressLimit = 100

// BenchTier is StellarHub's name for a score.
func BenchTier(score int) string {
	switch {
	case score >= 1700:
		return "Enthusiast"
	case score >= 1200:
		return "High end"
	case score >= 800:
		return "Strong"
	case score >= 450:
		return "Everyday"
	}
	return "Entry level"
}
