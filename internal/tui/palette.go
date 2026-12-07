package tui

import (
	"fmt"
	"runtime"
	"strings"
	"unicode"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"golang.org/x/text/unicode/norm"

	"github.com/deepakraj1207/atlas/internal/config"
	"github.com/deepakraj1207/atlas/internal/tui/components"
	"github.com/deepakraj1207/atlas/internal/tui/nav"
	"github.com/deepakraj1207/atlas/internal/tui/screens"
)

// The command palette is StellarHub's (ui/js/shell.js, GPL-3.0): Ctrl+K or
// / opens it, typing filters modules, their sections and actions word by
// word, and Enter opens or runs the highlighted one.

// palette is the open palette's state.
type palette struct {
	in  textinput.Model
	idx int
	off int
}

// palItem is one row.
type palItem struct {
	t     string
	path  string // the module, for a section
	group string // Modules, Sections or Actions
	sec   nav.Section
	tab   string
	run   func(Model) (tea.Model, tea.Cmd)
}

// palMax is how many rows the palette lists, as StellarHub's.
const palMax = 40

// palAction is one of the actions StellarHub offers in the palette.
type palAction struct {
	t    string
	sec  nav.Section
	tab  string
	win  bool // only on Windows (its words or its job are Windows')
	when func(Model) bool
	run  func(Model) (tea.Model, tea.Cmd)
}

// profileNot: profiles exist and name isn't on.
func profileNot(name string) func(Model) bool {
	return func(m Model) bool { return m.more.prof != nil && m.activeProfile() != name }
}

func chooseProfile(name string) func(Model) (tea.Model, tea.Cmd) {
	return func(m Model) (tea.Model, tea.Cmd) { return m.Update(screens.ProfileChooseMsg{Name: name}) }
}

