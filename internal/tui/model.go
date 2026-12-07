// Package tui is the Bubble Tea root model: it owns navigation, the
// mode/theme toggles, overlays, the status bar, and delegates the content
// area to the screen for the current section.
package tui

import (
	"context"
	"fmt"
	"log/slog"
	"runtime"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/deepakraj1207/atlas/internal/config"
	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/platform"
	"github.com/deepakraj1207/atlas/internal/tui/components"
	"github.com/deepakraj1207/atlas/internal/tui/layout"
	"github.com/deepakraj1207/atlas/internal/tui/nav"
	"github.com/deepakraj1207/atlas/internal/tui/screens"
	"github.com/deepakraj1207/atlas/internal/tui/theme"
)

// Options configure the root model.
type Options struct {
	ConfigResult config.Result
	LogPath      string
	LogError     string
	Logger       *slog.Logger
	Version      string

	// Inventory and Updates are nil when the database could not be opened;
	// StoreErr then explains why.
	Inventory core.InventoryService
	Updates   core.UpdateService
	Analysis  core.AnalysisService
	Cleanup   core.CleanupService
	Discover  core.DiscoverService
	// Explain is the optional AI explanation service; nil means none.
	Explain core.ExplainService
	// Extensions lists and manages MCP servers, plugins and skills.
	Extensions core.ExtensionService
	// Monitor, Storage and Startup power the System section; nil turns
	// that part off.
	Monitor core.MonitorService
	Storage core.StorageService
	Startup core.StartupService
	// Drivers, Bench, Tester (the Device Tester) and Schedule power their
	// modules; Security powers Privacy & Security. Nil turns that part off.
	Drivers  core.DriverService
	Bench    core.BenchService
	Tester   core.TesterService
	Schedule core.ScheduleService
	Security core.SecurityService
	// Optimizer powers Super Optimizer's Services, Repair and Performance.
	Optimizer core.OptimizerService
	// Junk is Super Optimizer's Cleanup.
	Junk core.JunkService
	// Remover is Program Remover's engine; nil turns it off.
	Remover core.RemoverService
	// RemoverNative says ATLAS uninstalls programs itself (Windows; tests
	// can set it elsewhere).
	RemoverNative bool
	// Updater is Program Updater's engine; nil keeps the package-manager
	// list alone.
	Updater core.UpdaterService
	// UpdaterNative shows StellarHub's Windows tabs (Overview, Windows,
	// Store, Components) with winget's Programs list.
	UpdaterNative bool
	// Hangar is App Hangar's engine (winget); nil keeps ATLAS's catalogue
	// of package-manager apps.
	Hangar core.HangarService
	// PCInfo reads what the PC is for Home.
	PCInfo core.PCInfoService
	// Profiles switches Normal, Gaming and Quiet (Windows only; nil
	// elsewhere).
	Profiles core.ProfileService
	// Weekly reads the weekly reports (nil without saved data).
	Weekly core.WeeklyService
	// Backups is Settings › Backups and restore; nil hides the tab.
	Backups core.BackupsService
	// TermDark is whether the terminal's background is dark, for
	// Settings › Appearance › Match the terminal (nil: dark).
	TermDark *bool
	// Autopilot runs Scheduled Tasks; nil turns them off.
	Autopilot core.AutopilotService
	// Registry is the opt-in registry cleaner; nil where there is no registry.
	Registry core.RegistryCleaner
	// Details reads Live Monitor's hardware details and recent errors.
	Details  core.DetailsService
	StoreErr string
	DBPath   string
	// Elevated is true when ATLAS runs as administrator or root.
	Elevated bool
	// SystemInfo reads facts about the computer for the dashboard (OS,
	// memory, disk). Nil means platform.ReadSystemInfo.
	SystemInfo func() platform.SystemInfo
}

// Model is the root Bubble Tea model.
type Model struct {
	cfg     config.Config
	cfgRes  config.Result
	logPath string
	logErr  string
	log     *slog.Logger
	version string

	theme   theme.Theme
	nav     nav.State
	layout  layout.Layout
	screens map[nav.Section]screens.Screen

	inv      core.InventoryService
	upd      core.UpdateService
	elevated bool
	check    *scanRun
	ana      core.AnalysisService
	analysis *scanRun
	cln      core.CleanupService
	tidy     *scanRun
	dsc      core.DiscoverService
	ext      core.ExtensionService
	mon      core.MonitorService
	stor     core.StorageService
	start    core.StartupService
	// liveOn is true while the monitor's readings are scheduled.
	liveOn        bool
	storageCancel context.CancelFunc
	// The rest of System and the Security section (more.go).
	more    more
	explain core.ExplainService
	// explaining cancels the question being asked; nil when none is.
	explaining context.CancelFunc
	// answer is the AI answer overlay; nil when closed.
	answer *answerView
	// exec hands the terminal to a job; replaced in tests.
	exec     func(core.TerminalJob, tea.ExecCallback) tea.Cmd
	storeErr string
	dbPath   string
	data     screens.DataView
	scan     *scanRun
	spinner  spinner.Model
	now      func() time.Time

	// navFocus is true while the arrow keys move through the sections
	// (Esc from a screen); false while they belong to the screen.
	navFocus bool
	// sys is what is known about the computer; sysKnown is false until read.
	sys      platform.SystemInfo
	sysKnown bool
	readSys  func() platform.SystemInfo

	helpOpen bool
	// pal is the command palette (Ctrl+K or /); nil when closed.
	pal *palette
	// overlayScroll is the scroll offset of the help or preview overlay.
	overlayScroll int
	preview       *core.ActionPlan
	// confirm is dispatched when an available previewed plan is accepted.
	confirm tea.Msg
	// scroll is the content scroll offset per section, in lines.
	scroll map[nav.Section]int

	status    components.Status
	statusSeq int
	ready     bool
}

