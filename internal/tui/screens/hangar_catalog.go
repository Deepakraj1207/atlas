package screens

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/hangar"
	"github.com/deepakraj1207/atlas/internal/tui/components"
)

// HgCatalog is App Hangar's Catalog tab: the categories, the filters, the
// search (the catalog, then winget) and the selection with its options.
type HgCatalog struct {
	search    textinput.Model
	searching bool
	cat       string // "all" or a category
	filter    string // all, new, sel
	idx       int
	namer     kitNamer
}

// HgSearchDelay is how long the search waits after the last key before
// asking winget, as StellarHub does.
var HgSearchDelay = 650 * time.Millisecond

// NewHgCatalog creates the tab.
func NewHgCatalog() *HgCatalog {
	in := textinput.New()
	in.Prompt = ""
	in.Placeholder = "Search apps, or anything on winget"
	in.CharLimit = 60
	in.Cursor.SetMode(cursor.CursorStatic)
	return &HgCatalog{search: in, cat: "all", filter: "all", namer: newKitNamer()}
}

// SelfScrolling: the tab fits itself to the height.
func (s *HgCatalog) SelfScrolling() bool { return true }

// CapturesInput while typing a search or a kit's name.
func (s *HgCatalog) CapturesInput() bool { return s.searching || s.namer.open }

// HandlesBack: Esc closes the name box or clears the search.
func (s *HgCatalog) HandlesBack(Context) bool {
	return s.searching || s.namer.open || s.search.Value() != ""
}

// Query is the search box's text.
func (s *HgCatalog) Query() string { return strings.TrimSpace(s.search.Value()) }

// hgRow is a line of the list: a category's heading, an app, the winget
// section's heading or one of its results or notes.
type hgRow struct {
	kind string // cat, app, wshead, ws, note
	cat  string
	app  core.HangarApp
	desc string
	ver  string
}

func (r hgRow) pickable() bool { return r.kind == "app" || r.kind == "ws" }

func (s *HgCatalog) matches(d HangarView, a hangar.App) bool {
	switch s.filter {
	case "new":
		if d.Inst[a.ID] {
			return false
		}
	case "sel":
		if !d.IsSel(a.ID) {
			return false
		}
	}
	q := s.Query()
	return q == "" || strings.Contains(fold(a.Name+" "+a.Pub+" "+a.ID+" "+a.Desc), fold(q))
}

// visible counts a category's apps the search and the filter leave.
func (s *HgCatalog) visible(d HangarView, cat string) []hangar.App {
	var out []hangar.App
	for _, a := range hangar.Catalog {
		if a.Cat == cat && s.matches(d, a) {
			out = append(out, a)
		}
	}
	return out
}

func (s *HgCatalog) rows(d HangarView) []hgRow {
	var out []hgRow
	for _, c := range hangar.Cats {
		if s.cat != "all" && s.cat != c.ID {
			continue
		}
		list := s.visible(d, c.ID)
		if len(list) == 0 {
			continue
		}
		out = append(out, hgRow{kind: "cat", cat: c.ID})
		for _, a := range list {
			out = append(out, hgRow{kind: "app", cat: c.ID, app: a.Hangar(), desc: a.Desc})
		}
	}
	q := s.Query()
	if len([]rune(q)) < 2 {
		return out
	}
	out = append(out, hgRow{kind: "wshead"})
	switch {
	case d.StatusKnown && !d.Status.Winget:
		out = append(out, hgRow{kind: "note", desc: "winget isn't available on this PC."})
	case d.Searching == q:
		out = append(out, hgRow{kind: "note", desc: "Searching winget…"})
	case d.SearchErr != "" && d.Search.Q == q:
		out = append(out, hgRow{kind: "note", desc: "Couldn't search winget: " + d.SearchErr + " Press Enter in the search to try again."})
	case d.Search.Q != q:
		out = append(out, hgRow{kind: "note", desc: fmt.Sprintf("Press Enter in the search to search winget for “%s”.", q)})
	default:
		n := 0
		for _, f := range rankFound(d.Search.Items, q) {
			if _, ok := hangar.Find(f.ID); ok {
				continue // shown above
			}
			pub := "winget"
			if f.Source == "msstore" {
				pub = "Microsoft Store"
			}
			out = append(out, hgRow{kind: "ws", app: core.HangarApp{ID: f.ID, Name: f.Name, Pub: pub, Source: f.Source}, ver: f.Version})
			n++
		}
		if n == 0 {
			out = append(out, hgRow{kind: "note", desc: "Nothing on winget matches that either."})
		}
		if d.Search.More > 0 {
			out = append(out, hgRow{kind: "note", desc: fmt.Sprintf("%d more results: type a more specific name.", d.Search.More)})
		}
	}
	return out
}

