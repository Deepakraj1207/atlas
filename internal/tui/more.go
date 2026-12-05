package tui

import (
	"context"
	"errors"
	"fmt"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/components"
	"github.com/deepakraj1207/atlas/internal/tui/screens"
)

// more holds the services and running work behind System's Drivers,
// Benchmark, Devices and Schedule tabs and the Security section. Their
// data is read the first time a tab is opened, not at start, because on
// Windows each read starts PowerShell.
type more struct {
	drv   core.DriverService
	bench core.BenchService
	devs  core.DeviceService
	sched core.ScheduleService
	sec   core.SecurityService
	opt   core.OptimizerService
	junk  core.JunkService
	reg   core.RegistryCleaner
	// details reads Live Monitor's hardware details and recent errors.
	details core.DetailsService

	loading struct{ sec, deb, auto, drv, dev, sched, hist, svc, perf, junk, reg, hw, health bool }

	// regCh carries the registry cleaner's progress.
	regCh chan tea.Msg

	// junkCh carries a measurement's or a cleanup's progress; cleanCancel
	// stops a running cleanup.
	junkCh      chan tea.Msg
	cleanCancel context.CancelFunc

	// optPending are the Overview's areas still being read; optRun is the
	// running or last "Optimize everything".
	optPending map[string]bool
	optRun     *optimizeRun
	// optQuiet: the analysis after an undo doesn't replace its message.
	optQuiet bool

	benchCancel  context.CancelFunc
	stressCancel context.CancelFunc
}

// stopAll stops a running benchmark or stress test (when quitting).
func (x *more) stopAll() {
	if x.benchCancel != nil {
		x.benchCancel()
	}
	if x.cleanCancel != nil {
		x.cleanCancel()
	}
	if x.stressCancel != nil {
		x.stressCancel()
	}
}

type (
	securityLoadedMsg struct {
		r   core.SecurityReport
		err error
	}
	debloatLoadedMsg struct {
		r   core.DebloatReport
		err error
	}
	autostartsLoadedMsg struct {
		r   core.AutostartReport
		err error
	}
	settingChangedMsg struct {
		summary, what string
		err           error
		// failed starts the error message ("Nothing was changed: " when
		// empty).
		failed string
	}
	driversLoadedMsg struct {
		r   core.DriverReport
		err error
	}
	driverUpdatesMsg struct {
		u   core.DriverUpdates
		err error
	}
	openedMsg struct {
		what string
		err  error
	}
	toneMsg         struct{ err error }
	benchHistoryMsg struct {
		runs []core.BenchRun
		err  error
	}
	benchEventMsg struct {
		ev benchEvent
		ch chan benchEvent
	}
	stressDoneMsg struct {
		took time.Duration
		err  error
	}
	devicesLoadedMsg struct {
		ds  []core.Device
		err error
	}
	scheduleLoadedMsg struct {
		r   core.ScheduleReport
		err error
	}
)

type benchEvent struct {
	progress *core.BenchProgress
	done     *core.BenchRun
	err      error
}

// run runs f in the background with a timeout.
func run(d time.Duration, f func(ctx context.Context) tea.Msg) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), d)
		defer cancel()
		return f(ctx)
	}
}

func loadSecurity(svc core.SecurityService) tea.Cmd {
	return run(2*time.Minute, func(ctx context.Context) tea.Msg {
		r, err := svc.Check(ctx)
		return securityLoadedMsg{r: r, err: err}
	})
}

func loadDebloat(svc core.SecurityService) tea.Cmd {
	return run(2*time.Minute, func(ctx context.Context) tea.Msg {
		r, err := svc.Debloat(ctx)
		return debloatLoadedMsg{r: r, err: err}
	})
}

func loadAutostarts(svc core.SecurityService) tea.Cmd {
	return run(4*time.Minute, func(ctx context.Context) tea.Msg {
		r, err := svc.Autostarts(ctx)
		return autostartsLoadedMsg{r: r, err: err}
	})
}

// startAutostarts starts an audit unless one is running.
func (m *Model) startAutostarts() tea.Cmd {
	x, d := &m.more, &m.data
	if x.sec == nil || x.loading.auto {
		return nil
	}
	x.loading.auto, d.CheckingAutostarts = true, true
	return loadAutostarts(x.sec)
}

func loadDrivers(svc core.DriverService) tea.Cmd {
	return run(2*time.Minute, func(ctx context.Context) tea.Msg {
		r, err := svc.Drivers(ctx)
		return driversLoadedMsg{r: r, err: err}
	})
}

