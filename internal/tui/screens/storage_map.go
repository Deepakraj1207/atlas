package screens

import (
	"fmt"
	"math"
	"path/filepath"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/components"
	"github.com/deepakraj1207/atlas/internal/tui/theme"
)

// stItem is one block of the map or row of the tree: a folder, a large
// file, a folder's small files together, or what was too small to draw.
type stItem struct {
	name  string
	size  int64
	count int64 // files, for folders and groups
	typ   string
	node  *core.StorageNode
	file  *core.StorageFile
	group bool
	free  bool
	mod   time.Time
}

func (it stItem) path(parent *core.StorageNode) string {
	switch {
	case it.node != nil:
		return it.node.Path
	case it.file != nil:
		return it.file.Path
	}
	return parent.Path
}

// storageItems are a folder's items as StellarHub's engine hands them out:
// biggest first, at most maxKids, and anything under 0.12% of the folder
// (past the third) added up as "Other smaller items".
func storageItems(n *core.StorageNode, maxKids int) []stItem {
	type raw struct {
		size int64
		it   stItem
		cats map[string]int64
	}
	var items []raw
	for _, c := range n.Children {
		items = append(items, raw{c.Size, stItem{name: c.Name, size: c.Size, count: c.Files, typ: core.StorageDominant(c.Cats), node: c, mod: c.Mod}, c.Cats})
	}
	for _, f := range n.Big {
		items = append(items, raw{f.Size, stItem{name: f.Name, size: f.Size, count: 1, typ: f.Type, file: f, mod: f.Mod}, map[string]int64{f.Type: f.Size}})
	}
	if n.Small.Count > 0 {
		name := fmt.Sprintf("%s small files", grouped(n.Small.Count))
		if n.Small.Count == 1 {
			name = "1 small file"
		}
		items = append(items, raw{n.Small.Size, stItem{name: name, size: n.Small.Size, count: n.Small.Count, typ: core.StorageDominant(n.Small.Cats), group: true, mod: n.Mod}, n.Small.Cats})
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].size > items[j].size })
	minBytes := max(int64(1), int64(float64(n.Size)*.0012))
	var out []stItem
	var rest, restN int64
	restCats := map[string]int64{}
	for _, r := range items {
		if r.size <= 0 {
			continue
		}
		if len(out) >= maxKids || (r.size < minBytes && len(out) >= 3) {
			rest += r.size
			restN += r.it.count
			for t, b := range r.cats {
				restCats[t] += b
			}
			continue
		}
		out = append(out, r.it)
	}
	if rest > 0 {
		out = append(out, stItem{name: "Other smaller items", size: rest, count: restN, typ: core.StorageDominant(restCats), group: true, mod: n.Mod})
	}
	return out
}

// mapItems adds the drive's free space at the top of a whole drive.
func (s *Storage) mapItems() []stItem {
	items := storageItems(s.cur, 70)
	sc := s.scan
	if s.cur == sc.Root && sc.WholeDrive && !s.sh.HideFree && sc.DiskFree > 0 {
		items = append(items, stItem{name: "Free space", size: int64(sc.DiskFree), typ: "free", free: true})
		sort.SliceStable(items, func(i, j int) bool { return items[i].size > items[j].size })
	}
	return items
}

// deepen goes down through folders that hold almost everything, so a click
// lands somewhere worth seeing.
func deepen(n *core.StorageNode) *core.StorageNode {
	for len(n.Children) > 0 && n.Size > 0 && float64(n.Children[0].Size)/float64(n.Size) > .985 {
		n = n.Children[0]
	}
	return n
}

func (s *Storage) selected(items []stItem) (stItem, int) {
	i := min(s.sel[s.cur], max(len(items)-1, 0))
	if len(items) == 0 {
		return stItem{}, -1
	}
	return items[i], i
}

