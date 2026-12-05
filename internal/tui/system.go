package tui

import (
	"context"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/components"
	"github.com/deepakraj1207/atlas/internal/tui/screens"
)

// liveEvery is how often the monitor reads the computer while it is open;
// 0 reads once (tests).
var liveEvery = time.Second

// cpuHistoryLen is how many processor readings the sparkline keeps.
const cpuHistoryLen = 120

type (
	liveSampledMsg struct {
		snap core.SystemSnapshot
		err  error
	}
	liveTickMsg     struct{}
	processEndedMsg struct {
		summary string
		err     error
	}
	storagePlacesMsg struct{ places []core.StoragePlace }
	storageEventMsg  struct {
		ev storageEvent
		ch chan storageEvent
	}
	startupLoadedMsg struct {
		r   core.StartupReport
		err error
	}
	startupChangedMsg struct {
		summary string
		err     error
	}
	revealedMsg struct{ err error }
)

type storageEvent struct {
	progress *core.StorageProgress
	done     *core.StorageScan
	err      error
}

func sampleLive(svc core.MonitorService) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		s, err := svc.Sample(ctx)
		return liveSampledMsg{snap: s, err: err}
	}
}

func loadPlaces(svc core.StorageService) tea.Cmd {
	if svc == nil {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return storagePlacesMsg{places: svc.Places(ctx)}
	}
}

func loadStartup(svc core.StartupService) tea.Cmd {
	if svc == nil {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		r, err := svc.ListStartup(ctx)
		return startupLoadedMsg{r: r, err: err}
	}
}

func waitStorage(ch chan storageEvent) tea.Cmd {
	return func() tea.Msg { return storageEventMsg{ev: <-ch, ch: ch} }
}

// monitorOpen reports whether the live monitor is on screen.
func (m Model) monitorOpen() bool {
	if m.mon == nil {
		return false
	}
	if m.benchWantsLive() {
		return true
	}
	s, ok := m.leaf().(*screens.System)
	return ok && s.MonitorOpen()
}

// ensureLive starts reading when the monitor comes on screen.
func (m Model) ensureLive() (Model, tea.Cmd) {
	if m.liveOn || !m.monitorOpen() {
		return m, nil
	}
	m.liveOn = true
	return m, sampleLive(m.mon)
}

