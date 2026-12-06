package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/components"
	"github.com/deepakraj1207/atlas/internal/tui/screens"
)

// Storage Checker: one scan or duplicate search at a time, in the
// background; a new scan replaces the old one only once it has finished.

type (
	storagePlacesMsg struct {
		places []core.StoragePlace
		lasts  map[string]*core.StorageLast
	}
	storageEventMsg struct {
		ev storageEvent
		ch chan storageEvent
	}
	storageCompareMsg struct {
		scan *core.StorageScan
		c    core.StorageCompare
		err  error
	}
	dupEventMsg struct {
		ev dupEvent
		ch chan dupEvent
	}
	trashedMsg struct {
		req core.StorageTrashRequest
		res core.StorageTrashResult
	}
	restoredMsg struct {
		files []core.StorageFile
		n     int
		err   error
	}
	revealedMsg struct{ err error }
)

type storageEvent struct {
	progress *core.StorageProgress
	done     *core.StorageScan
	err      error
}

type dupEvent struct {
	progress *core.StorageDupProgress
	done     *core.StorageDups
	err      error
}

func storageModule() *screens.Module {
	sh := screens.NewStorageShared()
	var tabs []screens.ModuleTab
	for i, name := range screens.StorageTabNames() {
		tabs = append(tabs, screens.ModuleTab{Name: name, Screen: screens.NewStorage(i, sh)})
	}
	return screens.NewModule("Storage Checker", tabs...)
}

func loadPlaces(svc core.StorageService) tea.Cmd {
	if svc == nil {
		return nil
	}
	return run(15*time.Second, func(ctx context.Context) tea.Msg {
		places := svc.Places(ctx)
		lasts := map[string]*core.StorageLast{}
		for _, p := range places {
			if l := svc.LastScan(ctx, p.Path); l != nil {
				lasts[p.Path] = l
			}
		}
		return storagePlacesMsg{places: places, lasts: lasts}
	})
}

func waitStorage(ch chan storageEvent) tea.Cmd {
	return func() tea.Msg { return storageEventMsg{ev: <-ch, ch: ch} }
}

func waitDups(ch chan dupEvent) tea.Cmd {
	return func() tea.Msg { return dupEventMsg{ev: <-ch, ch: ch} }
}

func preview(plan core.ActionPlan, confirm tea.Msg) tea.Cmd {
	return func() tea.Msg { return screens.ShowActionPreviewMsg{Plan: plan, Confirm: confirm} }
}

// ensureStorage reads what a Storage Checker tab needs: the Compare tab
// its comparison, once per scan.
func (m Model) ensureStorage(s *screens.Storage) (Model, tea.Cmd) {
	d := &m.data
	if m.stor == nil || d.StorageScan == nil || s.Tab() != screens.StorCompare {
		return m, nil
	}
	if d.StorageCompareOf == d.StorageScan || m.more.loading.cmp {
		return m, nil
	}
	m.more.loading.cmp = true
	svc, sc := m.stor, d.StorageScan
	return m, run(15*time.Second, func(ctx context.Context) tea.Msg {
		c, err := svc.Compare(ctx, sc.Target)
		return storageCompareMsg{scan: sc, c: c, err: err}
	})
}

