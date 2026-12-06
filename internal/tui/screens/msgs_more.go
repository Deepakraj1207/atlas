package screens

import (
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

// Security section.

// RefreshSecurityMsg asks the root to run the security checks again.
type RefreshSecurityMsg struct{}

// RefreshDebloatMsg asks the root to list preinstalled apps again.
type RefreshDebloatMsg struct{}

// SetTweakMsg applies or undoes a privacy or ad setting. Only sent after a
// preview.
type SetTweakMsg struct {
	Tweak core.Tweak
	Apply bool
}

// RemoveAppMsg removes a preinstalled app. Only sent after a preview.
type RemoveAppMsg struct{ App core.BloatApp }

// SetTweaksMsg turns off several tracking settings at once ("Fix what is
// safe" on the Privacy & Security overview). Only sent after a preview.
type SetTweaksMsg struct{ Tweaks []core.Tweak }

// RefreshAutostartsMsg asks the root to audit the auto-starts again.
type RefreshAutostartsMsg struct{}

// SetAutostartMsg turns an auto-start off or back on. Only sent after a
// preview.
type SetAutostartMsg struct {
	Item core.Autostart
	On   bool
}

// System › Drivers.

// RefreshDriversMsg asks the root to read the drivers again.
type RefreshDriversMsg struct{}

// Driver Updater.
type (
	// SearchDriversMsg asks Windows Update (or fwupd) for new drivers.
	SearchDriversMsg struct{}
	// CancelDriverSearchMsg stops the search.
	CancelDriverSearchMsg struct{}
	// InstallDriversMsg installs offers.
	InstallDriversMsg struct{ Offers []core.DriverOffer }
	// CloseDriverInstallMsg dismisses an install's summary.
	CloseDriverInstallMsg struct{}
	// LoadDriverProblemsMsg checks the devices again.
	LoadDriverProblemsMsg struct{}
	// SetDeviceEnabledMsg enables or disables a device.
	SetDeviceEnabledMsg struct {
		Instance, Name string
		Enable         bool
	}
	// RemoveDevicesMsg makes Windows forget disconnected devices.
	RemoveDevicesMsg struct{ Devices []core.GhostDevice }
	// LoadDriverVersionsMsg reads the versions kept for a device.
	LoadDriverVersionsMsg struct{ Instance string }
	// RollbackDriverMsg goes back to a version kept in the driver store.
	RollbackDriverMsg struct {
		Driver core.Driver
		Inf    string
	}
	// BackupDriversMsg exports the manufacturer drivers.
	BackupDriversMsg struct{ Folder string }
	// RestoreDriverBackupMsg reinstalls a backup.
	RestoreDriverBackupMsg struct{ Backup core.DriverBackup }
	// DeleteDriverBackupMsg sends a backup to the Recycle Bin.
	DeleteDriverBackupMsg struct{ Backup core.DriverBackup }
	// DeleteDriverPackagesMsg removes old copies from the driver store.
	DeleteDriverPackagesMsg struct{ Infs []string }
	// RestartForDriversMsg restarts the PC in a minute; CancelRestartMsg stops it.
	RestartForDriversMsg struct{}
	CancelRestartMsg     struct{}
	// OpenDeviceManagerMsg, OpenRestorePointsMsg and OpenDriverFolderMsg open
	// the system's own windows.
	OpenDeviceManagerMsg struct{}
	OpenRestorePointsMsg struct{}
	OpenDriverFolderMsg  struct{ Path string }
)

// Benchmark Testing.

// StartBenchMsg runs a test. The full run, the disk, network and stress
// tests are only sent after a preview.
type StartBenchMsg struct{ Req core.BenchRequest }

// CancelBenchMsg stops the running test.
type CancelBenchMsg struct{}

// DeleteBenchRunMsg removes one run from the history. Only sent after a
// preview.
type DeleteBenchRunMsg struct{ ID string }

// ClearBenchMsg empties the history. Only sent after a preview.
type ClearBenchMsg struct{}

// System › Devices.

// RefreshDevicesMsg asks the root to list devices again.
type RefreshDevicesMsg struct{}

// PlayToneMsg plays a test tone on "left", "right" or "both" speakers.
type PlayToneMsg struct{ Channel string }

// OpenCameraMsg opens the camera app.
type OpenCameraMsg struct{}

// System › Schedule.

// RefreshScheduleMsg asks the root to read the schedule again.
type RefreshScheduleMsg struct{}

// SetScheduleMsg schedules a job ("daily", "weekly", "monthly") or removes
// its schedule (""). Only sent after a preview.
type SetScheduleMsg struct {
	Job   core.ScheduleJob
	Every string
}

// BenchRunView is the live state of a running test.
type BenchRunView struct {
	Req        core.BenchRequest
	Started    time.Time
	Progress   core.BenchProgress
	Cancelling bool
	// Rates are the live figure's recent values, for the chart; Series a
	// stress test's readings.
	Rates  []float64
	Series []core.StressSample
}

// FullScreener screens can take over the whole terminal, for example to
// fill it with one colour for a screen test. ok is false otherwise.
type FullScreener interface {
	FullScreen(width, height int) (view string, ok bool)
}

// Super Optimizer.

// RefreshServicesMsg reads the services again.
type RefreshServicesMsg struct{}

// ApplyServicesMsg changes how services start. Only sent after a preview.
type ApplyServicesMsg struct{ Changes map[string]core.ServiceStart }

// UndoServicesMsg puts back the newest saved change. Only sent after a
// preview.
type UndoServicesMsg struct{}

// RunRepairMsg runs a repair in the terminal. Only sent after a preview.
type RunRepairMsg struct{ ID string }

// RefreshPerfMsg reads the performance settings again.
type RefreshPerfMsg struct{}

// SetPerfMsg changes one performance setting. Only sent after a preview.
type SetPerfMsg struct{ Key, Value string }

// OpenSettingsMsg opens a page of the system's own Settings.
type OpenSettingsMsg struct{ Page string }

// RefreshJunkMsg measures the cleanup categories again.
type RefreshJunkMsg struct{}

// SetJunkOptionsMsg saves the cleanup choices and measures again; Note is
// said once they are saved.
type SetJunkOptionsMsg struct {
	Options core.JunkOptions
	Note    string
}

// CleanJunkMsg deletes the chosen categories (confirmed in a preview).
type CleanJunkMsg struct {
	IDs, Skip []string
}

// CancelCleanMsg stops a running cleanup between files.
type CancelCleanMsg struct{}

// AnalyzeOptimizerMsg measures every area of the Overview. Read-only.
type AnalyzeOptimizerMsg struct{}

// RunOptimizeMsg runs "Optimize everything" with the chosen steps.
type RunOptimizeMsg struct{ Steps []string }

// UndoOptimizeMsg puts back what the last "Optimize everything" changed.
type UndoOptimizeMsg struct{}

// ScanRegistryMsg asks for the registry to be checked for broken entries.
type ScanRegistryMsg struct{}

// FixRegistryMsg backs up and deletes these registry entries.
type FixRegistryMsg struct{ IDs []string }

// UndoRegistryMsg puts a registry backup back.
type UndoRegistryMsg struct{ Backup string }

// SetRegistryCleanerMsg turns StellarHub's opt-in registry cleaner on or off.
type SetRegistryCleanerMsg struct{ On bool }

// Live Monitor.
type (
	// ReadHardwareMsg reads the hardware details again.
	ReadHardwareMsg struct{}
	// ReadHealthMsg reads the devices and the system's log again.
	ReadHealthMsg struct{}
)
