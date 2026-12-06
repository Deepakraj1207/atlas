package screens

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/components"
)

// RemoverPrograms is Program Remover's Programs tab: every installed
// program, searchable, filtered and sorted as in StellarHub, with its
// details and the uninstall flow.
type RemoverPrograms struct {
	flow      *RemoverFlowUI
	search    textinput.Model
	searching bool
	filter    string
	sortBy    string
	cursor    int
	detail    bool
}

// RemoverPrepMsg asks what is known before uninstalling (the details).
type RemoverPrepMsg struct{ Program core.RemoverProgram }

// NewRemoverPrograms creates the tab.
func NewRemoverPrograms(flow *RemoverFlowUI) *RemoverPrograms {
	in := textinput.New()
	in.Prompt = ""
	in.Placeholder = "Search for a program or publisher"
	in.CharLimit = 80
	in.Cursor.SetMode(cursor.CursorStatic)
	return &RemoverPrograms{flow: flow, search: in, filter: "all", sortBy: "name"}
}

// SelfScrolling: the tab fits itself to the height.
func (s *RemoverPrograms) SelfScrolling() bool { return true }

// CapturesInput while searching or while the uninstall flow is open.
func (s *RemoverPrograms) CapturesInput() bool { return s.searching || s.flow.Open() }

// HandlesBack: Esc closes the details, clears the search or the flow.
func (s *RemoverPrograms) HandlesBack(ctx Context) bool {
	return s.detail || s.search.Value() != "" || ctx.Data.Remover.Flow != nil
}

// Query is the search text (for tests).
func (s *RemoverPrograms) Query() string { return s.search.Value() }

// DetailOpen reports whether a program's details are shown (for tests).
func (s *RemoverPrograms) DetailOpen() bool { return s.detail }

// Filter is the open filter (for tests).
func (s *RemoverPrograms) Filter() string { return s.filter }

// Flow is the uninstall flow's state (for tests).
func (s *RemoverPrograms) Flow() *RemoverFlowUI { return s.flow }

type filterDef struct{ id, label string }

func programFilters(native bool) []filterDef {
	f := []filterDef{{"all", "All"}, {"recent", "Recent"}, {"big", "Large"}}
	if native {
		f = append(f, filterDef{"store", "Store"})
	}
	return append(f, filterDef{"sys", "System"})
}

var progSorts = []filterDef{{"name", "Name"}, {"size", "Size"}, {"date", "Installed"}, {"version", "Version"}}

// component marks the packages ATLAS's list calls system components
// (Linux libraries): shown under System only.
func component(p core.RemoverProgram) bool {
	return p.Protected != nil && p.Protected.Category == "component"
}

