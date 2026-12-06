package screens

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/components"
	"github.com/deepakraj1207/atlas/internal/updater"
)

// notChecked is shown before any check.
func notChecked(ctx Context, w int, text string) []string {
	t := ctx.Theme
	return []string{t.Strong.Render("Not checked yet"), t.Muted.Render(components.Wrap(text, w)), t.Accent.Render("Press c to check for updates.")}
}

func checkKey(k string, d UpdaterView, what string) tea.Cmd {
	if k != "c" && k != "f5" {
		return nil
	}
	if (what == "dev" && d.DevScanning) || (what == "win" && d.WinScanning) || (what != "dev" && what != "win" && d.AppsScanning) {
		return status("Already checking…")
	}
	return send(UpdCheckMsg{What: what})
}

// ---- Apps -------------------------------------------------------------------------

var appsFilters = [][2]string{{"all", "Pending"}, {"sel", "Selected"}, {"hidden", "Ignored and pinned"}}
var updSorts = [][2]string{{"", "As found"}, {"name", "Name"}, {"version", "Version"}, {"size", "Size"}}

// UpdApps is the Apps tab: winget's apps, searchable, with the apps winget
// can't update next to them.
type UpdApps struct {
	ui     *UpdaterUI
	idx    int
	filter int
	sortBy int
	search textinput.Model
	typing bool
}

// NewUpdApps creates the tab.
func NewUpdApps(ui *UpdaterUI) *UpdApps {
	in := textinput.New()
	in.Prompt = ""
	in.Placeholder = "Search for an app"
	in.Cursor.SetMode(cursor.CursorStatic)
	return &UpdApps{ui: ui, search: in}
}

// SelfScrolling: the tab fits itself to the height.
func (s *UpdApps) SelfScrolling() bool { return true }

// CapturesInput while typing a search.
func (s *UpdApps) CapturesInput() bool { return s.typing }

// HandlesBack while a search is set.
func (s *UpdApps) HandlesBack(Context) bool { return s.typing || s.search.Value() != "" }

// Filter is the current filter.
func (s *UpdApps) Filter() string { return appsFilters[s.filter][0] }

func (s *UpdApps) shown(d UpdaterView) []core.UpdItem {
	q := strings.ToLower(strings.TrimSpace(s.search.Value()))
	var out []core.UpdItem
	for _, it := range d.Items {
		if it.Cat != "apps" {
			continue
		}
		hidden := d.IsIgnored(it) || it.Pinned
		switch s.Filter() {
		case "all":
			if hidden {
				continue
			}
		case "sel":
			if !s.ui.Sel[it.ID] {
				continue
			}
		case "hidden":
			if !hidden {
				continue
			}
		}
		if q != "" && !strings.Contains(strings.ToLower(it.Name+" "+it.Pub), q) {
			continue
		}
		out = append(out, it)
	}
	return sortItems(out, updSorts[s.sortBy][0])
}

// Update handles keys.
func (s *UpdApps) Update(msg tea.Msg, ctx Context) (Screen, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return s, nil
	}
	d := ctx.Data.Updater
	k := key.String()
	if s.typing {
		switch k {
		case "esc":
			s.typing = false
			s.search.SetValue("")
			s.search.Blur()
		case "enter", "down":
			s.typing = false
			s.search.Blur()
		default:
			var cmd tea.Cmd
			s.search, cmd = s.search.Update(msg)
			s.idx = 0
			return s, cmd
		}
		return s, nil
	}
	list := s.shown(d)
	moveIdx(&s.idx, k, len(list))
	s.idx = clampIdx(s.idx, len(list))
	var it *core.UpdItem
	if len(list) > 0 {
		it = &list[s.idx]
	}
	if cmd := checkKey(k, d, "apps"); cmd != nil {
		return s, cmd
	}
	switch k {
	case "/":
		s.typing = true
		s.search.Focus()
		return s, nil
	case "esc":
		s.search.SetValue("")
		return s, nil
	case "f":
		s.filter = (s.filter + 1) % len(appsFilters)
		s.idx = 0
		return s, nil
	case "o":
		s.sortBy = (s.sortBy + 1) % len(updSorts)
		return s, nil
	case "a":
		s.ui.toggleGroup(d, list)
		return s, nil
	case "U":
		return s, s.ui.updateAll("Update apps", d.PendingIn("apps"), ctx)
	case "i", "s":
		if it == nil || s.Filter() == "hidden" || it.Kind != "winget" || d.Done[it.ID] {
			return s, nil
		}
		if k == "i" {
			return s, send(UpdIgnoreMsg{ID: it.ID, Version: it.To, Ignore: true})
		}
		if it.UnknownVersion {
			return s, status("winget can't read the installed version, so it can't keep it.")
		}
		return s, send(UpdPinMsg{ID: it.ID, Pin: true})
	case "enter":
		if it != nil && s.Filter() == "hidden" {
			if d.IsIgnored(*it) {
				return s, send(UpdIgnoreMsg{ID: it.ID, Ignore: false})
			}
			return s, send(UpdPinMsg{ID: it.ID, Pin: false})
		}
	}
	if s.Filter() == "hidden" && (k == "u" || k == " ") {
		return s, nil
	}
	if cmd, ok := s.ui.listKey(k, it, ctx); ok {
		return s, cmd
	}
	return s, nil
}

