package screens

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/components"
	"github.com/deepakraj1207/atlas/internal/tui/theme"
)

// Driver Updater: StellarHub's five tabs (ui/js/modules/drivers.js).
// Updates asks Windows Update for signed drivers and installs the chosen
// ones after a restore point; All drivers lists every device by class with
// its details and the versions kept on the PC; Problems explains devices
// that aren't working and removes ones no longer connected; Backup saves
// the manufacturer drivers and removes old copies; History is what Windows
// Update installed.

const (
	DrvUpdates = iota
	DrvAll
	DrvProblems
	DrvBackup
	DrvHistory
)

var drvTabs = []string{"Updates", "All drivers", "Problems", "Backup", "History"}

// DriverTabNames are the tabs' names, in order.
func DriverTabNames() []string { return append([]string(nil), drvTabs...) }

var drvFilters = []string{"All", "Over 2 years", "Over 5 years", "From Windows", "With problems"}

// Drivers is one of the Driver Updater's tabs.
type Drivers struct {
	tab    int
	cursor int
	off    int

	// Updates: the ticked offers, for the search they were ticked in.
	sel    map[string]bool
	selFor *core.DriverSearch

	// All drivers: open classes, the filter and the search text.
	open      map[string]bool
	opened    bool
	filter    int
	query     string
	filtering bool
	in        textinput.Model

	// Backup: the destination folder and the ticked old copies.
	folder string
	typing bool
	pkSel  map[string]bool

	// History: the order (0 is by date, with months).
	order int
}

// NewDrivers creates one of the tabs (DrvUpdates … DrvHistory).
func NewDrivers(tab int) *Drivers {
	in := textinput.New()
	in.Prompt = ""
	in.CharLimit = 260
	in.Cursor.SetMode(cursor.CursorStatic)
	return &Drivers{tab: tab, in: in, sel: map[string]bool{}, open: map[string]bool{}, pkSel: map[string]bool{}}
}

// Tab is which tab this is.
func (s *Drivers) Tab() int { return s.tab }

// SelfScrolling: each tab fits itself to the height.
func (s *Drivers) SelfScrolling() bool { return true }

// CapturesInput is true while a search text or a folder is typed.
func (s *Drivers) CapturesInput() bool { return s.filtering || s.typing }

// HandlesBack: Esc clears the search text in All drivers.
func (s *Drivers) HandlesBack(Context) bool { return s.tab == DrvAll && s.query != "" }

// sync follows a new search: StellarHub ticks what Windows would install.
func (s *Drivers) sync(d DataView) {
	if d.DriverSearch != s.selFor {
		s.selFor, s.sel = d.DriverSearch, map[string]bool{}
		if d.DriverSearch != nil {
			for _, u := range d.DriverSearch.Updates {
				if u.Preselect {
					s.sel[u.ID] = true
				}
			}
		}
		if s.tab == DrvUpdates {
			s.cursor = 0
		}
	}
}

func adminStatus(why string) tea.Cmd {
	return send(StatusMsg{Status: components.Status{Text: "Run ATLAS as administrator " + why + " ATLAS never asks for it by itself.", Kind: components.StatusWarning}})
}

// Update handles keys.
func (s *Drivers) Update(msg tea.Msg, ctx Context) (Screen, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return s, nil
	}
	d := ctx.Data
	if !d.DriversAvailable {
		return s, nil
	}
	s.sync(d)
	k := key.String()
	switch {
	case s.filtering:
		return s, s.filterKey(key)
	case s.typing:
		return s, s.folderKey(key)
	}
	switch k {
	case "pgdown":
		s.off += max(ctx.Height()-6, 3)
		return s, nil
	case "pgup":
		s.off = max(s.off-max(ctx.Height()-6, 3), 0)
		return s, nil
	}
	switch s.tab {
	case DrvUpdates:
		return s, s.updatesKey(k, ctx)
	case DrvAll:
		return s, s.allKey(k, ctx)
	case DrvProblems:
		return s, s.problemsKey(k, ctx)
	case DrvBackup:
		return s, s.backupKey(k, ctx)
	}
	return s, s.historyKey(k)
}

// Hints lists the open tab's keys.
func (s *Drivers) Hints(ctx Context) []components.KeyHint {
	d := ctx.Data
	s.sync(d)
	h := func(k, desc string) components.KeyHint { return components.KeyHint{Key: k, Desc: desc} }
	if !d.DriversAvailable {
		return nil
	}
	if s.filtering || s.typing {
		return []components.KeyHint{h("enter", "done"), h("esc", "cancel")}
	}
	var out []components.KeyHint
	switch s.tab {
	case DrvUpdates:
		switch {
		case d.DriverSearchRun != nil:
			out = append(out, h("x", "cancel"))
		case d.DriverInstall != nil && !d.DriverInstall.Done:
		case d.DriverInstall != nil:
			if d.DriverInstall.Result != nil && d.DriverInstall.Result.Reboot {
				out = append(out, h("b", restartHint(d)))
			}
			out = append(out, h("enter", "close"))
		default:
			if n := len(s.offers(d)); n > 0 {
				out = append(out, h("↑/↓", "choose"), h("space", "tick"), h("a", "all or none"), h("enter", "install"))
			}
			out = append(out, h("s", "search again"))
		}
	case DrvAll:
		out = append(out, h("↑/↓", "choose"), h("enter", "open or close"), h("v", "filter"), h("f", "search"))
		if dr := s.pickedDriver(d); dr != nil {
			if d.DriverCaps.Toggle {
				out = append(out, h("e", map[bool]string{true: "enable", false: "disable"}[dr.Status == "off"]))
			}
			if v := rollbackTarget(d.DriverVersions[dr.Instance]); v != nil {
				out = append(out, h("b", "go back to "+v.Version))
			}
		}
		out = append(out, h("o", "Device Manager"))
	case DrvProblems:
		out = append(out, h("↑/↓", "choose"))
		if r := s.problemRow(d); r != nil {
			out = append(out, h("enter", r.action))
		}
		if p := d.DriverProblems; p != nil && len(p.Ghosts) > 0 && d.DriverCaps.Toggle {
			out = append(out, h("a", "remove all disconnected"))
		}
		out = append(out, h("s", "check again"), h("o", "Device Manager"))
	case DrvBackup:
		if !d.DriverCaps.Backup {
			return nil
		}
		out = append(out, h("c", "create backup"), h("f", "folder"), h("↑/↓", "choose"))
		switch r := s.backupRow(d); {
		case r == nil:
		case r.backup != nil:
			out = append(out, h("enter", "reinstall"), h("o", "open folder"), h("d", "send to the "+core.RecycleBinName()))
		default:
			out = append(out, h("space", "tick"), h("a", "all or none"), h("d", "remove ticked"))
		}
	case DrvHistory:
		out = append(out, h("↑/↓", "scroll"), h("s", "sort"))
	}
	return out
}

func restartHint(d DataView) string {
	if d.DriverRestart {
		return "cancel the restart"
	}
	return "restart in 1 minute"
}

// View draws the open tab.
func (s *Drivers) View(ctx Context) string {
	w := ctx.Width()
	d := ctx.Data
	s.sync(d)
	t := ctx.Theme
	head := pageHead(ctx, drvTabs[s.tab], s.subtitle(d), w) + "\n\n"
	avail := max(ctx.Height()-strings.Count(head, "\n"), 3)
	if !d.DriversAvailable {
		return head + components.ErrorState{Title: "The Driver Updater is unavailable", Summary: "Drivers can't be read on this system."}.Render(t, w)
	}
	switch s.tab {
	case DrvUpdates:
		return head + s.updatesView(ctx, w, avail)
	case DrvAll:
		return head + s.allView(ctx, w, avail)
	case DrvProblems:
		return head + scrollLines(t, s.problemsView(ctx, w), avail, &s.off)
	case DrvBackup:
		return head + s.backupView(ctx, w, avail)
	}
	return head + scrollLines(t, s.historyView(ctx, w), avail, &s.off)
}

func (s *Drivers) subtitle(d DataView) string {
	switch s.tab {
	case DrvAll:
		if r := d.Drivers; r != nil {
			return fmt.Sprintf("Your %s and their details", components.Plural(len(r.Drivers), "driver"))
		}
		return "Every device's driver and its details"
	case DrvProblems:
		return "Devices that aren't working, in plain words"
	case DrvBackup:
		return "Save the manufacturer drivers to reinstall them later"
	case DrvHistory:
		return "What " + d.DriverCaps.Source + " installed on this PC"
	}
	if d.DriverCaps.Source == "fwupd" {
		return "Firmware updates from the LVFS, through fwupd"
	}
	return "New drivers from Windows Update, signed by Microsoft"
}

// ---- shared helpers ------------------------------------------------------------

