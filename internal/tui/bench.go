package tui

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/components"
	"github.com/deepakraj1207/atlas/internal/tui/screens"
)

// Benchmark Testing: one test at a time, run in the background, its
// progress shown live; the history and the drives are read when a tab
// first needs them.

type (
	benchHistoryMsg struct {
		runs []core.BenchRun
		err  error
		// note is said once the history is read again after a change.
		note string
	}
	benchDrivesMsg struct{ drives []core.BenchDrive }
	benchEventMsg  struct {
		ev benchEvent
		ch chan benchEvent
	}
)

type benchEvent struct {
	progress *core.BenchProgress
	done     *core.BenchRun
	err      error
}

// sensorBox hands the live monitor's latest processor temperature and
// clock to a running stress test.
type sensorBox struct {
	mu    sync.Mutex
	temp  float64
	tok   bool
	clock int
}

func (s *sensorBox) set(snap core.SystemSnapshot) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.temp, s.tok = screens.CPUTemp(snap.Temps)
	s.clock = snap.CPU.MHz
}

func (s *sensorBox) Temp() (float64, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.temp, s.tok
}

func (s *sensorBox) Clock() (int, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.clock, s.clock > 0
}

func loadBenchHistory(svc core.BenchService, note string) tea.Cmd {
	return run(10*time.Second, func(ctx context.Context) tea.Msg {
		runs, err := svc.History(ctx)
		return benchHistoryMsg{runs: runs, err: err, note: note}
	})
}

func loadBenchDrives(svc core.BenchService) tea.Cmd {
	return run(30*time.Second, func(ctx context.Context) tea.Msg {
		return benchDrivesMsg{drives: svc.Drives(ctx)}
	})
}

func waitBench(ch chan benchEvent) tea.Cmd {
	return func() tea.Msg { return benchEventMsg{ev: <-ch, ch: ch} }
}

// ensureBench reads what a Benchmark tab needs, once.
func (m Model) ensureBench(s *screens.Bench) (Model, tea.Cmd) {
	x, d := &m.more, &m.data
	if x.bench == nil {
		return m, nil
	}
	var cmds []tea.Cmd
	if !d.BenchLoaded && !x.loading.hist {
		x.loading.hist = true
		cmds = append(cmds, loadBenchHistory(x.bench, ""))
	}
	if s.Tab() == screens.BenchDisks && d.BenchDrives == nil && !x.loading.drives {
		x.loading.drives = true
		cmds = append(cmds, loadBenchDrives(x.bench))
	}
	// the memory tip needs the number of modules and slots
	if (s.Tab() == screens.BenchOverview || s.Tab() == screens.BenchMemory) && x.details != nil && d.Hardware == nil && d.HardwareErr == "" && !x.loading.hw {
		x.loading.hw = true
		cmds = append(cmds, loadHardware(x.details))
	}
	return m, tea.Batch(cmds...)
}

// benchWantsLive: a stress test reads the temperature, and the tabs show
// the parts' names from one reading.
func (m Model) benchWantsLive() bool {
	if screens.StressRunning(m.data) {
		return true
	}
	_, ok := m.leaf().(*screens.Bench)
	return ok && m.data.Live == nil
}

func benchStatus(kind core.BenchKind, r core.BenchRun) components.Status {
	ok := components.StatusSuccess
	switch kind {
	case core.BenchFull:
		return components.Status{Text: fmt.Sprintf("Benchmark finished: %s points (%s).", grouped(r.Score), core.BenchTier(r.Score)), Kind: ok}
	case core.BenchNetwork:
		return components.Status{Text: fmt.Sprintf("Internet speed: %.1f Mbps down, %.1f Mbps up.", r.Network.Down, r.Network.Up), Kind: ok}
	case core.BenchStress:
		if r.Stress.HotStop > 0 {
			return components.Status{Text: "Stress test stopped for safety.", Kind: components.StatusWarning}
		}
		v, _ := screens.StressVerdict(*r.Stress)
		return components.Status{Text: "Stress test finished. " + v, Kind: ok}
	}
	return components.Status{Text: fmt.Sprintf("%s benchmark finished: %s points.", screens.KindName(kind), grouped(r.Score)), Kind: ok}
}

