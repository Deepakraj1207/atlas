package tui

import (
	"context"
	"fmt"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/components"
	"github.com/deepakraj1207/atlas/internal/tui/nav"
	"github.com/deepakraj1207/atlas/internal/tui/screens"
)

type (
	regProgressMsg struct {
		text string
		busy bool
	}
	regScannedMsg struct {
		groups []core.RegGroup
		err    error
	}
	regFixedMsg struct {
		r   core.RegFixResult
		err error
	}
	regUndoneMsg struct {
		r   core.RegUndoResult
		err error
	}
)

// registryOn: the cleaner exists here and the user turned it on.
func (m Model) registryOn() bool { return m.more.reg != nil && m.cfg.Optimizer.RegistryCleaner }

// showRegistryTab shows Super Optimizer's Registry tab only while the
// cleaner is on, as StellarHub does.
func (m *Model) showRegistryTab() {
	m.data.RegistryOn = m.registryOn()
	if mod, ok := m.screens[nav.SuperOptimizer].(*screens.Module); ok {
		mod.SetHidden("Registry", !m.data.RegistryOn)
	}
}

// ensureRegistry checks the registry the first time the tab is opened.
func (m Model) ensureRegistry() (Model, tea.Cmd) {
	d := m.data
	if !m.registryOn() || d.RegistryScanned || d.RegistryErr != "" || m.more.loading.reg {
		return m, nil
	}
	return m.scanRegistry()
}

func (m Model) regSend(ch chan tea.Msg) func(tea.Msg) {
	return func(msg tea.Msg) {
		select {
		case ch <- msg:
		default: // the screen only needs the latest
		}
	}
}

// scanRegistry looks for broken entries in the background. Read-only.
func (m Model) scanRegistry() (Model, tea.Cmd) {
	x := &m.more
	if x.reg == nil || x.loading.reg || m.data.RegistryBusy != "" {
		return m, nil
	}
	x.loading.reg = true
	m.data.RegistryScanning = "Getting ready…"
	ch := make(chan tea.Msg, 16)
	x.regCh = ch
	svc, send := x.reg, m.regSend(ch)
	go func() {
		defer close(ch)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		gs, err := svc.Scan(ctx, func(step string) { send(regProgressMsg{text: step}) })
		ch <- regScannedMsg{groups: gs, err: err}
	}()
	return m, listen(ch)
}

func (x *more) listenRegistry() tea.Cmd {
	if x.regCh == nil {
		return nil
	}
	return listen(x.regCh)
}

