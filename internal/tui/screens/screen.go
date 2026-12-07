// Package screens contains one screen per navigation section. Screens are
// small Bubble Tea sub-models that receive a Context from the root model and
// talk back through the messages in msgs.go.
package screens

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/deepakraj1207/atlas/internal/config"
	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/platform"
	"github.com/deepakraj1207/atlas/internal/tui/components"
	"github.com/deepakraj1207/atlas/internal/tui/layout"
	"github.com/deepakraj1207/atlas/internal/tui/theme"
)

// Context is everything a screen needs from the root model to render.
type Context struct {
	Theme  theme.Theme
	Layout layout.Layout
	Config config.Config
	Now    time.Time

	// Paths and diagnostics, shown in Advanced mode.
	ConfigPath   string
	ConfigResult config.Result
	LogPath      string
	// LogError is non-empty when the log file could not be opened.
	LogError string
	DBPath   string
	Version  string
	Platform string

	// Sources are the scanners available on this platform, in priority order.
	Sources []core.SourceInfo
	// Managers are the package managers ATLAS can check for updates.
	Managers []core.SourceInfo
	// Elevated is true when ATLAS runs as administrator or root.
	Elevated bool
	// AnalysisSources are the extra data sources Smart Analysis reads.
	AnalysisSources []core.SourceInfo
	// Tidiers are the places "look for things to tidy" examines.
	Tidiers []core.SourceInfo
	// AI describes the optional AI explanations.
	AI   AIStatus
	Data DataView
	// System is what is known about the computer; nil until it has been
	// read.
	System *platform.SystemInfo
	// ProfileDenied is true for an app a profile never closes.
	ProfileDenied func(exe string) bool
	// NavFocused is true while the arrow keys move through the sections,
	// so a screen's own list isn't the one with focus.
	NavFocused bool
	// Module is set while a module draws this screen as one of its tabs:
	// the heading shows the module's title and tabs (see pageHead).
	Module *ModuleHead
}

