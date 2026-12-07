// Package backups is Settings › Backups and restore (StellarHub's
// engine/backups.py): Windows restore points and System Protection, plus
// ATLAS's own backups (Super Optimizer, Driver Updater, the Program Remover
// quarantine) listed in one place.
//
// Whatever Windows only shows to administrators (restore points, shadow
// storage) is left unknown in normal mode. Nothing here deletes more than
// the single item it is given.
package backups

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

// services are the ones restore points depend on (srservice only exists on
// old Windows: missing is fine).
var services = []string{"VSS", "swprv", "srservice"}

// platform reads and changes System Protection. Tests use a fake.
type platform interface {
	supported() bool
	admin() bool
	systemDrive() string
	// services: name → auto, manual, disabled…; missing when not installed.
	services() map[string]string
	policy() bool
	// protected is volume guid → letter; nil when it can't be read.
	protected() map[string]string
	volumeGUID(drive string) string
	fixedDrives() []string
	total(drive string) int64
	// query lists the restore points (perr: why not), the shadow storage
	// and the shadow copies (administrator only).
	query(ctx context.Context) (points []core.RestorePoint, perr string, stor []storage, shadows []rawShadow)
	create(ctx context.Context, desc string) core.RestorePointResult
	// enable turns System Protection on; the error is Windows' text.
	enable(ctx context.Context, drive string) string
	// resize sets the space; text is vssadmin's answer.
	resize(ctx context.Context, drive string, pct int) (bool, string)
	// removeShadow deletes one shadow copy (never /all, never /for=).
	removeShadow(ctx context.Context, id string) (bool, string)
	// srRemove removes one restore point by its sequence number.
	srRemove(seq int) error
	open(path string) error
}

// Deps is what the service reads besides System Protection.
type Deps struct {
	// DataDir holds Super Optimizer's backups (optimizer/registry, optimizer/services).
	DataDir string
	// Drivers lists and deletes the driver backups; nil without drivers.
	Drivers core.DriverService
	// Quarantine is the Program Remover's sessions; nil without it.
	Quarantine func() []core.QuarantineSession
	// QuarantineDir is where the sessions are kept.
	QuarantineDir string
	// Recycle sends a file or folder to the Recycle Bin.
	Recycle func(path string) error
	Rec     core.ActivityRecorder
	Log     *slog.Logger
}

// Service implements core.BackupsService.
type Service struct {
	p platform
	d Deps
}

// New returns the service for this computer.
func New(d Deps) *Service { return newService(newPlatform(), d) }

func newService(p platform, d Deps) *Service {
	if d.Log == nil {
		d.Log = slog.New(slog.DiscardHandler)
	}
	return &Service{p: p, d: d}
}

var _ core.BackupsService = (*Service)(nil)

func say(progress func(float64, string)) func(float64, string) {
	if progress == nil {
		return func(float64, string) {}
	}
	return progress
}

// ---- restore points ----

// Status is everything Settings › Backups shows about restore points and
// System Protection.
func (s *Service) Status(ctx context.Context, progress func(float64, string)) core.BackupStatus {
	p := say(progress)
	out := core.BackupStatus{Supported: s.p.supported(), Admin: s.p.admin(), SystemDrive: s.p.systemDrive()}
	if !out.Supported {
		return out
	}
	p(.1, "Reading System Protection")
	out.Services, out.Policy = s.p.services(), s.p.policy()
	if !out.Admin {
		out.Drives = driveRows(s.p.fixedDrives(), out.SystemDrive, s.p.volumeGUID, s.p.total, nil, nil)
		p(1, "Done")
		return out
	}
	p(.3, "Reading the restore points")
	points, perr, stor, shadows := s.p.query(ctx)
	out.Drives = driveRows(s.p.fixedDrives(), out.SystemDrive, s.p.volumeGUID, s.p.total, s.p.protected(), stor)
	if perr != "" {
		out.Error, out.Points = perr, []core.RestorePoint{}
	} else {
		pairs := matchShadows(points, shadows, s.p.volumeGUID(out.SystemDrive), 2*time.Minute)
		for i := range points {
			points[i].Shadow = pairs[points[i].Seq]
		}
		out.Points = points
	}
	p(1, "Done")
	return out
}

