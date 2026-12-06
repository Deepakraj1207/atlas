package screens

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/components"
	"github.com/deepakraj1207/atlas/internal/tui/theme"
)

// Storage Checker: StellarHub's six tabs. The Map draws the drive as
// blocks (the bigger the block, the more space it takes); Folders is the
// tree; File types, Largest and Duplicates list what takes the space;
// Compare shows what changed since the previous scan. Scanning only
// reads; sending a file to the Recycle Bin is previewed and can be undone.

const (
	StorMap = iota
	StorFolders
	StorTypes
	StorLargest
	StorDups
	StorCompare
)

var storTabs = []string{"Map", "Folders", "File types", "Largest", "Duplicates", "Compare"}

// StorageTabNames are the tabs' names, in order.
func StorageTabNames() []string { return append([]string(nil), storTabs...) }

// DupMinMB are the duplicate search's minimum sizes.
var DupMinMB = []int{1, 10, 100}

// StorageShared is what the Storage Checker's tabs share: the place to
// scan, the type highlighted on the map, and the folder the Folders tab
// should open down to.
type StorageShared struct {
	// Place is the chosen place; len(places) is "Other folder".
	Place    int
	Other    string
	chosen   bool
	HideFree bool
	// Highlight is the file type highlighted on the map ("" for none).
	Highlight string
	// Reveal is the folder the Folders tab opens down to, once.
	Reveal *core.StorageNode
}

// NewStorageShared creates the shared state for one Storage Checker.
func NewStorageShared() *StorageShared { return &StorageShared{} }

// target is the place a scan would look through.
func (sh *StorageShared) target(d DataView) string {
	places := d.StoragePlaces
	if !sh.chosen {
		for i, p := range places {
			if p.System {
				sh.Place = i
				break
			}
		}
	}
	if sh.Place >= len(places) && sh.Other != "" {
		return sh.Other
	}
	if sh.Place < len(places) {
		return places[sh.Place].Path
	}
	if len(places) > 0 {
		return places[0].Path
	}
	return ""
}

// Storage is one of the Storage Checker's tabs.
type Storage struct {
	tab int
	sh  *StorageShared
	off int

	// Map: the folder shown, the selected block, the place chooser.
	scan     *core.StorageScan
	cur      *core.StorageNode
	sel      map[*core.StorageNode]int
	choosing bool
	typing   bool
	in       textinput.Model

	// Folders: open folders, the selected row, the order.
	open  map[*core.StorageNode]bool
	row   int
	order int

	// File types, Largest, Duplicates, Compare: the selection and order.
	cursor    int
	filtering bool
	query     string
	minIdx    int
	keep      map[int]int // duplicate group -> the copy kept
	shut      map[int]bool
	dups      *core.StorageDups
}

// NewStorage creates one of the tabs (StorMap … StorCompare); every tab of
// one Storage Checker shares sh.
func NewStorage(tab int, sh *StorageShared) *Storage {
	in := textinput.New()
	in.Prompt = ""
	in.CharLimit = 400
	in.Cursor.SetMode(cursor.CursorStatic)
	if sh == nil {
		sh = NewStorageShared()
	}
	return &Storage{tab: tab, sh: sh, in: in, sel: map[*core.StorageNode]int{}, open: map[*core.StorageNode]bool{}}
}

// Tab is which tab this is.
func (s *Storage) Tab() int { return s.tab }

// SelfScrolling: each tab fits itself to the height.
func (s *Storage) SelfScrolling() bool { return true }

// CapturesInput is true while a folder or a filter is typed.
func (s *Storage) CapturesInput() bool { return s.typing || s.filtering }

// HandlesBack: Esc goes up a folder on the Map, or closes the chooser.
func (s *Storage) HandlesBack(ctx Context) bool {
	switch s.tab {
	case StorMap:
		return s.choosing || (s.cur != nil && s.cur.Parent != nil && ctx.Data.StorageRun == nil)
	case StorLargest:
		return s.query != ""
	}
	return false
}

// sync follows a new scan: back to its top.
func (s *Storage) sync(d DataView) {
	if d.StorageScan != s.scan {
		s.scan = d.StorageScan
		s.cur, s.sel, s.open, s.row, s.cursor, s.off = nil, map[*core.StorageNode]int{}, map[*core.StorageNode]bool{}, 0, 0, 0
		if s.scan != nil {
			s.cur = s.scan.Root
			s.open[s.scan.Root] = true
			s.choosing = false
		}
	}
	if d.StorageDups != s.dups {
		s.dups, s.keep, s.shut = d.StorageDups, map[int]int{}, map[int]bool{}
		if s.tab == StorDups {
			s.cursor = 0
		}
	}
}

