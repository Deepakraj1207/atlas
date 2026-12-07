package core

import (
	"context"
	"time"
)

// RestorePoint is one Windows restore point.
type RestorePoint struct {
	Seq  int
	Desc string
	// Type is Windows' RestorePointType (0 program installed, 1 removed,
	// 6 restore, 7 automatic, 10 driver, 12 settings, 13 cancelled).
	Type int
	At   time.Time
	// Shadow is the shadow copy Windows made for exactly this point, or ""
	// when that can't be told for sure.
	Shadow string
}

// ProtectedDrive is one fixed drive and its System Protection.
type ProtectedDrive struct {
	Drive  string
	System bool
	Total  int64
	// Enabled is nil when it can't be read (normal mode).
	Enabled *bool
	// Used and Max are the space for restore points; -1 unknown, Max 0 no limit.
	Used, Max int64
	// MaxPct is Max as a share of the drive; -1 unknown.
	MaxPct float64
}

// BackupStatus is Settings › Backups' System Protection and restore points
// (StellarHub's engine/backups.py status).
type BackupStatus struct {
	// Supported is false where there are no restore points (Linux).
	Supported   bool
	Admin       bool
	SystemDrive string
	// Services is VSS, swprv… → auto, manual, disabled…; missing: not installed.
	Services map[string]string
	Policy   bool
	// Points is nil when they can't be read (normal mode); newest first.
	Points []RestorePoint
	Drives []ProtectedDrive
	// Error is Windows' answer when it didn't list the points.
	Error string
}

// ServicesOff lists the services restore points need that are disabled.
func (s BackupStatus) ServicesOff() []string {
	var out []string
	for _, n := range []string{"VSS", "swprv", "srservice"} {
		if s.Services[n] == "disabled" {
			out = append(out, n)
		}
	}
	return out
}

// SystemDriveRow is the system drive's row, or nil.
func (s BackupStatus) SystemDriveRow() *ProtectedDrive {
	for i := range s.Drives {
		if s.Drives[i].System {
			return &s.Drives[i]
		}
	}
	return nil
}

// BackupResult is the end of a System Protection change or a deletion.
type BackupResult struct {
	OK     bool
	Reason string // needs_admin, policy, service_disabled, failed
	Msg    string
}

// Kinds of ATLAS's own backups.
const (
	OwnOptRegistry = "opt-registry"
	OwnOptServices = "opt-services"
	OwnDriver      = "driver"
	OwnQuarantine  = "quarantine"
)

// OwnBackup is one copy ATLAS saved before changing something.
type OwnBackup struct {
	// ID is "<kind>|<backup id>" (driver: its folder).
	ID   string
	Kind string
	// BID is the backup's own id (a registry backup's folder name, a
	// services backup's file name without .json, a quarantine session).
	BID     string
	Program string
	Path    string
	At      time.Time
	Size    int64
	Count   int
	Sample  []string
	// Restorable and Restored are a quarantine session's.
	Restorable, Restored bool
}

// OwnBackups are ATLAS's own backups, by module.
type OwnBackups struct {
	Optimizer  []OwnBackup
	Drivers    []OwnBackup
	Quarantine []OwnBackup
}

// All is every backup, in the order shown.
func (o OwnBackups) All() []OwnBackup {
	out := append([]OwnBackup{}, o.Optimizer...)
	out = append(out, o.Drivers...)
	return append(out, o.Quarantine...)
}

// BackupsService is Settings › Backups and restore: Windows restore points
// and System Protection, and ATLAS's own backups in one place. Nothing
// here deletes more than the single item it is given.
type BackupsService interface {
	Status(ctx context.Context, progress func(float64, string)) BackupStatus
	// CreatePoint makes a restore point now, even if one was made in the
	// last 24 hours.
	CreatePoint(ctx context.Context, name string, progress func(float64, string)) RestorePointResult
	// Protect turns System Protection on for a drive, or changes its space.
	Protect(ctx context.Context, drive string, pct int, progress func(float64, string)) BackupResult
	// DeletePoint deletes ONE restore point. shadow is the one listed with
	// it: if the list changed since, nothing is deleted.
	DeletePoint(ctx context.Context, seq int, shadow string, progress func(float64, string)) BackupResult
	Own() OwnBackups
	// DeleteOwn sends backups to the Recycle Bin. Only ids from the current
	// listing are accepted, never quarantine sessions.
	DeleteOwn(ctx context.Context, ids []string, progress func(float64, string)) (done, failed []string)
	// OpenPath shows a backup in the file manager (only inside ATLAS's
	// backup folders).
	OpenPath(path string) error
}

// RestoreReasonText is a restore point reason code in words (StellarHub's
// reason_text).
func RestoreReasonText(reason, detail, drive string) string {
	if drive == "" {
		drive = "C:"
	}
	switch reason {
	case "created":
		return "Restore point created."
	case "needs_admin":
		return "Creating a restore point needs administrator rights."
	case "protection_off":
		return "System Protection is turned off for drive " + drive + ", so Windows cannot create restore points."
	case "service_disabled":
		return "The Volume Shadow Copy service is disabled, and restore points depend on it."
	case "policy":
		return "Restore points are turned off by a policy on this PC."
	}
	if detail != "" {
		return "Windows could not create it: " + detail
	}
	return "Windows did not create a new restore point and gave no reason."
}