// precheck says why a creation would fail before trying.
func (s *Service) precheck() (string, string) {
	if !s.p.admin() {
		return "needs_admin", ""
	}
	if s.p.policy() {
		return "policy", ""
	}
	if off := s.servicesOff(); len(off) > 0 {
		return "service_disabled", strings.Join(off, ", ")
	}
	prot := s.p.protected()
	if g := s.p.volumeGUID(s.p.systemDrive()); prot != nil && g != "" {
		if _, on := prot[g]; !on {
			return "protection_off", ""
		}
	}
	return "", ""
}

func (s *Service) servicesOff() []string {
	st := s.p.services()
	var off []string
	for _, n := range services {
		if st[n] == "disabled" {
			off = append(off, n)
		}
	}
	return off
}

var spaces = regexp.MustCompile(`\s+`)

// ManualName is a restore point's name when none is typed.
const ManualName = "ATLAS, manual restore point"

// CreatePoint makes a restore point now, even if one was made in the last
// 24 hours, and checks that a new one appeared.
func (s *Service) CreatePoint(ctx context.Context, name string, progress func(float64, string)) core.RestorePointResult {
	p := say(progress)
	desc := strings.TrimSpace(spaces.ReplaceAllString(name, " "))
	if desc == "" {
		desc = ManualName
	}
	if r := []rune(desc); len(r) > 120 {
		desc = string(r[:120])
	}
	if !s.p.supported() {
		return core.RestorePointResult{Reason: "unsupported", Msg: "Restore points are part of Windows."}
	}
	p(.05, "Checking System Protection")
	var res core.RestorePointResult
	if reason, detail := s.precheck(); reason != "" {
		res = core.RestorePointResult{Reason: reason, Msg: detail}
	} else {
		p(.2, "Creating the restore point")
		res = s.p.create(ctx, desc)
		p(.9, "Checking that it was created")
	}
	a := core.Activity{Kind: "backups.restorepoint", Title: "Restore point created", Summary: desc, Outcome: core.OutcomeSuccess}
	if !res.OK {
		a.Title, a.Outcome = "Restore point not created", core.OutcomeFailed
		a.Summary = core.RestoreReasonText(res.Reason, res.Msg, s.p.systemDrive())
	}
	s.record(ctx, a)
	return res
}

// Protect turns System Protection on for a drive (Enable-ComputerRestore)
// and sets its space (vssadmin resize).
func (s *Service) Protect(ctx context.Context, drive string, pct int, progress func(float64, string)) core.BackupResult {
	p := say(progress)
	if !s.p.supported() {
		return core.BackupResult{Reason: "failed", Msg: "System Protection is part of Windows."}
	}
	if !s.p.admin() {
		return core.BackupResult{Reason: "needs_admin", Msg: "Turning on System Protection needs administrator rights."}
	}
	if drive == "" {
		drive = s.p.systemDrive()
	}
	drive = strings.ToUpper(drive[:1]) + ":"
	known := false
	for _, d := range s.p.fixedDrives() {
		known = known || strings.EqualFold(d, drive)
	}
	if !known {
		return core.BackupResult{Reason: "failed", Msg: "That drive is not available."}
	}
	pct = max(1, min(50, pct))
	if s.p.policy() {
		return core.BackupResult{Reason: "policy", Msg: core.RestoreReasonText("policy", "", "")}
	}
	if len(s.servicesOff()) > 0 {
		return core.BackupResult{Reason: "service_disabled", Msg: core.RestoreReasonText("service_disabled", "", "")}
	}
	g := s.p.volumeGUID(drive)
	errText, was := "", false
	if prot := s.p.protected(); prot != nil {
		_, was = prot[g]
	}
	if !was {
		p(.2, "Turning on System Protection for "+drive)
		errText = s.p.enable(ctx, drive)
	}
	p(.6, "Setting the space for restore points")
	resized, txt := s.p.resize(ctx, drive, pct)
	_, enabled := s.p.protected()[g]
	p(1, "Done")
	var res core.BackupResult
	switch {
	case !enabled:
		detail := errText
		if detail == "" {
			detail = lastLine(txt, "no reason given")
		}
		res = core.BackupResult{Reason: "failed", Msg: "Windows did not turn it on: " + cut(detail, 300)}
	case resized:
		res = core.BackupResult{OK: true, Msg: "System Protection is on for " + drive + "."}
	default:
		res = core.BackupResult{OK: true, Msg: "System Protection is on for " + drive + ", but Windows kept the previous space."}
	}
	title := "System Protection turned on"
	if was {
		title = "Space for restore points changed"
	}
	a := core.Activity{Kind: "backups.protection", Title: title, Summary: fmt.Sprintf("%s · %d%% of the drive. %s", drive, pct, res.Msg), Outcome: core.OutcomeSuccess}
	if !res.OK {
		a.Outcome = core.OutcomeFailed
	}
	s.record(ctx, a)
	return res
}

