package screens

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/components"
	"github.com/deepakraj1207/atlas/internal/tui/nav"
	"github.com/deepakraj1207/atlas/internal/tui/theme"
)

// Settings › Backups and restore (StellarHub's ui/js/backups.js, GPL-3.0):
// Windows restore points and System Protection on top, then the restore
// points, then ATLAS's own backups (Super Optimizer, Driver Updater, the
// Program Remover quarantine), then the settings backup.

// BackupsView is what the tab shows.
type BackupsView struct {
	Available bool
	// Status is nil until System Protection has been read.
	Status *core.BackupStatus
	Own    *core.OwnBackups
	// Job is the operation running (one at a time); nil when idle.
	Job *BackupJob
	// Msg is the last failure, shown in the card (StellarHub's .bk-msg).
	Msg string
}

// BackupJob is a running operation and how far it is.
type BackupJob struct {
	Kind    string // create, protect, delete, own
	Label   string
	Frac    float64
	Text    string
	Started time.Time
	// Slow steps (a restore point) show the time so far until the last step.
	Slow bool
}

// Messages of Settings › Backups.
type (
	// BackupsRefreshMsg reads everything again.
	BackupsRefreshMsg struct{}
	// CreateRestorePointMsg creates a restore point (after its preview).
	CreateRestorePointMsg struct{ Name string }
	// ProtectDriveMsg turns System Protection on, or changes its space.
	ProtectDriveMsg struct {
		Drive  string
		Pct    int
		Resize bool
	}
	// DeleteRestorePointMsg deletes one restore point.
	DeleteRestorePointMsg struct {
		Seq    int
		Shadow string
	}
	// DeleteOwnBackupsMsg sends ATLAS backups to the Recycle Bin.
	DeleteOwnBackupsMsg struct{ IDs []string }
	// OpenBackupMsg shows a backup in the file manager.
	OpenBackupMsg struct{ Path string }
)

// backupsOld is when a backup counts as old ("Delete old ones").
const backupsOld = 30 * 24 * time.Hour

// Backups is the Settings › Backups tab.
type Backups struct {
	cursor int
	// createOpen types the restore point's name; spaceOpen shows the space
	// control (always shown while protection is off).
	createOpen, spaceOpen bool
	in                    textinput.Model
	pct                   int
	pctSet                bool
	showAll               map[string]bool
	// spaceShown is set while drawing: the space control is on screen.
	spaceShown bool
}

// NewBackups creates the tab.
func NewBackups() *Backups {
	in := textinput.New()
	in.Prompt = ""
	in.CharLimit = 100
	in.Placeholder = "Name, for example: Before installing a game"
	in.Cursor.SetMode(cursor.CursorStatic)
	return &Backups{in: in, pct: 10, showAll: map[string]bool{}}
}

// SelfScrolling: the tab keeps the focused row on screen.
func (b *Backups) SelfScrolling() bool { return true }

// CapturesInput while the name is typed.
func (b *Backups) CapturesInput() bool { return b.createOpen }

// HandlesBack: Esc closes the name field or the space control.
func (b *Backups) HandlesBack(Context) bool { return b.createOpen || b.spaceOpen }

// CapturesArrows while the space control is open (e) and focused: ←/→
// change it. Otherwise they switch tabs as everywhere.
func (b *Backups) CapturesArrows() bool { return b.cursor == 0 && b.spaceOpen && b.spaceShown }

// heroState is the card's state: admin (needs administrator mode), policy,
// services, off, on, or unsupported.
func heroState(st *core.BackupStatus) string {
	switch {
	case !st.Supported:
		return "unsupported"
	case !st.Admin:
		return "admin"
	case st.Policy:
		return "policy"
	case len(st.ServicesOff()) > 0:
		return "services"
	}
	if d := st.SystemDriveRow(); d != nil && d.Enabled != nil && !*d.Enabled {
		return "off"
	}
	return "on"
}

// bkRow is one row the cursor moves through.
type bkRow struct {
	kind   string // hero, point, group, own, more, export
	point  *core.RestorePoint
	group  string
	backup *core.OwnBackup
}