// updateStorage handles the Storage Checker's messages; ok is false for
// others.
func (m Model) updateStorage(msg tea.Msg) (Model, tea.Cmd, bool) {
	d := &m.data
	switch msg := msg.(type) {
	case storagePlacesMsg:
		d.StoragePlaces, d.StorageLasts = msg.places, msg.lasts
		return m, nil, true
	case screens.OpenTabMsg:
		if mod, ok := m.screens[m.nav.Current()].(*screens.Module); ok {
			mod.Open(msg.Name)
		}
		return m, nil, true

	case screens.StartStorageScanMsg:
		if m.stor == nil {
			return m, nil, true
		}
		if d.StorageRun != nil {
			return m, m.setStatus(components.Status{Text: "A scan is already running. Wait for it to finish or cancel it.", Kind: components.StatusWarning}), true
		}
		ctx, cancel := context.WithCancel(context.Background())
		m.storageCancel = cancel
		d.StorageErr = ""
		d.StorageRun = &screens.StorageRun{Root: msg.Path, Started: m.now(), Progress: core.StorageProgress{Current: msg.Path}}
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
		if d.StorageRun == nil {
			return m, nil, true
		}
		if p := msg.ev.progress; p != nil {
			d.StorageRun.Progress = *p
			return m, waitStorage(msg.ch), true
		}
		if m.storageCancel != nil {
			m.storageCancel()
			m.storageCancel = nil
		}
		root := d.StorageRun.Root
		d.StorageRun = nil
		if err := msg.ev.err; err != nil {
			if errors.Is(err, context.Canceled) {
				return m, m.setStatus(components.Status{Text: "Scan cancelled. The views keep the scan they had."}), true
			}
			d.StorageErr = err.Error()
			m.log.Error("storage scan", "error", err)
			return m, m.setStatus(components.Status{Text: "The scan couldn't run: " + core.Sentence(err.Error()), Kind: components.StatusError}), true
		}
		sc := msg.ev.done
		d.StorageScan = sc
		d.StorageCompare, d.StorageCompareOf, d.StorageCompareErr = nil, nil, ""
		d.StorageDups, d.StorageDupErr = nil, ""
		d.StorageGone, d.StorageUndo = map[string]bool{}, nil
		if d.StorageLasts == nil {
			d.StorageLasts = map[string]*core.StorageLast{}
		}
		d.StorageLasts[root] = &core.StorageLast{Target: sc.Target, When: sc.Started.Add(sc.Took), Size: sc.Root.Size, Files: sc.Root.Files}
		next, cmd := m.ensureLoaded()
		return next, tea.Batch(cmd, next.setStatus(components.Status{
			Text: fmt.Sprintf("Scanned %s: %s in %s files.", screensTarget(sc.Target), core.StorageBytes(sc.Root.Size), groupedInt(sc.Root.Files)), Kind: components.StatusSuccess})), true
	case screens.CancelStorageScanMsg:
		if m.storageCancel != nil && d.StorageRun != nil {
			m.storageCancel()
			d.StorageRun.Cancelling = true
		}
		return m, nil, true

	case storageCompareMsg:
		m.more.loading.cmp = false
		if msg.scan != d.StorageScan {
			return m, nil, true
		}
		d.StorageCompareOf = msg.scan
		if msg.err != nil {
			d.StorageCompareErr = core.Sentence(msg.err.Error())
			return m, nil, true
		}
		c := msg.c
		d.StorageCompare, d.StorageCompareErr = &c, ""
		return m, nil, true

	case screens.FindDuplicatesMsg:
		if m.stor == nil || d.StorageScan == nil || d.StorageDupRun != nil {
			return m, nil, true
		}
		ctx, cancel := context.WithCancel(context.Background())
		m.more.dupCancel = cancel
		d.StorageDupErr = ""
		d.StorageDupRun = &screens.StorageDupRun{MinMB: msg.MinMB}
		files := d.StorageScan.FilesFrom(int64(msg.MinMB) << 20) // read here: the tree belongs to this goroutine
		ch := make(chan dupEvent, 1)
		svc, minMB := m.stor, msg.MinMB
		go func() {
			r, err := svc.Duplicates(ctx, files, minMB, func(p core.StorageDupProgress) {
				select {
				case ch <- dupEvent{progress: &p}:
				default:
				}
			})
			ch <- dupEvent{done: &r, err: err}
		}()
		return m, waitDups(ch), true
	case dupEventMsg:
		run := d.StorageDupRun
		if run == nil {
			return m, nil, true
		}
		if p := msg.ev.progress; p != nil {
			run.Progress = *p
			return m, waitDups(msg.ch), true
		}
		if m.more.dupCancel != nil {
			m.more.dupCancel()
			m.more.dupCancel = nil
		}
		d.StorageDupRun = nil
		if err := msg.ev.err; err != nil {
			if errors.Is(err, context.Canceled) {
				return m, m.setStatus(components.Status{Text: "Search cancelled."}), true
			}
			d.StorageDupErr = core.Sentence(err.Error())
			return m, m.setStatus(components.Status{Text: "Couldn't finish the search: " + d.StorageDupErr, Kind: components.StatusError}), true
		}
		d.StorageDups = msg.ev.done
		text := "No duplicates found."
		if w := msg.ev.done.Wasted; w > 0 {
			text = core.StorageBytes(w) + " in duplicate files."
		}
		return m, m.setStatus(components.Status{Text: text, Kind: components.StatusSuccess}), true
	case screens.CancelDuplicatesMsg:
		if m.more.dupCancel != nil && d.StorageDupRun != nil {
			m.more.dupCancel()
			d.StorageDupRun.Cancelling = true
		}
		return m, nil, true
	case screens.ClearDuplicatesMsg:
		d.StorageDups, d.StorageDupErr = nil, ""
		return m, nil, true

	case screens.TrashFilesMsg:
		if m.stor == nil {
			return m, nil, true
		}
		svc, req := m.stor, msg.Req
		return m, run(10*time.Minute, func(ctx context.Context) tea.Msg {
			return trashedMsg{req: req, res: svc.Trash(ctx, req)}
		}), true
	case trashedMsg:
		res := msg.res
		if d.StorageGone == nil {
			d.StorageGone = map[string]bool{}
		}
		for _, f := range res.Done {
			d.StorageGone[f.Path] = true
			if d.StorageScan != nil {
				d.StorageScan.Forget(f.Path)
			}
		}
		var cmds []tea.Cmd
		if len(res.Done) > 0 {
			if !res.Permanent {
				d.StorageUndo = res.Done
			}
			cmds = append(cmds, m.setStatus(trashStatus(msg.req, res)))
			m.log.Info("storage trash", "files", len(res.Done), "freed", res.Freed, "permanent", res.Permanent)
		} else if len(res.Failed) > 0 {
			cmds = append(cmds, m.setStatus(trashStatus(msg.req, res)))
		}
		if len(res.NoBin) > 0 { // nothing was deleted from those: ask before deleting for good
			cmds = append(cmds, preview(screens.PermanentPlan(res.NoBin, msg.req.Duplicates),
				screens.TrashFilesMsg{Req: core.StorageTrashRequest{Files: res.NoBin, Permanent: true, Duplicates: msg.req.Duplicates}}))
		}
		return m, tea.Batch(cmds...), true
	case screens.RestoreFilesMsg:
		if m.stor == nil {
			return m, nil, true
		}
		svc, files := m.stor, msg.Files
		return m, run(5*time.Minute, func(ctx context.Context) tea.Msg {
			var paths []string
			for _, f := range files {
				paths = append(paths, f.Path)
			}
			n, err := svc.Restore(ctx, paths)
			return restoredMsg{files: files, n: n, err: err}
		}), true
	case restoredMsg:
		d.StorageUndo = nil
		back := 0
		for _, f := range msg.files {
			if fileExists(f.Path) {
				back++
				delete(d.StorageGone, f.Path)
				if d.StorageScan != nil {
					d.StorageScan.PutBack(f.Path)
				}
			}
		}
		switch {
		case back == 0 && msg.err != nil:
			return m, m.setStatus(components.Status{Text: "Couldn't restore it: " + core.Sentence(msg.err.Error()), Kind: components.StatusError}), true
		case back < len(msg.files):
			return m, m.setStatus(components.Status{Text: fmt.Sprintf("Restored %d of %d. The rest are in the %s.", back, len(msg.files), core.RecycleBinName()), Kind: components.StatusWarning}), true
		}
		return m, m.setStatus(components.Status{Text: "Put back: " + components.Plural(back, "file") + ".", Kind: components.StatusSuccess}), true

	case screens.RevealPathMsg:
		if m.stor == nil {
			return m, nil, true
		}
		svc, path := m.stor, msg.Path
		return m, func() tea.Msg { return revealedMsg{err: svc.Reveal(path)} }, true
	case revealedMsg:
		if msg.err != nil {
			return m, m.setStatus(components.Status{Text: "Couldn't open the file manager: " + core.Sentence(msg.err.Error()), Kind: components.StatusError}), true
		}
		return m, nil, true
	}
	return m, nil, false
}

