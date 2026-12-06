package screens

import "github.com/deepakraj1207/atlas/internal/core"

// AutopilotView is Scheduled Tasks' data, as the root last read it.
type AutopilotView struct {
	Available bool
	Loaded    bool
	Err       string
	Routines  []core.Routine
	Notify    core.NotifySettings
	Log       []core.RunEntry
	Decisions []core.Decision
	Status    core.AutopilotStatus
	Drives    []string
	// Running are the routines running in this ATLAS, by id.
	Running map[string]core.RunProgress
	// Checking is the routine whose preview is being prepared.
	Checking string
}

// LoadAutopilotMsg asks the root to read the routines, log and settings.
type LoadAutopilotMsg struct{}

// SaveRoutinesMsg asks the root to save the routines. Done is the status
// line afterwards.
type SaveRoutinesMsg struct {
	Routines []core.Routine
	Done     string
}

// SaveRoutineNotifyMsg saves the Notifications tab's settings.
type SaveRoutineNotifyMsg struct{ N core.NotifySettings }

// PreviewRunMsg asks the root to check a routine's conditions now and show
// what running it would do. Nothing runs before you confirm.
type PreviewRunMsg struct{ Routine core.Routine }

// RunRoutineMsg runs a routine now. Only sent after a preview.
type RunRoutineMsg struct{ RID string }

// PreviewDecisionMsg shows what a routine prepared, before it runs.
type PreviewDecisionMsg struct{ D core.Decision }

// RunDecisionMsg runs what a routine prepared. Only sent after a preview.
type RunDecisionMsg struct{ ID string }

// DismissDecisionMsg forgets what a routine prepared, without running it.
type DismissDecisionMsg struct{ ID string }

// ClearRoutineLogMsg empties the log. Only sent after a preview.
type ClearRoutineLogMsg struct{}

// SetRoutinesStartupMsg makes the background process start with the PC,
// or not. Only sent after a preview.
type SetRoutinesStartupMsg struct{ On bool }