// DeletePoint deletes ONE restore point, by its sequence number.
func (s *Service) DeletePoint(ctx context.Context, seq int, shadow string, progress func(float64, string)) core.BackupResult {
	p := say(progress)
	if !s.p.supported() {
		return core.BackupResult{Reason: "failed", Msg: "Restore points are part of Windows."}
	}
	if !s.p.admin() {
		return core.BackupResult{Reason: "needs_admin", Msg: "Deleting a restore point needs administrator rights."}
	}
	p(.15, "Finding the restore point")
	pts, _, _, shadows := s.p.query(ctx)
	var pt *core.RestorePoint
	for i := range pts {
		if pts[i].Seq == seq {
			pt = &pts[i]
		}
	}
	if pt == nil {
		return core.BackupResult{Reason: "failed", Msg: "That restore point no longer exists."}
	}
	sid := matchShadows(pts, shadows, s.p.volumeGUID(s.p.systemDrive()), 2*time.Minute)[seq]
	if shadow != "" && sid != "" && !strings.EqualFold(strings.Trim(shadow, "{}"), sid) {
		return core.BackupResult{Reason: "failed", Msg: "The list changed. Refresh it and try again."}
	}
	p(.45, "Deleting the restore point")
	detail := ""
	if sid != "" { // the shadow copy Windows made for exactly this point
		if ok, txt := s.p.removeShadow(ctx, sid); !ok {
			detail = lastLine(txt, "")
		}
	} else if err := s.p.srRemove(seq); err != nil { // the System Restore API removes just this one
		detail = err.Error()
	}
	p(.85, "Checking")
	after, _, _, _ := s.p.query(ctx)
	gone := true
	for _, q := range after {
		gone = gone && q.Seq != seq
	}
	p(1, "Done")
	res := core.BackupResult{OK: true, Msg: "Restore point deleted."}
	if !gone {
		res = core.BackupResult{Reason: "failed", Msg: "Windows did not delete it: " + firstOf(detail, "no reason given")}
	}
	a := core.Activity{Kind: "backups.deletepoint", Title: "Restore point deleted", Summary: fmt.Sprintf("“%s”, from %s.", pt.Desc, pt.At.Local().Format("2 Jan 2006 15:04")), Outcome: core.OutcomeSuccess}
	if !res.OK {
		a.Title, a.Outcome, a.Summary = "Restore point not deleted", core.OutcomeFailed, res.Msg
	}
	s.record(ctx, a)
	return res
}

// ---- ATLAS's own backups ----

// Own lists ATLAS's backups: Super Optimizer's, the driver backups and the
// quarantine (read only here: restoring happens in the Program Remover).
func (s *Service) Own() core.OwnBackups {
	out := core.OwnBackups{Optimizer: s.optimizer(), Drivers: []core.OwnBackup{}, Quarantine: []core.OwnBackup{}}
	if s.d.Drivers != nil {
		for _, b := range s.d.Drivers.Backups() {
			out.Drivers = append(out.Drivers, core.OwnBackup{ID: core.OwnDriver + "|" + b.Path, Kind: core.OwnDriver, BID: b.Path, Path: b.Path, At: b.Date, Size: b.Bytes, Count: b.Count})
		}
	}
	if s.d.Quarantine != nil {
		for _, q := range s.d.Quarantine() {
			if q.Mode == "delete" { // deleted for good: nothing kept
				continue
			}
			path := ""
			if s.d.QuarantineDir != "" {
				path = filepath.Join(s.d.QuarantineDir, q.ID)
			}
			out.Quarantine = append(out.Quarantine, core.OwnBackup{ID: core.OwnQuarantine + "|" + q.ID, Kind: core.OwnQuarantine, BID: q.ID, Program: q.Program,
				Path: path, At: q.Created, Size: q.Size, Count: q.Count, Restorable: q.Restorable, Restored: q.Restored})
		}
	}
	return out
}

