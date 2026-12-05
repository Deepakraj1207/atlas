package screens

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/components"
)

// Registry is Super Optimizer's opt-in Registry tab, ported from
// StellarHub: only entries that point to files that no longer exist, each
// backed up before it is deleted.
type Registry struct {
	idx int
	sel map[string]bool
	gen int
}

// NewRegistry creates the tab.
func NewRegistry() *Registry { return &Registry{sel: map[string]bool{}} }

// SelfScrolling: the tab fits itself to the height.
func (r *Registry) SelfScrolling() bool { return true }

type regRow struct {
	group int
	e     core.RegEntry
}

func regRows(gs []core.RegGroup) []regRow {
	var out []regRow
	for gi, g := range gs {
		for _, e := range g.Items {
			out = append(out, regRow{gi, e})
		}
	}
	return out
}

// RegNeedsAdmin is StellarHub's test on the entry as shown: the whole
// computer's entries (HKLM) and the user's policies need administrator
// rights.
func RegNeedsAdmin(key string) bool {
	k := strings.ToUpper(key)
	return strings.HasPrefix(k, `HKLM`) || strings.HasPrefix(k, `HKCU\SOFTWARE\POLICIES`)
}

// sync selects everything after each scan, as StellarHub does.
func (r *Registry) sync(d DataView) {
	if r.gen == d.RegistryGen {
		return
	}
	r.gen = d.RegistryGen
	clear(r.sel)
	for _, row := range regRows(d.Registry) {
		r.sel[row.e.ID] = true
	}
}

func (r *Registry) chosen(d DataView) []core.RegEntry {
	var out []core.RegEntry
	for _, row := range regRows(d.Registry) {
		if r.sel[row.e.ID] {
			out = append(out, row.e)
		}
	}
	return out
}

// Selected counts the chosen entries (for tests).
func (r *Registry) Selected() int {
	n := 0
	for _, on := range r.sel {
		if on {
			n++
		}
	}
	return n
}

// Update handles keys.
func (r *Registry) Update(msg tea.Msg, ctx Context) (Screen, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return r, nil
	}
	d := ctx.Data
	if !d.RegistryAvailable || d.RegistryBusy != "" || d.RegistryScanning != "" {
		return r, nil
	}
	r.sync(d)
	rows := regRows(d.Registry)
	k := key.String()
	moveIdx(&r.idx, k, len(rows))
	switch k {
	case "s", "f5":
		return r, send(ScanRegistryMsg{})
	case "u":
		if d.RegistryBackup == "" {
			return r, nil
		}
		return r, send(ShowActionPreviewMsg{Plan: RegistryUndoPlan(d.RegistryBackup, d.RegistryFolder), Confirm: UndoRegistryMsg{Backup: d.RegistryBackup}})
	case " ":
		if len(rows) > 0 {
			id := rows[clampIdx(r.idx, len(rows))].e.ID
			r.sel[id] = !r.sel[id]
		}
	case "a":
		if len(rows) == 0 {
			return r, nil
		}
		g := d.Registry[rows[clampIdx(r.idx, len(rows))].group]
		all := true
		for _, e := range g.Items {
			all = all && r.sel[e.ID]
		}
		for _, e := range g.Items {
			r.sel[e.ID] = !all
		}
	case "f", "enter":
		es := r.chosen(d)
		if len(es) == 0 {
			return r, nil
		}
		for _, e := range es {
			if RegNeedsAdmin(e.Key) && !d.RegistryAdmin {
				return r, send(StatusMsg{Status: components.Status{Text: "Start ATLAS as administrator to fix system registry entries.", Kind: components.StatusWarning}})
			}
		}
		ids := make([]string, len(es))
		for i, e := range es {
			ids[i] = e.ID
		}
		return r, send(ShowActionPreviewMsg{Plan: RegistryFixPlan(es), Confirm: FixRegistryMsg{IDs: ids}})
	}
	return r, nil
}

// RegistryFixPlan is the preview of a fix.
func RegistryFixPlan(es []core.RegEntry) core.ActionPlan {
	what := make([]string, len(es))
	for i, e := range es {
		what[i] = "Delete " + e.Key + ": " + e.Why
	}
	n := "1 entry"
	if len(es) != 1 {
		n = fmt.Sprintf("%d entries", len(es))
	}
	return core.ActionPlan{
		Title:       "Fix " + n,
		WhatHappens: "ATLAS saves a backup of each entry (a .reg file for a key, the exact value otherwise), checks it is still broken, and then deletes it.",
		Why:         "These entries point to files that no longer exist. Cleaning the registry barely speeds up Windows; it only tidies what is genuinely broken.",
		WhatChanges: what,
		Safety:      "Each backup is written before its entry is deleted. An entry that works again, or that Windows protects, is left as it is.",
		Reversible:  "Yes: u puts the backup back. It is kept in ATLAS's data folder.",
		Available:   true,
		Destructive: true,
	}
}