// DataView is the root model's read-only snapshot of saved data.
type DataView struct {
	// Profile is Normal, Gaming or Quiet (Windows).
	Profile ProfileView
	Weekly  WeeklyView
	// Backups is Settings › Backups and restore.
	Backups BackupsView
	// Available is false when the database could not be opened.
	Available bool
	StoreErr  string

	Loaded  bool
	LoadErr string
	// Summary is nil until a scan has been saved.
	Summary  *core.ScanSummary
	Items    []core.SoftwareItem
	Activity []core.Activity

	// Scan is non-nil while a scan is running.
	Scan *ScanProgress

	// UpdatesAvailable is false when update checking is unavailable.
	UpdatesAvailable bool
	// UpdateSummary is nil until an update check has been saved.
	UpdateSummary *core.UpdateCheckSummary
	// Updates are the pending updates from the latest check.
	Updates []core.Update
	// Check is non-nil while an update check is running.
	Check *ScanProgress
	// UpdatesSinceScan is true when updates were installed after the latest scan.
	UpdatesSinceScan bool
	// FailedCheck is this session's most recent update check if it could
	// not produce results (failed or nothing to check). It isn't saved, so
	// it is kept here to explain what went wrong.
	FailedCheck *core.UpdateCheck

	// AnalysisAvailable is false when analysis is unavailable.
	AnalysisAvailable bool
	// Analysis is nil until an analysis has been saved.
	Analysis *core.AnalysisResult
	// Analyze is non-nil while an analysis is running.
	Analyze *ScanProgress

	// CleanupAvailable is false when cleanup is unavailable.
	CleanupAvailable bool
	// Tidy is this session's latest search for things to tidy (nil if none).
	Tidy *core.TidyReport
	// Tidying is non-nil while that search runs.
	Tidying *ScanProgress
	// RemovedSinceAnalysis is true when software was removed after the
	// latest analysis.
	RemovedSinceAnalysis bool

	// DiscoverAvailable is false when Discover Apps is unavailable.
	DiscoverAvailable bool
	// Discovery is the catalogue assessed for this computer (nil until loaded).
	Discovery *core.Discovery
	// InstalledNow lists catalogue IDs installed this session, before a rescan.
	InstalledNow map[string]bool

	// ExtensionsAvailable is false when AI Tools can't read anything.
	ExtensionsAvailable bool
	// Extensions is the latest read of MCP servers, plugins and skills.
	Extensions *core.ExtensionReport
	// ExtensionsErr explains a failed read.
	ExtensionsErr string

	// MonitorAvailable is false when live readings are unavailable.
	MonitorAvailable bool
	// Live is the latest reading (nil before the first).
	Live *core.SystemSnapshot
	// CPUHistory is the processor load of recent readings, oldest first.
	CPUHistory []float64
	// Hist are the other live readings' recent values, oldest first, for
	// the Live Monitor's charts; Peak the hottest readings this session.
	Hist LiveHistory
	Peak LivePeaks
	// Hardware and Health are read once, when a Live Monitor tab needs
	// them.
	DetailsAvailable bool
	Hardware         *core.Hardware
	HardwareErr      string
	HealthReport     *core.HealthReport
	HealthErr        string

	// StorageAvailable is false when the storage explorer is unavailable.
	StorageAvailable bool
	// StoragePlaces are the drives and folders offered for a scan.
	StoragePlaces []core.StoragePlace
	// StorageScan is this session's latest storage scan (nil if none).
	StorageScan *core.StorageScan
	// StorageRun is non-nil while a storage scan runs.
	StorageRun *StorageRun
	// StorageErr explains a scan that couldn't start.
	StorageErr string
	// StorageLasts are the last scans of the places, by path, read when
	// the places are.
	StorageLasts map[string]*core.StorageLast
	// StorageCompare is the Compare tab's reading, for StorageCompareOf.
	StorageCompare    *core.StorageCompare
	StorageCompareOf  *core.StorageScan
	StorageCompareErr string
	// StorageDups is the last duplicate search (for the scan it was run
	// on), StorageDupRun the running one.
	StorageDups   *core.StorageDups
	StorageDupRun *StorageDupRun
	StorageDupErr string
	// StorageGone are the files sent to the bin since the scan, by path.
	StorageGone map[string]bool
	// StorageUndo is what u puts back from the bin.
	StorageUndo []core.StorageFile

	// StartupAvailable is false when startup programs can't be read.
	StartupAvailable bool
	// Startup is the latest read of startup programs (nil until read).
	Startup *core.StartupReport
	// StartupErr explains a failed read.
	StartupErr string

	// SecurityAvailable is false when the Security section can't run.
	SecurityAvailable bool
	// Security is the latest check (nil until read).
	Security    *core.SecurityReport
	SecurityErr string
	// Debloat is the latest list of preinstalled apps (nil until read).
	Debloat    *core.DebloatReport
	DebloatErr string
	// Autostarts is the latest auto-starts audit (nil until read).
	Autostarts    *core.AutostartReport
	AutostartsErr string
	// CheckingAutostarts is true while an audit runs.
	CheckingAutostarts bool

	// DriversAvailable is false when drivers can't be read.
	OptimizerAvailable bool
	Services           *core.ServicesReport
	ServicesErr        string
	Perf               *core.PerfState
	PerfErr            string
	Repairs            []core.RepairTool

	// Cleanup (Super Optimizer): the junk categories as last measured,
	// the measuring step while it runs, and a cleanup's progress or result.
	JunkAvailable bool

	// Overview (Super Optimizer): OptAsked once an analysis was asked for
	// in this session; OptAnalyzing while it runs; OptRun is "Optimize
	// everything". RestorePoints is true where the system has them.
	OptAsked, OptAnalyzing bool
	// OptPending are the areas still being read ("clean", "startup"…).
	OptPending    map[string]bool
	OptRun        *OptRun
	RestorePoints bool

	// The opt-in registry cleaner (Windows only). RegistryGen counts
	// finished scans; RegistryScanning and RegistryBusy are the step being
	// read or changed; RegistryBackup is the last fix's backup, this
	// session.
	RegistryAvailable bool
	RegistryOn        bool
	RegistryAdmin     bool
	Registry          []core.RegGroup
	RegistryScanned   bool
	RegistryGen       int
	RegistryErr       string
	RegistryScanning  string
	RegistryBusy      string
	RegistryBackup    string
	RegistryFolder    string
	Junk              *core.JunkScan
	JunkErr           string
	// JunkWaiting and SecurityWaiting: Settings › General › Analyze
	// automatically is off, so Cleanup and Privacy & Security wait for s.
	JunkWaiting     bool
	SecurityWaiting bool
	JunkScanning    string
	JunkOptions     core.JunkOptions
	Cleaning        *core.CleanProgress
	Cleaned         *core.CleanResult

	DriversAvailable bool
	Drivers          *core.DriverReport
	DriversErr       string
	// Driver Updater (StellarHub's): what this system can do, the last
	// search and what is running.
	DriverCaps        core.DriverCaps
	DriverSearch      *core.DriverSearch
	DriverSearchRun   *DriverSearchRun
	DriverSearchErr   string
	DriverInstall     *DriverInstallRun
	DriverProblems    *core.DriverProblems
	DriverProblemsErr string
	DriverHistory     []core.DriverHistoryEntry
	DriverHistoryErr  string
	DriverHistoryRead bool
	DriverBackups     []core.DriverBackup
	DriverBackupDir   string
	DriverStore       *core.DriverStore
	DriverJob         *DriverJob
	DriverVersions    map[string][]core.DriverVersion
	// DriverRestart is true while a restart counts down.
	DriverRestart bool

	// BenchAvailable is false when benchmarks can't run.
	BenchAvailable bool
	// BenchHistory is earlier runs, newest first (nil until read).
	BenchHistory []core.BenchRun
	BenchLoaded  bool
	// BenchErr is why the last test stopped, and BenchErrKind which test.
	BenchErr     string
	BenchErrKind core.BenchKind
	// BenchRun is non-nil while a test runs.
	BenchRun *BenchRunView
	// BenchDrives are the drives the disk test can use (nil until read).
	BenchDrives []core.BenchDrive

	// ScheduleAvailable is false when jobs can't be scheduled.
	ScheduleAvailable bool
	Schedule          *core.ScheduleReport
	ScheduleErr       string

	TesterView

	// Autopilot is Scheduled Tasks.
	Autopilot AutopilotView

	// Remover is Program Remover.
	Remover RemoverView
	Updater UpdaterView
	Hangar  HangarView
	Home    HomeView
	// Settings is what the Settings tabs show besides the settings.
	Settings SettingsView
}