func (s *Storage) mapKey(k string, ctx Context) tea.Cmd {
	items := s.mapItems()
	it, i := s.selected(items)
	switch k {
	case "up", "k":
		s.sel[s.cur] = max(i-1, 0)
	case "down", "j":
		s.sel[s.cur] = min(i+1, max(len(items)-1, 0))
	case "home", "g":
		s.sel[s.cur] = 0
	case "end", "G":
		s.sel[s.cur] = max(len(items)-1, 0)
	case "enter", " ":
		if it.node != nil {
			s.cur = deepen(it.node)
		}
	case "backspace", "esc":
		if s.cur.Parent != nil {
			s.cur = s.cur.Parent
		}
	case "f":
		s.sh.HideFree = !s.sh.HideFree
	case "c":
		s.sh.Highlight = nextType(s.legend(), s.sh.Highlight)
	case "o":
		if i >= 0 && !it.free {
			p := it.path(s.cur)
			if it.group {
				p = s.cur.Path
			}
			return send(RevealPathMsg{Path: p})
		}
	case "v":
		n := s.cur
		if it.node != nil {
			n = it.node
		}
		s.sh.Reveal = n
		return send(OpenTabMsg{Name: storTabs[StorFolders]})
	case "s", "f5":
		return send(StartStorageScanMsg{Path: s.scan.Target})
	case "n":
		s.choosing = true
		for i, p := range ctx.Data.StoragePlaces {
			if sameTarget(p.Path, s.scan.Target) {
				s.sh.Place, s.sh.chosen = i, true
			}
		}
	}
	return nil
}

func sameTarget(a, b string) bool {
	return strings.EqualFold(strings.TrimRight(a, `\/`), strings.TrimRight(b, `\/`))
}

// legend is the current folder's file types, biggest first (at most 12).
func (s *Storage) legend() []stItem {
	var out []stItem
	for t, b := range s.cur.Cats {
		if b > 0 {
			out = append(out, stItem{typ: t, size: b, name: core.StorageTypeName(t)})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].size != out[j].size {
			return out[i].size > out[j].size
		}
		return out[i].typ < out[j].typ
	})
	return out[:min(len(out), 12)]
}

// nextType cycles the highlight through the legend, then off.
func nextType(leg []stItem, cur string) string {
	if cur == "" {
		if len(leg) > 0 {
			return leg[0].typ
		}
		return ""
	}
	for i, l := range leg {
		if l.typ == cur {
			if i+1 < len(leg) {
				return leg[i+1].typ
			}
			return ""
		}
	}
	return ""
}

// --- the map --------------------------------------------------------------------

type frect struct{ x, y, w, h float64 }

// squarify lays sizes out in r as rectangles close to squares (Bruls,
// Huizing and van Wijk), in the order given (biggest first).
func squarify(sizes []float64, r frect) []frect {
	out := make([]frect, len(sizes))
	var total float64
	for _, v := range sizes {
		total += v
	}
	if total <= 0 || r.w <= 0 || r.h <= 0 {
		return out
	}
	scale := r.w * r.h / total
	area := make([]float64, len(sizes))
	for i, v := range sizes {
		area[i] = v * scale
	}
	worst := func(row []float64, side float64) float64 {
		var sum, mx, mn float64
		mn = math.MaxFloat64
		for _, a := range row {
			sum += a
			mx, mn = max(mx, a), min(mn, a)
		}
		if sum == 0 || mn == 0 {
			return math.MaxFloat64
		}
		s2 := side * side
		return max(s2*mx/(sum*sum), sum*sum/(s2*mn))
	}
	i := 0
	for i < len(area) {
		side := min(r.w, r.h)
		j := i + 1
		for j < len(area) && worst(area[i:j+1], side) <= worst(area[i:j], side) {
			j++
		}
		var sum float64
		for _, a := range area[i:j] {
			sum += a
		}
		if r.w >= r.h { // a column on the left
			cw := sum / r.h
			y := r.y
			for k := i; k < j; k++ {
				hh := area[k] / cw
				out[k] = frect{r.x, y, cw, hh}
				y += hh
			}
			r.x, r.w = r.x+cw, r.w-cw
		} else { // a row on top
			rh := sum / r.w
			x := r.x
			for k := i; k < j; k++ {
				ww := area[k] / rh
				out[k] = frect{x, r.y, ww, rh}
				x += ww
			}
			r.y, r.h = r.y+rh, r.h-rh
		}
		i = j
	}
	return out
}

type cell struct {
	r      rune
	fg, bg lipgloss.Color
	bold   bool
}

type grid [][]cell

func newGrid(w, h int, bg lipgloss.Color) grid {
	g := make(grid, h)
	for y := range g {
		g[y] = make([]cell, w)
		for x := range g[y] {
			g[y][x] = cell{r: ' ', bg: bg}
		}
	}
	return g
}