// updateRegistry handles the Registry tab's messages; ok is false for
// every other one.
func (m Model) updateRegistry(msg tea.Msg) (Model, tea.Cmd, bool) {
	x, d := &m.more, &m.data
	switch msg := msg.(type) {
	case screens.SetRegistryCleanerMsg:
		m.cfg.Optimizer.RegistryCleaner = msg.On
		m.showRegistryTab()
		what := "Registry cleaner off: its tab is hidden"
		if msg.On {
			what = "The Registry tab is now in Super Optimizer. Every fix is backed up first, and u in the tab puts it back"
		}
		return m, m.save(what), true

	case screens.ScanRegistryMsg:
		next, cmd := m.scanRegistry()
		return next, cmd, true

	case regProgressMsg:
		if msg.busy && d.RegistryBusy != "" {
			d.RegistryBusy = msg.text
		} else if !msg.busy && x.loading.reg {
			d.RegistryScanning = msg.text
		}
		return m, x.listenRegistry(), true

	case regScannedMsg:
		x.loading.reg = false
		d.RegistryScanning = ""
		if msg.err != nil {
			m.log.Error("registry scan", "error", msg.err)
			d.RegistryErr = msg.err.Error()
			return m, nil, true
		}
		d.Registry, d.RegistryScanned, d.RegistryErr = msg.groups, true, ""
		d.RegistryGen++
		return m, nil, true

	case screens.FixRegistryMsg:
		if x.reg == nil || d.RegistryBusy != "" || x.loading.reg {
			return m, m.setStatus(components.Status{Text: "Wait until the current change finishes.", Kind: components.StatusWarning}), true
		}
		d.RegistryBusy = "Saving the backup…"
		ch := make(chan tea.Msg, 16)
		x.regCh = ch
		svc, send, ids := x.reg, m.regSend(ch), msg.IDs
		go func() {
			defer close(ch)
			r, err := svc.Fix(context.Background(), ids, func(done, total int, key string) {
				if total > 0 && done > 0 {
					send(regProgressMsg{text: fmt.Sprintf("Fixing… %d%%", done*100/total), busy: true})
				}
			})
			ch <- regFixedMsg{r: r, err: err}
		}()
		m.log.Info("registry fix started", "entries", len(ids))
		return m, listen(ch), true

	case regFixedMsg:
		d.RegistryBusy = ""
		if msg.err != nil {
			m.log.Error("registry fix", "error", msg.err)
			return m, m.setStatus(components.Status{Text: "Nothing was fixed: " + core.Sentence(msg.err.Error()), Kind: components.StatusError}), true
		}
		r := msg.r
		if r.Fixed > 0 && r.Backup != "" {
			d.RegistryBackup, d.RegistryFolder = r.Backup, r.Folder
		}
		st := components.Status{Text: fmt.Sprintf("%d entries fixed.", r.Fixed), Kind: components.StatusSuccess}
		if r.Fixed == 1 {
			st.Text = "1 entry fixed."
		}
		if nf := len(r.Failed); nf > 0 {
			if r.Fixed == 0 {
				st = components.Status{Text: "Nothing was fixed: " + r.Failed[0], Kind: components.StatusError}
			} else {
				st = components.Status{Text: fmt.Sprintf("%d fixed; %d couldn't be fixed. First one: %s", r.Fixed, nf, r.Failed[0]), Kind: components.StatusWarning}
			}
		}
		if r.Fixed > 0 {
			st.Text += " u puts them back."
		}
		next, cmd := m.scanRegistry()
		return next, tea.Batch(cmd, next.setStatus(st)), true

	case screens.UndoRegistryMsg:
		if x.reg == nil || d.RegistryBusy != "" || x.loading.reg {
			return m, m.setStatus(components.Status{Text: "Wait until the current change finishes.", Kind: components.StatusWarning}), true
		}
		d.RegistryBusy = "Restoring registry entries…"
		ch := make(chan tea.Msg, 16)
		x.regCh = ch
		svc, send, b := x.reg, m.regSend(ch), msg.Backup
		go func() {
			defer close(ch)
			r, err := svc.Undo(context.Background(), b, func(done, total int) {
				if done < total {
					send(regProgressMsg{text: fmt.Sprintf("Restoring registry entries (%d of %d)…", done+1, total), busy: true})
				}
			})
			ch <- regUndoneMsg{r: r, err: err}
		}()
		return m, listen(ch), true

	case regUndoneMsg:
		d.RegistryBusy = ""
		var st components.Status
		switch {
		case msg.err != nil:
			m.log.Error("registry undo", "error", msg.err)
			st = components.Status{Text: "Nothing was restored: " + core.Sentence(msg.err.Error()), Kind: components.StatusError}
		case !msg.r.OK: // the backup stays offered
			st = components.Status{Text: fmt.Sprintf("It did not work: Windows did not accept some of them (%d of %d were put back).", msg.r.Restored, msg.r.Total), Kind: components.StatusError}
		default:
			d.RegistryBackup, d.RegistryFolder = "", ""
			st = components.Status{Text: "Registry restored from the backup.", Kind: components.StatusSuccess}
		}
		next, cmd := m.scanRegistry()
		return next, tea.Batch(cmd, next.setStatus(st)), true
	}
	return m, nil, false
}
