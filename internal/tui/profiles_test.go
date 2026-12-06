package tui

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/deepakraj1207/atlas/internal/config"
	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/components"
	"github.com/deepakraj1207/atlas/internal/tui/nav"
	"github.com/deepakraj1207/atlas/internal/tui/screens"
)

// fakeProfiles is the profile engine without Windows.
type fakeProfiles struct {
	mu       sync.Mutex
	st       core.ProfileState
	closes   map[string][]string
	refuse   []string
	applied  []string
	restored int
	ticks    int
	cands    []core.ProfileCandidate
}

func (f *fakeProfiles) State() core.ProfileState {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.st
}

func (f *fakeProfiles) Closes(name string) []string { return f.closes[name] }

func (f *fakeProfiles) Apply(_ context.Context, name string, progress func(string)) core.ProfileResult {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.applied = append(f.applied, name)
	if f.st.Active != config.ProfileNormal && f.st.Active != "" {
		progress("restore")
	}
	r := core.ProfileResult{OK: true, Active: name}
	if name != config.ProfileNormal {
		progress("power")
		r.Steps = []core.ProfileStep{{K: "power", St: "ok"}}
		if n := len(f.closes[name]); n > 0 {
			progress("apps")
			r.Closed = n - len(f.refuse)
			r.Refused = f.refuse
		}
	}
	progress("done")
	f.st.Active = name
	f.st.Calm = name == config.ProfileGaming
	f.st.Lite = name == config.ProfileQuiet
	return r
}

func (f *fakeProfiles) Restore(context.Context, bool) core.ProfileResult {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.restored++
	f.st.Active, f.st.Calm, f.st.Lite = config.ProfileNormal, false, false
	return core.ProfileResult{OK: true, Active: config.ProfileNormal}
}

func (f *fakeProfiles) Tick() { f.mu.Lock(); f.ticks++; f.mu.Unlock() }

func (f *fakeProfiles) Candidates(context.Context) []core.ProfileCandidate { return f.cands }

func (f *fakeProfiles) Denied(exe string) bool { return strings.EqualFold(exe, "explorer.exe") }

func bootProfiles(t *testing.T, f *fakeProfiles) (Model, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	m := New(Options{ConfigResult: config.Load(path), Version: "test", Profiles: f})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	return drain(t, next.(Model), m.Init()), path
}

func newFakeProfiles() *fakeProfiles {
	return &fakeProfiles{
		st:     core.ProfileState{Active: config.ProfileNormal, Src: "ac"},
		closes: map[string][]string{config.ProfileGaming: {"Discord", "Spotify"}},
	}
}

func TestProfileChooserPreviewsAndSwitches(t *testing.T) {
	f := newFakeProfiles()
	m, _ := bootProfiles(t, f)
	mustShow(t, m.View(), "Normal")
	m = press(t, m, "ctrl+p")
	mustShow(t, m.View(), "Profile", "Normal", "✓ On", "Everything as you set it.", "Gaming", "Best performance, fewer interruptions.",
		"Quiet", "Saves battery and keeps the fans down.", "Change what profiles do")
	if strings.Contains(m.View(), "On battery") {
		t.Error("the battery note shows on mains power")
	}

	m = press(t, m, "down")  // Gaming
	m = press(t, m, "enter") // the preview
	if !m.PreviewOpen() || len(f.applied) != 0 {
		t.Fatalf("no preview before the switch (applied %v)", f.applied)
	}
	mustShow(t, m.View(), "Switch to the Gaming profile", "Best performance", "Windows notifications: off", "Game Mode: on",
		"2 apps will close: Discord, Spotify", "They open again when you go back to", "It stays on while ATLAS is open")
	m = press(t, m, "esc")
	if len(f.applied) != 0 || m.activeProfile() != config.ProfileNormal {
		t.Fatal("Esc switched")
	}

	m = press(t, m, "ctrl+p")
	m = press(t, m, "down")
	m = press(t, m, "enter")
	m = press(t, m, "enter")
	if strings.Join(f.applied, ",") != "gaming" {
		t.Fatalf("applied %v", f.applied)
	}
	if s := m.Status(); s.Text != "Gaming profile on · 2 apps closed · Ctrl+P to go back" || s.Kind != components.StatusSuccess {
		t.Fatalf("status %+v", s)
	}
	if m.activeProfile() != config.ProfileGaming || !m.noAnimations() {
		t.Fatal("the header and the calm state didn't follow")
	}
	mustShow(t, m.View(), "Gaming")

	// The palette offers the way back; Normal is previewed too.
	m = press(t, m, "ctrl+k")
	m = typeText(t, m, "normal profile")
	mustShow(t, m.View(), "Back to the Normal profile")
	if strings.Contains(m.View(), "Switch to the Gaming profile") {
		t.Error("the palette offers the profile that is on")
	}
	m = press(t, m, "enter")
	mustShow(t, m.View(), "Back to the Normal profile", "you changed them meanwhile", "Switch to Gaming again with Ctrl+P")
	m = press(t, m, "enter")
	if m.activeProfile() != config.ProfileNormal || m.Status().Text != "Back to normal. Everything is as it was." {
		t.Fatalf("status %q", m.Status().Text)
	}
}

