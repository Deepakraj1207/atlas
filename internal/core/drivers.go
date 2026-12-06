package core

import (
	"context"
	"strings"
	"time"
)

// Driver Updater: StellarHub's engine (engine/drivers.py). The inventory
// only reads; newer drivers come from Windows Update (fwupd on Linux),
// signed by Microsoft; anything that changes the computer needs ATLAS to
// run as administrator and is previewed and recorded.

// Driver is one connected device and the driver it uses.
type Driver struct {
	ID       string
	Name     string
	Class    string // Windows' class key in capitals (DISPLAY, NET…)
	Provider string
	Version  string
	Date     string // YYYY-MM-DD, as the INF gives it
	// Inbox is a driver that ships with Windows (Microsoft, dated 2006-06-21).
	Inbox    bool
	Inf      string
	Service  string
	HW       string // the most specific hardware id
	Instance string // the device's instance id
	Maker    string
	Status   string // "ok", "off" (disabled) or "err"
	Code     int    // Device Manager's problem code
}

// Age is the driver's age in years, or -1 when it has none (inbox or undated).
func (d Driver) Age(now time.Time) float64 {
	if d.Inbox || d.Date == "" {
		return -1
	}
	t, err := time.Parse("2006-01-02", d.Date)
	if err != nil {
		return -1
	}
	return now.Sub(t).Hours() / 24 / 365.25
}

// DriverClasses are StellarHub's names for Windows' device classes, in its order.
var DriverClasses = []struct{ Key, Name string }{
	{"DISPLAY", "Display adapters"}, {"MEDIA", "Sound, video and game controllers"}, {"AUDIOENDPOINT", "Audio inputs and outputs"},
	{"AUDIOPROCESSINGOBJECT", "Audio effects"}, {"NET", "Network adapters"}, {"BLUETOOTH", "Bluetooth"}, {"SYSTEM", "System devices"},
	{"PROCESSOR", "Processors"}, {"USB", "USB controllers"}, {"USBDEVICE", "USB devices"}, {"HIDCLASS", "Human interface devices"},
	{"KEYBOARD", "Keyboards"}, {"MOUSE", "Mice and pointing devices"}, {"DISKDRIVE", "Disk drives"}, {"SCSIADAPTER", "Storage controllers"},
	{"HDC", "IDE/ATA controllers"}, {"MONITOR", "Monitors"}, {"CAMERA", "Cameras"}, {"IMAGE", "Imaging devices"},
	{"BATTERY", "Batteries"}, {"FIRMWARE", "Firmware"}, {"SECURITYDEVICES", "Security devices"}, {"SOFTWARECOMPONENT", "Software components"},
	{"SOFTWAREDEVICE", "Software devices"}, {"PRINTQUEUE", "Print queues"}, {"PRINTER", "Printers"}, {"COMPUTER", "Computer"},
	{"VOLUME", "Storage volumes"}, {"VOLUMESNAPSHOT", "Volume shadow copies"}, {"EXTENSION", "Driver extensions"}, {"MIDIENDPOINT", "MIDI devices"},
	{"SENSOR", "Sensors"}, {"BIOMETRIC", "Biometric devices"}, {"PORTS", "Ports"}, {"WPD", "Portable devices"}, {"SMARTCARDREADER", "Smart card readers"},
	{"NETSERVICE", "Network services"}, {"NETTRANS", "Network protocols"}, {"NETCLIENT", "Network clients"}, {"LEGACYDRIVER", "Legacy drivers"},
	{"OTHERHARDWARE", "Other devices"}, {"OTHER", "Other devices"}, {"UCM", "USB-C connectors"}, {"DOT4", "Printing"},
}

// DriverClassName is StellarHub's name for a class key ("DISPLAY" → "Display adapters").
func DriverClassName(key string) string {
	k := strings.ToUpper(key)
	if k == "" {
		k = "OTHER"
	}
	for _, c := range DriverClasses {
		if c.Key == k {
			return c.Name
		}
	}
	return key[:1] + strings.ToLower(key[1:])
}

