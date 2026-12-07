// Package app is the composition root: it resolves paths, loads
// configuration, starts logging and runs the TUI.
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/deepakraj1207/atlas/internal/ai"
	"github.com/deepakraj1207/atlas/internal/aitools"
	"github.com/deepakraj1207/atlas/internal/analysis"
	"github.com/deepakraj1207/atlas/internal/autopilot"
	"github.com/deepakraj1207/atlas/internal/backups"
	"github.com/deepakraj1207/atlas/internal/bench"
	"github.com/deepakraj1207/atlas/internal/cleanup"
	"github.com/deepakraj1207/atlas/internal/config"
	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/database"
	"github.com/deepakraj1207/atlas/internal/discover"
	"github.com/deepakraj1207/atlas/internal/drivers"
	"github.com/deepakraj1207/atlas/internal/hangar"
	"github.com/deepakraj1207/atlas/internal/hwinfo"
	"github.com/deepakraj1207/atlas/internal/inventory"
	"github.com/deepakraj1207/atlas/internal/junk"
	"github.com/deepakraj1207/atlas/internal/logging"
	"github.com/deepakraj1207/atlas/internal/optimizer"
	"github.com/deepakraj1207/atlas/internal/pcinfo"
	"github.com/deepakraj1207/atlas/internal/platform"
	"github.com/deepakraj1207/atlas/internal/profiles"
	"github.com/deepakraj1207/atlas/internal/regclean"
	"github.com/deepakraj1207/atlas/internal/remover"
	"github.com/deepakraj1207/atlas/internal/routines"
	"github.com/deepakraj1207/atlas/internal/schedule"
	"github.com/deepakraj1207/atlas/internal/security"
	"github.com/deepakraj1207/atlas/internal/startup"
	"github.com/deepakraj1207/atlas/internal/storage"
	"github.com/deepakraj1207/atlas/internal/sysmon"
	"github.com/deepakraj1207/atlas/internal/tester"
	"github.com/deepakraj1207/atlas/internal/tui"
	"github.com/deepakraj1207/atlas/internal/updater"
	"github.com/deepakraj1207/atlas/internal/updates"
	"github.com/deepakraj1207/atlas/internal/weekly"
)

// Options come from the command line.
type Options struct {
	// ConfigPath overrides the default settings file location.
	ConfigPath string
	Version    string
}