func TestProfileRefusedAppsAreAWarning(t *testing.T) {
	f := newFakeProfiles()
	f.refuse = []string{"Discord"}
	m, _ := bootProfiles(t, f)
	m = drain(t, m, func() tea.Msg { return screens.ProfileChooseMsg{Name: config.ProfileGaming} })
	m = press(t, m, "enter")
	if s := m.Status(); !strings.Contains(s.Text, "Discord didn’t close: it may have unsaved work.") || s.Kind != components.StatusWarning {
		t.Fatalf("status %+v", s)
	}
}

func TestProfileQuietIsLighterAndQuitGoesBackToNormal(t *testing.T) {
	f := newFakeProfiles()
	f.st.Src = "dc"
	m, _ := bootProfiles(t, f)
	m = press(t, m, "ctrl+p")
	mustShow(t, m.View(), "On battery, best performance drains it faster.")
	m = press(t, m, "3") // Quiet
	mustShow(t, m.View(), "Switch to the Quiet profile", "Best power efficiency", "Live figures every 2 seconds")
	m = press(t, m, "enter")
	if m.activeProfile() != config.ProfileQuiet || !m.noAnimations() {
		t.Fatal("Quiet isn't on")
	}
	m = press(t, m, "ctrl+p")
	m = press(t, m, "enter") // Quiet again: already on
	if len(f.applied) != 1 {
		t.Fatalf("applied %v", f.applied)
	}
	m.quit()
	if f.restored != 1 {
		t.Fatal("quitting didn't go back to Normal")
	}
}

func TestProfileLeftoverAndTick(t *testing.T) {
	f := newFakeProfiles()
	f.st.Leftover = true
	m, _ := bootProfiles(t, f)
	if m.Status().Text != "ATLAS returned to the Normal profile when it last closed." {
		t.Fatalf("status %q", m.Status().Text)
	}
	m = drain(t, m, func() tea.Msg { return pfTickMsg{} })
	if f.ticks != 1 {
		t.Fatal("the tick didn't reach the engine")
	}
	m.quit()
	if f.restored != 0 {
		t.Fatal("quitting on Normal restored")
	}
}

func TestSettingsProfiles(t *testing.T) {
	f := newFakeProfiles()
	f.cands = []core.ProfileCandidate{{Exe: "Discord.exe", Name: "Discord", Mem: 400 << 20, Running: true}, {Exe: "Spotify.exe", Name: "Spotify", Mem: 280 << 20, Running: true}}
	m, path := bootProfiles(t, f)
	if tabs := strings.Join(m.Screen(nav.Settings).(*screens.Module).Tabs(), " "); !strings.HasPrefix(tabs, "Appearance Home Profiles General") {
		t.Fatalf("tabs %s", tabs)
	}
	m = toSetting(t, m, "Profiles", "gaming.mute")
	mustShow(t, m.View(), "Gaming", "Best performance, fewer interruptions.", "Power mode", "Turn off Windows notifications", "Game Mode",
		"Calm ATLAS", "Close these apps", "Quiet", "Lighter effects")
	m = press(t, m, "enter")
	if config.Load(path).Config.Profiles.Gaming.Mute {
		t.Fatal("the notifications toggle wasn't saved")
	}

	m = toSetting(t, m, "Profiles", "gaming.add")
	m = press(t, m, "enter")
	mustShow(t, m.View(), "Add an app", "Running apps you can add · Gaming", "Discord", "Discord.exe · 419.4 MB", "Spotify")
	m = press(t, m, "space")
	if apps := config.Load(path).Config.Profiles.Gaming.Apps; len(apps) != 1 || apps[0].Exe != "Discord.exe" {
		t.Fatalf("apps %+v", apps)
	}
	m = press(t, m, "a")
	m = typeText(t, m, "explorer")
	m = press(t, m, "enter")
	if m.Status().Text != "ATLAS never closes that app." {
		t.Fatalf("status %q", m.Status().Text)
	}
	m = press(t, m, "a")
	m = typeText(t, m, `C:\Games\Steam.exe`)
	m = press(t, m, "enter")
	if apps := config.Load(path).Config.Profiles.Gaming.Apps; len(apps) != 2 || apps[1].Exe != "Steam.exe" || apps[1].Name != "Steam" {
		t.Fatalf("apps %+v", apps)
	}
	m = press(t, m, "esc")
	mustShow(t, m.View(), "Discord", "Steam", "Remove", "Open them again afterwards")
}

func TestNoProfilesWithoutTheEngine(t *testing.T) {
	m, _ := newTestModel(t)
	m = press(t, m, "ctrl+p")
	if m.more.pf.open || !strings.Contains(m.Status().Text, "nothing for them to change") {
		t.Fatalf("status %q", m.Status().Text)
	}
	for _, tab := range m.Screen(nav.Settings).(*screens.Module).Tabs() {
		if tab == "Profiles" {
			t.Fatal("Settings › Profiles shows without profiles")
		}
	}
}
