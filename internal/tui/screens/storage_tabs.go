package screens

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/components"
	"github.com/deepakraj1207/atlas/internal/tui/theme"
)

// --- Folders ------------------------------------------------------------------

var folderOrders = []string{"size", "name", "files", "date"}

type treeRow struct {
	it    stItem
	depth int
	base  int64 // the size of the folder it is in
}

func (s *Storage) sortItems(items []stItem) []stItem {
	out := append([]stItem(nil), items...)
	switch folderOrders[s.order%len(folderOrders)] {
	case "name":
		sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].name) < strings.ToLower(out[j].name) })
	case "files":
		cnt := func(it stItem) int64 {
			if it.node == nil && !it.group {
				return -1
			}
			return it.count
		}
		sort.SliceStable(out, func(i, j int) bool { return cnt(out[i]) > cnt(out[j]) })
	case "date":
		sort.SliceStable(out, func(i, j int) bool { return out[i].mod.After(out[j].mod) })
	}
	return out
}

func (s *Storage) treeRows() []treeRow {
	root := s.scan.Root
	rootIt := stItem{name: targetShort(s.scan.Target), size: root.Size, count: root.Files, typ: core.StorageDominant(root.Cats), node: root, mod: root.Mod}
	var rows []treeRow
	var add func(it stItem, depth int, base int64)
	add = func(it stItem, depth int, base int64) {
		rows = append(rows, treeRow{it, depth, base})
		if it.node != nil && s.open[it.node] {
			for _, k := range s.sortItems(storageItems(it.node, 70)) {
				add(k, depth+1, it.node.Size)
			}
		}
	}
	add(rootIt, 0, root.Size)
	return rows
}

// reveal opens the Folders tab down to a folder the Map pointed at.
func (s *Storage) reveal() {
	n := s.sh.Reveal
	if n == nil {
		return
	}
	s.sh.Reveal = nil
	for x := n; x != nil; x = x.Parent {
		if x != n || len(x.Children) > 0 {
			s.open[x] = true
		}
	}
	for i, r := range s.treeRows() {
		if r.it.node == n {
			s.row = i
		}
	}
}

func (s *Storage) foldersKey(k string, ctx Context) tea.Cmd {
	s.reveal()
	rows := s.treeRows()
	s.row = min(s.row, len(rows)-1)
	r := rows[s.row]
	switch k {
	case "up", "k":
		s.row = max(s.row-1, 0)
	case "down", "j":
		s.row = min(s.row+1, len(rows)-1)
	case "home", "g":
		s.row = 0
	case "end", "G":
		s.row = len(rows) - 1
	case "enter", " ":
		if r.it.node != nil {
			s.open[r.it.node] = !s.open[r.it.node]
		}
	case "backspace":
		if r.it.node != nil && s.open[r.it.node] && r.depth > 0 {
			s.open[r.it.node] = false
			return nil
		}
		for i := s.row - 1; i >= 0; i-- {
			if rows[i].depth < r.depth {
				s.row = i
				break
			}
		}
	case "s":
		s.order = (s.order + 1) % len(folderOrders)
	case "c":
		s.open = map[*core.StorageNode]bool{s.scan.Root: true}
		s.row = 0
	case "o":
		p := r.it.path(s.parentOf(rows, s.row))
		return send(RevealPathMsg{Path: p})
	}
	return nil
}

func (s *Storage) parentOf(rows []treeRow, i int) *core.StorageNode {
	for j := i - 1; j >= 0; j-- {
		if rows[j].depth < rows[i].depth && rows[j].it.node != nil {
			return rows[j].it.node
		}
	}
	return s.scan.Root
}