// optimizer lists Super Optimizer's copies: registry (.reg + manifest) and
// services (.json), newest first. Any other folder there (added later) is
// listed as a generic backup.
func (s *Service) optimizer() []core.OwnBackup {
	out := []core.OwnBackup{}
	if s.d.DataDir == "" {
		return out
	}
	base := filepath.Join(s.d.DataDir, "optimizer")
	reg := filepath.Join(base, "registry")
	entries, _ := os.ReadDir(reg)
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		p := filepath.Join(reg, e.Name())
		var man []struct {
			K string `json:"k"`
		}
		if b, err := os.ReadFile(filepath.Join(p, "manifest.json")); err == nil {
			_ = json.Unmarshal(b, &man)
		}
		b := core.OwnBackup{ID: core.OwnOptRegistry + "|" + e.Name(), Kind: core.OwnOptRegistry, BID: e.Name(), Path: p, At: bidTime(e.Name(), p), Size: size(p), Count: len(man)}
		for _, m := range man[:min(3, len(man))] {
			b.Sample = append(b.Sample, m.K)
		}
		out = append(out, b)
	}
	svc := filepath.Join(base, "services")
	entries, _ = os.ReadDir(svc)
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		p := filepath.Join(svc, e.Name())
		var d struct {
			At    time.Time                  `json:"at"`
			Units map[string]json.RawMessage `json:"units"`
		}
		if b, err := os.ReadFile(p); err == nil {
			_ = json.Unmarshal(b, &d)
		}
		bid := strings.TrimSuffix(e.Name(), ".json")
		b := core.OwnBackup{ID: core.OwnOptServices + "|" + bid, Kind: core.OwnOptServices, BID: bid, Path: p, At: d.At, Size: size(p), Count: len(d.Units)}
		if b.At.IsZero() {
			b.At = bidTime(bid, p)
		}
		var names []string
		for n := range d.Units {
			names = append(names, n)
		}
		sort.Strings(names)
		b.Sample = names[:min(3, len(names))]
		out = append(out, b)
	}
	entries, _ = os.ReadDir(base)
	for _, e := range entries {
		if !e.IsDir() || e.Name() == "registry" || e.Name() == "services" {
			continue
		}
		subs, _ := os.ReadDir(filepath.Join(base, e.Name()))
		for _, sub := range subs {
			p := filepath.Join(base, e.Name(), sub.Name())
			info, err := sub.Info()
			if err != nil {
				continue
			}
			out = append(out, core.OwnBackup{ID: "opt-other|" + e.Name() + "|" + sub.Name(), Kind: "opt-other", BID: sub.Name(), Program: e.Name(), Path: p, At: info.ModTime(), Size: size(p), Count: -1})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	return out
}

// bidTime reads a backup id ("20261118T163012…", UTC), or the file's date.
func bidTime(bid, path string) time.Time {
	if len(bid) >= 15 {
		if t, err := time.Parse("20060102T150405", bid[:15]); err == nil {
			return t
		}
	}
	if info, err := os.Stat(path); err == nil {
		return info.ModTime()
	}
	return time.Time{}
}

func size(path string) int64 {
	var n int64
	_ = filepath.WalkDir(path, func(_ string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if info, e := d.Info(); e == nil {
				n += info.Size()
			}
		}
		return nil
	})
	return n
}