// Run starts ATLAS and blocks until the user quits.
func Run(opts Options) error {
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
	logPath := ""
	logErr := ""
	if dir, err := platform.LogDir(); err != nil {
		logErr = err.Error()
	} else {
		logPath = filepath.Join(dir, logging.FileName)
		l, closeFn, err := logging.Setup(dir, res.Config.Logging.Level)
		if err != nil {
			logErr = err.Error()
		} else {
			logger = l
			defer closeFn()
		}
	}

	logger.Info("atlas starting",
		"version", opts.Version,
		"os", runtime.GOOS,
		"arch", runtime.GOARCH,
		"config", cfgPath,
		"config_found", res.Found,
		"mode", string(res.Config.UI.Mode),
		"theme", string(res.Config.UI.Theme),
	)
	if res.Err != nil {
		logger.Warn("settings file problem", "error", res.Err.Details, "malformed", res.Err.Malformed)
	}
	for _, w := range res.Warnings {
		logger.Warn("settings warning", "warning", w)
	}
	// The database is optional: if it cannot be opened, ATLAS still starts
	// and explains in Settings why scanning is off.
	var inv core.InventoryService
	var upd core.UpdateService
	var ana core.AnalysisService
	var cln core.CleanupService
	var dsc core.DiscoverService
	var rec core.ActivityRecorder
	var actDB activityReader
	elevated := platform.IsElevated()
	dbPath, storeErr := "", ""
	if dir, err := platform.DataDir(); err != nil {
		storeErr = "find data folder: " + err.Error()
	} else {
		dbPath = filepath.Join(dir, database.FileName)
		db, err := database.Open(context.Background(), dbPath)
		if err != nil {
			storeErr = err.Error()
		} else {
			defer db.Close()
			rec, actDB = db, db
			invSvc := inventory.NewService(inventory.DefaultScanners(), db, logger, inventory.DefaultTimeouts())
			inv = invSvc
			// After removals and updates, the inventory re-reads every
			// source to confirm what really changed.
			upd = updates.NewService(updates.DefaultManagers(elevated), db, logger, updates.DefaultTimeouts()).WithVerifier(invSvc)
			ana = analysis.NewService(analysis.DefaultSources(), db, logger, analysis.UsageSupported)
			clnCfg := cleanup.DefaultConfig(elevated)
			clnCfg.Verifier = invSvc
			cln = cleanup.NewService(clnCfg, db, logger)
			if d, err := discover.NewService(discover.DefaultConfig(elevated), db, logger); err != nil {
				logger.Error("discover catalogue", "error", err)
			} else {
				dsc = d
			}
		}
	}
	if storeErr != "" {
		logger.Error("database unavailable", "path", dbPath, "error", storeErr)
	} else {
		logger.Info("database opened", "path", dbPath, "schema", database.SchemaVersion(), "elevated", elevated)
	}

	// AI explanations: the service exists either way, but nothing is sent
	// unless the setting is on and the user confirms a preview.
	explain := ai.NewService(newExplainer(res.Config.AI, logger), rec, logger)

	// AI Tools reads the AI apps' own settings; it works without the database.
	dataDir, _ := platform.DataDir()
	ext := aitools.NewService(aitools.DefaultEnv(dataDir), rec, logger)
	home, _ := os.UserHomeDir()
	exe := selfExe()
	var sched core.ScheduleService
	if exe != "" {
		sched = schedule.New(exe, dataDir, rec, logger)
	}
	var bnc core.BenchService
	if dataDir != "" {
		bnc = bench.New(dataDir, rec, logger)
	}

	junkSvc := junk.New(dataDir, rec, logger)
	var rmSvc core.RemoverService
	if dataDir != "" {
		rm := remover.New(filepath.Join(dataDir, "remover"))
		rm.Rec = rec
		rmSvc = rm
	}
	drvSvc := drivers.New(dataDir, rec, logger)
	stoSvc := storage.New(home, dataDir, rec, logger)
	optSvc := optimizer.New(dataDir, rec, logger)
	// Profiles: a profile left on when ATLAS last closed is undone first.
	var prof *profiles.Service
	var profSvc core.ProfileService
	calm := func() bool { return false }
	if dataDir != "" {
		prof = profiles.New(filepath.Join(dataDir, "profiles"), cfgPath, rec, logger)
		if prof.RestoreLeftOver(false) {
			logger.Info("a profile left on was undone at start")
		}
		calm = prof.Calm
		if prof.Supported() {
			profSvc = prof
		}
	}
	var ap core.AutopilotService
	var wkSvc core.WeeklyService
	if dataDir != "" {
		var wk *weekly.Service
		aps := newAutopilot(autopilot.Deps{DataDir: dataDir, Exe: exe, Home: home, Elevated: elevated, Calm: calm,
			Junk: junkSvc, Drivers: drvSvc, Storage: stoSvc, Optimizer: optSvc, Updates: upd, Rec: rec, Log: logger,
			OnTick: func(ctx context.Context) { wk.Tick(ctx) }})
		wk = newWeekly(dataDir, aps, actDB, rec, elevated, true, logger)
		ap, wkSvc = aps, wk
	}

	var updSvc core.UpdaterService
	var hgSvc core.HangarService
	if dataDir != "" {
		us := updater.New(filepath.Join(dataDir, "updater"), updater.NewWindows())
		us.Rec = rec
		if rmSvc != nil {
			us.Programs = func(ctx context.Context) []updater.Installed {
				ps, _ := rmSvc.Programs(ctx)
				out := make([]updater.Installed, 0, len(ps))
				for _, p := range ps {
					out = append(out, updater.Installed{Name: p.Name, Publisher: p.Publisher, URL: p.URL, KeyName: p.ID})
				}
				return out
			}
		}
		if ap != nil {
			win := runtime.GOOS == "windows"
			us.OnSchedule = func(sc core.UpdSchedule) error {
				rs, err := ap.Routines()
				if err != nil {
					return err
				}
				return ap.SaveRoutines(routines.ApplyUpdaterSchedule(rs, sc, win))
			}
		}
		updSvc = us
		if runtime.GOOS == "windows" {
			hg := hangar.New(filepath.Join(dataDir, "hangar"), us)
			hg.Rec = rec
			hg.Admin = func() bool { return elevated }
			hgSvc = hg
		}
	}

	var bkSvc core.BackupsService
	if dataDir != "" {
		d := backups.Deps{DataDir: dataDir, Drivers: drvSvc, Recycle: storage.Recycle, Rec: rec, Log: logger}
		if rmSvc != nil {
			d.Quarantine, d.QuarantineDir = rmSvc.Quarantine, filepath.Join(dataDir, "remover", "quarantine")
		}
		bkSvc = backups.New(d)
	}

	var pcSvc core.PCInfoService
	if dataDir != "" {
		pc := pcinfo.New(filepath.Join(dataDir, "pcinfo"))
		pc.Drivers = func(ctx context.Context) (int, error) {
			r, err := drvSvc.Drivers(ctx)
			return len(r.Drivers), err
		}
		switch {
		case rmSvc != nil && runtime.GOOS == "windows":
			pc.Programs = func(ctx context.Context) (int, error) {
				ps, err := rmSvc.Programs(ctx)
				return len(ps), err
			}
		case inv != nil:
			pc.Programs = func(ctx context.Context) (int, error) {
				s, ok, err := inv.LatestScan(ctx)
				if err != nil || !ok {
					return 0, errors.New("not scanned yet")
				}
				return s.AppCount, nil
			}
		}
		pcSvc = pc
	}

	model := tui.New(tui.Options{
		ConfigResult:  res,
		LogPath:       logPath,
		LogError:      logErr,
		Logger:        logger,
		Version:       opts.Version,
		Inventory:     inv,
		Updates:       upd,
		Analysis:      ana,
		Cleanup:       cln,
		Discover:      dsc,
		Explain:       explain,
		Extensions:    ext,
		Monitor:       sysmon.New(rec),
		Storage:       stoSvc,
		Startup:       startup.New(rec, logger),
		Drivers:       drvSvc,
		Bench:         bnc,
		Tester:        tester.New(dataDir),
		Schedule:      sched,
		Security:      security.New(dataDir, rec, logger),
		Optimizer:     optSvc,
		Junk:          junkSvc,
		Remover:       rmSvc,
		RemoverNative: runtime.GOOS == "windows",
		Profiles:      profSvc,
		Weekly:        wkSvc,
		Backups:       bkSvc,
		Updater:       updSvc,
		UpdaterNative: runtime.GOOS == "windows",
		Hangar:        hgSvc,
		PCInfo:        pcSvc,
		Autopilot:     ap,
		Registry:      regclean.New(dataDir, rec, logger),
		Details:       hwinfo.New(),
		Elevated:      elevated,
		StoreErr:      storeErr,
		DBPath:        dbPath,
	})
	// Scheduled tasks run while ATLAS is open, unless ATLAS's background
	// process already runs them.
	engineDone := make(chan struct{})
	engineCtx, stopEngine := context.WithCancel(context.Background())
	if ap != nil {
		go func() {
			defer close(engineDone)
			ap.Engine(engineCtx)
		}()
	} else {
		close(engineDone)
	}
	defer func() {
		stopEngine()
		select {
		case <-engineDone:
		case <-time.After(3 * time.Second):
		}
	}()

	p := tea.NewProgram(model, tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		logger.Error("tui exited with error", "error", err)
		return err
	}
	logger.Info("atlas exited")
	return nil
}

