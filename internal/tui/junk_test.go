package tui

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/deepakraj1207/atlas/internal/config"
	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/components"
	"github.com/deepakraj1207/atlas/internal/tui/nav"
	"github.com/deepakraj1207/atlas/internal/tui/screens"
)

type fakeJunk struct {
	opts      core.JunkOptions
	scans     int
	cleaned   []string
	skipped   []string
	tempRoot  string
	busyBrave bool
}

func (f *fakeJunk) Options() core.JunkOptions { return f.opts }
func (f *fakeJunk) SetOptions(o core.JunkOptions) error {
	f.opts = o
	return nil
}

func (f *fakeJunk) Scan(_ context.Context, progress func(string)) (core.JunkScan, error) {
	f.scans++
	progress("Measured 1 of 4 categories")
	root := f.tempRoot
	rows := []core.JunkRow{
		{Name: "oldbuild", Path: root + "/oldbuild", Root: root, Kind: "dir", Size: 1.62e9, Files: 412, Status: "clean"},
		{Name: "(files directly in this folder)", Path: root, Root: root, Kind: "files", Size: 0.48e9, Files: 2720, Status: "clean"},
		{Name: "build_tool_work", Path: root + "/build_tool_work", Root: root, Kind: "dir", Size: 2.05e9, Files: 3800, Status: "in_use", Reason: "In use by python.exe"},
		{Name: "WinGet", Path: root + "/WinGet", Root: root, Kind: "dir", Size: 0.63e9, Files: 2, Status: "recent", Reason: "Used recently"},
	}
	brave := core.JunkCategory{ID: "brave", Label: "Brave", Group: "Browsers", Desc: "Page, code and GPU cache.", Size: 1.94e9, Files: 9210, Default: true}
	if f.busyBrave {
		brave.Busy = "Brave"
	}
	return core.JunkScan{Days: f.opts.Days, Items: []core.JunkCategory{
		{ID: "user_temp", Label: "User temporary files", Group: "Windows", Desc: "Files programs leave in %TEMP%.", Size: 2.1e9, Files: 3132, Default: true, Temp: true, Rows: rows, KeptSize: 2.68e9, KeptCount: 2},
		{ID: "wu_cache", Label: "Windows Update downloads", Group: "Windows", Size: 2.31e9, Files: 512, Admin: true, NeedsAdmin: true},
		{ID: "recycle", Label: "Recycle Bin", Group: "Windows", Size: 2.06e9, Files: 311, Default: true},
		brave,
		{ID: "edge", Label: "Microsoft Edge", Group: "Browsers", Default: false},
	}}, nil
}

func (f *fakeJunk) Clean(_ context.Context, ids, skip []string, progress func(core.CleanProgress)) (core.CleanResult, error) {
	f.cleaned, f.skipped = ids, skip
	progress(core.CleanProgress{Deleted: 10, Total: 20, Freed: 1e9, TotalBytes: 2e9, Current: "~/AppData/Local/Temp/oldbuild"})
	return core.CleanResult{Freed: 3.2e9, Deleted: 5000, Skipped: 3, Busy: []string{"Brave"}}, nil
}

func bootJunk(t *testing.T, f *fakeJunk) Model {
	t.Helper()
	if f.opts.Days == 0 {
		f.opts.Days = 7
	}
	f.tempRoot = filepath.ToSlash(t.TempDir())
	m := New(Options{ConfigResult: config.Load(filepath.Join(t.TempDir(), "c.yaml")), Monitor: &fakeMonitor{}, Junk: f})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 45})
	return drain(t, next.(Model), m.Init())
}

