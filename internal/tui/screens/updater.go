package screens

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/components"
	"github.com/deepakraj1207/atlas/internal/updater"
)

// Program Updater (StellarHub's updater.js): Overview, Apps, Windows,
// Store, Components, Development and Schedule.

// UpdCats are the Overview's groups, in StellarHub's order.
var UpdCats = []string{"security", "apps", "windows", "store", "runtimes", "dev"}

// UpdCatInfo names a group, what its Update button says and its tab.
var UpdCatInfo = map[string]struct{ Name, Lower, Update, Tab string }{
	"security": {"Security", "security", "Update security", "Windows"},
	"apps":     {"Apps", "apps", "Update apps", "Programs"},
	"windows":  {"Windows", "Windows", "Update Windows", "Windows"},
	"store":    {"Store", "store", "Update the Store", "Store"},
	"runtimes": {"Components", "components", "Update components", "Components"},
	"dev":      {"Development", "development", "Update development", "Development"},
}

// UpdQueueRow is one update in the install queue.
type UpdQueueRow struct {
	It          core.UpdItem
	St          string // queued, down, inst, done, fail, cancel, admin
	P           float64
	MB          float64
	Wait        bool
	Msg         string
	Last        string
	Info        *core.UpdFailInfo
	Interactive bool
	CancelAfter bool
	Told        bool
}

// UpdaterView is Program Updater's data.
type UpdaterView struct {
	Available bool
	Status    core.UpdaterStatus

	Apps         *core.AppsScan
	AppsCached   bool
	AppsScanning bool
	AppsErr      string
	Win          *core.WinScan
	WinCached    bool
	WinScanning  bool
	WinErr       string
	Dev          *core.DevScan
	DevCached    bool
	DevScanning  bool
	DevErr       string
	Prog         map[string]string
	WinPct       float64
	Checking     bool

	Items   []core.UpdItem
	Done    map[string]bool
	Ignored map[string]string
	Pinning map[string]bool
	Notes   map[string]*core.UpdNotes

	Queue    []UpdQueueRow
	QRunning bool
	QPaused  bool
	Reboot   bool

	StoreAuto *core.StoreAuto
	Schedule  core.UpdSchedule
	// AutoRuns are the scheduled routine's latest runs.
	AutoRuns []core.RunEntry
}

// SetItems combines the apps and Windows results, StellarHub's setItems:
// Defender's signatures come first when Defender protects the PC.
func (v *UpdaterView) SetItems() {
	var items []core.UpdItem
	if v.Win != nil && v.Win.Defender.On && v.Status.Windows {
		var notes []string
		if !v.Win.Defender.SigDate.IsZero() {
			notes = []string{"Last updated on " + v.Win.Defender.SigDate.Format("Jan 2, 2006") + "."}
		}
		items = append(items, core.UpdItem{ID: "defender", Kind: "defender", Cat: "security", Name: "Microsoft Defender signatures",
			Pub: "Microsoft", From: v.Win.Defender.Sig, To: "latest", MB: -1, Notes: notes})
	}
	if v.Apps != nil {
		items = append(items, v.Apps.Items...)
	}
	if v.Win != nil {
		items = append(items, v.Win.Updates...)
	}
	v.Items = items
	if v.Done == nil {
		v.Done = map[string]bool{}
	}
}

// Item finds an update by ID.
func (v UpdaterView) Item(id string) (core.UpdItem, bool) {
	for _, it := range v.Items {
		if it.ID == id {
			return it, true
		}
	}
	return core.UpdItem{}, false
}

// IsIgnored: the user ignores this version.
func (v UpdaterView) IsIgnored(it core.UpdItem) bool {
	ver, ok := v.Ignored[it.ID]
	return ok && ver == it.To
}

// Live: pending, not ignored and not pinned.
func (v UpdaterView) Live(it core.UpdItem) bool {
	return !v.Done[it.ID] && !v.IsIgnored(it) && !it.Pinned
}

// Pending are the updates waiting, without the optional ones.
func (v UpdaterView) Pending() []core.UpdItem {
	var out []core.UpdItem
	for _, it := range v.Items {
		if v.Live(it) && !it.Optional {
			out = append(out, it)
		}
	}
	return out
}

// PendingIn are a group's pending updates.
func (v UpdaterView) PendingIn(cat string) []core.UpdItem {
	var out []core.UpdItem
	for _, it := range v.Pending() {
		if it.Cat == cat {
			out = append(out, it)
		}
	}
	return out
}

