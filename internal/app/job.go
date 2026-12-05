package app

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"time"

	"github.com/deepakraj1207/atlas/internal/cleanup"
	"github.com/deepakraj1207/atlas/internal/config"
	"github.com/deepakraj1207/atlas/internal/database"
	"github.com/deepakraj1207/atlas/internal/inventory"
	"github.com/deepakraj1207/atlas/internal/logging"
	"github.com/deepakraj1207/atlas/internal/platform"
	"github.com/deepakraj1207/atlas/internal/schedule"
	"github.com/deepakraj1207/atlas/internal/updates"
)

// RunJob runs one maintenance job without the interface, for the system's
// scheduler ("atlas -run scan"). Jobs only read and record: what they find
// waits in ATLAS and in Activity History.
func RunJob(opts Options, name string, out io.Writer) error {
	job, ok := schedule.JobByName(name)
	if !ok {
		return fmt.Errorf("unknown job %q (use scan, updates or tidy)", name)
	}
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
	dir, err := platform.DataDir()
	if err != nil {
		return fmt.Errorf("find data folder: %w", err)
	}
	db, err := database.Open(context.Background(), filepath.Join(dir, database.FileName))
	if err != nil {
		return fmt.Errorf("open the database: %w", err)
	}
	defer db.Close()
	logger.Info("scheduled job starting", "job", name, "version", opts.Version)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	elevated := platform.IsElevated()
	inv := inventory.NewService(inventory.DefaultScanners(), db, logger, inventory.DefaultTimeouts())
	var line string
	switch job.Job {
	case "scan":
		r, err := inv.Scan(ctx, nil)
		if err != nil {
			return err
		}
		apps, comps := r.Counts()
		line = fmt.Sprintf("Found %d apps and %d components.", apps, comps)
	case "updates":
		upd := updates.NewService(updates.DefaultManagers(elevated), db, logger, updates.DefaultTimeouts()).WithVerifier(inv)
		r, err := upd.Check(ctx, nil)
		if err != nil {
			return err
		}
		line = fmt.Sprintf("Found %d updates. Nothing was installed.", len(r.Updates))
	case "tidy":
		cfg := cleanup.DefaultConfig(elevated)
		cfg.Verifier = inv
		r, err := cleanup.NewService(cfg, db, logger).FindTidyUps(ctx, nil)
		if err != nil {
			return err
		}
		line = fmt.Sprintf("Found %d things to tidy. Nothing was removed.", len(r.Steps))
	}
	logger.Info("scheduled job finished", "job", name, "result", line)
	fmt.Fprintln(out, job.Title+": "+line)
	return nil
}