var bkGroups = []struct{ key, name, desc string }{
	{"optimizer", "Super Optimizer", "Registry entries and service settings saved before each change."},
	{"drivers", "Driver Updater", "Copies of your manufacturer drivers."},
	{"quarantine", "Program Remover quarantine", "Leftovers removed with programs, kept so you can put them back."},
}

func groupItems(o *core.OwnBackups, key string) []core.OwnBackup {
	if o == nil {
		return nil
	}
	switch key {
	case "optimizer":
		return o.Optimizer
	case "drivers":
		return o.Drivers
	}
	return o.Quarantine
}

func (b *Backups) rows(v BackupsView) []bkRow {
	rows := []bkRow{{kind: "hero"}}
	if st := v.Status; st != nil && st.Supported && st.Admin && st.Error == "" {
		for i := range st.Points {
			rows = append(rows, bkRow{kind: "point", point: &st.Points[i]})
		}
	}
	if v.Own != nil {
		for _, g := range bkGroups {
			items := groupItems(v.Own, g.key)
			rows = append(rows, bkRow{kind: "group", group: g.key})
			shown := items
			if !b.showAll[g.key] && len(items) > 3 {
				shown = items[:3]
			}
			for i := range shown {
				rows = append(rows, bkRow{kind: "own", group: g.key, backup: &shown[i]})
			}
			if len(shown) < len(items) {
				rows = append(rows, bkRow{kind: "more", group: g.key})
			}
		}
	}
	return append(rows, bkRow{kind: "export"})
}

func oldOnes(items []core.OwnBackup, now time.Time) []core.OwnBackup {
	var out []core.OwnBackup
	for _, it := range items {
		if !it.At.IsZero() && now.Sub(it.At) > backupsOld {
			out = append(out, it)
		}
	}
	return out
}

// Update handles keys.
func (b *Backups) Update(msg tea.Msg, ctx Context) (Screen, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return b, nil
	}
	v := ctx.Data.Backups
	k := key.String()
	if b.createOpen {
		switch k {
		case "enter":
			b.createOpen = false
			b.in.Blur()
			name := strings.TrimSpace(b.in.Value())
			return b, send(ShowActionPreviewMsg{Plan: CreatePointPlan(name, v.Status), Confirm: CreateRestorePointMsg{Name: name}})
		case "esc":
			b.createOpen = false
			b.in.Blur()
			return b, nil
		}
		var cmd tea.Cmd
		b.in, cmd = b.in.Update(key)
		return b, cmd
	}
	rows := b.rows(v)
	b.cursor = min(b.cursor, len(rows)-1)
	busy := v.Job != nil
	st := v.Status
	switch k {
	case "up", "k":
		b.cursor = max(b.cursor-1, 0)
		return b, nil
	case "down", "j":
		b.cursor = min(b.cursor+1, len(rows)-1)
		return b, nil
	case "home":
		b.cursor = 0
		return b, nil
	case "end":
		b.cursor = len(rows) - 1
		return b, nil
	case "s", "f5":
		if busy {
			return b, nil
		}
		return b, send(BackupsRefreshMsg{})
	case "esc":
		b.spaceOpen = false
		return b, nil
	}
	if st != nil && st.Supported {
		switch k {
		case "o":
			if b.cursor == 0 || rows[b.cursor].kind == "point" {
				return b, send(OpenToolMsg{Exe: "rstrui.exe", Name: "System Restore"})
			}
		case "c":
			if !busy && heroState(st) == "on" {
				b.openCreate()
				return b, nil
			}
		}
	}
	r := rows[b.cursor]
	switch r.kind {
	case "hero":
		return b, b.heroKey(k, ctx)
	case "point":
		if (k == "d" || k == "delete") && !busy {
			if !st.Admin {
				return b, adminStatus("to delete restore points.")
			}
			p := *r.point
			return b, send(ShowActionPreviewMsg{Plan: DeletePointPlan(p), Confirm: DeleteRestorePointMsg{Seq: p.Seq, Shadow: p.Shadow}})
		}
	case "group":
		items := groupItems(v.Own, r.group)
		if r.group == "quarantine" {
			if k == "enter" {
				return b, send(NavigateMsg{Section: nav.ProgramRemover, Tab: "Quarantine"})
			}
			return b, nil
		}
		if old := oldOnes(items, ctx.Now); k == "x" && len(old) > 0 && !busy {
			return b, send(ShowActionPreviewMsg{Plan: DeleteOwnPlan(old, true), Confirm: DeleteOwnBackupsMsg{IDs: ownIDs(old)}})
		}
	case "more":
		if k == "enter" {
			b.showAll[r.group] = true
		}
	case "own":
		it := *r.backup
		switch k {
		case "o":
			return b, send(OpenBackupMsg{Path: it.Path})
		case "enter":
			if it.Kind == core.OwnQuarantine {
				return b, send(NavigateMsg{Section: nav.ProgramRemover, Tab: "Quarantine"})
			}
		case "u":
			switch it.Kind {
			case core.OwnOptServices:
				return b, send(ShowActionPreviewMsg{Plan: UndoOwnPlan(it), Confirm: UndoServicesMsg{ID: it.BID}})
			case core.OwnOptRegistry:
				return b, send(ShowActionPreviewMsg{Plan: UndoOwnPlan(it), Confirm: UndoRegistryMsg{Backup: it.BID}})
			}
		case "d", "delete":
			if it.Kind != core.OwnQuarantine && !busy {
				return b, send(ShowActionPreviewMsg{Plan: DeleteOwnPlan([]core.OwnBackup{it}, false), Confirm: DeleteOwnBackupsMsg{IDs: []string{it.ID}}})
			}
		}
	case "export":
		if k == "enter" {
			return b, send(SettingsExportMsg{})
		}
		if k == "i" {
			return b, send(NavigateMsg{Section: nav.Settings, Tab: "Data"})
		}
	}
	return b, nil
}

