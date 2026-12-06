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

// Driver Updater: one search, one installation and one other job (backup,
// reinstall, cleanup, removing devices) at a time, in the background.

type (
	driverSearchMsg struct {
		ev driverSearchEvent
		ch chan driverSearchEvent
	}
	driverInstallMsg struct {
		ev driverInstallEvent
		ch chan driverInstallEvent
	}
	driverJobMsg struct {
		ev driverJobEvent
		ch chan driverJobEvent
	}
	driverProblemsMsg struct {
		p   core.DriverProblems
		err error
	}
	driverHistoryMsg struct {
		h   []core.DriverHistoryEntry
		err error
	}
	driverStoreMsg    struct{ st core.DriverStore }
	driverVersionsMsg struct {
		instance string
		vs       []core.DriverVersion
		err      error
	}
	driverRestartMsg struct {
		cancel bool
		err    error
	}
	driverTickMsg struct{}
)

type driverSearchEvent struct {
	progress *core.DriverSearchProgress
	done     *core.DriverSearch
	err      error
}

type driverInstallEvent struct {
	step *core.DriverStep
	done *core.DriverInstallResult
	err  error
}

type driverJobEvent struct {
	progress *core.DriverProgress
	done     *core.DriverResult
	err      error
}

func driverModule() *screens.Module {
	var tabs []screens.ModuleTab
	for i, name := range screens.DriverTabNames() {
		tabs = append(tabs, screens.ModuleTab{Name: name, Screen: screens.NewDrivers(i)})
	}
	return screens.NewModule("Driver Updater", tabs...)
}

func waitDriverSearch(ch chan driverSearchEvent) tea.Cmd {
	return func() tea.Msg { return driverSearchMsg{ev: <-ch, ch: ch} }
}

func waitDriverInstall(ch chan driverInstallEvent) tea.Cmd {
	return func() tea.Msg { return driverInstallMsg{ev: <-ch, ch: ch} }
}

func waitDriverJob(ch chan driverJobEvent) tea.Cmd {
	return func() tea.Msg { return driverJobMsg{ev: <-ch, ch: ch} }
}

// driverTickEvery redraws the clocks while something runs (0: never).
var driverTickEvery = time.Second

func driverTick() tea.Cmd {
	if driverTickEvery <= 0 {
		return nil
	}
	return tea.Tick(driverTickEvery, func(time.Time) tea.Msg { return driverTickMsg{} })
}

func (m Model) driverBusy() bool {
	d := &m.data
	return d.DriverSearchRun != nil || (d.DriverInstall != nil && !d.DriverInstall.Done) || d.DriverJob != nil
}

// ensureDrivers reads what a Driver Updater tab needs, the first time.
func (m Model) ensureDrivers(s *screens.Drivers) (Model, tea.Cmd) {
	x, d := &m.more, &m.data
	svc := x.drv
	if svc == nil {
		return m, nil
	}
	if d.DriverSearch == nil {
		last := svc.LastSearch()
		d.DriverSearch = &last
	}
	var cmds []tea.Cmd
	needInventory := s.Tab() == screens.DrvAll || s.Tab() == screens.DrvBackup
	if needInventory && d.Drivers == nil && d.DriversErr == "" && !x.loading.drv {
		x.loading.drv = true
		cmds = append(cmds, loadDrivers(svc))
	}
	switch s.Tab() {
	case screens.DrvProblems:
		if d.DriverProblems == nil && d.DriverProblemsErr == "" && !x.drvLoad.prob {
			x.drvLoad.prob = true
			cmds = append(cmds, loadDriverProblems(svc))
		}
	case screens.DrvHistory:
		if !d.DriverHistoryRead && !x.drvLoad.hist {
			x.drvLoad.hist = true
			cmds = append(cmds, run(2*time.Minute, func(ctx context.Context) tea.Msg {
				h, err := svc.History(ctx)
				return driverHistoryMsg{h: h, err: err}
			}))
		}
	case screens.DrvBackup:
		if d.DriverBackupDir == "" {
			d.DriverBackupDir = svc.DefaultBackupDir()
			d.DriverBackups = svc.Backups()
		}
		if d.DriverStore == nil && !x.drvLoad.store && d.DriverCaps.Backup {
			x.drvLoad.store = true
			cmds = append(cmds, loadDriverStore(svc, false))
		}
	}
	return m, tea.Batch(cmds...)
}

