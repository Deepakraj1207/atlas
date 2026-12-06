package core

import (
	"context"
	"time"
)

// RemoverProgram is a program Program Remover can uninstall: on Windows an
// entry of the installed-programs list or a Store app (StellarHub's
// programs.py), on Linux a package with the folders it may leave behind.
type RemoverProgram struct {
	ID        string
	Name      string
	Version   string
	Publisher string
	Location  string
	// LocationInferred: the folder was deduced from the icon or the
	// uninstaller because the entry doesn't say.
	LocationInferred bool
	Size             int64
	Date             string
	// Kind is the installer family ("msi", "inno", "nsis", "squirrel"…,
	// "store", "package"); KindLabel names it.
	Kind      string
	KindLabel string
	// Source is "win32", "store" or "package".
	Source string
	Arch   string
	User   bool
	// Protected is set for security software, runtimes, drivers and
	// Windows components: never forced, and searched less deeply.
	Protected     *ProgramProtection
	Broken        bool // its uninstaller is missing
	Orphan        bool // its folder is gone
	NoUninstaller bool
	NoRemove      bool
	CanQuiet      bool
	URL           string
	Icon          string
	// Uninstall and Quiet are the commands the entry gives.
	Uninstall string
	Quiet     string
	MSICode   string
	// Key is the uninstall entry (a registry reference) and KeyName its
	// last part.
	Key     string
	KeyName string
	// Store apps.
	PackageName string
	Family      string
	Package     string
	// Linux packages: the manager and package name.
	Manager   string
	PackageID string
}

// ProgramProtection is why a program needs care (StellarHub's
// classify_program).
type ProgramProtection struct {
	Category string
	Label    string
	// NoForce: only its own uninstaller may remove it.
	NoForce bool
	// ScanLevelMax caps how deep its leftovers are searched.
	ScanLevelMax string
	// Blocked: it can't be uninstalled at all.
	Blocked bool
}

// Leftover is something a program left behind, with how sure ATLAS is that
// it is the program's (0-100) and why.
type Leftover struct {
	ID string
	// Kind is "file", "folder", "regkey", "regvalue", "service", "task",
	// "fwrule" or "envpath".
	Kind    string
	Target  string
	Display string
	Group   string
	Score   int
	Level   string
	Reasons []string
	// Blocked says why it can never be removed; Personal marks the user's
	// own data (never ticked by default).
	Blocked  string
	Personal bool
	Selected bool
	Size     int64
	// FwData is a firewall rule's definition, kept to put it back.
	FwData string
}

// LeftoverScan is what one search found.
type LeftoverScan struct {
	Key            string
	Program        RemoverProgram
	Items          []Leftover
	Level          string
	StillInstalled bool
	TotalSize      int64
	Elapsed        time.Duration
}

// RemoveResult is how removing leftovers went.
type RemoveResult struct {
	OK, Failed, Skipped int
	// Reboot counts files left for the next restart; RebootUnrestorable
	// those deleted then instead of kept.
	Reboot             int
	RebootUnrestorable int
	Freed              int64
	Errors             []string
	Session            string
	RestartRequired    bool
}

// QuarantineSession is one removal kept in the quarantine.
type QuarantineSession struct {
	ID        string
	Program   string
	Publisher string
	Created   time.Time
	// Mode is "quarantine" or "delete" (deleted permanently).
	Mode              string
	Restored          bool
	Count             int
	Size              int64
	Restorable        bool
	PendingRestart    int
	WaitingRestart    bool
	UnrestorableFiles int
	Items             []QuarantineItem
}

// QuarantineItem is one thing a session removed.
type QuarantineItem struct {
	Idx            int
	Kind           string
	Display        string
	Status         string
	Target         string
	Size           int64
	Error          string
	Restorable     bool
	PendingRestart bool
	Unrestorable   int
}

// RestoreResult is how putting things back went.
type RestoreResult struct {
	OK, Failed  int
	Errors      []string
	NeedsReboot bool
}

// WatchTrace is a watched install: what an installer created.
type WatchTrace struct {
	ID      string
	Name    string
	Status  string // "running" or "done"
	Started time.Time
	Stopped time.Time
	Count   int
	Files   int
	Keys    int
	Size    int64
}

// RemoverEvent is a line of Program Remover's history.
type RemoverEvent struct {
	Time   time.Time
	Action string // uninstall, remove, restore, watch, empty, delete_session
	Title  string
	Detail map[string]any
}