func (b *Backups) openCreate() {
	b.createOpen, b.spaceOpen = true, false
	b.in.SetValue("")
	b.in.Focus()
	b.cursor = 0
}

// heroKey is the System Protection card: Enter is its main button.
func (b *Backups) heroKey(k string, ctx Context) tea.Cmd {
	v := ctx.Data.Backups
	st := v.Status
	if st == nil || !st.Supported || v.Job != nil {
		return nil
	}
	state := heroState(st)
	d := st.SystemDriveRow()
	drive := st.SystemDrive
	if d != nil {
		drive = d.Drive
	}
	b.syncPct(st)
	switch k {
	case "left", "h":
		if b.spaceOpen {
			b.pct = max(b.pct-1, 2)
		}
	case "right", "l":
		if b.spaceOpen {
			b.pct = min(b.pct+1, 30)
		}
	case "e":
		if state == "on" || state == "off" {
			b.spaceOpen, b.createOpen = !b.spaceOpen, false
		}
	case "enter":
		switch state {
		case "admin":
			return send(NavigateMsg{Section: nav.Settings, Tab: "Administrator"})
		case "services":
			return send(OpenToolMsg{Exe: "services.msc", Name: "Services"})
		case "off":
			return send(ShowActionPreviewMsg{Plan: ProtectPlan(drive, b.pct, d, false), Confirm: ProtectDriveMsg{Drive: drive, Pct: b.pct}})
		case "on":
			if b.spaceOpen {
				return send(ShowActionPreviewMsg{Plan: ProtectPlan(drive, b.pct, d, true), Confirm: ProtectDriveMsg{Drive: drive, Pct: b.pct, Resize: true}})
			}
			b.openCreate()
		}
	}
	return nil
}

// syncPct starts the space control at the drive's current share.
func (b *Backups) syncPct(st *core.BackupStatus) {
	if b.pctSet {
		return
	}
	if d := st.SystemDriveRow(); d != nil && d.MaxPct > 0 {
		b.pct = max(2, min(30, int(d.MaxPct+0.5)))
	}
	b.pctSet = true
}

// SpaceDone closes the space control after a change.
func (b *Backups) SpaceDone() { b.spaceOpen, b.pctSet = false, false }

func ownIDs(list []core.OwnBackup) []string {
	var out []string
	for _, b := range list {
		out = append(out, b.ID)
	}
	return out
}

