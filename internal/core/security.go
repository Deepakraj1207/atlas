package core

import (
	"context"
	"time"
)

// CheckState is how a security check came out.
type CheckState string

const (
	CheckGood    CheckState = "good"
	CheckWarn    CheckState = "warn"
	CheckBad     CheckState = "bad"
	CheckInfo    CheckState = "info"
	CheckUnknown CheckState = "unknown"
)

// SecurityCheck is one thing about how well the computer is protected,
// in plain words.
type SecurityCheck struct {
	ID    string
	Title string
	State CheckState
	// Summary is the finding, such as "On and up to date".
	Summary string
	// Fix says what to do about it, when something should be done.
	Fix string
	// Detail is technical (Advanced mode).
	Detail string
}

// CapabilityUse is an app that used the camera, microphone or location.
type CapabilityUse struct {
	App        string
	Capability string // "camera", "microphone", "location"
	LastUsed   time.Time
	InUse      bool
}

// Listener is a program waiting for network connections.
type Listener struct {
	Proto   string // "TCP"
	Address string
	Port    int
	PID     int
	Process string
	// Public is true when other computers can reach it (it listens on
	// every address, not only on this computer's own).
	Public bool
}

// Tweak is a setting ATLAS can switch to the private or quieter choice and
// back. Applied means the private/quieter choice is in place.
type Tweak struct {
	ID      string
	Group   string // "privacy" or "ads"
	Title   string
	Explain string
	Applied bool
	// CanChange is false when ATLAS can't change it here; Note says why.
	CanChange bool
	Note      string
	// Where is the setting's technical location (Advanced mode).
	Where string
	// Section is the heading it is listed under.
	Section string
	// Tracking settings are Windows features that share something about
	// you (StellarHub's Tracking tab): Applied means the feature is off.
	Tracking bool
	// Recommend is whether ATLAS recommends the private choice; Weight is
	// what the feature takes off the privacy score while it is on.
	Recommend bool
	Weight    float64
	// Admin is true when changing it needs administrator rights.
	Admin bool
}

// SecurityReport is everything the Security section shows.
type SecurityReport struct {
	At        time.Time
	Checks    []SecurityCheck
	Uses      []CapabilityUse
	Listeners []Listener
	Tweaks    []Tweak
	Problems  []string
}

// BloatApp is a preinstalled app that most people don't need.
type BloatApp struct {
	Name string
	// Package is the full package name used to remove it.
	Package string
	// Family identifies the app across versions.
	Family    string
	Why       string
	CanRemove bool
	Note      string
	// StoreURL reinstalls it.
	StoreURL string
}

// DebloatReport lists what can be removed or turned off.
type DebloatReport struct {
	At       time.Time
	Apps     []BloatApp
	Tweaks   []Tweak // the "ads" group
	Problems []string
	// Supported is false where debloating doesn't apply (Linux).
	Supported bool
}

// SecurityService checks protection and privacy and manages the settings
// and preinstalled apps ATLAS can change safely.
type SecurityService interface {
	// Check reads every check. It only reads.
	Check(ctx context.Context) (SecurityReport, error)
	// Debloat lists preinstalled apps and ad settings. It only reads.
	Debloat(ctx context.Context) (DebloatReport, error)
	// SetTweak applies (or undoes) a tweak, keeping the old value so it can
	// be put back exactly.
	SetTweak(ctx context.Context, t Tweak, apply bool) (string, error)
	// RemoveApp removes a preinstalled app for the current user.
	RemoveApp(ctx context.Context, a BloatApp) (string, error)
	// Autostarts audits what starts by itself. It only reads.
	Autostarts(ctx context.Context) (AutostartReport, error)
	// SetAutostart turns an auto-start off or back on.
	SetAutostart(ctx context.Context, a Autostart, on bool) (string, error)
}

// Driver is one device and the driver it uses.
type Driver struct {
	Device   string
	Class    string
	Provider string
	Version  string
	Date     string // YYYY-MM-DD
	Signed   bool
	// Inf or module is the driver file (Advanced mode).
	File string
}

// DeviceProblem is a device that isn't working, in plain words.
type DeviceProblem struct {
	Device  string
	Class   string
	Code    int
	Problem string
	Fix     string
}

// DriverUpdate is a newer driver offered by Windows Update or fwupd.
type DriverUpdate struct {
	Title    string
	Device   string
	Provider string
	Date     string
	Size     int64
}

// DriverReport is the drivers list and any problems.
type DriverReport struct {
	At       time.Time
	Drivers  []Driver
	Problems []DeviceProblem
	// Unplugged counts devices remembered but not connected.
	Unplugged int
	Notes     []string
}

// DriverUpdates is the result of asking for newer drivers.
type DriverUpdates struct {
	At      time.Time
	Updates []DriverUpdate
	// Source is "Windows Update" or "fwupd".
	Source string
	// HowToInstall says what installing involves.
	HowToInstall string
}