// Hints lists the keys.
func (s *UpdApps) Hints(ctx Context) []components.KeyHint {
	if s.typing {
		return updHint("enter", "done", "esc", "clear")
	}
	h := updHint("c", "check", "/", "search", "f", "show", "o", "sort")
	if s.Filter() == "hidden" {
		return append(h, updHint("enter", "show again")...)
	}
	h = append(h, updHint("space", "select", "a", "all", "enter", "release notes", "u", "update…", "U", "update all…", "i", "ignore version", "s", "stay on this version")...)
	return append(h, queueHints(ctx.Data.Updater)...)
}

// View renders the tab.
func (s *UpdApps) View(ctx Context) string {
	return headed(ctx, "Program Updater", "Programs, Windows, Store and components up to date, in a single queue.", s.body)
}

func (s *UpdApps) body(ctx Context) string {
	t := ctx.Theme
	d := ctx.Data.Updater
	w := ctx.Width()
	var fl []string
	for i, f := range appsFilters {
		if i == s.filter {
			fl = append(fl, t.Accent.Render(f[1]))
		} else {
			fl = append(fl, t.Muted.Render(f[1]))
		}
	}
	head := []string{t.Muted.Render("Show (f)  ") + strings.Join(fl, t.Subtle.Render(" · ")) + t.Muted.Render("   Sort (o)  ") + t.Strong.Render(updSorts[s.sortBy][1])}
	if s.typing || s.search.Value() != "" {
		head = append(head, t.Muted.Render("Search  ")+s.search.View())
	}
	if !d.Checked() && !d.AppsScanning {
		return strings.Join(append(head, append([]string{""}, notChecked(ctx, w, "Check for updates to see which of your apps have a new version.")...)...), "\n")
	}
	list := s.shown(d)
	pend := d.PendingIn("apps")
	opt := 0
	for _, it := range list {
		if it.Optional {
			opt++
		}
	}
	count := plural(len(list), "1 app", fmt.Sprintf("%d apps", len(list)))
	if opt > 0 && s.Filter() == "all" {
		count += fmt.Sprintf(", %d optional", opt)
	}
	sum := "Everything winget knows about is up to date."
	if len(pend) > 0 {
		sum = fmt.Sprintf("%d pending with winget. They install silently, up to three at a time. Windows may ask for permission on some.", len(pend))
	}
	head = append(head, t.Muted.Render(count)+"  "+t.Subtle.Render(components.Truncate(sum, w-len(count)-2)))
	if n := len(s.ui.Selected(d)); n > 0 {
		head = append(head, t.Accent.Render(fmt.Sprintf("%d selected", n))+t.Muted.Render("  u updates them"))
	}
	head = append(head, errLines(ctx, d, w)...)
	head = append(head, "")
	s.idx = clampIdx(s.idx, len(list))
	var lines []string
	selStart, selEnd := 0, 0
	for i, it := range list {
		if i == s.idx {
			selStart = len(lines)
		}
		if s.Filter() == "hidden" {
			why := "Pinned to " + updater.CleanVersion(it.From)
			if d.IsIgnored(it) {
				why = "You ignore version " + it.To
			}
			it2 := it
			it2.Pub, it2.KB, it2.Reboot = why, "", false
			lines = append(lines, s.ui.itemLines(ctx, d, it2, i == s.idx, false, w)...)
		} else {
			lines = append(lines, s.ui.itemLines(ctx, d, it, i == s.idx, true, w)...)
		}
		if i == s.idx {
			selEnd = len(lines)
		}
	}
	if len(list) == 0 {
		switch {
		case s.Filter() == "hidden":
			lines = append(lines, t.Strong.Render("You aren't ignoring any version"))
		case s.Filter() == "sel":
			lines = append(lines, t.Strong.Render("Nothing selected yet"), t.Muted.Render("Press space next to the apps you want to update."))
		case s.search.Value() != "":
			lines = append(lines, t.Strong.Render("No app with that name"))
		case d.AppsErr != "" || (d.Apps != nil && !d.Apps.Winget):
			lines = append(lines, t.Strong.Render("No results"))
		default:
			lines = append(lines, t.Success.Render("✓ Your apps are up to date"))
		}
	}
	if d.Apps != nil && s.Filter() == "all" {
		u := d.Apps.Unknown
		lines = append(lines, "", t.Strong.Render("Outside winget")+"  "+t.Muted.Render(fmt.Sprintf("%d apps, updated from their website", len(u))))
		if len(u) == 0 {
			lines = append(lines, t.Muted.Render("  winget recognizes everything you have installed."))
		}
		for _, x := range u {
			sub := "version " + firstNonEmptyS(updater.CleanVersion(x.Ver), "—")
			if x.Pub != "" {
				sub = x.Pub + ", " + sub
			}
			l := "  " + components.PadRight(components.Truncate(updater.DisplayName(x.Name), w/2), w/2) + t.Muted.Render(components.Truncate(sub, w/2-2))
			lines = append(lines, l)
			if x.URL != "" {
				lines = append(lines, "    "+t.Subtle.Render(components.Truncate(x.URL, w-6)))
			}
		}
	}
	avail := max(ctx.Height()-len(head), 4)
	return strings.Join(head, "\n") + "\n" + strings.Join(windowLines(lines, selStart, selEnd, avail), "\n")
}

