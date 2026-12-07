package remover

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

// Engine is Program Remover's engine (StellarHub's remover.py): settings,
// history, the program list, uninstalling, leftover searches, the
// quarantine and watched installs. Data lives in Dir.
type Engine struct {
	Dir     string
	Sys     System
	Ops     Ops
	Machine Machine // nil off Windows: programs leave through their package manager
	// Rec, when set, also receives each history event as an activity.
	Rec core.ActivityRecorder

	q   *Quarantine
	mon *Monitor
	un  *Uninstaller

	mu      sync.Mutex
	progs   []Program
	scans   map[string]scanEntry
	watches map[string]*Watch
}

type scanEntry struct {
	program Program
	items   []core.Leftover
}

var _ core.RemoverService = (*Engine)(nil)

// New is the service for this computer, keeping its data in dir.
func New(dir string) *Engine {
	sys := NewSystem([]string{dir})
	return NewWith(dir, sys, NewOps(), NewMachine(sys))
}

// NewWith is the service with its parts given (tests).
func NewWith(dir string, sys System, ops Ops, m Machine) *Engine {
	s := &Engine{Dir: dir, Sys: sys, Ops: ops, Machine: m, scans: map[string]scanEntry{}, watches: map[string]*Watch{}}
	s.q = &Quarantine{Root: filepath.Join(dir, "quarantine"), Sys: sys, Ops: ops}
	s.mon = &Monitor{Root: filepath.Join(dir, "monitor"), Sys: sys}
	if m != nil {
		s.un = &Uninstaller{M: m, Sys: sys}
	}
	return s
}

// ---- settings and history ---------------------------------------------------------

// DefaultSettings are StellarHub's.
func DefaultSettings() core.RemoverSettings {
	return core.RemoverSettings{DeleteMode: "quarantine", QuarantineDays: 14, DefaultLevel: LevelModerate,
		RestorePoint: true, ShowStore: true, Exclusions: []string{}}
}

func (s *Engine) settingsFile() string { return filepath.Join(s.Dir, "settings.json") }

// Settings are the saved settings over the defaults; a value that doesn't
// fit is ignored.
func (s *Engine) Settings() core.RemoverSettings {
	out := DefaultSettings()
	var raw map[string]json.RawMessage
	if readJSON(s.settingsFile(), &raw) != nil {
		return out
	}
	var cur core.RemoverSettings
	b, _ := json.Marshal(raw)
	if json.Unmarshal(b, &cur) != nil {
		return out
	}
	if _, ok := raw["delete_mode"]; ok && (cur.DeleteMode == "quarantine" || cur.DeleteMode == "delete") {
		out.DeleteMode = cur.DeleteMode
	}
	if _, ok := raw["quarantine_days"]; ok && cur.QuarantineDays > 0 {
		out.QuarantineDays = cur.QuarantineDays
	}
	if _, ok := levelMin[cur.DefaultLevel]; ok {
		out.DefaultLevel = cur.DefaultLevel
	}
	if _, ok := raw["restore_point"]; ok {
		out.RestorePoint = cur.RestorePoint
	}
	if _, ok := raw["quiet_default"]; ok {
		out.QuietDefault = cur.QuietDefault
	}
	if _, ok := raw["show_store"]; ok {
		out.ShowStore = cur.ShowStore
	}
	if cur.Exclusions != nil {
		out.Exclusions = cur.Exclusions
	}
	return out
}

// SaveSettings saves the settings.
func (s *Engine) SaveSettings(n core.RemoverSettings) (core.RemoverSettings, error) {
	if n.DeleteMode != "delete" {
		n.DeleteMode = "quarantine"
	}
	switch n.QuarantineDays {
	case 7, 14, 30:
	default:
		n.QuarantineDays = 14
	}
	if _, ok := levelMin[n.DefaultLevel]; !ok {
		n.DefaultLevel = LevelModerate
	}
	if n.Exclusions == nil {
		n.Exclusions = []string{}
	}
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return s.Settings(), err
	}
	return n, writeJSON(s.settingsFile(), n)
}

type histLine struct {
	Time   float64        `json:"time"`
	Action string         `json:"action"`
	Title  string         `json:"title"`
	Detail map[string]any `json:"detail"`
}

var histMu sync.Mutex

