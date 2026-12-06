package screens

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/hangar"
	"github.com/deepakraj1207/atlas/internal/tui/components"
)

// HgKits is App Hangar's Kits tab: StellarHub's ready-made kits and the
// user's own, which can be shared as a code or a file.
type HgKits struct {
	idx int
	// custom is the kit being customized (its apps ticked or not).
	custom    *hgKitCard
	on        map[string]bool
	cidx      int
	share     string // the share code shown
	shareName string
	importing bool
	imp       textinput.Model
	namer     kitNamer
	imported  string
}

// hgKitCard is a kit as the tab shows it.
type hgKitCard struct {
	id, name, desc string
	mine           bool
	kit            core.HangarKit
	apps           []core.HangarApp
}

// NewHgKits creates the tab.
func NewHgKits() *HgKits {
	in := textinput.New()
	in.Prompt = ""
	in.Placeholder = "HG1.…  or the path of a kit file"
	in.CharLimit = 4000
	in.Cursor.SetMode(cursor.CursorStatic)
	return &HgKits{imp: in, namer: newKitNamer()}
}

// SelfScrolling: the tab fits itself to the height.
func (s *HgKits) SelfScrolling() bool { return true }

// CapturesInput while typing a code, a path or a name, or choosing a
// kit's apps.
func (s *HgKits) CapturesInput() bool {
	return s.importing || s.namer.open || s.custom != nil || s.share != ""
}

// HandlesBack: Esc closes what is open.
func (s *HgKits) HandlesBack(ctx Context) bool {
	s.sync(ctx.Data.Hangar)
	return s.CapturesInput()
}

// sync opens a kit an import just saved, to choose its apps.
func (s *HgKits) sync(d HangarView) {
	if d.Imported == "" || d.Imported == s.imported {
		return
	}
	s.imported = d.Imported
	for i, c := range s.cards(d) {
		if c.mine && c.id == d.Imported {
			s.idx = i
			s.openCustom(d, c)
		}
	}
}

func (s *HgKits) cards(d HangarView) []hgKitCard {
	var out []hgKitCard
	for _, k := range hangar.Kits {
		out = append(out, hgKitCard{id: k.ID, name: k.Name, desc: k.Desc, apps: k.KitApps()})
	}
	for _, k := range d.Kits {
		var apps []core.HangarApp
		for _, a := range k.Apps {
			apps = append(apps, hangar.AppOf(a))
		}
		out = append(out, hgKitCard{id: k.ID, name: firstNonEmptyS(k.Name, "My kit"), mine: true, kit: k, apps: apps})
	}
	return out
}

// full: every app is selected or skipped.
func kitFull(d HangarView, apps []core.HangarApp) bool {
	if len(apps) == 0 {
		return false
	}
	for _, a := range apps {
		if !d.IsSel(a.ID) && !d.Skipped(a.ID) {
			return false
		}
	}
	return true
}

// addKit adds a kit's apps to the selection, leaving out what is
// installed when installed apps are skipped.
func addKit(d HangarView, apps []core.HangarApp) tea.Cmd {
	var pick []core.HangarApp
	n := 0
	for _, a := range apps {
		if d.Skipped(a.ID) {
			continue
		}
		pick = append(pick, a)
		if !d.IsSel(a.ID) {
			n++
		}
	}
	skipped := len(apps) - len(pick)
	msg := "Those apps were already in your selection."
	if n > 0 {
		msg = HgPlural(n, "1 app added to your selection.", "%d apps added to your selection.")
	}
	if skipped > 0 {
		msg += " " + HgPlural(skipped, "1 is already installed.", "%d are already installed.")
	}
	return send(HgSelectMsg{Apps: pick, On: true, Say: msg})
}

func (s *HgKits) openCustom(d HangarView, c hgKitCard) {
	s.custom, s.cidx = &c, 0
	s.on = map[string]bool{}
	for _, a := range c.apps {
		if !d.Skipped(a.ID) {
			s.on[a.ID] = true
		}
	}
}