func loadDriverProblems(svc core.DriverService) tea.Cmd {
	return run(2*time.Minute, func(ctx context.Context) tea.Msg {
		p, err := svc.Problems(ctx)
		return driverProblemsMsg{p: p, err: err}
	})
}

func loadDriverStore(svc core.DriverService, fresh bool) tea.Cmd {
	return run(2*time.Minute, func(ctx context.Context) tea.Msg { return driverStoreMsg{st: svc.Store(ctx, fresh)} })
}

func (m *Model) driverStatus(text string, kind components.StatusKind) tea.Cmd {
	return m.setStatus(components.Status{Text: text, Kind: kind})
}

func driverErr(err error) string {
	if errors.Is(err, core.ErrNeedsAdmin) {
		return "Run ATLAS as administrator to do this. ATLAS never asks for it by itself."
	}
	return core.Sentence(err.Error())
}

// startDriverJob runs a backup, a reinstall, a cleanup or the removal of
// devices; the screen shows its progress.
func (m Model) startDriverJob(kind, key, label string, f func(ctx context.Context, progress func(core.DriverProgress)) (core.DriverResult, error)) (Model, tea.Cmd, bool) {
	d := &m.data
	if d.DriverJob != nil {
		return m, m.driverStatus("Wait for "+d.DriverJob.Label+" to finish.", components.StatusWarning), true
	}
	d.DriverJob = &screens.DriverJob{Kind: kind, Key: key, Label: label, Started: m.now()}
	ch := make(chan driverJobEvent, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()
		res, err := f(ctx, func(p core.DriverProgress) {
			select {
			case ch <- driverJobEvent{progress: &p}:
			default:
			}
		})
		ch <- driverJobEvent{done: &res, err: err}
	}()
	return m, tea.Batch(waitDriverJob(ch), driverTick()), true
}

