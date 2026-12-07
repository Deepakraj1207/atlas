package app

import (
	"context"
	"log/slog"
	"path/filepath"
	"runtime"
	"strconv"
	"time"

	"github.com/deepakraj1207/atlas/internal/autopilot"
	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/pcinfo"
	"github.com/deepakraj1207/atlas/internal/weekly"
	"github.com/deepakraj1207/atlas/internal/winps"
)

// activityReader is the database's history.
type activityReader interface {
	RecentActivity(ctx context.Context, limit int) ([]core.Activity, error)
}

// newWeekly builds the weekly report over Scheduled Tasks. shown is true
// in the interface's process: its window says the report is ready, so no
// notification is sent.
func newWeekly(dataDir string, ap *autopilot.Service, db activityReader, rec core.ActivityRecorder, elevated, shown bool, logger *slog.Logger) *weekly.Service {
	pc := pcinfo.New(filepath.Join(dataDir, "pcinfo"))
	d := weekly.Deps{
		Dir:      filepath.Join(dataDir, "weekly"),
		Tasks:    ap.WeekCounts,
		Pending:  pc.Pending,
		Routines: func() []core.Routine { rs, _ := ap.Routines(); return rs },
		Settings: func() (bool, int) { n := ap.Notify(); return n.Weekly, n.WeeklyDay },
		Moment:   ap.Moment,
		Notify:   ap.Notice,
		Shown:    func() bool { return shown },
		Rec:      rec,
		Log:      logger,
	}
	if db != nil {
		d.Activity = db.RecentActivity
	}
	if runtime.GOOS == "windows" && elevated {
		d.RestorePoint = newestRestorePoint // Windows lists them only to administrators
	}
	return weekly.New(d)
}

// newestRestorePoint is the newest restore point Windows lists; false when
// there is none.
func newestRestorePoint(ctx context.Context) (time.Time, bool) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var at []string
	err := winps.JSON(ctx, `ConvertTo-Json -Compress -InputObject @(Get-CimInstance -Namespace root/default -ClassName SystemRestore -ErrorAction Stop | ForEach-Object { [string]$_.CreationTime })`, &at)
	if err != nil {
		return time.Time{}, false
	}
	var newest time.Time
	for _, s := range at {
		if t, ok := cimTime(s); ok && t.After(newest) {
			newest = t
		}
	}
	return newest, !newest.IsZero()
}

// cimTime reads a CIM date ("20261201123456.000000+060": local time and its
// offset from UTC in minutes).
func cimTime(s string) (time.Time, bool) {
	if len(s) < 14 {
		return time.Time{}, false
	}
	t, err := time.Parse("20060102150405", s[:14])
	if err != nil {
		return time.Time{}, false
	}
	if len(s) >= 25 {
		if off, err := strconv.Atoi(s[21:25]); err == nil {
			t = t.Add(-time.Duration(off) * time.Minute)
		}
	}
	return t, true
}