// Update handles keys.
func (s *HgKits) Update(msg tea.Msg, ctx Context) (Screen, tea.Cmd) {
	d := ctx.Data.Hangar
	s.sync(d)
	cards := s.cards(d)
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return s, nil
	}
	k := key.String()
	switch {
	case s.namer.open:
		return s, s.namer.update(key)
	case s.share != "":
		switch k {
		case "esc", "enter", "q":
			s.share = ""
		}
		return s, nil
	case s.importing:
		switch k {
		case "esc":
			s.importing = false
			s.imp.Blur()
		case "enter":
			text := strings.TrimSpace(s.imp.Value())
			if text == "" {
				return s, nil
			}
			s.importing = false
			s.imp.Blur()
			return s, send(HgKitImportMsg{Text: text})
		default:
			var cmd tea.Cmd
			s.imp, cmd = s.imp.Update(msg)
			return s, cmd
		}
		return s, nil
	case s.custom != nil:
		apps := s.custom.apps
		moveIdx(&s.cidx, k, len(apps))
		switch k {
		case "esc":
			s.custom = nil
		case " ":
			if len(apps) > 0 {
				id := apps[clampIdx(s.cidx, len(apps))].ID
				s.on[id] = !s.on[id]
			}
		case "enter":
			var pick []core.HangarApp
			for _, a := range apps {
				if s.on[a.ID] {
					pick = append(pick, a)
				}
			}
			if len(pick) == 0 {
				return s, status("Tick at least one app.")
			}
			s.custom = nil
			return s, addKit(d, pick)
		}
		return s, nil
	}
	moveIdx(&s.idx, k, len(cards))
	s.idx = clampIdx(s.idx, len(cards))
	var cur *hgKitCard
	if len(cards) > 0 {
		cur = &cards[s.idx]
	}
	switch k {
	case "enter", " ":
		if cur != nil {
			return s, addKit(d, cur.apps)
		}
	case "c":
		if cur != nil {
			s.openCustom(d, *cur)
		}
	case "s":
		if cur != nil && cur.mine {
			s.share, s.shareName = hangar.KitCode(cur.kit.Name, cur.apps), cur.name
		}
	case "e":
		if cur != nil && cur.mine {
			return s, send(HgKitExportMsg{Kit: core.HangarKit{ID: cur.id, Name: cur.kit.Name, Apps: cur.apps}})
		}
	case "d":
		if cur != nil && cur.mine {
			return s, send(HgKitDeleteMsg{ID: cur.id})
		}
	case "u":
		if d.KitUndo != nil {
			return s, send(HgUndoMsg{What: "kit"})
		}
	case "i":
		s.importing = true
		s.imp.SetValue("")
		return s, s.imp.Focus()
	case "K":
		return s, s.namer.start(d.Sel)
	}
	return s, nil
}

// Hints lists the keys.
func (s *HgKits) Hints(ctx Context) []components.KeyHint {
	switch {
	case s.namer.open:
		return updHint("enter", "save", "esc", "cancel")
	case s.share != "":
		return updHint("esc", "done")
	case s.importing:
		return updHint("enter", "import", "esc", "cancel")
	case s.custom != nil:
		return updHint("space", "tick", "enter", "add the ticked apps", "esc", "cancel")
	}
	d := ctx.Data.Hangar
	cards := s.cards(d)
	h := updHint("enter", "add to selection", "c", "customize")
	if len(cards) > 0 && cards[clampIdx(s.idx, len(cards))].mine {
		h = append(h, updHint("s", "share code", "e", "export", "d", "delete")...)
	}
	if d.KitUndo != nil {
		h = append(h, updHint("u", "undo")...)
	}
	h = append(h, updHint("i", "import")...)
	if len(d.Sel) > 0 {
		h = append(h, updHint("K", "save the selection as a kit")...)
	}
	return h
}

func (s *HgKits) cardLine(ctx Context, d HangarView, c hgKitCard, sel bool, w int) []string {
	t := ctx.Theme
	inst := 0
	for _, a := range c.apps {
		if d.Inst[a.ID] {
			inst++
		}
	}
	sub := []string{nApps(len(c.apps))}
	if inst > 0 {
		sub = append(sub, fmt.Sprintf("%d installed", inst))
	}
	if c.mine && !c.kit.At.IsZero() {
		sub = append(sub, hgDate(c.kit.At))
	}
	state := ""
	nSel := 0
	for _, a := range c.apps {
		if d.IsSel(a.ID) {
			nSel++
		}
	}
	switch {
	case kitFull(d, c.apps):
		state = t.Success.Render("✓ In your selection")
	case nSel > 0:
		state = t.Subtle.Render("Enter adds the rest")
	}
	prefix, name := "  ", components.PadRight(c.name, 18)
	if sel {
		prefix, name = t.Accent.Render("› "), t.Accent.Bold(true).Render(name)
	}
	line := prefix + name + "  " + t.Muted.Render(strings.Join(sub, ", "))
	if state != "" {
		line += "  " + state
	}
	lines := []string{components.Truncate(line, w)}
	if sel {
		if c.desc != "" {
			lines = append(lines, wrapStyled(t.Subtle, "    "+c.desc, w)...)
		}
		var names []string
		for _, a := range c.apps {
			n := a.Name
			if d.Inst[a.ID] {
				n += " ✓"
			}
			names = append(names, n)
		}
		lines = append(lines, wrapIndent(t.Muted, strings.Join(names, ", "), w, "    ")...)
	}
	return lines
}