// rankFound orders winget's results: an exact name, then names that
// start with the query, contain it, or an ID that does; ties keep
// winget's order.
func rankFound(items []core.HangarFound, q string) []core.HangarFound {
	ql := fold(q)
	rank := func(f core.HangarFound) int {
		n := fold(f.Name)
		switch {
		case n == ql:
			return 0
		case strings.HasPrefix(n, ql):
			return 1
		case strings.Contains(n, ql):
			return 2
		case strings.Contains(fold(f.ID), ql):
			return 3
		}
		return 4
	}
	out := make([]core.HangarFound, 0, len(items))
	for r := 0; r <= 4; r++ {
		for _, f := range items {
			if rank(f) == r {
				out = append(out, f)
			}
		}
	}
	return out
}

func pickRows(rows []hgRow) []int {
	var out []int
	for i, r := range rows {
		if r.pickable() {
			out = append(out, i)
		}
	}
	return out
}

func (s *HgCatalog) current(d HangarView) (hgRow, bool) {
	rows := s.rows(d)
	p := pickRows(rows)
	if len(p) == 0 {
		return hgRow{}, false
	}
	s.idx = clampIdx(s.idx, len(p))
	return rows[p[s.idx]], true
}

func toggleCmd(d HangarView, a core.HangarApp) tea.Cmd {
	return send(HgSelectMsg{Apps: []core.HangarApp{a}, On: !d.IsSel(a.ID)})
}

// catAll selects a category's apps (those not installed, when installed
// apps are skipped), or clears them when all are picked.
func catAll(d HangarView, cat string) tea.Cmd {
	var all, pick []core.HangarApp
	n := 0
	for _, a := range hangar.Catalog {
		if a.Cat != cat {
			continue
		}
		all = append(all, a.Hangar())
		if d.IsSel(a.ID) {
			n++
		}
		if !d.Skipped(a.ID) {
			pick = append(pick, a.Hangar())
		}
	}
	full := len(pick) > 0
	for _, a := range pick {
		full = full && d.IsSel(a.ID)
	}
	if full || (len(pick) == 0 && n > 0) {
		return send(HgSelectMsg{Apps: all, On: false})
	}
	add := 0
	for _, a := range pick {
		if !d.IsSel(a.ID) {
			add++
		}
	}
	return send(HgSelectMsg{Apps: pick, On: true, Say: fmt.Sprintf("%s added from %s.", HgPlural(add, "1 app", "%d apps"), hangar.CatName(cat))})
}