// RemoverSettings are Program Remover's settings (StellarHub's DEFAULTS).
type RemoverSettings struct {
	DeleteMode     string   `json:"delete_mode"`     // quarantine | delete
	QuarantineDays int      `json:"quarantine_days"` // 7, 14 or 30
	DefaultLevel   string   `json:"default_level"`   // safe | moderate | advanced
	RestorePoint   bool     `json:"restore_point"`
	QuietDefault   bool     `json:"quiet_default"`
	ShowStore      bool     `json:"show_store"`
	Exclusions     []string `json:"exclusions"`
}

// RemoverInfo is read when Program Remover opens.
type RemoverInfo struct {
	Admin          bool
	Settings       RemoverSettings
	PendingReboot  bool
	Sessions       int
	QuarantineSize int64
	Purged         int
}

// UninstallPrep is what is known before uninstalling.
type UninstallPrep struct {
	Command      string
	QuietCommand string
	HasUninstall bool
	Processes    []string
	Admin        bool
}

// UninstallOptions: Mode is "normal", "quiet" or "forced" (skip a broken
// uninstaller and look for leftovers only).
type UninstallOptions struct {
	Mode         string
	Level        string
	RestorePoint bool
}

// UninstallProgress is one step of an uninstall: Step is "restore",
// "close", "uninstall" or "scan"; Status "running", "done", "warn" or
// "skipped". Stalled is how long the uninstaller has done nothing (0 when
// it moves). In a batch, Index and Total say which program.
type UninstallProgress struct {
	ID      string
	Step    string
	Status  string
	Detail  string
	Stalled int
	Index   int
	Total   int
}

// UninstallRun is how the program's own uninstaller went.
type UninstallRun struct {
	OK              bool
	ExitCode        int
	Seconds         float64
	Processes       int
	Cancelled       bool
	Timeout         bool
	Abandoned       bool
	Retried         bool
	Lingering       []string
	StillRegistered bool
	Command         string
	Quiet           bool
	Error           string
}

// UninstallResult is a whole uninstall: the uninstaller, then the search
// for leftovers (nothing is removed until you choose).
type UninstallResult struct {
	Program         RemoverProgram
	Mode            string
	RestorePoint    string // "created", "skipped" or why not
	Closed          []string
	Run             *UninstallRun
	Scan            *LeftoverScan
	StillRegistered bool
	Cancelled       bool
	Abandoned       bool
	Err             string
}

// RemoverService is Program Remover's engine.
type RemoverService interface {
	Init(ctx context.Context) RemoverInfo
	SaveSettings(RemoverSettings) (RemoverSettings, error)
	// Programs lists what can be uninstalled (Windows; nil elsewhere).
	Programs(ctx context.Context) ([]RemoverProgram, error)
	// Find is the program for a software list entry.
	Find(ctx context.Context, it SoftwareItem) (RemoverProgram, bool)
	Prepare(ctx context.Context, p RemoverProgram) UninstallPrep
	Uninstall(ctx context.Context, p RemoverProgram, opts UninstallOptions, progress func(UninstallProgress)) (UninstallResult, error)
	// BatchUninstall uninstalls several programs in turn (silently where
	// they can), each followed by its leftover search.
	BatchUninstall(ctx context.Context, ps []RemoverProgram, quiet bool, progress func(UninstallProgress)) ([]UninstallResult, error)
	// StopWaiting answers a stalled uninstaller: "stop" stops waiting (it
	// is left open), "windows" opens it with its windows instead.
	StopWaiting(id, action string) bool
	Scan(ctx context.Context, p RemoverProgram, level string, progress func(frac float64, label string)) (LeftoverScan, error)
	Remove(ctx context.Context, scanKey string, ids []string, progress func(frac float64, label string)) (RemoveResult, error)
	ForgetScan(key string)
	Quarantine() []QuarantineSession
	Restore(ctx context.Context, sid string, only []int, progress func(frac float64, label string)) (RestoreResult, error)
	DeleteSession(sid string) error
	EmptyQuarantine() (int, error)
	WatchStart(ctx context.Context, name string) (WatchTrace, error)
	WatchStop(ctx context.Context, id string) (WatchTrace, error)
	WatchCancel(id string) error
	Traces() []WatchTrace
	DeleteTrace(id string) error
	TraceScan(ctx context.Context, id string) (LeftoverScan, error)
	History() []RemoverEvent
	ClearHistory() error
}
