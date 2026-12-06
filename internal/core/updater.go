package core

import (
	"context"
	"time"
)

// Program Updater (StellarHub's updater.py and updater.js): what can be
// updated on this PC and a queue that installs it.

// UpdItem is one update. Kind says what installs it: "winget", "wu"
// (Windows Update), "defender", "pip" or "npm". Cat is the Overview group:
// "security", "apps", "windows", "store", "runtimes" or "dev".
type UpdItem struct {
	ID   string
	Kind string
	Cat  string
	Name string
	Pub  string
	From string
	To   string
	// WID is the winget ID; UID the Windows Update identity.
	WID    string
	UID    string
	Source string
	KB     string
	// MB is the download size, or -1 when it isn't known.
	MB     float64
	Admin  bool
	Reboot bool
	// Optional updates are listed but never in "Update all" or the count:
	// Windows' optional ones, and apps whose installed version winget
	// can't read (updating them reinstalls the latest one).
	Optional       bool
	UnknownVersion bool
	Pinned         bool
	Notes          []string
	// Pkgs are the pip or npm packages a "pip" or "npm" item updates.
	Pkgs []string
}

// UpdOther is something installed that has nothing to update, or that
// winget can't update.
type UpdOther struct {
	Name string
	Ver  string
	Pub  string
	URL  string
	ID   string
}

// AppsScan is winget's answer: what it can update, and what is installed
// outside it.
type AppsScan struct {
	Winget bool
	// Failed is "offline" when winget answered nothing usable: never shown
	// as "up to date".
	Failed     string
	Items      []UpdItem
	Unknown    []UpdOther
	StoreOK    []UpdOther
	RuntimesOK []UpdOther
	DevOK      []UpdOther
	Pins       map[string]string
	At         time.Time
}

// WUHistory is one line of Windows Update's history.
type WUHistory struct {
	Title string
	Date  time.Time
	OK    bool
	Code  string
}

// DefenderState is whether Defender protects the PC, and its signatures.
type DefenderState struct {
	On      bool
	Mode    string
	Sig     string
	SigDate time.Time
	Others  []string
}

// WinScan is a Windows Update search with its history, pause and restart.
type WinScan struct {
	Updates  []UpdItem
	History  []WUHistory
	Reboot   bool
	Pause    time.Time
	Defender DefenderState
	Build    string
	Version  string
	Product  string
	Admin    bool
	// Maker and BIOS are the PC's manufacturer and BIOS version, for the
	// Components tab.
	Maker string
	BIOS  string
	At    time.Time
}

// DevPkg is an outdated pip or npm package.
type DevPkg struct{ Name, From, To string }

// DevScan is the development tools: pip and npm packages and versions.
type DevScan struct {
	Python   string
	Pip      []DevPkg
	PipError string
	Node     string
	Npm      []DevPkg
	NpmError string
	Git      string
	Tools    [][2]string
	At       time.Time
}

// UpdNotes are the release notes a publisher gives winget.
type UpdNotes struct {
	Notes []string
	URL   string
}

// UpdFailInfo says why an install failed, in plain words, with the codes
// for the details.
type UpdFailInfo struct {
	Msg         string
	Hint        string
	Code        string
	ICode       string
	Step        string
	Held        string
	Log         string
	Interactive bool
}

// UpdProgress is an install's progress: St is "down" or "inst"; Wait is
// set while Windows is busy with another installation.
type UpdProgress struct {
	St   string
	P    float64
	MB   float64
	Wait bool
	Line string
}

// UpdResult is how an install ended: St is "done", "fail", "admin" or
// "cancel".
type UpdResult struct {
	St     string
	Msg    string
	Reboot bool
	Info   *UpdFailInfo
}

// StoreAuto is whether the Store updates apps on its own.
type StoreAuto struct {
	On     bool
	Policy bool
}

// UpdSchedule is the Schedule tab (StellarHub's updSchedule setting).
type UpdSchedule struct {
	On         bool            `json:"on"`
	Freq       string          `json:"freq"` // "day", "week", "month"
	Day        int             `json:"day"`  // 0 is Monday
	From       int             `json:"from"`
	To         int             `json:"to"`
	Plugged    bool            `json:"plugged"`
	NoGame     bool            `json:"noGame"`
	Restore    bool            `json:"restore"`
	IdleReboot bool            `json:"idleReboot"`
	Inc        map[string]bool `json:"inc"`
	Exclude    []string        `json:"exclude"`
}

// DefaultUpdSchedule is StellarHub's SCHED_DEF.
func DefaultUpdSchedule() UpdSchedule {
	return UpdSchedule{Freq: "week", Day: 6, From: 3, To: 5, Plugged: true, NoGame: true, Restore: true, IdleReboot: true,
		Inc: map[string]bool{"apps": true, "windows": true, "store": true, "runtimes": false, "dev": false}}
}

// UpdaterStatus is what this PC can do.
type UpdaterStatus struct {
	Admin   bool
	Winget  bool
	Windows bool
}

// UpdaterCache is the last results kept from an earlier check.
type UpdaterCache struct {
	Apps *AppsScan
	Win  *WinScan
	Dev  *DevScan
}

// UpdaterService is Program Updater's engine.
type UpdaterService interface {
	Status(ctx context.Context) UpdaterStatus
	Cached() UpdaterCache
	ScanApps(ctx context.Context, progress func(float64, string)) (AppsScan, error)
	ScanWindows(ctx context.Context, progress func(float64, string)) (WinScan, error)
	ScanDev(ctx context.Context, progress func(float64, string)) (DevScan, error)
	Notes(ctx context.Context, wid string) (UpdNotes, error)
	Pin(ctx context.Context, wid string) error
	Unpin(ctx context.Context, wid string) error
	Ignored() map[string]string
	Ignore(id, version string) error
	Unignore(id string) error
	SetPause(ctx context.Context, weeks int) (time.Time, error)
	StoreAuto(ctx context.Context) (StoreAuto, error)
	SetStoreAuto(ctx context.Context, on bool) (StoreAuto, error)
	// Install installs one update; interactive opens the installer's own
	// windows (after a silent run failed).
	Install(ctx context.Context, it UpdItem, interactive bool, report func(UpdProgress)) UpdResult
	Schedule() UpdSchedule
	SaveSchedule(UpdSchedule) error
}