// Update handles keys.
func (s *HgCatalog) Update(msg tea.Msg, ctx Context) (Screen, tea.Cmd) {
	d := ctx.Data.Hangar
	if m, ok := msg.(hgTypedMsg); ok {
		if m.q == s.Query() && len([]rune(m.q)) >= 2 && d.Search.Q != m.q && d.Searching != m.q {
			return s, send(HgSearchMsg{Q: m.q})
		}
		return s, nil
	}
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return s, nil
	}
	if s.namer.open {
		return s, s.namer.update(key)
	}
	if s.searching {
		switch key.String() {
		case "esc":
			s.searching = false
			s.search.Blur()
			s.search.SetValue("")
			s.idx = 0
		case "enter":
			s.searching = false
			s.search.Blur()
			if q := s.Query(); len([]rune(q)) >= 2 {
				return s, send(HgSearchMsg{Q: q})
			}
		case "down", "tab":
			s.searching = false
			s.search.Blur()
		default:
			before := s.search.Value()
			var cmd tea.Cmd
			s.search, cmd = s.search.Update(msg)
			if s.search.Value() == before {
				return s, cmd
			}
			s.idx = 0
			q := s.Query()
			return s, tea.Batch(cmd, tea.Tick(HgSearchDelay, func(time.Time) tea.Msg { return hgTypedMsg{q: q} }))
		}
		return s, nil
	}
	k := key.String()
	rows := s.rows(d)
	moveIdx(&s.idx, k, len(pickRows(rows)))
	cur, has := s.current(d)
	switch k {
	case "/":
		s.searching = true
		return s, s.search.Focus()
	case "esc":
		s.search.SetValue("")
		s.idx = 0
	case "f":
		next := map[string]string{"all": "new", "new": "sel", "sel": "all"}
		s.filter, s.idx = next[s.filter], 0
	case "]", "[":
		ids := []string{"all"}
		for _, c := range hangar.Cats {
			ids = append(ids, c.ID)
		}
		for i, id := range ids {
			if id == s.cat {
				step := 1
				if k == "[" {
					step = len(ids) - 1
				}
				s.cat, s.idx = ids[(i+step)%len(ids)], 0
				break
			}
		}
	case " ", "enter":
		if has {
			return s, toggleCmd(d, cur.app)
		}
	case "a":
		if has && cur.kind == "app" {
			return s, catAll(d, cur.cat)
		}
	case "s":
		o := d.Opts
		o.Scope = map[string]string{"": "user", "user": "machine", "machine": ""}[o.Scope]
		return s, send(HgOptsMsg{Opts: o})
	case "n":
		o := d.Opts
		o.Skip = !o.Skip
		return s, send(HgOptsMsg{Opts: o})
	case "i":
		return s, hgInstall(ctx, d.Sel, true)
	case "C":
		if len(d.Sel) > 0 {
			return s, send(HgClearSelMsg{})
		}
	case "u":
		if len(d.SelUndo) > 0 {
			return s, send(HgUndoMsg{What: "sel"})
		}
	case "K":
		return s, s.namer.start(d.Sel)
	case "c":
		if !d.Scanning {
			return s, send(HgScanMsg{})
		}
	}
	return s, nil
}

// Hints lists the keys.
func (s *HgCatalog) Hints(ctx Context) []components.KeyHint {
	if s.namer.open {
		return updHint("enter", "save", "esc", "cancel")
	}
	if s.searching {
		return updHint("enter", "search winget", "esc", "clear")
	}
	d := ctx.Data.Hangar
	h := updHint("space", "select", "/", "search", "f", "filter", "[ ]", "category", "a", "whole category")
	if len(d.Sel) > 0 {
		h = append(h, updHint("i", "install…", "K", "save as a kit", "C", "clear")...)
	}
	if len(d.SelUndo) > 0 {
		h = append(h, updHint("u", "undo")...)
	}
	return append(h, updHint("s", "for whom", "n", "skip installed", "c", "check again")...)
}

func (s *HgCatalog) filterLine(ctx Context) string {
	t := ctx.Theme
	var parts []string
	for _, f := range []struct{ id, label string }{{"all", "All"}, {"new", "Not installed"}, {"sel", "Selected"}} {
		if f.id == s.filter {
			parts = append(parts, t.Accent.Bold(true).Render(f.label))
		} else {
			parts = append(parts, t.Muted.Render(f.label))
		}
	}
	return strings.Join(parts, t.Subtle.Render(" · "))
}

func (s *HgCatalog) catLine(ctx Context, d HangarView) string {
	t := ctx.Theme
	tot := 0
	for _, c := range hangar.Cats {
		tot += len(s.visible(d, c.ID))
	}
	name, n := "All apps", tot
	if s.cat != "all" {
		name, n = hangar.CatName(s.cat), len(s.visible(d, s.cat))
	}
	return t.Subtle.Render("Category  ") + t.Strong.Render(name) + t.Muted.Render(fmt.Sprintf(" (%d)", n)) + t.Subtle.Render("  [ and ] change it")
}

func scanLine(d HangarView) string {
	switch {
	case d.StatusKnown && !d.Status.Winget:
		return ""
	case d.Scanning:
		return "Checking what's installed…"
	case d.ScanErr != "":
		return "Couldn't check what's installed."
	case d.Scanned:
		return fmt.Sprintf("%d of these are installed", d.CatalogInstalled())
	}
	return ""
}