// agoText is StellarHub's "2 days ago".
func agoText(t, now time.Time) string {
	if t.IsZero() {
		return "never"
	}
	s := now.Sub(t).Seconds()
	switch {
	case s < 90:
		return "just now"
	case s < 3600:
		return fmt.Sprintf("%d min ago", int(s/60+.5))
	case s < 86400:
		return fmt.Sprintf("%d h ago", int(s/3600+.5))
	}
	days := int(s/86400 + .5)
	if days == 1 {
		return "yesterday"
	}
	return fmt.Sprintf("%d days ago", days)
}

// drvDate is "14 Oct 2026" from YYYY-MM-DD.
func drvDate(s string) string {
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return t.Format("2 Jan 2006")
	}
	if s == "" {
		return "–"
	}
	return s
}

// ageText is StellarHub's driver age.
func ageText(a float64) string {
	switch {
	case a < 0:
		return "Included with Windows"
	case a >= 1:
		return fmt.Sprintf("%.1f years", a)
	case a*12 < 1:
		return "this month"
	}
	n := max(1, int(a*12+.5))
	if n == 1 {
		return "1 month"
	}
	return fmt.Sprintf("%d months", n)
}

func ageStyle(t theme.Theme, a float64) func(...string) string {
	switch {
	case a < 0:
		return t.Subtle.Render
	case a < 1:
		return t.Success.Render
	case a < 3:
		return t.Accent.Render
	case a < 5:
		return t.Warning.Render
	}
	return t.Danger.Render
}

func ageDot(t theme.Theme, a float64) string {
	return ageStyle(t, a)("●") + " " + ageStyle(t, a)(ageText(a))
}

func chip(t theme.Theme, kind, text string) string {
	switch kind {
	case "bad":
		return t.Danger.Render("[" + text + "]")
	case "warn":
		return t.Warning.Render("[" + text + "]")
	case "ok":
		return t.Success.Render("[" + text + "]")
	case "acc":
		return t.Accent.Render("[" + text + "]")
	}
	return t.Muted.Render("[" + text + "]")
}