// ---- Windows ----------------------------------------------------------------------

// UpdWindows is the Windows tab: Windows Update's updates by group, the
// pause and the history.
type UpdWindows struct {
	ui     *UpdaterUI
	idx    int
	byDate bool
}

// NewUpdWindows creates the tab.
func NewUpdWindows(ui *UpdaterUI) *UpdWindows { return &UpdWindows{ui: ui} }

// SelfScrolling: the tab fits itself to the height.
func (s *UpdWindows) SelfScrolling() bool { return true }

var winGroups = []struct{ key, title, note string }{
	{"security", "Security", "installed even when paused"},
	{"windows", "Quality and servicing", ""},
	{"optional", "Optional", "only if you want them"},
}

func winGroup(d UpdaterView, g string) []core.UpdItem {
	var out []core.UpdItem
	for _, it := range d.Items {
		switch g {
		case "security":
			if it.Cat == "security" && it.Kind != "defender" {
				out = append(out, it)
			}
		case "windows":
			if it.Cat == "windows" && !it.Optional {
				out = append(out, it)
			}
		case "optional":
			if it.Optional && it.Kind == "wu" {
				out = append(out, it)
			}
		}
	}
	return out
}

func (s *UpdWindows) entries(d UpdaterView) []updEntry {
	var out []updEntry
	for _, g := range winGroups {
		for _, it := range winGroup(d, g.key) {
			it := it
			out = append(out, updEntry{it: &it, group: g.key})
		}
	}
	return out
}

func (s *UpdWindows) paused(ctx Context) bool {
	d := ctx.Data.Updater
	return d.Win != nil && d.Win.Pause.After(ctx.Now)
}

