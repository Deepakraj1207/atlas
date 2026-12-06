package tui

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/deepakraj1207/atlas/internal/config"
	"github.com/deepakraj1207/atlas/internal/tui/nav"
	"github.com/deepakraj1207/atlas/internal/tui/screens"
	"github.com/deepakraj1207/atlas/internal/tui/theme"
)

// toSetting opens a Settings tab and moves to one of its rows.
func toSetting(t *testing.T, m Model, tab, id string) Model {
	t.Helper()
	m = open(t, m, nav.Settings, tab)
	st := m.leaf().(*screens.SettingsTab)
	for i := 0; i < 40 && st.FocusedID(m.ctx()) != id; i++ {
		m = press(t, m, "down")
	}
	if got := st.FocusedID(m.ctx()); got != id {
		t.Fatalf("Settings › %s has no row %q", tab, id)
	}
	return m
}

func TestSettingsAppearance(t *testing.T) {
	m, path := newTestModel(t)
	want := "Appearance Home General Data Shortcuts Administrator Updates About"
	if runtime.GOOS == "windows" {
		want = "Appearance Home General Tools Data Shortcuts Administrator Updates About"
	}
	if tabs := m.Screen(nav.Settings).(*screens.Module).Tabs(); strings.Join(tabs, " ") != want {
		t.Fatalf("tabs %v", tabs)
	}
	m = press(t, m, ",")
	mustShow(t, m.View(), "Appearance", "Mode", "Match the terminal", "Theme", "Deep space", "Dusk", "Eclipse",
		"In light mode they are Star chart", "Colors", "Coral and ice", "Corners", "Round")
	accent := m.theme.Accent.GetForeground()
	m = press(t, m, "enter") // Mode: Light
	if c := m.Config(); c.UI.ColorMode != config.ColorLight || m.ThemeName() != config.ThemeLight || config.Load(path).Config.UI.ColorMode != config.ColorLight {
		t.Fatalf("mode %+v", c.UI)
	}
	mustShow(t, m.View(), "Star chart", "Dawn", "Zenith", "In dark mode they are Deep space")
	m = press(t, m, "down")
	m = press(t, m, "enter") // Theme: Dawn
	m = press(t, m, "down")
	m = press(t, m, "enter") // Colors: Ice and coral
	if c := m.Config().UI; c.Palette != config.PaletteDusk || c.Accent != "#9ED6FF" || c.Accent2 != "#FF9E7A" {
		t.Fatalf("look %+v", c)
	}
	if m.theme.Accent.GetForeground() == accent {
		t.Error("the accent didn't change")
	}
	for range 5 { // Amber, Mint, Pink, Silver, then your own
		m = press(t, m, "enter")
	}
	mustShow(t, m.View(), "Custom colors", "Primary", "Secondary")
	m = press(t, m, "down")
	m = press(t, m, "enter")
	if !m.leaf().(*screens.SettingsTab).CapturesInput() {
		t.Fatal("Enter on Primary types a colour")
	}
	for range 7 {
		m = press(t, m, "backspace")
	}
	m = typeText(t, m, "#12ab34")
	m = press(t, m, "enter")
	if m.Config().UI.Accent != "#12AB34" {
		t.Fatalf("accent %q", m.Config().UI.Accent)
	}
	m = press(t, m, "enter")
	m = typeText(t, m, "nope")
	m = press(t, m, "enter")
	if m.Config().UI.Accent != "#12AB34" || !strings.Contains(m.Status().Text, "#FF7A66") {
		t.Errorf("a bad colour changes nothing: %q %q", m.Config().UI.Accent, m.Status().Text)
	}
	m = toSetting(t, m, "Appearance", "corners")
	m = press(t, m, "enter")
	if m.Config().UI.Corners != config.CornersSharp || m.theme.Corners != theme.SquareCorners {
		t.Errorf("square corners: %q", m.Config().UI.Corners)
	}
	m = press(t, m, "t")
	if m.Config().UI.ColorMode != config.ColorDark || m.ThemeName() != config.ThemeDark {
		t.Error("t switches to dark and stops following the terminal")
	}
}

func TestSettingsMatchTheTerminal(t *testing.T) {
	light := false
	m := New(Options{ConfigResult: config.Load(filepath.Join(t.TempDir(), "c.yaml")), TermDark: &light})
	if m.ThemeName() != config.ThemeLight {
		t.Error("Match the terminal follows a light terminal")
	}
	res := config.Load(filepath.Join(t.TempDir(), "c.yaml"))
	res.Config.UI.ColorMode = config.ColorDark
	if New(Options{ConfigResult: res, TermDark: &light}).ThemeName() != config.ThemeDark {
		t.Error("Dark is dark whatever the terminal")
	}
}

func TestSettingsWhereATLASOpens(t *testing.T) {
	m, path := newTestModel(t)
	m = toSetting(t, m, "Home", "start")
	m = press(t, m, "enter")
	if m.Config().UI.StartView != config.StartMonitor {
		t.Fatal(m.Config().UI.StartView)
	}
	res := config.Load(path)
	if New(Options{ConfigResult: res}).Section() != nav.LiveMonitor {
		t.Error("ATLAS opens on Live Monitor")
	}
	m = press(t, m, "enter") // Where I left off
	m = press(t, m, "6")
	res = config.Load(path)
	if res.Config.UI.LastView != "App Hangar" || New(Options{ConfigResult: res}).Section() != nav.AppHangar {
		t.Errorf("ATLAS opens where it was left: %q", res.Config.UI.LastView)
	}
}