// side is the "Ready to install" panel.
func (s *HgCatalog) side(ctx Context, d HangarView, w, h int) []string {
	t := ctx.Theme
	n := len(d.Sel)
	togo := len(d.ToInstall(d.Sel))
	skip := n - togo
	lines := []string{t.Strong.Render("Ready to install")}
	lines = append(lines, t.Accent.Bold(true).Render(fmt.Sprint(n))+" "+t.Muted.Render(plural(n, "app selected", "apps selected")))
	sub := "Pick apps on the left, or start from a kit."
	switch {
	case n > 0 && skip > 0:
		sub = HgPlural(skip, "1 is already installed and will be skipped.", "%d are already installed and will be skipped.")
	case n > 0:
		sub = "They install silently, one after another."
	}
	lines = append(lines, wrapStyled(t.Subtle, sub, w)...)
	lines = append(lines, "")
	listRoom := max((h-len(lines)-7)/2, 1)
	if n == 0 {
		lines = append(lines, t.Muted.Render("Nothing selected yet"))
	}
	for i := n - 1; i >= 0 && n-1-i < listRoom; i-- {
		a := d.Sel[i]
		sub := a.Pub
		if sub == "" {
			if c, ok := hangar.Find(a.ID); ok {
				sub = hangar.CatName(c.Cat)
			} else {
				sub = "winget"
			}
		}
		if d.Inst[a.ID] {
			sub = "Installed, will be updated"
			if d.Opts.Skip {
				sub = "Installed, will be skipped"
			}
		}
		lines = append(lines, components.Truncate(a.Name, w), components.Truncate("  "+t.Subtle.Render(sub), w))
	}
	if n > listRoom {
		lines = append(lines, t.Subtle.Render(fmt.Sprintf("and %d more", n-listRoom)))
	}
	scope := map[string]string{"": "Default", "user": "Just me", "machine": "Everyone"}[d.Opts.Scope]
	skipTxt := "off"
	if d.Opts.Skip {
		skipTxt = "on"
	}
	lines = append(lines, "", t.Subtle.Render("Install for  ")+t.Strong.Render(scope)+t.Subtle.Render("  (s)"),
		t.Subtle.Render("Skip what is already installed  ")+t.Strong.Render(skipTxt)+t.Subtle.Render("  (n)"))
	btn := "Install"
	if togo > 0 {
		btn = HgPlural(togo, "Install 1 app", "Install %d apps")
	}
	if togo > 0 && (d.Status.Winget || !d.StatusKnown) {
		lines = append(lines, "", t.Accent.Bold(true).Render("i  "+btn))
	} else {
		lines = append(lines, "", t.Subtle.Render(btn))
	}
	return lines
}

// View renders the tab.
func (s *HgCatalog) View(ctx Context) string {
	return headed(ctx, "App Hangar", "Pick the apps you want and install them all at once.", s.body)
}