func (s *Engine) log(action, title string, detail map[string]any) {
	histMu.Lock()
	defer histMu.Unlock()
	if detail == nil {
		detail = map[string]any{}
	}
	b, err := json.Marshal(histLine{Time: float64(time.Now().UnixNano()) / 1e9, Action: action, Title: title, Detail: detail})
	if err != nil || os.MkdirAll(s.Dir, 0o755) != nil {
		return
	}
	f, err := os.OpenFile(filepath.Join(s.Dir, "history.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(b, '\n'))
	if s.Rec != nil {
		_, _ = s.Rec.AddActivity(context.Background(), activityOf(action, title, detail))
	}
}

// ModeName is StellarHub's name for an uninstall mode.
func ModeName(mode string) string {
	switch mode {
	case "normal":
		return "Normal"
	case "quiet", "silent":
		return "Silent"
	case "forced":
		return "Forced"
	case "batch":
		return "Batch"
	case "package":
		return "Package manager"
	}
	return mode
}

// activityOf is a history event in ATLAS's activity log.
func activityOf(action, title string, d map[string]any) core.Activity {
	num := func(k string) int {
		switch v := d[k].(type) {
		case int:
			return v
		case int64:
			return int(v)
		case float64:
			return int(v)
		}
		return 0
	}
	a := core.Activity{Kind: "remover." + action, Title: title, Outcome: core.OutcomeSuccess}
	switch action {
	case "uninstall":
		a.Title = title + " uninstalled"
		a.X = core.Tally{K: "rm", N: 1}
		a.Summary = ModeName(fmt.Sprint(d["mode"])) + " mode."
		if ok, _ := d["ok"].(bool); !ok {
			a.Outcome, a.Summary = core.OutcomePartial, a.Summary+" The uninstaller finished with warnings."
		}
	case "remove":
		a.Title = "Leftovers of " + title + " removed"
		a.Summary = plural(num("ok"), "item", "items") + " removed"
		if d["mode"] == "delete" {
			a.Summary += " permanently."
		} else {
			a.Summary += " to the quarantine."
		}
		if n := num("failed"); n > 0 {
			a.Outcome, a.Summary = core.OutcomePartial, a.Summary+" "+plural(n, "item", "items")+" could not be removed."
		}
	case "restore":
		a.Title = title + ": restored from the quarantine"
		a.Summary = plural(num("ok"), "item", "items") + " put back in place."
		if n := num("failed"); n > 0 {
			a.Outcome, a.Summary = core.OutcomePartial, a.Summary+" "+plural(n, "item", "items")+" could not be restored."
		}
	case "delete_session":
		a.Title, a.Summary = "Deleted an uninstall from the quarantine", title+": deleted permanently."
	case "empty":
		a.Summary = plural(num("items"), "item", "items") + " deleted permanently."
	case "watch":
		a.Title = "Watched install: " + title
		a.Summary = plural(num("items"), "item", "items") + " recorded."
	}
	return a
}

// History is the last 300 events, newest first.
func (s *Engine) History() []core.RemoverEvent {
	f, err := os.Open(filepath.Join(s.Dir, "history.jsonl"))
	if err != nil {
		return nil
	}
	defer f.Close()
	var lines []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		lines = append(lines, sc.Text())
	}
	if len(lines) > 300 {
		lines = lines[len(lines)-300:]
	}
	var out []core.RemoverEvent
	for i := len(lines) - 1; i >= 0; i-- {
		var h histLine
		if json.Unmarshal([]byte(lines[i]), &h) != nil {
			continue
		}
		out = append(out, core.RemoverEvent{Time: time.Unix(0, int64(h.Time*1e9)), Action: h.Action, Title: h.Title, Detail: h.Detail})
	}
	return out
}

// ClearHistory forgets the history.
func (s *Engine) ClearHistory() error {
	err := os.Remove(filepath.Join(s.Dir, "history.jsonl"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// ---- programs ---------------------------------------------------------------------

// Init purges old quarantine sessions and says what Program Remover opens
// with.
func (s *Engine) Init(ctx context.Context) core.RemoverInfo {
	st := s.Settings()
	purged, _ := s.q.Purge(st.QuarantineDays)
	n, size := s.q.Stats()
	info := core.RemoverInfo{Settings: st, Sessions: n, QuarantineSize: size, Purged: purged}
	if s.Machine != nil {
		info.Admin, info.PendingReboot = s.Machine.Admin(), s.Machine.PendingReboot()
	}
	return info
}

// Programs lists the programs (Windows: the Uninstall keys and, when shown,
// the Store's apps).
func (s *Engine) Programs(ctx context.Context) ([]Program, error) {
	if s.Machine == nil {
		return nil, nil
	}
	s.Sys.Invalidate()
	ps := Win32Programs(s.Sys, s.Machine.MSILocation)
	if s.Settings().ShowStore {
		ps = append(ps, s.Machine.StoreApps(ctx)...)
	}
	SortPrograms(ps)
	s.mu.Lock()
	s.progs = ps
	s.mu.Unlock()
	return ps, nil
}

func (s *Engine) all() []Program {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Program(nil), s.progs...)
}

// Find is the program for an entry of the software list: on Windows the
// matching program; elsewhere the package itself.
func (s *Engine) Find(ctx context.Context, it core.SoftwareItem) (Program, bool) {
	if s.Machine == nil {
		if it.Name == "" {
			return Program{}, false
		}
		id := it.PackageID
		if id == "" {
			id = it.Name
		}
		p := Program{ID: it.Source + "|" + id, Name: it.Name, Version: it.Version, Publisher: it.Publisher,
			Location: it.InstallLocation, Date: it.InstallDate, Source: SourcePackage, Kind: "package",
			KindLabel: KindLabel["package"], Manager: it.Source, PackageID: it.PackageID, CanQuiet: true, User: it.Scope == "user"}
		p.Protected = ClassifyProgram(p.Name, p.Publisher)
		s.mu.Lock()
		found := false
		for i := range s.progs {
			if s.progs[i].ID == p.ID {
				s.progs[i], found = p, true
			}
		}
		if !found {
			s.progs = append(s.progs, p)
		}
		s.mu.Unlock()
		return p, true
	}
	ps := s.all()
	if len(ps) == 0 {
		ps, _ = s.Programs(ctx)
	}
	name := NormName(it.Name)
	var byName *Program
	for i := range ps {
		p := &ps[i]
		if NormName(p.Name) == name {
			if p.Version == it.Version || it.Version == "" {
				return *p, true
			}
			if byName == nil {
				byName = p
			}
		}
	}
	if byName != nil {
		return *byName, true
	}
	if loc := s.Sys.Norm(it.InstallLocation); loc != "" {
		for _, p := range ps {
			if s.Sys.Norm(p.Location) == loc {
				return p, true
			}
		}
	}
	return Program{}, false
}

func (s *Engine) get(id string) (Program, bool) {
	for _, p := range s.all() {
		if p.ID == id {
			return p, true
		}
	}
	return Program{}, false
}

// Prepare is what is known before uninstalling.
func (s *Engine) Prepare(ctx context.Context, p Program) core.UninstallPrep {
	if s.un == nil {
		return core.UninstallPrep{HasUninstall: p.Manager != ""}
	}
	return s.un.Prepare(p)
}

// ---- searching and removing ---------------------------------------------------------

func (s *Engine) scanInto(key string, p Program, level string, still *bool, progress func(float64, string)) core.LeftoverScan {
	sc := newScanner(s.Sys, p, s.all(), level, still, progress)
	sc.exclusions = s.Settings().Exclusions
	res := sc.run()
	res.Key = key
	s.mu.Lock()
	s.scans[key] = scanEntry{program: p, items: res.Items}
	s.mu.Unlock()
	return res
}

// Scan looks for a program's leftovers without touching anything.
func (s *Engine) Scan(ctx context.Context, p Program, level string, progress func(float64, string)) (core.LeftoverScan, error) {
	if level == "" {
		level = s.Settings().DefaultLevel
	}
	return s.scanInto(p.ID, p, level, nil, progress), nil
}

// ForgetScan drops a search's results.
func (s *Engine) ForgetScan(key string) {
	s.mu.Lock()
	delete(s.scans, key)
	s.mu.Unlock()
}

// ErrScanExpired: the search is gone; search again.
var ErrScanExpired = errors.New("The scan has expired; scan again")

// Remove removes the chosen leftovers of a search: to the quarantine, or
// deleted for good when that is the setting. Blocked items and your
// exclusions are never removed.
func (s *Engine) Remove(ctx context.Context, key string, ids []string, progress func(float64, string)) (core.RemoveResult, error) {
	s.mu.Lock()
	sc, ok := s.scans[key]
	s.mu.Unlock()
	if !ok {
		return core.RemoveResult{}, ErrScanExpired
	}
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	st := s.Settings()
	var excl []string
	for _, x := range st.Exclusions {
		excl = append(excl, s.Sys.Forms(s.Sys.Norm(x))...)
	}
	var items []core.Leftover
	for _, it := range sc.items {
		if !want[it.ID] || it.Blocked != "" {
			continue
		}
		if it.Kind == "file" || it.Kind == "folder" {
			skip := false
			for _, t := range s.Sys.Forms(s.Sys.Norm(it.Target)) {
				for _, e := range excl {
					if within(t, e, s.Sys) {
						skip = true
					}
				}
			}
			if skip {
				continue
			}
		}
		items = append(items, it)
	}
	res, err := s.q.Remove(sc.program, items, s.all(), st.DeleteMode, progress)
	s.log("remove", sc.program.Name, map[string]any{"ok": res.OK, "failed": res.Failed, "freed": res.Freed,
		"session": res.Session, "mode": st.DeleteMode})
	s.ForgetScan(key)
	return res, err
}

// ---- uninstalling -----------------------------------------------------------------

// ErrNeedsPackageManager: off Windows, programs leave through their
// package manager, which ATLAS hands the terminal to.
var ErrNeedsPackageManager = errors.New("This program is removed by its package manager")

func (s *Engine) watch(p Program, emit func(core.UninstallProgress), base core.UninstallProgress) *Watch {
	w := NewWatch(func() bool { return !s.un.StillRegistered(context.Background(), p) }, func(idle int) {
		e := base
		e.Stalled = idle
		emit(e)
	})
	s.mu.Lock()
	s.watches[p.ID] = w
	s.mu.Unlock()
	return w
}

func (s *Engine) unwatch(id string) {
	s.mu.Lock()
	delete(s.watches, id)
	s.mu.Unlock()
}

// StopWaiting answers a stalled uninstaller: "show" brings its windows to
// the front, "windows" runs it again with its windows, "stop" stops
// waiting. Nothing is closed.
func (s *Engine) StopWaiting(id, action string) bool {
	s.mu.Lock()
	w := s.watches[id]
	s.mu.Unlock()
	if w == nil || s.Machine == nil {
		return false
	}
	if action == "show" {
		return s.Machine.ShowWindows(w.PIDs()) > 0
	}
	w.StopWaiting(action == "windows")
	return true
}

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

// Uninstall: restore point → close the program → its own uninstaller
// (waiting for all its processes) → leftover search. Leftovers are not
// removed here: you see them and choose.
func (s *Engine) Uninstall(ctx context.Context, p Program, opts core.UninstallOptions, progress func(core.UninstallProgress)) (core.UninstallResult, error) {
	if progress == nil {
		progress = func(core.UninstallProgress) {}
	}
	step := func(st, status, detail string) {
		progress(core.UninstallProgress{ID: p.ID, Step: st, Status: status, Detail: detail})
	}
	out := core.UninstallResult{Program: p, Mode: opts.Mode}
	if p.Protected != nil && p.Protected.Blocked {
		return out, errors.New("This component is essential to Windows and cannot be uninstalled")
	}
	if opts.Mode == "forced" && p.Protected != nil && p.Protected.NoForce {
		return out, errors.New("For safety, this program can only be removed with its official uninstaller")
	}
	// "package": the package manager has removed it already (Linux); only
	// the leftovers are left to find.
	if s.un == nil && opts.Mode != "forced" && opts.Mode != "package" {
		return out, ErrNeedsPackageManager
	}
	level := opts.Level
	if level == "" {
		level = s.Settings().DefaultLevel
	}
	if opts.RestorePoint && p.Source != SourceStore && s.Machine != nil {
		step("restore", "running", "")
		if !s.Machine.Admin() {
			out.RestorePoint = "Administrator permissions are needed"
			step("restore", "warn", out.RestorePoint)
		} else if r := s.Machine.RestorePoint(ctx, "ATLAS: "+p.Name); r.OK {
			out.RestorePoint = "created"
			step("restore", "done", "")
		} else {
			out.RestorePoint = trunc(firstNonEmpty(r.Msg, r.Reason), 200)
			step("restore", "warn", out.RestorePoint)
		}
	} else {
		out.RestorePoint = "skipped"
		step("restore", "skipped", "")
	}
	if ctx.Err() != nil {
		out.Cancelled = true
		return out, nil
	}
	if s.un != nil {
		step("close", "running", "")
		out.Closed = s.un.CloseProcesses(p)
		step("close", "done", strings.Join(out.Closed, ", "))
	} else {
		step("close", "skipped", "")
	}
	// Forced skips a broken uninstaller; a Store app has none to skip.
	runIt := (opts.Mode != "forced" && opts.Mode != "package") || p.Source == SourceStore
	still := false
	if runIt && s.un != nil {
		step("uninstall", "running", "")
		w := s.watch(p, progress, core.UninstallProgress{ID: p.ID, Step: "uninstall", Status: "running"})
		r := s.un.Run(ctx, p, opts.Mode == "quiet", w)
		s.unwatch(p.ID)
		out.Run = &r
		switch {
		case r.Cancelled:
			step("uninstall", "warn", "Cancelled")
			out.Cancelled = true
			return out, nil
		case r.Abandoned:
			step("uninstall", "warn", "ATLAS stopped waiting")
			out.Cancelled, out.Abandoned = true, true
			return out, nil
		case r.OK:
			step("uninstall", "done", "")
		case r.StillRegistered:
			step("uninstall", "warn", "The program is still registered")
		default:
			step("uninstall", "warn", r.Error)
		}
		s.log("uninstall", p.Name, map[string]any{"ok": r.OK, "seconds": r.Seconds, "mode": opts.Mode})
		still = r.StillRegistered
	} else if opts.Mode == "package" {
		step("uninstall", "done", "Removed by its package manager")
		s.log("uninstall", p.Name, map[string]any{"ok": true, "mode": "package"})
	} else {
		step("uninstall", "skipped", "")
		s.log("uninstall", p.Name, map[string]any{"ok": true, "mode": "forced"})
	}
	step("scan", "running", "")
	sc := s.scanInto(p.ID, p, level, &still, func(f float64, label string) {
		progress(core.UninstallProgress{ID: p.ID, Step: "scan", Status: "running", Detail: label})
	})
	step("scan", "done", plural(len(sc.Items), "item", "items"))
	out.Scan, out.StillRegistered = &sc, still
	return out, nil
}

func firstNonEmpty(a ...string) string {
	for _, s := range a {
		if s != "" {
			return s
		}
	}
	return ""
}

// BatchUninstall uninstalls several programs in turn (silently where they
// can), each followed by a safe-level leftover search. One that fails
// doesn't stop the others.
func (s *Engine) BatchUninstall(ctx context.Context, ps []Program, quiet bool, progress func(core.UninstallProgress)) ([]core.UninstallResult, error) {
	if s.un == nil {
		return nil, ErrNeedsPackageManager
	}
	if progress == nil {
		progress = func(core.UninstallProgress) {}
	}
	if s.Settings().RestorePoint && s.Machine.Admin() {
		progress(core.UninstallProgress{Step: "restore", Status: "running"})
		r := s.Machine.RestorePoint(ctx, fmt.Sprintf("ATLAS: %d programs", len(ps)))
		st := "done"
		if !r.OK {
			st = "warn"
		}
		progress(core.UninstallProgress{Step: "restore", Status: st, Detail: trunc(r.Msg, 200)})
	}
	var results []core.UninstallResult
	for i, p := range ps {
		if ctx.Err() != nil {
			break
		}
		here := core.UninstallProgress{ID: p.ID, Index: i, Total: len(ps), Status: "running", Step: "uninstall", Detail: p.Name}
		progress(here)
		res := core.UninstallResult{Program: p, Mode: "batch"}
		status := "done"
		func() {
			if p.Protected != nil && p.Protected.Blocked {
				res.Err, status = "Essential Windows component", "error"
				return
			}
			s.un.CloseProcesses(p)
			w := s.watch(p, progress, here)
			r := s.un.Run(ctx, p, quiet && p.CanQuiet, w)
			s.unwatch(p.ID)
			res.Run = &r
			s.log("uninstall", p.Name, map[string]any{"ok": r.OK, "mode": "batch"})
			if r.Abandoned && r.StillRegistered {
				res.Abandoned, status = true, "warn"
				return
			}
			if r.Cancelled {
				res.Cancelled, status = true, "warn"
				return
			}
			sc := here
			sc.Step = "scan"
			progress(sc)
			still := r.StillRegistered
			scan := s.scanInto(p.ID, p, LevelSafe, &still, nil)
			res.Scan, res.StillRegistered = &scan, still
			if !r.OK {
				status = "warn"
			}
		}()
		results = append(results, res)
		end := here
		end.Step, end.Status = "end", status
		progress(end)
	}
	return results, nil
}

// ---- quarantine ---------------------------------------------------------------------

// Quarantine lists the removals, newest first.
func (s *Engine) Quarantine() []core.QuarantineSession { return s.q.Sessions() }

// Restore puts back a session, or some of its items.
func (s *Engine) Restore(ctx context.Context, sid string, only []int, progress func(float64, string)) (core.RestoreResult, error) {
	r, err := s.q.Restore(sid, only, progress)
	if err == nil {
		s.log("restore", s.sessionName(sid), map[string]any{"ok": r.OK, "failed": r.Failed, "partial": only != nil})
	}
	return r, err
}

// sessionName is the program a quarantine session is of.
func (s *Engine) sessionName(sid string) string {
	if m, err := s.q.load(sid); err == nil && m.Program != "" {
		return m.Program
	}
	return sid
}

// ErrWaitingRestart: files still move into this session at the next restart.
var ErrWaitingRestart = errors.New("Restart the PC first: some files are still waiting to be moved to the quarantine")

// DeleteSession deletes a session for good — never one still waiting for
// the restart that moves its files in.
func (s *Engine) DeleteSession(sid string) error {
	for _, ss := range s.q.Sessions() {
		if ss.ID == sid && ss.WaitingRestart {
			return ErrWaitingRestart
		}
	}
	name := s.sessionName(sid)
	if err := s.q.DeleteSession(sid); err != nil {
		return err
	}
	s.log("delete_session", name, nil)
	return nil
}

// EmptyQuarantine deletes every session it can and says how many items
// went.
func (s *Engine) EmptyQuarantine() (int, error) {
	n, kept := 0, 0
	for _, ss := range s.q.Sessions() {
		if ss.WaitingRestart {
			kept++
			continue
		}
		if s.q.DeleteSession(ss.ID) == nil {
			n += ss.Count
		}
	}
	s.log("empty", "Quarantine emptied", map[string]any{"items": n, "kept": kept})
	if kept > 0 {
		return n, ErrWaitingRestart
	}
	return n, nil
}

// ---- watched installs -----------------------------------------------------------------

// WatchStart takes the snapshot before an install.
func (s *Engine) WatchStart(ctx context.Context, name string) (core.WatchTrace, error) {
	return s.mon.Start(name)
}

// WatchStop compares with the snapshot and keeps the trace.
func (s *Engine) WatchStop(ctx context.Context, id string) (core.WatchTrace, error) {
	t, err := s.mon.Stop(id)
	if err == nil {
		s.log("watch", t.Name, map[string]any{"items": t.Count})
	}
	return t, err
}

// WatchCancel forgets a watch that is still running.
func (s *Engine) WatchCancel(id string) error { return s.mon.Delete(id) }

// Traces are the watched installs.
func (s *Engine) Traces() []core.WatchTrace { return s.mon.Traces() }

// DeleteTrace forgets a watched install (nothing on the PC changes).
func (s *Engine) DeleteTrace(id string) error { return s.mon.Delete(id) }

// TraceScan is what a watched install left that still exists, ready to
// review and remove like a search.
func (s *Engine) TraceScan(ctx context.Context, id string) (core.LeftoverScan, error) {
	name := "Watched install"
	for _, t := range s.mon.Traces() {
		if t.ID == id {
			name = t.Name
		}
	}
	items, err := s.mon.Items(id, s.all())
	if err != nil {
		return core.LeftoverScan{}, err
	}
	key := "trace:" + id
	p := Program{ID: key, Name: name}
	var total int64
	for _, it := range items {
		if it.Blocked == "" {
			total += it.Size
		}
	}
	s.mu.Lock()
	s.scans[key] = scanEntry{program: p, items: items}
	s.mu.Unlock()
	return core.LeftoverScan{Key: key, Program: p, Items: items, Level: LevelSafe, TotalSize: total}, nil
}