func grouped(n int) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// updateBench handles Benchmark Testing's messages; ok is false for others.
func (m Model) updateBench(msg tea.Msg) (Model, tea.Cmd, bool) {
	x, d := &m.more, &m.data
	switch msg := msg.(type) {
	case benchHistoryMsg:
		x.loading.hist = false
		d.BenchLoaded = true
		if msg.err != nil {
			m.log.Error("read benchmark history", "error", msg.err)
			return m, m.setStatus(components.Status{Text: "The benchmark history couldn't be read: " + core.Sentence(msg.err.Error()), Kind: components.StatusError}), true
		}
		d.BenchHistory = msg.runs
		if msg.note != "" {
			return m, m.setStatus(components.Status{Text: msg.note, Kind: components.StatusSuccess}), true
		}
		return m, nil, true
	case benchDrivesMsg:
		x.loading.drives = false
		d.BenchDrives = msg.drives
		if d.BenchDrives == nil {
			d.BenchDrives = []core.BenchDrive{}
		}
		return m, nil, true

	case screens.StartBenchMsg:
		if x.bench == nil {
			return m, nil, true
		}
		if d.BenchRun != nil {
			return m, m.setStatus(components.Status{Text: "Another test is running. Wait for it to finish or cancel it.", Kind: components.StatusWarning}), true
		}
		req := msg.Req
		if req.Kind == core.BenchStress {
			if x.sensors == nil {
				x.sensors = &sensorBox{}
			}
			if d.Live != nil {
				x.sensors.set(*d.Live)
			}
			req.Temp, req.Clock = x.sensors.Temp, x.sensors.Clock
		}
		ctx, cancel := context.WithCancel(context.Background())
		x.benchCancel = cancel
		d.BenchRun = &screens.BenchRunView{Req: req, Started: m.now()}
		d.BenchErr, d.BenchErrKind = "", ""
		ch := make(chan benchEvent, 1)
		svc := x.bench
		go func() {
			r, err := svc.Run(ctx, req, func(p core.BenchProgress) {
				select {
				case ch <- benchEvent{progress: &p}:
				default: // the screen is busy: this figure is skipped
				}
			})
			ch <- benchEvent{done: &r, err: err}
		}()
		m.log.Info("benchmark started", "test", req.Kind)
		next, live := m.ensureLive()
		return next, tea.Batch(waitBench(ch), live), true
	case benchEventMsg:
		run := d.BenchRun
		if run == nil {
			return m, nil, true
		}
		if p := msg.ev.progress; p != nil {
			run.Progress = *p
			if p.Rate > 0 {
				run.Rates = pushRate(run.Rates, p.Rate)
			}
			if p.Sample != nil {
				run.Series = append(run.Series, *p.Sample)
			}
			return m, waitBench(msg.ch), true
		}
		if x.benchCancel != nil {
			x.benchCancel()
			x.benchCancel = nil
		}
		kind := run.Req.Kind
		d.BenchRun = nil
		if err := msg.ev.err; err != nil {
			if errors.Is(err, context.Canceled) {
				text := "Test cancelled."
				if kind == core.BenchFull {
					text = "Benchmark cancelled. Nothing was saved."
				}
				return m, m.setStatus(components.Status{Text: text}), true
			}
			m.log.Error("benchmark", "test", kind, "error", err)
			d.BenchErr, d.BenchErrKind = core.Sentence(err.Error()), kind
			return m, m.setStatus(components.Status{Text: "The test stopped: " + d.BenchErr, Kind: components.StatusError}), true
		}
		r := *msg.ev.done
		d.BenchHistory = append([]core.BenchRun{r}, d.BenchHistory...)
		d.BenchLoaded = true
		m.log.Info("benchmark finished", "test", kind, "score", r.Score)
		return m, tea.Batch(m.setStatus(benchStatus(kind, r)), loadData(m.inv)), true
	case screens.CancelBenchMsg:
		if x.benchCancel != nil && d.BenchRun != nil {
			x.benchCancel()
			d.BenchRun.Cancelling = true
		}
		return m, nil, true

	case screens.DeleteBenchRunMsg:
		if x.bench == nil {
			return m, nil, true
		}
		svc, id := x.bench, msg.ID
		return m, run(10*time.Second, func(ctx context.Context) tea.Msg {
			if err := svc.Delete(ctx, id); err != nil {
				return screens.StatusMsg{Status: components.Status{Text: "The result couldn't be deleted: " + core.Sentence(err.Error()), Kind: components.StatusError}}
			}
			runs, err := svc.History(ctx)
			return benchHistoryMsg{runs: runs, err: err, note: "Result deleted."}
		}), true
	case screens.ClearBenchMsg:
		if x.bench == nil {
			return m, nil, true
		}
		svc := x.bench
		return m, run(10*time.Second, func(ctx context.Context) tea.Msg {
			n, err := svc.Clear(ctx)
			if err != nil {
				return screens.StatusMsg{Status: components.Status{Text: "The history couldn't be cleared: " + core.Sentence(err.Error()), Kind: components.StatusError}}
			}
			return benchHistoryMsg{runs: nil, note: fmt.Sprintf("History cleared: %s removed.", components.Plural(n, "result"))}
		}), true
	}
	return m, nil, false
}

// pushRate keeps the live figure's last 240 values.
func pushRate(v []float64, x float64) []float64 {
	v = append(v, x)
	if len(v) > 240 {
		v = v[len(v)-240:]
	}
	return v
}
