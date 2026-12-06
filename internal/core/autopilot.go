package core

import (
	"context"
	"time"
)

// Scheduled Tasks (StellarHub's Autopilot, ui/js/modules/autopilot.js and
// engine/autopilot.py): routines made of triggers, conditions and actions,
// a calendar, notification settings and a log of what ran.
//
// Unattended runs never change the PC: a step that would (a cleanup, an
// install, a power plan…) is prepared and waits for you, and runs only
// after you confirm it in ATLAS. Steps that only read run on their own.

// RoutineItem is one trigger, condition or action: its kind and options,
// as StellarHub saves them.
type RoutineItem struct {
	K string         `json:"k"`
	P map[string]any `json:"p,omitempty"`
}

// RoutineAfter is what happens when a step fails and when the routine
// finishes (StellarHub's "Afterwards").
type RoutineAfter struct {
	OnFail      string  `json:"onFail"` // "continue", "stop", "retry"
	Retries     int     `json:"retries"`
	Tomorrow    bool    `json:"tomorrow"` // a failed unattended run tries again tomorrow
	Limit       float64 `json:"limit"`    // minutes
	Report      bool    `json:"report"`
	OkThen      string  `json:"okThen"`   // "none", "routine", "sleep", "off"
	FailThen    string  `json:"failThen"` // "none", "notify", "routine"
	OkRoutine   string  `json:"okRoutine"`
	FailRoutine string  `json:"failRoutine"`
}

// RoutineNotify is when and how one routine notifies.
type RoutineNotify struct {
	When   string `json:"when"` // "always", "decide", "errors", "never"
	Toast  bool   `json:"toast"`
	Tray   bool   `json:"tray"`
	Sound  bool   `json:"sound"`
	Weekly bool   `json:"weekly"`
}

// Routine is one automatic routine.
type Routine struct {
	ID          string        `json:"id"`
	On          bool          `json:"on"`
	Name        string        `json:"name"`
	Color       int           `json:"color"`
	Priority    string        `json:"priority"`    // "normal", "high"
	PausedUntil string        `json:"pausedUntil"` // "2026-12-31" or ""
	Triggers    []RoutineItem `json:"triggers"`
	CondMode    string        `json:"condMode"` // "all", "any"
	Conds       []RoutineItem `json:"conds"`
	Acts        []RoutineItem `json:"acts"`
	After       RoutineAfter  `json:"after"`
	Notify      RoutineNotify `json:"notify"`
}

// NotifySettings are the Notifications tab's settings.
type NotifySettings struct {
	Toast        bool   `json:"toast"`
	Tray         bool   `json:"tray"`
	Sound        bool   `json:"sound"`
	When         string `json:"when"`
	Quiet        bool   `json:"quiet"`
	QFrom        string `json:"qFrom"`
	QTo          string `json:"qTo"`
	NoGame       bool   `json:"noGame"`
	Weekly       bool   `json:"weekly"`
	WeeklyDay    int    `json:"weeklyDay"` // 0 Monday … 6 Sunday
	BatterySaver bool   `json:"batterySaver"`
}

// RunStep is one line of a run: "ok", "warn", "bad", "skip" or "decide"
// (prepared, waiting for you).
type RunStep struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
}

// RunEntry is one run in the log.
type RunEntry struct {
	ID     string    `json:"id"`
	RID    string    `json:"rid"`
	When   time.Time `json:"when"`
	Name   string    `json:"name"`
	Color  int       `json:"color"`
	St     string    `json:"st"` // "ok", "warn", "bad"
	GB     float64   `json:"gb"`
	Upd    int       `json:"upd"`
	Manual bool      `json:"manual"`
	Res    []string  `json:"res"`
	Steps  []RunStep `json:"steps"`
	Secs   int       `json:"secs"`
}

// Decision is a routine's steps that would change the PC, prepared by an
// unattended run and waiting for you.
type Decision struct {
	ID     string        `json:"id"`
	RID    string        `json:"rid"`
	Name   string        `json:"name"`
	When   time.Time     `json:"when"`
	Reason string        `json:"reason"`
	Acts   []RoutineItem `json:"acts"`
}

// RunProgress is a running routine's progress.
type RunProgress struct {
	RID   string
	Step  int
	Total int
	Text  string
}

// AutopilotStatus is how routines run on this PC.
type AutopilotStatus struct {
	// Engine is "here" when this ATLAS runs the routines, "background"
	// when ATLAS's background process does, "other" when another open
	// ATLAS does, "" when nothing does.
	Engine string
	// Startup is true when the background process starts with the PC.
	Startup    bool
	StartupErr string
	// Unavailable are the triggers, conditions and actions this PC can't
	// do, by "t:k", "c:k" or "a:k", with the reason.
	Unavailable map[string]string
}

// CheckResult is a routine evaluated now, without running anything
// (StellarHub's preview).
type CheckResult struct {
	CondsOK bool
	Conds   []CheckLine
	Acts    []CheckLine
}

// CheckLine is one condition or action in a CheckResult.
type CheckLine struct {
	OK      bool
	Text    string
	Changes bool // the action changes the PC: it waits for you when unattended
}

// AutopilotService keeps the routines and runs them.
type AutopilotService interface {
	Routines() ([]Routine, error)
	SaveRoutines([]Routine) error
	Notify() NotifySettings
	SaveNotify(NotifySettings) error
	Log() []RunEntry
	ClearLog() error
	Decisions() []Decision
	// Dismiss forgets a prepared decision without running it.
	Dismiss(id string) error
	// Run runs a routine now, every step included: you asked for it after
	// a preview. RunDecision runs a prepared decision's steps.
	Run(ctx context.Context, rid string, progress func(RunProgress)) (RunEntry, error)
	RunDecision(ctx context.Context, id string, progress func(RunProgress)) (RunEntry, error)
	// Check evaluates a routine now without running anything.
	Check(ctx context.Context, r Routine) CheckResult
	Status() AutopilotStatus
	// Drives are the drives a trigger or action can look at.
	Drives(ctx context.Context) []string
	// SetStartup makes the background process start with the PC, or not.
	SetStartup(ctx context.Context, on bool) error
	// Engine runs routines while ctx lasts, unless another ATLAS already
	// does; it returns at once then.
	Engine(ctx context.Context)
}
