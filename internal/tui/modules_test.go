package tui

import (
	"testing"

	"github.com/deepakraj1207/atlas/internal/tui/nav"
	"github.com/deepakraj1207/atlas/internal/tui/screens"
)

// open goes to a module's tab as a user would: the module's key, then →
// until the tab is open.
func open(t *testing.T, m Model, s nav.Section, tab string) Model {
	t.Helper()
	m = press(t, m, s.Shortcut())
	if m.Section() != s {
		t.Fatalf("%s didn't open %s", s.Shortcut(), s.Title())
	}
	mod, ok := m.Screen(s).(*screens.Module)
	if !ok {
		t.Fatalf("%s isn't a module", s.Title())
	}
	for i := 0; mod.TabName() != tab; i++ {
		if i > len(mod.Tabs()) {
			t.Fatalf("%s has no tab %q (it has %v)", s.Title(), tab, mod.Tabs())
		}
		m = press(t, m, "right")
	}
	return m
}

// leafOf is a module's open tab, or the screen itself.
func leafOf(m Model, s nav.Section) screens.Screen {
	if mod, ok := m.Screen(s).(*screens.Module); ok {
		return mod.Active()
	}
	return m.Screen(s)
}

// Every module is in StellarHub's order with StellarHub's tab names, and
// shows its title and tabs.
func TestModulesMatchStellarHub(t *testing.T) {
	stellar := map[nav.Section][]string{
		nav.LiveMonitor:      {"Overview", "Processor", "Graphics", "Memory", "Disks", "Network", "Battery", "Processes", "Health"},
		nav.DriverUpdater:    {"Updates", "All drivers", "Problems", "Backup", "History"},
		nav.ProgramRemover:   {"Programs", "Batch", "Watched install", "Quarantine", "History"},
		nav.ProgramUpdater:   {"Overview", "Programs", "Windows", "Store", "Components", "Development", "Schedule"},
		nav.AppHangar:        {"Catalog", "Kits", "Queue", "History"},
		nav.StorageChecker:   {"Map", "Folders", "File types", "Largest", "Duplicates", "Compare"},
		nav.SuperOptimizer:   {"Overview", "Cleanup", "Startup", "Services", "Registry", "Repair", "Performance", "Debloat"},
		nav.PrivacySecurity:  {"Overview", "App permissions", "Protection", "Network", "Tracking", "Auto-starts"},
		nav.BenchmarkTesting: {"Overview", "Processor", "Graphics", "Memory", "Disks", "Network", "Stress test", "History"},
		nav.DeviceTester:     {"Keyboard", "Screen", "Speakers", "Microphone", "Camera", "Mouse", "Controller"},
		nav.ScheduledTasks:   {"Routines", "Calendar", "Notifications", "Log"},
	}
	m, _ := bootMore(t)
	for s, names := range stellar {
		mod, ok := m.Screen(s).(*screens.Module)
		if !ok {
			t.Errorf("%s isn't a module", s.Title())
			continue
		}
		if mod.Title() != s.Title() {
			t.Errorf("module %q is in section %q", mod.Title(), s.Title())
		}
		// Each tab is one of StellarHub's, in its order.
		next := 0
		for _, tab := range mod.Tabs() {
			i := next
			for i < len(names) && names[i] != tab {
				i++
			}
			if i == len(names) {
				t.Errorf("%s: tab %q isn't one of StellarHub's or is out of order %v", s.Title(), tab, names)
				continue
			}
			next = i + 1
		}
		m = open(t, m, s, mod.Tabs()[len(mod.Tabs())-1])
		v := m.View()
		mustShow(t, v, s.Title(), "["+mod.TabName()+"]")
	}
}

// ←/→ move between a module's tabs and wrap round; a module with one tab
// leaves the arrows to it.
func TestModuleTabsSwitchWithArrows(t *testing.T) {
	m, _ := bootMore(t)
	m = open(t, m, nav.SuperOptimizer, "Cleanup")
	mod := m.Screen(nav.SuperOptimizer).(*screens.Module)
	for _, want := range []string{"Startup", "Services", "Repair", "Performance", "Debloat", "Overview", "Cleanup"} {
		m = press(t, m, "right")
		if mod.TabName() != want {
			t.Fatalf("→ opened %q, want %q", mod.TabName(), want)
		}
	}
	m = press(t, m, "left")
	m = press(t, m, "left")
	if mod.TabName() != "Debloat" {
		t.Errorf("← opened %q", mod.TabName())
	}
	mustShow(t, m.View(), "Super Optimizer", "Cleanup", "Startup", "[Debloat]")
	if h := m.hints(); len(h) == 0 || h[0].Key != "←/→" {
		t.Errorf("hints should start with ←/→ for the tabs: %v", h)
	}
}