// New builds the root model from loaded configuration.
func New(opts Options) Model {
	log := opts.Logger
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	m := Model{
		cfg:      opts.ConfigResult.Config,
		cfgRes:   opts.ConfigResult,
		logPath:  opts.LogPath,
		logErr:   opts.LogError,
		log:      log,
		version:  opts.Version,
		nav:      nav.NewState(),
		layout:   layout.Compute(80, 24),
		screens:  map[nav.Section]screens.Screen{},
		scroll:   map[nav.Section]int{},
		inv:      opts.Inventory,
		upd:      opts.Updates,
		ana:      opts.Analysis,
		cln:      opts.Cleanup,
		dsc:      opts.Discover,
		ext:      opts.Extensions,
		mon:      opts.Monitor,
		stor:     opts.Storage,
		start:    opts.Startup,
		more:     more{drv: opts.Drivers, bench: opts.Bench, tester: opts.Tester, sched: opts.Schedule, sec: opts.Security, opt: opts.Optimizer, junk: opts.Junk, reg: opts.Registry, details: opts.Details, ap: opts.Autopilot, remover: opts.Remover, updater: opts.Updater, hangar: opts.Hangar, pcinfo: opts.PCInfo, prof: opts.Profiles, wk: opts.Weekly, bk: opts.Backups},
		explain:  opts.Explain,
		elevated: opts.Elevated,
		exec:     func(j core.TerminalJob, cb tea.ExecCallback) tea.Cmd { return tea.Exec(j, cb) },
		storeErr: opts.StoreErr,
		dbPath:   opts.DBPath,
		now:      time.Now,
		spinner:  spinner.New(spinner.WithSpinner(spinner.Line)),
		readSys:  opts.SystemInfo,
	}
	if m.readSys == nil {
		m.readSys = platform.ReadSystemInfo
	}
	m.data.Available = m.inv != nil
	m.data.UpdatesAvailable = m.upd != nil
	m.data.AnalysisAvailable = m.ana != nil
	m.data.CleanupAvailable = m.cln != nil
	m.data.DiscoverAvailable = m.dsc != nil
	m.data.ExtensionsAvailable = m.ext != nil
	m.data.MonitorAvailable = m.mon != nil
	m.data.StorageAvailable = m.stor != nil
	m.data.StartupAvailable = m.start != nil
	m.data.DriversAvailable = m.more.drv != nil
	if m.more.drv != nil {
		m.data.DriverCaps = m.more.drv.Capabilities()
	}
	m.data.BenchAvailable = m.more.bench != nil
	m.data.TesterAvailable = m.more.tester != nil
	m.data.ScheduleAvailable = m.more.sched != nil
	m.data.Autopilot.Available = m.more.ap != nil
	m.data.SecurityAvailable = m.more.sec != nil
	m.data.OptimizerAvailable = m.more.opt != nil
	m.data.JunkAvailable = m.more.junk != nil
	m.data.Remover.Available = m.more.remover != nil
	m.data.Remover.Native = opts.RemoverNative
	m.data.RestorePoints = runtime.GOOS == "windows"
	m.data.RegistryAvailable = m.more.reg != nil
	if m.more.reg != nil {
		m.data.RegistryAdmin = m.more.reg.Admin()
	}
	m.data.DetailsAvailable = m.more.details != nil
	if m.more.junk != nil {
		m.data.JunkOptions = m.more.junk.Options()
	}
	m.data.InstalledNow = map[string]bool{}
	m.data.StoreErr = m.storeErr
	if m.inv == nil && m.storeErr == "" {
		m.data.StoreErr = "no database was configured"
	}
	m.more.termDark = opts.TermDark == nil || *opts.TermDark
	m.applyLook()
	m.screens = newScreens()
	m.data.Updater.Available = m.more.updater != nil
	if m.more.updater != nil {
		m.screens[nav.ProgramUpdater] = updaterModule(opts.UpdaterNative)
	}
	m.data.Hangar.Available = m.more.hangar != nil
	if m.more.hangar != nil {
		m.screens[nav.AppHangar] = hangarModule()
	}
	m.showRegistryTab()
	m.openAt()
	m.status = m.startupStatus()
	m.initProfiles()
	m.initWeekly()
	m.initBackups()
	return m
}

// newScreens builds StellarHub's modules, in its order, from ATLAS's
// screens. Each module shows only the tabs ATLAS can fill so far.
func newScreens() map[nav.Section]screens.Screen {
	tab := func(name string, s screens.Screen) screens.ModuleTab { return screens.ModuleTab{Name: name, Screen: s} }
	sys := screens.NewSystem
	sec := screens.NewSecurity
	return map[nav.Section]screens.Screen{
		nav.Home: screens.NewHome(),
		nav.LiveMonitor: screens.NewModule("Live Monitor",
			tab("Overview", sys(screens.SysMonitor)),
			tab("Processor", sys(screens.SysCPU)),
			tab("Graphics", sys(screens.SysGPU)),
			tab("Memory", sys(screens.SysMemory)),
			tab("Disks", sys(screens.SysDisks)),
			tab("Network", sys(screens.SysNetwork)),
			tab("Battery", sys(screens.SysBattery)),
			tab("Processes", sys(screens.SysProcesses)),
			tab("Health", sys(screens.SysHealth))),
		nav.DriverUpdater:  driverModule(),
		nav.ProgramRemover: removerModule(),
		nav.ProgramUpdater: screens.NewModule("Program Updater", tab("Programs", screens.NewUpdates())),
		nav.AppHangar: screens.NewModule("App Hangar",
			tab("Catalog", screens.NewDiscover()),
			tab("History", screens.NewHistory("History", "What ATLAS installed, newest first",
				"Apps you install from the catalog are recorded here, with what happened.", "discover.install"))),
		nav.StorageChecker: storageModule(),
		nav.SuperOptimizer: screens.NewModule("Super Optimizer",
			tab("Overview", screens.NewOverview()),
			tab("Cleanup", screens.NewJunk()),
			tab("Startup", sys(screens.SysStartup)),
			tab("Services", screens.NewOptimizer(screens.OptServices)),
			screens.ModuleTab{Name: "Registry", Screen: screens.NewRegistry(), Hidden: true},
			tab("Repair", screens.NewOptimizer(screens.OptRepair)),
			tab("Performance", screens.NewOptimizer(screens.OptPerformance)),
			tab("Debloat", sec(screens.SecDebloat))),
		nav.PrivacySecurity: screens.NewModule("Privacy & Security",
			tab("Overview", sec(screens.SecOverview)),
			tab("App permissions", sec(screens.SecApps)),
			tab("Protection", sec(screens.SecProtection)),
			tab("Network", sec(screens.SecNetwork)),
			tab("Tracking", sec(screens.SecPrivacy)),
			tab("Auto-starts", sec(screens.SecAutostarts))),
		nav.BenchmarkTesting: screens.NewModule("Benchmark Testing",
			tab("Overview", screens.NewBench(screens.BenchOverview)),
			tab("Processor", screens.NewBench(screens.BenchProcessor)),
			tab("Graphics", screens.NewBench(screens.BenchGraphics)),
			tab("Memory", screens.NewBench(screens.BenchMemory)),
			tab("Disks", screens.NewBench(screens.BenchDisks)),
			tab("Network", screens.NewBench(screens.BenchNetwork)),
			tab("Stress test", screens.NewBench(screens.BenchStress)),
			tab("History", screens.NewBench(screens.BenchHistory))),
		nav.DeviceTester:   testerModule(),
		nav.ScheduledTasks: autopilotModule(),
		nav.AITools:        screens.NewAITools(),
		nav.Settings:       settingsModule(),
	}
}

// updaterModule is Program Updater: on Windows StellarHub's seven tabs;
// elsewhere the package manager's list with Development and Schedule.
func updaterModule(native bool) *screens.Module {
	ui := screens.NewUpdaterUI()
	tab := func(name string, s screens.Screen) screens.ModuleTab { return screens.ModuleTab{Name: name, Screen: s} }
	if !native {
		return screens.NewModule("Program Updater",
			tab("Programs", screens.NewUpdates()),
			tab("Development", screens.NewUpdDev(ui)),
			tab("Schedule", screens.NewUpdSchedule()))
	}
	return screens.NewModule("Program Updater",
		tab("Overview", screens.NewUpdOverview(ui)),
		tab("Programs", screens.NewUpdApps(ui)),
		tab("Windows", screens.NewUpdWindows(ui)),
		tab("Store", screens.NewUpdStore(ui)),
		tab("Components", screens.NewUpdComponents(ui)),
		tab("Development", screens.NewUpdDev(ui)),
		tab("Schedule", screens.NewUpdSchedule()))
}

// hangarModule is App Hangar on Windows: StellarHub's Catalog, Kits,
// Queue and History. Elsewhere ATLAS's catalogue of package-manager apps
// stays.
func hangarModule() *screens.Module {
	tab := func(name string, s screens.Screen) screens.ModuleTab { return screens.ModuleTab{Name: name, Screen: s} }
	return screens.NewModule("App Hangar",
		tab("Catalog", screens.NewHgCatalog()),
		tab("Kits", screens.NewHgKits()),
		tab("Queue", screens.NewHgQueue()),
		tab("History", screens.NewHgHistory()))
}