// Hints are the keys for the focused row.
func (b *Backups) Hints(ctx Context) []components.KeyHint {
	if b.createOpen {
		return updHint("enter", "create", "esc", "cancel")
	}
	v := ctx.Data.Backups
	rows := b.rows(v)
	r := rows[min(b.cursor, len(rows)-1)]
	h := updHint("↑/↓", "choose")
	st := v.Status
	switch r.kind {
	case "hero":
		if st != nil && st.Supported {
			switch heroState(st) {
			case "admin":
				h = append(h, updHint("enter", "administrator mode")...)
			case "services":
				h = append(h, updHint("enter", "open Services")...)
			case "off":
				if b.spaceOpen {
					h = append(h, updHint("←/→", "space", "enter", "turn on protection", "esc", "done")...)
				} else {
					h = append(h, updHint("enter", "turn on protection", "e", "change space")...)
				}
			case "on":
				if b.spaceOpen {
					h = append(h, updHint("←/→", "space", "enter", "save space", "esc", "cancel")...)
				} else {
					h = append(h, updHint("enter", "create a restore point", "e", "change space")...)
				}
			}
			h = append(h, updHint("o", "System Restore")...)
		}
	case "point":
		h = append(h, updHint("d", "delete", "o", "System Restore")...)
	case "group":
		if r.group == "quarantine" {
			h = append(h, updHint("enter", "restore in Program Remover")...)
		} else if len(oldOnes(groupItems(v.Own, r.group), ctx.Now)) > 0 {
			h = append(h, updHint("x", "delete old ones")...)
		}
	case "more":
		h = append(h, updHint("enter", "show all")...)
	case "own":
		switch r.backup.Kind {
		case core.OwnOptServices, core.OwnOptRegistry:
			h = append(h, updHint("u", "undo these changes")...)
		case core.OwnQuarantine:
			h = append(h, updHint("enter", "restore in Program Remover")...)
		}
		h = append(h, updHint("o", "open folder")...)
		if r.backup.Kind != core.OwnQuarantine {
			h = append(h, updHint("d", "to the "+core.RecycleBinName())...)
		}
	case "export":
		h = append(h, updHint("enter", "export", "i", "import in Data")...)
	}
	return append(h, updHint("s", "refresh")...)
}

// spaceVisible: the space control is on screen.
func (b *Backups) spaceVisible(st *core.BackupStatus) bool {
	if st == nil || !st.Supported {
		return false
	}
	switch heroState(st) {
	case "off":
		return true
	case "on":
		return b.spaceOpen
	}
	return false
}

func bkDate(t time.Time) string {
	if t.IsZero() {
		return "–"
	}
	return t.Local().Format("2 Jan 2006, 15:04")
}

func bkSize(n int64) string {
	if n < 0 {
		return "–"
	}
	return humanBytes(n)
}

// PointTypeText is a restore point's type in words.
func PointTypeText(n int) string {
	switch n {
	case 0:
		return "Program installed"
	case 1:
		return "Program removed"
	case 6:
		return "Restore operation"
	case 7:
		return "Automatic"
	case 10:
		return "Driver installed"
	case 12:
		return "Settings changed"
	case 13:
		return "Cancelled operation"
	}
	return "Restore point"
}

// OwnText is a backup's title and line (StellarHub's itemText).
func OwnText(b core.OwnBackup) (string, string) {
	n := b.Count
	switch b.Kind {
	case core.OwnOptRegistry:
		if n == 1 {
			return "Registry cleanup", "1 registry entry"
		}
		return "Registry cleanup", fmt.Sprintf("%d registry entries", n)
	case core.OwnOptServices:
		if len(b.Sample) == 0 {
			return "Service changes", components.Plural(n, "service")
		}
		names := strings.Join(b.Sample, ", ")
		if n > len(b.Sample) {
			names += "…"
		}
		return "Service changes", components.Plural(n, "service") + ": " + names
	case core.OwnDriver:
		return "Driver backup", components.Plural(n, "driver")
	case core.OwnQuarantine:
		sub := components.Plural(n, "item")
		if b.Restored {
			sub += " · restored"
		}
		return firstOf(b.Program, "Program"), sub
	}
	return "Super Optimizer backup", b.Program
}