func TestSettingsGeneral(t *testing.T) {
	m, path := newTestModel(t)
	m = toSetting(t, m, "General", "rate")
	mustShow(t, m.View(), "Analyze automatically when opening a module", "Confirm anything that cannot be undone", "Always", "Live data refresh rate", "Normal")
	m = press(t, m, "enter")
	m = press(t, m, "enter")
	if m.Config().UI.LiveRate != 500 || config.Load(path).Config.UI.LiveRate != 500 {
		t.Errorf("rate %d", m.Config().UI.LiveRate)
	}
	m = toSetting(t, m, "General", "hints")
	m = press(t, m, "enter")
	if m.Config().UI.ShowHints || config.Load(path).Config.UI.ShowHints {
		t.Error("Keyboard hints off")
	}
	m = toSetting(t, m, "General", "detail")
	m = press(t, m, "enter")
	if m.Config().UI.Mode != config.ModeAdvanced {
		t.Error("Detail: Advanced")
	}
}

func TestSettingsDataExportImportResetUndo(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	os.MkdirAll(filepath.Join(home, "Downloads"), 0o755)
	m, path := newTestModel(t)
	m = toSetting(t, m, "Appearance", "theme")
	m = press(t, m, "enter") // Dusk
	m = toSetting(t, m, "Data", "export")
	m = press(t, m, "enter")
	m = press(t, m, "enter") // a second export doesn't overwrite the first
	day := time.Now().Format("2006-01-02")
	first, second := filepath.Join(home, "Downloads", "atlas-settings-"+day+".yaml"), filepath.Join(home, "Downloads", "atlas-settings-"+day+" (2).yaml")
	for _, p := range []string{first, second} {
		if config.Load(p).Config.UI.Palette != config.PaletteDusk {
			t.Fatalf("%s wasn't exported", p)
		}
	}
	m = toSetting(t, m, "Data", "reset")
	m = press(t, m, "enter")
	mustShow(t, m.View(), "Reset settings", "Your scheduled tasks, history, kits")
	m = press(t, m, "enter")
	if m.Config().UI.Palette != config.PaletteDeep || config.Load(path).Config.UI.Palette != config.PaletteDeep {
		t.Fatal("reset")
	}
	m = toSetting(t, m, "Data", "undo")
	m = press(t, m, "enter")
	if m.Config().UI.Palette != config.PaletteDusk {
		t.Fatal("undo")
	}
	m = press(t, m, "up") // reset again, then import the exported file
	m = press(t, m, "enter")
	m = press(t, m, "enter")
	m = toSetting(t, m, "Data", "import")
	m = press(t, m, "enter")
	m = typeText(t, m, first)
	m = press(t, m, "enter")
	if m.Config().UI.Palette != config.PaletteDusk || !strings.Contains(m.Status().Text, "Settings imported") {
		t.Fatalf("import: %q", m.Status().Text)
	}
	m = press(t, m, "enter")
	m = typeText(t, m, filepath.Join(home, "nothing.yaml"))
	m = press(t, m, "enter")
	if !strings.Contains(m.Status().Text, "Nothing was imported") {
		t.Errorf("status %q", m.Status().Text)
	}
}

func TestSettingsUpdatesAndAbout(t *testing.T) {
	m, _ := newTestModel(t)
	m = toSetting(t, m, "Updates", "check")
	next, cmd := m.Update(atlasUpdateMsg{u: screens.ATLASUpdate{Latest: "9.0.0", URL: "https://github.com/deepakraj1207/atlas/releases/tag/v9.0.0", Newer: true, At: time.Now()}})
	m = drain(t, next.(Model), cmd)
	mustShow(t, m.View(), "ATLAS 9.0.0 is available", "Skip this version", "releases/tag/v9.0.0", "Check for updates automatically")
	m = toSetting(t, m, "Updates", "state")
	m = press(t, m, "enter")
	if m.Config().UI.SkipVersion != "9.0.0" {
		t.Error("skip this version")
	}
	m = open(t, m, nav.Settings, "About")
	mustShow(t, m.View(), "Created by", "A port of StellarHub", "GNU GPLv3", "github.com/deepakraj1207/atlas")
	m = open(t, m, nav.Settings, "Administrator")
	mustShow(t, m.View(), "You are in normal mode right now.", "never asks for administrator rights itself")
	m = open(t, m, nav.Settings, "Shortcuts")
	mustShow(t, m.View(), "Ctrl K", "Search for a tool or action")
	for a, b := range map[[2]string]bool{{"1.2.10", "1.2.9"}: true, {"1.2.9", "1.2.10"}: false, {"1.0.0", "1.0.0"}: false, {"2.0.0", ""}: false, {"0.3.0", "v0.2.2"}: true} {
		if newerVersion(a[0], a[1]) != b {
			t.Errorf("newerVersion(%q, %q) != %v", a[0], a[1], b)
		}
	}
}

func TestAnalyzeAutomatically(t *testing.T) {
	f := &fakeJunk{}
	m := bootJunk(t, f)
	m = toSetting(t, m, "General", "analyze")
	m = press(t, m, "enter")
	if !m.Config().UI.AutoAnalyze {
		t.Fatal("on")
	}
	m = open(t, m, nav.SuperOptimizer, "Cleanup")
	if f.scans != 1 {
		t.Errorf("with it on, Cleanup measures as it opens: %d", f.scans)
	}
}