// DriverClassOrder is the class's place in StellarHub's list (unknown ones last).
func DriverClassOrder(key string) int {
	k := strings.ToUpper(key)
	for i, c := range DriverClasses {
		if c.Key == k {
			return i
		}
	}
	return len(DriverClasses)
}

// DeviceProblem is a connected device that isn't working, in plain words.
type DeviceProblem struct {
	Device  string
	Class   string
	ID      string
	Code    int
	Maker   string
	Problem string
}

// GhostDevice is a device Windows remembers but that isn't connected.
type GhostDevice struct {
	Name  string
	Class string
	ID    string
	Last  time.Time // when it was last connected (zero if unknown)
}

// DriverReport is the drivers and the connected devices with problems.
type DriverReport struct {
	At       time.Time
	Drivers  []Driver
	Problems []DeviceProblem
	Notes    []string
}

// DriverProblems is the Problems tab: devices with errors, disabled
// devices and devices that are no longer connected.
type DriverProblems struct {
	At       time.Time
	Errors   []DeviceProblem
	Disabled []DeviceProblem
	Ghosts   []GhostDevice
	// Unsupported says why some of this can't be read on this system.
	Unsupported string
}

// DriverInUse is the driver an offer would replace.
type DriverInUse struct {
	Name, Version, Date, Class, Provider, Instance, Inf, Service string
}

// DriverOffer is a driver Windows Update (or fwupd) offers.
type DriverOffer struct {
	ID     string
	Title  string
	Ver    string
	Date   string
	MB     float64
	Reboot bool
	Class  string
	Maker  string
	Model  string
	HW     string
	// Current is the driver it replaces (nil: new for this PC).
	Current *DriverInUse
	// Present: "yes" (a connected device has that id), "no" (only
	// disconnected ones) or "" (no device found).
	Present     string
	Device      string
	Optional    bool
	Older       bool
	ClassChange bool
	Preselect   bool
	// Err is why its install failed (this session).
	Err string `json:",omitempty"`
}

// Risky is an offer for a device that isn't connected, older than the
// driver in use or of another kind.
func (o DriverOffer) Risky() bool { return o.Present == "no" || o.Older || o.ClassChange }

// DriverSearch is the last search for newer drivers.
type DriverSearch struct {
	At      time.Time // zero: never searched
	Updates []DriverOffer
	// Source is "Windows Update" or "fwupd".
	Source string
}

// DriverSearchProgress is how far a search is.
type DriverSearchProgress struct {
	Frac  float64
	Phase int
	Text  string
}

// RestorePointResult is whether a restore point was created, and why not.
type RestorePointResult struct {
	OK     bool
	Tried  bool
	Reason string // StellarHub's codes: needs_admin, protection_off, service_disabled, policy, failed
	Msg    string
}

// DriverStep is one step of an install: "rp" (the restore point),
// "search" or an offer's id, and its phase (run, done, skip, search,
// none, download, install, error).
type DriverStep struct {
	ID     string
	Phase  string
	Text   string
	OK     bool
	Reboot bool
	Msg    string
	RP     *RestorePointResult
}

// DriverInstalled is one offer's result.
type DriverInstalled struct {
	ID      string
	OK      bool
	Reboot  bool
	Msg     string
	HResult string
}

// DriverInstallResult is the end of an install.
type DriverInstallResult struct {
	Results      []DriverInstalled
	Reboot       bool
	RestorePoint RestorePointResult
	Pending      int
}

// DriverHistoryEntry is one driver Windows Update installed (or failed to).
type DriverHistoryEntry struct {
	Date  time.Time
	Title string
	Name  string
	Class string
	Ver   string
	OK    bool
	Err   string
}

// DriverBackup is a folder of exported drivers.
type DriverBackup struct {
	Path  string
	Count int
	Bytes int64
	Date  time.Time
}