// RegistryUndoPlan is the preview of putting a backup back.
func RegistryUndoPlan(backup, folder string) core.ActionPlan {
	return core.ActionPlan{
		Title:       "Restore the registry backup",
		WhatHappens: "ATLAS puts back every entry it deleted in the last fix, exactly as it was.",
		Why:         "To undo the fix.",
		WhatChanges: []string{"The entries saved in " + folder + " are written back to the registry"},
		Safety:      "Only what the fix deleted is written back.",
		Reversible:  "Yes: fix the entries again.",
		Technical:   []string{"backup " + backup},
		Available:   true,
	}
}

// Hints lists the keys.
func (r *Registry) Hints(ctx Context) []components.KeyHint {
	d := ctx.Data
	if !d.RegistryAvailable || d.RegistryBusy != "" || d.RegistryScanning != "" {
		return nil
	}
	var h []components.KeyHint
	if len(d.Registry) > 0 {
		h = append(h, components.KeyHint{Key: "↑/↓", Desc: "choose"}, components.KeyHint{Key: "space", Desc: "select"},
			components.KeyHint{Key: "a", Desc: "all in group"})
		if r.Selected() > 0 {
			h = append(h, components.KeyHint{Key: "f", Desc: "fix selected…"})
		}
	}
	if d.RegistryBackup != "" {
		h = append(h, components.KeyHint{Key: "u", Desc: "restore the backup…"})
	}
	return append(h, components.KeyHint{Key: "s", Desc: "check again"})
}

// View renders the tab.
func (r *Registry) View(ctx Context) string {
	t := ctx.Theme
	d := ctx.Data
	w := ctx.Width()
	head := pageHead(ctx, "Registry", "Only entries that point to files that no longer exist", w) + "\n\n"
	avail := max(ctx.Height()-strings.Count(head, "\n"), 3)
	switch {
	case !d.RegistryAvailable:
		return head + components.ErrorState{Title: "The registry cleaner is unavailable", Summary: "Only Windows has a registry."}.Render(t, w)
	case d.RegistryBusy != "":
		return head + t.Accent.Render(d.RegistryBusy)
	case d.RegistryScanning != "":
		return head + t.Muted.Render("Looking for broken registry entries… "+d.RegistryScanning) + "\n" + t.Subtle.Render("Read-only; nothing changes.")
	case d.RegistryErr != "" && !d.RegistryScanned:
		return head + components.ErrorState{Title: "Couldn't read the registry", Summary: d.RegistryErr, Hint: "Press s to try again."}.Render(t, w)
	case !d.RegistryScanned:
		return head + t.Muted.Render("Looking for broken registry entries…")
	}
	r.sync(d)
	rows := regRows(d.Registry)
	if len(rows) == 0 {
		text := "Nothing points to files that no longer exist."
		if d.RegistryBackup != "" {
			text = "The backup of what was fixed is in " + d.RegistryFolder + ". Press u to restore it."
		}
		return head + t.Success.Render("✓ No broken entries") + "\n\n" + t.Muted.Render(components.Wrap(text, w))
	}
	note := t.Title.Render("What gets fixed here") + "\n" + t.Muted.Render(components.Wrap(
		"Cleaning the registry barely speeds up Windows. Only genuinely broken entries are touched here, the ones pointing to files that no longer exist. A .reg backup is saved first so you can undo.", w))
	note += "\n" + t.Accent.Bold(true).Render(fmt.Sprint(r.Selected())) + t.Muted.Render(" selected")
	if d.RegistryBackup != "" {
		note += t.Muted.Render("  ·  u restores the last fix")
	}
	note += "\n"

	inner := max(w-4, 20)
	var lines []string
	selStart, selEnd := 0, 0
	cur := clampIdx(r.idx, len(rows))
	for i, row := range rows {
		if i == 0 || rows[i-1].group != row.group {
			g := d.Registry[row.group]
			n := 0
			for _, e := range g.Items {
				if r.sel[e.ID] {
					n++
				}
			}
			box := "[ ]"
			switch {
			case n == len(g.Items):
				box = t.Accent.Render("[x]")
			case n > 0:
				box = t.Accent.Render("[-]")
			}
			if len(lines) > 0 {
				lines = append(lines, "")
			}
			lines = append(lines, components.Truncate(box+" "+t.Title.Render(g.Name)+"  "+t.Subtle.Render(fmt.Sprint(len(g.Items))), inner))
		}
		focus := i == cur
		prefix, style := "  ", t.Body.Render
		if focus {
			prefix, style = t.Accent.Render("› "), t.Accent.Bold(true).Render
			selStart = len(lines)
		}
		box := "[ ]"
		if r.sel[row.e.ID] {
			box = t.Accent.Render("[x]")
		}
		lines = append(lines, components.Truncate(prefix+box+" "+style(row.e.Key), inner))
		why := t.Muted.Render
		if !focus {
			why = t.Subtle.Render
		}
		for _, l := range strings.Split(components.Wrap(row.e.Why, max(inner-8, 10)), "\n") {
			lines = append(lines, "      "+why(l))
		}
		if focus {
			selEnd = len(lines)
		}
	}
	bh := min(len(lines)+2, max(avail-strings.Count(note, "\n")-2, 3))
	return head + note + "\n" + components.Box(t, fmt.Sprintf("Broken entries · %d", len(rows)), strings.Join(windowLines(lines, selStart, max(selEnd, selStart+1), bh-2), "\n"), w, bh)
}