// DeleteOwn sends the chosen backups to the Recycle Bin. Only ids from the
// current listing are accepted, and never quarantine sessions (the Program
// Remover manages those).
func (s *Service) DeleteOwn(ctx context.Context, ids []string, progress func(float64, string)) (done, failed []string) {
	p := say(progress)
	known := map[string]core.OwnBackup{}
	for _, b := range s.optimizer() {
		known[b.ID] = b
	}
	if s.d.Drivers != nil {
		for _, b := range s.d.Drivers.Backups() {
			known[core.OwnDriver+"|"+b.Path] = core.OwnBackup{Kind: core.OwnDriver, Path: b.Path, Size: b.Bytes}
		}
	}
	ids = ids[:min(len(ids), 500)]
	var freed int64
	for n, id := range ids {
		b, ok := known[id]
		if !ok || ctx.Err() != nil {
			failed = append(failed, id)
			continue
		}
		p(float64(n)/float64(max(1, len(ids))), fmt.Sprintf("Moving %s to the %s (%d of %d)", filepath.Base(b.Path), core.RecycleBinName(), n+1, len(ids)))
		var err error
		if b.Kind == core.OwnDriver {
			var r core.DriverResult
			if r, err = s.d.Drivers.DeleteBackup(ctx, b.Path); err == nil && !r.OK {
				err = errors.New(r.Msg)
			}
		} else if s.d.Recycle == nil {
			err = errors.New("no " + core.RecycleBinName())
		} else {
			err = s.d.Recycle(b.Path)
		}
		if err != nil {
			s.d.Log.Error("backups delete", "path", b.Path, "error", err)
			failed = append(failed, id)
			continue
		}
		done = append(done, id)
		freed += b.Size
	}
	p(1, "Done")
	if len(done)+len(failed) > 0 {
		a := core.Activity{Kind: "backups.delete", Title: fmt.Sprintf("Backups moved to the %s", core.RecycleBinName()), Outcome: core.OutcomeSuccess,
			Summary: fmt.Sprintf("%d moved, %d not.", len(done), len(failed))}
		if len(done) == 1 && len(failed) == 0 {
			a.Title = "Backup moved to the " + core.RecycleBinName()
		}
		switch {
		case len(done) == 0:
			a.Outcome = core.OutcomeFailed
		case len(failed) > 0:
			a.Outcome = core.OutcomePartial
		}
		s.record(ctx, a)
	}
	return done, failed
}

// OpenPath shows a backup in the file manager, only inside ATLAS's backup
// folders.
func (s *Service) OpenPath(path string) error {
	p := filepath.Clean(path)
	var roots []string
	if s.d.DataDir != "" {
		roots = append(roots, filepath.Join(s.d.DataDir, "optimizer"))
	}
	if s.d.QuarantineDir != "" {
		roots = append(roots, s.d.QuarantineDir)
	}
	if s.d.Drivers != nil {
		roots = append(roots, filepath.Dir(s.d.Drivers.DefaultBackupDir()))
		for _, b := range s.d.Drivers.Backups() {
			roots = append(roots, b.Path)
		}
	}
	inside := false
	for _, r := range roots {
		r = filepath.Clean(r)
		inside = inside || strings.EqualFold(p, r) || strings.HasPrefix(strings.ToLower(p), strings.ToLower(r)+string(filepath.Separator))
	}
	if !inside {
		return errors.New("that is not one of ATLAS's backups")
	}
	if _, err := os.Stat(p); err != nil {
		return errors.New("that folder no longer exists")
	}
	return s.p.open(p)
}

func (s *Service) record(ctx context.Context, a core.Activity) {
	a.At = time.Now()
	if a.Outcome == core.OutcomeFailed {
		s.d.Log.Error(a.Kind, "title", a.Title, "summary", a.Summary)
	} else {
		s.d.Log.Info(a.Kind, "title", a.Title)
	}
	if s.d.Rec != nil {
		if _, err := s.d.Rec.AddActivity(context.WithoutCancel(ctx), a); err != nil {
			s.d.Log.Error("record activity", "error", err)
		}
	}
}

func lastLine(s, def string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if l := strings.TrimSpace(lines[len(lines)-1]); l != "" {
		return l
	}
	return def
}

func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

func firstOf(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