func loadBenchHistory(svc core.BenchService) tea.Cmd {
	return run(10*time.Second, func(ctx context.Context) tea.Msg {
		runs, err := svc.History(ctx)
		return benchHistoryMsg{runs: runs, err: err}
	})
}

func loadDevices(svc core.DeviceService) tea.Cmd {
	return run(time.Minute, func(ctx context.Context) tea.Msg {
		ds, err := svc.Devices(ctx)
		return devicesLoadedMsg{ds: ds, err: err}
	})
}

func loadSchedule(svc core.ScheduleService) tea.Cmd {
	return run(time.Minute, func(ctx context.Context) tea.Msg {
		r, err := svc.List(ctx)
		return scheduleLoadedMsg{r: r, err: err}
	})
}

func waitBench(ch chan benchEvent) tea.Cmd {
	return func() tea.Msg { return benchEventMsg{ev: <-ch, ch: ch} }
}

// leaf is the screen on show: the open tab when the section is a module.
func (m Model) leaf() screens.Screen {
	scr := m.screens[m.nav.Current()]
	if mod, ok := scr.(*screens.Module); ok {
		return mod.Active()
	}
	return scr
}

// ensureLoaded reads a tab's data the first time it comes on screen.
func (m Model) ensureLoaded() (Model, tea.Cmd) {
	x, d := &m.more, &m.data
	switch s := m.leaf().(type) {
	case *screens.System:
		if s.NeedsDetails() || s.NeedsHealth() {
			return m.ensureDetails(s)
		}
		switch s.Tab() {
		case screens.SysDrivers:
			if x.drv != nil && d.Drivers == nil && d.DriversErr == "" && !x.loading.drv {
				x.loading.drv = true
				return m, loadDrivers(x.drv)
			}
		case screens.SysBench:
			if x.bench != nil && !d.BenchLoaded && !x.loading.hist {
				x.loading.hist = true
				return m, loadBenchHistory(x.bench)
			}
		case screens.SysDevices:
			if x.devs != nil && !d.DevicesLoaded && d.DevicesErr == "" && !x.loading.dev {
				x.loading.dev = true
				return m, loadDevices(x.devs)
			}
		case screens.SysSchedule:
			if x.sched != nil && d.Schedule == nil && d.ScheduleErr == "" && !x.loading.sched {
				x.loading.sched = true
				return m, loadSchedule(x.sched)
			}
		}
	case *screens.Optimizer:
		return m.ensureOptimizer(s)
	case *screens.Junk:
		return m.ensureJunk()
	case *screens.Registry:
		return m.ensureRegistry()
	case *screens.Security:
		if x.sec == nil {
			return m, nil
		}
		var cmds []tea.Cmd
		tab := s.Tab()
		if tab == screens.SecDebloat {
			if d.Debloat == nil && d.DebloatErr == "" && !x.loading.deb {
				x.loading.deb = true
				cmds = append(cmds, loadDebloat(x.sec))
			}
		} else if tab != screens.SecAutostarts && d.Security == nil && d.SecurityErr == "" && !x.loading.sec {
			x.loading.sec = true
			cmds = append(cmds, loadSecurity(x.sec))
		}
		if (tab == screens.SecOverview || tab == screens.SecAutostarts) && d.Autostarts == nil && d.AutostartsErr == "" {
			cmds = append(cmds, m.startAutostarts())
		}
		return m, tea.Batch(cmds...)
	}
	return m, nil
}

func statusFor(summary string, err error, failed string) components.Status {
	if err != nil {
		return components.Status{Text: failed + err.Error(), Kind: components.StatusError}
	}
	return components.Status{Text: summary, Kind: components.StatusSuccess}
}