func (b *Backups) heroLines(ctx Context, w int) []string {
	t := ctx.Theme
	v := ctx.Data.Backups
	st := v.Status
	b.spaceShown = b.spaceVisible(st)
	if st == nil {
		return box(t, "System Protection", []string{t.Muted.Render("Reading System Protection…")}, w)
	}
	if !st.Supported {
		return box(t, "System Protection", []string{t.Muted.Render(components.Wrap("Restore points and System Protection are part of Windows. ATLAS's own backups are below.", w-4))}, w)
	}
	b.syncPct(st)
	d := st.SystemDriveRow()
	drive := st.SystemDrive
	if d != nil {
		drive = d.Drive
	}
	var title, text string
	tone := t.Warning
	var body []string
	switch heroState(st) {
	case "admin":
		title = "Restore points need administrator mode"
		text = "Windows only lets administrators see, create and delete restore points. The ATLAS backups below are available anyway."
	case "policy":
		title = "Turned off by a policy"
		text = core.RestoreReasonText("policy", "", "") + " Whoever manages this PC can turn it back on."
		tone = t.Danger
	case "services":
		title = "The Volume Shadow Copy service is disabled"
		text = "Restore points depend on it. In Services, set " + strings.Join(st.ServicesOff(), ", ") + " to Manual and come back."
		tone = t.Danger
	case "off":
		title = "System Protection is off for " + drive
		text = "Without it, Windows cannot create restore points, and ATLAS cannot make one before risky changes."
		tone = t.Danger
		body = b.spaceLines(ctx, d, w)
	default:
		title = "System Protection is on for " + drive
		tone = t.Success
		n := len(st.Points)
		switch {
		case st.Error != "":
			text = "Windows did not list the restore points: " + st.Error
		case n == 0:
			text = "There are no restore points yet. Create one before a big change."
		case n == 1:
			text = "1 restore point saved. The newest is from " + bkDate(st.Points[0].At) + "."
		default:
			text = fmt.Sprintf("%d restore points saved. The newest is from %s.", n, bkDate(st.Points[0].At))
		}
		if d != nil && d.Max > 0 {
			u := float64(max(d.Used, 0)) / float64(d.Max) * 100
			pct := ""
			if d.MaxPct >= 0 {
				pct = fmt.Sprintf("  %.0f%% of the drive", d.MaxPct)
			}
			body = append(body, meterBar(t, u, min(max(w-34, 10), 40), theme.ToneOK)+"  "+t.Muted.Render(bkSize(max(d.Used, 0))+" used of "+bkSize(d.Max)+pct))
		} else if d != nil && d.Max == 0 {
			body = append(body, t.Muted.Render("No space limit set."))
		}
		if b.spaceOpen {
			body = append(body, b.spaceLines(ctx, d, w)...)
		}
	}
	lines := []string{tone.Bold(true).Render(title)}
	for _, l := range wrapLines(text, w-4) {
		lines = append(lines, t.Muted.Render(l))
	}
	if len(body) > 0 {
		lines = append(lines, "")
		lines = append(lines, body...)
	}
	if b.createOpen {
		lines = append(lines, "", t.Accent.Render("Name: ")+b.in.View(), t.Subtle.Render("Enter creates it · Esc cancels · empty: “"+"ATLAS, manual restore point"+"”"))
	}
	if j := v.Job; j != nil {
		lines = append(lines, "", b.jobLine(ctx, j, w))
	} else if v.Msg != "" {
		lines = append(lines, "")
		for _, l := range wrapLines(v.Msg, w-4) {
			lines = append(lines, t.Warning.Render(l))
		}
	}
	if st.Admin {
		var others []string
		for _, x := range st.Drives {
			if x.System {
				continue
			}
			s := x.Drive + " "
			if x.Enabled != nil && *x.Enabled {
				s += t.Success.Render("Protected")
				if x.Max > 0 {
					s += t.Muted.Render(" " + bkSize(max(x.Used, 0)) + " used of " + bkSize(x.Max))
				}
			} else {
				s += t.Muted.Render("Not protected")
			}
			others = append(others, s)
		}
		if len(others) > 0 {
			lines = append(lines, "", strings.Join(others, t.Subtle.Render("  ·  ")))
		}
	}
	return box(t, "System Protection", lines, w)
}