// wrapIndent wraps text with every line indented.
func wrapIndent(st interface{ Render(...string) string }, text string, w int, indent string) []string {
	var out []string
	for _, l := range wrapLines(text, max(w-len(indent), 10)) {
		out = append(out, st.Render(indent+l))
	}
	return out
}

// View renders the tab.
func (s *HgKits) View(ctx Context) string {
	return headed(ctx, "App Hangar", "Pick the apps you want and install them all at once.", s.body)
}

func (s *HgKits) body(ctx Context) string {
	t := ctx.Theme
	d := ctx.Data.Hangar
	s.sync(d)
	w := ctx.Width()
	switch {
	case s.namer.open:
		return strings.Join(s.namer.view(ctx, w), "\n")
	case s.share != "":
		lines := []string{t.Strong.Render("Share “" + s.shareName + "”"),
			t.Muted.Render(components.Truncate("Paste this code in App Hangar on another PC (Kits, i import) to get the same apps.", w)), ""}
		for _, l := range wrapLines(s.share, w) {
			lines = append(lines, t.Accent.Render(l))
		}
		lines = append(lines, "", t.Subtle.Render("Select the code with the mouse to copy it. Esc when done."))
		return strings.Join(lines, "\n")
	case s.importing:
		return strings.Join([]string{t.Strong.Render("Import a kit"),
			t.Muted.Render(components.Truncate("Paste a code someone shared with you, or type the path of a kit file.", w)), "",
			t.Subtle.Render("Code or file  ") + s.imp.View(), "", t.Subtle.Render("Enter imports · Esc cancels")}, "\n")
	case s.custom != nil:
		c := s.custom
		lines := []string{t.Strong.Render(c.name), wrapStyled(t.Muted, strings.TrimSpace(c.desc+" Untick what you don't want."), w)[0], ""}
		head := len(lines)
		var list []string
		s.cidx = clampIdx(s.cidx, len(c.apps))
		for i, a := range c.apps {
			box := t.Subtle.Render("[ ]")
			if s.on[a.ID] {
				box = t.Accent.Render("[✓]")
			}
			prefix, name := "  ", components.PadRight(a.Name, 26)
			if i == s.cidx {
				prefix, name = t.Accent.Render("› "), t.Accent.Bold(true).Render(name)
			}
			sub := a.Pub
			if app, ok := hangar.Find(a.ID); ok {
				sub = app.Desc
			}
			if d.Inst[a.ID] {
				sub = t.Success.Render("Installed")
			}
			list = append(list, components.Truncate(prefix+box+" "+name+"  "+t.Muted.Render(sub), w))
		}
		n := 0
		for _, a := range c.apps {
			if s.on[a.ID] {
				n++
			}
		}
		foot := []string{"", t.Accent.Bold(true).Render("Enter  " + HgPlural(n, "Add 1 app", "Add %d apps"))}
		avail := max(ctx.Height()-head-len(foot), 3)
		lines = append(lines, windowLines(list, s.cidx, s.cidx+1, avail)...)
		return strings.Join(append(lines, foot...), "\n")
	}
	cards := s.cards(d)
	s.idx = clampIdx(s.idx, len(cards))
	var lines []string
	selStart, selEnd := 0, 0
	lines = append(lines, t.Strong.Render("Ready-made kits"),
		t.Muted.Render(components.Truncate("Start from a kit and adjust it to taste. Apps you already have are skipped.", w)), "")
	mineShown := false
	for i, c := range cards {
		if c.mine && !mineShown {
			mineShown = true
			lines = append(lines, "", t.Strong.Render("Your kits"),
				t.Muted.Render(components.Truncate("Save a selection to set up another PC the same way: as a file, or as a short code you can paste.", w)), "")
		}
		if i == s.idx {
			selStart = len(lines)
		}
		lines = append(lines, s.cardLine(ctx, d, c, i == s.idx, w)...)
		if i == s.idx {
			selEnd = len(lines)
		}
	}
	if !mineShown {
		lines = append(lines, "", t.Strong.Render("Your kits"),
			t.Muted.Render(components.Truncate("Save a selection to set up another PC the same way: as a file, or as a short code you can paste.", w)), "",
		)
		lines = append(lines, wrapIndent(t.Subtle, "No kits of your own yet. Pick apps in the catalog, then save them here (K). Import a kit file or paste a code someone shared with you (i).", w, "  ")...)
	}
	return strings.Join(windowLines(lines, selStart, selEnd, max(ctx.Height(), 4)), "\n")
}