// Update handles keys.
func (s *UpdWindows) Update(msg tea.Msg, ctx Context) (Screen, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return s, nil
	}
	d := ctx.Data.Updater
	k := key.String()
	es := s.entries(d)
	moveIdx(&s.idx, k, len(es))
	s.idx = clampIdx(s.idx, len(es))
	var cur *updEntry
	if len(es) > 0 {
		cur = &es[s.idx]
	}
	if cmd := checkKey(k, d, "win"); cmd != nil {
		return s, cmd
	}
	switch k {
	case "w":
		if !s.paused(ctx) {
			s.ui.weeks = s.ui.weeks%5 + 1
		}
		return s, nil
	case "p":
		if d.Win == nil {
			return s, status("Check Windows Update first: press c.")
		}
		if !d.Status.Admin {
			return s, status("Pausing Windows Update needs administrator rights: open ATLAS as administrator.")
		}
		if s.paused(ctx) {
			return s, send(ShowActionPreviewMsg{Plan: PausePlan(0), Confirm: UpdPauseMsg{Weeks: 0}})
		}
		return s, send(ShowActionPreviewMsg{Plan: PausePlan(s.ui.weeks), Confirm: UpdPauseMsg{Weeks: s.ui.weeks}})
	case "o":
		s.byDate = !s.byDate
		return s, nil
	case "a":
		if cur != nil {
			s.ui.toggleGroup(d, winGroup(d, cur.group))
		}
		return s, nil
	}
	var it *core.UpdItem
	if cur != nil {
		it = cur.it
	}
	if cmd, ok := s.ui.listKey(k, it, ctx); ok {
		return s, cmd
	}
	if cmd, ok := queueKey(k, d); ok {
		return s, cmd
	}
	return s, nil
}

// Hints lists the keys.
func (s *UpdWindows) Hints(ctx Context) []components.KeyHint {
	h := updHint("c", "check now")
	if len(s.entries(ctx.Data.Updater)) > 0 {
		h = append(h, updHint("space", "select", "a", "whole group", "enter", "details", "u", "update…")...)
	}
	if s.paused(ctx) {
		h = append(h, updHint("p", "resume…")...)
	} else {
		h = append(h, updHint("w", "weeks", "p", "pause…")...)
	}
	return append(h, updHint("o", "sort history")...)
}

// View renders the tab.
func (s *UpdWindows) View(ctx Context) string {
	return headed(ctx, "Program Updater", "Programs, Windows, Store and components up to date, in a single queue.", s.body)
}

func (s *UpdWindows) body(ctx Context) string {
	t := ctx.Theme
	d := ctx.Data.Updater
	w := ctx.Width()
	var head []string
	prod := "Windows"
	build := "Not checked yet. Press c to search Windows Update; it takes a minute or two."
	if d.WinScanning && d.Win == nil {
		build = "Searching Windows Update…"
	}
	rb := t.Muted.Render("No restart needed")
	if d.Win != nil {
		prod = strings.TrimSpace(d.Win.Product + " " + d.Win.Version)
		build = "Build " + firstNonEmptyS(d.Win.Build, "—") + ". Last checked " + UpdAgo(ctx.Now, d.Win.At) + "."
		if d.WinCached {
			build += " These results are from an earlier check."
		}
	}
	if d.Reboot || (d.Win != nil && d.Win.Reboot) {
		rb = t.Warning.Render("Restart pending")
	}
	head = append(head, t.Strong.Render(prod)+"  "+rb, t.Muted.Render(components.Truncate(build, w)))
	if d.WinScanning {
		head = append(head, t.Muted.Render(firstNonEmptyS(d.Prog["win"], "Searching Windows Update…"))+"  "+t.Accent.Render(bar(20, d.WinPct)))
	}
	if d.WinErr != "" {
		head = append(head, wrapStyled(t.Warning, "Couldn't search Windows Update: "+d.WinErr+". Press c to retry.", w)...)
	}
	// The pause.
	head = append(head, "")
	if s.paused(ctx) {
		head = append(head, t.Strong.Render("Paused until "+d.Win.Pause.Local().Format("January 2"))+"  "+
			t.Muted.Render("Antivirus signatures and critical patches still install. p resumes now."))
	} else {
		var wk []string
		for n := 1; n <= 5; n++ {
			l := fmt.Sprintf("%d wk", n)
			if n == s.ui.weeks {
				wk = append(wk, t.Accent.Render(l))
			} else {
				wk = append(wk, t.Muted.Render(l))
			}
		}
		head = append(head, t.Strong.Render("Pause updates")+"  "+strings.Join(wk, t.Subtle.Render(" · "))+t.Muted.Render("  (w changes it, then p)"))
		head = append(head, t.Subtle.Render(components.Truncate("Windows won't install quality updates during this time. It's the same as pausing in Settings.", w)))
	}
	head = append(head, "")
	es := s.entries(d)
	s.idx = clampIdx(s.idx, len(es))
	var lines []string
	selStart, selEnd := 0, 0
	i := 0
	for _, g := range winGroups {
		title := t.Strong.Render(g.title)
		if g.note != "" {
			title += "  " + t.Subtle.Render(g.note)
		}
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, title)
		list := winGroup(d, g.key)
		if len(list) == 0 {
			txt := "Nothing pending."
			switch {
			case d.Win == nil:
				txt = "Not checked yet."
			case g.key == "security":
				txt = "Nothing pending. You're protected."
			}
			lines = append(lines, t.Muted.Render("  "+txt))
		}
		for _, it := range list {
			if i == s.idx {
				selStart = len(lines)
			}
			lines = append(lines, s.ui.itemLines(ctx, d, it, i == s.idx, true, w)...)
			if i == s.idx {
				selEnd = len(lines)
			}
			i++
		}
	}
	lines = append(lines, "", t.Strong.Render("History")+"  "+t.Subtle.Render("latest installs"))
	if d.Win == nil {
		lines = append(lines, t.Muted.Render("  Not checked yet."))
	} else if len(d.Win.History) == 0 {
		lines = append(lines, t.Muted.Render("  Windows has no update history."))
	} else {
		hist := append([]core.WUHistory(nil), d.Win.History...)
		if s.byDate {
			for a := 1; a < len(hist); a++ {
				for b := a; b > 0 && hist[b].Date.Before(hist[b-1].Date); b-- {
					hist[b], hist[b-1] = hist[b-1], hist[b]
				}
			}
		}
		for _, h := range hist {
			icon := t.Success.Render("✓")
			if !h.OK {
				icon = t.Danger.Render("✗")
			}
			date := h.Date.Format("Jan 2, 2006")
			lines = append(lines, "  "+icon+" "+components.PadRight(components.Truncate(h.Title, w-20), w-20)+t.Muted.Render(date))
			if !h.OK {
				lines = append(lines, "    "+t.Subtle.Render("Failed with error "+h.Code))
			}
		}
	}
	avail := max(ctx.Height()-len(head), 4)
	return strings.Join(head, "\n") + "\n" + strings.Join(windowLines(lines, selStart, selEnd, avail), "\n")
}

