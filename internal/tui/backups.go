package tui

import (
	"context"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/components"
	"github.com/deepakraj1207/atlas/internal/tui/nav"
	"github.com/deepakraj1207/atlas/internal/tui/screens"
)

// Settings › Backups and restore's controller (StellarHub's
// ui/js/backups.js, GPL-3.0): it reads System Protection the first time the
// tab opens, ATLAS's own backups each time, and runs one operation at a
// time with its progress in the card.

type (
	bkStatusMsg struct{ st core.BackupStatus }
	bkOwnMsg    struct{ o core.OwnBackups }
	bkWrap      struct {
		ch  chan tea.Msg
		msg tea.Msg
	}
	bkProgMsg struct {
		frac float64
		text string
	}
	bkDoneMsg struct {
		kind   string
		ok     bool
		msg    string
		toast  string
		reload bool
	}
)

// initBackups shows the tab when there is a service.
func (m *Model) initBackups() {
	if m.more.bk == nil {
		return
	}
	m.data.Backups.Available = true
	if mod, ok := m.screens[nav.Settings].(*screens.Module); ok {
		mod.SetHidden("Backups", false)
	}
}

func (m Model) backupsTab() *screens.Backups {
	if mod, ok := m.screens[nav.Settings].(*screens.Module); ok {
		b, _ := mod.Tab("Backups").(*screens.Backups)
		return b
	}
	return nil
}

func readBkStatus(svc core.BackupsService) tea.Cmd {
	return run(3*time.Minute, func(ctx context.Context) tea.Msg { return bkStatusMsg{st: svc.Status(ctx, nil)} })
}

func readBkOwn(svc core.BackupsService) tea.Cmd {
	return func() tea.Msg { return bkOwnMsg{o: svc.Own()} }
}

// ensureBackups reads System Protection once and the own backups each time
// the tab comes on screen (an undo elsewhere may have dropped one).
func (m Model) ensureBackups() (Model, tea.Cmd) {
	x := &m.more
	if x.bk == nil {
		return m, nil
	}
	var cmds []tea.Cmd
	if m.data.Backups.Status == nil && !x.bkLoading {
		x.bkLoading = true
		cmds = append(cmds, readBkStatus(x.bk))
	}
	if !x.bkShown {
		x.bkShown = true
		cmds = append(cmds, readBkOwn(x.bk))
	}
	return m, tea.Batch(cmds...)
}

// trackBackupsLeaf notes when the tab is left, so its list is read again
// next time.
func (m Model) trackBackupsLeaf() Model {
	if _, on := m.leaf().(*screens.Backups); !on {
		m.more.bkShown = false
	}
	return m
}

func listenBk(ch chan tea.Msg) tea.Cmd {
	return func() tea.Msg {
		msg, ok := <-ch
		if !ok {
			return nil
		}
		return bkWrap{ch: ch, msg: msg}
	}
}

// bkStart runs one operation with its progress in the card.
func (m Model) bkStart(kind, label string, slow bool, work func(ctx context.Context, progress func(float64, string)) bkDoneMsg) (Model, tea.Cmd) {
	d := &m.data.Backups
	if d.Job != nil {
		return m, m.setStatus(components.Status{Text: "Wait for the current task to finish. Nothing was changed.", Kind: components.StatusWarning})
	}
	d.Msg = ""
	d.Job = &screens.BackupJob{Kind: kind, Label: label, Started: time.Now(), Slow: slow, Frac: .04, Text: "Starting…"}
	ch := make(chan tea.Msg, 16)
	go func() {
		defer close(ch)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		r := work(ctx, func(f float64, t string) {
			select {
			case ch <- bkProgMsg{frac: f, text: t}:
			default: // the card shows the latest; a slow screen skips some
			}
		})
		r.kind = kind
		ch <- r
	}()
	return m, tea.Batch(listenBk(ch), m.setStatus(components.Status{Text: label + "…"}))
}