// StorageRun is the live state of a storage scan.
type StorageRun struct {
	Root       string
	Started    time.Time
	Progress   core.StorageProgress
	Cancelling bool
}

// DriverSearchRun is a search for new drivers in progress.
type DriverSearchRun struct {
	Started    time.Time
	Progress   core.DriverSearchProgress
	Cancelling bool
}

// DriverInstallRun is an install in progress (or just finished).
type DriverInstallRun struct {
	Started time.Time
	Offers  []core.DriverOffer
	Steps   map[string]core.DriverStep
	Done    bool
	Result  *core.DriverInstallResult
	Err     string
}

// DriverJob is a backup, a restore, a rollback or a removal in progress.
type DriverJob struct {
	Kind     string // "backup", "restore", "packages", "rollback", "device", "delete"
	Key      string // the backup's path, the device's instance…
	Label    string
	Started  time.Time
	Progress core.DriverProgress
}

// StorageDupRun is the live state of a duplicate search.
type StorageDupRun struct {
	MinMB      int
	Progress   core.StorageDupProgress
	Cancelling bool
}

// Health sums up the state of the saved data in a few words for the header
// and status bar. It only states what ATLAS knows: before a scan it says so
// instead of calling the system healthy.
func (d DataView) Health() (string, theme.Tone) {
	switch {
	case !d.Available:
		return "Saved data unavailable", theme.ToneBad
	case d.Scan != nil:
		return "Scanning", theme.ToneBusy
	case d.Check != nil:
		return "Checking for updates", theme.ToneBusy
	case d.Analyze != nil:
		return "Analyzing", theme.ToneBusy
	case d.Tidying != nil:
		return "Looking for things to tidy", theme.ToneBusy
	case !d.Loaded:
		return "Loading", theme.ToneNeutral
	case d.LoadErr != "":
		return "Couldn't load saved list", theme.ToneBad
	case d.Summary == nil:
		return "Not scanned yet", theme.ToneNeutral
	case d.Summary.Status == core.ScanPartial:
		return "Last scan had gaps", theme.ToneWarn
	}
	if d.Analysis != nil && !d.AnalysisStale() {
		if att, _ := d.Analysis.Counts(); att > 0 {
			return core.NeedsAttention(att), theme.ToneWarn
		}
	}
	return "System ready", theme.ToneOK
}