// ---- Store ------------------------------------------------------------------------

// UpdStore is the Store tab: Store apps with a new version, and the
// Store's own automatic updates.
type UpdStore struct {
	ui     *UpdaterUI
	idx    int
	sortBy int
}

// NewUpdStore creates the tab.
func NewUpdStore(ui *UpdaterUI) *UpdStore { return &UpdStore{ui: ui} }

// SelfScrolling: the tab fits itself to the height.
func (s *UpdStore) SelfScrolling() bool { return true }

func (s *UpdStore) list(d UpdaterView) []core.UpdItem {
	var out []core.UpdItem
	for _, it := range d.Items {
		if it.Cat == "store" {
			out = append(out, it)
		}
	}
	return sortItems(out, updSorts[s.sortBy][0])
}

// Update handles keys.
func (s *UpdStore) Update(msg tea.Msg, ctx Context) (Screen, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return s, nil
	}
	d := ctx.Data.Updater
	k := key.String()
	list := s.list(d)
	moveIdx(&s.idx, k, len(list))
	s.idx = clampIdx(s.idx, len(list))
	if cmd := checkKey(k, d, "apps"); cmd != nil {
		return s, cmd
	}
	switch k {
	case "o":
		s.sortBy = (s.sortBy + 1) % len(updSorts)
		return s, nil
	case "a":
		s.ui.toggleGroup(d, list)
		return s, nil
	case "U":
		return s, s.ui.updateAll("Update the Store", d.PendingIn("store"), ctx)
	case "t":
		if d.StoreAuto == nil {
			return s, status("ATLAS couldn't read the Store's setting.")
		}
		if !d.Status.Admin {
			return s, status("Changing Store automatic updates needs administrator rights: open ATLAS as administrator.")
		}
		on := !d.StoreAuto.On
		return s, send(ShowActionPreviewMsg{Plan: StoreAutoPlan(on), Confirm: UpdStoreAutoMsg{On: on}})
	}
	var it *core.UpdItem
	if len(list) > 0 {
		it = &list[s.idx]
	}
	if cmd, ok := s.ui.listKey(k, it, ctx); ok {
		return s, cmd
	}
	if cmd, ok := queueKey(k, d); ok {
		return s, cmd
	}
	return s, nil
}

// Hints lists the keys.
func (s *UpdStore) Hints(ctx Context) []components.KeyHint {
	h := updHint("c", "check", "o", "sort", "t", "automatic updates…")
	if len(s.list(ctx.Data.Updater)) > 0 {
		h = append(h, updHint("space", "select", "a", "all", "u", "update…", "U", "update all…")...)
	}
	return h
}

