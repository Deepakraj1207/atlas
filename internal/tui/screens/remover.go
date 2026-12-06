package screens

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/components"
	"github.com/deepakraj1207/atlas/internal/tui/theme"
)

// Program Remover, ported from StellarHub's remover: a program list, a
// six-step uninstall (mode, prepare, uninstall, leftovers, review, done),
// batch uninstalls, watched installs, the quarantine and the history.

// RemoverView is what the root model knows about Program Remover.
type RemoverView struct {
	Available bool
	// Native: ATLAS reads and uninstalls programs itself (Windows).
	// Otherwise their package manager removes them and ATLAS looks for
	// what they left behind.
	Native bool
	Info   *core.RemoverInfo
	// Programs is the list (on Linux, the saved software list's packages).
	Programs []core.RemoverProgram
	Read     bool
	Loading  bool
	Err      string
	// Prep is what is known before uninstalling, by program ID.
	Prep map[string]core.UninstallPrep

	Flow  *RemoverFlow
	Batch *RemoverBatch

	Sessions     []core.QuarantineSession
	SessionsRead bool
	Traces       []core.WatchTrace
	TracesRead   bool
	History      []core.RemoverEvent
	HistoryRead  bool
	// Busy says what a quarantine or watch action is doing.
	Busy string
}

// Settings are Program Remover's settings (defaults until read).
func (r RemoverView) Settings() core.RemoverSettings {
	if r.Info != nil {
		return r.Info.Settings
	}
	return core.RemoverSettings{DeleteMode: "quarantine", QuarantineDays: 14, DefaultLevel: "moderate", RestorePoint: true, ShowStore: true}
}

// The uninstall flow's steps (StellarHub's STEPS).
const (
	FlowMode = iota
	FlowPrepare
	FlowUninstall
	FlowScan
	FlowReview
	FlowDone
)

// FlowSteps are the step names.
var FlowSteps = []string{"Mode", "Prepare", "Uninstall", "Leftovers", "Review", "Done"}

// RemoverFlow is one uninstall (or a review of leftovers) in progress.
type RemoverFlow struct {
	// Seq tells one flow from the next.
	Seq int
	// Title replaces "Uninstall {name}" (a batch or a watched install).
	Title    string
	Programs []core.RemoverProgram
	Step     int
	Mode     string // normal, quiet, forced, package
	Level    string
	// Handover: the package manager has the terminal (Linux).
	Handover bool
	Steps    map[string]core.UninstallProgress
	Stalled  int
	// ScanLabel is the leftover search's current step.
	ScanLabel       string
	Scans           []core.LeftoverScan
	Running         bool
	Cancelling      bool
	StillRegistered bool
	Lingering       []string
	Removing        string
	Removed         *core.RemoveResult
	Sessions        []string
	Undone          bool
	Err             string
	// Trace is the watched install whose items are reviewed.
	Trace string
}

// ID tells one flow from the next.
func (f *RemoverFlow) ID() int { return f.Seq }

// One is the flow's only program, or nil for several.
func (f *RemoverFlow) One() *core.RemoverProgram {
	if f != nil && len(f.Programs) == 1 {
		return &f.Programs[0]
	}
	return nil
}

// RemoverBatch is a batch uninstall in progress or just finished.
type RemoverBatch struct {
	Programs []core.RemoverProgram
	Quiet    bool
	// Status by program ID: waiting, running, scan, done, warn, error.
	Status  map[string]string
	Current string
	Stalled int
	Restore string
	Results []core.UninstallResult
	Running bool
	Err     string
}

// ---- messages ------------------------------------------------------------------

