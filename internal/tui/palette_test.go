package tui

import (
	"strings"
	"testing"

	"github.com/deepakraj1207/atlas/internal/config"
	"github.com/deepakraj1207/atlas/internal/tui/nav"
	"github.com/deepakraj1207/atlas/internal/tui/screens"
)

func paletteRows(m Model) []string {
	var out []string
	for _, it := range m.paletteList() {
		out = append(out, it.group+": "+it.path+"|"+it.t)
	}
	return out
}

func TestPaletteOpensModulesSectionsAndActions(t *testing.T) {
	m, _ := newTestModel(t)
	m = press(t, m, "ctrl+k")
	if m.pal == nil {
		t.Fatal("Ctrl+K opens the palette")
	}
	v := m.View()
	mustShow(t, v, "Search", "Search modules, sections and actions", "MODULES", "Home", "Live Monitor", "Open")
	rows := paletteRows(m)
	for _, r := range rows {
		if strings.HasPrefix(r, "Sections") {
			t.Fatalf("with nothing typed, sections stay out: %v", r)
		}
	}
	if len(rows) != palMax || rows[0] != "Modules: |Home" || rows[13] != "Modules: |Settings" || !strings.HasPrefix(rows[14], "Actions") {
		t.Fatalf("rows %v", rows)
	}
	// Typing filters word by word, in any order and without accents.
	m = typeText(t, m, "test KEY")
	if rows := paletteRows(m); len(rows) != 2 || rows[0] != "Sections: Device Tester|Keyboard" || rows[1] != "Actions: |Test the keyboard" {
		t.Fatalf("test KEY: %v", rows)
	}
	m = press(t, m, "down")
	m = press(t, m, "enter")
	if m.pal != nil || m.Section() != nav.DeviceTester || m.Screen(nav.DeviceTester).(*screens.Module).TabName() != "Keyboard" {
		t.Fatalf("Enter runs the action: %v", m.Section())
	}
	// / opens it too, except where the screen has its own search.
	m = press(t, m, "/")
	m = typeText(t, m, "zzzz")
	mustShow(t, m.View(), "Nothing matches “zzzz”. Try “drivers”, “disk” or “clean”.")
	m = press(t, m, "esc")
	if m.pal != nil || m.Section() != nav.DeviceTester {
		t.Fatal("esc closes it and stays")
	}
}

func TestPaletteSectionsAndWrapping(t *testing.T) {
	m, _ := newTestModel(t)
	m = press(t, m, "/")
	m = typeText(t, m, "quarantine")
	rows := paletteRows(m)
	if len(rows) != 2 || rows[0] != "Sections: Program Remover|Quarantine" {
		t.Fatalf("%v", rows)
	}
	mustShow(t, m.View(), "Program Remover › Quarantine", "Restore something from quarantine", "Run")
	m = press(t, m, "up") // wraps to the last
	m = press(t, m, "enter")
	if m.Section() != nav.ProgramRemover || m.Screen(nav.ProgramRemover).(*screens.Module).TabName() != "Quarantine" {
		t.Fatal("the action opens Program Remover › Quarantine")
	}
}

func TestPaletteColorModesAndWindowsActions(t *testing.T) {
	defer func(g string) { paletteGOOS = g }(paletteGOOS)
	paletteGOOS = "linux"
	m, path := newTestModel(t)
	has := func(m Model, s string) bool {
		for _, it := range m.paletteItems() {
			if it.t == s {
				return true
			}
		}
		return false
	}
	if has(m, "Match the light or dark background of the terminal") || !has(m, "Switch to light mode") {
		t.Fatal("each mode action shows only while it would change something")
	}
	m = press(t, m, "ctrl+k")
	m = typeText(t, m, "light mode")
	m = press(t, m, "enter")
	if m.Config().UI.ColorMode != config.ColorLight || config.Load(path).Config.UI.ColorMode != config.ColorLight {
		t.Fatal("switched and saved")
	}
	if has(m, "Switch to light mode") || !has(m, "Match the light or dark background of the terminal") {
		t.Fatal("the actions follow")
	}
	if has(m, "Repair Windows") || has(m, "Fix broken registry entries") {
		t.Error("Windows' actions aren't offered elsewhere")
	}
	paletteGOOS = "windows"
	if has(m, "Fix broken registry entries") {
		t.Error("the registry action shows only while its tab does")
	}
}

func TestPaletteShowsWhatModulesAreDoing(t *testing.T) {
	m, _ := newTestModel(t)
	m.data.Hangar.QRunning = true
	m.data.Hangar.Queue = []screens.HgQueueRow{{St: "done"}, {St: "run"}}
	m.data.Home.Done = []screens.HomeDone{{Section: nav.ProgramUpdater, OK: false}}
	m = press(t, m, "ctrl+k")
	mustShow(t, m.View(), "App Hangar", "50%", "Program Updater", "Needs a look")
}