// removerModule is Program Remover: StellarHub's five tabs, sharing one
// uninstall flow.
func removerModule() *screens.Module {
	fl := screens.NewRemoverFlowUI()
	tab := func(name string, s screens.Screen) screens.ModuleTab { return screens.ModuleTab{Name: name, Screen: s} }
	return screens.NewModule("Program Remover",
		tab("Programs", screens.NewRemoverPrograms(fl)),
		tab("Batch", screens.NewRemoverBatch(fl)),
		tab("Watched install", screens.NewRemoverWatch(fl)),
		tab("Quarantine", screens.NewRemoverQuarantine()),
		tab("History", screens.NewRemoverHistory()))
}

// startupStatus picks the first message the user sees.
func (m Model) startupStatus() components.Status {
	switch {
	case m.inv == nil:
		return components.Status{Text: "ATLAS can't open its saved data, so scanning is off. See Settings for details.", Kind: components.StatusWarning}
	case m.cfgRes.Err != nil:
		return components.Status{Text: m.cfgRes.Err.Summary + ". See Settings for details.", Kind: components.StatusWarning}
	case len(m.cfgRes.Warnings) > 0:
		return components.Status{Text: "Some settings were ignored. See Settings for details.", Kind: components.StatusWarning}
	case m.logErr != "":
		return components.Status{Text: "Logging could not start; ATLAS still works. See Settings for details.", Kind: components.StatusWarning}
	case !m.cfgRes.Found:
		return components.Status{Text: welcomeText}
	default:
		return components.Status{Text: "Settings loaded. Press ? for help."}
	}
}

// welcomeText greets a first run (no settings file yet).
const welcomeText = "Welcome! Using default settings. Press ? for help."

// statusClearAfter is how long a status message stays before clearing.
// Tests shorten it.
var statusClearAfter = 8 * time.Second

// Messages internal to the root model.

type statusClearMsg struct{ seq int }

// systemInfoMsg carries freshly read facts about the computer.
type systemInfoMsg struct{ info platform.SystemInfo }

// systemTickMsg asks for the facts to be read again (memory use changes).
type systemTickMsg struct{}

// systemRefreshEvery is how often memory use is read again; 0 turns the
// refresh off (tests).
var systemRefreshEvery = 15 * time.Second

func (m Model) readSystem() tea.Cmd {
	read := m.readSys
	return func() tea.Msg { return systemInfoMsg{info: read()} }
}

type configSavedMsg struct {
	err  error
	what string
	// note, if set, follows "(saved)" and sets the message's kind: a
	// setting can be saved and still need something from the user.
	note string
	kind components.StatusKind
}

// Init starts the status-clear timer and loads saved data.
func (m Model) Init() tea.Cmd {
	var check tea.Cmd
	if atlasCheckAtStart {
		check = func() tea.Msg { return atlasCheckTick{} }
	}
	return tea.Batch(m.profileTick(), m.weeklyTick(), m.scheduleStatusClear(), loadData(m.inv), loadUpdates(m.upd), loadAnalysis(m.ana), loadDiscovery(m.dsc), loadExtensions(m.ext), loadPlaces(m.stor), loadStartup(m.start), m.readSystem(), check)
}

// Accessors used by tests.

// Section returns the active section.
func (m Model) Section() nav.Section { return m.nav.Current() }

// Config returns the effective configuration.
func (m Model) Config() config.Config { return m.cfg }

// Layout returns the current layout decisions.
func (m Model) Layout() layout.Layout { return m.layout }

// NavFocused reports whether the arrow keys move through the sections.
func (m Model) NavFocused() bool { return m.navFocus }

// HelpOpen reports whether the help overlay is showing.
func (m Model) HelpOpen() bool { return m.helpOpen }

// PreviewOpen reports whether an action preview is showing.
func (m Model) PreviewOpen() bool { return m.preview != nil }

// Data returns the current data snapshot (for tests).
func (m Model) Data() screens.DataView { return m.dataView() }

// Scanning reports whether a scan is running.
func (m Model) Scanning() bool { return m.scan != nil }

// Checking reports whether an update check is running.
func (m Model) Checking() bool { return m.check != nil }

// Analyzing reports whether an analysis is running.
func (m Model) Analyzing() bool { return m.analysis != nil }

// Screen returns the screen for a section (for tests).
func (m Model) Screen(s nav.Section) screens.Screen { return m.screens[s] }

// Scroll returns the content scroll offset of the current section.
func (m Model) Scroll() int { return m.scroll[m.nav.Current()] }

// Status returns the current status bar message.
func (m Model) Status() components.Status { return m.status }

// ThemeName returns the active theme.
func (m Model) ThemeName() config.Theme { return m.theme.Name }

func (m Model) dataView() screens.DataView {
	d := m.data
	if m.scan != nil {
		p := m.scan.progress
		p.Spinner = m.spinner.View()
		d.Scan = &p
	}
	if m.check != nil {
		p := m.check.progress
		p.Spinner = m.spinner.View()
		d.Check = &p
	}
	if m.analysis != nil {
		p := m.analysis.progress
		p.Spinner = m.spinner.View()
		d.Analyze = &p
	}
	if m.tidy != nil {
		p := m.tidy.progress
		p.Spinner = m.spinner.View()
		d.Tidying = &p
	}
	// Activity is newest first, with ties broken by insertion order, so
	// "did X happen after Y" is answered by which comes first in the list,
	// never by comparing timestamps (Windows clocks can tie).
	removed := func(a core.Activity) bool {
		return a.Kind == "cleanup.run" && (a.Outcome == core.OutcomeSuccess || a.Outcome == core.OutcomePartial)
	}
	d.UpdatesSinceScan = happenedBefore(d.Activity, func(a core.Activity) bool { return a.Kind == "updates.apply" }, func(a core.Activity) bool { return a.Kind == "scan" })
	d.RemovedSinceAnalysis = happenedBefore(d.Activity, removed, func(a core.Activity) bool { return a.Kind == "analysis" })
	return d
}

// happenedBefore reports whether an entry matching later appears in the
// newest-first list before any entry matching earlier.
func happenedBefore(newestFirst []core.Activity, later, earlier func(core.Activity) bool) bool {
	for _, a := range newestFirst {
		switch {
		case later(a):
			return true
		case earlier(a):
			return false
		}
	}
	return false
}

func (m Model) ctx() screens.Context {
	var sources, managers []core.SourceInfo
	if m.inv != nil {
		sources = m.inv.Sources()
	}
	if m.upd != nil {
		managers = m.upd.Managers()
	}
	var anaSources, tidiers []core.SourceInfo
	if m.ana != nil {
		anaSources = m.ana.Sources()
	}
	if m.cln != nil {
		tidiers = m.cln.Tidiers()
	}
	return screens.Context{
		Theme:           m.theme,
		Layout:          m.layout,
		Config:          m.cfg,
		Now:             m.now(),
		ConfigPath:      m.cfgRes.Path,
		ConfigResult:    m.cfgRes,
		LogPath:         m.logPath,
		LogError:        m.logErr,
		DBPath:          m.dbPath,
		Version:         m.version,
		Platform:        runtime.GOOS + "/" + runtime.GOARCH,
		Sources:         sources,
		Managers:        managers,
		AnalysisSources: anaSources,
		Tidiers:         tidiers,
		ProfileDenied:   m.profileDenied,
		AI:              m.aiStatus(),
		Elevated:        m.elevated,
		Data:            m.dataView(),
		System:          m.systemPtr(),
		NavFocused:      m.navFocus,
	}
}