// updateDrivers handles the Driver Updater's messages; ok is false for
// others.
func (m Model) updateDrivers(msg tea.Msg) (Model, tea.Cmd, bool) {
	x, d := &m.more, &m.data
	svc := x.drv
	switch msg := msg.(type) {
	case driverTickMsg:
		if m.driverBusy() {
			return m, driverTick(), true
		}
		return m, nil, true

	// --- Updates ------------------------------------------------------------
	case screens.SearchDriversMsg:
		if svc == nil || d.DriverSearchRun != nil || (d.DriverInstall != nil && !d.DriverInstall.Done) {
			return m, nil, true
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		x.drvSearchCancel = cancel
		d.DriverSearchErr = ""
		d.DriverInstall = nil
		d.DriverSearchRun = &screens.DriverSearchRun{Started: m.now()}
		ch := make(chan driverSearchEvent, 1)
		go func() {
			res, err := svc.Search(ctx, func(p core.DriverSearchProgress) {
				select {
				case ch <- driverSearchEvent{progress: &p}:
				default:
				}
			})
			ch <- driverSearchEvent{done: &res, err: err}
		}()
		m.log.Info("driver search")
		return m, tea.Batch(waitDriverSearch(ch), driverTick()), true
	case screens.CancelDriverSearchMsg:
		if x.drvSearchCancel != nil && d.DriverSearchRun != nil {
			x.drvSearchCancel()
			d.DriverSearchRun.Cancelling = true
		}
		return m, nil, true
	case driverSearchMsg:
		if d.DriverSearchRun == nil {
			return m, nil, true
		}
		if p := msg.ev.progress; p != nil {
			d.DriverSearchRun.Progress = *p
			return m, waitDriverSearch(msg.ch), true
		}
		cancelled := d.DriverSearchRun.Cancelling
		d.DriverSearchRun = nil
		if x.drvSearchCancel != nil {
			x.drvSearchCancel()
			x.drvSearchCancel = nil
		}
		if err := msg.ev.err; err != nil {
			if cancelled || errors.Is(err, context.Canceled) {
				return m, m.driverStatus("Search cancelled.", components.StatusInfo), true
			}
			m.log.Error("driver search", "error", err)
			d.DriverSearchErr = err.Error()
			return m, nil, true
		}
		d.DriverSearch = msg.ev.done
		n := len(msg.ev.done.Updates)
		text := "Your drivers are up to date."
		if n > 0 {
			text = fmt.Sprintf("Found %s.", components.Plural(n, "new driver"))
		}
		return m, m.driverStatus(text, components.StatusSuccess), true

	case screens.InstallDriversMsg:
		if svc == nil || d.DriverSearchRun != nil || (d.DriverInstall != nil && !d.DriverInstall.Done) || len(msg.Offers) == 0 {
			return m, nil, true
		}
		var ids []string
		for _, o := range msg.Offers {
			ids = append(ids, o.ID)
		}
		d.DriverInstall = &screens.DriverInstallRun{Started: m.now(), Offers: msg.Offers, Steps: map[string]core.DriverStep{}}
		ch := make(chan driverInstallEvent, 64)
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Minute)
			defer cancel()
			res, err := svc.Install(ctx, ids, func(st core.DriverStep) { ch <- driverInstallEvent{step: &st} })
			ch <- driverInstallEvent{done: &res, err: err}
		}()
		m.log.Info("driver install", "count", len(ids))
		return m, tea.Batch(waitDriverInstall(ch), driverTick()), true
	case driverInstallMsg:
		run := d.DriverInstall
		if run == nil {
			return m, nil, true
		}
		if st := msg.ev.step; st != nil {
			id := st.ID
			if st.Phase == "search" || st.Phase == "none" {
				id = "search"
			}
			if id != "" {
				run.Steps[id] = *st
			}
			return m, waitDriverInstall(msg.ch), true
		}
		run.Done = true
		if err := msg.ev.err; err != nil {
			run.Err = driverErr(err)
			m.log.Error("driver install", "error", err)
		}
		run.Result = msg.ev.done
		// The search no longer offers what was installed; the inventory
		// and the history change.
		last := svc.LastSearch()
		d.DriverSearch = &last
		d.Drivers, d.DriversErr, d.DriverHistoryRead, d.DriverVersions = nil, "", false, nil
		ok := 0
		if run.Result != nil {
			for _, r := range run.Result.Results {
				if r.OK {
					ok++
				}
			}
		}
		if run.Err != "" {
			return m, m.driverStatus(run.Err, components.StatusError), true
		}
		kind := components.StatusSuccess
		if ok == 0 {
			kind = components.StatusWarning
		}
		return m, m.driverStatus(fmt.Sprintf("%s installed.", components.Plural(ok, "driver")), kind), true
	case screens.CloseDriverInstallMsg:
		if d.DriverInstall != nil && d.DriverInstall.Done {
			d.DriverInstall = nil
		}
		return m, nil, true
	case screens.RestartForDriversMsg:
		if svc == nil {
			return m, nil, true
		}
		return m, func() tea.Msg { return driverRestartMsg{err: svc.Restart(60)} }, true
	case screens.CancelRestartMsg:
		if svc == nil {
			return m, nil, true
		}
		return m, func() tea.Msg { return driverRestartMsg{cancel: true, err: svc.CancelRestart()} }, true
	case driverRestartMsg:
		if msg.err != nil {
			return m, m.driverStatus("Couldn't do it: "+core.Sentence(msg.err.Error()), components.StatusError), true
		}
		d.DriverRestart = !msg.cancel
		if msg.cancel {
			return m, m.driverStatus("Restart cancelled.", components.StatusSuccess), true
		}
		return m, m.driverStatus("The PC restarts in 1 minute. Save your work. b cancels it.", components.StatusWarning), true

	// --- All drivers ---------------------------------------------------------
	case screens.LoadDriverVersionsMsg:
		if svc == nil || x.drvLoad.ver[msg.Instance] {
			return m, nil, true
		}
		if x.drvLoad.ver == nil {
			x.drvLoad.ver = map[string]bool{}
		}
		x.drvLoad.ver[msg.Instance] = true
		inst := msg.Instance
		return m, run(time.Minute, func(ctx context.Context) tea.Msg {
			vs, err := svc.Versions(ctx, inst)
			return driverVersionsMsg{instance: inst, vs: vs, err: err}
		}), true
	case driverVersionsMsg:
		delete(x.drvLoad.ver, msg.instance)
		if d.DriverVersions == nil {
			d.DriverVersions = map[string][]core.DriverVersion{}
		}
		if msg.err != nil {
			m.log.Error("driver versions", "error", msg.err)
		}
		d.DriverVersions[msg.instance] = msg.vs
		return m, nil, true
	case screens.SetDeviceEnabledMsg:
		if svc == nil {
			return m, nil, true
		}
		label := "Disabling"
		if msg.Enable {
			label = "Enabling"
		}
		return m.startDriverJob("device", msg.Instance, label, func(ctx context.Context, _ func(core.DriverProgress)) (core.DriverResult, error) {
			return svc.SetEnabled(ctx, msg.Instance, msg.Name, msg.Enable)
		})
	case screens.RemoveDevicesMsg:
		if svc == nil {
			return m, nil, true
		}
		devs := msg.Devices
		return m.startDriverJob("device", "ghosts", "Removing", func(ctx context.Context, progress func(core.DriverProgress)) (core.DriverResult, error) {
			var failed []string
			for i, g := range devs {
				progress(core.DriverProgress{N: i + 1, Total: len(devs), Text: g.Name})
				r, err := svc.RemoveDevice(ctx, g.ID, g.Name)
				if err != nil {
					if errors.Is(err, core.ErrNeedsAdmin) || ctx.Err() != nil {
						return core.DriverResult{}, err
					}
					failed = append(failed, g.Name)
					continue
				}
				if !r.OK {
					failed = append(failed, g.Name)
				}
			}
			return core.DriverResult{OK: len(failed) < len(devs), Count: len(devs) - len(failed), Failed: failed}, nil
		})
	case screens.RollbackDriverMsg:
		if svc == nil {
			return m, nil, true
		}
		dr, inf := msg.Driver, msg.Inf
		return m.startDriverJob("rollback", dr.Instance, "Going back", func(ctx context.Context, progress func(core.DriverProgress)) (core.DriverResult, error) {
			return svc.Rollback(ctx, dr, inf, func(s string) { progress(core.DriverProgress{Text: s}) })
		})
	case screens.OpenDeviceManagerMsg:
		if svc == nil {
			return m, nil, true
		}
		return m, func() tea.Msg { return openedMsg{what: "Device Manager", err: svc.OpenDeviceManager()} }, true
	case screens.OpenRestorePointsMsg:
		if svc == nil {
			return m, nil, true
		}
		return m, func() tea.Msg { return openedMsg{what: "System Restore", err: svc.OpenRestorePoints()} }, true
	case screens.OpenDriverFolderMsg:
		if svc == nil {
			return m, nil, true
		}
		p := msg.Path
		return m, func() tea.Msg { return openedMsg{what: "the folder", err: svc.OpenFolder(p)} }, true

	// --- Problems -------------------------------------------------------------
	case screens.LoadDriverProblemsMsg:
		if svc == nil || x.drvLoad.prob {
			return m, nil, true
		}
		x.drvLoad.prob = true
		d.DriverProblems, d.DriverProblemsErr = nil, ""
		return m, loadDriverProblems(svc), true
	case driverProblemsMsg:
		x.drvLoad.prob = false
		if msg.err != nil {
			m.log.Error("driver problems", "error", msg.err)
			d.DriverProblemsErr = msg.err.Error()
			return m, nil, true
		}
		p := msg.p
		d.DriverProblems, d.DriverProblemsErr = &p, ""
		return m, nil, true

	// --- Backup ---------------------------------------------------------------
	case screens.BackupDriversMsg:
		if svc == nil {
			return m, nil, true
		}
		folder := msg.Folder
		return m.startDriverJob("backup", "", "Backing up", func(ctx context.Context, progress func(core.DriverProgress)) (core.DriverResult, error) {
			return svc.Export(ctx, folder, progress)
		})
	case screens.RestoreDriverBackupMsg:
		if svc == nil {
			return m, nil, true
		}
		b := msg.Backup
		return m.startDriverJob("restore", b.Path, "Reinstalling", func(ctx context.Context, progress func(core.DriverProgress)) (core.DriverResult, error) {
			return svc.RestoreBackup(ctx, b.Path, progress)
		})
	case screens.DeleteDriverBackupMsg:
		if svc == nil {
			return m, nil, true
		}
		b := msg.Backup
		return m.startDriverJob("delete", b.Path, "Sending to the "+core.RecycleBinName(), func(ctx context.Context, _ func(core.DriverProgress)) (core.DriverResult, error) {
			return svc.DeleteBackup(ctx, b.Path)
		})
	case screens.DeleteDriverPackagesMsg:
		if svc == nil {
			return m, nil, true
		}
		infs := msg.Infs
		return m.startDriverJob("store", "", "Removing old copies", func(ctx context.Context, progress func(core.DriverProgress)) (core.DriverResult, error) {
			return svc.DeletePackages(ctx, infs, progress)
		})
	case driverStoreMsg:
		x.drvLoad.store = false
		st := msg.st
		d.DriverStore = &st
		return m, nil, true

	case driverJobMsg:
		j := d.DriverJob
		if j == nil {
			return m, nil, true
		}
		if p := msg.ev.progress; p != nil {
			j.Progress = *p
			return m, waitDriverJob(msg.ch), true
		}
		d.DriverJob = nil
		return m.driverJobDone(j, msg.ev.done, msg.ev.err)

	// --- History ----------------------------------------------------------------
	case driverHistoryMsg:
		x.drvLoad.hist = false
		d.DriverHistoryRead = true
		if msg.err != nil {
			m.log.Error("driver history", "error", msg.err)
			d.DriverHistoryErr = msg.err.Error()
			return m, nil, true
		}
		d.DriverHistory, d.DriverHistoryErr = msg.h, ""
		return m, nil, true
	}
	return m, nil, false
}