// updateMore handles the messages of the tabs in this file; ok is false
// for every other message.
func (m Model) updateMore(msg tea.Msg) (Model, tea.Cmd, bool) {
	x, d := &m.more, &m.data
	switch msg := msg.(type) {
	// --- Security -------------------------------------------------------------
	case screens.RefreshSecurityMsg:
		if x.sec == nil || x.loading.sec {
			return m, nil, true
		}
		x.loading.sec = true
		return m, tea.Batch(loadSecurity(x.sec), m.setStatus(components.Status{Text: "Checking again…"})), true
	case securityLoadedMsg:
		x.loading.sec = false
		if msg.err != nil && !errors.Is(msg.err, context.Canceled) {
			m.log.Error("security check", "error", msg.err)
			d.SecurityErr = msg.err.Error()
			if len(msg.r.Checks) == 0 {
				return m, nil, true
			}
		}
		r := msg.r
		d.Security, d.SecurityErr = &r, ""
		return m, nil, true
	case screens.RefreshDebloatMsg:
		if x.sec == nil || x.loading.deb {
			return m, nil, true
		}
		x.loading.deb = true
		return m, tea.Batch(loadDebloat(x.sec), m.setStatus(components.Status{Text: "Looking again…"})), true
	case debloatLoadedMsg:
		x.loading.deb = false
		if msg.err != nil {
			m.log.Error("debloat list", "error", msg.err)
			d.DebloatErr = msg.err.Error()
			return m, nil, true
		}
		r := msg.r
		d.Debloat, d.DebloatErr = &r, ""
		return m, nil, true
	case screens.RefreshAutostartsMsg:
		if x.sec == nil || x.loading.auto {
			return m, nil, true
		}
		return m, tea.Batch(m.startAutostarts(), m.setStatus(components.Status{Text: "Checking what starts by itself…"})), true
	case autostartsLoadedMsg:
		x.loading.auto, d.CheckingAutostarts = false, false
		if msg.err != nil && !errors.Is(msg.err, context.Canceled) {
			m.log.Error("auto-starts", "error", msg.err)
			if len(msg.r.Items) == 0 {
				d.AutostartsErr = msg.err.Error()
				return m, nil, true
			}
		}
		r := msg.r
		d.Autostarts, d.AutostartsErr = &r, ""
		return m, nil, true
	case screens.SetAutostartMsg:
		if x.sec == nil {
			return m, nil, true
		}
		svc := x.sec
		return m, run(time.Minute, func(ctx context.Context) tea.Msg {
			s, err := svc.SetAutostart(ctx, msg.Item, msg.On)
			return settingChangedMsg{summary: s, what: "autostart", err: err}
		}), true
	case screens.SetTweaksMsg:
		if x.sec == nil {
			return m, nil, true
		}
		svc, ts := x.sec, msg.Tweaks
		return m, tea.Batch(m.setStatus(components.Status{Text: fmt.Sprintf("Turning off %d settings…", len(ts))}), run(2*time.Minute, func(ctx context.Context) tea.Msg {
			done := 0
			for _, t := range ts {
				if _, err := svc.SetTweak(ctx, t, true); err != nil {
					failed := "Nothing was changed: "
					if done > 0 {
						failed = fmt.Sprintf("Turned off %d of %d, then stopped: ", done, len(ts))
					}
					return settingChangedMsg{what: "tweak", err: fmt.Errorf("%s: %w", t.Title, err), failed: failed}
				}
				done++
			}
			return settingChangedMsg{what: "tweak", summary: fmt.Sprintf("Turned off %d settings. Turn any of them back on in Privacy & Security › Tracking.", done)}
		})), true
	case screens.SetTweakMsg:
		if x.sec == nil {
			return m, nil, true
		}
		svc := x.sec
		return m, run(time.Minute, func(ctx context.Context) tea.Msg {
			s, err := svc.SetTweak(ctx, msg.Tweak, msg.Apply)
			return settingChangedMsg{summary: s, what: "tweak", err: err}
		}), true
	case screens.RemoveAppMsg:
		if x.sec == nil {
			return m, nil, true
		}
		svc := x.sec
		return m, tea.Batch(m.setStatus(components.Status{Text: "Removing " + msg.App.Name + "…"}), run(5*time.Minute, func(ctx context.Context) tea.Msg {
			s, err := svc.RemoveApp(ctx, msg.App)
			return settingChangedMsg{summary: s, what: "app", err: err}
		})), true
	case settingChangedMsg:
		failed := msg.failed
		if failed == "" {
			failed = "Nothing was changed: "
		}
		cmds := []tea.Cmd{m.setStatus(statusFor(msg.summary, msg.err, failed)), loadData(m.inv)}
		if msg.what == "perf" {
			if x.opt != nil && !x.loading.perf {
				x.loading.perf = true
				cmds = append(cmds, loadPerf(x.opt))
			}
		} else if msg.what == "autostart" {
			if c := m.startAutostarts(); c != nil {
				cmds = append(cmds, c)
			}
		} else if msg.what == "schedule" {
			if x.sched != nil && !x.loading.sched {
				x.loading.sched = true
				cmds = append(cmds, loadSchedule(x.sched))
			}
		} else if x.sec != nil {
			if d.Security != nil && !x.loading.sec {
				x.loading.sec = true
				cmds = append(cmds, loadSecurity(x.sec))
			}
			if d.Debloat != nil && !x.loading.deb {
				x.loading.deb = true
				cmds = append(cmds, loadDebloat(x.sec))
			}
		}
		return m, tea.Batch(cmds...), true

	// --- Drivers --------------------------------------------------------------
	case screens.RefreshDriversMsg:
		if x.drv == nil || x.loading.drv {
			return m, nil, true
		}
		x.loading.drv = true
		return m, loadDrivers(x.drv), true
	case driversLoadedMsg:
		x.loading.drv = false
		if msg.err != nil {
			m.log.Error("read drivers", "error", msg.err)
			d.DriversErr = msg.err.Error()
			return m, nil, true
		}
		r := msg.r
		d.Drivers, d.DriversErr = &r, ""
		return m, nil, true
	case screens.CheckDriverUpdatesMsg:
		if x.drv == nil || d.CheckingDrivers {
			return m, nil, true
		}
		d.CheckingDrivers, d.DriverUpdatesErr = true, ""
		svc := x.drv
		m.log.Info("driver update check")
		return m, run(5*time.Minute, func(ctx context.Context) tea.Msg {
			u, err := svc.CheckUpdates(ctx)
			return driverUpdatesMsg{u: u, err: err}
		}), true
	case driverUpdatesMsg:
		d.CheckingDrivers = false
		if msg.err != nil {
			m.log.Error("driver update check", "error", msg.err)
			d.DriverUpdatesErr = msg.err.Error()
			return m, nil, true
		}
		u := msg.u
		d.DriverUpdates = &u
		return m, nil, true
	case screens.OpenDriverInstallerMsg:
		if x.drv == nil {
			return m, nil, true
		}
		svc := x.drv
		return m, func() tea.Msg { return openedMsg{what: "the driver installer", err: svc.OpenInstaller()} }, true
	case screens.OpenDeviceManagerMsg:
		if x.drv == nil {
			return m, nil, true
		}
		svc := x.drv
		return m, func() tea.Msg { return openedMsg{what: "Device Manager", err: svc.OpenDeviceManager()} }, true
	case screens.OpenCameraMsg:
		if x.devs == nil {
			return m, nil, true
		}
		svc := x.devs
		return m, func() tea.Msg { return openedMsg{what: "the camera app", err: svc.OpenCamera()} }, true
	case openedMsg:
		if msg.err != nil {
			return m, m.setStatus(components.Status{Text: "Couldn't open " + msg.what + ": " + msg.err.Error(), Kind: components.StatusError}), true
		}
		return m, m.setStatus(components.Status{Text: "Opened " + msg.what + "."}), true

	// --- Benchmark ------------------------------------------------------------
	case benchHistoryMsg:
		x.loading.hist = false
		d.BenchLoaded = true
		if msg.err != nil {
			d.BenchErr = msg.err.Error()
		}
		d.BenchHistory = msg.runs
		return m, nil, true
	case screens.StartBenchMsg:
		if x.bench == nil || d.BenchRun != nil || d.Stress != nil {
			return m, nil, true
		}
		ctx, cancel := context.WithCancel(context.Background())
		x.benchCancel = cancel
		d.BenchRun, d.BenchErr = &screens.BenchRunView{Started: m.now()}, ""
		ch := make(chan benchEvent, 1)
		svc := x.bench
		go func() {
			r, err := svc.Run(ctx, func(p core.BenchProgress) {
				select {
				case ch <- benchEvent{progress: &p}:
				default:
				}
			})
			ch <- benchEvent{done: &r, err: err}
		}()
		m.log.Info("benchmark started")
		return m, waitBench(ch), true
	case benchEventMsg:
		if d.BenchRun == nil {
			return m, nil, true
		}
		if p := msg.ev.progress; p != nil {
			d.BenchRun.Progress = *p
			return m, waitBench(msg.ch), true
		}
		if x.benchCancel != nil {
			x.benchCancel()
			x.benchCancel = nil
		}
		d.BenchRun = nil
		if msg.ev.err != nil {
			if errors.Is(msg.ev.err, context.Canceled) {
				return m, m.setStatus(components.Status{Text: "Benchmark stopped. Nothing was kept."}), true
			}
			d.BenchErr = msg.ev.err.Error()
			return m, nil, true
		}
		d.BenchHistory = append([]core.BenchRun{*msg.ev.done}, d.BenchHistory...)
		d.BenchLoaded = true
		return m, tea.Batch(m.setStatus(components.Status{Text: fmt.Sprintf("Benchmark finished: overall score %d.", msg.ev.done.Score), Kind: components.StatusSuccess}), loadData(m.inv)), true
	case screens.CancelBenchMsg:
		if x.benchCancel != nil && d.BenchRun != nil {
			x.benchCancel()
			d.BenchRun.Cancelling = true
		}
		return m, nil, true
	case screens.StartStressMsg:
		if x.bench == nil || d.BenchRun != nil || d.Stress != nil {
			return m, nil, true
		}
		ctx, cancel := context.WithCancel(context.Background())
		x.stressCancel = cancel
		start := m.now()
		d.Stress = &screens.StressView{Started: start, Duration: msg.Duration}
		svc, dur := x.bench, msg.Duration
		m.log.Info("stress test started", "duration", dur)
		return m, func() tea.Msg {
			t0 := time.Now()
			err := svc.Stress(ctx, dur)
			return stressDoneMsg{took: time.Since(t0), err: err}
		}, true
	case screens.StopStressMsg:
		if x.stressCancel != nil && d.Stress != nil {
			x.stressCancel()
			d.Stress.Stopping = true
		}
		return m, nil, true
	case stressDoneMsg:
		if x.stressCancel != nil {
			x.stressCancel()
			x.stressCancel = nil
		}
		d.Stress = nil
		m.log.Info("stress test finished", "took", msg.took)
		return m, tea.Batch(m.setStatus(statusFor("Stress test finished after "+spanWords(msg.took)+".", msg.err, "The stress test stopped: ")), loadData(m.inv)), true

	// --- Devices --------------------------------------------------------------
	case screens.RefreshDevicesMsg:
		if x.devs == nil || x.loading.dev {
			return m, nil, true
		}
		x.loading.dev = true
		return m, loadDevices(x.devs), true
	case devicesLoadedMsg:
		x.loading.dev = false
		d.DevicesLoaded = true
		d.DevicesErr = ""
		if msg.err != nil {
			m.log.Error("list devices", "error", msg.err)
			d.DevicesErr = msg.err.Error()
		}
		d.Devices = msg.ds
		return m, nil, true
	case screens.PlayToneMsg:
		if x.devs == nil {
			return m, nil, true
		}
		svc, ch := x.devs, msg.Channel
		where := map[string]string{"left": "the left speaker", "right": "the right speaker", "both": "both speakers"}[ch]
		return m, tea.Batch(m.setStatus(components.Status{Text: "Playing a tone on " + where + "…"}), run(30*time.Second, func(ctx context.Context) tea.Msg {
			return toneMsg{err: svc.PlayTone(ctx, ch)}
		})), true

	case toneMsg:
		if msg.err != nil {
			return m, m.setStatus(components.Status{Text: "Couldn't play the tone: " + msg.err.Error(), Kind: components.StatusError}), true
		}
		return m, m.setStatus(components.Status{Text: "Played the tone. Heard nothing? Check the volume and which output is chosen."}), true

	// --- Schedule -------------------------------------------------------------
	case screens.RefreshScheduleMsg:
		if x.sched == nil || x.loading.sched {
			return m, nil, true
		}
		x.loading.sched = true
		return m, loadSchedule(x.sched), true
	case scheduleLoadedMsg:
		x.loading.sched = false
		if msg.err != nil {
			m.log.Error("read schedule", "error", msg.err)
			d.ScheduleErr = msg.err.Error()
			if len(msg.r.Tasks) == 0 {
				return m, nil, true
			}
		}
		r := msg.r
		d.Schedule = &r
		if msg.err == nil {
			d.ScheduleErr = ""
		}
		return m, nil, true
	case screens.SetScheduleMsg:
		if x.sched == nil {
			return m, nil, true
		}
		svc := x.sched
		return m, run(time.Minute, func(ctx context.Context) tea.Msg {
			s, err := svc.Set(ctx, msg.Job, msg.Every)
			return settingChangedMsg{summary: s, what: "schedule", err: err}
		}), true
	}
	return m, nil, false
}

// spanWords is "3 minutes" or "45 seconds".
func spanWords(d time.Duration) string {
	if d >= time.Minute {
		return components.Plural(int(d.Round(time.Minute)/time.Minute), "minute")
	}
	return components.Plural(int(d.Round(time.Second)/time.Second), "second")
}