// updateSystem handles the System section's messages; ok is false for others.
func (m Model) updateSystem(msg tea.Msg) (Model, tea.Cmd, bool) {
	switch msg := msg.(type) {
	case liveSampledMsg:
		if msg.err != nil {
			m.log.Error("read live state", "error", msg.err)
		} else {
			s := msg.snap
			m.data.Live = &s
			if m.more.sensors != nil {
				m.more.sensors.set(s)
			}
			if s.Warm {
				m.data.CPUHistory = push(m.data.CPUHistory, s.CPU.Percent)
				m.recordLive(s)
			}
		}
		if liveEvery <= 0 {
			return m, nil, true // tests: one reading, then wait for liveTickMsg
		}
		every := liveEvery
		if msg.err == nil && !msg.snap.Warm {
			every = 300 * time.Millisecond // the first figures need a second reading
		}
		return m, tea.Tick(every, func(time.Time) tea.Msg { return liveTickMsg{} }), true
	case liveTickMsg:
		if !m.monitorOpen() {
			m.liveOn = false
			return m, nil, true
		}
		return m, sampleLive(m.mon), true

	case screens.EndProcessMsg:
		if m.mon == nil {
			return m, nil, true
		}
		svc, p := m.mon, msg.Proc
		return m, func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			s, err := svc.EndProcess(ctx, p)
			return processEndedMsg{summary: s, err: err}
		}, true
	case processEndedMsg:
		st := components.Status{Text: msg.summary, Kind: components.StatusSuccess}
		if msg.err != nil {
			st = components.Status{Text: "Nothing was ended: " + msg.err.Error(), Kind: components.StatusError}
		}
		return m, m.setStatus(st), true

	case storagePlacesMsg:
		m.data.StoragePlaces = msg.places
		return m, nil, true
	case screens.StartStorageScanMsg:
		if m.stor == nil || m.data.StorageRun != nil {
			return m, nil, true
		}
		ctx, cancel := context.WithCancel(context.Background())
		m.storageCancel = cancel
		m.data.StorageErr = ""
		m.data.StorageRun = &screens.StorageRun{Root: msg.Path, Started: m.now(), Progress: core.StorageProgress{Current: msg.Path}}
		ch := make(chan storageEvent, 1)
		svc, root := m.stor, msg.Path
		go func() {
			res, err := svc.Scan(ctx, root, func(p core.StorageProgress) {
				select {
				case ch <- storageEvent{progress: &p}:
				default: // the screen is still showing the last one
				}
			})
			ch <- storageEvent{done: res, err: err}
		}()
		m.log.Info("storage scan", "root", root)
		return m, waitStorage(ch), true
	case storageEventMsg:
		if m.data.StorageRun == nil {
			return m, nil, true
		}
		if p := msg.ev.progress; p != nil {
			m.data.StorageRun.Progress = *p
			return m, waitStorage(msg.ch), true
		}
		if m.storageCancel != nil {
			m.storageCancel()
			m.storageCancel = nil
		}
		m.data.StorageRun = nil
		if msg.ev.err != nil {
			m.data.StorageErr = msg.ev.err.Error()
			m.log.Error("storage scan", "error", msg.ev.err)
			return m, nil, true
		}
		m.data.StorageScan = msg.ev.done
		return m, nil, true
	case screens.CancelStorageScanMsg:
		if m.storageCancel != nil && m.data.StorageRun != nil {
			m.storageCancel()
			m.data.StorageRun.Cancelling = true
		}
		return m, nil, true
	case screens.ClearStorageScanMsg:
		m.data.StorageScan = nil
		m.data.StorageErr = ""
		return m, loadPlaces(m.stor), true
	case screens.RevealPathMsg:
		if m.stor == nil {
			return m, nil, true
		}
		svc, path := m.stor, msg.Path
		return m, func() tea.Msg { return revealedMsg{err: svc.Reveal(path)} }, true
	case revealedMsg:
		if msg.err != nil {
			return m, m.setStatus(components.Status{Text: "Couldn't open the file manager: " + msg.err.Error(), Kind: components.StatusError}), true
		}
		return m, nil, true

	case screens.RefreshStartupMsg:
		return m, loadStartup(m.start), true
	case startupLoadedMsg:
		if msg.err != nil {
			m.log.Error("read startup programs", "error", msg.err)
			m.data.StartupErr = msg.err.Error()
			return m, nil, true
		}
		m.data.StartupErr = ""
		m.data.Startup = &msg.r
		return m, nil, true
	case screens.ChangeStartupMsg:
		if m.start == nil {
			return m, nil, true
		}
		svc := m.start
		return m, func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			s, err := svc.SetStartupEnabled(ctx, msg.Item, msg.On)
			return startupChangedMsg{summary: s, err: err}
		}, true
	case startupChangedMsg:
		st := components.Status{Text: msg.summary, Kind: components.StatusSuccess}
		if msg.err != nil {
			st = components.Status{Text: "Nothing was changed: " + msg.err.Error(), Kind: components.StatusError}
		}
		return m, tea.Batch(m.setStatus(st), loadStartup(m.start), loadData(m.inv)), true
	}
	return m, nil, false
}

// push adds a reading, keeping the last cpuHistoryLen.
func push(h []float64, v float64) []float64 {
	h = append(h, v)
	if n := len(h); n > cpuHistoryLen {
		h = append([]float64(nil), h[n-cpuHistoryLen:]...)
	}
	return h
}

// recordLive keeps the readings the Live Monitor's charts draw, and the
// hottest temperatures of the session.
func (m *Model) recordLive(s core.SystemSnapshot) {
	h := &m.data.Hist
	if s.Mem.Total > 0 {
		h.Mem = push(h.Mem, float64(s.Mem.Used)/float64(s.Mem.Total)*100)
	}
	h.Rx, h.Tx = push(h.Rx, s.Net.RxRate), push(h.Tx, s.Net.TxRate)
	if s.DiskIO.Known {
		h.Read, h.Write = push(h.Read, s.DiskIO.ReadRate), push(h.Write, s.DiskIO.WriteRate)
	}
	busiest, known := 0.0, false
	for _, g := range s.GPUs {
		if g.BusyKnown {
			busiest, known = max(busiest, g.Busy), true
		}
		if g.Celsius > m.data.Peak.GPU {
			m.data.Peak.GPU, m.data.Peak.GPUAt = g.Celsius, s.At
		}
	}
	if known {
		h.GPU = push(h.GPU, busiest)
	}
	if b := s.Battery; b != nil {
		h.Battery = push(h.Battery, float64(b.Percent))
	}
	if c, ok := screens.CPUTemp(s.Temps); ok && c > m.data.Peak.CPU {
		m.data.Peak.CPU, m.data.Peak.CPUAt = c, s.At
	}
}