func (m Model) updateBackups(msg tea.Msg) (Model, tea.Cmd, bool) {
	x, d := &m.more, &m.data.Backups
	switch msg := msg.(type) {
	case screens.BackupsRefreshMsg:
		if x.bk == nil || d.Job != nil {
			return m, nil, true
		}
		d.Status, d.Own, d.Msg = nil, nil, ""
		x.bkLoading = true
		return m, tea.Batch(readBkStatus(x.bk), readBkOwn(x.bk)), true

	case bkStatusMsg:
		x.bkLoading = false
		st := msg.st
		d.Status = &st
		return m, nil, true

	case bkOwnMsg:
		o := msg.o
		d.Own = &o
		return m, nil, true

	case bkWrap:
		next, cmd, _ := m.updateBackups(msg.msg)
		if _, done := msg.msg.(bkDoneMsg); done {
			return next, cmd, true
		}
		return next, tea.Batch(cmd, listenBk(msg.ch)), true

	case bkProgMsg:
		if d.Job != nil {
			d.Job.Frac, d.Job.Text = msg.frac, msg.text
		}
		return m, nil, true

	case bkDoneMsg:
		d.Job = nil
		var cmds []tea.Cmd
		if msg.ok {
			cmds = append(cmds, m.setStatus(components.Status{Text: msg.toast, Kind: components.StatusSuccess}))
		} else {
			d.Msg = msg.msg
			cmds = append(cmds, m.setStatus(components.Status{Text: msg.msg, Kind: components.StatusWarning}))
		}
		if msg.kind == "protect" && msg.ok {
			if b := m.backupsTab(); b != nil {
				b.SpaceDone()
			}
		}
		if msg.reload && x.bk != nil {
			if msg.kind == "own" {
				cmds = append(cmds, readBkOwn(x.bk))
			} else {
				x.bkLoading = true
				cmds = append(cmds, readBkStatus(x.bk))
			}
		}
		return m, tea.Batch(cmds...), true

	case screens.CreateRestorePointMsg:
		if x.bk == nil {
			return m, nil, true
		}
		svc, name := x.bk, msg.Name
		next, cmd := m.bkStart("create", "Creating a restore point", true, func(ctx context.Context, p func(float64, string)) bkDoneMsg {
			r := svc.CreatePoint(ctx, name, p)
			if r.OK {
				return bkDoneMsg{ok: true, toast: "Restore point created.", reload: true}
			}
			return bkDoneMsg{msg: core.RestoreReasonText(r.Reason, r.Msg, ""), reload: r.Tried}
		})
		return next, cmd, true

	case screens.ProtectDriveMsg:
		if x.bk == nil {
			return m, nil, true
		}
		svc, req := x.bk, msg
		label := "Turning on System Protection"
		if req.Resize {
			label = "Changing the space for restore points"
		}
		next, cmd := m.bkStart("protect", label, false, func(ctx context.Context, p func(float64, string)) bkDoneMsg {
			r := svc.Protect(ctx, req.Drive, req.Pct, p)
			return bkDoneMsg{ok: r.OK, msg: r.Msg, toast: r.Msg, reload: true}
		})
		return next, cmd, true

	case screens.DeleteRestorePointMsg:
		if x.bk == nil {
			return m, nil, true
		}
		svc, req := x.bk, msg
		next, cmd := m.bkStart("delete", "Deleting the restore point", false, func(ctx context.Context, p func(float64, string)) bkDoneMsg {
			r := svc.DeletePoint(ctx, req.Seq, req.Shadow, p)
			return bkDoneMsg{ok: r.OK, msg: r.Msg, toast: "Restore point deleted.", reload: true}
		})
		return next, cmd, true

	case screens.DeleteOwnBackupsMsg:
		if x.bk == nil {
			return m, nil, true
		}
		svc, ids := x.bk, msg.IDs
		bin := core.RecycleBinName()
		next, cmd := m.bkStart("own", "Moving to the "+bin, false, func(ctx context.Context, p func(float64, string)) bkDoneMsg {
			done, failed := svc.DeleteOwn(ctx, ids, p)
			switch {
			case len(failed) > 0:
				return bkDoneMsg{msg: "Some backups could not be deleted.", reload: true}
			case len(done) == 1:
				return bkDoneMsg{ok: true, toast: "Backup moved to the " + bin + ".", reload: true}
			}
			return bkDoneMsg{ok: true, toast: components.Plural(len(done), "backup") + " moved to the " + bin + ".", reload: true}
		})
		return next, cmd, true

	case screens.OpenBackupMsg:
		if x.bk == nil {
			return m, nil, true
		}
		svc, path := x.bk, msg.Path
		return m, func() tea.Msg { return openedMsg{what: "the folder", err: svc.OpenPath(path)} }, true
	}
	return m, nil, false
}