// Busy reports whether a background task is running.
func (d DataView) Busy() bool {
	return d.Scan != nil || d.Check != nil || d.Analyze != nil || d.Tidying != nil
}

// AnalysisStale reports whether the software list changed after the
// saved analysis was made (a newer scan, or software removed since).
func (d DataView) AnalysisStale() bool {
	if d.Analysis == nil {
		return false
	}
	if d.Summary != nil && d.Analysis.BasedOnScanID != 0 && d.Summary.ID != d.Analysis.BasedOnScanID {
		return true
	}
	if d.Summary != nil && d.Analysis.BasedOnScanID == 0 && d.Summary.FinishedAt.After(d.Analysis.BasedOnScan) {
		return true // analyses saved before scan IDs were recorded
	}
	return d.RemovedSinceAnalysis
}

// PendingUpdates counts updates that "update all" would include.
func (d DataView) PendingUpdates() (apps, components int) {
	for _, u := range d.Updates {
		switch {
		case u.Held:
		case u.Component:
			components++
		default:
			apps++
		}
	}
	return apps, components
}

// ScanProgress is the live state of a running scan.
type ScanProgress struct {
	Started    time.Time
	Sources    []SourceProgress
	Spinner    string
	Cancelling bool
}

// SourceProgress tracks one source during a scan.
type SourceProgress struct {
	Info    core.SourceInfo
	Running bool
	Result  *core.SourceResult
}

// Finished counts sources that have reported a result.
func (p ScanProgress) Finished() int {
	n := 0
	for _, s := range p.Sources {
		if s.Result != nil {
			n++
		}
	}
	return n
}

// Advanced reports whether the UI is in Advanced mode.
func (c Context) Advanced() bool { return c.Config.UI.Mode == config.ModeAdvanced }

// Width is the content width available to the screen.
func (c Context) Width() int { return c.Layout.ContentWidth }

// Height is the content height available to the screen.
func (c Context) Height() int { return c.Layout.ContentHeight }

// SourceLabel returns the plain-language name for a source ID.
func (c Context) SourceLabel(id string) string {
	for _, s := range c.Sources {
		if s.ID == id {
			return s.Label
		}
	}
	return id
}

// ManagerLabel returns the plain-language name for a package manager ID.
func (c Context) ManagerLabel(id string) string {
	for _, m := range c.Managers {
		if m.ID == id {
			return m.Label
		}
	}
	return id
}

// Screen is the interface every section screen implements.
type Screen interface {
	// Update handles a message. It returns the (possibly updated) screen
	// and any command for the root model.
	Update(msg tea.Msg, ctx Context) (Screen, tea.Cmd)
	// View renders the screen within ctx.Width(). Screens that do not
	// implement SelfScrolling may return more lines than ctx.Height(); the
	// root scrolls them.
	View(ctx Context) string
	// Hints lists the screen-specific keys for the footer and help overlay.
	Hints(ctx Context) []components.KeyHint
}

// SelfScrolling screens fit their own output to ctx.Height() and receive
// PgUp/PgDn themselves.
type SelfScrolling interface {
	SelfScrolling() bool
}

// InputCapturer screens receive every key (except ctrl+c) while
// CapturesInput is true, for example while the user types a search.
type InputCapturer interface {
	CapturesInput() bool
}

// BackHandler screens use Esc themselves while HandlesBack is true, for
// example to close a detail view or clear a search. Otherwise Esc moves
// focus out of the screen to the section list.
// ArrowCapturer is a module tab that uses ←/→ itself while CapturesArrows
// is true (a value it changes is focused), so they don't switch tabs.
type ArrowCapturer interface {
	CapturesArrows() bool
}

type BackHandler interface {
	HandlesBack(ctx Context) bool
}

// LiveHistory holds recent live readings: memory in use (%), network down
// and up and disk read and write (bytes/s), the busiest graphics
// processor (%) and the battery's charge (%).
type LiveHistory struct {
	Mem, Rx, Tx, Read, Write, GPU, Battery []float64
}

// LivePeaks are the highest temperatures seen this session.
type LivePeaks struct {
	CPU, GPU     float64
	CPUAt, GPUAt time.Time
}