// DriverService lists drivers and looks for newer ones.
type DriverService interface {
	Drivers(ctx context.Context) (DriverReport, error)
	// CheckUpdates asks Windows Update (or fwupd) for newer drivers. It can
	// take a minute. It only reads.
	CheckUpdates(ctx context.Context) (DriverUpdates, error)
	// OpenInstaller opens the system's own place to install driver
	// updates (Windows Update's optional updates). It changes nothing.
	OpenInstaller() error
	// OpenDeviceManager opens Device Manager (Windows) or the system's
	// equivalent. It changes nothing.
	OpenDeviceManager() error
}

// BenchKind identifies one benchmark test.
type BenchKind string

const (
	BenchCPUSingle BenchKind = "cpu1"
	BenchCPUMulti  BenchKind = "cpuN"
	BenchMemory    BenchKind = "mem"
	BenchDisk      BenchKind = "disk"
	BenchDiskIOPS  BenchKind = "iops"
)

// BenchResult is one test's figure and score.
type BenchResult struct {
	Kind  BenchKind
	Title string
	Value float64
	Unit  string // "MB/s", "GB/s", "writes/s"
	Score int
	Err   string
}

// BenchRun is a full set of tests.
type BenchRun struct {
	At      time.Time
	Results []BenchResult
	Score   int
	// Threads is how many processor threads were used for the multi test.
	Threads int
}

// BenchProgress is how far a run has got.
type BenchProgress struct {
	Step, Steps int
	Title       string
}

// StressStatus is the live state of a stress test.
type StressStatus struct {
	Running  bool
	Started  time.Time
	Duration time.Duration
}

// BenchService runs benchmarks and stress tests and keeps their history.
type BenchService interface {
	Run(ctx context.Context, progress func(BenchProgress)) (BenchRun, error)
	History(ctx context.Context) ([]BenchRun, error)
	// Stress keeps every processor thread busy until ctx ends or d passes.
	Stress(ctx context.Context, d time.Duration) error
}

// Device is a camera, microphone, speaker or screen.
type Device struct {
	Kind   string // "camera", "microphone", "speaker", "screen"
	Name   string
	Status string // "Working", "Disabled", "Connected"…
	OK     bool
}

// DeviceService lists devices and plays test sounds.
type DeviceService interface {
	Devices(ctx context.Context) ([]Device, error)
	// PlayTone plays a short tone on the left, right or both speakers.
	PlayTone(ctx context.Context, channel string) error
	// OpenCamera opens the system's camera app, when there is one.
	OpenCamera() error
}

// ScheduleJob is a maintenance task ATLAS can run on its own.
type ScheduleJob string

const (
	JobScan    ScheduleJob = "scan"
	JobUpdates ScheduleJob = "updates"
	JobTidy    ScheduleJob = "tidy"
)

// ScheduledTask is one job and when it runs.
type ScheduledTask struct {
	Job   ScheduleJob
	Title string
	// Every is "daily", "weekly", "monthly", or "" when it isn't scheduled.
	Every   string
	NextRun string
	LastRun string
	// Where is the task's technical name (Advanced mode).
	Where string
}

// ScheduleReport is every ATLAS job and its schedule.
type ScheduleReport struct {
	At        time.Time
	Tasks     []ScheduledTask
	Supported bool
	Note      string
}

// ScheduleService registers ATLAS jobs with the system's own scheduler
// (Task Scheduler, or systemd user timers). The jobs only read and record:
// they never install, update or remove anything.
type ScheduleService interface {
	List(ctx context.Context) (ScheduleReport, error)
	// Set schedules a job ("daily", "weekly", "monthly") or, with "",
	// removes its schedule.
	Set(ctx context.Context, job ScheduleJob, every string) (string, error)
}

// RiskyPorts are services that shouldn't be open to other computers unless
// you mean them to be.
var RiskyPorts = map[int]string{
	21: "FTP", 23: "Telnet", 445: "file sharing", 3389: "Remote Desktop", 5900: "VNC screen sharing",
	3306: "MySQL", 5432: "PostgreSQL", 6379: "Redis", 27017: "MongoDB", 9200: "Elasticsearch", 11211: "Memcached",
}

// PortName is a plain name for a well-known port, or "".
func PortName(port int) string {
	if n, ok := RiskyPorts[port]; ok {
		return n
	}
	switch port {
	case 22:
		return "SSH"
	case 53:
		return "DNS"
	case 80, 8080:
		return "web server"
	case 443, 8443:
		return "secure web server"
	case 135:
		return "Windows RPC"
	case 139:
		return "file sharing (NetBIOS)"
	case 631:
		return "printing"
	case 5357:
		return "network discovery"
	case 7680:
		return "Windows Update sharing"
	case 5040:
		return "Windows connected devices"
	case 11434:
		return "Ollama"
	}
	return ""
}
