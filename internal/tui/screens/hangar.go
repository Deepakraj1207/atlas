package screens

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/hangar"
	"github.com/deepakraj1207/atlas/internal/tui/components"
)

// App Hangar (StellarHub's hangar.js): Catalog, Kits, Queue and History.

// HgQueueRow is one app in the install queue.
type HgQueueRow struct {
	A           core.HangarApp
	St          string // queued, down, inst, done, skip, fail, cancel
	P           float64
	MB          float64
	Wait        bool
	Msg         string
	Last        string
	Info        *core.UpdFailInfo
	Run         string
	O           core.HangarOpts
	Interactive bool
	CancelAfter bool
	Told        bool
}

// Active: waiting or installing.
func (q HgQueueRow) Active() bool { return q.St == "queued" || q.St == "down" || q.St == "inst" }

// HangarView is App Hangar's data.
type HangarView struct {
	Available bool
	Status    core.HangarStatus
	// StatusKnown: Status has been read.
	StatusKnown bool

	Inst     map[string]bool
	InstAt   time.Time
	Scanned  bool
	Scanning bool
	ScanErr  string

	Sel     []core.HangarApp
	SelUndo []core.HangarApp
	Opts    core.HangarOpts
	Kits    []core.HangarKit
	KitUndo *core.HangarKit
	// Imported is the kit an import just saved (Kits opens it to choose
	// its apps).
	Imported string

	Search    core.HangarSearch
	Searching string // the query being searched
	SearchErr string

	Queue    []HgQueueRow
	QRunning bool
	QPaused  bool
	Reboot   bool

	Hist       []core.HangarRun
	HistLoaded bool
	HistUndo   []core.HangarRun
}

// IsSel says whether an app is selected.
func (v HangarView) IsSel(id string) bool {
	for _, a := range v.Sel {
		if a.ID == id {
			return true
		}
	}
	return false
}

// Skipped: installed, and installed apps are skipped.
func (v HangarView) Skipped(id string) bool { return v.Opts.Skip && v.Inst[id] }

// ToInstall is what Install would install from a list.
func (v HangarView) ToInstall(list []core.HangarApp) []core.HangarApp {
	var out []core.HangarApp
	for _, a := range list {
		if !v.Skipped(a.ID) {
			out = append(out, a)
		}
	}
	return out
}

// InQueue: the app is waiting or installing.
func (v HangarView) InQueue(id string) bool {
	for _, q := range v.Queue {
		if q.A.ID == id && q.Active() {
			return true
		}
	}
	return false
}

// HgCounts counts the queue's rows by state ("run" is down or inst).
func HgCounts(q []HgQueueRow) map[string]int {
	c := map[string]int{}
	for _, r := range q {
		if r.St == "down" || r.St == "inst" {
			c["run"]++
		} else {
			c[r.St]++
		}
	}
	return c
}

// CatalogInstalled counts the catalog's apps that are installed.
func (v HangarView) CatalogInstalled() int {
	n := 0
	for _, a := range hangar.Catalog {
		if v.Inst[a.ID] {
			n++
		}
	}
	return n
}