// driverJobDone shows a finished job's outcome and reads again what it
// changed.
func (m Model) driverJobDone(j *screens.DriverJob, r *core.DriverResult, err error) (Model, tea.Cmd, bool) {
	x, d := &m.more, &m.data
	svc := x.drv
	if err != nil {
		m.log.Error("driver "+j.Kind, "error", err)
		cmds := []tea.Cmd{m.driverStatus("Couldn't finish: "+driverErr(err), components.StatusError)}
		if j.Kind == "backup" || j.Kind == "delete" {
			d.DriverBackups = svc.Backups()
		}
		return m, tea.Batch(cmds...), true
	}
	if r == nil {
		r = &core.DriverResult{}
	}
	var text string
	kind := components.StatusSuccess
	var cmds []tea.Cmd
	switch j.Kind {
	case "device":
		if j.Key == "ghosts" {
			text = fmt.Sprintf("Removed %s.", components.Plural(r.Count, "device"))
			if len(r.Failed) > 0 {
				text += fmt.Sprintf(" Windows refused %d.", len(r.Failed))
				kind = components.StatusWarning
			}
		} else {
			text = core.Sentence(r.Msg)
			if text == "" {
				text = "Done."
			}
		}
		d.Drivers, d.DriversErr = nil, ""
		x.drvLoad.prob = true
		d.DriverProblems, d.DriverProblemsErr = nil, ""
		cmds = append(cmds, loadDriverProblems(svc))
	case "rollback":
		text = "Went back to the previous version."
		if r.Reboot {
			text += " Restart the PC to finish."
		}
		if !r.OK {
			text, kind = "Windows didn't change the driver: "+core.Sentence(r.Msg), components.StatusWarning
		}
		d.Drivers, d.DriversErr, d.DriverVersions = nil, "", nil
	case "backup":
		text = fmt.Sprintf("Backed up %s to %s.", components.Plural(r.Count, "driver"), r.Path)
		d.DriverBackups = svc.Backups()
	case "restore":
		text = "Reinstalled the drivers from the backup."
		if r.Reboot {
			text += " Restart the PC to finish."
		}
		if !r.OK {
			text, kind = "Some drivers weren't reinstalled: "+core.Sentence(r.Msg), components.StatusWarning
		}
		d.Drivers, d.DriversErr = nil, ""
	case "delete":
		text = "Sent the backup to the " + core.RecycleBinName() + "."
		d.DriverBackups = svc.Backups()
	case "store":
		text = fmt.Sprintf("Removed old driver copies, freeing %.1f MB.", r.FreedMB)
		if len(r.Failed) > 0 {
			text += fmt.Sprintf(" Windows refused %d (in use).", len(r.Failed))
			kind = components.StatusWarning
		}
		x.drvLoad.store = true
		d.DriverStore = nil
		cmds = append(cmds, loadDriverStore(svc, true))
	}
	cmds = append(cmds, m.driverStatus(text, kind))
	next, load := m.ensureLoaded()
	return next, tea.Batch(append(cmds, load)...), true
}