// DriverVersion is a driver package in the driver store that fits a device.
type DriverVersion struct {
	Inf       string
	Version   string
	Date      string
	Installed bool
	Original  string
	// Older is the one to use to go back: a manufacturer package older than the installed one.
	Older bool
}

// OldDriverPackage is a previous version Windows kept after an update.
type OldDriverPackage struct {
	Inf, Name, Provider, Class, Version, Date, Newer, NewerDate string
	MB                                                          float64
	Folder                                                      string
}

// DriverStore is the old copies in the driver store.
type DriverStore struct {
	Supported bool
	Packages  int
	Old       []OldDriverPackage
	MB        float64
	Msg       string
}

// DriverProgress is how far a backup, restore or removal is.
type DriverProgress struct {
	N, Total int
	Text     string
}

// DriverResult is what a change did.
type DriverResult struct {
	OK      bool
	Msg     string
	Reboot  bool
	Path    string
	Count   int
	Bytes   int64
	FreedMB float64
	Failed  []string // what Windows refused
	RP      *RestorePointResult
}

// ErrNeedsAdmin is returned by a change that needs ATLAS to run as administrator.
var ErrNeedsAdmin = errNeedsAdmin{}

type errNeedsAdmin struct{}

func (errNeedsAdmin) Error() string { return "it needs ATLAS to run as administrator" }

// DriverService is the Driver Updater.
type DriverService interface {
	// Drivers lists the connected devices' drivers and problems. It only reads.
	Drivers(ctx context.Context) (DriverReport, error)
	// LastSearch is the saved result of the last search; it asks nothing.
	LastSearch() DriverSearch
	// Search asks Windows Update (or fwupd) for newer drivers. It only reads.
	Search(ctx context.Context, progress func(DriverSearchProgress)) (DriverSearch, error)
	// Install installs offers by id, after a restore point.
	Install(ctx context.Context, ids []string, progress func(DriverStep)) (DriverInstallResult, error)
	// Problems reads the Problems tab. It only reads.
	Problems(ctx context.Context) (DriverProblems, error)
	SetEnabled(ctx context.Context, instance, name string, enable bool) (DriverResult, error)
	RemoveDevice(ctx context.Context, instance, name string) (DriverResult, error)
	// History is what Windows Update installed. It only reads.
	History(ctx context.Context) ([]DriverHistoryEntry, error)
	// Backups lists the saved backups; DefaultBackupDir is where new ones go.
	Backups() []DriverBackup
	DefaultBackupDir() string
	Export(ctx context.Context, folder string, progress func(DriverProgress)) (DriverResult, error)
	RestoreBackup(ctx context.Context, path string, progress func(DriverProgress)) (DriverResult, error)
	// DeleteBackup sends a backup to the Recycle Bin.
	DeleteBackup(ctx context.Context, path string) (DriverResult, error)
	// Versions lists the driver store's packages for a device. It only reads.
	Versions(ctx context.Context, instance string) ([]DriverVersion, error)
	Rollback(ctx context.Context, d Driver, inf string, progress func(string)) (DriverResult, error)
	// Store lists old copies in the driver store. It only reads.
	Store(ctx context.Context, fresh bool) DriverStore
	DeletePackages(ctx context.Context, infs []string, progress func(DriverProgress)) (DriverResult, error)
	// Restart restarts the computer in seconds; CancelRestart stops it.
	Restart(seconds int) error
	CancelRestart() error
	OpenDeviceManager() error
	OpenRestorePoints() error
	OpenFolder(path string) error
	// Capabilities says which tabs work on this system.
	Capabilities() DriverCaps
}

// DriverCaps is what this system's Driver Updater can do.
type DriverCaps struct {
	Install, Problems, Backup, Versions, Store, Toggle bool
	Admin                                              bool
	// Source is "Windows Update" or "fwupd".
	Source string
}