// Messages to App Hangar's controller.
type (
	// HgLoadMsg: a tab was shown.
	HgLoadMsg struct{}
	// HgScanMsg checks again what is installed.
	HgScanMsg struct{}
	// HgSelectMsg adds apps to the selection or takes them out; Say is
	// what the status line says.
	HgSelectMsg struct {
		Apps []core.HangarApp
		On   bool
		Say  string
	}
	// HgClearSelMsg empties the selection (u undoes it).
	HgClearSelMsg struct{}
	// HgUndoMsg undoes the last clear or delete: "sel", "kit" or "hist".
	HgUndoMsg struct{ What string }
	// HgOptsMsg changes the install options.
	HgOptsMsg struct{ Opts core.HangarOpts }
	// HgSearchMsg searches winget.
	HgSearchMsg struct{ Q string }
	// HgEnqueueMsg queues apps (sent after the preview). FromSel takes
	// them out of the selection.
	HgEnqueueMsg struct {
		Apps    []core.HangarApp
		Opts    core.HangarOpts
		FromSel bool
	}
	// HgQueueMsg pauses, resumes, cancels, clears, retries ("retry" one,
	// "retryall"), opens an installer or removes a queued app.
	HgQueueMsg struct {
		Action string
		Index  int
	}
	// HgKitSaveMsg saves apps as a kit.
	HgKitSaveMsg struct {
		Name string
		Apps []core.HangarApp
	}
	// HgKitDeleteMsg deletes one of the user's kits.
	HgKitDeleteMsg struct{ ID string }
	// HgKitExportMsg saves a kit as a file.
	HgKitExportMsg struct{ Kit core.HangarKit }
	// HgKitImportMsg imports a share code or a kit file's path.
	HgKitImportMsg struct{ Text string }
	// HgHistClearMsg empties the history (u undoes it).
	HgHistClearMsg struct{}
)

// hgTypedMsg comes back a moment after typing in the search: still the
// same query, winget is searched.
type hgTypedMsg struct{ q string }

// HgPlural picks one or many; many has a %d for n.
func HgPlural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return fmt.Sprintf(many, n)
}

func nApps(n int) string { return HgPlural(n, "1 app", "%d apps") }

// scopeText says for whom apps install.
func scopeText(scope string) string {
	switch scope {
	case "machine":
		return "For everyone on this PC."
	case "user":
		return "Only for your account."
	}
	return "Each app installs the way it prefers."
}

// HangarInstallPlan previews installing apps: silently, one after another.
func HangarInstallPlan(list []core.HangarApp, skipped int, o core.HangarOpts, admin bool) core.ActionPlan {
	what := "They install silently, one after another, with winget. Some installers close the app they replace, and Windows may ask for permission on some of them. " + scopeText(o.Scope)
	if skipped > 0 {
		what += " " + HgPlural(skipped, "1 is already installed and will be skipped.", "%d are already installed and will be skipped.")
	}
	if o.Scope == "machine" && !admin {
		what += " Windows may ask for permission on each app. Open ATLAS as administrator to avoid it."
	}
	var changes, tech []string
	for i, a := range list {
		if i == 12 {
			changes = append(changes, fmt.Sprintf("and %d more", len(list)-12))
			break
		}
		changes = append(changes, a.Name+" is installed")
		tech = append(tech, "winget "+strings.Join(hangar.InstallArgs(a, o, false, true), " "))
	}
	return core.ActionPlan{Title: HgPlural(len(list), "Install 1 app", "Install %d apps"), WhatHappens: what,
		Why: "You picked these in App Hangar.", WhatChanges: changes,
		Safety:     "Each app downloads from its publisher through winget. Nothing else is touched.",
		Reversible: "Yes: remove any of them in Program Remover.", Technical: tech, Available: true}
}

// hgInstall previews installing a list; Enter queues it.
func hgInstall(ctx Context, list []core.HangarApp, fromSel bool) tea.Cmd {
	d := ctx.Data.Hangar
	if !d.Status.Winget && d.StatusKnown {
		return send(StatusMsg{Status: components.Status{Text: "winget isn't available on this PC.", Kind: components.StatusError}})
	}
	var todo []core.HangarApp
	skipped := 0
	for _, a := range list {
		switch {
		case d.Skipped(a.ID):
			skipped++
		case !d.InQueue(a.ID):
			todo = append(todo, a)
		}
	}
	if len(todo) == 0 {
		text := "Pick at least one app."
		switch {
		case skipped > 0:
			text = "Everything you picked is already installed."
		case len(list) > 0:
			text = "Those apps are already in the queue."
		}
		return status(text)
	}
	return send(ShowActionPreviewMsg{Plan: HangarInstallPlan(todo, skipped, d.Opts, d.Status.Admin),
		Confirm: HgEnqueueMsg{Apps: list, Opts: d.Opts, FromSel: fromSel}})
}