func (s *HgCatalog) body(ctx Context) string {
	t := ctx.Theme
	d := ctx.Data.Hangar
	w := ctx.Width()
	if s.namer.open {
		return strings.Join(s.namer.view(ctx, w), "\n")
	}
	wide := w >= 100
	listW, sideW := w, 0
	if wide {
		sideW = 34
		listW = w - sideW - 3
	}
	var head []string
	if d.StatusKnown && !d.Status.Winget {
		head = append(head, wrapStyled(t.Warning, "winget isn't available on this PC, so App Hangar can't install apps. Install or update App Installer from the Microsoft Store, then come back.", listW)...)
	}
	sl := ""
	if s.searching || s.search.Value() != "" {
		sl = t.Subtle.Render("Search  ") + s.search.View()
	} else {
		sl = t.Subtle.Render("/ search apps, or anything on winget")
	}
	head = append(head, sl)
	right := scanLine(d)
	fl := s.filterLine(ctx)
	if right != "" {
		gap := listW - lipgloss.Width(fl) - lipgloss.Width(right)
		if gap >= 2 {
			fl += strings.Repeat(" ", gap) + t.Subtle.Render(right)
		} else {
			fl += "  " + t.Subtle.Render(right)
		}
	}
	head = append(head, components.Truncate(fl, listW), components.Truncate(s.catLine(ctx, d), listW))
	if !wide {
		n, togo := len(d.Sel), len(d.ToInstall(d.Sel))
		line := "Ready to install: " + HgPlural(n, "1 app selected", "%d apps selected")
		if n > togo {
			line += HgPlural(n-togo, ", 1 will be skipped", ", %d will be skipped")
		}
		line += " · for " + map[string]string{"": "Default", "user": "Just me", "machine": "Everyone"}[d.Opts.Scope]
		head = append(head, t.Muted.Render(components.Truncate(line, listW)))
	}
	head = append(head, "")

	rows := s.rows(d)
	picks := pickRows(rows)
	s.idx = clampIdx(s.idx, len(picks))
	selRow := -1
	if len(picks) > 0 {
		selRow = picks[s.idx]
	}
	var lines []string
	selStart, selEnd := 0, 0
	nameW := min(max(listW/3, 18), 30)
	for i, r := range rows {
		if i == selRow {
			selStart = len(lines)
		}
		switch r.kind {
		case "cat":
			all := 0
			sel := 0
			for _, a := range hangar.Catalog {
				if a.Cat == r.cat {
					all++
					if d.IsSel(a.ID) {
						sel++
					}
				}
			}
			cnt := nApps(all)
			if sel > 0 {
				cnt = fmt.Sprintf("%d of %d selected", sel, all)
			}
			if len(lines) > 0 {
				lines = append(lines, "")
			}
			lines = append(lines, components.Truncate(t.Strong.Render(hangar.CatName(r.cat))+"  "+t.Subtle.Render(cnt), listW))
		case "wshead":
			text := ""
			switch {
			case d.Searching == s.Query():
				text = "Searching winget…"
			case d.Search.Q == s.Query() && d.SearchErr == "":
				text = HgPlural(len(d.Search.Items), "1 result", "%d results")
			}
			lines = append(lines, "", components.Truncate(t.Strong.Render("More on winget")+"  "+t.Subtle.Render(text), listW))
		case "note":
			lines = append(lines, wrapStyled(t.Muted, "  "+r.desc, listW)...)
		case "app", "ws":
			box := t.Subtle.Render("[ ]")
			if d.IsSel(r.app.ID) {
				box = t.Accent.Render("[✓]")
			}
			prefix, name := "  ", components.PadRight(components.Truncate(r.app.Name, nameW), nameW)
			if i == selRow {
				prefix, name = t.Accent.Render("› "), t.Accent.Bold(true).Render(name)
			}
			sub := t.Muted.Render(r.desc)
			if r.kind == "ws" {
				sub = t.Subtle.Render(strings.TrimSpace(r.app.ID + "  " + r.ver + "  " + r.app.Pub))
			}
			if d.Inst[r.app.ID] {
				sub = t.Success.Render("✓ Installed")
			}
			if ctx.Advanced() && r.kind == "app" && !d.Inst[r.app.ID] {
				sub = t.Subtle.Render(r.app.ID)
			}
			lines = append(lines, components.Truncate(prefix+box+" "+name+"  "+sub, listW))
		}
		if i == selRow {
			selEnd = len(lines)
		}
	}
	if len(rows) == 0 {
		msg := "Nothing selected yet. Pick apps here or start from a kit."
		switch {
		case s.Query() != "":
			msg = fmt.Sprintf("Nothing in the catalog matches “%s”.", s.Query())
		case s.filter == "new":
			msg = "You already have all of these."
		case s.filter == "all":
			msg = "Nothing here."
		}
		lines = append(lines, t.Muted.Render(msg))
	}
	avail := max(ctx.Height()-len(head), 4)
	list := windowLines(lines, selStart, selEnd, avail)
	body := append(head, list...)
	if !wide {
		return strings.Join(body, "\n")
	}
	side := s.side(ctx, d, sideW, ctx.Height())
	n := max(len(body), len(side))
	out := make([]string, n)
	for i := 0; i < n; i++ {
		l, r := "", ""
		if i < len(body) {
			l = body[i]
		}
		if i < len(side) {
			r = side[i]
		}
		out[i] = components.PadRight(components.Truncate(l, listW), listW) + t.Subtle.Render(" │ ") + r
	}
	return strings.Join(out, "\n")
}