func (m Model) systemPtr() *platform.SystemInfo {
	if !m.sysKnown {
		return nil
	}
	s := m.sys
	return &s
}

// Update is the Bubble Tea update loop. After every message it starts the
// live monitor's readings if the monitor has just come on screen.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	next, cmd := m.update(msg)
	nm, ok := next.(Model)
	if !ok {
		return next, cmd
	}
	nm, home := nm.ensureHome()
	nm, live := nm.ensureLive()
	nm = nm.trackBackupsLeaf()
	nm, load := nm.ensureLoaded()
	nm, tst := nm.syncTester()
	nm, track := nm.trackHome()
	nm, last := nm.trackLast()
	if home == nil && live == nil && load == nil && tst == nil && track == nil && last == nil {
		return nm, cmd
	}
	return nm, tea.Batch(cmd, home, live, load, tst, track, last)
}

func (m Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if next, cmd, ok := m.updateMore(msg); ok {
		return next, cmd
	}
	if next, cmd, ok := m.updateOverview(msg); ok {
		return next, cmd
	} else {
		m = next
	}
	if next, cmd, ok := m.updateBackups(msg); ok {
		return next, cmd
	}
	if next, cmd, ok := m.updateOptimizer(msg); ok {
		return next, cmd
	}
	if next, cmd, ok := m.updateRegistry(msg); ok {
		return next, cmd
	}
	if next, cmd, ok := m.updateBench(msg); ok {
		return next, cmd
	}
	if next, cmd, ok := m.updateStorage(msg); ok {
		return next, cmd
	}
	if next, cmd, ok := m.updateDrivers(msg); ok {
		return next, cmd
	}
	if next, cmd, ok := m.updateLive(msg); ok {
		return next, cmd
	}
	if next, cmd, ok := m.updateJunk(msg); ok {
		return next, cmd
	}
	if next, cmd, ok := m.updateRemover(msg); ok {
		return next, cmd
	}
	if next, cmd, ok := m.updateUpdater(msg); ok {
		return next, cmd
	}
	if next, cmd, ok := m.updateHangar(msg); ok {
		return next, cmd
	}
	if next, cmd, ok := m.updateHome(msg); ok {
		return next, cmd
	}
	if next, cmd, ok := m.updateSettings(msg); ok {
		return next, cmd
	}
	if next, cmd, ok := m.updateAutopilot(msg); ok {
		return next, cmd
	}
	if next, cmd, ok := m.updateTester(msg); ok {
		return next, cmd
	}
	if next, cmd, ok := m.updateProfiles(msg); ok {
		return next, cmd
	}
	if next, cmd, ok := m.updateWeekly(msg); ok {
		return next, cmd
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.layout = layout.Compute(msg.Width, msg.Height)
		m.ready = true
		m.log.Debug("resize", "width", msg.Width, "height", msg.Height, "breakpoint", m.layout.Breakpoint.String())
		return m, nil

	case tea.KeyMsg:
		return m.handleKey(msg)

	case tea.MouseMsg:
		// Only the mouse test turns the mouse on.
		return m.updateScreen(msg)

	case statusClearMsg:
		if msg.seq == m.statusSeq {
			m.status = components.Status{}
		}
		return m, nil

	case systemInfoMsg:
		m.sys, m.sysKnown = msg.info, true
		if systemRefreshEvery > 0 {
			return m, tea.Tick(systemRefreshEvery, func(time.Time) tea.Msg { return systemTickMsg{} })
		}
		return m, nil

	case systemTickMsg:
		return m, m.readSystem()

	case configSavedMsg:
		if msg.err != nil {
			m.log.Error("save settings", "error", msg.err)
			return m, m.setStatus(components.Status{
				Text: msg.what + ", but it could not be saved: " + msg.err.Error(),
				Kind: components.StatusError,
			})
		}
		m.log.Info("settings saved", "path", m.cfgRes.Path)
		// A successful save repairs an earlier load problem.
		m.cfgRes.Err = nil
		m.cfgRes.Warnings = nil
		m.cfgRes.Found = true
		if msg.what == "" {
			return m, nil // a quiet save (where ATLAS was left)
		}
		if msg.note != "" {
			return m, m.setStatus(components.Status{Text: msg.what + " (saved). " + msg.note, Kind: msg.kind})
		}
		return m, m.setStatus(components.Status{Text: msg.what + " (saved)", Kind: components.StatusSuccess})

	case screens.ShowActionPreviewMsg:
		plan := msg.Plan
		if plan.Available && !plan.ChangesSystem() && !m.cfg.UI.ConfirmActions && msg.Confirm != nil {
			m.log.Info("action started without preview (read-only, previews off)", "action", plan.Title)
			return m.Update(msg.Confirm)
		}
		m.preview = &plan
		m.confirm = msg.Confirm
		m.overlayScroll = 0
		m.log.Info("action preview opened", "action", plan.Title, "available", plan.Available)
		return m, nil

	case screens.StartScanMsg:
		return m, m.startScan()

	case screens.StartCheckMsg:
		return m, m.startCheck()

	case screens.RequestApplyMsg:
		if m.upd == nil {
			return m, m.setStatus(components.Status{Text: "Updates are unavailable because ATLAS can't open its saved data.", Kind: components.StatusError})
		}
		steps := m.upd.Plan(msg.Updates)
		plan := screens.ApplyPlan(m.ctx(), steps)
		return m.Update(screens.ShowActionPreviewMsg{Plan: plan, Confirm: screens.ApplyUpdatesMsg{Steps: steps}})

	case screens.ApplyUpdatesMsg:
		if m.upd == nil || m.busy() {
			return m, m.setStatus(components.Status{Text: "Updates can't start right now. Nothing was changed.", Kind: components.StatusWarning})
		}
		job := m.upd.NewJob(msg.Steps)
		m.log.Info("handing terminal to update job", "steps", len(msg.Steps))
		return m, m.exec(job, func(err error) tea.Msg {
			return updatesFinishedMsg{results: job.Results(), err: err}
		})

	case updatesFinishedMsg:
		if msg.err != nil {
			m.log.Error("update job", "error", msg.err)
		}
		if len(msg.results) == 0 {
			text := "The updates couldn't start. Nothing was changed."
			if msg.err != nil {
				text += " (" + msg.err.Error() + ")"
			}
			return m, tea.Batch(m.setStatus(components.Status{Text: text, Kind: components.StatusError}), tea.ClearScreen)
		}
		return m, tea.Batch(recordResults(m.upd, msg.results), tea.ClearScreen,
			m.setStatus(components.Status{Text: "Checking which updates really installed…"}))

	case updatesRecordedMsg:
		if msg.err != nil {
			m.log.Error("record update results", "error", msg.err)
		}
		return m, tea.Batch(m.setStatus(applyResultStatus(msg.results, msg.outcome, msg.err)), loadData(m.inv), loadUpdates(m.upd))

	case checkEventMsg:
		applyEvent(m.check, msg.ev)
		if m.check == nil {
			return m, nil
		}
		return m, listen(m.check.events)

	case checkDoneMsg:
		m.check = nil
		switch msg.check.Status {
		case core.ScanFailed, core.ScanNothingToScan:
			c := msg.check
			m.data.FailedCheck = &c
		case core.ScanComplete, core.ScanPartial:
			m.data.FailedCheck = nil
		}
		return m, tea.Batch(m.setStatus(checkResultStatus(msg.check, msg.err)), loadData(m.inv), loadUpdates(m.upd))

	case updatesLoadedMsg:
		if msg.err != nil {
			m.log.Error("load updates", "error", msg.err)
			m.data.LoadErr = msg.err.Error()
		}
		m.data.UpdateSummary, m.data.Updates = msg.summary, msg.updates
		return m, nil

	case screens.ClearInventoryMsg:
		if m.inv == nil || m.scan != nil || m.data.Summary == nil {
			return m, m.setStatus(components.Status{Text: "There is no saved list to clear right now.", Kind: components.StatusWarning})
		}
		return m, clearInventory(m.inv)

	case scanEventMsg:
		applyEvent(m.scan, msg.ev)
		if m.scan == nil {
			return m, nil
		}
		return m, listen(m.scan.events)

	case scanDoneMsg:
		m.scan = nil
		st := scanResultStatus(msg.report, msg.err, m.cfg.UI.Mode == config.ModeAdvanced)
		return m, tea.Batch(m.setStatus(st), loadData(m.inv))

	case inventoryClearedMsg:
		if msg.err != nil {
			m.log.Error("clear inventory", "error", msg.err)
			return m, tea.Batch(m.setStatus(components.Status{Text: "The saved list couldn't be cleared: " + msg.err.Error(), Kind: components.StatusError}), loadData(m.inv))
		}
		return m, tea.Batch(m.setStatus(components.Status{Text: "Saved software list cleared. No software on your computer was touched.", Kind: components.StatusSuccess}), loadData(m.inv), loadAnalysis(m.ana))

	case screens.StartAnalysisMsg:
		return m, m.startAnalysis()

	case screens.StartTidyFindMsg:
		return m, m.startTidy()

	case tidyEventMsg:
		applyEvent(m.tidy, msg.ev)
		if m.tidy == nil {
			return m, nil
		}
		return m, listen(m.tidy.events)

	case tidyDoneMsg:
		m.tidy = nil
		if msg.report.Status != core.ScanCancelled {
			r := msg.report
			m.data.Tidy = &r
		}
		return m, tea.Batch(m.setStatus(tidyResultStatus(msg.report)), loadData(m.inv))

	case screens.RequestCleanupMsg:
		if m.cln == nil {
			return m, m.setStatus(components.Status{Text: "Cleanup is unavailable because ATLAS can't open its saved data.", Kind: components.StatusError})
		}
		if len(msg.Items) == 0 {
			return m.Update(cleanupPlannedMsg{steps: msg.Tidy})
		}
		return m, tea.Batch(m.setStatus(components.Status{Text: "Checking what depends on it…"}), planCleanup(m.cln, msg))

	case cleanupPlannedMsg:
		if msg.err != nil {
			return m, m.setStatus(components.Status{Text: "ATLAS couldn't check dependencies, so nothing will be removed: " + msg.err.Error(), Kind: components.StatusError})
		}
		plan := screens.CleanupPlan(m.ctx(), msg.steps)
		m.status = components.Status{Text: "Review the preview. Nothing has been changed."}
		return m.Update(screens.ShowActionPreviewMsg{Plan: plan, Confirm: screens.ApplyCleanupMsg{Steps: msg.steps}})

	case screens.ApplyCleanupMsg:
		if m.cln == nil || m.busy() {
			return m, m.setStatus(components.Status{Text: "Cleanup can't start right now. Nothing was changed.", Kind: components.StatusWarning})
		}
		job := m.cln.NewJob(msg.Steps)
		m.log.Info("handing terminal to cleanup job", "steps", len(msg.Steps))
		return m, m.exec(job, func(err error) tea.Msg {
			return cleanupFinishedMsg{results: job.Results(), err: err}
		})

	case cleanupFinishedMsg:
		if msg.err != nil {
			m.log.Error("cleanup job", "error", msg.err)
		}
		if len(msg.results) == 0 {
			return m, tea.Batch(m.setStatus(components.Status{Text: "Cleanup couldn't start. Nothing was changed.", Kind: components.StatusError}), tea.ClearScreen)
		}
		return m, tea.Batch(recordCleanup(m.cln, msg.results), tea.ClearScreen,
			m.setStatus(components.Status{Text: "Checking what was really removed…"}))

	case cleanupRecordedMsg:
		if msg.err != nil {
			m.log.Error("record cleanup", "error", msg.err)
		}
		m.pruneTidy(msg.results)
		next, after := m.afterHandover(msg.results)
		return next, tea.Batch(next.setStatus(cleanupResultStatus(msg.results, msg.outcome, msg.err)), loadData(m.inv), loadAnalysis(m.ana), after)

	case analysisEventMsg:
		applyEvent(m.analysis, msg.ev)
		if m.analysis == nil {
			return m, nil
		}
		return m, listen(m.analysis.events)

	case analysisDoneMsg:
		m.analysis = nil
		return m, tea.Batch(m.setStatus(analysisResultStatus(msg.result, msg.err)), loadData(m.inv), loadAnalysis(m.ana))

	case analysisLoadedMsg:
		if msg.err != nil {
			m.log.Error("load analysis", "error", msg.err)
			m.data.LoadErr = msg.err.Error()
		}
		m.data.Analysis = msg.result
		return m, nil

	case screens.RefreshExtensionsMsg, extensionsLoadedMsg, screens.ChangeExtensionMsg, extensionChangedMsg:
		next, cmd, _ := m.updateExtensions(msg)
		return next, cmd

	case liveSampledMsg, liveTickMsg, screens.EndProcessMsg, processEndedMsg,
		screens.RefreshStartupMsg, startupLoadedMsg, screens.ChangeStartupMsg, startupChangedMsg:
		next, cmd, _ := m.updateSystem(msg)
		return next, cmd

	case discoveryLoadedMsg:
		if msg.err != nil {
			m.log.Error("load discovery", "error", msg.err)
		} else {
			m.data.Discovery = &msg.d
		}
		return m, nil

	case screens.RequestInstallMsg:
		if m.dsc == nil {
			return m, nil
		}
		return m, planInstall(m.dsc, msg.IDs)

	case installPlannedMsg:
		if msg.err != nil {
			return m, m.setStatus(components.Status{Text: "ATLAS couldn't prepare the install: " + msg.err.Error(), Kind: components.StatusError})
		}
		plan := screens.InstallPlan(m.ctx(), msg.steps)
		return m.Update(screens.ShowActionPreviewMsg{Plan: plan, Confirm: screens.ApplyInstallMsg{Steps: msg.steps}})

	case screens.ApplyInstallMsg:
		if m.dsc == nil || m.busy() {
			return m, m.setStatus(components.Status{Text: "Installing can't start right now. Nothing was changed.", Kind: components.StatusWarning})
		}
		job := m.dsc.NewJob(msg.Steps)
		m.log.Info("handing terminal to install job", "steps", len(msg.Steps))
		return m, m.exec(job, func(err error) tea.Msg {
			return installFinishedMsg{results: job.Results(), err: err}
		})

	case installFinishedMsg:
		if msg.err != nil {
			m.log.Error("install job", "error", msg.err)
		}
		if len(msg.results) == 0 {
			return m, tea.Batch(m.setStatus(components.Status{Text: "Installing couldn't start. Nothing was changed.", Kind: components.StatusError}), tea.ClearScreen)
		}
		return m, tea.Batch(recordInstall(m.dsc, msg.results), tea.ClearScreen)

	case installRecordedMsg:
		if msg.err != nil {
			m.log.Error("record install", "error", msg.err)
		}
		m.markInstalled(msg.results)
		return m, tea.Batch(m.setStatus(installResultStatus(msg.results, msg.err)), loadData(m.inv))

	case dataLoadedMsg:
		m.data.Loaded = true
		m.data.LoadErr = ""
		if msg.err != nil {
			m.data.LoadErr = msg.err.Error()
			m.log.Error("load saved data", "error", msg.err)
		}
		m.data.Summary, m.data.Items, m.data.Activity = msg.summary, msg.items, msg.activity
		// "Welcome!" is for a first run. Someone with a saved scan who
		// simply never changed a setting isn't new.
		if msg.summary != nil && m.status.Text == welcomeText {
			m.status = components.Status{}
		}
		cmds := []tea.Cmd{loadDiscovery(m.dsc)}
		if m.more.remover != nil && !m.data.Remover.Native && m.data.Remover.Read && m.more.rm.listGen != m.listGen() {
			cmds = append(cmds, m.readPrograms())
		}
		return m, tea.Batch(cmds...)

	case spinner.TickMsg:
		if !m.busy() || m.noAnimations() {
			return m, nil
		}
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd

	case screens.SetModeMsg:
		return m.setMode(msg.Mode)

	case screens.SetThemeMsg:
		return m.setTheme(msg.Theme)

	case screens.SetShowHintsMsg:
		m.cfg.UI.ShowHints = msg.Show
		what := "Keyboard hints off"
		if msg.Show {
			what = "Keyboard hints on"
		}
		return m, m.save(what)

	case screens.SetConfirmActionsMsg:
		m.cfg.UI.ConfirmActions = msg.Confirm
		what := "Action previews off"
		if msg.Confirm {
			what = "Action previews on"
		}
		return m, m.save(what)

	case screens.SetAIEnabledMsg:
		m.cfg.AI.Enabled = msg.Enabled
		what := "AI explanations off: nothing will be sent"
		if msg.Enabled {
			what = "AI explanations on: press e on a finding or an app. You'll see what is sent first"
			// Say at once what is still missing, instead of leaving it
			// to be discovered on the first question.
			if m.explain != nil {
				if ok, reason := m.explain.Ready(); !ok {
					return m, m.saveNote("AI explanations on", "Not ready yet: "+core.Sentence(reason), components.StatusWarning)
				}
			}
		}
		return m, m.save(what)

	case screens.RequestExplainMsg:
		return m.requestExplain(msg)

	case screens.StartExplainMsg:
		return m.startExplain(msg)

	case explainDoneMsg:
		return m.explainDone(msg)

	case screens.StatusMsg:
		return m, m.setStatus(msg.Status)

	case screens.NavigateMsg:
		m.nav.Go(msg.Section)
		m.navFocus = false
		m.scroll[msg.Section] = 0
		if mod, ok := m.screens[msg.Section].(*screens.Module); ok && msg.Tab != "" {
			mod.Open(msg.Tab)
		}
		return m, nil

	case screens.SearchMsg:
		return m.startSearch()
	}

	return m.updateScreen(msg)
}