// hgState is a queue row's state, StellarHub's qStateText.
func hgState(q HgQueueRow) string {
	switch q.St {
	case "queued":
		return "Waiting"
	case "down":
		if q.Wait {
			return "Waiting for another installation to finish…"
		}
		if q.MB > 0 {
			return fmt.Sprintf("Downloading, %s of %s", UpdMB(q.MB*q.P), UpdMB(q.MB))
		}
		if q.P > 0 {
			return fmt.Sprintf("Downloading, %.0f%%", q.P*100)
		}
		return "Getting ready…"
	case "inst":
		if q.CancelAfter {
			return "Installing; will stop when it finishes"
		}
		return "Installing…"
	case "done":
		return firstNonEmptyS(q.Msg, "Installed")
	case "skip":
		return firstNonEmptyS(q.Msg, "Already installed")
	case "fail":
		return firstNonEmptyS(q.Msg, "Error")
	case "cancel":
		return "Cancelled"
	}
	return q.St
}

// HgProgress is the queue's overall progress: each app counts the same.
func HgProgress(q []HgQueueRow) float64 {
	n, got := 0, 0.0
	for _, r := range q {
		if r.St == "cancel" || r.St == "skip" {
			continue
		}
		n++
		switch r.St {
		case "done", "fail":
			got++
		case "down":
			got += r.P * .8
		case "inst":
			got += .9
		}
	}
	if n == 0 {
		if len(q) > 0 {
			return 1
		}
		return 0
	}
	return got / float64(n)
}

// ---- the kit name box -------------------------------------------------------------

// kitNamer asks a kit's name before saving apps as a kit.
type kitNamer struct {
	in   textinput.Model
	apps []core.HangarApp
	open bool
}

func newKitNamer() kitNamer {
	in := textinput.New()
	in.Prompt = ""
	in.CharLimit = 60
	in.Cursor.SetMode(cursor.CursorStatic)
	return kitNamer{in: in}
}

// start opens the box for apps.
func (k *kitNamer) start(apps []core.HangarApp) tea.Cmd {
	if len(apps) == 0 {
		return status("Pick at least one app.")
	}
	k.apps, k.open = apps, true
	k.in.SetValue("My kit")
	k.in.CursorEnd()
	return k.in.Focus()
}

// update handles a key while the box is open.
func (k *kitNamer) update(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "esc":
		k.open = false
		k.in.Blur()
		return nil
	case "enter":
		k.open = false
		k.in.Blur()
		name := strings.TrimSpace(k.in.Value())
		if name == "" {
			name = "My kit"
		}
		return send(HgKitSaveMsg{Name: name, Apps: k.apps})
	}
	var cmd tea.Cmd
	k.in, cmd = k.in.Update(msg)
	return cmd
}

func (k *kitNamer) view(ctx Context, w int) []string {
	t := ctx.Theme
	lines := []string{t.Strong.Render("Save as a kit"),
		t.Muted.Render(components.Truncate(HgPlural(len(k.apps), "1 app.", "%d apps.")+" You can share the kit as a file or a code, or install it again later.", w)),
		"", t.Subtle.Render("Kit name  ") + k.in.View(), "", t.Subtle.Render("Enter saves · Esc cancels")}
	return lines
}

// ---- small shared pieces ----------------------------------------------------------

// foldText lower-cases and drops common accents, for matching.
var foldText = strings.NewReplacer("á", "a", "à", "a", "ä", "a", "â", "a", "é", "e", "è", "e", "ë", "e", "ê", "e",
	"í", "i", "ï", "i", "î", "i", "ó", "o", "ö", "o", "ô", "o", "ú", "u", "ü", "u", "û", "u", "ñ", "n", "ç", "c")

func fold(s string) string { return foldText.Replace(strings.ToLower(s)) }

// hgDate is a day as StellarHub writes it in the kits and history.
func hgDate(t time.Time) string { return t.Local().Format("Jan 2, 2006") }