// palActions are StellarHub's built-in actions and then each module's, in
// the dock's order. An action whose tab ATLAS doesn't show is left out.
func palActions() []palAction {
	mode := func(c config.ColorMode) func(Model) (tea.Model, tea.Cmd) {
		return func(m Model) (tea.Model, tea.Cmd) { return m.setColorMode(c) }
	}
	not := func(c config.ColorMode) func(Model) bool {
		return func(m Model) bool { return m.cfg.UI.ColorMode != c }
	}
	win := paletteGOOS == "windows"
	pick := func(w, other string) string {
		if win {
			return w
		}
		return other
	}
	return []palAction{
		{t: "Check for new drivers", sec: nav.DriverUpdater, tab: "Updates", win: true},
		{t: "Back up your drivers", sec: nav.DriverUpdater, tab: "Backup", win: true},
		{t: "Uninstall a program", sec: nav.ProgramRemover, tab: "Programs"},
		{t: "Restore something from quarantine", sec: nav.ProgramRemover, tab: "Quarantine"},
		{t: "Update all programs", sec: nav.ProgramUpdater, tab: pick("Overview", "Programs")},
		{t: "Check for Windows updates", sec: nav.ProgramUpdater, tab: "Windows", win: true},
		{t: pick("What is taking up drive C:", "What is taking up the drive"), sec: nav.StorageChecker, tab: "Map"},
		{t: "Find duplicate files", sec: nav.StorageChecker, tab: "Duplicates"},
		{t: "Clean temporary files", sec: nav.SuperOptimizer, tab: "Cleanup"},
		{t: pick("Speed up Windows startup", "Speed up startup"), sec: nav.SuperOptimizer, tab: "Startup"},
		{t: "Repair Windows", sec: nav.SuperOptimizer, tab: "Repair", win: true},
		{t: "Check the GPU temperature", sec: nav.LiveMonitor, tab: "Graphics"},
		{t: "See which programs use the most memory", sec: nav.LiveMonitor, tab: "Processes"},
		{t: "Battery health", sec: nav.LiveMonitor, tab: "Battery"},
		{t: "Test the keyboard", sec: nav.DeviceTester, tab: "Keyboard"},
		{t: "Look for dead pixels", sec: nav.DeviceTester, tab: "Screen"},
		{t: "Create an automatic routine", sec: nav.ScheduledTasks, tab: "Routines"},
		{t: "Turn on administrator mode", sec: nav.Settings, tab: "Administrator", win: true},
		{t: "Change the theme and colors", sec: nav.Settings, tab: "Appearance"},
		{t: "Change the Home view", sec: nav.Settings, tab: "Home"},
		{t: "Check for ATLAS updates", sec: nav.Settings, tab: "Updates"},
		{t: "Switch to light mode", when: not(config.ColorLight), run: mode(config.ColorLight)},
		{t: "Switch to dark mode", when: not(config.ColorDark), run: mode(config.ColorDark)},
		{t: "Match the light or dark background of the terminal", when: not(config.ColorSystem), run: mode(config.ColorSystem)},
		// Backups and restore (backups.js)
		{t: "Create a restore point", sec: nav.Settings, tab: "Backups", win: true},
		{t: "See ATLAS backups", sec: nav.Settings, tab: "Backups"},
		// Weekly report (weekly.js)
		{t: "Open the last weekly report", when: func(m Model) bool { return m.data.Weekly.Latest != nil }, run: func(m Model) (tea.Model, tea.Cmd) { return m.Update(screens.OpenWeeklyMsg{}) }},
		// Profiles (profiles.js)
		{t: "Switch to the Gaming profile", when: profileNot(config.ProfileGaming), run: chooseProfile(config.ProfileGaming)},
		{t: "Switch to the Quiet profile", when: profileNot(config.ProfileQuiet), run: chooseProfile(config.ProfileQuiet)},
		{t: "Back to the Normal profile", when: profileNot(config.ProfileNormal), run: chooseProfile(config.ProfileNormal)},

		// Live Monitor
		{t: "See which processes use the most CPU", sec: nav.LiveMonitor, tab: "Processes"},
		{t: "End a process", sec: nav.LiveMonitor, tab: "Processes"},
		{t: "Show my IP address", sec: nav.LiveMonitor, tab: "Network"},
		{t: "Disk health (SMART)", sec: nav.LiveMonitor, tab: "Disks", win: true},
		{t: pick("See Windows warnings and errors", "See the system's warnings and errors"), sec: nav.LiveMonitor, tab: "Health"},
		// Driver Updater
		{t: "Look for new drivers on Windows Update", sec: nav.DriverUpdater, tab: "Updates", win: true},
		{t: "Show drivers older than 5 years", sec: nav.DriverUpdater, tab: "All drivers", win: true},
		{t: "Remove devices I no longer connect", sec: nav.DriverUpdater, tab: "Problems", win: true},
		{t: "Back up the drivers", sec: nav.DriverUpdater, tab: "Backup", win: true},
		{t: "History of installed drivers", sec: nav.DriverUpdater, tab: "History", win: true},
		// Program Remover
		{t: "Batch uninstall", sec: nav.ProgramRemover, tab: "Batch"},
		{t: "Watch a program install", sec: nav.ProgramRemover, tab: "Watched install"},
		{t: "See the largest programs", sec: nav.ProgramRemover, tab: "Programs"},
		// Program Updater
		{t: "See the update queue", sec: nav.ProgramUpdater, tab: "Overview"},
		{t: "Update Python packages", sec: nav.ProgramUpdater, tab: "Development"},
		{t: "Pause Windows updates", sec: nav.ProgramUpdater, tab: "Windows", win: true},
		{t: "Schedule automatic updates", sec: nav.ProgramUpdater, tab: "Schedule"},
		{t: "See apps winget can't update", sec: nav.ProgramUpdater, tab: "Programs", win: true},
		// App Hangar
		{t: "Install several apps at once", sec: nav.AppHangar, tab: "Catalog"},
		{t: "Set up a new PC with a kit", sec: nav.AppHangar, tab: "Kits"},
		{t: "See what App Hangar installed", sec: nav.AppHangar, tab: "History"},
		// Storage Checker
		{t: "View the largest files on the drive", sec: nav.StorageChecker, tab: "Largest"},
		{t: "What has grown on the drive since the last scan", sec: nav.StorageChecker, tab: "Compare"},
		{t: "View the drive by file type", sec: nav.StorageChecker, tab: "File types"},
		{t: "Explore the drive's folders", sec: nav.StorageChecker, tab: "Folders"},
		// Super Optimizer
		{t: "Optimize everything", sec: nav.SuperOptimizer, tab: "Overview"},
		{t: "Empty the Recycle Bin and temporary files", sec: nav.SuperOptimizer, tab: "Cleanup", win: true},
		{t: "Turn off services I don't use", sec: nav.SuperOptimizer, tab: "Services"},
		{t: "Fix broken registry entries", sec: nav.SuperOptimizer, tab: "Registry", win: true},
		{t: "Check Windows files (SFC)", sec: nav.SuperOptimizer, tab: "Repair", win: true},
		{t: "Reset the network and DNS", sec: nav.SuperOptimizer, tab: "Repair", win: true},
		{t: "Change the power plan", sec: nav.SuperOptimizer, tab: "Performance", win: true},
		{t: "Remove preinstalled apps and ads", sec: nav.SuperOptimizer, tab: "Debloat", win: true},
		// Privacy & Security
		{t: "Check my privacy and security", sec: nav.PrivacySecurity, tab: "Overview"},
		{t: "Which apps used my camera or microphone", sec: nav.PrivacySecurity, tab: "App permissions", win: true},
		{t: "Turn off Windows tracking and ads", sec: nav.PrivacySecurity, tab: "Tracking", win: true},
		{t: "Open ports and network connections", sec: nav.PrivacySecurity, tab: "Network"},
		{t: "What starts by itself", sec: nav.PrivacySecurity, tab: "Auto-starts"},
		// Benchmark Testing
		{t: "Run the full benchmark", sec: nav.BenchmarkTesting, tab: "Overview"},
		{t: "Measure the processor speed", sec: nav.BenchmarkTesting, tab: "Processor"},
		{t: "Measure the graphics card", sec: nav.BenchmarkTesting, tab: "Graphics"},
		{t: "Measure the disk speed", sec: nav.BenchmarkTesting, tab: "Disks"},
		{t: "Measure the internet speed", sec: nav.BenchmarkTesting, tab: "Network"},
		{t: "Stress test the PC", sec: nav.BenchmarkTesting, tab: "Stress test"},
		{t: "Benchmark history", sec: nav.BenchmarkTesting, tab: "History"},
		// Device Tester
		{t: "Test the left and right speakers", sec: nav.DeviceTester, tab: "Speakers"},
		{t: "Test the microphone", sec: nav.DeviceTester, tab: "Microphone"},
		{t: "Test the camera", sec: nav.DeviceTester, tab: "Camera"},
		{t: "Test the mouse buttons", sec: nav.DeviceTester, tab: "Mouse"},
		{t: "Test the game controller", sec: nav.DeviceTester, tab: "Controller"},
		{t: "Measure the screen refresh rate", sec: nav.DeviceTester, tab: "Screen"},
		// Scheduled Tasks
		{t: "See when routines run", sec: nav.ScheduledTasks, tab: "Calendar"},
		{t: "Change how scheduled tasks notify me", sec: nav.ScheduledTasks, tab: "Notifications"},
		{t: "See what scheduled tasks did", sec: nav.ScheduledTasks, tab: "Log"},
	}
}

