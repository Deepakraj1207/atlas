package tui

import (
	"context"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/components"
	"github.com/deepakraj1207/atlas/internal/tui/screens"
)

type (
	junkProgressMsg struct{ text string }
	junkScannedMsg  struct {
		s   core.JunkScan
		err error
	}
	cleanProgressMsg struct{ p core.CleanProgress }
	cleanDoneMsg     struct {
		r   core.CleanResult
		err error
	}
	junkOptionsSavedMsg struct {
		note string
		err  error
	}
)

// ensureJunk measures the categories the first time Cleanup is opened.
func (m Model) ensureJunk() (Model, tea.Cmd) {
	if m.more.junk == nil || m.data.Junk != nil || m.data.JunkErr != "" || m.more.loading.junk {
		return m, nil
	}
	if !m.cfg.UI.AutoAnalyze {
		m.data.JunkWaiting = true // Settings › General › Analyze automatically is off
		return m, nil
	}
	return m.measureJunk()
}

// measureJunk measures every category in the background. Read-only.
func (m Model) measureJunk() (Model, tea.Cmd) {
	x := &m.more
	if x.junk == nil || x.loading.junk || m.data.Cleaning != nil {
		return m, nil
	}
	x.loading.junk = true
	m.data.JunkScanning = "Checking which folders running programs are using…"
	ch := make(chan tea.Msg, 64)
	x.junkCh = ch
	svc := x.junk
	go func() {
		defer close(ch)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		s, err := svc.Scan(ctx, func(text string) {
			select {
			case ch <- junkProgressMsg{text: text}:
			default: // the screen only needs the latest
			}
		})
		ch <- junkScannedMsg{s: s, err: err}
	}()
	return m, listen(ch)
}

// updateJunk handles Cleanup's messages; ok is false for every other one.
func (m Model) updateJunk(msg tea.Msg) (Model, tea.Cmd, bool) {
	x, d := &m.more, &m.data
	switch msg := msg.(type) {
	case screens.RefreshJunkMsg:
		m.data.JunkWaiting = false
		next, cmd := m.measureJunk()
		return next, cmd, true
	case junkProgressMsg:
		if x.loading.junk {
			d.JunkScanning = msg.text
		}
		return m, x.listenJunk(), true
	case junkScannedMsg:
		x.loading.junk = false
		d.JunkScanning = ""
		if msg.err != nil {
			m.log.Error("measure junk", "error", msg.err)
			d.JunkErr = msg.err.Error()
			return m, nil, true
		}
		s := msg.s
		d.Junk, d.JunkErr = &s, ""
		return m, nil, true
	case screens.SetJunkOptionsMsg:
		if x.junk == nil {
			return m, nil, true
		}
		svc := x.junk
		d.JunkOptions = msg.Options
		return m, func() tea.Msg { return junkOptionsSavedMsg{note: msg.Note, err: svc.SetOptions(msg.Options)} }, true
	case junkOptionsSavedMsg:
		d.JunkOptions = x.junk.Options()
		if msg.err != nil {
			return m, m.setStatus(components.Status{Text: "Couldn't save the choice: " + msg.err.Error(), Kind: components.StatusError}), true
		}
		next, cmd := m.measureJunk()
		if msg.note != "" {
			cmd = tea.Batch(cmd, next.setStatus(components.Status{Text: msg.note}))
		}
		return next, cmd, true
	case screens.CleanJunkMsg:
		if x.junk == nil || d.Cleaning != nil {
			return m, nil, true
		}
		if x.loading.junk {
			return m, m.setStatus(components.Status{Text: "Wait until the measuring finishes. Nothing was deleted.", Kind: components.StatusWarning}), true
		}
		ctx, cancel := context.WithCancel(context.Background())
		x.cleanCancel = cancel
		d.Cleaning, d.Cleaned = &core.CleanProgress{Current: "Getting ready…"}, nil
		ch := make(chan tea.Msg, 64)
		x.junkCh = ch
		svc := x.junk
		go func() {
			defer close(ch)
			defer cancel()
			r, err := svc.Clean(ctx, msg.IDs, msg.Skip, func(p core.CleanProgress) {
				select {
				case ch <- cleanProgressMsg{p: p}:
				default:
				}
			})
			ch <- cleanDoneMsg{r: r, err: err}
		}()
		m.log.Info("cleanup started", "categories", msg.IDs)
		return m, tea.Batch(listen(ch), m.setStatus(components.Status{Text: "Cleaning… press x to stop."})), true
	case cleanProgressMsg:
		if d.Cleaning != nil {
			p := msg.p
			d.Cleaning = &p
		}
		return m, x.listenJunk(), true
	case screens.CancelCleanMsg:
		if x.cleanCancel != nil {
			x.cleanCancel()
			return m, m.setStatus(components.Status{Text: "Stopping… files already deleted can't be recovered."}), true
		}
		return m, nil, true
	case cleanDoneMsg:
		x.cleanCancel = nil
		d.Cleaning = nil
		if msg.err != nil {
			m.log.Error("cleanup", "error", msg.err)
			return m, m.setStatus(components.Status{Text: "Cleanup: " + msg.err.Error(), Kind: components.StatusError}), true
		}
		r := msg.r
		d.Cleaned = &r
		st := components.Status{Text: "Freed " + screens.GB(r.Freed) + ".", Kind: components.StatusSuccess}
		if r.Cancelled {
			st = components.Status{Text: "Stopped. Freed " + screens.GB(r.Freed) + "."}
		}
		next, cmd := m.measureJunk()
		return next, tea.Batch(cmd, next.setStatus(st)), true
	}
	return m, nil, false
}

func (x *more) listenJunk() tea.Cmd {
	if x.junkCh == nil {
		return nil
	}
	return listen(x.junkCh)
}