func TestCleanupMeasuresAndCleansAfterAPreview(t *testing.T) {
	f := &fakeJunk{busyBrave: true}
	m := bootJunk(t, f)
	if f.scans != 0 {
		t.Fatal("measured before the tab was opened")
	}
	m = open(t, m, nav.SuperOptimizer, "Cleanup")
	if f.scans != 0 {
		t.Fatal("with Analyze automatically off (the default), Cleanup waits")
	}
	mustShow(t, m.View(), "Not checked yet", "Press s to measure")
	m = press(t, m, "s")
	if f.scans != 1 {
		t.Fatalf("s measures once: %d", f.scans)
	}
	mustShow(t, m.View(), "[Cleanup]", "Selected", "6.1 GB", "3 categories · of 8.4 GB that can be cleaned",
		"Keep temp files from the last (d)", "● 7 days", "Windows", "Browsers", "› [x] User temporary files", "2.1 GB",
		"Keeping 2 folders (2.7 GB). Enter shows each one.", "Administrator", "Open", "Clean")
	// As in StellarHub, the first selection is the engine's defaults; the
	// administrator-only category isn't one.
	j := leafOf(m, nav.SuperOptimizer).(*screens.Junk)
	if got := j.Selected(); !slices.Equal(got, []string{"brave", "recycle", "user_temp"}) {
		t.Errorf("recommended %v", got)
	}

	// Details: keep one folder this time, always skip another.
	m = press(t, m, "enter")
	mustShow(t, m.View(), "Folders changed in the last 7 days", "› [x] oldbuild", "Nothing inside changed recently", "in use", "recent")
	m = press(t, m, " ")
	mustShow(t, m.View(), "[ ] oldbuild", "480 MB") // what is left
	m = press(t, m, "down")
	m = press(t, m, "x")
	if !slices.Contains(f.opts.Exclude, core.JunkLoose+f.tempRoot) || f.scans != 2 {
		t.Errorf("always skip: %v, scans %d", f.opts.Exclude, f.scans)
	}
	m = press(t, m, "esc")

	// a picks the recommended again: not the open browser.
	m = press(t, m, "a")

	// Days: 7 → 30, saved and measured again.
	m = press(t, m, "d")
	if f.opts.Days != 30 || f.scans != 3 {
		t.Errorf("days %d scans %d", f.opts.Days, f.scans)
	}
	mustShow(t, m.View(), "● 30 days")

	// c previews; Enter doesn't delete, r does.
	m = press(t, m, "c")
	mustShow(t, m.View(), "Clean 2 categories", "Recycle Bin: 2.1 GB. Once emptied, it can't be recovered", "can't be recovered")
	m = press(t, m, "enter")
	if f.cleaned != nil || !m.PreviewOpen() {
		t.Fatal("Enter deleted files")
	}
	m = press(t, m, "r")
	if !slices.Equal(f.cleaned, []string{"user_temp", "recycle"}) || !slices.Equal(f.skipped, []string{f.tempRoot + "/oldbuild"}) {
		t.Errorf("cleaned %v skipping %v", f.cleaned, f.skipped)
	}
	mustShow(t, m.View(), "Done. 3.2 GB freed", "5,000 files deleted", "3 files in use were skipped", "Skipped because they're open: Brave")
	if f.scans != 4 || !strings.Contains(m.Status().Text, "Freed 3.2 GB") {
		t.Errorf("after cleaning: scans %d, status %q", f.scans, m.Status().Text)
	}

	// n clears; c then says so.
	m = press(t, m, "n")
	m = press(t, m, "c")
	if m.PreviewOpen() || !strings.Contains(m.Status().Text, "Nothing is selected") {
		t.Error("c with nothing selected")
	}
	m = press(t, m, "a")
	if got := leafOf(m, nav.SuperOptimizer).(*screens.Junk).Selected(); !slices.Equal(got, []string{"recycle", "user_temp"}) {
		t.Errorf("a selects the recommended: %v", got)
	}
}

func TestCleanupShowsProgress(t *testing.T) {
	m := bootJunk(t, &fakeJunk{})
	m = open(t, m, nav.SuperOptimizer, "Cleanup")
	m = press(t, m, "s")
	m.data.Cleaning = &core.CleanProgress{}
	next, _ := m.Update(cleanProgressMsg{p: core.CleanProgress{Deleted: 1234, Total: 5000, Freed: 1.2e9, TotalBytes: 3.2e9, Rate: 812, Skipped: 3, Left: 5e9, Current: "~/AppData/Local/Temp/x"}})
	m = next.(Model)
	mustShow(t, m.View(), "Deleted 1,234 of 5,000 files", "about 5 s left", "1.2 GB of 3.2 GB freed", "812 files/s", "3 in use, skipped", "Now: ~/AppData/Local/Temp/x")
	if h := m.hints(); !slices.ContainsFunc(h, func(k components.KeyHint) bool { return k.Key == "x" && k.Desc == "cancel" }) {
		t.Errorf("hints while cleaning: %v", h)
	}
}