// paletteGOOS is the system the palette's actions are for (tests set it).
var paletteGOOS = runtime.GOOS

// paletteItems are the modules, their sections and the actions, in
// StellarHub's order.
func (m Model) paletteItems() []palItem {
	var out []palItem
	tabs := map[nav.Section][]string{}
	for _, s := range nav.All() {
		out = append(out, palItem{t: s.Title(), group: "Modules", sec: s})
		if mod, ok := m.screens[s].(*screens.Module); ok {
			tabs[s] = mod.Tabs()
		}
	}
	for _, s := range nav.All() {
		for _, tab := range tabs[s] {
			out = append(out, palItem{t: tab, path: s.Title(), group: "Sections", sec: s, tab: tab})
		}
	}
	has := func(s nav.Section, tab string) bool {
		for _, x := range tabs[s] {
			if x == tab {
				return true
			}
		}
		return false
	}
	for _, a := range palActions() {
		if a.win && paletteGOOS != "windows" {
			continue
		}
		if a.when != nil && !a.when(m) {
			continue
		}
		if a.run == nil && !has(a.sec, a.tab) {
			continue
		}
		out = append(out, palItem{t: a.t, group: "Actions", sec: a.sec, tab: a.tab, run: a.run})
	}
	return out
}

// palNorm lower-cases and drops accents, as StellarHub's norm.
func palNorm(s string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(s) {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

// paletteList is what the palette shows for its query: with no query the
// modules and actions; otherwise every item holding each word.
func (m Model) paletteList() []palItem {
	q := palNorm(strings.TrimSpace(m.pal.in.Value()))
	var out []palItem
	for _, it := range m.paletteItems() {
		if q == "" {
			if it.group != "Sections" {
				out = append(out, it)
			}
			continue
		}
		hay := palNorm(it.t + " " + it.path)
		all := true
		for _, w := range strings.Fields(q) {
			if !strings.Contains(hay, w) {
				all = false
				break
			}
		}
		if all {
			out = append(out, it)
		}
	}
	if len(out) > palMax {
		out = out[:palMax]
	}
	return out
}

// openPalette shows the palette with an empty search.
func (m Model) openPalette() (tea.Model, tea.Cmd) {
	in := textinput.New()
	in.Placeholder = "Search modules, sections and actions"
	in.Prompt = "› "
	in.CharLimit = 80
	in.Focus()
	m.pal = &palette{in: in}
	m.helpOpen = false
	return m, textinput.Blink
}

// paletteKey handles a key while the palette is open.
func (m Model) paletteKey(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	p := *m.pal
	m.pal = &p
	list := m.paletteList()
	switch key.String() {
	case "esc", "ctrl+k":
		m.pal = nil
		return m, nil
	case "up", "ctrl+p", "shift+tab":
		if len(list) > 0 {
			p.idx = (p.idx - 1 + len(list)) % len(list)
		}
		return m, nil
	case "down", "ctrl+n", "tab":
		if len(list) > 0 {
			p.idx = (p.idx + 1) % len(list)
		}
		return m, nil
	case "enter":
		if len(list) == 0 {
			return m, nil
		}
		it := list[min(p.idx, len(list)-1)]
		m.pal = nil
		m.log.Debug("palette", "item", it.t)
		if it.run != nil {
			return it.run(m)
		}
		return m.Update(screens.NavigateMsg{Section: it.sec, Tab: it.tab})
	}
	before := p.in.Value()
	var cmd tea.Cmd
	p.in, cmd = p.in.Update(key)
	if p.in.Value() != before {
		p.idx, p.off = 0, 0
	}
	return m, cmd
}

// setColorMode is the palette's three mode actions, saved as Settings'
// Mode row saves them.
func (m Model) setColorMode(c config.ColorMode) (tea.Model, tea.Cmd) {
	what := map[config.ColorMode]string{config.ColorSystem: "match the terminal", config.ColorLight: "light", config.ColorDark: "dark"}[c]
	return m.Update(screens.SetUIMsg{What: "Mode: " + what, Apply: func(cfg *config.Config) { cfg.UI.ColorMode = c }})
}

// paletteActivity is a module row's note: what it is doing, or that it
// finished while you were elsewhere, as on StellarHub's dock.
func (m Model) paletteActivity(s nav.Section) string {
	for _, a := range screens.HomeRunning(m.data) {
		if a.Section != s {
			continue
		}
		if a.Pct >= 0 {
			return fmt.Sprintf("%.0f%%", a.Pct*100)
		}
		return a.Text
	}
	for _, d := range m.data.Home.Done {
		if d.Section == s {
			if d.OK {
				return "Finished"
			}
			return "Needs a look"
		}
	}
	return ""
}

// paletteView draws the palette in the content area.
func (m Model) paletteView(w, h int) string {
	t := m.theme
	p := m.pal
	list := m.paletteList()
	p.in.Width = max(w-4, 10)
	head := []string{t.Heading.Render("Search"), p.in.View(), t.Subtle.Render(strings.Repeat("─", max(w, 1)))}
	if len(list) == 0 {
		q := strings.TrimSpace(p.in.Value())
		msg := fmt.Sprintf("Nothing matches “%s”. Try “drivers”, “disk” or “clean”.", q)
		return strings.Join(append(head, "", t.Muted.Render(components.Wrap(msg, w))), "\n")
	}
	idx := min(p.idx, len(list)-1)
	var rows []string
	at := 0 // the line of the highlighted row
	group := ""
	for i, it := range list {
		if it.group != group {
			group = it.group
			if len(rows) > 0 {
				rows = append(rows, "")
			}
			rows = append(rows, t.Subtle.Render(strings.ToUpper(group)))
		}
		label := it.t
		if it.path != "" {
			label = t.Muted.Render(it.path+" › ") + it.t
		}
		note := "Open"
		if it.group == "Actions" {
			note = "Run"
		}
		noteStyle := t.Subtle
		if it.group == "Modules" {
			if a := m.paletteActivity(it.sec); a != "" {
				note = a
				noteStyle = t.Accent
				if a == "Needs a look" {
					noteStyle = t.Warning
				}
			}
		}
		mark := "  "
		if i == idx {
			mark = t.Accent.Render("› ")
			at = len(rows)
			label = t.Accent.Render(it.t)
			if it.path != "" {
				label = t.Muted.Render(it.path+" › ") + t.Accent.Render(it.t)
			}
		}
		left := mark + label
		right := noteStyle.Render(note)
		gap := w - lipgloss.Width(left) - lipgloss.Width(right)
		if gap < 1 {
			left = components.Truncate(left, max(w-lipgloss.Width(right)-1, 4))
			gap = max(w-lipgloss.Width(left)-lipgloss.Width(right), 1)
		}
		rows = append(rows, left+strings.Repeat(" ", gap)+right)
	}
	room := max(h-len(head), 1)
	off := p.off
	if at < off {
		off = at
	}
	if at >= off+room {
		off = at - room + 1
	}
	off = min(off, max(len(rows)-room, 0))
	m.pal.off = off
	end := min(off+room, len(rows))
	return strings.Join(append(head, rows[off:end]...), "\n")
}