// InQueue: the update waits or installs in the queue.
func (v UpdaterView) InQueue(id string) bool {
	for _, q := range v.Queue {
		if q.It.ID == id && (q.St == "queued" || q.St == "down" || q.St == "inst") {
			return true
		}
	}
	return false
}

// Messages from the tabs to the controller.
type (
	// UpdCheckMsg checks for updates: "all" (apps and Windows), "apps",
	// "win" or "dev".
	UpdCheckMsg struct{ What string }
	// UpdEnqueueMsg adds updates to the queue (after their preview).
	UpdEnqueueMsg struct{ Items []core.UpdItem }
	// UpdQueueMsg controls the queue: pause, resume, cancel, clear, retry,
	// open (the installer of a failed update).
	UpdQueueMsg struct {
		Action string
		Index  int
	}
	UpdNotesMsg struct{ ID string }
	UpdPinMsg   struct {
		ID  string
		Pin bool
	}
	UpdIgnoreMsg struct {
		ID, Version string
		Ignore      bool
	}
	UpdPauseMsg     struct{ Weeks int }
	UpdStoreAutoMsg struct{ On bool }
	UpdScheduleMsg  struct{ S core.UpdSchedule }
	// UpdLoadMsg asks for the Store setting and the scheduled runs.
	UpdLoadMsg struct{}
)

// UpdaterUI is what the tabs share: the selection and open notes.
type UpdaterUI struct {
	Sel   map[string]bool
	Open  map[string]bool
	weeks int
}

// NewUpdaterUI creates the shared state.
func NewUpdaterUI() *UpdaterUI {
	return &UpdaterUI{Sel: map[string]bool{}, Open: map[string]bool{}, weeks: 1}
}

// Selected are the selected updates still live, in list order.
func (u *UpdaterUI) Selected(d UpdaterView) []core.UpdItem {
	var out []core.UpdItem
	for _, it := range d.Items {
		if u.Sel[it.ID] && d.Live(it) {
			out = append(out, it)
		}
	}
	return out
}

func (u *UpdaterUI) toggle(d UpdaterView, it core.UpdItem) string {
	switch {
	case d.Done[it.ID]:
		return "It's already updated."
	case d.InQueue(it.ID):
		return "It's already in the queue."
	}
	u.Sel[it.ID] = !u.Sel[it.ID]
	if !u.Sel[it.ID] {
		delete(u.Sel, it.ID)
	}
	return ""
}

// toggleGroup selects every live update of a list, or clears them all.
func (u *UpdaterUI) toggleGroup(d UpdaterView, list []core.UpdItem) {
	var live []core.UpdItem
	all := true
	for _, it := range list {
		if d.Live(it) && !d.InQueue(it.ID) {
			live = append(live, it)
			all = all && u.Sel[it.ID]
		}
	}
	for _, it := range live {
		if all {
			delete(u.Sel, it.ID)
		} else {
			u.Sel[it.ID] = true
		}
	}
}

// UpdMB is StellarHub's mb(): "—" when unknown.
func UpdMB(v float64) string {
	switch {
	case v < 0:
		return "—"
	case v >= 1024:
		return fmt.Sprintf("%.1f GB", v/1024)
	case v < 10:
		return fmt.Sprintf("%.1f MB", v)
	}
	return fmt.Sprintf("%.0f MB", v)
}

// UpdVersions is "from → to", "Unknown → to" or "to".
func UpdVersions(it core.UpdItem) string {
	to := updater.CleanVersion(it.To)
	switch {
	case it.UnknownVersion:
		return "Unknown → " + to
	case it.From != "":
		return updater.CleanVersion(it.From) + " → " + to
	}
	return to
}

// UpdAgo is StellarHub's ago().
func UpdAgo(now, t time.Time) string {
	if t.IsZero() {
		return "not yet"
	}
	s := now.Sub(t).Seconds()
	switch {
	case s < 60:
		return "a moment ago"
	case s < 3600:
		return fmt.Sprintf("%.0f min ago", s/60)
	case s < 86400:
		return fmt.Sprintf("%.0f h ago", s/3600)
	}
	d := int(s/86400 + .5)
	if d == 1 {
		return "1 day ago"
	}
	return fmt.Sprintf("%d days ago", d)
}