type (
	// RemoverRefreshMsg reads the program list again.
	RemoverRefreshMsg struct{}
	// RemoverOpenMsg opens the uninstall flow for a program.
	RemoverOpenMsg struct{ Program core.RemoverProgram }
	// RemoverStartMsg uninstalls (sent after a preview).
	RemoverStartMsg struct {
		Program core.RemoverProgram
		Options core.UninstallOptions
	}
	// RemoverHandoverMsg hands the program to its package manager, then
	// looks for leftovers (Linux).
	RemoverHandoverMsg struct {
		Program core.RemoverProgram
		Level   string
	}
	// RemoverWaitMsg answers a stalled uninstaller: show, windows or stop.
	RemoverWaitMsg struct{ Action string }
	// RemoverCancelMsg stops the running step.
	RemoverCancelMsg struct{}
	// RemoverRemoveMsg removes the chosen leftovers, by search (after a
	// preview).
	RemoverRemoveMsg struct{ Keys map[string][]string }
	// RemoverKeepMsg keeps every leftover and finishes.
	RemoverKeepMsg struct{}
	// RemoverCloseMsg closes the flow.
	RemoverCloseMsg struct{}
	// RemoverUndoMsg puts back what the flow removed (after a preview).
	RemoverUndoMsg struct{}
	// RemoverBatchMsg uninstalls several programs (after a preview).
	RemoverBatchMsg struct {
		Programs []core.RemoverProgram
		Quiet    bool
	}
	// RemoverBatchReviewMsg opens the review of a finished batch.
	RemoverBatchReviewMsg struct{}
	// RemoverBatchDoneMsg forgets a finished batch.
	RemoverBatchDoneMsg struct{}
	// RemoverRestoreMsg restores a session or some of its items.
	RemoverRestoreMsg struct {
		Session string
		Only    []int
		Name    string
	}
	// RemoverDeleteSessionMsg deletes a session for good.
	RemoverDeleteSessionMsg struct{ Session, Name string }
	// RemoverEmptyMsg empties the quarantine.
	RemoverEmptyMsg struct{}
	// RemoverSettingsMsg saves the settings.
	RemoverSettingsMsg struct {
		Settings core.RemoverSettings
		Note     string
	}
	// Watched installs.
	RemoverWatchStartMsg  struct{ Name string }
	RemoverWatchStopMsg   struct{ ID string }
	RemoverWatchCancelMsg struct{ ID string }
	RemoverTraceScanMsg   struct{ ID, Name string }
	RemoverTraceDeleteMsg struct{ ID, Name string }
	// RemoverClearHistoryMsg clears the history.
	RemoverClearHistoryMsg struct{}
	// RemoverLoadMsg reads a tab's data: "quarantine", "watch" or
	// "history".
	RemoverLoadMsg struct{ What string }
)

// ---- shared helpers ------------------------------------------------------------

// MB is StellarHub's size: whole MB under 1 GB, else "1.2 GB".
func MB(n int64) string {
	switch {
	case n <= 0:
		return "—"
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n < 1<<20:
		return "<1 MB"
	}
	return fmt.Sprintf("%d MB", n>>20)
}

// shortDate is StellarHub's date: "Mar 4, 2026".
func shortDate(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	return t.Format("Jan 2, 2006")
}

// programDate reads a program's install date (YYYY-MM-DD).
func programDate(p core.RemoverProgram) time.Time {
	t, err := time.ParseInLocation("2006-01-02", p.Date, time.Local)
	if err != nil {
		return time.Time{}
	}
	return t
}

// ModeName is StellarHub's name for a mode.
func ModeName(mode string) string {
	switch mode {
	case "normal":
		return "Normal"
	case "quiet", "silent":
		return "Silent"
	case "forced":
		return "Forced"
	case "batch":
		return "Batch"
	case "package":
		return "Package manager"
	}
	return mode
}

// LevelNames are the leftover search depths.
var LevelNames = map[string]string{"safe": "Safe", "moderate": "Moderate", "advanced": "Advanced"}

// Levels in order.
var Levels = []string{"safe", "moderate", "advanced"}

// LevelHint is StellarHub's description of a depth.
var LevelHint = map[string]string{
	"safe":     "Only what surely belongs to the program: its folder, shortcuts and keys with its name.",
	"moderate": "Searches folders, shortcuts, registry, tasks, services and firewall. Recommended.",
	"advanced": "Also checks file types, COM components, PATH and the installer registry. A deeper review.",
}