// View renders the tab.
func (s *UpdStore) View(ctx Context) string {
	return headed(ctx, "Program Updater", "Programs, Windows, Store and components up to date, in a single queue.", s.body)
}

func (s *UpdStore) body(ctx Context) string {
	t := ctx.Theme
	d := ctx.Data.Updater
	w := ctx.Width()
	auto := "Store automatic updates: " + t.Muted.Render("unknown")
	if d.StoreAuto != nil {
		if d.StoreAuto.On {
			auto = "Store automatic updates: " + t.Success.Render("On in Windows") + t.Muted.Render("  The Store installs new versions on its own when the PC is idle.")
		} else {
			auto = "Store automatic updates: " + t.Warning.Render("Off in Windows") + t.Muted.Render("  You update Store apps yourself.")
		}
	}
	head := []string{components.Truncate(auto, w), t.Muted.Render(components.Truncate("The Store updates on its own, but sometimes falls behind. Force it here.", w)),
		t.Muted.Render("Sort (o)  ") + t.Strong.Render(updSorts[s.sortBy][1]), ""}
	if !d.Checked() && !d.AppsScanning {
		return strings.Join(append(head, notChecked(ctx, w, "Check for updates to see which Store apps have a new version.")...), "\n")
	}
	list := s.list(d)
	s.idx = clampIdx(s.idx, len(list))
	lines := []string{t.Strong.Render("Pending")}
	selStart, selEnd := 0, 0
	for i, it := range list {
		if i == s.idx {
			selStart = len(lines)
		}
		lines = append(lines, s.ui.itemLines(ctx, d, it, i == s.idx, true, w)...)
		if i == s.idx {
			selEnd = len(lines)
		}
	}
	if len(list) == 0 {
		lines = append(lines, t.Success.Render("  ✓ The Store is up to date")+t.Muted.Render("  No Store apps have a new version."))
	}
	if d.Apps != nil {
		ok := d.Apps.StoreOK
		lines = append(lines, "", t.Strong.Render("Up to date")+"  "+t.Muted.Render(fmt.Sprintf("%d apps", len(ok))))
		for _, x := range ok {
			lines = append(lines, "  "+t.Success.Render("✓ ")+components.PadRight(components.Truncate(updater.DisplayName(x.Name), w/2), w/2)+
				t.Muted.Render("version "+firstNonEmptyS(updater.CleanVersion(x.Ver), "—")))
		}
	}
	avail := max(ctx.Height()-len(head), 4)
	return strings.Join(head, "\n") + "\n" + strings.Join(windowLines(lines, selStart, selEnd, avail), "\n")
}

// ---- Components -------------------------------------------------------------------

// UpdComponents is the Components tab: runtimes, the antivirus and the
// BIOS.
type UpdComponents struct {
	ui  *UpdaterUI
	idx int
}

// NewUpdComponents creates the tab.
func NewUpdComponents(ui *UpdaterUI) *UpdComponents { return &UpdComponents{ui: ui} }

// SelfScrolling: the tab fits itself to the height.
func (s *UpdComponents) SelfScrolling() bool { return true }

func (s *UpdComponents) list(d UpdaterView) []core.UpdItem {
	var out []core.UpdItem
	for _, it := range d.Items {
		if it.Cat == "runtimes" {
			out = append(out, it)
		}
	}
	if def, ok := d.Item("defender"); ok {
		out = append(out, def)
	}
	return out
}

// biosURL is the maker's support website.
func biosURL(maker string) string {
	m := strings.ToLower(maker)
	for _, x := range [][2]string{{"asus", "https://www.asus.com/support/"}, {"lenovo", "https://pcsupport.lenovo.com/"},
		{"dell", "https://www.dell.com/support/"}, {"hp", "https://support.hp.com/"}, {"msi", "https://www.msi.com/support"}} {
		if strings.Contains(m, x[0]) {
			return x[1]
		}
	}
	return ""
}

