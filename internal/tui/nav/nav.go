// Package nav defines the application's sections and the navigation state
// that moves between them. It is pure data so it can be unit tested without
// Bubble Tea.
package nav

// Section identifies one top-level area of the application.
type Section int

// Sections in display order. The first twelve are StellarHub's modules, in
// StellarHub's order; their shortcuts are 1 … 9, then 0, - and =. AI Tools
// (".") and Settings (",") follow.
const (
	Home Section = iota
	LiveMonitor
	DriverUpdater
	ProgramRemover
	ProgramUpdater
	AppHangar
	StorageChecker
	SuperOptimizer
	PrivacySecurity
	// BenchmarkTesting is the tenth module; its shortcut is 0.
	BenchmarkTesting
	// DeviceTester is the eleventh; its shortcut is "-", the key after 0.
	DeviceTester
	// ScheduledTasks is the twelfth; its shortcut is "=", the key after "-".
	ScheduledTasks
	// AITools is ATLAS's own; its shortcut is ".".
	AITools
	// Settings' shortcut is "," (StellarHub opens Settings with Ctrl+,).
	Settings
	sectionCount
)

// Availability tells the UI whether a section has real functionality.
type Availability int

const (
	// Available sections have working screens.
	Available Availability = iota
	// ComingSoon sections render an honest empty state describing the plan.
	ComingSoon
)

// Info is the static metadata for a section.
type Info struct {
	Title string
	// Short is used when horizontal space is tight.
	Short string
	// Summary is one plain-language sentence about what the section is for.
	Summary string
	// Plan describes what the section will do, for empty states.
	Plan []string
	// Phase is the delivery phase for ComingSoon sections (0 if available).
	Phase int
	Availability
}

// The module names and summaries are StellarHub's (GPL-3.0).
var infos = [sectionCount]Info{
	Home: {
		Title:   "Home",
		Short:   "Home",
		Summary: "Your PC at a glance: live figures, its health and what needs attention.",
	},
	LiveMonitor: {
		Title:   "Live Monitor",
		Short:   "Monitor",
		Summary: "Your PC in real time: usage, temperatures, network, battery and health.",
	},
	DriverUpdater: {
		Title:   "Driver Updater",
		Short:   "Drivers",
		Summary: "Your drivers, new versions from Windows Update and backups.",
	},
	ProgramRemover: {
		Title:   "Program Remover",
		Short:   "Remover",
		Summary: "Uninstall programs and clear everything they leave behind, with a quarantine to undo.",
	},
	ProgramUpdater: {
		Title:   "Program Updater",
		Short:   "Updater",
		Summary: "Programs, Windows, Store and components up to date, in a single queue.",
	},
	AppHangar: {
		Title:   "App Hangar",
		Short:   "Hangar",
		Summary: "Pick the apps you want and install them all at once.",
	},
	StorageChecker: {
		Title:   "Storage Checker",
		Short:   "Storage",
		Summary: "What every folder on your drives takes up, on a map you can explore.",
	},
	SuperOptimizer: {
		Title:   "Super Optimizer",
		Short:   "Optimizer",
		Summary: "Clean, repair and speed up Windows. Always with a restore point and undo.",
	},
	PrivacySecurity: {
		Title:   "Privacy & Security",
		Short:   "Privacy",
		Summary: "What can see you, what is open and how well Windows protects you.",
	},
	BenchmarkTesting: {
		Title:   "Benchmark Testing",
		Short:   "Benchmark",
		Summary: "Measure every component, stress-test it and get a score for your PC.",
	},
	DeviceTester: {
		Title:   "Device Tester",
		Short:   "Tester",
		Summary: "Test your keyboard, screen, speakers, microphone, camera, mouse and game controller.",
	},
	ScheduledTasks: {
		Title:   "Scheduled Tasks",
		Short:   "Tasks",
		Summary: "Automatic maintenance: you set the rules, ATLAS follows them.",
	},
	AITools: {
		Title:   "AI Tools",
		Short:   "AI Tools",
		Summary: "The MCP servers, plugins and skills set up in your AI apps.",
	},
	Settings: {
		Title:   "Settings",
		Short:   "Settings",
		Summary: "Theme, mode, previews and almost everything else.",
	},
}

// All returns every section in display order.
func All() []Section {
	out := make([]Section, sectionCount)
	for i := range out {
		out[i] = Section(i)
	}
	return out
}

// Count is the number of sections.
func Count() int { return int(sectionCount) }

// Info returns the section's metadata.
func (s Section) Info() Info {
	if s < 0 || s >= sectionCount {
		return Info{Title: "Unknown", Short: "?"}
	}
	return infos[s]
}

// Title is the full display name.
func (s Section) Title() string { return s.Info().Title }

// Shortcut is the single-digit key that jumps to the section.
func (s Section) Shortcut() string {
	if s < 0 || s >= sectionCount {
		return ""
	}
	switch s {
	case BenchmarkTesting:
		return "0"
	case DeviceTester:
		return "-"
	case ScheduledTasks:
		return "="
	case AITools:
		return "."
	case Settings:
		return ","
	}
	return string(rune('1' + int(s)))
}

// Valid reports whether s is a real section.
func (s Section) Valid() bool { return s >= 0 && s < sectionCount }

// State tracks the current section.
type State struct {
	current Section
}

// NewState starts at Home.
func NewState() State { return State{current: Home} }

// Current returns the active section.
func (s State) Current() Section { return s.current }

// Next moves forward, wrapping to Home after Settings.
func (s *State) Next() {
	s.current = Section((int(s.current) + 1) % int(sectionCount))
}

// Prev moves backward, wrapping to Settings before Home.
func (s *State) Prev() {
	s.current = Section((int(s.current) + int(sectionCount) - 1) % int(sectionCount))
}

// Go jumps to a section. Invalid sections are ignored and false is returned.
func (s *State) Go(to Section) bool {
	if !to.Valid() {
		return false
	}
	s.current = to
	return true
}

// GoShortcut jumps to the section bound to a key ("1".."9", "0", "-", "=",
// "." or ",").
func (s *State) GoShortcut(key string) bool {
	switch key {
	case "0":
		return s.Go(BenchmarkTesting)
	case "-":
		return s.Go(DeviceTester)
	case "=":
		return s.Go(ScheduledTasks)
	case ".":
		return s.Go(AITools)
	case ",":
		return s.Go(Settings)
	}
	if len(key) != 1 || key[0] < '1' || key[0] > '9' {
		return false
	}
	return s.Go(Section(key[0] - '1'))
}