// LeftoverTypes are the review's groups, in StellarHub's order.
var LeftoverTypes = []struct{ ID, Label string }{
	{"folder", "Folders"}, {"shortcut", "Shortcuts"}, {"plugin", "Audio plugins"}, {"reg", "Registry"},
	{"task", "Scheduled tasks"}, {"service", "Services"}, {"firewall", "Firewall rules"}, {"assoc", "File types"},
	{"path", "PATH variable"}, {"personal", "Your data"},
}

var (
	rePlugin = regexp.MustCompile(`(?i)[\\/](vst3?|vstplugins|clap|aax|lv2|ladspa|steinberg[\\/]vstplugins)[\\/]|\.(vst3|clap|aaxplugin|lv2)$`)
	reAssoc  = regexp.MustCompile(`(?i)\\classes\\[^\\]*\.[a-z0-9]+|\\classes\\clsid`)
)

// LeftoverType is the group a leftover is shown in (StellarHub's typeOf).
func LeftoverType(l core.Leftover) string {
	if l.Personal {
		return "personal"
	}
	t := strings.ToLower(l.Target)
	switch l.Kind {
	case "file", "folder":
		switch {
		case l.Kind == "file" && (strings.HasSuffix(t, ".lnk") || strings.HasSuffix(t, ".url") || strings.HasSuffix(t, ".desktop")):
			return "shortcut"
		case rePlugin.MatchString(t):
			return "plugin"
		}
		return "folder"
	case "regkey", "regvalue":
		if reAssoc.MatchString(t) {
			return "assoc"
		}
		return "reg"
	case "service":
		return "service"
	case "task":
		return "task"
	case "fwrule":
		return "firewall"
	case "envpath":
		return "path"
	}
	return "reg"
}

// flowItem is a leftover in the review, with the search it came from.
type flowItem struct {
	key  string
	item core.Leftover
	typ  string
}

func (f flowItem) id() string { return f.key + "#" + f.item.ID }

// flowItems are the flow's leftovers in review order: by group, then
// what can be removed first and the surest first.
func flowItems(f *RemoverFlow) []flowItem {
	var all []flowItem
	for _, sc := range f.Scans {
		for _, it := range sc.Items {
			all = append(all, flowItem{key: sc.Key, item: it, typ: LeftoverType(it)})
		}
	}
	var out []flowItem
	for _, g := range LeftoverTypes {
		var grp []flowItem
		for _, x := range all {
			if x.typ == g.ID {
				grp = append(grp, x)
			}
		}
		for i := 1; i < len(grp); i++ {
			for j := i; j > 0 && less(grp[j], grp[j-1]); j-- {
				grp[j], grp[j-1] = grp[j-1], grp[j]
			}
		}
		out = append(out, grp...)
	}
	return out
}

func less(a, b flowItem) bool {
	ab, bb := a.item.Blocked != "", b.item.Blocked != ""
	if ab != bb {
		return !ab
	}
	return a.item.Score > b.item.Score
}

func typeLabel(id string) string {
	for _, g := range LeftoverTypes {
		if g.ID == id {
			return g.Label
		}
	}
	return id
}

// confBar is a confidence from 0 to 100 as a short bar.
func confBar(t theme.Theme, c int) string {
	n := (c + 10) / 20
	bar := strings.Repeat("■", n) + strings.Repeat("·", 5-n)
	st := t.Subtle
	switch {
	case c >= 80:
		st = t.Success
	case c >= 50:
		st = t.Warning
	}
	return st.Render(bar) + " " + t.Muted.Render(fmt.Sprintf("%3d", c))
}

// stallText is how long an uninstaller has done nothing.
func stallText(s int) string {
	if s < 60 {
		return fmt.Sprintf("%d s", s)
	}
	m := s / 60
	if m == 1 {
		return "1 minute"
	}
	return fmt.Sprintf("%d minutes", m)
}

func rplural(n int, one, many string) string {
	if n == 1 {
		return strings.ReplaceAll(one, "{n}", "1")
	}
	return strings.ReplaceAll(many, "{n}", fmt.Sprint(n))
}

func removerUnavailable(ctx Context, head string, w int) string {
	return head + components.ErrorState{Title: "Program Remover is unavailable", Summary: "ATLAS couldn't find a folder to keep its data in."}.Render(ctx.Theme, w)
}