// Update handles keys.
func (s *UpdComponents) Update(msg tea.Msg, ctx Context) (Screen, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return s, nil
	}
	d := ctx.Data.Updater
	k := key.String()
	list := s.list(d)
	moveIdx(&s.idx, k, len(list))
	s.idx = clampIdx(s.idx, len(list))
	if cmd := checkKey(k, d, "all"); cmd != nil {
		return s, cmd
	}
	if k == "U" {
		return s, s.ui.updateAll("Update components", d.PendingIn("runtimes"), ctx)
	}
	var it *core.UpdItem
	if len(list) > 0 {
		it = &list[s.idx]
	}
	if cmd, ok := s.ui.listKey(k, it, ctx); ok {
		return s, cmd
	}
	if cmd, ok := queueKey(k, d); ok {
		return s, cmd
	}
	return s, nil
}

// Hints lists the keys.
func (s *UpdComponents) Hints(ctx Context) []components.KeyHint {
	h := updHint("c", "check")
	if len(s.list(ctx.Data.Updater)) > 0 {
		h = append(h, updHint("space", "select", "enter", "details", "u", "update…", "U", "update all…")...)
	}
	return h
}

// View renders the tab.
func (s *UpdComponents) View(ctx Context) string {
	return headed(ctx, "Program Updater", "Programs, Windows, Store and components up to date, in a single queue.", s.body)
}

func (s *UpdComponents) body(ctx Context) string {
	t := ctx.Theme
	d := ctx.Data.Updater
	w := ctx.Width()
	head := []string{t.Muted.Render(components.Truncate("Shared pieces that games and apps need to run. Updating them doesn't change your apps, it just makes them safer.", w)), ""}
	if !d.Checked() && !d.AppsScanning {
		return strings.Join(append(head, notChecked(ctx, w, "Check for updates to see which shared components (.NET, Visual C++, WebView2…) have a new version.")...), "\n")
	}
	list := s.list(d)
	s.idx = clampIdx(s.idx, len(list))
	var lines []string
	selStart, selEnd := 0, 0
	for i, it := range list {
		if i == s.idx {
			selStart = len(lines)
		}
		lines = append(lines, s.ui.itemLines(ctx, d, it, i == s.idx, true, w)...)
		if i == s.idx {
			selEnd = len(lines)
		}
	}
	if len(list) == 0 {
		lines = append(lines, t.Success.Render("✓ No component has a new version."))
	}
	if d.Win != nil {
		if _, ok := d.Item("defender"); !ok {
			lines = append(lines, "", t.Strong.Render("Antivirus"))
			if o := d.Win.Defender.Others; len(o) > 0 {
				lines = append(lines, wrapStyled(t.Muted, o[0]+" protects this PC and updates its own signatures. Defender is on standby, so its signatures don't need updating.", w)...)
			} else {
				lines = append(lines, t.Muted.Render("Defender isn't active right now."))
			}
		}
		bios := t.Strong.Render("System BIOS")
		var sub []string
		if d.Win.Maker != "" {
			sub = append(sub, d.Win.Maker)
		}
		if d.Win.BIOS != "" {
			sub = append(sub, "version "+d.Win.BIOS)
		}
		if len(sub) > 0 {
			bios += "  " + t.Muted.Render(strings.Join(sub, ", "))
		}
		lines = append(lines, "", bios)
		lines = append(lines, wrapStyled(t.Muted, "The manufacturer publishes the BIOS on its website or in its app (MyASUS, Lenovo Vantage…). ATLAS won't install it on its own: a power cut halfway could leave the PC unable to boot.", w)...)
		lines = append(lines, wrapStyled(t.Warning, "If you update it, plug in the charger and don't turn the PC off while it installs.", w)...)
		if u := biosURL(d.Win.Maker); u != "" {
			lines = append(lines, t.Subtle.Render("Support website: "+u))
		}
	}
	if d.Apps != nil {
		ok := d.Apps.RuntimesOK
		lines = append(lines, "", t.Strong.Render("Up to date")+"  "+t.Muted.Render(fmt.Sprintf("%d components", len(ok))))
		if len(ok) == 0 {
			lines = append(lines, t.Muted.Render("  Nothing else to show."))
		}
		for _, x := range ok {
			lines = append(lines, "  "+t.Success.Render("✓ ")+components.PadRight(components.Truncate(updater.DisplayName(x.Name), w/2), w/2)+
				t.Muted.Render("version "+firstNonEmptyS(updater.CleanVersion(x.Ver), "—")))
		}
	}
	avail := max(ctx.Height()-len(head), 4)
	return strings.Join(head, "\n") + "\n" + strings.Join(windowLines(lines, selStart, selEnd, avail), "\n")
}
