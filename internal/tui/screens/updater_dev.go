package screens

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/components"
	"github.com/deepakraj1207/atlas/internal/updater"
)

// ---- Development ------------------------------------------------------------------

// UpdDev is the Development tab: Python's pip packages, Node.js with its
// global npm packages, and Git and the other tools winget updates.
type UpdDev struct {
	ui  *UpdaterUI
	idx int
	// off are the packages unticked, per kind: every package starts ticked.
	off map[string]map[string]bool
	// queued are the pip or npm items this tab added to the queue.
	queued map[string]string
}

// NewUpdDev creates the tab.
func NewUpdDev(ui *UpdaterUI) *UpdDev {
	return &UpdDev{ui: ui, off: map[string]map[string]bool{"pip": {}, "npm": {}}, queued: map[string]string{}}
}

// SelfScrolling: the tab fits itself to the height.
func (s *UpdDev) SelfScrolling() bool { return true }

// devRow is one row the cursor can stop on: a package or a winget update.
type devRow struct {
	kind string // "pip", "npm" or "item"
	pkg  core.DevPkg
	it   core.UpdItem
}

var nodeRe = regexp.MustCompile(`(?i)node`)

// devAlias puts the same tool under two names in one row.
func devAlias(n string) string {
	l := strings.ToLower(strings.TrimSpace(n))
	switch {
	case l == "wsl" || strings.Contains(l, "subsystem"):
		return "wsl"
	case l == "node" || l == "nodejs" || l == "node.js":
		return "node"
	}
	return l
}

// split returns the winget updates for Node.js and for the other tools.
func devItems(d UpdaterView) (node, other []core.UpdItem) {
	for _, it := range d.Items {
		if it.Cat != "dev" {
			continue
		}
		if nodeRe.MatchString(firstNonEmptyS(it.WID, it.ID, it.Name)) {
			node = append(node, it)
		} else {
			other = append(other, it)
		}
	}
	return node, other
}

func (s *UpdDev) rows(d UpdaterView) []devRow {
	var out []devRow
	node, other := devItems(d)
	if d.Dev != nil && d.Dev.PipError == "" {
		for _, p := range d.Dev.Pip {
			out = append(out, devRow{kind: "pip", pkg: p})
		}
	}
	for _, it := range node {
		out = append(out, devRow{kind: "item", it: it})
	}
	if d.Dev != nil && d.Dev.Node != "" && d.Dev.NpmError == "" {
		for _, p := range d.Dev.Npm {
			out = append(out, devRow{kind: "npm", pkg: p})
		}
	}
	for _, it := range other {
		out = append(out, devRow{kind: "item", it: it})
	}
	return out
}

// picked are a kind's ticked packages.
func (s *UpdDev) picked(d UpdaterView, kind string) []string {
	if d.Dev == nil {
		return nil
	}
	l := d.Dev.Pip
	if kind == "npm" {
		l = d.Dev.Npm
	}
	var out []string
	for _, p := range l {
		if !s.off[kind][p.Name] {
			out = append(out, p.Name)
		}
	}
	return out
}

// PkgItem is the queue item that updates packages, StellarHub's
// "{n} pip packages".
func PkgItem(kind string, names []string, now time.Time) core.UpdItem {
	name := fmt.Sprintf("%d %s packages", len(names), kind)
	if len(names) == 1 {
		name = fmt.Sprintf("1 %s package", kind)
	}
	pub := "Node.js"
	if kind == "pip" {
		pub = "Python"
	}
	return core.UpdItem{ID: fmt.Sprintf("%s:%d", kind, now.UnixNano()), Kind: kind, Cat: "dev", Name: name, Pub: pub, MB: -1, Pkgs: names}
}

func (s *UpdDev) busy(d UpdaterView, kind string) bool {
	id := s.queued[kind]
	return id != "" && d.InQueue(id)
}