// updSub is a row's second line: publisher, KB, restart.
func updSub(it core.UpdItem) string {
	var p []string
	for _, x := range []string{it.Pub, it.KB} {
		if x != "" {
			p = append(p, x)
		}
	}
	if it.Reboot {
		p = append(p, "needs a restart")
	}
	return strings.Join(p, ", ")
}

// UpdatePlan previews installing updates: up to three at a time, open
// programs may close, Windows may ask for permission.
func UpdatePlan(title string, items []core.UpdItem, admin bool) core.ActionPlan {
	adm, reb := 0, false
	var changes, tech []string
	for i, it := range items {
		if it.Admin && !admin {
			adm++
		}
		reb = reb || it.Reboot
		if i < 8 {
			v := UpdVersions(it)
			if v == "" {
				v = firstNonEmptyS(it.KB, "the latest version")
			}
			if it.Kind == "pip" || it.Kind == "npm" {
				v = strings.Join(it.Pkgs, ", ")
			}
			changes = append(changes, updater.DisplayName(it.Name)+": "+v)
		}
		switch it.Kind {
		case "winget":
			tech = append(tech, "winget upgrade --id "+it.WID+" --exact --silent")
		case "wu":
			tech = append(tech, "Windows Update: "+firstNonEmptyS(it.KB, it.Name))
		case "defender":
			tech = append(tech, "Update-MpSignature")
		case "pip", "npm":
			tech = append(tech, updater.PkgCommand(it.Kind, it.Pkgs))
		}
	}
	if len(items) > 8 {
		changes = append(changes, fmt.Sprintf("and %d more", len(items)-8))
	}
	what := "It installs in the background. Open programs may close while they install and Windows may ask for permission."
	if len(items) > 1 {
		what = fmt.Sprintf("%d updates will be installed, up to three at a time. Open programs may close while they install and Windows may ask for permission on some of them.", len(items))
	}
	if reb {
		what += " Some need a restart at the end."
	}
	if adm > 0 {
		what += fmt.Sprintf(" %d need administrator rights: they wait in the queue until you open ATLAS as administrator.", adm)
	}
	return core.ActionPlan{Title: title, WhatHappens: what, Why: "New versions fix bugs and security problems.",
		WhatChanges: changes, Safety: "Each update comes from its publisher through winget, Windows Update, pip or npm. Nothing else is touched.",
		Reversible: "Updates can't be undone from ATLAS. An app's publisher may offer older versions.", Technical: tech, Available: true}
}

func firstNonEmptyS(v ...string) string {
	for _, x := range v {
		if x != "" {
			return x
		}
	}
	return ""
}