// Update handles keys.
func (s *Storage) Update(msg tea.Msg, ctx Context) (Screen, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return s, nil
	}
	d := ctx.Data
	if !d.StorageAvailable {
		return s, nil
	}
	s.sync(d)
	k := key.String()
	if s.typing {
		return s, s.typeKey(key, ctx)
	}
	if s.filtering {
		return s, s.filterKey(key)
	}
	if d.StorageRun != nil {
		if k == "x" && !d.StorageRun.Cancelling {
			return s, send(CancelStorageScanMsg{})
		}
		if s.tab != StorMap && k == "enter" {
			return s, send(OpenTabMsg{Name: storTabs[StorMap]})
		}
		return s, nil
	}
	if s.tab == StorMap && (s.choosing || d.StorageScan == nil) {
		return s, s.chooseKey(k, ctx)
	}
	if d.StorageScan == nil {
		if k == "enter" {
			if t := s.sh.target(d); t != "" {
				return s, tea.Batch(send(OpenTabMsg{Name: storTabs[StorMap]}), send(StartStorageScanMsg{Path: t}))
			}
		}
		return s, nil
	}
	switch k {
	case "pgdown":
		s.off += max(ctx.Height()-6, 3)
		return s, nil
	case "pgup":
		s.off = max(s.off-max(ctx.Height()-6, 3), 0)
		return s, nil
	case "u":
		if len(d.StorageUndo) > 0 {
			return s, send(ShowActionPreviewMsg{Plan: RestorePlan(d.StorageUndo), Confirm: RestoreFilesMsg{Files: d.StorageUndo}})
		}
		return s, nil
	}
	switch s.tab {
	case StorMap:
		return s, s.mapKey(k, ctx)
	case StorFolders:
		return s, s.foldersKey(k, ctx)
	case StorTypes:
		return s, s.typesKey(k, ctx)
	case StorLargest:
		return s, s.largestKey(k, ctx)
	case StorDups:
		return s, s.dupsKey(k, ctx)
	}
	return s, s.compareKey(k, ctx)
}

// chooseKey moves through the places; Enter scans the chosen one.
func (s *Storage) chooseKey(k string, ctx Context) tea.Cmd {
	d := ctx.Data
	n := len(d.StoragePlaces) + 1 // and "Other folder"
	s.sh.target(d)
	switch k {
	case "up", "k":
		s.sh.Place, s.sh.chosen = max(s.sh.Place-1, 0), true
	case "down", "j":
		s.sh.Place, s.sh.chosen = min(s.sh.Place+1, n-1), true
	case "esc":
		if s.choosing && d.StorageScan != nil {
			s.choosing = false
		}
	case "enter", " ":
		if s.sh.Place >= len(d.StoragePlaces) {
			s.typing = true
			s.in.SetValue(s.sh.Other)
			s.in.CursorEnd()
			s.in.Focus()
			return nil
		}
		if t := s.sh.target(d); t != "" {
			s.choosing = false
			return send(StartStorageScanMsg{Path: t})
		}
	}
	return nil
}

func (s *Storage) typeKey(key tea.KeyMsg, ctx Context) tea.Cmd {
	switch key.String() {
	case "esc":
		s.typing = false
		s.in.Blur()
		return nil
	case "enter":
		p := strings.TrimSpace(s.in.Value())
		s.typing = false
		s.in.Blur()
		if p == "" {
			return nil
		}
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
		s.sh.Other, s.sh.Place, s.sh.chosen = p, len(ctx.Data.StoragePlaces), true
		s.choosing = false
		return send(StartStorageScanMsg{Path: p})
	}
	var cmd tea.Cmd
	s.in, cmd = s.in.Update(key)
	return cmd
}