// Update handles keys.
func (s *UpdDev) Update(msg tea.Msg, ctx Context) (Screen, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return s, nil
	}
	d := ctx.Data.Updater
	k := key.String()
	rows := s.rows(d)
	moveIdx(&s.idx, k, len(rows))
	s.idx = clampIdx(s.idx, len(rows))
	if cmd := checkKey(k, d, "dev"); cmd != nil {
		return s, cmd
	}
	if len(rows) == 0 {
		if cmd, ok := queueKey(k, d); ok {
			return s, cmd
		}
		return s, nil
	}
	r := rows[s.idx]
	if r.kind == "item" {
		if cmd, ok := s.ui.listKey(k, &r.it, ctx); ok {
			return s, cmd
		}
		if cmd, ok := queueKey(k, d); ok {
			return s, cmd
		}
		return s, nil
	}
	switch k {
	case " ", "enter":
		s.off[r.kind][r.pkg.Name] = !s.off[r.kind][r.pkg.Name]
	case "a":
		all := len(s.picked(d, r.kind)) == len(s.pkgs(d, r.kind))
		for _, p := range s.pkgs(d, r.kind) {
			s.off[r.kind][p.Name] = all
		}
	case "u":
		if s.busy(d, r.kind) {
			return s, status("Those packages are already in the queue.")
		}
		names := s.picked(d, r.kind)
		if len(names) == 0 {
			return s, status("Pick at least one package.")
		}
		it := PkgItem(r.kind, names, time.Now())
		s.queued[r.kind] = it.ID
		return s, send(ShowActionPreviewMsg{Plan: UpdatePlan("Update "+r.kind+" packages", []core.UpdItem{it}, d.Status.Admin), Confirm: UpdEnqueueMsg{Items: []core.UpdItem{it}}})
	default:
		if cmd, ok := queueKey(k, d); ok {
			return s, cmd
		}
	}
	return s, nil
}

func (s *UpdDev) pkgs(d UpdaterView, kind string) []core.DevPkg {
	if d.Dev == nil {
		return nil
	}
	if kind == "npm" {
		return d.Dev.Npm
	}
	return d.Dev.Pip
}

// Hints lists the keys.
func (s *UpdDev) Hints(ctx Context) []components.KeyHint {
	d := ctx.Data.Updater
	h := updHint("c", "check")
	rows := s.rows(d)
	if len(rows) > 0 {
		if r := rows[clampIdx(s.idx, len(rows))]; r.kind == "item" {
			h = append(h, updHint("space", "select", "enter", "release notes", "u", "update…")...)
		} else {
			h = append(h, updHint("space", "tick", "a", "tick all", "u", "update packages…")...)
		}
	}
	return append(h, queueHints(d)...)
}

// View renders the tab.
func (s *UpdDev) View(ctx Context) string {
	return headed(ctx, "Program Updater", "Programs, Windows, Store and components up to date, in a single queue.", s.body)
}