// PausePlan previews pausing or resuming Windows Update.
func PausePlan(weeks int) core.ActionPlan {
	if weeks == 0 {
		return core.ActionPlan{Title: "Resume Windows updates", WhatHappens: "Windows Update installs quality updates again.",
			Why: "Updates fix security problems.", WhatChanges: []string{"The pause set in Windows Update is removed."},
			Safety: "The same as Resume in Settings.", Reversible: "Yes: pause again.", Available: true,
			Technical: []string{`HKLM\` + `SOFTWARE\Microsoft\WindowsUpdate\UX\Settings: Pause* values removed`}}
	}
	w := plural(weeks, "1 week", fmt.Sprintf("%d weeks", weeks))
	return core.ActionPlan{Title: "Pause Windows updates for " + w,
		WhatHappens: "Windows won't install quality updates during this time. It's the same as pausing in Settings.",
		Why:         "To keep the PC as it is for a while, for example before a deadline.",
		WhatChanges: []string{"Windows Update is paused for " + w + ".", "Antivirus signatures and critical patches still install."},
		Safety:      "Updates resume on their own when the pause ends.", Reversible: "Yes: press p to resume now.", Available: true,
		Technical: []string{`HKLM\` + `SOFTWARE\Microsoft\WindowsUpdate\UX\Settings: PauseUpdatesExpiryTime and the other Pause* values`}}
}

// StoreAutoPlan previews turning the Store's automatic updates on or off.
func StoreAutoPlan(on bool) core.ActionPlan {
	if on {
		return core.ActionPlan{Title: "Turn on Store automatic updates", WhatHappens: "The Store installs new versions on its own when the PC is idle.",
			Why: "Store apps stay up to date without you.", WhatChanges: []string{"The AutoDownload policy is removed."},
			Safety: "The Store's own setting.", Reversible: "Yes: turn it off again.", Available: true,
			Technical: []string{`HKLM\` + `SOFTWARE\Policies\Microsoft\WindowsStore: AutoDownload removed`}}
	}
	return core.ActionPlan{Title: "Turn off Store automatic updates", WhatHappens: "The Store no longer updates apps on its own. You update them here.",
		Why: "To choose when Store apps change.", WhatChanges: []string{"A policy stops the Store's automatic downloads."},
		Safety: "Store apps keep working; they just don't update on their own.", Reversible: "Yes: turn it on again.", Available: true,
		Technical: []string{`HKLM\` + `SOFTWARE\Policies\Microsoft\WindowsStore: AutoDownload = 2`}}
}

// sortItems orders a list by name, version or size, or keeps it as found.
func sortItems(l []core.UpdItem, by string) []core.UpdItem {
	out := append([]core.UpdItem(nil), l...)
	switch by {
	case "name":
		sort.SliceStable(out, func(i, j int) bool {
			return strings.ToLower(updater.DisplayName(out[i].Name)) < strings.ToLower(updater.DisplayName(out[j].Name))
		})
	case "version":
		sort.SliceStable(out, func(i, j int) bool { return updater.CleanVersion(out[i].To) < updater.CleanVersion(out[j].To) })
	case "size":
		sort.SliceStable(out, func(i, j int) bool { return out[i].MB > out[j].MB })
	}
	return out
}

// UpdDays are the weekdays, Monday first.
var UpdDays = []string{"Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday"}

// NextRun is StellarHub's nextRun(): when the schedule runs next.
func NextRun(s core.UpdSchedule, now time.Time) time.Time {
	d := time.Date(now.Year(), now.Month(), now.Day(), s.From, 0, 0, 0, now.Location())
	switch s.Freq {
	case "day":
		if !d.After(now) {
			d = d.AddDate(0, 0, 1)
		}
	case "week":
		want := (s.Day + 1) % 7 // 0 is Monday; Go's Sunday is 0
		d = d.AddDate(0, 0, (want-int(d.Weekday())+7)%7)
		if !d.After(now) {
			d = d.AddDate(0, 0, 7)
		}
	default:
		d = time.Date(now.Year(), now.Month(), 1, s.From, 0, 0, 0, now.Location())
		if !d.After(now) {
			d = d.AddDate(0, 1, 0)
		}
	}
	return d
}

// joinAnd is "a, b and c".
func joinAnd(l []string) string {
	switch len(l) {
	case 0:
		return ""
	case 1:
		return l[0]
	}
	return strings.Join(l[:len(l)-1], ", ") + " and " + l[len(l)-1]
}

// qStateText is a queue row's state, StellarHub's qStateText.
func qStateText(q UpdQueueRow) string {
	switch q.St {
	case "queued":
		return "Queued"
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
		return "Downloading…"
	case "inst":
		if q.CancelAfter {
			return "Installing; will stop when it finishes"
		}
		return "Installing…"
	case "done":
		if q.Msg != "" {
			return q.Msg
		}
		if q.It.To != "" && q.It.To != "latest" && q.It.Kind != "wu" {
			return "Installed, version " + updater.CleanVersion(q.It.To)
		}
		return "Installed"
	case "fail":
		if q.Info != nil {
			return strings.TrimSpace(q.Info.Msg + " " + q.Info.Hint)
		}
		return firstNonEmptyS(q.Msg, "Error")
	case "cancel":
		return "Cancelled"
	case "admin":
		return "Needs administrator rights"
	}
	return q.St
}

// QProgress is the queue's overall progress, weighted by size.
func QProgress(q []UpdQueueRow) float64 {
	tot, got := 0.0, 0.0
	for _, r := range q {
		if r.St == "cancel" {
			continue
		}
		w := r.MB
		if w <= 0 {
			w = r.It.MB
		}
		if w <= 0 {
			w = 50
		}
		tot += w
		switch r.St {
		case "done":
			got += w
		case "down":
			got += w * r.P * .8
		case "inst":
			got += w * .9
		}
	}
	if tot == 0 {
		return 0
	}
	return got / tot
}

// updHint lists keys.
func updHint(pairs ...string) []components.KeyHint {
	var h []components.KeyHint
	for i := 0; i+1 < len(pairs); i += 2 {
		h = append(h, components.KeyHint{Key: pairs[i], Desc: pairs[i+1]})
	}
	return h
}