// Visible are the programs the search, filter and sort show.
func (s *RemoverPrograms) Visible(ctx Context) []core.RemoverProgram {
	terms := strings.Fields(strings.ToLower(s.search.Value()))
	now := ctx.Now
	if now.IsZero() {
		now = time.Now()
	}
	var out []core.RemoverProgram
	for _, p := range ctx.Data.Remover.Programs {
		ok := true
		switch s.filter {
		case "all":
			ok = !component(p)
		case "recent":
			d := programDate(p)
			ok = !d.IsZero() && now.Sub(d) <= 14*24*time.Hour && !component(p)
		case "big":
			ok = p.Size >= 1000<<20
		case "store":
			ok = p.Source == "store"
		case "sys":
			ok = p.Protected != nil
		}
		if !ok {
			continue
		}
		hay := strings.ToLower(p.Name + " " + p.Publisher + " " + p.PackageID)
		for _, t := range terms {
			if !strings.Contains(hay, t) {
				ok = false
				break
			}
		}
		if ok {
			out = append(out, p)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		switch s.sortBy {
		case "size":
			if a.Size != b.Size {
				return a.Size > b.Size
			}
		case "date":
			if a.Date != b.Date {
				return a.Date > b.Date
			}
		case "version":
			if a.Version != b.Version {
				return a.Version < b.Version
			}
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
	return out
}

// Update handles keys.
func (s *RemoverPrograms) Update(msg tea.Msg, ctx Context) (Screen, tea.Cmd) {
	if ctx.Data.Remover.Flow != nil {
		return s, s.flow.Update(msg, ctx)
	}
	s.flow.sync(ctx.Data.Remover)
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return s, nil
	}
	if s.searching {
		switch key.String() {
		case "esc":
			s.searching = false
			s.search.Blur()
			s.search.SetValue("")
		case "enter", "tab", "down":
			s.searching = false
			s.search.Blur()
		default:
			var cmd tea.Cmd
			s.search, cmd = s.search.Update(msg)
			s.cursor = 0
			return s, cmd
		}
		return s, nil
	}
	vis := s.Visible(ctx)
	k := key.String()
	var cur *core.RemoverProgram
	if len(vis) > 0 {
		s.cursor = clampIdx(s.cursor, len(vis))
		cur = &vis[s.cursor]
	}
	if s.detail {
		switch k {
		case "esc", "enter", "backspace", "q":
			s.detail = false
		case "u":
			return s, s.uninstall(ctx, cur)
		case "e":
			return s, s.explain(ctx, cur)
		}
		return s, nil
	}
	moveIdx(&s.cursor, k, len(vis))
	switch k {
	case "/":
		s.searching = true
		return s, s.search.Focus()
	case "esc":
		s.search.SetValue("")
		s.cursor = 0
	case "f":
		fs := programFilters(ctx.Data.Remover.Native)
		for i, f := range fs {
			if f.id == s.filter {
				s.filter = fs[(i+1)%len(fs)].id
				break
			}
		}
		s.cursor = 0
	case "o":
		for i, f := range progSorts {
			if f.id == s.sortBy {
				s.sortBy = progSorts[(i+1)%len(progSorts)].id
				break
			}
		}
		s.cursor = 0
	case "s", "f5":
		if !ctx.Data.Remover.Native && len(ctx.Data.Remover.Programs) == 0 {
			if !ctx.Data.Available {
				return s, nil
			}
			return s, requestScan(ctx)
		}
		return s, send(RemoverRefreshMsg{})
	case "enter":
		if cur == nil && !ctx.Data.Remover.Native && len(ctx.Data.Remover.Programs) == 0 && ctx.Data.Available {
			return s, requestScan(ctx)
		}
		if cur != nil {
			s.detail = true
			if _, known := ctx.Data.Remover.Prep[cur.ID]; !known && ctx.Data.Remover.Native {
				return s, send(RemoverPrepMsg{Program: *cur})
			}
		}
	case "u":
		return s, s.uninstall(ctx, cur)
	case "e":
		return s, s.explain(ctx, cur)
	}
	return s, nil
}

func (s *RemoverPrograms) uninstall(ctx Context, p *core.RemoverProgram) tea.Cmd {
	if p == nil {
		return nil
	}
	if p.Protected != nil && p.Protected.Blocked {
		return send(StatusMsg{Status: components.Status{Text: p.Name + " is essential to Windows and cannot be uninstalled."}})
	}
	return send(RemoverOpenMsg{Program: *p})
}

func (s *RemoverPrograms) explain(ctx Context, p *core.RemoverProgram) tea.Cmd {
	if p == nil {
		return nil
	}
	it := core.SoftwareItem{Name: p.Name, Version: p.Version, Publisher: p.Publisher, PackageID: p.PackageID, Source: p.Manager}
	if component(*p) {
		it.Kind = core.KindComponent
	}
	return requestExplain(core.NameAndVersion(p.Name, p.Version), ItemQuestion(ctx, it))
}

// Hints lists the keys.
func (s *RemoverPrograms) Hints(ctx Context) []components.KeyHint {
	if ctx.Data.Remover.Flow != nil {
		return s.flow.Hints(ctx)
	}
	if s.searching {
		return []components.KeyHint{{Key: "enter", Desc: "done"}, {Key: "esc", Desc: "clear"}}
	}
	if s.detail {
		return append(append([]components.KeyHint{{Key: "u", Desc: "uninstall…"}}, explainHint(ctx)...), components.KeyHint{Key: "esc", Desc: "back"})
	}
	if !ctx.Data.Remover.Native && len(ctx.Data.Remover.Programs) == 0 {
		return []components.KeyHint{{Key: "s", Desc: "scan"}}
	}
	h := []components.KeyHint{{Key: "↑/↓", Desc: "choose"}, {Key: "enter", Desc: "details"}, {Key: "u", Desc: "uninstall…"}}
	h = append(h, explainHint(ctx)...)
	return append(h, components.KeyHint{Key: "/", Desc: "search"}, components.KeyHint{Key: "f", Desc: "filter"},
		components.KeyHint{Key: "o", Desc: "sort"}, components.KeyHint{Key: "s", Desc: "read again"})
}

// View renders the tab.
func (s *RemoverPrograms) View(ctx Context) string {
	t := ctx.Theme
	d := ctx.Data.Remover
	w := ctx.Width()
	head := pageHead(ctx, "Program Remover", "Uninstall programs and what they leave behind", w) + "\n\n"
	s.flow.sync(d)
	data := ctx.Data
	switch {
	case !d.Native && !data.Available:
		return head + components.ErrorState{
			Title:       "Your software list can't be loaded",
			Summary:     "ATLAS couldn't open its saved data, so it can't show the programs your package managers installed. Scanning needs it too.",
			Details:     data.StoreErr,
			ShowDetails: ctx.Advanced(),
			Hint:        "Settings (,) shows where the data file lives.",
		}.Render(t, w)
	case !d.Native && !data.Loaded:
		return head + t.Muted.Render("Loading your saved software list…")
	case !d.Available:
		return removerUnavailable(ctx, head, w)
	case d.Flow != nil:
		return s.flow.View(ctx, head)
	case d.Native && !d.Read && d.Err != "":
		return head + components.ErrorState{Title: "Could not read the program list", Summary: d.Err, Hint: "Press s to try again."}.Render(t, w)
	case d.Native && !d.Read:
		return head + t.Muted.Render("Reading installed programs…")
	case !d.Native && len(d.Programs) == 0 && ctx.Data.Scan != nil:
		return head + t.Muted.Render("Scanning your system… Press x to stop.")
	case !d.Native && len(d.Programs) == 0:
		msg := "Press s to scan this computer: the programs your package managers installed appear here."
		if ctx.Data.Summary != nil {
			msg = "The saved list has no programs."
		}
		return head + components.EmptyState{Title: "No programs yet", Message: msg}.Render(t, w)
	}
	vis := s.Visible(ctx)
	s.cursor = clampIdx(s.cursor, len(vis))
	if s.detail && len(vis) > 0 {
		return head + s.detailView(ctx, vis[s.cursor], w)
	}
	s.detail = false
	var top []string
	if s.searching || s.search.Value() != "" {
		top = append(top, t.Subtle.Render("Search  ")+s.search.View())
	}
	var fl []string
	for _, f := range programFilters(d.Native) {
		if f.id == s.filter {
			fl = append(fl, t.Accent.Bold(true).Render(f.label))
		} else {
			fl = append(fl, t.Muted.Render(f.label))
		}
	}
	sortLabel := ""
	for _, f := range progSorts {
		if f.id == s.sortBy {
			sortLabel = f.label
		}
	}
	top = append(top, components.Truncate(t.Subtle.Render("Show (f)  ")+strings.Join(fl, t.Subtle.Render(" · "))+t.Subtle.Render("   Sort (o)  ")+t.Body.Render(sortLabel), w))
	var total int64
	for _, p := range vis {
		total += p.Size
	}
	count := rplural(len(vis), "{n} program", "{n} programs")
	if total > 0 {
		count += fmt.Sprintf(", %.1f GB", float64(total)/(1<<30))
	}
	if d.Loading {
		count += t.Subtle.Render("  · reading again…")
	}
	top = append(top, t.Muted.Render(count))
	headTop := strings.Join(top, "\n") + "\n"
	avail := max(ctx.Height()-strings.Count(head+headTop, "\n")-1, 4)

	inner := max(w-4, 30)
	verW, sizeW, dateW := 14, 8, 12
	if inner < 70 {
		verW, dateW = 0, 0
	}
	// A row is the cursor (2), the name, two spaces and the version, then
	// the size and the date, each after two spaces.
	nameW := max(inner-verW-sizeW-dateW-8, 12)
	hdr := t.Subtle.Render(components.PadRight("  Program", nameW+2))
	if verW > 0 {
		hdr += t.Subtle.Render(components.PadRight("  Version", verW+2))
	}
	hdr += t.Subtle.Render(padLeft("Size", sizeW+2))
	if dateW > 0 {
		hdr += t.Subtle.Render(padLeft("Installed", dateW+2))
	}
	var lines []string
	for i, p := range vis {
		prefix, style := "  ", t.Body.Render
		if i == s.cursor {
			prefix, style = t.Accent.Render("› "), t.Accent.Bold(true).Render
		}
		name := style(p.Name)
		if p.Protected != nil && !component(p) {
			name += " " + t.Warning.Render("protected")
		}
		if p.Publisher != "" {
			name += "  " + t.Subtle.Render(p.Publisher)
		}
		line := prefix + components.PadRight(components.Truncate(name, nameW), nameW)
		if verW > 0 {
			line += "  " + t.Muted.Render(components.PadRight(components.Truncate(p.Version, verW), verW))
		}
		line += padLeft(t.Muted.Render(MB(p.Size)), sizeW+2)
		if dateW > 0 {
			line += padLeft(t.Muted.Render(shortDate(programDate(p))), dateW+2)
		}
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		lines = append(lines, t.Muted.Render("No program matches."))
	}
	bh := min(len(lines)+3, avail)
	body := hdr + "\n" + strings.Join(windowLines(lines, s.cursor, s.cursor+1, bh-3), "\n")
	return head + headTop + components.Box(t, fmt.Sprintf("Programs · %d", len(vis)), body, w, bh)
}

func (s *RemoverPrograms) detailView(ctx Context, p core.RemoverProgram, w int) string {
	t := ctx.Theme
	d := ctx.Data.Remover
	var lines []string
	lines = append(lines, t.Title.Render(p.Name))
	if p.Publisher != "" {
		lines = append(lines, t.Muted.Render(p.Publisher))
	}
	var chips []string
	if p.Arch != "" {
		chips = append(chips, t.Badge.Render(p.Arch))
	}
	if p.Source == "store" {
		chips = append(chips, t.Accent.Render("Microsoft Store"))
	}
	if p.Protected != nil {
		label := "Protected"
		if component(p) {
			label = "System component"
		}
		chips = append(chips, t.Warning.Render(label))
	}
	if p.CanQuiet && p.Protected == nil && d.Native {
		chips = append(chips, t.Success.Render("Supports silent mode"))
	}
	if len(chips) > 0 {
		lines = append(lines, strings.Join(chips, "  "))
	}
	rows := [][2]string{{"Version", or(p.Version, "—")}, {"Installed", shortDate(programDate(p))}, {"Size on disk", MB(p.Size)}}
	if p.KindLabel != "" {
		rows = append(rows, [2]string{"Installer", p.KindLabel})
	}
	if p.Manager != "" {
		rows = append(rows, [2]string{"Package manager", p.Manager})
	}
	loc := or(p.Location, "—")
	if p.LocationInferred {
		loc += " (deduced)"
	}
	rows = append(rows, [2]string{"Location", loc})
	if d.Native {
		cmd := "Checking…"
		if pr, ok := d.Prep[p.ID]; ok {
			cmd = or(pr.Command, "None")
			if p.Source == "store" {
				cmd = "Remove the Store package"
			}
		}
		rows = append(rows, [2]string{"Uninstaller", cmd})
	}
	lines = append(lines, "", components.LabelValue(t, rows))
	note := func(s string) { lines = append(lines, "", t.Warning.Render(components.Wrap(s, w))) }
	if p.Broken || p.NoUninstaller {
		note("The official uninstaller is missing or broken: use forced mode, which removes everything with the leftover scanner.")
	}
	if pr, ok := d.Prep[p.ID]; ok && len(pr.Processes) > 0 {
		note(fmt.Sprintf("It is open (%s). It will be closed gently before uninstalling.", strings.Join(firstN(pr.Processes, 3), ", ")))
	}
	if p.Protected != nil {
		switch {
		case p.Protected.Blocked:
			note("It is essential to Windows and cannot be uninstalled.")
		case component(p):
			note("Other packages may need it. Its package manager checks that before removing it.")
		default:
			note("Other programs may need it (runtimes, drivers, antivirus, VPN). It can be removed, but without forced mode and with a limited leftover search.")
		}
	}
	return strings.Join(lines, "\n")
}

func or(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

var _ = lipgloss.Width