func (s *Storage) foldersView(ctx Context, w, avail int) string {
	t := ctx.Theme
	s.reveal()
	rows := s.treeRows()
	s.row = min(s.row, len(rows)-1)
	sub := "Sorted by " + folderOrders[s.order] + "."
	sizeW, barW, pctW, filesW, dateW := 9, min(max(w/8, 6), 14), 6, 10, 12
	wide := w >= 90
	nameW := w - sizeW - barW - pctW - 4
	if wide {
		nameW -= filesW + dateW + 2
	}
	nameW = max(nameW, 12)
	share := "Share of its folder"
	if runeWidth(share) > barW+pctW+1 {
		share = "Share"
	}
	head := t.Muted.Render(components.PadRight("Name", nameW)) + " " + t.Muted.Render(fmt.Sprintf("%*s", sizeW, "Size")) + "  " + t.Muted.Render(components.PadRight(share, barW+pctW+1))
	if wide {
		head += t.Muted.Render(fmt.Sprintf(" %*s  %s", filesW, "Files", "Modified"))
	}
	var lines []string
	for i, r := range rows {
		it := r.it
		mark := "  "
		if it.node != nil {
			mark = "▸ "
			if s.open[it.node] {
				mark = "▾ "
			}
		}
		indent := strings.Repeat("  ", min(r.depth, 12))
		nm := components.PadRight(components.Truncate(indent+mark+it.name, nameW), nameW)
		share := frac(it.size, r.base)
		row := " " + fmt.Sprintf("%*s", sizeW, core.StorageBytes(it.size)) + "  " + typeBar(t, share, barW, it.typ) + " " + fmt.Sprintf("%*s", pctW, pct(share))
		if wide {
			files := ""
			if it.node != nil || it.group {
				files = grouped(it.count)
			}
			row += fmt.Sprintf(" %*s  %s", filesW, files, storDate(it.mod))
		}
		switch {
		case i == s.row:
			lines = append(lines, components.Truncate(t.Accent.Bold(true).Render(nm)+t.Strong.Render(row), w))
		case it.group:
			lines = append(lines, components.Truncate(t.Muted.Render(nm)+t.Muted.Render(row), w))
		default:
			lines = append(lines, components.Truncate(t.Body.Render(nm)+t.Muted.Render(row), w))
		}
	}
	room := max(avail-3, 1)
	off := 0
	if s.row >= room {
		off = s.row - room + 1
	}
	shown := lines[off:min(len(lines), off+room)]
	foot := t.Subtle.Render(components.Truncate(fmt.Sprintf("%s in %s files. %s", core.StorageBytes(s.scan.Root.Size), grouped(s.scan.Root.Files), sub), w))
	return head + "\n" + strings.Join(shown, "\n") + "\n" + foot
}

// --- File types -----------------------------------------------------------------

var typeOrders = []string{"size", "type", "files"}

func (s *Storage) typeList() []core.StorageTypeTotal {
	var out []core.StorageTypeTotal
	for _, x := range s.scan.Types {
		if x.Size > 0 {
			out = append(out, x)
		}
	}
	switch typeOrders[s.order%len(typeOrders)] {
	case "type":
		sort.SliceStable(out, func(i, j int) bool { return core.StorageTypeName(out[i].Type) < core.StorageTypeName(out[j].Type) })
	case "files":
		sort.SliceStable(out, func(i, j int) bool { return out[i].Count > out[j].Count })
	}
	return out
}

func (s *Storage) typesKey(k string, ctx Context) tea.Cmd {
	list := s.typeList()
	switch k {
	case "up", "k":
		s.cursor = max(s.cursor-1, 0)
	case "down", "j":
		s.cursor = min(s.cursor+1, max(len(list)-1, 0))
	case "s":
		s.order = (s.order + 1) % len(typeOrders)
	case "enter", " ":
		if s.cursor < len(list) {
			typ := list[s.cursor].Type
			s.sh.Highlight = typ
			return tea.Batch(send(OpenTabMsg{Name: storTabs[StorMap]}),
				send(StatusMsg{Status: components.Status{Text: core.StorageTypeName(typ) + " highlighted on the map. c moves the highlight, then clears it."}}))
		}
	}
	return nil
}