func clock(d time.Duration) string {
	s := int(d.Seconds())
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

func secsText(d time.Duration) string {
	s := int(d.Seconds())
	if s < 60 {
		return fmt.Sprintf("%d s", s)
	}
	return fmt.Sprintf("%d min %d s", s/60, s%60)
}

func mbText(mb float64) string {
	if mb < 1 && mb > 0 {
		return "<1 MB"
	}
	return fmt.Sprintf("%.1f MB", mb)
}

// ---- Updates ------------------------------------------------------------------

func (s *Drivers) offers(d DataView) []core.DriverOffer {
	if d.DriverSearch == nil {
		return nil
	}
	return d.DriverSearch.Updates
}

// offerName is the device an offer is for.
func offerName(u core.DriverOffer) string {
	switch {
	case u.Current != nil:
		return u.Current.Name
	case u.Device != "":
		return u.Device
	case u.Model != "":
		return u.Model
	}
	return u.Title
}

func offerClass(u core.DriverOffer) string {
	if u.Current != nil {
		return core.DriverClassName(u.Current.Class)
	}
	return core.DriverClassName(u.Class)
}

// offerLine is StellarHub's line under an offer's name.
func offerLine(u core.DriverOffer) string {
	switch {
	case u.Err != "":
		return u.Err
	case u.Present == "no":
		return "For " + offerName(u) + ", which is not connected to this PC"
	case u.Current == nil && u.Present == "":
		if u.Ver != "" {
			return "No device on this PC matches it, version " + u.Ver
		}
		return "No device on this PC matches it"
	case u.Current == nil:
		if u.Ver != "" {
			return "New for this PC, version " + u.Ver
		}
		return "New for this PC"
	case u.Ver != "":
		return u.Current.Version + " to " + u.Ver
	case u.Current.Version != "":
		return "Now " + u.Current.Version + "; Windows Update doesn't give the new version"
	}
	return "Windows Update doesn't give the version"
}

// provKey makes "Intel(R) Corporation", "Intel Corporation" and "INTEL" one provider.
func provKey(s string) string {
	s = strings.ToLower(s)
	for _, r := range []string{"(r)", "(tm)", "®", "™"} {
		s = strings.ReplaceAll(s, r, "")
	}
	f := strings.FieldsFunc(strings.TrimSpace(s), func(r rune) bool { return r == ' ' || r == ',' || r == '.' })
	if len(f) == 0 {
		return ""
	}
	return f[0]
}

// offerFlag is the one thing to know before ticking an offer, and why.
func offerFlag(u core.DriverOffer) (kind, label, why string) {
	switch {
	case u.Err != "":
		return "bad", "Failed", u.Err
	case u.Present == "no":
		return "bad", "Not connected", "Windows Update offers it for a device that was connected to this PC once but is not now. Installing it can replace a driver that works with an old one."
	case u.Older:
		return "warn", "Older", "This driver is older than the one in use (" + drvDate(u.Current.Date) + ")."
	case u.ClassChange:
		return kindFlag(u)
	case u.Optional:
		return "", "Optional driver", "Windows lists it under Optional updates and does not install it by itself. Install it if a device is not working as it should."
	}
	return "", "", ""
}

// kindFlag explains an offer that would put a driver of another kind (or
// from another provider) in place of the one in use.
func kindFlag(u core.DriverOffer) (string, string, string) {
	cur := u.Current
	now := strings.Join(nonEmpty(cur.Provider, firstOf(cur.Service, cur.Inf), cur.Version), ", ")
	if now == "" {
		now = core.DriverClassName(cur.Class)
	}
	curCls, offerCls := strings.ToUpper(cur.Class), strings.ToUpper(u.Class)
	switch {
	case cur.Provider != "" && u.Maker != "" && provKey(cur.Provider) != provKey(u.Maker):
		return "warn", "Other provider", fmt.Sprintf("A different provider: %s instead of %s. The driver this device uses now (%s) would be replaced with %s’s. Install it only if you know you need it.", u.Maker, cur.Provider, now, u.Maker)
	case curCls == "SCSIADAPTER" && offerCls == "HDC":
		return "warn", "Another kind", fmt.Sprintf("This controller now uses a storage controller driver (%s), such as Intel Rapid Storage Technology. This one is the standard AHCI driver for %s: the disks would be run by it instead, even at the same version. Install it only if you know you need it.", now, core.DriverClassName(offerCls))
	case offerCls == "" || offerCls == "OTHERHARDWARE":
		return "warn", "Another kind", fmt.Sprintf("Windows Update files this driver under a different kind from the one in use (%s) and doesn’t say which file or service it installs. Install it only if you know you need it.", now)
	}
	return "warn", "Another kind", fmt.Sprintf("The device now uses a driver of the kind %s (%s); this one installs as %s. Install it only if you know you need it.", core.DriverClassName(curCls), now, core.DriverClassName(offerCls))
}

func firstOf(xs ...string) string {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return ""
}

func (s *Drivers) updatesKey(k string, ctx Context) tea.Cmd {
	d := ctx.Data
	if d.DriverSearchRun != nil {
		if k == "x" && !d.DriverSearchRun.Cancelling {
			return send(CancelDriverSearchMsg{})
		}
		return nil
	}
	if run := d.DriverInstall; run != nil {
		if !run.Done {
			return nil
		}
		switch k {
		case "enter", "esc":
			return send(CloseDriverInstallMsg{})
		case "b":
			if run.Result != nil && run.Result.Reboot {
				if d.DriverRestart {
					return send(CancelRestartMsg{})
				}
				return send(ShowActionPreviewMsg{Plan: RestartPlan(), Confirm: RestartForDriversMsg{}})
			}
		}
		return nil
	}
	list := s.offers(d)
	s.cursor = min(s.cursor, max(len(list)-1, 0))
	switch k {
	case "s":
		return send(SearchDriversMsg{})
	case "up", "k":
		s.cursor = max(s.cursor-1, 0)
	case "down", "j":
		s.cursor = min(s.cursor+1, max(len(list)-1, 0))
	case " ":
		if s.cursor < len(list) {
			id := list[s.cursor].ID
			s.sel[id] = !s.sel[id]
		}
	case "a":
		all := len(list) > 0
		for _, u := range list {
			all = all && s.sel[u.ID]
		}
		for _, u := range list {
			s.sel[u.ID] = !all
		}
	case "enter":
		if d.DriverSearch == nil || d.DriverSearch.At.IsZero() {
			return send(SearchDriversMsg{})
		}
		var todo []core.DriverOffer
		for _, u := range list {
			if s.sel[u.ID] {
				todo = append(todo, u)
			}
		}
		if len(todo) == 0 {
			return send(StatusMsg{Status: components.Status{Text: "Choose the drivers you want to install: space ticks one.", Kind: components.StatusInfo}})
		}
		if !d.DriverCaps.Admin {
			return adminStatus("to install drivers: Windows only allows it with administrator rights.")
		}
		return send(ShowActionPreviewMsg{Plan: InstallDriversPlan(todo, d.DriverCaps.Source), Confirm: InstallDriversMsg{Offers: todo}})
	}
	return nil
}

func (s *Drivers) updatesView(ctx Context, w, avail int) string {
	t := ctx.Theme
	d := ctx.Data
	var top []string
	src := d.DriverCaps.Source
	sr := d.DriverSearch
	never := sr == nil || sr.At.IsZero()
	switch {
	case d.DriverSearchRun != nil:
		r := d.DriverSearchRun
		el := ctx.Now.Sub(r.Started)
		text := r.Progress.Text
		if text == "" {
			text = "Connecting to " + src
		}
		top = append(top, t.Heading.Render("Looking for new drivers"),
			meterBar(t, r.Progress.Frac*100, min(max(w-14, 10), 50), theme.ToneOK)+"  "+t.Muted.Render(secsText(el)),
			t.Muted.Render(components.Truncate(text+"…", w)))
		if r.Cancelling {
			top = append(top, t.Warning.Render("Cancelling…"))
		} else {
			top = append(top, t.Subtle.Render("x cancels"))
		}
		return strings.Join(top, "\n")
	case d.DriverInstall != nil:
		return s.installView(ctx, w, avail)
	case never:
		top = append(top, t.Heading.Render("Look for new drivers"), t.Muted.Render(components.Truncate("You have not searched yet. "+src+" takes one to three minutes.", w)))
	case len(sr.Updates) == 0:
		top = append(top, t.Heading.Render("Your drivers are up to date"))
	case len(sr.Updates) == 1:
		top = append(top, t.Heading.Render("1 new driver for your PC"))
	default:
		top = append(top, t.Heading.Render(fmt.Sprintf("%d new drivers for your PC", len(sr.Updates))))
	}
	if !never {
		line := "Last search: " + agoText(sr.At, ctx.Now) + ". Only drivers signed by Microsoft, from Windows Update."
		if src == "fwupd" {
			line = "Last search: " + agoText(sr.At, ctx.Now) + ". Firmware signed by its maker, from the LVFS."
		}
		top = append(top, t.Muted.Render(components.Truncate(line, w)))
	}
	if e := d.DriverSearchErr; e != "" {
		top = append(top, t.Danger.Render(components.Truncate("! "+src+" did not respond: "+e, w)),
			t.Muted.Render(components.Truncate("Check your connection and try again. Sometimes Windows Update is busy installing something else.", w)))
	}
	note := "Drivers come from Windows Update: signed by Microsoft, the same source as Windows Settings. ATLAS has no driver database of its own."
	if src == "fwupd" {
		note = "Firmware comes from the LVFS through fwupd, as in GNOME Software. Linux drivers come with the kernel and arrive with system updates."
	}
	top = append(top, "")
	for _, l := range wrapLines(note, w) {
		top = append(top, t.Subtle.Render(l))
	}
	list := s.offers(d)
	if never {
		top = append(top, "", t.Accent.Render("Enter (or s) asks "+src+" which drivers are available for your PC."))
		return strings.Join(top, "\n")
	}
	if len(list) == 0 {
		top = append(top, "", t.Success.Render("✓ Nothing to install"), t.Muted.Render(components.Truncate("Your drivers match the latest that "+src+" offers for this PC.", w)))
		return strings.Join(top, "\n")
	}
	for _, u := range list {
		if !u.Preselect {
			for _, l := range wrapLines("Only drivers Windows would install by itself, for devices that are connected, are ticked. Optional drivers, older ones and drivers for devices that are no longer connected are left for you to choose.", w) {
				top = append(top, t.Subtle.Render(l))
			}
			break
		}
	}
	// The table.
	clsW, dateW, sizeW := 22, 12, 9
	wide := w >= 100
	nameW := w - 4 - dateW - sizeW - 2
	if wide {
		nameW -= clsW + 1
	}
	nameW = max(nameW, 16)
	hdr := "    " + components.PadRight("Driver", nameW) + " "
	if wide {
		hdr += components.PadRight("Class", clsW) + " "
	}
	hdr += components.PadRight("Date", dateW) + fmt.Sprintf("%*s", sizeW, "Size")
	top = append(top, "", t.Muted.Render(components.Truncate(hdr, w)))
	var mb float64
	n := 0
	for _, u := range list {
		if s.sel[u.ID] {
			mb += u.MB
			n++
		}
	}
	foot := []string{""}
	if n > 0 {
		foot = append(foot, t.Strong.Render(fmt.Sprintf("%d selected", n))+t.Muted.Render(fmt.Sprintf(", %.1f MB. A restore point will be created before installing.", mb)))
	} else {
		foot = append(foot, t.Muted.Render("Choose the drivers you want to install."))
	}
	room := max(avail-len(top)-len(foot), 3)
	s.cursor = min(s.cursor, len(list)-1)
	var rows []string
	selRow := 0
	for i, u := range list {
		box := t.Subtle.Render("[ ]")
		if s.sel[u.ID] {
			box = t.Accent.Render("[x]")
		}
		name := components.PadRight(components.Truncate(offerName(u), nameW), nameW)
		if i == s.cursor {
			name = t.Accent.Bold(true).Render(name)
			selRow = len(rows)
		} else {
			name = t.Body.Render(name)
		}
		line := box + " " + name + " "
		if wide {
			line += t.Muted.Render(components.PadRight(components.Truncate(offerClass(u), clsW), clsW)) + " "
		}
		line += t.Muted.Render(components.PadRight(drvDate(u.Date), dateW)) + t.Muted.Render(fmt.Sprintf("%*s", sizeW, mbText(u.MB)))
		rows = append(rows, components.Truncate(line, w))
		kind, label, why := offerFlag(u)
		sub := "    " + t.Subtle.Render(components.Truncate(offerLine(u), max(nameW-2, 10)))
		chips := ""
		if label != "" {
			chips += chip(t, kind, label) + " "
		}
		if u.Reboot {
			chips += chip(t, "warn", "Needs a restart")
		} else {
			chips += chip(t, "", "No restart")
		}
		rows = append(rows, components.Truncate(sub+"  "+chips, w))
		if i == s.cursor && why != "" {
			for _, l := range wrapLines(why, w-4) {
				rows = append(rows, "    "+t.Muted.Render(l))
			}
		}
	}
	off := 0
	if selRow+3 > room {
		off = selRow + 3 - room
	}
	end := min(len(rows), off+room)
	return strings.Join(top, "\n") + "\n" + strings.Join(rows[off:end], "\n") + "\n" + strings.Join(foot, "\n")
}

// restorePointWhy is StellarHub's reason, in words.
func restorePointWhy(rp *core.RestorePointResult) string {
	if rp == nil {
		return ""
	}
	if rp.Msg != "" && rp.Reason == "failed" {
		return rp.Msg
	}
	switch rp.Reason {
	case "needs_admin":
		return "Creating a restore point needs administrator rights."
	case "protection_off":
		return "System Protection is turned off for the system drive, so Windows cannot create restore points."
	case "service_disabled":
		return "The Volume Shadow Copy service is disabled, and restore points depend on it."
	case "policy":
		return "Restore points are turned off by a policy on this PC."
	case "unsupported":
		return rp.Msg
	}
	return "Windows did not create a new restore point and gave no reason."
}

func (s *Drivers) installView(ctx Context, w, avail int) string {
	t := ctx.Theme
	d := ctx.Data
	run := d.DriverInstall
	n := len(run.Offers)
	var lines []string
	el := ctx.Now.Sub(run.Started)
	if !run.Done {
		title := fmt.Sprintf("Installing %d drivers", n)
		if n == 1 {
			title = "Installing 1 driver"
		}
		lines = append(lines, t.Heading.Render(title)+"  "+t.Muted.Render(secsText(el)),
			t.Muted.Render("Do not turn off the PC. You can keep using ATLAS."), "")
	} else {
		lines = append(lines, s.installSummary(ctx, w)...)
		lines = append(lines, "")
	}
	stepLine := func(icon, name, sub, state string) {
		nameW := max(w-28, 14)
		l := icon + " " + t.Strong.Render(components.PadRight(components.Truncate(name, nameW), nameW)) + " " + state
		lines = append(lines, components.Truncate(l, w))
		if sub != "" {
			for _, x := range wrapLines(sub, w-2) {
				lines = append(lines, "  "+t.Subtle.Render(x))
			}
		}
	}
	rp := run.Steps["rp"]
	switch rp.Phase {
	case "":
		stepLine(" ", "Restore point", "To go back if something goes wrong", chip(t, "", "Queued"))
	case "run":
		stepLine(t.Accent.Render("◌"), "Restore point", "This can take a few minutes.", chip(t, "acc", "Creating "+clock(el)))
	case "done":
		stepLine(t.Success.Render("✓"), "Restore point", "To go back if something goes wrong", chip(t, "ok", "Created"))
	default:
		stepLine(t.Warning.Render("!"), "Restore point", restorePointWhy(rp.RP), chip(t, "warn", "Not created"))
	}
	if st, ok := run.Steps["search"]; ok && !run.Done {
		switch st.Phase {
		case "search":
			lines = append(lines, t.Muted.Render(components.Truncate("◌ Asking "+d.DriverCaps.Source+" for the selected drivers…", w)))
		case "none":
			lines = append(lines, t.Warning.Render(components.Truncate("! Those drivers are no longer available", w)))
		}
	}
	for _, u := range run.Offers {
		st := run.Steps[u.ID]
		sub := mbText(u.MB)
		switch st.Phase {
		case "download":
			stepLine(t.Accent.Render("↓"), offerName(u), sub, chip(t, "acc", "Downloading"))
		case "install":
			stepLine(t.Accent.Render("◌"), offerName(u), sub, chip(t, "acc", "Installing"))
		case "done":
			if st.Reboot {
				stepLine(t.Success.Render("✓"), offerName(u), sub, chip(t, "warn", "Done, needs a restart"))
			} else {
				stepLine(t.Success.Render("✓"), offerName(u), sub, chip(t, "ok", "Installed"))
			}
		case "error":
			stepLine(t.Danger.Render("✗"), offerName(u), st.Msg, chip(t, "bad", "Failed"))
		default:
			stepLine(" ", offerName(u), sub, chip(t, "", "Queued"))
		}
	}
	return scrollLines(t, lines, avail, &s.off)
}

func (s *Drivers) installSummary(ctx Context, w int) []string {
	t := ctx.Theme
	d := ctx.Data
	run := d.DriverInstall
	ok, failed := 0, 0
	reboot := false
	rpMade := false
	if r := run.Result; r != nil {
		for _, x := range r.Results {
			if x.OK {
				ok++
			} else {
				failed++
			}
		}
		reboot, rpMade = r.Reboot, r.RestorePoint.OK
	}
	var title string
	switch {
	case run.Err != "":
		title = "The installation was interrupted"
	case ok == 0:
		title = "No driver was installed"
	case failed > 0:
		title = fmt.Sprintf("%s installed, %d with errors", components.Plural(ok, "driver"), failed)
	default:
		title = components.Plural(ok, "driver") + " installed"
	}
	head := t.Success.Render("✓ " + title)
	if ok == 0 || run.Err != "" {
		head = t.Warning.Render("! " + title)
	}
	var body string
	switch {
	case run.Err != "":
		body = run.Err
	case reboot:
		body = "Restart the PC to finish."
	case ok > 0:
		body = "No restart needed."
	default:
		body = "See the reason on each row."
	}
	if ok > 0 && rpMade {
		body += " The restore point stays saved in case you want to go back."
	}
	out := []string{head}
	for _, l := range wrapLines(body, w) {
		out = append(out, t.Muted.Render(l))
	}
	if reboot {
		if d.DriverRestart {
			out = append(out, t.Warning.Render("The PC restarts in less than a minute. b cancels it."))
		} else {
			out = append(out, t.Accent.Render("b restarts the PC in 1 minute · Enter closes"))
		}
	} else {
		out = append(out, t.Subtle.Render("Enter closes"))
	}
	return out
}

// InstallDriversPlan previews installing drivers. It is reversible: a
// restore point is created first.
func InstallDriversPlan(todo []core.DriverOffer, source string) core.ActionPlan {
	n := len(todo)
	risky, reboot := 0, false
	var changes []string
	for _, u := range todo {
		if u.Risky() {
			risky++
		}
		reboot = reboot || u.Reboot
		changes = append(changes, offerName(u)+": "+offerLine(u))
	}
	what := ""
	switch {
	case risky > 0 && n == 1:
		what = "This driver is for a device that is not connected, older than the one in use or of another kind. "
	case risky == 1:
		what = "1 of them is for a device that is not connected, older than the driver in use or of another kind. "
	case risky > 1:
		what = fmt.Sprintf("%d of them are for devices that are not connected, older than the drivers in use or of another kind. ", risky)
	}
	if source == "fwupd" {
		what += "fwupd installs the firmware from the LVFS."
	} else {
		what += "A restore point is created first so you can go back. Windows Update downloads and installs each one."
	}
	if reboot {
		what += " Some of them will ask to restart the PC when done."
	}
	title := fmt.Sprintf("Install %d drivers", n)
	if n == 1 {
		title = "Install 1 driver"
	}
	return core.ActionPlan{
		Title: title, Available: n > 0, WhatHappens: what, WhatChanges: changes,
		Why:        "Newer drivers fix problems and make devices work better.",
		Safety:     "Only drivers signed by Microsoft, from " + source + ". Nothing else is changed.",
		Reversible: "Yes: the restore point takes the PC back, and All drivers can go back to a version kept on this PC.",
	}
}

// RestartPlan previews restarting the PC in a minute.
func RestartPlan() core.ActionPlan {
	return core.ActionPlan{
		Title: "Restart the PC in 1 minute", Available: true,
		WhatHappens: "Windows restarts the PC in one minute to finish installing the drivers. Save your work first.",
		Why:         "Some drivers only start working after a restart.",
		WhatChanges: []string{"The PC restarts in 60 seconds"},
		Safety:      "Open programs are closed by Windows; save your work before the minute is up.",
		Reversible:  "During the minute: b cancels the restart.",
	}
}

// ---- All drivers -----------------------------------------------------------------

type drvItem struct {
	class string
	n     int
	drv   *core.Driver
}

func (s *Drivers) matches(d core.Driver, now time.Time) bool {
	a := d.Age(now)
	ok := true
	switch s.filter {
	case 1:
		ok = a >= 2
	case 2:
		ok = a >= 5
	case 3:
		ok = d.Inbox
	case 4:
		ok = d.Status != "ok"
	}
	if q := strings.ToLower(s.query); ok && q != "" {
		ok = strings.Contains(strings.ToLower(d.Name+" "+d.Provider+" "+d.Version), q)
	}
	return ok
}

// items are the visible class headers and driver rows.
func (s *Drivers) items(d DataView, now time.Time) []drvItem {
	r := d.Drivers
	if r == nil {
		return nil
	}
	by := map[string][]*core.Driver{}
	var keys []string
	for i := range r.Drivers {
		dr := &r.Drivers[i]
		if !s.matches(*dr, now) {
			continue
		}
		if _, ok := by[dr.Class]; !ok {
			keys = append(keys, dr.Class)
		}
		by[dr.Class] = append(by[dr.Class], dr)
	}
	sort.SliceStable(keys, func(i, j int) bool { return core.DriverClassOrder(keys[i]) < core.DriverClassOrder(keys[j]) })
	if !s.opened && len(keys) > 0 {
		s.opened = true
		for i := 0; i < min(2, len(keys)); i++ {
			s.open[keys[i]] = true
		}
	}
	searching := s.filter != 0 || s.query != ""
	var out []drvItem
	for _, k := range keys {
		ds := by[k]
		sort.SliceStable(ds, func(i, j int) bool { return strings.ToLower(ds[i].Name) < strings.ToLower(ds[j].Name) })
		out = append(out, drvItem{class: k, n: len(ds)})
		if s.open[k] || searching {
			for _, dr := range ds {
				out = append(out, drvItem{class: k, drv: dr})
			}
		}
	}
	return out
}

func (s *Drivers) pickedDriver(d DataView) *core.Driver {
	items := s.items(d, time.Now())
	if s.cursor < len(items) {
		return items[s.cursor].drv
	}
	return nil
}

// rollbackTarget is the version to go back to: the newest manufacturer
// package older than the installed one.
func rollbackTarget(vs []core.DriverVersion) *core.DriverVersion {
	var best *core.DriverVersion
	for i := range vs {
		if vs[i].Older && (best == nil || cmpVer(vs[i].Version, best.Version) > 0) {
			best = &vs[i]
		}
	}
	return best
}

func cmpVer(a, b string) int {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(pa) && i < len(pb); i++ {
		var x, y int
		fmt.Sscan(pa[i], &x)
		fmt.Sscan(pb[i], &y)
		if x != y {
			return x - y
		}
	}
	return len(pa) - len(pb)
}

func (s *Drivers) loadVersions(d DataView) tea.Cmd {
	dr := s.pickedDriver(d)
	if dr == nil || !d.DriverCaps.Versions || dr.Instance == "" {
		return nil
	}
	if _, ok := d.DriverVersions[dr.Instance]; ok {
		return nil
	}
	return send(LoadDriverVersionsMsg{Instance: dr.Instance})
}

func (s *Drivers) filterKey(key tea.KeyMsg) tea.Cmd {
	switch key.String() {
	case "enter":
		s.filtering = false
		s.in.Blur()
		return nil
	case "esc":
		s.filtering, s.query = false, ""
		s.in.SetValue("")
		s.in.Blur()
		return nil
	}
	var cmd tea.Cmd
	s.in, cmd = s.in.Update(key)
	s.query = strings.TrimSpace(s.in.Value())
	s.cursor = 0
	return cmd
}

func (s *Drivers) allKey(k string, ctx Context) tea.Cmd {
	d := ctx.Data
	items := s.items(d, ctx.Now)
	s.cursor = min(s.cursor, max(len(items)-1, 0))
	switch k {
	case "up", "k":
		s.cursor = max(s.cursor-1, 0)
		return s.loadVersions(d)
	case "down", "j":
		s.cursor = min(s.cursor+1, max(len(items)-1, 0))
		return s.loadVersions(d)
	case "home", "g":
		s.cursor = 0
	case "end", "G":
		s.cursor = max(len(items)-1, 0)
	case "enter", " ":
		if s.cursor < len(items) {
			it := items[s.cursor]
			if it.drv == nil {
				s.open[it.class] = !s.open[it.class]
			} else {
				s.open[it.class] = false
				for i, x := range s.items(d, ctx.Now) {
					if x.drv == nil && x.class == it.class {
						s.cursor = i
					}
				}
			}
		}
	case "v":
		s.filter = (s.filter + 1) % len(drvFilters)
		s.cursor = 0
	case "f":
		s.filtering = true
		s.in.Placeholder = "Search for a driver, manufacturer or version"
		s.in.SetValue(s.query)
		s.in.CursorEnd()
		s.in.Focus()
	case "esc":
		s.query = ""
		s.in.SetValue("")
	case "o":
		return send(OpenDeviceManagerMsg{})
	case "e":
		dr := s.pickedDriver(d)
		if dr == nil || !d.DriverCaps.Toggle {
			return nil
		}
		if !d.DriverCaps.Admin {
			return adminStatus("to disable or enable devices.")
		}
		enable := dr.Status == "off"
		return send(ShowActionPreviewMsg{Plan: DevicePlan(dr.Name, enable), Confirm: SetDeviceEnabledMsg{Instance: dr.Instance, Name: dr.Name, Enable: enable}})
	case "b":
		dr := s.pickedDriver(d)
		if dr == nil {
			return nil
		}
		v := rollbackTarget(d.DriverVersions[dr.Instance])
		if v == nil {
			return nil
		}
		if !d.DriverCaps.Admin {
			return adminStatus("to go back to a previous driver version.")
		}
		return send(ShowActionPreviewMsg{Plan: RollbackPlan(*dr, *v), Confirm: RollbackDriverMsg{Driver: *dr, Inf: v.Inf}})
	}
	return nil
}

func (s *Drivers) allView(ctx Context, w, avail int) string {
	t := ctx.Theme
	d := ctx.Data
	switch {
	case d.Drivers == nil && d.DriversErr != "":
		return strings.Join(box(t, "Could not read it", []string{t.Danger.Render(components.Truncate(d.DriversErr, w-4))}, w), "\n")
	case d.Drivers == nil:
		return t.Muted.Render("Reading drivers…")
	}
	items := s.items(d, ctx.Now)
	s.cursor = min(s.cursor, max(len(items)-1, 0))
	count := 0
	for _, it := range items {
		if it.drv == nil {
			count += it.n
		}
	}
	var segs []string
	for i, f := range drvFilters {
		if i == s.filter {
			segs = append(segs, t.ButtonOn.Render(" "+f+" "))
		} else {
			segs = append(segs, t.Button.Render(" "+f+" "))
		}
	}
	top := strings.Join(segs, " ") + t.Subtle.Render("  v · ") + t.Muted.Render(components.Plural(count, "driver"))
	if !fitsWidth(top, w) {
		top = t.ButtonOn.Render(" "+drvFilters[s.filter]+" ") + t.Subtle.Render("  v changes · ") + t.Muted.Render(components.Plural(count, "driver"))
	}
	lines := []string{components.Truncate(top, w)}
	switch {
	case s.filtering:
		lines = append(lines, t.Accent.Render("Search: ")+s.in.View())
	case s.query != "":
		lines = append(lines, t.Accent.Render("Search: ")+t.Body.Render(s.query)+t.Subtle.Render(" (esc clears)"))
	}
	wide := w >= 110
	listW, detW := w, 0
	if wide {
		detW = min(46, w/3)
		listW = w - detW - 3
	}
	verW, dateW, ageW := 16, 12, 24
	nameW := max(listW-verW-dateW-ageW-5, 14)
	lines = append(lines, t.Muted.Render(components.Truncate("  "+components.PadRight("Driver", nameW)+" "+components.PadRight("Version", verW)+" "+components.PadRight("Date", dateW)+" Age", listW)))
	var rows []string
	for i, it := range items {
		var l string
		if it.drv == nil {
			arrow := "▸"
			if s.open[it.class] || s.filter != 0 || s.query != "" {
				arrow = "▾"
			}
			l = arrow + " " + t.Strong.Render(core.DriverClassName(it.class)) + " " + t.Subtle.Render(fmt.Sprint(it.n))
			if i == s.cursor {
				l = t.Accent.Render(arrow+" ") + t.Accent.Bold(true).Render(core.DriverClassName(it.class)) + " " + t.Subtle.Render(fmt.Sprint(it.n))
			}
		} else {
			dr := it.drv
			a := dr.Age(ctx.Now)
			date := drvDate(dr.Date)
			if dr.Inbox {
				date = "–"
			}
			name := components.PadRight(components.Truncate(dr.Name, nameW), nameW)
			switch {
			case i == s.cursor:
				name = t.Accent.Bold(true).Render(name)
			case dr.Status != "ok":
				name = t.Warning.Render(name)
			default:
				name = t.Body.Render(name)
			}
			l = "  " + name + " " + t.Muted.Render(components.PadRight(components.Truncate(dr.Version, verW), verW)+" "+components.PadRight(date, dateW)) + " " + ageDot(t, a)
		}
		rows = append(rows, components.Truncate(l, listW))
	}
	if len(items) == 0 {
		rows = append(rows, "", t.Muted.Render("No driver matches."))
	}
	room := max(avail-len(lines), 3)
	var detail []string
	if dr := s.pickedDriver(d); dr != nil {
		detail = s.driverDetail(ctx, *dr, max(detW, w-2))
	} else {
		detail = []string{t.Subtle.Render("Choose a driver to see its details, go back to a previous version or disable it.")}
	}
	if !wide {
		dh := min(len(detail), max(room-len(rows)-1, room/2, 6))
		room = max(room-dh-1, 3)
		detail = detail[:min(len(detail), dh)]
	}
	off := 0
	if s.cursor >= room {
		off = s.cursor - room + 1
	}
	rows = rows[min(off, len(rows)):min(len(rows), off+room)]
	if wide {
		var out []string
		for i := 0; i < max(len(rows), len(detail)); i++ {
			l, r := "", ""
			if i < len(rows) {
				l = rows[i]
			}
			if i < len(detail) {
				r = detail[i]
			}
			out = append(out, components.PadRight(l, listW)+" "+t.Divider.Render("│")+" "+components.Truncate(r, detW))
		}
		return strings.Join(lines, "\n") + "\n" + strings.Join(out[:min(len(out), room)], "\n")
	}
	return strings.Join(lines, "\n") + "\n" + strings.Join(rows, "\n") + "\n" + t.Divider.Render(strings.Repeat("─", w)) + "\n" + strings.Join(detail, "\n")
}

func fitsWidth(s string, w int) bool { return runeWidth(s) <= w }

func (s *Drivers) driverDetail(ctx Context, dr core.Driver, w int) []string {
	t := ctx.Theme
	d := ctx.Data
	a := dr.Age(ctx.Now)
	out := []string{t.Subtle.Render(core.DriverClassName(dr.Class)), t.Strong.Render(components.Truncate(dr.Name, w)), t.Muted.Render(components.Truncate(dr.Provider, w)), ""}
	row := func(k, v string) {
		out = append(out, t.Muted.Render(components.PadRight(k, 13))+components.Truncate(v, max(w-13, 8)))
	}
	row("Version", dr.Version)
	row("Date", drvDate(dr.Date))
	row("Age", ageDot(t, a))
	row("INF file", firstOf(dr.Inf, "–"))
	row("Hardware ID", firstOf(dr.HW, "–"))
	switch dr.Status {
	case "off":
		row("Status", chip(t, "warn", "Disabled"))
	case "err":
		row("Status", chip(t, "bad", fmt.Sprintf("Error %d", dr.Code)))
	default:
		row("Status", chip(t, "ok", "Working"))
	}
	note := ""
	switch {
	case dr.Inbox:
		note = "Windows dates all of its built-in drivers June 21, 2006. That does not mean they are old: they are updated with Windows."
	case a > 3:
		note = "This driver is more than 3 years old. Check Updates to see whether Windows Update offers a newer one."
	}
	if note != "" {
		out = append(out, "")
		for _, l := range wrapLines(note, w) {
			out = append(out, t.Subtle.Render(l))
		}
	}
	if d.DriverCaps.Versions && dr.Instance != "" {
		out = append(out, "", t.Muted.Render("Versions stored on this PC"))
		vs, ok := d.DriverVersions[dr.Instance]
		switch {
		case !ok:
			out = append(out, t.Subtle.Render("Reading…"))
		case len(vs) == 0:
			out = append(out, t.Subtle.Render(components.Truncate("Windows does not keep other versions of this driver.", w)))
		}
		target := rollbackTarget(vs)
		for _, v := range vs {
			label := firstOf(v.Version, "–") + " " + t.Subtle.Render(v.Inf)
			switch {
			case v.Installed:
				label += " " + chip(t, "ok", "Installed")
			case target != nil && v.Inf == target.Inf:
				label += " " + t.Accent.Render("b goes back to this one")
			case v.Older:
				label += " " + t.Subtle.Render("older")
			default:
				label += " " + t.Subtle.Render("Windows generic")
			}
			out = append(out, components.Truncate(label, w))
		}
	}
	return out
}

// DevicePlan previews enabling or disabling a device.
func DevicePlan(name string, enable bool) core.ActionPlan {
	if enable {
		return core.ActionPlan{Title: "Enable " + name, Available: true,
			WhatHappens: name + " is turned back on in Device Manager.", Why: "So it works again.",
			WhatChanges: []string{name + ": enabled"}, Safety: "Only this device changes.", Reversible: "Yes: disable it again here or in Device Manager."}
	}
	return core.ActionPlan{Title: "Disable the device", Available: true,
		WhatHappens: name + " will stop working until you enable it again here or from Device Manager.",
		Why:         "To stop a device you don't use, or one that causes problems.",
		WhatChanges: []string{name + ": disabled"}, Safety: "Only this device changes; its driver stays installed.",
		Reversible: "Yes: e enables it again, here or in Device Manager."}
}

// RollbackPlan previews going back to a version kept in the driver store.
func RollbackPlan(dr core.Driver, v core.DriverVersion) core.ActionPlan {
	return core.ActionPlan{Title: "Go back to the previous version", Available: true,
		WhatHappens: fmt.Sprintf("%s will switch to the %s package (version %s). A restore point is created first. It may ask for a restart.", dr.Name, v.Inf, v.Version),
		Why:         "When a newer driver brought a problem.",
		WhatChanges: []string{fmt.Sprintf("%s: %s → %s", dr.Name, dr.Version, v.Version)},
		Safety:      "Only manufacturer packages already stored on this PC are used; nothing is downloaded.",
		Reversible:  "Yes: the restore point, or Updates offers the newer driver again."}
}

// ---- Problems ------------------------------------------------------------------

type problemRow struct {
	kind   string // "err", "off", "ghost"
	p      *core.DeviceProblem
	g      *core.GhostDevice
	action string
}

func (s *Drivers) problemRows(d DataView) []problemRow {
	p := d.DriverProblems
	if p == nil {
		return nil
	}
	var out []problemRow
	for i := range p.Errors {
		out = append(out, problemRow{kind: "err", p: &p.Errors[i], action: "find a driver"})
	}
	if d.DriverCaps.Toggle {
		for i := range p.Disabled {
			out = append(out, problemRow{kind: "off", p: &p.Disabled[i], action: "enable"})
		}
		for i := range p.Ghosts {
			out = append(out, problemRow{kind: "ghost", g: &p.Ghosts[i], action: "remove"})
		}
	}
	return out
}

func (s *Drivers) problemRow(d DataView) *problemRow {
	rows := s.problemRows(d)
	if s.cursor < len(rows) {
		return &rows[s.cursor]
	}
	return nil
}

func (s *Drivers) problemsKey(k string, ctx Context) tea.Cmd {
	d := ctx.Data
	rows := s.problemRows(d)
	s.cursor = min(s.cursor, max(len(rows)-1, 0))
	switch k {
	case "up", "k":
		s.cursor = max(s.cursor-1, 0)
	case "down", "j":
		s.cursor = min(s.cursor+1, max(len(rows)-1, 0))
	case "s":
		if d.DriverJob == nil {
			return send(LoadDriverProblemsMsg{})
		}
	case "o":
		return send(OpenDeviceManagerMsg{})
	case "a":
		p := d.DriverProblems
		if p == nil || len(p.Ghosts) == 0 || !d.DriverCaps.Toggle || d.DriverJob != nil {
			return nil
		}
		if !d.DriverCaps.Admin {
			return adminStatus("to remove devices from Windows.")
		}
		return send(ShowActionPreviewMsg{Plan: RemoveDevicesPlan(p.Ghosts), Confirm: RemoveDevicesMsg{Devices: p.Ghosts}})
	case "enter":
		if s.cursor >= len(rows) || d.DriverJob != nil {
			return nil
		}
		r := rows[s.cursor]
		switch r.kind {
		case "err":
			return tea.Batch(send(OpenTabMsg{Name: drvTabs[DrvUpdates]}), send(SearchDriversMsg{}))
		case "off":
			if !d.DriverCaps.Admin {
				return adminStatus("to enable devices.")
			}
			return send(ShowActionPreviewMsg{Plan: DevicePlan(r.p.Device, true), Confirm: SetDeviceEnabledMsg{Instance: r.p.ID, Name: r.p.Device, Enable: true}})
		case "ghost":
			if !d.DriverCaps.Admin {
				return adminStatus("to remove devices from Windows.")
			}
			return send(ShowActionPreviewMsg{Plan: RemoveDevicesPlan([]core.GhostDevice{*r.g}), Confirm: RemoveDevicesMsg{Devices: []core.GhostDevice{*r.g}}})
		}
	}
	return nil
}

func (s *Drivers) problemsView(ctx Context, w int) []string {
	t := ctx.Theme
	d := ctx.Data
	p := d.DriverProblems
	switch {
	case p == nil && d.DriverProblemsErr != "":
		return box(t, "Could not read it", []string{t.Danger.Render(components.Truncate(d.DriverProblemsErr, w-4))}, w)
	case p == nil:
		return []string{t.Heading.Render("Checking your devices"), t.Muted.Render("One moment.")}
	}
	bad := len(p.Errors)
	var out []string
	if bad > 0 {
		out = append(out, t.Warning.Render("! "+components.Plural(bad, "device")+" with problems"),
			t.Muted.Render(components.Truncate("Below you can see what is wrong with each one in plain words and what you can do. Checked "+agoText(p.At, ctx.Now)+".", w)))
	} else {
		out = append(out, t.Success.Render("✓ No devices with problems"),
			t.Muted.Render(components.Truncate("Every driver loads correctly and there are no devices without a driver. Checked "+agoText(p.At, ctx.Now)+".", w)))
	}
	if j := d.DriverJob; j != nil && j.Kind == "device" {
		out = append(out, t.Accent.Render(components.Truncate(fmt.Sprintf("◌ %s %d of %d…", j.Label, j.Progress.N, j.Progress.Total), w)))
	}
	rows := s.problemRows(d)
	idx := 0
	row := func(icon, name, sub string) {
		mark := "  "
		nm := t.Strong.Render(components.Truncate(name, w-4))
		if idx == s.cursor && idx < len(rows) {
			mark = t.Accent.Render("› ")
			nm = t.Accent.Bold(true).Render(components.Truncate(name, w-4))
		}
		out = append(out, mark+icon+" "+nm)
		for _, l := range wrapLines(sub, w-4) {
			out = append(out, "    "+t.Muted.Render(l))
		}
		idx++
	}
	out = append(out, "")
	if bad > 0 {
		out = append(out, t.Heading.Render(fmt.Sprintf("With problems %d", bad)))
		for _, e := range p.Errors {
			row(t.Warning.Render("!"), e.Device, fmt.Sprintf("%s Code %d.", e.Problem, e.Code))
		}
	}
	if d.DriverCaps.Toggle {
		out = append(out, "", t.Heading.Render(fmt.Sprintf("Disabled %d", len(p.Disabled))))
		if len(p.Disabled) == 0 {
			out = append(out, t.Muted.Render("Nothing disabled. All of your devices are active."))
		}
		for _, e := range p.Disabled {
			row(t.Subtle.Render("⏻"), e.Device, "Disabled. It will not work until you enable it.")
		}
		out = append(out, "", t.Heading.Render(fmt.Sprintf("Devices that are no longer connected %d", len(p.Ghosts))))
		for _, l := range wrapLines("Windows remembers every device you have ever connected (USB drives, controllers, phones). Removing them does not delete anything of yours; if you connect them again, they reinstall by themselves.", w) {
			out = append(out, t.Subtle.Render(l))
		}
		if len(p.Ghosts) == 0 {
			out = append(out, t.Muted.Render("All clear. There are no stored disconnected devices."))
		}
		for _, g := range p.Ghosts {
			when := "a while ago"
			if !g.Last.IsZero() {
				when = agoText(g.Last, ctx.Now)
			}
			row(t.Subtle.Render("○"), g.Name, fmt.Sprintf("%s, last connected %s", core.DriverClassName(g.Class), when))
		}
	} else if p.Unsupported != "" {
		out = append(out, "", t.Subtle.Render(components.Truncate(p.Unsupported, w)))
	}
	return out
}

// RemoveDevicesPlan previews making Windows forget disconnected devices.
func RemoveDevicesPlan(gs []core.GhostDevice) core.ActionPlan {
	var names []string
	for _, g := range gs {
		names = append(names, g.Name)
	}
	title := "Remove the device"
	what := "Windows will forget " + firstOf(names...) + ". If you connect it again, it installs again by itself."
	if len(gs) > 1 {
		title = fmt.Sprintf("Remove %d disconnected devices", len(gs))
		what = "Windows will forget them. Any you connect again reinstall by themselves."
	}
	return core.ActionPlan{Title: title, Available: len(gs) > 0, WhatHappens: what, WhatChanges: names,
		Why:        "Old entries for devices you no longer connect only clutter Device Manager.",
		Safety:     "Nothing of yours is deleted, and the drivers stay on the PC.",
		Reversible: "Yes: connect the device again and Windows reinstalls it."}
}

// ---- Backup ----------------------------------------------------------------------

type backupRow struct {
	backup *core.DriverBackup
	pkg    *core.OldDriverPackage
}

func (s *Drivers) backupRows(d DataView) []backupRow {
	var out []backupRow
	for i := range d.DriverBackups {
		out = append(out, backupRow{backup: &d.DriverBackups[i]})
	}
	if st := d.DriverStore; st != nil {
		for i := range st.Old {
			out = append(out, backupRow{pkg: &st.Old[i]})
		}
	}
	return out
}

func (s *Drivers) backupRow(d DataView) *backupRow {
	rows := s.backupRows(d)
	if s.cursor < len(rows) {
		return &rows[s.cursor]
	}
	return nil
}

func (s *Drivers) destination(d DataView) string {
	if s.folder != "" {
		return s.folder
	}
	return d.DriverBackupDir
}

func (s *Drivers) folderKey(key tea.KeyMsg) tea.Cmd {
	switch key.String() {
	case "enter":
		s.typing = false
		s.in.Blur()
		s.folder = strings.TrimSpace(s.in.Value())
		return nil
	case "esc":
		s.typing = false
		s.in.Blur()
		return nil
	}
	var cmd tea.Cmd
	s.in, cmd = s.in.Update(key)
	return cmd
}

func (s *Drivers) backupKey(k string, ctx Context) tea.Cmd {
	d := ctx.Data
	if !d.DriverCaps.Backup {
		return nil
	}
	rows := s.backupRows(d)
	s.cursor = min(s.cursor, max(len(rows)-1, 0))
	busy := d.DriverJob != nil
	switch k {
	case "up", "k":
		s.cursor = max(s.cursor-1, 0)
	case "down", "j":
		s.cursor = min(s.cursor+1, max(len(rows)-1, 0))
	case "f":
		s.typing = true
		s.in.Placeholder = "Folder for the backups"
		s.in.SetValue(s.destination(d))
		s.in.CursorEnd()
		s.in.Focus()
	case "c":
		if busy {
			return nil
		}
		if !d.DriverCaps.Admin {
			return adminStatus("to copy the system drivers (Windows requires it).")
		}
		return send(ShowActionPreviewMsg{Plan: BackupPlan(s.destination(d), s.thirdParty(d)), Confirm: BackupDriversMsg{Folder: s.folder}})
	}
	if s.cursor >= len(rows) {
		return nil
	}
	r := rows[s.cursor]
	switch {
	case r.backup != nil:
		b := *r.backup
		switch k {
		case "o":
			return send(OpenDriverFolderMsg{Path: b.Path})
		case "enter":
			if busy {
				return nil
			}
			if !d.DriverCaps.Admin {
				return adminStatus("to reinstall drivers from a backup.")
			}
			return send(ShowActionPreviewMsg{Plan: RestoreBackupPlan(b), Confirm: RestoreDriverBackupMsg{Backup: b}})
		case "d", "delete":
			if busy {
				return nil
			}
			return send(ShowActionPreviewMsg{Plan: DeleteBackupPlan(b), Confirm: DeleteDriverBackupMsg{Backup: b}})
		}
	case r.pkg != nil:
		switch k {
		case " ":
			s.pkSel[r.pkg.Inf] = !s.pkSel[r.pkg.Inf]
		case "a":
			all := true
			for _, o := range d.DriverStore.Old {
				all = all && s.pkSel[o.Inf]
			}
			for _, o := range d.DriverStore.Old {
				s.pkSel[o.Inf] = !all
			}
		case "d", "delete":
			if busy {
				return nil
			}
			var pick []core.OldDriverPackage
			for _, o := range d.DriverStore.Old {
				if s.pkSel[o.Inf] {
					pick = append(pick, o)
				}
			}
			if len(pick) == 0 {
				pick = []core.OldDriverPackage{*r.pkg}
			}
			if !d.DriverCaps.Admin {
				return adminStatus("to remove packages from the Windows driver store.")
			}
			var infs []string
			for _, o := range pick {
				infs = append(infs, o.Inf)
			}
			return send(ShowActionPreviewMsg{Plan: DeletePackagesPlan(pick), Confirm: DeleteDriverPackagesMsg{Infs: infs}})
		}
	}
	return nil
}

// thirdParty is the number of manufacturer driver packages in use (-1 unknown).
func (s *Drivers) thirdParty(d DataView) int {
	if d.Drivers == nil {
		return -1
	}
	seen := map[string]bool{}
	for _, dr := range d.Drivers.Drivers {
		inf := strings.ToLower(dr.Inf)
		if !dr.Inbox && strings.HasPrefix(inf, "oem") && strings.HasSuffix(inf, ".inf") {
			seen[inf] = true
		}
	}
	return len(seen)
}

func (s *Drivers) backupView(ctx Context, w, avail int) string {
	t := ctx.Theme
	d := ctx.Data
	if !d.DriverCaps.Backup {
		return strings.Join(box(t, "Driver backup", wrapLines("Not available on this system: Linux drivers come with the kernel and arrive with system updates, so there is nothing to save separately.", w-4), w), "\n")
	}
	n := "…"
	if c := s.thirdParty(d); c >= 0 {
		n = grouped(int64(c))
	}
	var lines []string
	for _, l := range wrapLines("Saves the "+n+" manufacturer drivers on this PC (NVIDIA, Intel, Realtek, ASUS…) to a folder. If you reinstall Windows or something breaks, you can reinstall them all from here without hunting for anything. The Windows drivers do not need saving: they come with Windows.", w-4) {
		lines = append(lines, t.Muted.Render(l))
	}
	dest := s.destination(d)
	if s.typing {
		lines = append(lines, "", t.Accent.Render("Folder: ")+s.in.View())
	} else {
		lines = append(lines, "", t.Muted.Render("Folder: ")+t.Body.Render(components.Truncate(firstOf(dest, "Reading…"), max(w-20, 10)))+t.Subtle.Render("  f changes"))
	}
	if j := d.DriverJob; j != nil && (j.Kind == "backup" || j.Kind == "restore") {
		el := ctx.Now.Sub(j.Started)
		frac := 0.0
		if j.Progress.Total > 0 {
			frac = float64(j.Progress.N) / float64(j.Progress.Total)
		}
		total := "…"
		if j.Progress.Total > 0 {
			total = fmt.Sprint(j.Progress.Total)
		}
		lines = append(lines, "", t.Strong.Render(fmt.Sprintf("%d", j.Progress.N))+t.Muted.Render(" of "+total+"  ")+meterBar(t, frac*100, min(max(w-30, 10), 40), theme.ToneOK)+"  "+t.Muted.Render(clock(el)),
			t.Subtle.Render(components.Truncate(firstOf(j.Progress.Text, "Preparing…"), w-4)))
	} else {
		lines = append(lines, "", t.Accent.Render("c creates a backup"))
	}
	out := box(t, "Driver backup", lines, w)
	rows := s.backupRows(d)
	s.cursor = min(s.cursor, max(len(rows)-1, 0))
	idx := 0
	mark := func() string {
		defer func() { idx++ }()
		if idx == s.cursor {
			return t.Accent.Render("› ")
		}
		return "  "
	}
	out = append(out, "", t.Heading.Render(fmt.Sprintf("Saved backups %d", len(d.DriverBackups))))
	if len(d.DriverBackups) == 0 {
		out = append(out, t.Muted.Render("No backups yet. Create the first one with c. It takes a minute or two."))
	} else {
		pathW := max(w-36, 12)
		out = append(out, t.Muted.Render("  "+components.PadRight("Date", 13)+components.PadRight("Drivers", 9)+components.PadRight("Size", 10)+"Folder"))
		for _, b := range d.DriverBackups {
			m := mark()
			busy := ""
			if j := d.DriverJob; j != nil && j.Key == b.Path {
				busy = t.Accent.Render(" " + j.Label + "…")
			}
			out = append(out, components.Truncate(m+components.PadRight(b.Date.Format("2 Jan 2006"), 13)+t.Muted.Render(components.PadRight(fmt.Sprint(b.Count), 9)+components.PadRight(fmt.Sprintf("%.1f GB", float64(b.Bytes)/(1<<30)), 10))+
				t.Subtle.Render(middleCut(b.Path, pathW))+busy, w))
		}
	}
	st := d.DriverStore
	nOld := 0
	if st != nil {
		nOld = len(st.Old)
	}
	out = append(out, "", t.Heading.Render(fmt.Sprintf("Old driver copies %d", nOld)))
	for _, l := range wrapLines("Previous versions Windows kept after a driver update. Only copies that a newer version replaced and no device uses (not even a disconnected one) are listed, and Windows refuses to remove anything in use.", w) {
		out = append(out, t.Subtle.Render(l))
	}
	switch {
	case st == nil:
		out = append(out, t.Muted.Render("Reading…"))
	case !st.Supported:
		out = append(out, t.Muted.Render("Not available on this Windows version. It needs Windows 11 22H2 or newer."))
	case len(st.Old) == 0 && st.Packages > 0:
		out = append(out, t.Success.Render("✓ Nothing to clean")+t.Muted.Render(fmt.Sprintf(". The %d manufacturer driver packages in the store are all current or in use.", st.Packages)))
	case len(st.Old) == 0:
		out = append(out, t.Muted.Render(firstOf(st.Msg, "Nothing to clean.")))
	}
	if st != nil {
		var mb float64
		n := 0
		for _, o := range st.Old {
			m := mark()
			box := t.Subtle.Render("[ ]")
			if s.pkSel[o.Inf] {
				box = t.Accent.Render("[x]")
				mb += o.MB
				n++
			}
			sz := fmt.Sprintf("%9s", mbText(o.MB))
			out = append(out, components.Truncate(m+box+" "+t.Strong.Render(components.Truncate(o.Provider+" · "+o.Name, max(w-16, 10)))+" "+t.Muted.Render(sz), w),
				"      "+t.Subtle.Render(components.Truncate(fmt.Sprintf("%s (%s), replaced by %s (%s)", o.Version, drvDate(o.Date), o.Newer, drvDate(o.NewerDate)), w-6)))
		}
		if len(st.Old) > 0 {
			sum := "Nothing ticked"
			if n > 0 {
				sum = fmt.Sprintf("%d ticked · %.1f MB", n, mb)
			}
			out = append(out, t.Muted.Render(sum))
		}
	}
	// Keep the selected row on screen.
	selLine := 0
	for i, l := range out {
		if strings.Contains(l, "› ") {
			selLine = i
		}
	}
	if selLine >= s.off+avail-1 {
		s.off = selLine - avail + 2
	}
	return scrollLines(t, out, avail, &s.off)
}

// BackupPlan previews exporting the manufacturer drivers.
func BackupPlan(folder string, n int) core.ActionPlan {
	what := "pnputil copies every manufacturer driver on this PC into a new dated folder."
	if n >= 0 {
		what = fmt.Sprintf("pnputil copies the %d manufacturer drivers on this PC into a new dated folder.", n)
	}
	return core.ActionPlan{Title: "Create a driver backup", Available: true, WhatHappens: what,
		Why:         "To reinstall them all after reinstalling Windows, or if something breaks.",
		WhatChanges: []string{"A new folder in " + folder},
		Safety:      "It only copies: no driver changes. A cancelled backup leaves nothing behind.",
		Reversible:  "Yes: delete the backup here (it goes to the " + core.RecycleBinName() + ")."}
}

// RestoreBackupPlan previews reinstalling the drivers of a backup.
func RestoreBackupPlan(b core.DriverBackup) core.ActionPlan {
	return core.ActionPlan{Title: "Reinstall from the backup", Available: true,
		WhatHappens: fmt.Sprintf("The %d drivers from the %s backup will be installed. Any that are already the same or newer stay as they are. It may ask for a restart.", b.Count, b.Date.Format("2 Jan 2006")),
		Why:         "To put back drivers after reinstalling Windows or after a problem.",
		WhatChanges: []string{"Drivers from " + b.Path},
		Safety:      "Only the signed packages in the backup are added; newer drivers are kept.",
		Reversible:  "Partly: All drivers can go back to a version kept on this PC."}
}

// DeleteBackupPlan previews sending a backup to the Recycle Bin.
func DeleteBackupPlan(b core.DriverBackup) core.ActionPlan {
	bin := core.RecycleBinName()
	return core.ActionPlan{Title: "Send the backup to the " + bin, Available: true,
		WhatHappens: fmt.Sprintf("The %s backup (%.1f GB) will go to the %s. You can recover it from there.", b.Date.Format("2 Jan 2006"), float64(b.Bytes)/(1<<30), bin),
		Why:         "To free the space it takes.", WhatChanges: []string{b.Path},
		Safety: "Only a folder ATLAS created as a backup can be sent.", Reversible: "Yes: restore it from the " + bin + "."}
}

// DeletePackagesPlan previews removing old copies from the driver store.
// Destructive: removed copies can't be used to roll back.
func DeletePackagesPlan(pick []core.OldDriverPackage) core.ActionPlan {
	var mb float64
	var names []string
	for _, o := range pick {
		mb += o.MB
		names = append(names, fmt.Sprintf("%s · %s %s (%s)", o.Provider, o.Name, o.Version, o.Inf))
	}
	what := fmt.Sprintf("%s (%.1f MB) will be removed from the driver store.", components.Plural(len(pick), "old copy"), mb)
	return core.ActionPlan{Title: "Remove old driver copies", Available: len(pick) > 0, Destructive: true,
		WhatHappens: what + " The current versions stay installed.",
		Why:         "Every driver update leaves the previous package behind.",
		WhatChanges: names,
		Safety:      "The list is checked again first, and Windows refuses to remove anything in use.",
		Reversible:  "No: removed copies cannot be used to roll a driver back, so create a backup above first if you might want them."}
}

// ---- History --------------------------------------------------------------------

var histOrders = []string{"date", "name", "version", "status"}

func (s *Drivers) historyKey(k string) tea.Cmd {
	switch k {
	case "up", "k":
		s.off = max(s.off-1, 0)
	case "down", "j":
		s.off++
	case "s":
		s.order = (s.order + 1) % len(histOrders)
	}
	return nil
}

func (s *Drivers) historyView(ctx Context, w int) []string {
	t := ctx.Theme
	d := ctx.Data
	switch {
	case d.DriverHistoryErr != "":
		return box(t, "Could not read it", []string{t.Danger.Render(components.Truncate(d.DriverHistoryErr, w-4))}, w)
	case !d.DriverHistoryRead:
		return []string{t.Muted.Render("Reading the history…")}
	case len(d.DriverHistory) == 0:
		return []string{t.Heading.Render("No driver installations"), t.Muted.Render(d.DriverCaps.Source + " has not installed any drivers on this PC yet.")}
	}
	src := d.DriverCaps.Source
	var out []string
	for _, l := range wrapLines("What "+src+" installed on this PC, including what it did on its own. To go back to a previous version, choose the driver in \"All drivers\".", w) {
		out = append(out, t.Subtle.Render(l))
	}
	hs := append([]core.DriverHistoryEntry(nil), d.DriverHistory...)
	switch s.order {
	case 1:
		sort.SliceStable(hs, func(i, j int) bool { return strings.ToLower(hs[i].Name) < strings.ToLower(hs[j].Name) })
	case 2:
		sort.SliceStable(hs, func(i, j int) bool { return cmpVer(hs[i].Ver, hs[j].Ver) > 0 })
	case 3:
		sort.SliceStable(hs, func(i, j int) bool { return !hs[i].OK && hs[j].OK })
	}
	dateW, verW, stW := 12, 18, 11
	nameW := max(w-dateW-verW-stW-3, 14)
	out = append(out, t.Subtle.Render("Sorted by "+histOrders[s.order]+" · s changes it"), "",
		t.Muted.Render(components.Truncate(components.PadRight("Date", dateW)+components.PadRight("Driver", nameW)+" "+components.PadRight("Version", verW)+" Status", w)))
	month := ""
	for _, h := range hs {
		if s.order == 0 {
			if m := h.Date.Local().Format("January 2006"); m != month {
				month = m
				out = append(out, "", t.Heading.Render(m))
			}
		}
		date := h.Date.Local().Format("2 Jan")
		if s.order != 0 {
			date = h.Date.Local().Format("2 Jan 2006")
		}
		name := h.Name
		if h.Class != "" {
			name += t.Subtle.Render(" · " + h.Class)
		}
		st := chip(t, "ok", "Installed")
		if !h.OK {
			st = chip(t, "bad", "Failed")
		}
		out = append(out, components.Truncate(components.PadRight(date, dateW)+components.PadRight(components.Truncate(name, nameW), nameW)+" "+t.Strong.Render(components.PadRight(components.Truncate(firstOf(h.Ver, "–"), verW), verW))+" "+st, w))
		sub := src
		if h.Err != "" {
			sub = h.Err
		}
		out = append(out, strings.Repeat(" ", dateW)+t.Subtle.Render(components.Truncate(sub, w-dateW)))
	}
	return out
}