func trashStatus(req core.StorageTrashRequest, res core.StorageTrashResult) components.Status {
	bin := core.RecycleBinName()
	size := core.StorageBytes(res.Freed)
	var text string
	switch {
	case len(res.Done) == 0:
		why := res.Failed[0].Why
		if len(res.Failed) > 1 {
			return components.Status{Text: fmt.Sprintf("%d files couldn't be moved: %s", len(res.Failed), why), Kind: components.StatusError}
		}
		return components.Status{Text: "Nothing was moved: " + why, Kind: components.StatusError}
	case res.Permanent && len(res.Done) == 1 && !req.Duplicates:
		text = res.Done[0].Name + " deleted permanently."
	case res.Permanent:
		text = size + " deleted permanently."
	case len(res.Done) == 1 && !req.Duplicates:
		text = res.Done[0].Name + " sent to the " + bin + ". u puts it back."
	default:
		text = size + " sent to the " + bin + ". u puts it back."
	}
	if n := len(res.Failed); n > 0 {
		text += fmt.Sprintf(" %s couldn't be moved: %s", components.Plural(n, "file"), res.Failed[0].Why)
		return components.Status{Text: text, Kind: components.StatusWarning}
	}
	return components.Status{Text: text, Kind: components.StatusSuccess}
}

func screensTarget(p string) string {
	if len(p) == 3 && p[1] == ':' {
		return p[:2]
	}
	return p
}

func groupedInt(n int64) string { return grouped(int(n)) }

func fileExists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}