func (s *Storage) typesView(ctx Context, w, avail int) []string {
	t := ctx.Theme
	list := s.typeList()
	s.cursor = min(s.cursor, max(len(list)-1, 0))
	var tot int64
	bySize := append([]core.StorageTypeTotal(nil), list...)
	sort.SliceStable(bySize, func(i, j int) bool { return bySize[i].Size > bySize[j].Size })
	for _, x := range list {
		tot += x.Size
	}
	title := "How " + targetShort(s.scan.Target) + " is split up"
	if s.scan.WholeDrive {
		title = "How drive " + targetShort(s.scan.Target) + " is split up"
	}
	lines := []string{t.Heading.Render(title) + t.Muted.Render(fmt.Sprintf("  %s in %d types", core.StorageBytes(tot), len(list)))}
	// The stacked bar: the largest first, each type in its colour.
	bw := max(w-2, 10)
	var bar strings.Builder
	used := 0
	for i, x := range bySize {
		n := int(float64(x.Size)/float64(max(tot, 1))*float64(bw) + .5)
		if i == len(bySize)-1 {
			n = bw - used
		}
		n = min(max(n, 0), bw-used)
		used += n
		bar.WriteString(strings.Repeat(swatchBlock(x.Type), n))
	}
	lines = append(lines, bar.String(), "")
	maxSize := int64(1)
	if len(bySize) > 0 {
		maxSize = bySize[0].Size
	}
	nameW, extW, barW := 24, min(max(w-24-9-10-16, 8), 30), 12
	if w < 80 {
		extW, barW = 0, 6
	}
	head := t.Muted.Render(components.PadRight("Type", nameW+2))
	if extW > 0 {
		head += t.Muted.Render(components.PadRight("Extensions", extW+1))
	}
	head += t.Muted.Render(fmt.Sprintf("%9s %9s  Sorted by %s", "Size", "Files", typeOrders[s.order%len(typeOrders)]))
	lines = append(lines, components.Truncate(head, w))
	for i, x := range list {
		var exts []string
		for j, e := range x.Exts {
			if j == 4 {
				break
			}
			if e.Ext == "" {
				exts = append(exts, "(no extension)")
			} else {
				exts = append(exts, "."+e.Ext)
			}
		}
		name := components.PadRight(components.Truncate(core.StorageTypeName(x.Type), nameW), nameW)
		row := swatch(x.Type) + " "
		if i == s.cursor {
			row += t.Accent.Bold(true).Render(name)
		} else {
			row += t.Body.Render(name)
		}
		if extW > 0 {
			row += " " + t.Subtle.Render(components.PadRight(components.Truncate(strings.Join(exts, " "), extW), extW))
		}
		row += t.Muted.Render(fmt.Sprintf(" %9s %9s  ", core.StorageBytes(x.Size), grouped(x.Count))) + typeBar(t, frac(x.Size, maxSize), barW, x.Type)
		lines = append(lines, components.Truncate(row, w))
	}
	lines = append(lines, "", t.Subtle.Render(components.Truncate("Enter highlights a type on the map.", w)))
	return lines
}

func swatchBlock(typ string) string { return swatchStyle(typ).Render("█") }

// --- Largest ----------------------------------------------------------------------

var largestOrders = []string{"size", "name", "date"}

func (s *Storage) largestList() []*core.StorageFile {
	var out []*core.StorageFile
	q := strings.ToLower(s.query)
	for _, f := range s.scan.Largest {
		if q != "" && !strings.Contains(strings.ToLower(f.Name), q) && !strings.Contains(strings.ToLower(filepath.Dir(f.Path)), q) {
			continue
		}
		out = append(out, f)
	}
	switch largestOrders[s.order%len(largestOrders)] {
	case "name":
		sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	case "date":
		sort.SliceStable(out, func(i, j int) bool { return out[i].Mod.After(out[j].Mod) })
	}
	return out
}

