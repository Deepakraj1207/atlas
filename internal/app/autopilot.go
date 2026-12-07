package app

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/deepakraj1207/atlas/internal/autopilot"
	"github.com/deepakraj1207/atlas/internal/config"
	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/database"
	"github.com/deepakraj1207/atlas/internal/drivers"
	"github.com/deepakraj1207/atlas/internal/inventory"
	"github.com/deepakraj1207/atlas/internal/junk"
	"github.com/deepakraj1207/atlas/internal/logging"
	"github.com/deepakraj1207/atlas/internal/optimizer"
	"github.com/deepakraj1207/atlas/internal/platform"
	"github.com/deepakraj1207/atlas/internal/profiles"
	"github.com/deepakraj1207/atlas/internal/storage"
	"github.com/deepakraj1207/atlas/internal/sysmon"
	"github.com/deepakraj1207/atlas/internal/updates"
	"github.com/deepakraj1207/atlas/internal/weekly"
)

// selfExe is ATLAS's own program file, links resolved.
func selfExe() string {
	exe, _ := os.Executable()
	if exe != "" {
		if real, err := filepath.EvalSymlinks(exe); err == nil {
			exe = real
		}
	}
	return exe
}

// newAutopilot builds Scheduled Tasks' engine on the given services. It
// has its own monitor so its samples don't disturb Live Monitor's.
func newAutopilot(d autopilot.Deps) *autopilot.Service {
	d.Monitor = sysmon.New(nil)
	return autopilot.New(d)
}

// RunAutopilot is "atlas -autopilot": ATLAS's background process. It runs
// your scheduled tasks until you sign out (or it is stopped), with no
// window. Steps that change the PC are prepared and wait for you in ATLAS.
func RunAutopilot(opts Options) error {
	cfgPath := opts.ConfigPath
	if cfgPath == "" {
		dir, err := platform.ConfigDir()
		if err != nil {
			return fmt.Errorf("find settings folder: %w", err)
		}
		cfgPath = filepath.Join(dir, config.FileName)
	}
	res := config.Load(cfgPath)
	logger := logging.Discard()
	if dir, err := platform.LogDir(); err == nil {
		if l, closeFn, err := logging.Setup(dir, res.Config.Logging.Level); err == nil {
			logger = l
			defer closeFn()
		}
	}
	dataDir, err := platform.DataDir()
	if err != nil {
		return fmt.Errorf("find data folder: %w", err)
	}
	elevated := platform.IsElevated()
	home, _ := os.UserHomeDir()
	var rec core.ActivityRecorder
	var actDB activityReader
	var upd core.UpdateService
	if db, err := database.Open(context.Background(), filepath.Join(dataDir, database.FileName)); err != nil {
		logger.Error("database unavailable for scheduled tasks", "error", err)
	} else {
		defer db.Close()
		rec, actDB = db, db
		inv := inventory.NewService(inventory.DefaultScanners(), db, logger, inventory.DefaultTimeouts())
		upd = updates.NewService(updates.DefaultManagers(elevated), db, logger, updates.DefaultTimeouts()).WithVerifier(inv)
	}
	// A profile with "Calm ATLAS" on (read from its file) holds runs back.
	calm := profiles.New(filepath.Join(dataDir, "profiles"), cfgPath, nil, logger).Calm
	var wk *weekly.Service
	ap := newAutopilot(autopilot.Deps{DataDir: dataDir, Exe: selfExe(), Home: home, Elevated: elevated, Background: true, Calm: calm,
		Junk: junk.New(dataDir, rec, logger), Drivers: drivers.New(dataDir, rec, logger), Storage: storage.New(home, dataDir, rec, logger),
		Optimizer: optimizer.New(dataDir, rec, logger), Updates: upd, Rec: rec, Log: logger,
		OnTick: func(ctx context.Context) { wk.Tick(ctx) }})
	wk = newWeekly(dataDir, ap, actDB, rec, elevated, false, logger)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	logger.Info("scheduled tasks running in the background", "version", opts.Version, "pid", os.Getpid())
	ap.Engine(ctx)
	logger.Info("scheduled tasks stopped", slog.String("why", context.Cause(ctx).Error()))
	return nil
}

// RestoreProfile is "atlas -restore-profile": Windows runs it once at the
// next sign-in when a profile turned the notifications off, so they come
// back even if ATLAS never opens again. It undoes a profile left on and
// says nothing.
func RestoreProfile(opts Options) error {
	cfgPath := opts.ConfigPath
	if cfgPath == "" {
		dir, err := platform.ConfigDir()
		if err != nil {
			return fmt.Errorf("find settings folder: %w", err)
		}
		cfgPath = filepath.Join(dir, config.FileName)
	}
	dataDir, err := platform.DataDir()
	if err != nil {
		return fmt.Errorf("find data folder: %w", err)
	}
	profiles.New(filepath.Join(dataDir, "profiles"), cfgPath, nil, logging.Discard()).RestoreLeftOver(true)
	return nil
}