func (g grid) fill(x0, y0, x1, y1 int, bg lipgloss.Color) {
	for y := max(y0, 0); y < min(y1, len(g)); y++ {
		for x := max(x0, 0); x < min(x1, len(g[y])); x++ {
			g[y][x] = cell{r: ' ', bg: bg}
		}
	}
}

func (g grid) text(x, y, maxW int, s string, fg, bg lipgloss.Color, bold bool) {
	if y < 0 || y >= len(g) {
		return
	}
	i := 0
	for _, r := range s {
		if i >= maxW || x+i >= len(g[y]) {
			break
		}
		if x+i >= 0 {
			g[y][x+i] = cell{r: r, fg: fg, bg: bg, bold: bold}
		}
		i++
	}
}

func (g grid) String() string {
	var b strings.Builder
	for y, row := range g {
		if y > 0 {
			b.WriteByte('\n')
		}
		start := 0
		for x := 1; x <= len(row); x++ {
			if x < len(row) && row[x].fg == row[start].fg && row[x].bg == row[start].bg && row[x].bold == row[start].bold {
				continue
			}
			var run strings.Builder
			for _, c := range row[start:x] {
				run.WriteRune(c.r)
			}
			st := lipgloss.NewStyle().Background(row[start].bg)
			if row[start].fg != "" {
				st = st.Foreground(row[start].fg)
			}
			b.WriteString(st.Bold(row[start].bold).Render(run.String()))
			start = x
		}
	}
	return b.String()
}

// cells turns a layout rectangle (rows counted twice, since a terminal
// cell is about twice as tall as wide) into cell edges.
func cells(r frect) (x0, y0, x1, y1 int) {
	return int(math.Round(r.x)), int(math.Round(r.y / 2)), int(math.Round(r.x + r.w)), int(math.Round((r.y + r.h) / 2))
}

var tileShades = []float64{1, .9, .8, .95, .85}

const mapInk = "#11151F"

// drawMap draws the current folder's blocks; inside each folder big
// enough, its own items, coloured by file type.
func (s *Storage) drawMap(t theme.Theme, w, h int) string {
	g := newGrid(w, h, lipgloss.Color(storageColors["free"]))
	items := s.mapItems()
	_, sel := s.selected(items)
	sizes := make([]float64, len(items))
	for i, it := range items {
		sizes[i] = float64(it.size)
	}
	rects := squarify(sizes, frect{0, 0, float64(w), float64(h * 2)})
	hl := s.sh.Highlight
	color := func(typ string, k int) lipgloss.Color {
		c := typeColor(typ)
		if hl != "" && typ != hl {
			return mix(c, mapInk, .72)
		}
		return shade(c, tileShades[k%len(tileShades)])
	}
	for i, it := range items {
		x0, y0, x1, y1 := cells(rects[i])
		if x1 <= x0 || y1 <= y0 {
			continue
		}
		ink := lipgloss.Color(mapInk)
		if it.free {
			g.fill(x0, y0, x1, y1, lipgloss.Color(storageColors["free"]))
			g.text(x0+1, y0, x1-x0-1, "Free space "+core.StorageBytes(it.size), t.Palette.Muted, lipgloss.Color(storageColors["free"]), false)
			if i == sel {
				g.text(x0, y0, 1, "›", t.Palette.Accent, lipgloss.Color(storageColors["free"]), true)
			}
			continue
		}
		label := it.name + " " + core.StorageBytes(it.size)
		if it.node != nil && x1-x0 >= 4 && y1-y0 >= 3 {
			head := mix(typeColor(it.typ), mapInk, .45)
			if hl != "" && it.node.Cats[hl] == 0 {
				head = mix(typeColor(it.typ), mapInk, .8)
			}
			fg := lipgloss.Color("#F4F6FB")
			if i == sel {
				head, fg = t.Palette.Accent, t.Palette.OnAccent
			}
			g.fill(x0, y0, x1, y0+1, head)
			g.text(x0, y0, x1-x0, " "+label, fg, head, i == sel)
			sub := storageItems(it.node, 40)
			ss := make([]float64, len(sub))
			for j, x := range sub {
				ss[j] = float64(x.size)
			}
			inner := squarify(ss, frect{float64(x0), float64((y0 + 1) * 2), float64(x1 - x0), float64((y1 - y0 - 1) * 2)})
			for j, x := range sub {
				a0, b0, a1, b1 := cells(inner[j])
				if a1 <= a0 || b1 <= b0 {
					continue
				}
				bg := color(x.typ, j)
				g.fill(a0, b0, a1, b1, bg)
				if a1-a0 >= 8 {
					g.text(a0+1, b0, a1-a0-1, x.name, ink, bg, false)
				}
			}
			continue
		}
		bg := color(it.typ, i)
		g.fill(x0, y0, x1, y1, bg)
		if i == sel {
			g.fill(x0, y0, x1, y0+1, t.Palette.Accent)
			g.text(x0, y0, x1-x0, " "+label, t.Palette.OnAccent, t.Palette.Accent, true)
		} else if x1-x0 >= 4 {
			g.text(x0+1, y0, x1-x0-1, label, ink, bg, false)
		}
	}
	return g.String()
}

