package core

import (
	"context"
	"time"
)

// CPUStats is the processor's load in one sample.
type CPUStats struct {
	// Name is the processor model, such as "AMD Ryzen 7 7840U"; empty if
	// unknown.
	Name string
	// Threads is the number of logical processors.
	Threads int
	// MHz is the current clock speed (on Windows, the rated clock scaled
	// by the processor's performance counter, as Task Manager shows it; the
	// rated clock when that counter is missing); 0 if unknown.
	MHz int
	// Percent is the share of time spent working since the previous
	// sample, 0–100. PerCore has one entry per logical processor.
	Percent float64
	PerCore []float64
}

// MemStats is physical memory and swap (page file) in bytes.
type MemStats struct {
	Total, Used         uint64
	SwapTotal, SwapUsed uint64
	// Cached is file data kept in memory, given back when programs need
	// it. Committed is memory promised to programs, CommitLimit how much
	// can be (memory plus page file or swap). Paged and NonPaged are the
	// Windows kernel's pools. Zero when not reported.
	Cached, Committed, CommitLimit uint64
	Paged, NonPaged                uint64
}

// DiskIO is how fast all the physical disks together read and write.
type DiskIO struct {
	// Known is false when the system doesn't report it.
	Known               bool
	ReadRate, WriteRate float64 // bytes per second
}

// GPUStats is one graphics processor.
type GPUStats struct {
	Name string
	// Integrated is true for graphics built into the processor.
	Integrated bool
	// Busy is the usage, 0–100, when BusyKnown.
	Busy      float64
	BusyKnown bool
	// VRAMUsed and VRAMTotal are its own memory, in bytes; 0 if unknown.
	VRAMUsed, VRAMTotal uint64
	// Celsius is its temperature; 0 if not reported.
	Celsius float64
	// Driver is the driver's name or version, if known.
	Driver string
}

// DiskStats is one mounted drive or file system.
type DiskStats struct {
	// Mount is "C:" or "/home". Label is the volume name, if any.
	Mount, Label, FS string
	Total, Free      uint64
}

// Used is the space in use.
func (d DiskStats) Used() uint64 {
	if d.Free > d.Total {
		return 0
	}
	return d.Total - d.Free
}

// NetStats is traffic over every network connection except loopback.
type NetStats struct {
	// RxRate and TxRate are bytes per second since the previous sample.
	RxRate, TxRate float64
	// RxTotal and TxTotal are bytes since the computer started.
	RxTotal, TxTotal uint64
	// Interfaces names the connections that are up.
	Interfaces []string
}

// BatteryStats is the battery's charge, when there is one.
type BatteryStats struct {
	Percent int
	// Charging is true while it charges; Plugged while on mains power.
	Charging, Plugged bool
	// Remaining is the estimated time left on battery; 0 if unknown.
	Remaining time.Duration
}

// ProcessStats is one running program.
type ProcessStats struct {
	PID  int
	Name string
	// CPU is the share of the whole processor used since the previous
	// sample, 0–100.
	CPU float64
	// Mem is the physical memory it uses (working set / resident), bytes.
	Mem uint64
}

// TempStats is one temperature sensor.
type TempStats struct {
	Label   string
	Celsius float64
}

// SystemSnapshot is one sample of the computer's live state. Fields that
// can't be read are left empty; the UI then leaves them out.
type SystemSnapshot struct {
	At       time.Time
	Uptime   time.Duration
	CPU      CPUStats
	Mem      MemStats
	Disks    []DiskStats
	Net      NetStats
	Battery  *BatteryStats
	Temps    []TempStats
	DiskIO   DiskIO
	GPUs     []GPUStats
	Procs    []ProcessStats // every process, unsorted
	ProcsErr string         // why processes couldn't be read
	// Warm is false for the first sample, whose rates and percentages
	// have nothing to compare with yet.
	Warm bool
}

// MonitorService samples the computer's live state.
type MonitorService interface {
	// Sample reads the current state. It only reads.
	Sample(ctx context.Context) (SystemSnapshot, error)
	// EndProcess asks a program to stop (Linux) or ends it (Windows). It
	// refuses ATLAS itself and checks the process is still the one named.
	EndProcess(ctx context.Context, p ProcessStats) (string, error)
}

// StorageNode is one folder in a storage scan. Files aren't kept, only
// totals, except the largest ones (see StorageScan.Largest).
type StorageNode struct {
	Name     string
	Path     string
	Size     int64 // bytes, this folder and everything in it
	Files    int64 // files, this folder and everything in it
	Children []*StorageNode
	Parent   *StorageNode `json:"-"`
	// Own is the size of the files directly in this folder.
	Own int64
	// Denied is true when this folder couldn't be read.
	Denied bool
}

// StorageFile is one large file found by a scan.
type StorageFile struct {
	Path string
	Size int64
	Mod  time.Time
}

// StorageScan is the result of looking through a folder.
type StorageScan struct {
	Root    *StorageNode
	Largest []StorageFile // biggest first
	Started time.Time
	Took    time.Duration
	// Skipped counts folders that couldn't be read.
	Skipped int
	// Cancelled is true when the scan was stopped early; the sizes are
	// then too small.
	Cancelled bool
	// DiskTotal and DiskFree describe the drive the root is on.
	DiskTotal, DiskFree uint64
}

// StoragePlace is somewhere worth scanning: a drive or the home folder.
type StoragePlace struct {
	Label       string
	Path        string
	Total, Free uint64
}

// StorageProgress is how far a running scan has got.
type StorageProgress struct {
	Files, Folders int64
	Bytes          int64
	Current        string
}

// StorageService looks at what takes up disk space. It only reads.
type StorageService interface {
	Places(ctx context.Context) []StoragePlace
	// Scan walks root. progress, if set, is called from time to time from
	// another goroutine. Cancelling ctx stops the scan and returns what was
	// found so far with Cancelled set.
	Scan(ctx context.Context, root string, progress func(StorageProgress)) (*StorageScan, error)
	// Reveal opens a folder in the file manager. It changes nothing.
	Reveal(path string) error
}

// StartupItem is one program set to start when you sign in.
type StartupItem struct {
	ID      string
	Name    string
	Command string
	// Where is a plain description, such as "Your Startup folder" or
	// "Registry: all users".
	Where string
	// Path is the file or registry key it is set in.
	Path    string
	Enabled bool
	// AllUsers is true when it starts for everyone on this computer.
	AllUsers  bool
	CanToggle bool
	// Note explains why it can't be changed, when it can't.
	Note string
	// Kind and Key identify it to the service ("run", "folder",
	// "autostart"…); opaque to the UI.
	Kind, Key string
}

// StartupReport is every startup item found.
type StartupReport struct {
	At    time.Time
	Items []StartupItem
	// Problems lists places that couldn't be read.
	Problems []string
}

// StartupService lists and switches startup programs.
type StartupService interface {
	ListStartup(ctx context.Context) (StartupReport, error)
	// SetStartupEnabled turns an item on or off the same way the system's
	// own settings do, so it can be turned back on there too.
	SetStartupEnabled(ctx context.Context, item StartupItem, on bool) (string, error)
}