func (b *Backups) spaceLines(ctx Context, d *core.ProtectedDrive, w int) []string {
	t := ctx.Theme
	val := fmt.Sprintf("%d%% of the drive", b.pct)
	if d != nil && d.Total > 0 {
		val += " · " + bkSize(d.Total*int64(b.pct)/100)
	}
	bar := meterBar(t, float64(b.pct-2)/28*100, min(max(w-40, 10), 30), theme.ToneOK)
	l, rr := "  ", "  "
	if b.spaceOpen {
		l, rr = t.Accent.Render("‹ "), t.Accent.Render(" ›")
	}
	out := []string{t.Body.Render("Space for restore points  ") + l + bar + rr + "  " + t.Strong.Render(val)}
	for _, l := range wrapLines("Windows deletes the oldest restore points when this space fills up. Between 5% and 10% is usually enough.", w-4) {
		out = append(out, t.Subtle.Render(l))
	}
	return out
}

func (b *Backups) jobLine(ctx Context, j *BackupJob, w int) string {
	t := ctx.Theme
	el := ctx.Now.Sub(j.Started)
	text := firstOf(j.Text, "Starting…")
	if j.Slow && j.Frac < .9 {
		text = fmt.Sprintf("Creating the restore point (%s). This can take a few minutes.", clock(el))
	}
	return meterBar(t, max(j.Frac, .04)*100, min(max(w-30, 10), 30), theme.ToneOK) + "  " + t.Muted.Render(components.Truncate(text, max(w-40, 20)))
}