func (m Model) handleKey(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	k := key.String()

	if k == "ctrl+c" {
		return m.quit()
	}

	// Overlays capture input first.
	if m.preview != nil || m.helpOpen || m.answer != nil {
		switch k {
		case "pgdown", "ctrl+d", "down", "j":
			step := 1
			if k == "pgdown" || k == "ctrl+d" {
				step = max(m.layout.ContentHeight/2, 1)
			}
			m.overlayScroll += step
			return m, nil
		case "pgup", "ctrl+u", "up", "k":
			step := 1
			if k == "pgup" || k == "ctrl+u" {
				step = max(m.layout.ContentHeight/2, 1)
			}
			m.overlayScroll = max(m.overlayScroll-step, 0)
			return m, nil
		}
	}
	if m.preview != nil {
		switch k {
		case "enter", "r", "R":
			plan, confirm := *m.preview, m.confirm
			if plan.Available && plan.Destructive && k == "enter" {
				// Deletions need a deliberate key, so Enter alone can't confirm them.
				return m, m.setStatus(components.Status{Text: "To go ahead, press r. To cancel, press Esc. Nothing has been changed.", Kind: components.StatusWarning})
			}
			if k != "enter" && !(plan.Available && plan.Destructive) {
				return m, nil
			}
			m.preview, m.confirm = nil, nil
			if plan.Available && confirm != nil {
				m.log.Info("action confirmed", "action", plan.Title, "destructive", plan.Destructive)
				return m.Update(confirm)
			}
			m.handoverDeclined()
			return m, m.setStatus(components.Status{Text: "Preview closed. Nothing was changed."})
		case "esc", "q", " ":
			m.preview, m.confirm = nil, nil
			m.handoverDeclined()
			return m, m.setStatus(components.Status{Text: "Cancelled. Nothing was changed."})
		case "m":
			return m.setMode(m.cfg.UI.Mode.Toggle())
		}
		return m, nil
	}
	if m.pal != nil {
		return m.paletteKey(key)
	}
	if m.more.pf.open {
		return m.chooserKey(k)
	}
	if m.more.wkSheet != nil {
		return m.weeklyKey(k)
	}
	if m.helpOpen {
		switch k {
		case "?", "esc", "q", "enter":
			m.helpOpen = false
		}
		return m, nil
	}
	if m.answer != nil {
		switch k {
		case "esc", "q", "enter", "e":
			m.answer = nil
		}
		return m, nil
	}

	cur := m.screens[m.nav.Current()]
	if ic, ok := cur.(screens.InputCapturer); ok && ic.CapturesInput() {
		return m.updateScreen(key)
	}
	if k == "ctrl+k" {
		return m.openPalette()
	}
	if k == "ctrl+p" {
		return m.openChooser()
	}
	selfScroll := isSelfScrolling(cur)

	if m.navFocus {
		if next, cmd, done := m.navKey(k); done {
			return next, cmd
		}
	}

	switch k {
	case "q":
		return m.quit()
	case "x":
		if m.explaining != nil {
			m.explaining()
			return m, m.setStatus(components.Status{Text: "Stopping… nothing more will be sent."})
		}
		if m.busy() {
			m.cancelTasks()
			return m, nil
		}
	case "?":
		m.helpOpen = true
		m.overlayScroll = 0
		return m, nil
	case "tab":
		m.nav.Next()
		m.scroll[m.nav.Current()] = 0
		return m, nil
	case "shift+tab":
		m.nav.Prev()
		m.scroll[m.nav.Current()] = 0
		return m, nil
	case "m":
		return m.setMode(m.cfg.UI.Mode.Toggle())
	case "t":
		return m.setTheme(m.cfg.UI.Theme.Toggle())
	case "/":
		if !m.searchHere() {
			return m.openPalette()
		}
	case "esc":
		if b, ok := cur.(screens.BackHandler); ok && b.HandlesBack(m.ctx()) {
			return m.updateScreen(key)
		}
		m.navFocus = true
		return m, nil
	case "pgdown", "ctrl+d":
		if !selfScroll {
			m.scroll[m.nav.Current()] += m.layout.ContentHeight / 2
			return m, nil
		}
	case "pgup", "ctrl+u":
		if !selfScroll {
			m.scroll[m.nav.Current()] = max(m.scroll[m.nav.Current()]-m.layout.ContentHeight/2, 0)
			return m, nil
		}
	}
	if m.nav.GoShortcut(k) {
		m.navFocus = false
		m.scroll[m.nav.Current()] = 0
		m.log.Debug("navigate", "section", m.nav.Current().Title())
		return m, nil
	}
	return m.updateScreen(key)
}

