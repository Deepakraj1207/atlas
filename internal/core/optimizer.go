package core

import (
	"context"
	"time"
)

// ServiceStart is how a system service starts: StellarHub's three words.
type ServiceStart string

const (
	StartAuto     ServiceStart = "auto"
	StartManual   ServiceStart = "manual"
	StartDisabled ServiceStart = "disabled"
)

// OptService is one entry of Super Optimizer's services list. One entry can
// stand for several system services (Xbox has four).
type OptService struct {
	ID, Name, Desc string
	// Warn is what you give up by changing it.
	Warn string
	// Units are the system services of this entry found on this computer.
	Units   []string
	Running bool
	Start   ServiceStart
	// Delayed: automatic, a little after the system is ready.
	Delayed bool
	// Balanced and Maximum are each profile's start type; "" leaves it.
	Balanced, Maximum ServiceStart
}

// Target is the start type a profile asks for ("" for no change).
func (s OptService) Target(profile string) ServiceStart {
	switch profile {
	case "bal":
		return s.Balanced
	case "max":
		return s.Maximum
	}
	return ""
}

// ServicesReport is the services list as read now.
type ServicesReport struct {
	At    time.Time
	Items []OptService
	// Admin is true when ATLAS can change services from here.
	Admin bool
	// Blocked says why services can't be changed from here, when they can't.
	Blocked string
	// Undo counts the saved changes that can be put back, newest first.
	Undo int
}

// Pending lists the entries a profile would change.
func (r ServicesReport) Pending(profile string) []OptService {
	var out []OptService
	for _, s := range r.Items {
		if t := s.Target(profile); t != "" && t != s.Start {
			out = append(out, s)
		}
	}
	return out
}

// RepairTool is one of Super Optimizer's repairs.
type RepairTool struct {
	ID, Title, Desc string
	// When says when to use it; Duration how long it usually takes.
	When, Duration string
	// Command is what it runs, as shown to the user.
	Command string
	Admin   bool
	Reboot  bool
	// Warn is shown before it runs: what it erases.
	Warn string
	// Blocked says why it can't run from here, when it can't.
	Blocked string
}

// PowerPlan is one power plan (powercfg /list).
type PowerPlan struct {
	GUID, Name string
	Active     bool
}

// BackgroundApp is one app's permission to run in the background:
// "always", "opt" (power optimized) or "never".
type BackgroundApp struct {
	ID, Name, Mode string
}

// PerfState is the performance settings as the system has them now. Every
// one is the system's own setting, read where the system keeps it.
type PerfState struct {
	// AC and DC are the power mode plugged in and on battery: "efficiency",
	// "balanced" or "best". "" when the system has no such setting.
	AC, DC string
	// Plugged is false while running on battery.
	Plugged bool
	// HasBattery is true on laptops.
	HasBattery bool
	// Plans are the power plans; Standby is true with Modern Standby.
	Plans   []PowerPlan
	Standby bool
	// Visual is "auto", "appearance", "performance" or "custom"; "" when
	// the system has no such setting.
	Visual   string
	GameMode *bool
	// HAGS is hardware-accelerated GPU scheduling; nil when not set.
	HAGS       *bool
	Background []BackgroundApp
	Admin      bool
	// Problems lists what couldn't be read.
	Problems []string
}

// OptimizerService is Super Optimizer's Services, Repair and Performance.
// Services and repairs run in the user's terminal, so their own output and
// any password prompt reach the user directly.
type OptimizerService interface {
	Services(ctx context.Context) (ServicesReport, error)
	// ServicesSteps saves how the services are now, then returns the steps
	// that change them. Nothing is changed if the backup can't be saved.
	ServicesSteps(ctx context.Context, changes map[string]ServiceStart) ([]UpdateStep, error)
	// UndoSteps returns the steps that put back a saved change: id (a
	// Settings › Backups row), or the newest when id is "".
	UndoSteps(ctx context.Context, id string) ([]UpdateStep, error)
	Repairs() []RepairTool
	RepairSteps(id string) ([]UpdateStep, error)
	NewJob(steps []UpdateStep) TerminalJob
	// Record reads the services again and records what happened. An undo
	// whose steps all worked drops its backup.
	Record(ctx context.Context, results []StepResult) (string, error)
	Perf(ctx context.Context) (PerfState, error)
	// SetPerf changes one setting ("ac", "dc", "visual", "gameMode",
	// "hags", "plan" or "bg:<app id>") and returns a summary.
	SetPerf(ctx context.Context, key, value string) (string, error)
	// RestorePoint creates a system restore point (Windows).
	RestorePoint(ctx context.Context, name string) error
	// OpenSettings opens one of the system's own settings pages
	// ("ms-settings:powersleep"…). It changes nothing.
	OpenSettings(page string) error
}

// Step actions of Super Optimizer.
const (
	ActionServices = "services"
	ActionUndo     = "undo"
	ActionRepair   = "repair"
)