// Hints lists the open tab's keys.
func (s *Storage) Hints(ctx Context) []components.KeyHint {
	d := ctx.Data
	s.sync(d)
	h := func(k, desc string) components.KeyHint { return components.KeyHint{Key: k, Desc: desc} }
	switch {
	case !d.StorageAvailable:
		return nil
	case s.typing:
		return []components.KeyHint{h("enter", "scan this folder"), h("esc", "cancel")}
	case s.filtering:
		return []components.KeyHint{h("enter", "done"), h("esc", "clear")}
	case d.StorageRun != nil:
		out := []components.KeyHint{h("x", "cancel")}
		if s.tab != StorMap {
			out = append(out, h("enter", "go to the Map"))
		}
		return out
	case s.tab == StorMap && (s.choosing || d.StorageScan == nil):
		out := []components.KeyHint{h("↑/↓", "choose"), h("enter", "scan")}
		if s.choosing {
			out = append(out, h("esc", "back to the map"))
		}
		return out
	case d.StorageScan == nil:
		return []components.KeyHint{h("enter", "scan")}
	}
	var out []components.KeyHint
	switch s.tab {
	case StorMap:
		out = append(out, h("↑/↓", "choose"), h("enter", "zoom in"), h("backspace", "up one level"), h("c", "highlight a type"),
			h("f", "free space"), h("o", "show in file manager"), h("v", "view in Folders"), h("s", "scan again"), h("n", "another drive"))
	case StorFolders:
		out = append(out, h("↑/↓", "choose"), h("enter", "open or close"), h("backspace", "parent"), h("s", "sort"), h("c", "collapse all"), h("o", "show in file manager"))
	case StorTypes:
		out = append(out, h("↑/↓", "choose"), h("enter", "highlight on the map"), h("s", "sort"))
	case StorLargest:
		out = append(out, h("↑/↓", "choose"), h("d", "send to the "+core.RecycleBinName()), h("o", "show in file manager"), h("f", "filter"), h("s", "sort"))
	case StorDups:
		switch {
		case d.StorageDupRun != nil:
			out = append(out, h("x", "cancel"))
		case d.StorageDups == nil:
			out = append(out, h("s", "minimum size"), h("enter", "find"))
		default:
			out = append(out, h("↑/↓", "choose"), h("enter", "open, or keep this copy"), h("d", "delete the other copies"), h("a", "delete all copies"), h("s", "sort"), h("r", "search again"))
		}
	case StorCompare:
		out = append(out, h("↑/↓", "scroll"), h("s", "sort"))
	}
	if len(d.StorageUndo) > 0 {
		out = append(out, h("u", "undo"))
	}
	return out
}

// View draws the open tab.
func (s *Storage) View(ctx Context) string {
	w := ctx.Width()
	d := ctx.Data
	s.sync(d)
	t := ctx.Theme
	head := pageHead(ctx, storTabs[s.tab], s.subtitle(ctx), w) + "\n\n"
	avail := max(ctx.Height()-strings.Count(head, "\n"), 3)
	if !d.StorageAvailable {
		return head + components.ErrorState{Title: "The Storage Checker is unavailable", Summary: "ATLAS couldn't set it up."}.Render(t, w)
	}
	var lines []string
	switch {
	case d.StorageRun != nil && s.tab == StorMap:
		lines = s.scanningView(ctx, w)
	case d.StorageRun != nil:
		lines = s.waitView(ctx, w)
	case s.tab == StorMap && (s.choosing || d.StorageScan == nil):
		lines = s.idleView(ctx, w)
	case d.StorageScan == nil:
		lines = s.scanFirstView(ctx, w)
	case s.tab == StorMap:
		return head + s.mapView(ctx, w, avail)
	case s.tab == StorFolders:
		return head + s.foldersView(ctx, w, avail)
	case s.tab == StorTypes:
		lines = s.typesView(ctx, w, avail)
	case s.tab == StorLargest:
		return head + s.largestView(ctx, w, avail)
	case s.tab == StorDups:
		return head + s.dupsView(ctx, w, avail)
	default:
		lines = s.compareView(ctx, w)
	}
	return head + scrollLines(t, lines, avail, &s.off)
}

func (s *Storage) subtitle(ctx Context) string {
	d := ctx.Data
	sc := d.StorageScan
	switch {
	case d.StorageRun != nil:
		return "Scanning " + targetShort(d.StorageRun.Root) + ". Nothing is changed"
	case sc == nil:
		return "What takes up space on your drives. Scanning changes nothing"
	}
	name := targetShort(sc.Target)
	switch s.tab {
	case StorFolders:
		return fmt.Sprintf("%s: %s in %s files", name, core.StorageBytes(sc.Root.Size), grouped(sc.Root.Files))
	case StorTypes:
		return "How much space each file type takes on " + name
	case StorLargest:
		return "The largest files on " + name + ", to decide what you don't need"
	case StorDups:
		return "Files repeated on " + name + ", compared by their content"
	case StorCompare:
		return "What changed on " + name + " since the previous scan"
	}
	return name + " as blocks: the bigger the block, the more space it takes"
}