func (s *Storage) filterKey(key tea.KeyMsg) tea.Cmd {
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

func (s *Storage) largestKey(k string, ctx Context) tea.Cmd {
	list := s.largestList()
	switch k {
	case "up", "k":
		s.cursor = max(s.cursor-1, 0)
	case "down", "j":
		s.cursor = min(s.cursor+1, max(len(list)-1, 0))
	case "home", "g":
		s.cursor = 0
	case "end", "G":
		s.cursor = max(len(list)-1, 0)
	case "s":
		s.order = (s.order + 1) % len(largestOrders)
	case "f":
		s.filtering = true
		s.in.Placeholder = "Filter by name or folder"
		s.in.SetValue(s.query)
		s.in.CursorEnd()
		s.in.Focus()
	case "esc":
		s.query = ""
		s.in.SetValue("")
	case "o":
		if s.cursor < len(list) {
			return send(RevealPathMsg{Path: list[s.cursor].Path})
		}
	case "d", "delete":
		if s.cursor < len(list) {
			f := *list[s.cursor]
			f.Dir = nil
			files := []core.StorageFile{f}
			return send(ShowActionPreviewMsg{Plan: RecyclePlan(files, false), Confirm: TrashFilesMsg{Req: core.StorageTrashRequest{Files: files}}})
		}
	}
	return nil
}

func (s *Storage) largestView(ctx Context, w, avail int) string {
	t := ctx.Theme
	list := s.largestList()
	s.cursor = min(s.cursor, max(len(list)-1, 0))
	var tot int64
	for _, f := range list {
		tot += f.Size
	}
	top := t.Muted.Render(fmt.Sprintf("%s files, %s · sorted by %s", grouped(int64(len(list))), core.StorageBytes(tot), largestOrders[s.order]))
	switch {
	case s.filtering:
		top = t.Accent.Render("Filter: ") + s.in.View() + "  " + top
	case s.query != "":
		top = t.Accent.Render("Filter: ") + t.Body.Render(s.query) + t.Subtle.Render(" (esc clears)  ") + top
	}
	sizeW, dateW := 9, 12
	nameW := max(w-sizeW-dateW-6, 16)
	var lines []string
	if len(list) == 0 {
		lines = append(lines, "", t.Heading.Render("Nothing matches"), t.Muted.Render("Try another word."))
	}
	room := max((avail-2)/2, 1)
	off := 0
	if s.cursor >= room {
		off = s.cursor - room + 1
	}
	for i := off; i < min(len(list), off+room); i++ {
		f := list[i]
		name := components.PadRight(components.Truncate(f.Name, nameW), nameW)
		figs := fmt.Sprintf(" %*s  %s", sizeW, core.StorageBytes(f.Size), storDate(f.Mod))
		if i == s.cursor {
			lines = append(lines, components.Truncate(swatch(f.Type)+" "+t.Accent.Bold(true).Render(name)+t.Strong.Render(figs), w))
		} else {
			lines = append(lines, components.Truncate(swatch(f.Type)+" "+t.Body.Render(name)+t.Muted.Render(figs), w))
		}
		lines = append(lines, "  "+t.Subtle.Render(middleCut(filepath.Dir(f.Path), w-2)))
	}
	return components.Truncate(top, w) + "\n" + strings.Join(lines, "\n")
}

// --- Duplicates -------------------------------------------------------------------

var dupOrders = []string{"frees", "name", "copies"}

type dupRow struct {
	g    int // the group's index in the result
	copy int // -1 for the group's own row
}

func (s *Storage) dupOpen(g int) bool { return (g < 2) != s.shut[g] }

func (s *Storage) dupKeep(g int) int { return s.keep[g] }

// dupLeft are a group's copies still on disk.
func dupLeft(d DataView, g core.StorageDupGroup) int {
	n := 0
	for _, c := range g.Copies {
		if !d.StorageGone[c.Path] {
			n++
		}
	}
	return n
}

// dupDelete are the copies that would go: all but the kept one, still on disk.
func (s *Storage) dupDelete(d DataView, gi int) []core.StorageFile {
	g := s.dups.Groups[gi]
	var out []core.StorageFile
	for j, c := range g.Copies {
		if j == s.dupKeep(gi) || d.StorageGone[c.Path] {
			continue
		}
		out = append(out, core.StorageFile{Path: c.Path, Name: filepath.Base(c.Path), Size: g.Size, Mod: c.Mod, Ext: g.Ext, Type: g.Type})
	}
	return out
}

func (s *Storage) dupGroups(d DataView) []int {
	var out []int
	for i := range s.dups.Groups {
		if len(s.dupDelete(d, i)) > 0 {
			out = append(out, i)
		}
	}
	gs := s.dups.Groups
	switch dupOrders[s.order%len(dupOrders)] {
	case "name":
		sort.SliceStable(out, func(a, b int) bool { return strings.ToLower(gs[out[a]].Name) < strings.ToLower(gs[out[b]].Name) })
	case "copies":
		sort.SliceStable(out, func(a, b int) bool { return len(gs[out[a]].Copies) > len(gs[out[b]].Copies) })
	}
	return out
}

func (s *Storage) dupRows(d DataView) []dupRow {
	var rows []dupRow
	for _, g := range s.dupGroups(d) {
		rows = append(rows, dupRow{g, -1})
		if s.dupOpen(g) {
			for j := range s.dups.Groups[g].Copies {
				rows = append(rows, dupRow{g, j})
			}
		}
	}
	return rows
}

func (s *Storage) dupsKey(k string, ctx Context) tea.Cmd {
	d := ctx.Data
	if d.StorageDupRun != nil {
		if k == "x" && !d.StorageDupRun.Cancelling {
			return send(CancelDuplicatesMsg{})
		}
		return nil
	}
	if s.dups == nil {
		switch k {
		case "s", "down", "j":
			s.minIdx = (s.minIdx + 1) % len(DupMinMB)
		case "up", "k":
			s.minIdx = (s.minIdx + len(DupMinMB) - 1) % len(DupMinMB)
		case "enter":
			return send(FindDuplicatesMsg{MinMB: DupMinMB[s.minIdx]})
		}
		return nil
	}
	rows := s.dupRows(d)
	s.cursor = min(s.cursor, max(len(rows)-1, 0))
	switch k {
	case "r":
		return send(ClearDuplicatesMsg{})
	case "s":
		s.order = (s.order + 1) % len(dupOrders)
		return nil
	case "a":
		var files []core.StorageFile
		for _, g := range s.dupGroups(d) {
			files = append(files, s.dupDelete(d, g)...)
		}
		if len(files) > 0 {
			return send(ShowActionPreviewMsg{Plan: RecyclePlan(files, true), Confirm: TrashFilesMsg{Req: core.StorageTrashRequest{Files: files, Duplicates: true}}})
		}
		return nil
	}
	if len(rows) == 0 {
		return nil
	}
	r := rows[s.cursor]
	switch k {
	case "up", "k":
		s.cursor = max(s.cursor-1, 0)
	case "down", "j":
		s.cursor = min(s.cursor+1, len(rows)-1)
	case "enter", " ":
		if r.copy < 0 {
			s.shut[r.g] = !s.shut[r.g]
			return nil
		}
		// A copy already in the bin can't become the one kept: the next
		// delete would send the last copy on disk away too.
		if d.StorageGone[s.dups.Groups[r.g].Copies[r.copy].Path] {
			return send(StatusMsg{Status: components.Status{Text: "That copy is already in the " + core.RecycleBinName() + ".", Kind: components.StatusWarning}})
		}
		s.keep[r.g] = r.copy
	case "o":
		if r.copy >= 0 {
			return send(RevealPathMsg{Path: s.dups.Groups[r.g].Copies[r.copy].Path})
		}
	case "d":
		files := s.dupDelete(d, r.g)
		if len(files) > 0 {
			return send(ShowActionPreviewMsg{Plan: RecyclePlan(files, true), Confirm: TrashFilesMsg{Req: core.StorageTrashRequest{Files: files, Duplicates: true}}})
		}
	}
	return nil
}

func (s *Storage) dupsView(ctx Context, w, avail int) string {
	t := ctx.Theme
	d := ctx.Data
	if d.StorageDupRun != nil || s.dups == nil {
		rows := wrapLines("Compares by size, then by a hash of the start and end, and finally by the full content. It skips the system's folders, the "+core.RecycleBinName()+" and program and game folders (Program Files, ProgramData, AppData, Steam, Epic, GOG, Xbox), where identical files are needed.", w-4)
		rows = append(rows, "")
		var opts []string
		for i, mb := range DupMinMB {
			o := fmt.Sprintf(" From %d MB ", mb)
			if i == s.minIdx {
				opts = append(opts, t.ButtonOn.Render(o))
			} else {
				opts = append(opts, t.Button.Render(o))
			}
		}
		rows = append(rows, strings.Join(opts, " ")+t.Subtle.Render("  s changes"))
		if d.StorageDupErr != "" {
			rows = append(rows, "", t.Danger.Render(components.Truncate("! Couldn't finish the search: "+d.StorageDupErr, w-4)))
		}
		if r := d.StorageDupRun; r != nil {
			p := r.Progress
			rows = append(rows, "", meterBar(t, p.Frac*100, min(max(w-8, 10), 60), theme.ToneOK),
				t.Muted.Render(components.Truncate(fmt.Sprintf("%.0f%%, %d groups found. %s", p.Frac*100, p.Groups, filepath.Base(p.Path)), w-4)))
			if r.Cancelling {
				rows = append(rows, t.Warning.Render("Cancelling…"))
			} else {
				rows = append(rows, t.Muted.Render("x cancels"))
			}
		} else {
			rows = append(rows, "", t.Accent.Render("Enter finds them"))
		}
		return strings.Join(box(t, "Find duplicate files", rows, w), "\n")
	}
	groups := s.dupGroups(d)
	if len(s.dups.Groups) == 0 {
		return strings.Join(box(t, "No duplicate files", []string{
			t.Success.Render(fmt.Sprintf("Nothing from %d MB up is duplicated. Nice.", s.dups.MinMB)), "", t.Muted.Render("r searches again"),
		}, w), "\n")
	}
	var free int64
	copies := 0
	for _, g := range groups {
		left := dupLeft(d, s.dups.Groups[g])
		free += s.dups.Groups[g].Size * int64(left-1)
		copies += left - 1
	}
	lines := []string{t.Strong.Render(gb(free)) + t.Muted.Render(" GB you can free up")}
	if len(groups) > 0 {
		lines = append(lines, t.Muted.Render(components.Truncate(fmt.Sprintf("%d duplicate copies in %d groups. Compared by content, not just by name.", copies, len(groups)), w)))
	} else {
		lines = append(lines, t.Success.Render("No duplicate files left."))
	}
	lines = append(lines, t.Subtle.Render(components.Truncate("Program and game files are left out: identical files there are needed by the apps.", w)), "")
	rows := s.dupRows(d)
	s.cursor = min(s.cursor, max(len(rows)-1, 0))
	var body []string
	for i, r := range rows {
		g := s.dups.Groups[r.g]
		on := i == s.cursor
		if r.copy < 0 {
			mark := "▸ "
			if s.dupOpen(r.g) {
				mark = "▾ "
			}
			frees := fmt.Sprintf("Frees %s", core.StorageBytes(g.Size*int64(dupLeft(d, g)-1)))
			info := fmt.Sprintf("  %d copies of %s", len(g.Copies), core.StorageBytes(g.Size))
			nameW := max(w-runeWidth(info)-runeWidth(frees)-6, 10)
			name := components.PadRight(components.Truncate(g.Name, nameW), nameW)
			row := swatch(g.Type) + " " + mark
			if on {
				row += t.Accent.Bold(true).Render(name) + t.Strong.Render(info) + "  " + t.Accent.Render(frees)
			} else {
				row += t.Body.Render(name) + t.Muted.Render(info) + "  " + t.Accent.Render(frees)
			}
			body = append(body, components.Truncate(row, w))
			continue
		}
		c := g.Copies[r.copy]
		keep := r.copy == s.dupKeep(r.g)
		radio, word := "( )", "Delete"
		if keep {
			radio, word = "(•)", "Keep"
		}
		if d.StorageGone[c.Path] {
			radio, word = " ✓ ", "In the "+core.RecycleBinName()
		}
		tail := "  " + storDate(c.Mod) + "  " + word
		pathW := max(w-6-runeWidth(tail)-4, 10)
		row := "    " + radio + " " + middleCut(c.Dir, pathW)
		pad := max(w-runeWidth(row)-runeWidth(tail), 0)
		row += strings.Repeat(" ", pad) + tail
		switch {
		case on:
			body = append(body, components.Truncate(t.Accent.Render(row), w))
		case keep:
			body = append(body, components.Truncate(t.Body.Render(row), w))
		default:
			body = append(body, components.Truncate(t.Muted.Render(row), w))
		}
	}
	room := max(avail-len(lines)-1, 2)
	off := 0
	if s.cursor >= room {
		off = s.cursor - room + 1
	}
	lines = append(lines, body[off:min(len(body), off+room)]...)
	lines = append(lines, t.Subtle.Render(components.Truncate("Pick which one to keep. The others go to the "+core.RecycleBinName()+". Sorted by "+dupOrders[s.order]+".", w)))
	return strings.Join(lines, "\n")
}

func runeWidth(s string) int { return lipgloss.Width(s) }

// --- Compare ----------------------------------------------------------------------

var compareOrders = []string{"change", "name"}

func (s *Storage) compareKey(k string, ctx Context) tea.Cmd {
	switch k {
	case "up", "k":
		s.off = max(s.off-1, 0)
	case "down", "j":
		s.off++
	case "s":
		s.order = (s.order + 1) % len(compareOrders)
	}
	return nil
}

func (s *Storage) compareView(ctx Context, w int) []string {
	t := ctx.Theme
	d := ctx.Data
	c := d.StorageCompare
	name := targetShort(s.scan.Target)
	switch {
	case d.StorageCompareErr != "":
		return box(t, "Couldn't load this view", []string{t.Danger.Render(components.Truncate(d.StorageCompareErr, w-4))}, w)
	case c == nil || d.StorageCompareOf != s.scan:
		return []string{t.Muted.Render("Comparing with the previous scan…")}
	case c.Prev.IsZero():
		rows := wrapLines("It's saved. When you scan again (in a few days, or after installing or downloading things) you'll see here which folders grew, which shrank and which large files are new.", w-4)
		if n := len(c.History); n > 0 {
			rows = append(rows, "", t.Subtle.Render(fmt.Sprintf("%.0f GB are in use right now.", float64(c.History[n-1].Size)/(1<<30))))
		}
		return box(t, "This is the first scan of "+name, rows, w)
	}
	sign := "+"
	if c.Delta < 0 {
		sign = "−"
	}
	lines := []string{t.Strong.Render(sign+gb(abs64(c.Delta))) + t.Muted.Render(" GB since "+c.Prev.Local().Format("2 Jan"))}
	if c.DFiles >= 0 {
		lines = append(lines, t.Muted.Render(components.Truncate(fmt.Sprintf("%s more files than in the previous scan. Biggest changes first.", grouped(c.DFiles)), w)))
	} else {
		lines = append(lines, t.Muted.Render(components.Truncate(fmt.Sprintf("%s fewer files than in the previous scan. Biggest changes first.", grouped(-c.DFiles)), w)))
	}
	lines = append(lines, "")
	changes := append([]core.StorageChange(nil), c.Changes...)
	if compareOrders[s.order%len(compareOrders)] == "name" {
		sort.SliceStable(changes, func(i, j int) bool {
			return strings.ToLower(filepath.Base(changes[i].Path)) < strings.ToLower(filepath.Base(changes[j].Path))
		})
	}
	if len(changes) == 0 {
		lines = append(lines, t.Heading.Render("Almost nothing changed"), t.Muted.Render("No folder changed by more than 64 MB."))
	} else {
		var mx int64 = 1
		for _, ch := range changes {
			mx = max(mx, abs64(ch.Delta))
		}
		half := min(max(w/10, 4), 12)
		figW := 24
		nameW := max(w-2*half-figW-4, 12)
		lines = append(lines, t.Muted.Render(components.PadRight("Folder", nameW)+" "+fmt.Sprintf("%*s|%-*s", half, "Shrank", half, "Grew")+fmt.Sprintf(" %*s", figW, "Change · sorted by "+compareOrders[s.order])))
		for _, ch := range changes {
			n := int(float64(abs64(ch.Delta))/float64(mx)*float64(half) + .5)
			n = max(min(n, half), 1)
			var bar string
			if ch.Delta > 0 {
				bar = strings.Repeat(" ", half) + "│" + t.Warning.Render(strings.Repeat("█", n)) + strings.Repeat(" ", half-n)
			} else {
				bar = strings.Repeat(" ", half-n) + t.Success.Render(strings.Repeat("█", n)) + "│" + strings.Repeat(" ", half)
			}
			sgn, fs := "+", "+"
			if ch.Delta < 0 {
				sgn = "−"
			}
			if ch.DFiles < 0 {
				fs = "−"
			}
			fig := fmt.Sprintf("%s%s GB  %s%s files", sgn, gb(abs64(ch.Delta)), fs, grouped(abs64(ch.DFiles)))
			tone := t.Warning
			if ch.Delta < 0 {
				tone = t.Success
			}
			lines = append(lines, components.Truncate(t.Body.Render(components.PadRight(components.Truncate(filepath.Base(ch.Path), nameW), nameW))+" "+bar+" "+tone.Render(fmt.Sprintf("%*s", figW, fig)), w))
			lines = append(lines, "  "+t.Subtle.Render(middleCut(ch.Path, w-2)))
		}
	}
	// Space used at each scan.
	if len(c.History) > 0 {
		var vals []float64
		for _, h := range c.History {
			vals = append(vals, float64(h.Size)/(1<<30))
		}
		lines = append(lines, "", t.Heading.Render("Space used")+t.Muted.Render(fmt.Sprintf("  %s", components.Plural(len(c.History), "scan"))),
			t.Accent.Render(sparkline(vals, min(max(len(vals)*3, 6), w))))
		var pts []string
		for _, h := range c.History[max(len(c.History)-6, 0):] {
			pts = append(pts, fmt.Sprintf("%.0f GB %s", float64(h.Size)/(1<<30), h.When.Local().Format("2 Jan")))
		}
		lines = append(lines, t.Muted.Render(components.Truncate(strings.Join(pts, " · "), w)))
	}
	lines = append(lines, "", t.Heading.Render("New large files")+t.Muted.Render(fmt.Sprintf("  %d since the last scan", len(c.NewBig))))
	if len(c.NewBig) == 0 {
		lines = append(lines, t.Muted.Render("None: no new file over 300 MB showed up."))
	}
	for _, f := range c.NewBig {
		base := filepath.Base(f.Path)
		typ := core.StorageFileType(base, core.StorageExt(base))
		fig := fmt.Sprintf("%s GB", gb(f.Size))
		lines = append(lines, components.Truncate(swatch(typ)+" "+t.Body.Render(components.PadRight(components.Truncate(base, max(w-12, 10)), max(w-12, 10)))+t.Strong.Render(fmt.Sprintf("%9s", fig)), w),
			"  "+t.Subtle.Render(components.Truncate(middleCut(filepath.Dir(f.Path), max(w-16, 10))+", "+f.Mod.Local().Format("2 Jan"), w-2)))
	}
	return lines
}

func abs64(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}