// View draws the section.
func (b *Backups) View(ctx Context) string {
	return headed(ctx, "Settings", "Saved as soon as you change them", func(ctx Context) string {
		t := ctx.Theme
		w := ctx.Width()
		v := ctx.Data.Backups
		rows := b.rows(v)
		b.cursor = min(b.cursor, len(rows)-1)
		lines := []string{t.Heading.Render("Backups and restore")}
		for _, l := range wrapLines("Restore points take Windows back to an earlier moment. ATLAS also keeps its own copies before it changes anything.", w) {
			lines = append(lines, t.Muted.Render(l))
		}
		lines = append(lines, "")
		mark := func(i int) string {
			if i == b.cursor {
				return t.Accent.Render("› ")
			}
			return "  "
		}
		selStart, selEnd := 0, 0
		at := func(i int, f func()) {
			if i == b.cursor {
				selStart = len(lines)
			}
			f()
			if i == b.cursor {
				selEnd = len(lines)
			}
		}
		i := 0
		at(0, func() {
			hero := b.heroLines(ctx, w-2)
			for n, l := range hero {
				p := "  "
				if n == 0 {
					p = mark(0)
				}
				lines = append(lines, p+l)
			}
		})
		i++
		st := v.Status
		if st == nil || st.Supported {
			head := "Restore points"
			if st != nil && st.Admin && len(st.Points) > 0 {
				head += fmt.Sprintf(" %d", len(st.Points))
			}
			lines = append(lines, "", t.Heading.Render(head), t.Subtle.Render("Newest first. Deleting one leaves the others as they are."))
			switch {
			case st == nil:
				lines = append(lines, t.Muted.Render("Reading…"))
			case !st.Admin:
				lines = append(lines, t.Muted.Render("Run ATLAS as administrator to see them."))
			case st.Error != "":
				lines = append(lines, t.Warning.Render(components.Truncate("Windows did not list them: "+st.Error, w)))
			case len(st.Points) == 0:
				lines = append(lines, t.Muted.Render("No restore points yet."))
			}
		}
		for ; i < len(rows) && rows[i].kind == "point"; i++ {
			p := rows[i].point
			at(i, func() {
				name := firstOf(p.Desc, PointTypeText(p.Type))
				sub := bkDate(p.At) + " · " + PointTypeText(p.Type)
				if strings.HasPrefix(p.Desc, "ATLAS") {
					sub += " · " + t.Accent.Render("ATLAS")
				}
				lines = append(lines, mark(i)+t.Strong.Render(components.Truncate(name, w-4)), "    "+t.Muted.Render(sub))
			})
		}
		lines = append(lines, "", t.Heading.Render("ATLAS backups"), t.Subtle.Render(components.Truncate("What Super Optimizer, Driver Updater and Program Remover save before they change something.", w)))
		if v.Own == nil {
			lines = append(lines, t.Muted.Render("Reading…"))
		} else {
			all := v.Own.All()
			var total int64
			for _, x := range all {
				total += x.Size
			}
			switch len(all) {
			case 0:
				lines = append(lines, t.Muted.Render("ATLAS has not saved any backups yet."))
			case 1:
				lines = append(lines, t.Muted.Render("1 backup, "+bkSize(total)+" in total."))
			default:
				lines = append(lines, t.Muted.Render(fmt.Sprintf("%s, %s in total.", components.Plural(len(all), "backup"), bkSize(total))))
			}
		}
		for ; i < len(rows) && rows[i].kind != "export"; i++ {
			r := rows[i]
			at(i, func() {
				switch r.kind {
				case "group":
					var g struct{ key, name, desc string }
					for _, x := range bkGroups {
						if x.key == r.group {
							g = x
						}
					}
					items := groupItems(v.Own, r.group)
					var sz int64
					for _, x := range items {
						sz += x.Size
					}
					sub := g.desc
					if len(items) > 0 {
						sub = components.Plural(len(items), "backup") + " · " + bkSize(sz)
					}
					side := ""
					if r.group == "quarantine" {
						side = t.Subtle.Render("  Enter: restore in Program Remover")
					} else if old := oldOnes(items, ctx.Now); len(old) > 0 {
						side = t.Subtle.Render(fmt.Sprintf("  x: delete old ones (%d)", len(old)))
					}
					lines = append(lines, "", mark(i)+t.Strong.Render(g.name)+side, "    "+t.Muted.Render(components.Truncate(sub, w-4)))
				case "own":
					title, sub := OwnText(*r.backup)
					sz := bkSize(r.backup.Size)
					lines = append(lines, mark(i)+"  "+t.Body.Render(components.PadRight(components.Truncate(title, max(w-18, 10)), max(w-18, 10)))+t.Muted.Render(fmt.Sprintf("%10s", sz)),
						"      "+t.Subtle.Render(components.Truncate(bkDate(r.backup.At)+" · "+sub, w-6)))
				case "more":
					n := len(groupItems(v.Own, r.group)) - 3
					lines = append(lines, mark(i)+"  "+t.Accent.Render(fmt.Sprintf("Show %d more", n)))
				}
			})
		}
		at(i, func() {
			lines = append(lines, "", mark(i)+t.Strong.Render("Settings backup"), "    "+t.Muted.Render(components.Truncate("Export your ATLAS settings to a file, or import them, from Data.", w-4)))
			if p := ctx.Data.Settings.ExportedTo; p != "" {
				lines = append(lines, "    "+t.Success.Render(components.Truncate("Saved to "+p, w-4)))
			}
		})
		flat := strings.Split(strings.Join(lines, "\n"), "\n")
		return strings.Join(windowLines(flat, selStart, selEnd, ctx.Layout.ContentHeight), "\n")
	})
}

// ---- previews ----

// CreatePointPlan previews creating a restore point.
func CreatePointPlan(name string, st *core.BackupStatus) core.ActionPlan {
	if name == "" {
		name = "ATLAS, manual restore point"
	}
	drive := "C:"
	if st != nil && st.SystemDrive != "" {
		drive = st.SystemDrive
	}
	return core.ActionPlan{Title: "Create a restore point", Available: true,
		WhatHappens: "Windows saves a restore point named “" + name + "”. It can take a few minutes. Windows normally makes at most one a day: ATLAS lifts that limit just for this one and puts it back after.",
		Why:         "To take Windows back to this moment if a change goes wrong.",
		WhatChanges: []string{"A new restore point of drive " + drive},
		Safety:      "Your files and programs are not changed. It uses some of the space set aside for restore points.",
		Reversible:  "Yes: delete it here."}
}