func (s *Storage) crumbs(t theme.Theme, w int) string {
	var parts []string
	for n := s.cur; n != nil; n = n.Parent {
		name := n.Name
		if n.Parent == nil {
			name = targetShort(n.Path)
		}
		parts = append([]string{name}, parts...)
	}
	return breadcrumb(t, parts, w)
}

func (s *Storage) mapView(ctx Context, w, avail int) string {
	t := ctx.Theme
	items := s.mapItems()
	it, _ := s.selected(items)
	head := s.crumbs(t, max(w-2, 10))
	if s.sh.Highlight != "" {
		head = components.Truncate(head+t.Subtle.Render(" · ")+swatch(s.sh.Highlight)+" "+t.Muted.Render(core.StorageTypeName(s.sh.Highlight)+" highlighted (c)"), w)
	}
	side := s.sidePanel(ctx, it)
	if w >= 96 {
		sideW := 34
		mapW := w - sideW - 2
		mapH := max(avail-2, 4)
		m := s.drawMap(t, mapW, mapH)
		panel := strings.Split(strings.Join(side, "\n"), "\n")
		panel = panel[:min(len(panel), mapH)]
		return head + "\n\n" + lipgloss.JoinHorizontal(lipgloss.Top, m, "  ", lipgloss.NewStyle().Width(sideW).MaxWidth(sideW).Render(strings.Join(panel, "\n")))
	}
	// Narrow: the selected item and the legend under the map.
	info := s.compactInfo(ctx, it, w)
	mapH := max(avail-2-len(info), 3)
	return head + "\n\n" + s.drawMap(t, w, mapH) + "\n" + strings.Join(info, "\n")
}

func (s *Storage) diskLine(sc *core.StorageScan) (used, total, free int64) {
	return int64(sc.DiskTotal - min(sc.DiskFree, sc.DiskTotal)), int64(sc.DiskTotal), int64(sc.DiskFree)
}

