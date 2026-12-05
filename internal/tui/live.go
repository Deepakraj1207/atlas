package tui

import (
	"context"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/screens"
)

// Live Monitor's details: the hardware (memory modules, disks, network
// adapters, battery wear) and the Health tab's recent errors. Each is read
// once, when a tab first needs it, and again on s.

type (
	hardwareLoadedMsg struct {
		hw  core.Hardware
		err error
	}
	healthLoadedMsg struct {
		r   core.HealthReport
		err error
	}
)

func loadHardware(svc core.DetailsService) tea.Cmd {
	return run(2*time.Minute, func(ctx context.Context) tea.Msg {
		hw, err := svc.Hardware(ctx)
		return hardwareLoadedMsg{hw: hw, err: err}
	})
}

func loadHealth(svc core.DetailsService) tea.Cmd {
	return run(2*time.Minute, func(ctx context.Context) tea.Msg {
		r, err := svc.Health(ctx)
		return healthLoadedMsg{r: r, err: err}
	})
}

// ensureDetails reads what the open Live Monitor tab needs, once.
func (m Model) ensureDetails(s *screens.System) (Model, tea.Cmd) {
	x, d := &m.more, &m.data
	var cmds []tea.Cmd
	if s.NeedsDetails() && x.details != nil && d.Hardware == nil && d.HardwareErr == "" && !x.loading.hw {
		x.loading.hw = true
		cmds = append(cmds, loadHardware(x.details))
	}
	if s.NeedsHealth() {
		if x.details != nil && d.HealthReport == nil && d.HealthErr == "" && !x.loading.health {
			x.loading.health = true
			cmds = append(cmds, loadHealth(x.details))
		}
		if x.drv != nil && d.Drivers == nil && d.DriversErr == "" && !x.loading.drv {
			x.loading.drv = true
			cmds = append(cmds, loadDrivers(x.drv))
		}
	}
	return m, tea.Batch(cmds...)
}

// updateLive handles the details' messages; ok is false for others.
func (m Model) updateLive(msg tea.Msg) (Model, tea.Cmd, bool) {
	x, d := &m.more, &m.data
	switch msg := msg.(type) {
	case hardwareLoadedMsg:
		x.loading.hw = false
		if msg.err != nil {
			m.log.Error("read hardware details", "error", msg.err)
			d.HardwareErr = core.Sentence(msg.err.Error())
			return m, nil, true
		}
		hw := msg.hw
		d.Hardware, d.HardwareErr = &hw, ""
		return m, nil, true
	case healthLoadedMsg:
		x.loading.health = false
		if msg.err != nil {
			m.log.Error("read health", "error", msg.err)
			d.HealthErr = core.Sentence(msg.err.Error())
			return m, nil, true
		}
		r := msg.r
		d.HealthReport, d.HealthErr = &r, ""
		return m, nil, true
	case screens.ReadHardwareMsg:
		if x.loading.hw {
			return m, nil, true
		}
		d.Hardware, d.HardwareErr = nil, ""
		next, cmd := m.ensureLoaded()
		return next, cmd, true
	case screens.ReadHealthMsg:
		if x.loading.health || x.loading.drv {
			return m, nil, true
		}
		d.HealthReport, d.HealthErr = nil, ""
		d.Drivers, d.DriversErr = nil, ""
		next, cmd := m.ensureLoaded()
		return next, cmd, true
	}
	return m, nil, false
}