// newExplainer picks the AI provider from settings. Settings are validated
// on load, so an Ollama address that still doesn't parse means Ollama can't
// be used; that is reported, never replaced by another provider.
func newExplainer(c config.AIConfig, logger *slog.Logger) core.Explainer {
	if c.AIProviderName() == config.AIProviderOllama {
		o, err := ai.NewOllama(c.OllamaEndpoint(), c.Model, c.OutputTokens())
		if err != nil {
			logger.Error("ollama address", "error", err)
			return unusableExplainer{reason: "The Ollama address in your settings (ai.ollama_url) isn't usable"}
		}
		return o
	}
	return ai.New(c.Model).WithMaxOutputTokens(c.OutputTokens())
}

// unusableExplainer is never Ready, so nothing can be sent.
type unusableExplainer struct{ reason string }

func (u unusableExplainer) Model() string        { return "" }
func (u unusableExplainer) Instructions() string { return "" }
func (u unusableExplainer) Provider() core.AIProvider {
	return core.AIProvider{Name: "AI", Service: "no AI service"}
}
func (u unusableExplainer) Ready() (bool, string) { return false, u.reason }
func (u unusableExplainer) Explain(context.Context, string) (core.Explanation, error) {
	return core.Explanation{}, &core.SourceError{Message: u.reason}
}