// navKey handles a key while the sections have focus. done is false for
// keys that work the same either way (digits, q, ?, m, t…).
func (m Model) navKey(k string) (tea.Model, tea.Cmd, bool) {
	vertical := m.layout.ShowSidebar
	move := func(next bool) (tea.Model, tea.Cmd, bool) {
		if next {
			m.nav.Next()
		} else {
			m.nav.Prev()
		}
		m.scroll[m.nav.Current()] = 0
		return m, nil, true
	}
	switch k {
	case "up", "k":
		return move(false)
	case "down", "j":
		return move(true)
	case "left", "h":
		if !vertical {
			return move(false)
		}
		return m, nil, true
	case "right", "l":
		if !vertical {
			return move(true)
		}
		m.navFocus = false
		return m, nil, true
	case "enter", " ", "esc":
		m.navFocus = false
		return m, nil, true
	case "q", "?", "m", "t", "x", "/", "tab", "shift+tab", "pgup", "pgdown", "ctrl+u", "ctrl+d", "0", "-", "=", ".", ",":
		return m, nil, false
	}
	if len(k) == 1 && k[0] >= '1' && k[0] <= '9' {
		return m, nil, false
	}
	return m, nil, true // other keys belong to a screen, which isn't focused
}

// isSelfScrolling reports whether a screen fits itself to the height.
func isSelfScrolling(s screens.Screen) bool {
	ss, ok := s.(screens.SelfScrolling)
	return ok && ss.SelfScrolling()
}