func (s *UpdDev) body(ctx Context) string {
	t := ctx.Theme
	d := ctx.Data.Updater
	w := ctx.Width()
	var head []string
	dv := d.Dev
	switch {
	case d.DevScanning && dv == nil:
		p := firstNonEmptyS(d.Prog["dev"], "Checking development tools…")
		head = append(head, t.Muted.Render(p))
	case dv == nil && d.DevErr == "":
		return strings.Join(notChecked(ctx, w, "Check to see which pip and npm packages, Node.js, Git and other development tools have a new version."), "\n")
	case dv != nil:
		line := "Last check: " + UpdAgo(time.Now(), dv.At)
		if d.DevCached {
			line += ". These results are from then. Check again to see what is new."
		}
		head = append(head, t.Subtle.Render(components.Truncate(line, w)))
	}
	if d.DevErr != "" {
		head = append(head, t.Danger.Render(components.Truncate("Couldn't check: "+d.DevErr, w)))
	}
	head = append(head, "")
	if dv == nil {
		dv = &core.DevScan{}
	}
	rows := s.rows(d)
	s.idx = clampIdx(s.idx, len(rows))
	var lines []string
	selStart, selEnd, ri := 0, 0, 0
	mark := func(add func()) {
		if ri == s.idx {
			selStart = len(lines)
		}
		add()
		if ri == s.idx {
			selEnd = len(lines)
		}
		ri++
	}
	verOr := func(v, none string) string {
		if v != "" {
			return "version " + v
		}
		if d.DevScanning {
			return "checking…"
		}
		return none
	}
	pkgBlock := func(kind, title, errText string, list []core.DevPkg) {
		switch {
		case errText != "":
			lines = append(lines, wrapStyled(t.Danger, "  "+errText, w)...)
			return
		case len(list) == 0:
			ok := "  ✓ All your pip packages are up to date."
			if kind == "npm" {
				ok = "  ✓ No global npm package is out of date."
			}
			lines = append(lines, t.Success.Render(ok))
			return
		}
		n := len(s.picked(d, kind))
		lines = append(lines, "  "+t.Strong.Render(title)+"  "+t.Muted.Render(fmt.Sprintf("%d, %d ticked", len(list), n)))
		for _, p := range list {
			mark(func() {
				prefix, st := "  ", t.Body.Render
				if ri == s.idx {
					prefix, st = t.Accent.Render("› "), t.Accent.Bold(true).Render
				}
				box := t.Accent.Render("[x]")
				if s.off[kind][p.Name] {
					box = t.Muted.Render("[ ]")
				}
				nw := max(w/2-8, 12)
				lines = append(lines, "  "+prefix+box+" "+components.PadRight(st(components.Truncate(p.Name, nw)), nw)+"  "+
					t.Muted.Render(components.Truncate(p.From+" → "+p.To, w-nw-12)))
			})
		}
		names := s.picked(d, kind)
		if kind == "npm" {
			for i := range names {
				names[i] += "@latest"
			}
		}
		cmd := "python -m pip install -U "
		if kind == "npm" {
			cmd = "npm install -g "
		}
		sel := strings.Join(names, " ")
		if sel == "" {
			sel = "(nothing selected)"
		}
		lines = append(lines, "    "+t.Subtle.Render(components.Truncate(cmd+sel, w-6)))
		if s.busy(d, kind) {
			lines = append(lines, "    "+t.Muted.Render("Queued"))
		}
	}
	item := func(it core.UpdItem) {
		mark(func() { lines = append(lines, s.ui.itemLines(ctx, d, it, ri == s.idx, true, w)...) })
	}
	node, other := devItems(d)
	// Python
	lines = append(lines, t.Strong.Render("Python")+"  "+t.Muted.Render(verOr(dv.Python, "not found")))
	if d.Dev != nil {
		pkgBlock("pip", "Outdated pip packages", dv.PipError, dv.Pip)
	} else if d.DevScanning {
		lines = append(lines, t.Muted.Render("  Asking pip (takes a few seconds)…"))
	}
	// Node.js
	lines = append(lines, "", t.Strong.Render("Node.js")+"  "+t.Muted.Render(verOr(dv.Node, "not installed")))
	for _, it := range node {
		item(it)
	}
	if d.Dev != nil && dv.Node != "" {
		pkgBlock("npm", "Global npm packages", dv.NpmError, dv.Npm)
	} else if d.DevScanning {
		lines = append(lines, t.Muted.Render("  Asking npm…"))
	}
	// Git and other tools
	lines = append(lines, "", t.Strong.Render("Git and other tools")+"  "+t.Muted.Render("Updated with winget"))
	for _, it := range other {
		item(it)
	}
	var ok [][2]string
	if dv.Git != "" {
		ok = append(ok, [2]string{"Git", dv.Git})
	}
	if d.Apps != nil {
		for _, x := range d.Apps.DevOK {
			if !strings.EqualFold(x.Name, "git") {
				ok = append(ok, [2]string{x.Name, x.Ver})
			}
		}
	}
	ok = append(ok, dv.Tools...)
	seen := map[string]bool{}
	lines = append(lines, "  "+t.Strong.Render("Up to date"))
	shown := 0
	for _, x := range ok {
		a := devAlias(x[0])
		if seen[a] || a == "node" {
			continue
		}
		dup := false
		for _, o := range other {
			dup = dup || devAlias(o.Name) == a
		}
		seen[a] = true
		if dup {
			continue
		}
		shown++
		lines = append(lines, "  "+t.Success.Render("✓ ")+components.PadRight(components.Truncate(updater.DisplayName(x[0]), w/2), w/2)+
			t.Muted.Render(firstNonEmptyS(updater.CleanVersion(x[1]), "—")))
	}
	if shown == 0 {
		lines = append(lines, t.Muted.Render("  Nothing else installed."))
	}
	if len(d.Queue) > 0 {
		lines = append(lines, "")
		lines = append(lines, queueView(ctx, d, w, 6)...)
	}
	avail := max(ctx.Height()-len(head), 4)
	return strings.Join(head, "\n") + "\n" + strings.Join(windowLines(lines, selStart, selEnd, avail), "\n")
}