// sidePanel is StellarHub's info panel and legend.
func (s *Storage) sidePanel(ctx Context, it stItem) []string {
	t := ctx.Theme
	sc := s.scan
	const w = 34
	used, total, free := s.diskLine(sc)
	var lines []string
	label := func(k, v string) string {
		return t.Muted.Render(components.PadRight(k, 11)) + components.Truncate(v, w-11)
	}
	if s.cur == sc.Root {
		if sc.WholeDrive && total > 0 {
			lines = append(lines, t.Heading.Render(targetShort(sc.Target)),
				t.Strong.Render(gb(used))+t.Muted.Render(" GB used"),
				t.Muted.Render(components.Truncate(fmt.Sprintf("of %.0f GB. %.0f GB free.", float64(total)/(1<<30), float64(free)/(1<<30)), w)),
				meterBar(t, float64(used)/float64(max(total, 1))*100, w-2, theme.ToneOK))
		} else {
			lines = append(lines, t.Heading.Render("Scanned folder"), t.Body.Render(components.Truncate(targetShort(sc.Target), w)),
				t.Subtle.Render(middleCut(sc.Target, w)), t.Strong.Render(core.StorageBytes(sc.Root.Size)))
			if total > 0 {
				lines = append(lines, t.Muted.Render(components.Truncate(fmt.Sprintf("%s of the drive, which has %.0f GB free.", pct(float64(sc.Root.Size)/float64(total)), float64(free)/(1<<30)), w)))
			}
		}
		took := fmt.Sprintf("%s, in %.1f s", whenText(sc.Started.Add(sc.Took), ctx.Now), sc.Took.Seconds())
		if sc.Took < 100*time.Millisecond {
			took = whenText(sc.Started.Add(sc.Took), ctx.Now) + ", in under 0.1 s"
		}
		lines = append(lines, label("Files", grouped(sc.Root.Files)), label("Folders", grouped(sc.Root.Dirs)), label("Scanned", took),
			label("Read from", "Folder scan"), label("Sizes", "File size"))
		if sc.Skipped > 0 {
			lines = append(lines, label("No access", components.Plural(sc.Skipped, "folder")))
		}
	} else {
		parent := s.cur.Parent
		lines = append(lines, t.Heading.Render("Current folder"), t.Body.Render(components.Truncate(s.cur.Name, w)),
			t.Strong.Render(core.StorageBytes(s.cur.Size)),
			t.Muted.Render(components.Truncate(fmt.Sprintf("%s of %s, %s of the drive", pct(frac(s.cur.Size, parent.Size)), nodeName(parent), pct(frac(s.cur.Size, total))), w)))
	}
	if it.name != "" {
		kind := "File"
		switch {
		case it.free:
			kind = "Free space"
		case it.node != nil:
			kind = "Folder"
		case it.group:
			kind = "Several files"
		}
		lines = append(lines, "", swatch(it.typ)+" "+t.Heading.Render(kind), t.Body.Render(components.Truncate(it.name, w)),
			t.Strong.Render(core.StorageBytes(it.size))+t.Muted.Render(components.Truncate(fmt.Sprintf("  %s of %s", pct(frac(it.size, s.cur.Size)), nodeName(s.cur)), w-10)),
			typeBar(t, frac(it.size, s.cur.Size), w-2, it.typ))
		switch {
		case it.free:
		case it.node != nil || it.group:
			lines = append(lines, label("Files", grouped(it.count)), label("Mostly", core.StorageTypeName(it.typ)), label("Modified", storDate(it.mod)))
		default:
			lines = append(lines, label("Type", core.StorageTypeName(it.typ)), label("Modified", storDate(it.mod)))
		}
	}
	leg := s.legend()
	if len(leg) > 0 {
		lines = append(lines, "", t.Heading.Render("File types")+t.Subtle.Render("  c highlights"))
		for _, l := range leg {
			name := components.PadRight(components.Truncate(l.name, w-13), w-13)
			row := swatch(l.typ) + " " + t.Body.Render(name) + " " + t.Muted.Render(fmt.Sprintf("%9s", core.StorageBytes(l.size)))
			if s.sh.Highlight == l.typ {
				row = swatch(l.typ) + " " + t.Accent.Bold(true).Render(name) + " " + t.Strong.Render(fmt.Sprintf("%9s", core.StorageBytes(l.size)))
			}
			lines = append(lines, row)
		}
	}
	return lines
}

func (s *Storage) compactInfo(ctx Context, it stItem, w int) []string {
	t := ctx.Theme
	var out []string
	if it.name != "" {
		out = append(out, components.Truncate(swatch(it.typ)+" "+t.Strong.Render(it.name)+t.Muted.Render(fmt.Sprintf(" · %s · %s of %s", core.StorageBytes(it.size), pct(frac(it.size, s.cur.Size)), nodeName(s.cur))), w))
	}
	var leg []string
	for i, l := range s.legend() {
		if i == 4 {
			break
		}
		leg = append(leg, swatch(l.typ)+" "+t.Muted.Render(l.name+" "+core.StorageBytes(l.size)))
	}
	if len(leg) > 0 {
		out = append(out, components.Truncate(strings.Join(leg, "  "), w))
	}
	return out
}

func frac(a, b int64) float64 {
	if b <= 0 {
		return 0
	}
	return float64(a) / float64(b)
}

func nodeName(n *core.StorageNode) string {
	if n == nil {
		return ""
	}
	if n.Parent == nil {
		return targetShort(n.Path)
	}
	return filepath.Base(n.Path)
}