// searchHere is true when / belongs to the screen on show: the program
// list, which has its own search box.
func (m Model) searchHere() bool {
	mod, ok := m.screens[m.nav.Current()].(*screens.Module)
	return ok && ((m.nav.Current() == nav.ProgramRemover && mod.TabName() == "Programs") ||
		(m.nav.Current() == nav.LiveMonitor && mod.TabName() == "Processes") ||
		(m.nav.Current() == nav.AppHangar && m.more.hangar != nil && mod.TabName() == "Catalog"))
}

// startSearch opens Program Remover's list with its search box active.
func (m Model) startSearch() (tea.Model, tea.Cmd) {
	m.nav.Go(nav.ProgramRemover)
	m.navFocus = false
	m.scroll[nav.ProgramRemover] = 0
	if mod, ok := m.screens[nav.ProgramRemover].(*screens.Module); ok {
		mod.Open("Programs")
	}
	return m.updateScreen(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
}

func (m Model) quit() (tea.Model, tea.Cmd) {
	m.cancelTasks()
	m.more.stopAll()
	m.restoreProfileOnQuit()
	m.log.Info("quit requested")
	return m, tea.Quit
}

func (m Model) updateScreen(msg tea.Msg) (tea.Model, tea.Cmd) {
	cur := m.nav.Current()
	scr, cmd := m.screens[cur].Update(msg, m.ctx())
	m.screens[cur] = scr
	return m, cmd
}

func (m Model) setMode(mode config.Mode) (tea.Model, tea.Cmd) {
	if m.cfg.UI.Mode == mode {
		return m, nil
	}
	m.cfg.UI.Mode = mode
	m.log.Info("mode changed", "mode", string(mode))
	what := "Simple mode: technical detail hidden"
	if mode == config.ModeAdvanced {
		what = "Advanced mode: showing package IDs, paths and command previews"
	}
	return m, m.save(what)
}

// setTheme sets light or dark (t, and the palette's actions): Settings ›
// Appearance › Mode stops following the terminal.
func (m Model) setTheme(th config.Theme) (tea.Model, tea.Cmd) {
	mode := config.ColorDark
	if th == config.ThemeLight {
		mode = config.ColorLight
	}
	if m.cfg.UI.ColorMode == mode {
		return m, nil
	}
	m.cfg.UI.ColorMode = mode
	m.applyLook()
	m.log.Info("theme changed", "mode", string(mode))
	return m, m.save(th.Label() + " theme")
}

// save persists the configuration in the background and reports the result.
func (m Model) save(what string) tea.Cmd {
	cfg := m.cfg
	path := m.cfgRes.Path
	backup := m.cfgRes.Err != nil && m.cfgRes.Err.Malformed
	return func() tea.Msg {
		if path == "" {
			return configSavedMsg{err: fmt.Errorf("no settings location is available"), what: what}
		}
		return configSavedMsg{err: config.Save(path, cfg, backup), what: what}
	}
}

// saveNote is save with a note shown after "(saved)".
func (m Model) saveNote(what, note string, kind components.StatusKind) tea.Cmd {
	save := m.save(what)
	return func() tea.Msg {
		msg := save().(configSavedMsg)
		msg.note, msg.kind = note, kind
		return msg
	}
}

func (m *Model) setStatus(st components.Status) tea.Cmd {
	m.status = st
	return m.scheduleStatusClear()
}

func (m *Model) scheduleStatusClear() tea.Cmd {
	m.statusSeq++
	seq := m.statusSeq
	return tea.Tick(statusClearAfter, func(time.Time) tea.Msg { return statusClearMsg{seq: seq} })
}

// View renders the whole terminal.
func (m Model) View() string {
	if !m.ready {
		return "Starting ATLAS…"
	}
	l := m.layout
	t := m.theme

	if l.Breakpoint == layout.TooSmall {
		msg := fmt.Sprintf("ATLAS needs a terminal of at least %d×%d. This one is %d×%d.\nMake the window bigger, or press q to quit.",
			layout.MinWidth, layout.MinHeight, l.Width, l.Height)
		// Wrap to the window, or the end of each line would be cut off.
		return t.Warning.Width(max(l.Width, 1)).Render(msg)
	}

	if fs, ok := m.screens[m.nav.Current()].(screens.FullScreener); ok && m.preview == nil && !m.helpOpen && m.pal == nil && !m.more.pf.open && m.more.wkSheet == nil {
		if v, ok := fs.FullScreen(l.Width, l.Height); ok {
			return v
		}
	}

	var b strings.Builder
	d := m.dataView()
	healthText, healthTone := d.Health()
	if l.ShowHeader {
		b.WriteString(components.Header(t, l.Width, components.HeaderInfo{
			Version:     displayVersion(m.version),
			Status:      healthText,
			Tone:        healthTone,
			System:      m.systemSummary(),
			Mode:        m.cfg.UI.Mode.Label(),
			Profile:     m.profileLabel(),
			ProfileBusy: m.more.pf.busy != "",
		}))
		b.WriteString("\n\n") // and a blank gutter above the content
	}
	if l.ShowTabBar {
		b.WriteString(components.NavTabs(t, m.nav.Current(), l.Width, l.TabRows, l.UseShortTitles, m.navFocus))
		b.WriteString("\n")
	}

	content := m.content()
	if l.ShowSidebar {
		footer := ""
		if !l.ShowHeader {
			footer = " " + t.Badge.Render(m.cfg.UI.Mode.Label())
		}
		side := components.Sidebar(t, m.nav.Current(), l.SidebarWidth, l.ContentHeight, m.navFocus, footer)
		b.WriteString(lipgloss.JoinHorizontal(lipgloss.Top, side, content))
	} else {
		b.WriteString(content)
	}
	b.WriteString("\n")

	status := m.status
	switch {
	case m.busy() && (status.Text == "" || status.Kind == components.StatusInfo):
		status = m.busyStatus()
		if status.Kind == components.StatusInfo {
			status.Kind = components.StatusBusy
		}
	case status.Text == "":
		status = components.Status{Text: healthText, Kind: toneKind(healthTone)}
	}
	b.WriteString(components.StatusBar(t, l.Width, status, m.facts(d), m.hints(), l.ShowHints && m.cfg.UI.ShowHints))
	return b.String()
}

// displayVersion shows "0.1.0" as "v0.1.0" and leaves "dev" alone.
func displayVersion(v string) string {
	if v != "" && v[0] >= '0' && v[0] <= '9' {
		return "v" + v
	}
	return v
}

// toneKind maps a health tone to the status bar's message kind.
func toneKind(tone theme.Tone) components.StatusKind {
	switch tone {
	case theme.ToneOK:
		return components.StatusReady
	case theme.ToneWarn:
		return components.StatusWarning
	case theme.ToneBad:
		return components.StatusError
	case theme.ToneBusy:
		return components.StatusBusy
	default:
		return components.StatusInfo
	}
}

// systemSummary is "Windows 11 Home 25H2 · 15.8 GB RAM" for the header,
// with only what is known.
func (m Model) systemSummary() string {
	if !m.sysKnown {
		return ""
	}
	parts := []string{}
	if m.sys.OS != "" {
		parts = append(parts, m.sys.OS)
	}
	if m.sys.MemTotal > 0 {
		parts = append(parts, platform.GB(m.sys.MemTotal)+" RAM")
	}
	return strings.Join(parts, " · ")
}

// facts are the figures on the right of the status bar, all real:
// "87 apps · 3 updates · RAM 7.6 / 15.8 GB".
func (m Model) facts(d screens.DataView) string {
	t := m.theme
	var parts []string
	if d.Summary != nil {
		parts = append(parts, t.Muted.Render(fmt.Sprintf("%d apps", d.Summary.AppCount)))
	}
	if d.UpdateSummary != nil {
		apps, comps := d.PendingUpdates()
		n := apps + comps
		label := fmt.Sprintf("%d updates", n)
		if n == 1 {
			label = "1 update"
		}
		style := t.Muted
		if n > 0 {
			style = t.Accent
		}
		parts = append(parts, style.Render(label))
	}
	if m.sysKnown && m.sys.MemTotal > 0 && m.sys.MemUsed() > 0 {
		parts = append(parts, t.Subtle.Render("RAM "+strings.TrimSuffix(platform.GB(m.sys.MemUsed()), " GB")+" / "+platform.GB(m.sys.MemTotal)))
	}
	return strings.Join(parts, t.Subtle.Render(" · "))
}

func (m Model) content() string {
	ctx := m.ctx()
	l := m.layout
	w, h := l.ContentWidth, l.ContentHeight
	pad := max(l.ContentPad, 1)
	inner := lipgloss.NewStyle().Padding(0, pad)
	w -= 2 * pad
	ctx.Layout.ContentWidth = w

	var body string
	switch {
	case m.preview != nil:
		body, m.overlayScroll = components.Scroll(m.theme, components.ActionPreview(m.theme, w, *m.preview, ctx.Advanced()), w, h, m.overlayScroll)
	case m.pal != nil:
		body = m.paletteView(w, h)
	case m.more.pf.open:
		body = m.chooserView(w)
	case m.more.wkSheet != nil:
		body, m.overlayScroll = components.Scroll(m.theme, screens.WeeklySheet(m.theme, w, *m.more.wkSheet), w, h, m.overlayScroll)
	case m.helpOpen:
		body, m.overlayScroll = components.Scroll(m.theme, components.Help(m.theme, w, m.helpContext(), m.helpGroups()), w, h, m.overlayScroll)
	case m.answer != nil:
		body, m.overlayScroll = components.Scroll(m.theme, renderAnswer(m.theme, w, *m.answer, ctx.Advanced()), w, h, m.overlayScroll)
	default:
		cur := m.nav.Current()
		scr := m.screens[cur]
		if isSelfScrolling(scr) {
			body = scr.View(ctx)
			break
		}
		// Other screens render at full height; the root scrolls and clips
		// so a short terminal still reaches everything.
		full := ctx
		full.Layout.ContentHeight = 10000
		body, m.scroll[cur] = components.Scroll(m.theme, scr.View(full), w, h, m.scroll[cur])
	}
	return inner.Render(components.Fit(body, w, h))
}

func (m Model) hints() []components.KeyHint {
	if m.answer != nil {
		return []components.KeyHint{{Key: "esc", Desc: "close"}, {Key: "↑/↓", Desc: "scroll"}}
	}
	if m.preview != nil {
		if m.preview.Available && m.preview.Destructive && m.confirm != nil {
			return []components.KeyHint{{Key: "r", Desc: "go ahead"}, {Key: "esc", Desc: "cancel"}, {Key: "↑/↓", Desc: "scroll"}, {Key: "m", Desc: "mode"}}
		}
		if m.preview.Available && m.confirm != nil {
			return []components.KeyHint{{Key: "enter", Desc: "continue"}, {Key: "esc", Desc: "cancel"}, {Key: "↑/↓", Desc: "scroll"}, {Key: "m", Desc: "mode"}}
		}
		return []components.KeyHint{{Key: "esc", Desc: "close preview"}, {Key: "↑/↓", Desc: "scroll"}, {Key: "m", Desc: "mode"}}
	}
	if m.pal != nil {
		return []components.KeyHint{{Key: "↑/↓", Desc: "choose"}, {Key: "enter", Desc: "open"}, {Key: "esc", Desc: "close"}}
	}
	if m.more.pf.open {
		return []components.KeyHint{{Key: "↑/↓", Desc: "choose"}, {Key: "enter", Desc: "switch"}, {Key: "esc", Desc: "close"}}
	}
	if r := m.more.wkSheet; r != nil {
		hs := []components.KeyHint{{Key: "esc", Desc: "close"}, {Key: "d", Desc: "don’t send weekly reports"}}
		if tip, ok := screens.WeeklyTipOf(*r); ok {
			hs = append([]components.KeyHint{{Key: "enter", Desc: strings.ToLower(tip.Label[:1]) + tip.Label[1:]}}, hs...)
		}
		return hs
	}
	if m.helpOpen {
		return []components.KeyHint{{Key: "esc", Desc: "close help"}, {Key: "↑/↓", Desc: "scroll"}}
	}
	cur := m.screens[m.nav.Current()]
	if m.navFocus {
		return navHints
	}
	screenHints := cur.Hints(m.ctx())
	if ic, ok := cur.(screens.InputCapturer); ok && ic.CapturesInput() {
		return screenHints
	}
	var out []components.KeyHint
	switch {
	case m.scan != nil:
		out = append(out, components.KeyHint{Key: "x", Desc: "stop scan"})
	case m.analysis != nil:
		out = append(out, components.KeyHint{Key: "x", Desc: "stop analysis"})
	case m.tidy != nil:
		out = append(out, components.KeyHint{Key: "x", Desc: "stop looking"})
	case m.check != nil:
		out = append(out, components.KeyHint{Key: "x", Desc: "stop check"})
	}
	out = append(out, screenHints...)
	for _, g := range globalHints {
		dup := false
		for _, h := range out {
			dup = dup || h.Key == g.Key
		}
		if !dup {
			out = append(out, g)
		}
	}
	return out
}

func (m Model) helpContext() string {
	info := m.nav.Current().Info()
	return info.Title + ": " + info.Summary
}

func (m Model) helpGroups() []components.HelpGroup {
	cur := m.nav.Current()
	groups := []components.HelpGroup{}
	if sh := m.screens[cur].Hints(m.ctx()); len(sh) > 0 {
		groups = append(groups, components.HelpGroup{Title: "On this screen (" + cur.Title() + ")", Hints: sh})
	}
	groups = append(groups,
		components.HelpGroup{Title: "Navigation", Hints: navigationHelp},
		components.HelpGroup{Title: "General", Hints: generalHelp},
	)
	return groups
}