// --- before and during a scan --------------------------------------------------

// targetShort is "C:" for a drive, the folder's name otherwise.
func targetShort(p string) string {
	p = strings.TrimRight(p, `\/`)
	if p == "" {
		return "/"
	}
	if len(p) == 2 && p[1] == ':' {
		return p
	}
	return filepath.Base(p)
}

// whenText is "today, 15:04" or "2 Jan, 15:04".
func whenText(t, now time.Time) string {
	t = t.Local()
	if t.Format("2006-01-02") == now.Local().Format("2006-01-02") {
		return "today, " + t.Format("15:04")
	}
	return t.Format("2 Jan, 15:04")
}

func (s *Storage) idleView(ctx Context, w int) []string {
	t := ctx.Theme
	d := ctx.Data
	target := s.sh.target(d)
	tgt := strings.TrimRight(target, `\`)
	var lines []string
	if d.StorageErr != "" {
		lines = append(lines, t.Danger.Render(components.Truncate("! The scan couldn't run: "+core.Sentence(d.StorageErr), w)), "")
	}
	last := d.StorageLasts[target]
	if last != nil {
		lines = append(lines, t.Muted.Render("Last scan: "+whenText(last.When, ctx.Now))+t.Subtle.Render(" · ")+
			t.Body.Render(fmt.Sprintf("%s in %s files", core.StorageBytes(last.Size), grouped(last.Files))), "")
	}
	if tgt != "" {
		lines = append(lines, t.Heading.Render(components.Truncate("See what takes up space on "+tgt, w)))
	}
	text := "The scan reads every folder and draws a map of the drive: the bigger the block, the more space it takes. Nothing is changed."
	if last != nil {
		text = "The map shows the result of a new scan: it reads every folder again, so it is always current. Nothing is changed."
	}
	lines = append(lines, wrapLines(text, w)...)
	lines = append(lines, "")
	var rows []string
	labelW := 12
	for _, p := range d.StoragePlaces {
		labelW = max(labelW, lipgloss.Width(p.Label))
	}
	labelW = min(labelW, max((w-8)/2, 10))
	for i, p := range d.StoragePlaces {
		space := ""
		if p.Total > 0 {
			space = fmt.Sprintf("%s free of %s", core.StorageBytes(int64(p.Free)), core.StorageBytes(int64(p.Total)))
		}
		rows = append(rows, s.placeRow(t, i == s.sh.Place, p.Label, space, labelW, w-4))
	}
	other := "Other folder…"
	if s.sh.Other != "" {
		other = "Other folder: " + s.sh.Other
	}
	rows = append(rows, s.placeRow(t, s.sh.Place >= len(d.StoragePlaces), other, "", max(labelW, w-10), w-4)) // no space column: the whole width
	if s.typing {
		rows = append(rows, "", t.Muted.Render("Folder to scan: ")+s.in.View())
	}
	rows = append(rows, "", t.Muted.Render(components.Truncate("Enter scans "+orDash(tgt)+".", w-4)))
	lines = append(lines, box(t, "Where to look", rows, w)...)
	return lines
}

func orDash(s string) string {
	if s == "" {
		return "the chosen place"
	}
	return s
}

func (s *Storage) placeRow(t theme.Theme, on bool, label, space string, labelW, w int) string {
	l := components.PadRight(components.Truncate(label, labelW), labelW)
	if on {
		return components.Truncate(t.Accent.Render("› ")+t.Accent.Bold(true).Render(l)+"  "+t.Muted.Render(space), w)
	}
	return components.Truncate("  "+t.Body.Render(l)+"  "+t.Subtle.Render(space), w)
}

func (s *Storage) scanningView(ctx Context, w int) []string {
	t := ctx.Theme
	r := ctx.Data.StorageRun
	p := r.Progress
	bw := min(max(w-8, 10), 60)
	rows := []string{
		t.Strong.Render(grouped(p.Files)) + t.Muted.Render(" files read · ") + t.Strong.Render(core.StorageBytes(p.Bytes)) + t.Muted.Render(" · "+spanSeconds(ctx.Now.Sub(r.Started))),
		meterBar(t, p.Frac*100, bw, theme.ToneOK),
		t.Subtle.Render(middleCut(orText(p.Current, "Preparing the scan…"), w-6)),
	}
	if p.Rate > 0 {
		rows = append(rows, t.Muted.Render(fmt.Sprintf("%s files per second", grouped(int64(roundRate(p.Rate))))))
	}
	rows = append(rows, "")
	if r.Cancelling {
		rows = append(rows, t.Warning.Render("Cancelling…"))
	} else {
		rows = append(rows, t.Muted.Render("x cancels: the views keep the scan they had"))
	}
	return box(t, "Scanning "+targetShort(r.Root), rows, w)
}

// roundRate rounds a rate so its digits don't flicker: to tens, hundreds…
func roundRate(r float64) float64 {
	m := 1.0
	for r/m >= 100 {
		m *= 10
	}
	return float64(int64(r/m)) * m
}

func orText(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// middleCut shortens a path in the middle, so its start and end show.
func middleCut(s string, w int) string {
	r := []rune(s)
	if len(r) <= w || w < 8 {
		return components.Truncate(s, w)
	}
	a := (w - 1) * 2 / 5
	return string(r[:a]) + "…" + string(r[len(r)-(w-1-a):])
}

func (s *Storage) waitView(ctx Context, w int) []string {
	t := ctx.Theme
	p := ctx.Data.StorageRun.Progress
	return box(t, "Scanning… (see Map)", []string{
		t.Muted.Render(grouped(p.Files) + " files read"),
		meterBar(t, p.Frac*100, min(max(w-8, 10), 60), theme.ToneOK),
		"",
		t.Muted.Render("Enter goes to the Map · x cancels"),
	}, w)
}

var storFirst = map[int]string{
	StorFolders: "The folder tree comes from the scan: size, files and date of every folder.",
	StorTypes:   "See how much space each file type takes: videos, games, programs, caches…",
	StorLargest: "Your largest files show up here, so you can decide what you don't need.",
	StorDups:    "Finds repeated files by comparing their content, not just the name.",
	StorCompare: "Every scan is saved. With two, you'll see which folders grew and which large files are new.",
}

func (s *Storage) scanFirstView(ctx Context, w int) []string {
	t := ctx.Theme
	tgt := strings.TrimRight(s.sh.target(ctx.Data), `\`)
	rows := wrapLines(storFirst[s.tab], w-4)
	rows = append(rows, "", t.Accent.Render("Enter scans "+orDash(tgt)))
	return box(t, "Scan a drive first", rows, w)
}

// --- shared drawing -----------------------------------------------------------

// storageColors are StellarHub's colours of the file types.
var storageColors = map[string]string{
	"game": "#FF7A66", "exe": "#6FA8FF", "video": "#F4C26B", "vm": "#9ED6FF", "audio": "#7FE0B4", "ai": "#E0E57A",
	"cache": "#8E9BB3", "plugin": "#5FD3C6", "inst": "#D98E73", "archive": "#FFB27A", "image": "#FF9ECF", "doc": "#C9D4E8",
	"code": "#A8D672", "system": "#7C8AA5", "other": "#B9A88C", "free": "#1C2436",
}

func typeColor(typ string) string {
	if c, ok := storageColors[typ]; ok {
		return c
	}
	return storageColors["other"]
}

// shade scales a colour's brightness; mix moves it towards another.
func shade(hex string, f float64) lipgloss.Color {
	r, g, b := rgb(hex)
	cl := func(v float64) int { return int(min(max(v, 0), 255)) }
	return lipgloss.Color(fmt.Sprintf("#%02X%02X%02X", cl(float64(r)*f), cl(float64(g)*f), cl(float64(b)*f)))
}

func mix(hex, to string, k float64) lipgloss.Color {
	r, g, b := rgb(hex)
	r2, g2, b2 := rgb(to)
	m := func(a, b int) int { return int(float64(a)*(1-k) + float64(b)*k) }
	return lipgloss.Color(fmt.Sprintf("#%02X%02X%02X", m(r, r2), m(g, g2), m(b, b2)))
}

func rgb(hex string) (int, int, int) {
	var r, g, b int
	fmt.Sscanf(strings.TrimPrefix(hex, "#"), "%02x%02x%02x", &r, &g, &b)
	return r, g, b
}

// swatch is a small block in a type's colour.
func swatch(typ string) string {
	return lipgloss.NewStyle().Foreground(lipgloss.Color(typeColor(typ))).Render("■")
}

// typeBar is a bar in a type's colour.
func typeBar(t theme.Theme, frac float64, w int, typ string) string {
	frac = min(max(frac, 0), 1)
	n := int(frac*float64(w) + .5)
	if frac > 0 && n == 0 {
		n = 1
	}
	return lipgloss.NewStyle().Foreground(lipgloss.Color(typeColor(typ))).Render(strings.Repeat("█", n)) + t.Subtle.Render(strings.Repeat("░", w-n))
}

// pct is StellarHub's share: "<0.1%" below a tenth of a percent.
func pct(v float64) string {
	if v*100 < .1 {
		return "<0.1%"
	}
	return fmt.Sprintf("%.1f%%", v*100)
}

func storDate(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	return t.Local().Format("2 Jan 2006")
}

func gb(b int64) string { return fmt.Sprintf("%.1f", float64(b)/(1<<30)) }

// --- previews -----------------------------------------------------------------

func fileList(files []core.StorageFile) []string {
	var out []string
	for i, f := range files {
		if i == 8 {
			out = append(out, fmt.Sprintf("and %d more", len(files)-8))
			break
		}
		out = append(out, fmt.Sprintf("%s (%s)", f.Path, core.StorageBytes(f.Size)))
	}
	return out
}

func filesSize(files []core.StorageFile) int64 {
	var n int64
	for _, f := range files {
		n += f.Size
	}
	return n
}

// RecyclePlan previews sending files to the Recycle Bin. Enter confirms:
// they can be put back.
func RecyclePlan(files []core.StorageFile, dups bool) core.ActionPlan {
	bin := core.RecycleBinName()
	size := core.StorageBytes(filesSize(files))
	p := core.ActionPlan{
		Available:   len(files) > 0,
		WhatChanges: fileList(files),
		Safety:      "Folders ATLAS never touches are refused, and a file the " + bin + " can't take (no " + bin + " on its drive, or too big for it) is left where it is: you'll be asked separately.",
		Reversible:  "u puts it back, or restore it from the " + bin + " yourself.",
	}
	switch {
	case dups:
		p.Title = "Delete the other copies"
		p.WhatHappens = fmt.Sprintf("ATLAS sends %s to the %s and keeps the copy you picked. It frees %s.", components.Plural(len(files), "duplicate copy"), bin, size)
		p.Why = "They have the same content as the copy you keep, compared byte for byte."
	case len(files) == 1:
		p.Title = "Send " + files[0].Name + " to the " + bin
		p.WhatHappens = fmt.Sprintf("ATLAS sends %s to the %s. It frees %s.", files[0].Name, bin, size)
		p.Why = "To free space taken by a file you don't need."
	default:
		p.Title = "Send files to the " + bin
		p.WhatHappens = fmt.Sprintf("ATLAS sends %s to the %s. It frees %s.", components.Plural(len(files), "file"), bin, size)
	}
	p.Reversible = strings.Replace(p.Reversible, "it back", map[bool]string{true: "it back", false: "them back"}[len(files) == 1], 1)
	return p
}

// PermanentPlan previews deleting for good the files the Recycle Bin
// couldn't take. Destructive: r confirms.
func PermanentPlan(files []core.StorageFile, dups bool) core.ActionPlan {
	bin := core.RecycleBinName()
	what := components.Plural(len(files), "file")
	if dups {
		what = components.Plural(len(files), "duplicate copy")
	}
	return core.ActionPlan{
		Title:       "Delete permanently",
		Available:   len(files) > 0,
		Destructive: true,
		WhatHappens: fmt.Sprintf("These %s can't go to the %s (the drive has none, or they're too big for it), so nothing was deleted. ATLAS can delete them for good, freeing %s.", what, bin, core.StorageBytes(filesSize(files))),
		Why:         "Only if you are sure you don't need them.",
		WhatChanges: fileList(files),
		Safety:      "Folders ATLAS never touches are still refused.",
		Reversible:  "They can't be brought back.",
	}
}

// RestorePlan previews putting files back from the Recycle Bin.
func RestorePlan(files []core.StorageFile) core.ActionPlan {
	bin := core.RecycleBinName()
	return core.ActionPlan{
		Title:       "Put back from the " + bin,
		Available:   len(files) > 0,
		WhatHappens: fmt.Sprintf("ATLAS takes %s out of the %s and puts them back where they were.", components.Plural(len(files), "file"), bin),
		Why:         "To undo the last delete.",
		WhatChanges: fileList(files),
		Safety:      "A file is not put back if another one already has its name and place.",
		Reversible:  "You can send them to the " + bin + " again.",
	}
}

func swatchStyle(typ string) lipgloss.Style {
	return lipgloss.NewStyle().Foreground(lipgloss.Color(typeColor(typ)))
}