// ProtectPlan previews turning System Protection on, or changing its space.
func ProtectPlan(drive string, pct int, d *core.ProtectedDrive, resize bool) core.ActionPlan {
	space := fmt.Sprintf("%d%% of the drive", pct)
	if d != nil && d.Total > 0 {
		space += " (" + bkSize(d.Total*int64(pct)/100) + ")"
	}
	if resize {
		return core.ActionPlan{Title: "Change the space for restore points", Available: true,
			WhatHappens: "Windows keeps up to " + space + " of " + drive + " for restore points (vssadmin resize shadowstorage).",
			Why:         "More space keeps more restore points; less leaves more room for your files.",
			WhatChanges: []string{"The space for restore points on " + drive},
			Safety:      "If the new space is smaller than what they use now, Windows deletes the oldest restore points to fit.",
			Reversible:  "Yes: change it again here."}
	}
	return core.ActionPlan{Title: "Turn on System Protection for " + drive, Available: true,
		WhatHappens: "Windows turns on System Protection for " + drive + " (Enable-ComputerRestore) and keeps up to " + space + " for restore points.",
		Why:         "Without it, Windows cannot create restore points, and ATLAS cannot make one before risky changes.",
		WhatChanges: []string{"System Protection of " + drive},
		Safety:      "Only the space for restore points is set aside; nothing else changes.",
		Reversible:  "Yes: in Windows' System Properties › System Protection."}
}

// DeletePointPlan previews deleting one restore point. Destructive.
func DeletePointPlan(p core.RestorePoint) core.ActionPlan {
	name := firstOf(p.Desc, PointTypeText(p.Type))
	return core.ActionPlan{Title: "Delete this restore point?", Available: true, Destructive: true,
		WhatHappens: "“" + name + "”, from " + bkDate(p.At) + ". Only this restore point is deleted; the others stay as they are. This cannot be undone.",
		Why:         "To free the space it takes.",
		WhatChanges: []string{fmt.Sprintf("Restore point %d", p.Seq)},
		Safety:      "Windows' own shadow copy for exactly this point is deleted, never more. If the list changed since it was read, nothing is deleted.",
		Reversible:  "No."}
}

// DeleteOwnPlan previews sending backups to the Recycle Bin.
func DeleteOwnPlan(list []core.OwnBackup, old bool) core.ActionPlan {
	bin := core.RecycleBinName()
	var tot int64
	var paths []string
	for _, b := range list {
		tot += b.Size
		paths = append(paths, b.Path)
	}
	p := core.ActionPlan{Title: "Delete this backup?", Available: len(list) > 0, WhatChanges: paths,
		Why:        "To free the space it takes.",
		Safety:     "Only backups ATLAS made and still lists are moved.",
		Reversible: "Yes: restore it from the " + bin + "."}
	if len(list) == 1 && !old {
		title, _ := OwnText(list[0])
		p.WhatHappens = "“" + title + "”, from " + bkDate(list[0].At) + " (" + bkSize(tot) + "), goes to the " + bin + ". You can recover it from there."
		return p
	}
	p.Title = "Delete old backups?"
	p.WhatHappens = fmt.Sprintf("%s older than 30 days (%s in total) go to the %s. You can recover them from there.", components.Plural(len(list), "backup"), bkSize(tot), bin)
	return p
}

// UndoOwnPlan previews putting a Super Optimizer backup back.
func UndoOwnPlan(b core.OwnBackup) core.ActionPlan {
	if b.Kind == core.OwnOptServices {
		return core.ActionPlan{Title: "Put these services back?", Available: true,
			WhatHappens: "The services saved on " + bkDate(b.At) + " go back to how they were before Super Optimizer changed them.",
			Why:         "To undo a change that caused a problem.", WhatChanges: append([]string{}, b.Sample...),
			Safety: "Each service gets exactly the start type it had.", Reversible: "Yes: change them again in Super Optimizer › Services."}
	}
	return core.ActionPlan{Title: "Put these registry entries back?", Available: true,
		WhatHappens: "The registry entries Super Optimizer removed on " + bkDate(b.At) + " are imported again from their copy.",
		Why:         "To undo a cleanup that caused a problem.", WhatChanges: append([]string{}, b.Sample...),
		Safety: "Only what that backup holds is written back.", Reversible: "Yes: clean them again in Super Optimizer › Registry."}
}

var (
	_ Screen        = (*Backups)(nil)
	_ ArrowCapturer = (*Backups)(nil)
)
