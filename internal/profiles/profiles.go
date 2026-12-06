// Package profiles is StellarHub's Normal, Gaming and Quiet profiles
// (engine/profiles.py, GPL-3.0).
//
// Switching to Gaming or Quiet sets the power mode for the power source the
// PC runs on, turns Windows notifications off, makes sure Game Mode is on
// and asks the apps in the profile's list to close, as each profile's
// settings say. Going back to Normal puts each value back only if it is
// still what the profile set: a change you made meanwhile wins.
//
// Safety, as in StellarHub:
//   - Write-ahead: active.json says what is about to change before each
//     change, so a crash at any point is undone at the next start. For the
//     notifications a RunOnce entry ("atlas -restore-profile") undoes it at
//     the next sign-in even if ATLAS never opens again.
//   - Only your own apps are closed, never Windows', security, audio or
//     handheld-control software, ATLAS itself, the antivirus Windows
//     Security Center reports, nor the app in full screen now. They are
//     asked to close (WM_CLOSE); one that still shows a window (unsaved work)
//     is left alone, never killed.
package profiles

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/deepakraj1207/atlas/internal/config"
	"github.com/deepakraj1207/atlas/internal/core"
)

// The power modes' GUIDs (StellarHub's POWER_GUID).
const (
	guidBest       = "ded574b5-45a0-4f42-8737-46345c09c238"
	guidEfficiency = "961cc777-2547-4f9d-8174-7d86181b8a7a"
	guidBalanced   = "00000000-0000-0000-0000-000000000000"
)

var powerGUID = map[string]string{"best": guidBest, "efficiency": guidEfficiency}

// Waits for the apps to close: after WM_CLOSE, and for a windowless (tray)
// app after it is asked to end.
var (
	closeWait = 5 * time.Second
	termWait  = 3 * time.Second
)

// deny are the programs a profile never closes, whatever the saved list
// says. Lower case, without .exe; a trailing * is a prefix.
var deny = []string{"explorer", "sihost", "ctfmon", "dwm", "shellexperiencehost", "startmenuexperiencehost", "searchhost",
	"textinputhost", "securityhealthsystray", "runtimebroker", "applicationframehost", "msedgewebview2", "audiodg",
	"armourycrate*", "roglivservice", "roglive*", "asusoptimization", "legionspace*", "msi.centralserver",
	"nvdisplay.container", "radeonsoftware", "amdrsserv", "rtkauduservice*",
	"atlas*", "windowsterminal", "openconsole", "cmd", "powershell", "pwsh", "wt",
	"csrss", "winlogon", "lsass", "services", "smss", "svchost", "wininit", "fontdrvhost", "conhost",
	"msmpeng", "nissrv", "securityhealthservice", "mpdefendercoreservice", "smartscreen", "taskmgr", "logonui"}

// errNeedAdmin: the power mode of the other power source can only be
// changed as administrator.
var errNeedAdmin = errors.New("needs administrator")

// proc is a running process.
type proc struct {
	PID  uint32
	Name string // e.g. Discord.exe
	Path string
	Mem  uint64
	// Own: started by you, outside the Windows folder, not ATLAS.
	Own bool
}

// platform is the part of Windows a profile changes.
type platform interface {
	supported() bool
	// source is "ac" or "dc".
	source() string
	// overlay is the power mode set for each source and the effective
	// one now, as lower-case GUIDs.
	overlay() (ac, dc, now string, err error)
	// setOverlay sets src's power mode; the source the PC isn't on needs
	// administrator (errNeedAdmin).
	setOverlay(guid, src string) error
	// planBalanced: the power modes only work on the Balanced plan.
	planBalanced() (bool, error)
	// gameMode is AutoGameModeEnabled: 0, 1, or -1 when not set (on).
	gameMode() (int, error)
	setGameMode(v int) error
	// toast is ToastEnabled: "0", "1" or "" when not set.
	toast() (string, error)
	setToast(v string) error
	runOnce(on bool) error
	procs() ([]proc, error)
	// windows are the visible top-level windows of each process.
	windows() map[uint32][]uintptr
	postClose(h uintptr)
	// foregroundFull is the process in full screen in the foreground now.
	foregroundFull() uint32
	alive(pid uint32) bool
	terminate(pid uint32) error
	// antivirus are the antivirus programs Windows Security Center knows,
	// lower case without .exe.
	antivirus() map[string]bool
	start(path string) error
	isFile(path string) bool
	elevated() bool
}

// record is active.json.
type record struct {
	V      int         `json:"v"`
	Name   string      `json:"name"`
	At     int64       `json:"at"`
	Set    setVals     `json:"set"`
	Prev   prevVals    `json:"prev"`
	Closed []closedApp `json:"closed"`
	Seen   []string    `json:"seen"`
	RunOn  bool        `json:"runonce,omitempty"`
}

type setVals struct {
	Calm     bool              `json:"calm"`
	Lite     bool              `json:"lite"`
	Reopen   bool              `json:"reopen"`
	Power    string            `json:"power,omitempty"`
	Overlay  map[string]string `json:"overlay,omitempty"`
	GameMode *int              `json:"gameMode,omitempty"`
	Toast    *string           `json:"toast,omitempty"`
}

type prevVals struct {
	Overlay  map[string]string `json:"overlay,omitempty"`
	GameMode *int              `json:"gameMode,omitempty"`
	Toast    *string           `json:"toast,omitempty"`
}

type closedApp struct {
	Exe  string `json:"exe"`
	Name string `json:"name"`
	Path string `json:"path"`
}

// Service switches profiles.
type Service struct {
	dir     string
	cfgPath string
	p       platform
	log     *slog.Logger
	rec     core.ActivityRecorder
	now     func() time.Time

	mu   sync.Mutex
	note bool // a profile was undone at start: said once
}

// New returns the service. dir holds active.json; cfgPath is the settings
// file each profile's settings are read from.
func New(dir, cfgPath string, rec core.ActivityRecorder, log *slog.Logger) *Service {
	return newService(dir, cfgPath, newPlatform(), rec, log)
}

func newService(dir, cfgPath string, p platform, rec core.ActivityRecorder, log *slog.Logger) *Service {
	if log == nil {
		log = slog.New(slog.NewTextHandler(os.Stderr, nil))
	}
	return &Service{dir: dir, cfgPath: cfgPath, p: p, log: log, rec: rec, now: time.Now}
}

// Supported is false where profiles can't change anything (not Windows).
func (s *Service) Supported() bool { return s.p.supported() }

func (s *Service) file() string    { return filepath.Join(s.dir, "active.json") }
func (s *Service) pending() string { return filepath.Join(s.dir, "pending.json") }

func (s *Service) config() config.ProfilesConfig {
	if s.cfgPath == "" {
		return config.DefaultProfiles()
	}
	return config.Load(s.cfgPath).Config.Profiles
}

// read is the profile that is on, or nil.
func (s *Service) read() *record {
	b, err := os.ReadFile(s.file())
	if err != nil {
		return nil
	}
	var r record
	if json.Unmarshal(b, &r) != nil || (r.Name != config.ProfileGaming && r.Name != config.ProfileQuiet) {
		return nil
	}
	return &r
}

func (s *Service) save(r *record) {
	if err := writeJSON(s.file(), r); err != nil {
		s.log.Error("save profile state", "error", err)
	}
}

// Active is "normal", "gaming" or "quiet".
func (s *Service) Active() string {
	if r := s.read(); r != nil {
		return r.Name
	}
	return config.ProfileNormal
}

// Calm is true while a profile with "Calm ATLAS" is on: scheduled tasks
// wait. It reads the file, so the background Scheduled Tasks process sees
// it too.
func (s *Service) Calm() bool {
	r := s.read()
	return r != nil && r.Set.Calm
}

// State is the profile that is on, for the header, the chooser and
// Settings.
func (s *Service) State() core.ProfileState {
	st := core.ProfileState{Active: config.ProfileNormal, Src: s.p.source()}
	if r := s.read(); r != nil {
		st.Active, st.Calm, st.Lite = r.Name, r.Set.Calm, r.Set.Lite
		st.Since = time.Unix(r.At, 0)
	}
	s.mu.Lock()
	st.Leftover, s.note = s.note, false
	s.mu.Unlock()
	return st
}

// Closes is which running apps switching to name would close now.
func (s *Service) Closes(name string) []string {
	c, ok := s.config().Of(name)
	if !ok || name == s.Active() {
		return nil
	}
	var out []string
	for _, t := range s.targets(c.Apps) {
		out = append(out, t.app.Name)
	}
	return out
}

// Denied is true for what a profile never closes, even if the list has it.
func (s *Service) Denied(exe string) bool {
	n := base(exe)
	if n == "" {
		return true
	}
	for _, d := range deny {
		if strings.HasSuffix(d, "*") && strings.HasPrefix(n, strings.TrimSuffix(d, "*")) || n == d {
			return true
		}
	}
	return false
}

func base(exe string) string {
	if strings.TrimSpace(exe) == "" {
		return ""
	}
	n := strings.ToLower(filepath.Base(strings.ReplaceAll(exe, `\`, "/")))
	return strings.TrimSuffix(n, ".exe")
}

type target struct {
	app   config.ProfileApp
	procs []proc
}

// targets are the listed apps that are running and may be closed: the
// saved list checked again here, only your own processes, never the one in
// full screen.
func (s *Service) targets(apps []config.ProfileApp) []target {
	wanted := map[string]config.ProfileApp{}
	var order []string
	for _, a := range config.CleanProfileApps(apps) {
		if !s.Denied(a.Exe) {
			k := strings.ToLower(a.Exe)
			wanted[k] = a
			order = append(order, k)
		}
	}
	if len(wanted) == 0 {
		return nil
	}
	ps, err := s.p.procs()
	if err != nil {
		s.log.Error("list processes", "error", err)
		return nil
	}
	found := map[string][]proc{}
	for _, p := range ps {
		if n := strings.ToLower(p.Name); wanted[n].Exe != "" {
			found[n] = append(found[n], p)
		}
	}
	if len(found) == 0 {
		return nil
	}
	av, full := s.p.antivirus(), s.p.foregroundFull()
	var out []target
	for _, n := range order {
		if len(found[n]) == 0 || av[base(n)] {
			continue
		}
		var ok []proc
		inFull := false
		for _, p := range found[n] {
			if p.PID == full && full != 0 {
				inFull = true
			}
			if p.PID != full && p.Own {
				ok = append(ok, p)
			}
		}
		if len(ok) > 0 && !inFull {
			out = append(out, target{wanted[n], ok})
		}
	}
	return out
}

func exePath(ps []proc) string {
	for _, p := range ps {
		if p.Path != "" {
			return p.Path
		}
	}
	return ""
}

// closeApps asks each app to close: WM_CLOSE to its windows, then a wait.
// One that still shows a window (a "Save?" prompt) is left alone; one
// still running with no window (a tray app) is asked to end.
func (s *Service) closeApps(ts []target) (closed []closedApp, refused []string) {
	wins := s.p.windows()
	posted := false
	for _, t := range ts {
		for _, p := range t.procs {
			for _, h := range wins[p.PID] {
				s.p.postClose(h)
				posted = true
			}
		}
	}
	anyAlive := func(ps []proc) bool {
		for _, p := range ps {
			if s.p.alive(p.PID) {
				return true
			}
		}
		return false
	}
	all := func() []proc {
		var out []proc
		for _, t := range ts {
			out = append(out, t.procs...)
		}
		return out
	}
	if posted {
		waitUntil(closeWait, func() bool { return !anyAlive(all()) })
		wins = s.p.windows()
	}
	var term []target
	for _, t := range ts {
		var left []proc
		for _, p := range t.procs {
			if s.p.alive(p.PID) {
				left = append(left, p)
			}
		}
		entry := closedApp{Exe: t.app.Exe, Name: t.app.Name, Path: exePath(t.procs)}
		switch {
		case len(left) == 0:
			closed = append(closed, entry)
		case hasWindow(wins, left):
			refused = append(refused, t.app.Name) // a window is still up: never killed
		default:
			term = append(term, target{t.app, left})
		}
	}
	if len(term) > 0 {
		for _, t := range term {
			for _, p := range t.procs {
				_ = s.p.terminate(p.PID)
			}
		}
		waitUntil(termWait, func() bool {
			for _, t := range term {
				if anyAlive(t.procs) {
					return false
				}
			}
			return true
		})
		for _, t := range term {
			if anyAlive(t.procs) {
				refused = append(refused, t.app.Name)
			} else {
				closed = append(closed, closedApp{Exe: t.app.Exe, Name: t.app.Name, Path: exePath(t.procs)})
			}
		}
	}
	return closed, refused
}

func hasWindow(wins map[uint32][]uintptr, ps []proc) bool {
	for _, p := range ps {
		if len(wins[p.PID]) > 0 {
			return true
		}
	}
	return false
}

func waitUntil(d time.Duration, done func() bool) {
	end := time.Now().Add(d)
	for time.Now().Before(end) && !done() {
		time.Sleep(200 * time.Millisecond)
	}
}

// reopen opens again the apps this profile closed whose file is still there
// and that are not running. Never from an elevated ATLAS: they would start
// as administrator.
func (s *Service) reopen(closed []closedApp, skip map[string]bool) int {
	if len(closed) == 0 || s.p.elevated() {
		return 0
	}
	running := map[string]bool{}
	if ps, err := s.p.procs(); err == nil {
		for _, p := range ps {
			running[strings.ToLower(p.Name)] = true
		}
	}
	n := 0
	for _, c := range closed {
		exe, path := strings.ToLower(c.Exe), c.Path
		if exe == "" || skip[exe] || running[exe] || s.Denied(exe) || !strings.HasSuffix(strings.ToLower(path), ".exe") {
			continue
		}
		if strings.ToLower(filepath.Base(strings.ReplaceAll(path, `\`, "/"))) != exe || !s.p.isFile(path) {
			continue
		}
		if err := s.p.start(path); err != nil {
			s.log.Error("reopen app", "app", c.Name, "error", err)
			continue
		}
		n++
	}
	return n
}

// Apply switches to a profile. The same one again changes nothing; another
// one goes through Normal first.
func (s *Service) Apply(ctx context.Context, name string, progress func(string)) core.ProfileResult {
	if name != config.ProfileNormal && name != config.ProfileGaming && name != config.ProfileQuiet {
		return core.ProfileResult{Active: s.Active(), Steps: []core.ProfileStep{{K: "busy", St: "bad"}}}
	}
	if progress == nil {
		progress = func(string) {}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := s.read()
	if cur != nil && cur.Name == name {
		return core.ProfileResult{OK: true, Active: name, Again: true}
	}
	if cur == nil && name == config.ProfileNormal {
		return core.ProfileResult{OK: true, Active: config.ProfileNormal, Again: true}
	}
	cfg := s.config()
	var steps []core.ProfileStep
	if cur != nil { // Gaming → Quiet: back to Normal first; the apps the next one closes aren't reopened
		progress("restore")
		skip := map[string]bool{}
		if c, ok := cfg.Of(name); ok {
			for _, a := range c.Apps {
				skip[strings.ToLower(a.Exe)] = true
			}
		}
		steps = append(steps, s.restoreLocked(cur, true, skip).Steps...)
	}
	if name == config.ProfileNormal {
		res := core.ProfileResult{OK: !hasBad(steps), Active: name, Steps: steps}
		s.record(res)
		return res
	}
	p, _ := cfg.Of(name)
	rec := &record{V: 1, Name: name, At: s.now().Unix(), Set: setVals{Calm: p.Calm, Lite: p.Lite, Reopen: p.Reopen}}
	s.save(rec) // write-ahead: from here a crash is undone at the next start
	progress("power")
	steps = append(steps, s.powerStep(rec, p))
	if p.GameMode {
		steps = append(steps, s.gameModeStep(rec))
	}
	if p.Mute {
		steps = append(steps, s.muteStep(rec))
	}
	progress("apps")
	res := core.ProfileResult{OK: true, Active: name}
	if ts := s.targets(p.Apps); len(ts) > 0 {
		for _, t := range ts {
			rec.Closed = append(rec.Closed, closedApp{Exe: t.app.Exe, Name: t.app.Name, Path: exePath(t.procs)})
		}
		s.save(rec) // what may be closed, before closing: a crash mid-close still reopens them
		closed, refused := s.closeApps(ts)
		rec.Closed = closed
		s.save(rec)
		st := "ok"
		if len(refused) > 0 {
			st = "warn"
		}
		steps = append(steps, core.ProfileStep{K: "apps", St: st, N: len(closed), Refused: refused})
		res.Closed, res.Refused = len(closed), refused
	}
	progress("done")
	res.Steps = steps
	s.record(res)
	return res
}

func hasBad(steps []core.ProfileStep) bool {
	for _, x := range steps {
		if x.St == "bad" {
			return true
		}
	}
	return false
}

func (s *Service) powerStep(rec *record, p config.ProfileConfig) core.ProfileStep {
	want := powerGUID[p.Power]
	if want == "" {
		return core.ProfileStep{K: "power", St: "keep"}
	}
	if ok, err := s.p.planBalanced(); err == nil && !ok {
		return core.ProfileStep{K: "power", St: "skip", Why: "plan"} // your power plan decides the power mode
	}
	rec.Set.Power = want
	if err := s.powerSource(rec, s.p.source()); err != nil {
		s.log.Error("profile power mode", "error", err)
		return core.ProfileStep{K: "power", St: "bad"}
	}
	return core.ProfileStep{K: "power", St: "ok"}
}

// powerSource sets the profile's power mode for the source the PC runs on,
// once per source (Tick calls it again when the PC is plugged in or
// unplugged). What was there is kept to put back.
func (s *Service) powerSource(rec *record, src string) error {
	want := rec.Set.Power
	for _, x := range rec.Seen {
		if x == src {
			return nil
		}
	}
	if want == "" {
		return nil
	}
	rec.Seen = append(rec.Seen, src)
	prev, err := s.overlayOf(src)
	if err != nil {
		s.save(rec)
		return err
	}
	if prev != "" && prev != want {
		if rec.Prev.Overlay == nil {
			rec.Prev.Overlay = map[string]string{}
		}
		if rec.Set.Overlay == nil {
			rec.Set.Overlay = map[string]string{}
		}
		rec.Prev.Overlay[src], rec.Set.Overlay[src] = prev, want
		s.save(rec) // write-ahead
		return s.p.setOverlay(want, src)
	}
	s.save(rec)
	return nil
}

// overlayOf is the power mode in use for src: the effective one when the
// PC runs on it.
func (s *Service) overlayOf(src string) (string, error) {
	ac, dc, now, err := s.p.overlay()
	if err != nil {
		return "", err
	}
	if src == s.p.source() && now != "" {
		return now, nil
	}
	if src == "dc" {
		return dc, nil
	}
	return ac, nil
}

func (s *Service) gameModeStep(rec *record) core.ProfileStep {
	v, err := s.p.gameMode()
	if err != nil {
		return core.ProfileStep{K: "gameMode", St: "skip", Why: "unsupported"}
	}
	if v == 0 { // not set is Windows' default: on
		zero, one := 0, 1
		rec.Prev.GameMode, rec.Set.GameMode = &zero, &one
		s.save(rec)
		if err := s.p.setGameMode(1); err != nil {
			s.log.Error("profile game mode", "error", err)
			return core.ProfileStep{K: "gameMode", St: "skip", Why: "unsupported"}
		}
	}
	return core.ProfileStep{K: "gameMode", St: "ok"}
}

func (s *Service) muteStep(rec *record) core.ProfileStep {
	prev, err := s.p.toast()
	if err != nil {
		s.log.Error("profile notifications", "error", err)
		return core.ProfileStep{K: "mute", St: "bad"}
	}
	off := "0"
	rec.Prev.Toast, rec.Set.Toast, rec.RunOn = &prev, &off, true
	s.save(rec)
	if err := s.p.runOnce(true); err != nil {
		s.log.Error("profile restore at sign-in", "error", err)
	}
	if err := s.p.setToast("0"); err != nil {
		s.log.Error("profile notifications", "error", err)
		return core.ProfileStep{K: "mute", St: "bad"}
	}
	return core.ProfileStep{K: "mute", St: "ok"}
}

// Restore goes back to Normal. Safe at any time and more than once (quit).
// reopen=false: the apps it closed stay closed.
func (s *Service) Restore(_ context.Context, reopen bool) core.ProfileResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := s.read()
	if cur == nil {
		return core.ProfileResult{OK: true, Active: config.ProfileNormal}
	}
	res := s.restoreLocked(cur, reopen, nil)
	s.record(res)
	return res
}

// restoreLocked puts back each value only if it is still what the profile
// set. Every step is tried even if one fails.
func (s *Service) restoreLocked(rec *record, reopen bool, skip map[string]bool) core.ProfileResult {
	var steps []core.ProfileStep
	src := s.p.source()
	for k, set := range rec.Set.Overlay {
		back := rec.Prev.Overlay[k]
		cur, err := s.overlayOf(k)
		if err != nil {
			s.log.Error("restore power mode", "error", err)
			steps = append(steps, core.ProfileStep{K: "power", St: "bad"})
			continue
		}
		if back == "" || cur != set {
			continue // you changed it meanwhile: yours wins
		}
		if err := s.p.setOverlay(back, k); err != nil {
			if errors.Is(err, errNeedAdmin) && k != src {
				s.addPending(k, set, back) // when the PC runs on that source (Tick)
				continue
			}
			s.log.Error("restore power mode", "error", err)
			steps = append(steps, core.ProfileStep{K: "power", St: "bad"})
		}
	}
	if rec.Set.GameMode != nil {
		if v, err := s.p.gameMode(); err == nil && v == *rec.Set.GameMode && rec.Prev.GameMode != nil {
			if err := s.p.setGameMode(*rec.Prev.GameMode); err != nil {
				s.log.Error("restore game mode", "error", err)
			}
		}
	}
	if rec.Set.Toast != nil {
		if v, err := s.p.toast(); err == nil && v == *rec.Set.Toast && rec.Prev.Toast != nil {
			if err := s.p.setToast(*rec.Prev.Toast); err != nil {
				s.log.Error("restore notifications", "error", err)
				steps = append(steps, core.ProfileStep{K: "mute", St: "bad"})
			}
		}
	}
	if rec.RunOn {
		if err := s.p.runOnce(false); err != nil {
			s.log.Error("remove restore at sign-in", "error", err)
		}
	}
	opened := 0
	if reopen && rec.Set.Reopen {
		opened = s.reopen(rec.Closed, skip)
	}
	if err := os.Remove(s.file()); err != nil && !errors.Is(err, os.ErrNotExist) {
		s.log.Error("remove profile state", "error", err)
	}
	steps = append(steps, core.ProfileStep{K: "restore", St: "ok", Opened: opened})
	return core.ProfileResult{OK: !hasBad(steps), Active: config.ProfileNormal, Steps: steps}
}

type pendingFile struct {
	Overlay map[string]pendingOverlay `json:"overlay"`
}

type pendingOverlay struct {
	Set  string `json:"set"`
	Prev string `json:"prev"`
}

func (s *Service) addPending(src, set, back string) {
	var d pendingFile
	_ = readJSON(s.pending(), &d)
	if d.Overlay == nil {
		d.Overlay = map[string]pendingOverlay{}
	}
	d.Overlay[src] = pendingOverlay{Set: set, Prev: back}
	if err := writeJSON(s.pending(), d); err != nil {
		s.log.Error("save pending power mode", "error", err)
	}
}

// settlePending puts back a power mode the restore couldn't reach (the other
// source, not administrator) once the PC runs on that source, if it is still
// what the profile set.
func (s *Service) settlePending() {
	var d pendingFile
	if readJSON(s.pending(), &d) != nil {
		return
	}
	src := s.p.source()
	if e, ok := d.Overlay[src]; ok {
		cur, err := s.overlayOf(src)
		if err != nil {
			return
		}
		if cur == e.Set {
			if err := s.p.setOverlay(e.Prev, src); err != nil {
				s.log.Error("pending power mode", "error", err)
				return
			}
		}
		delete(d.Overlay, src)
	}
	if len(d.Overlay) > 0 {
		_ = writeJSON(s.pending(), d)
	} else {
		_ = os.Remove(s.pending())
	}
}

// RestoreLeftOver undoes, at start, a profile still marked on (ATLAS
// closed or crashed while it was on); State says so once unless headless
// (atlas -restore-profile at sign-in). The apps it closed stay closed.
func (s *Service) RestoreLeftOver(headless bool) bool {
	s.settlePending()
	if s.read() == nil {
		return false
	}
	s.Restore(context.Background(), false)
	if !headless {
		s.mu.Lock()
		s.note = true
		s.mu.Unlock()
	}
	return true
}

// Tick: the power source changed while a profile is on (its power mode is
// set for the new source too), or a power mode waits to be put back.
func (s *Service) Tick() {
	if !s.mu.TryLock() {
		return
	}
	defer s.mu.Unlock()
	s.settlePending()
	if rec := s.read(); rec != nil && rec.Set.Power != "" {
		if err := s.powerSource(rec, s.p.source()); err != nil {
			s.log.Error("profile power mode", "error", err)
		}
	}
}

// Candidates are the apps you may add: your own processes with a visible
// window, outside the Windows folder, not ATLAS nor anything never closed,
// largest first, then the apps already chosen.
func (s *Service) Candidates(context.Context) []core.ProfileCandidate {
	cfg := s.config()
	chosen := map[string]config.ProfileApp{}
	var chosenOrder []string
	for _, c := range []config.ProfileConfig{cfg.Gaming, cfg.Quiet} {
		for _, a := range c.Apps {
			k := strings.ToLower(a.Exe)
			if _, ok := chosen[k]; !ok {
				chosen[k] = a
				chosenOrder = append(chosenOrder, k)
			}
		}
	}
	ps, err := s.p.procs()
	if err != nil {
		s.log.Error("list processes", "error", err)
	}
	wins, av := s.p.windows(), s.p.antivirus()
	seen := map[string]*core.ProfileCandidate{}
	var order []string
	for _, p := range ps {
		n := strings.ToLower(p.Name)
		if !strings.HasSuffix(n, ".exe") || s.Denied(n) || av[base(n)] {
			continue
		}
		if c, ok := seen[n]; ok {
			c.Mem += p.Mem
			continue
		}
		if len(wins[p.PID]) == 0 || !p.Own {
			continue
		}
		seen[n] = &core.ProfileCandidate{Exe: p.Name, Name: displayName(p), Mem: p.Mem, Running: true}
		order = append(order, n)
	}
	var out []core.ProfileCandidate
	for _, n := range order {
		out = append(out, *seen[n])
	}
	sortByMem(out)
	for _, k := range chosenOrder {
		if _, ok := seen[k]; !ok {
			a := chosen[k]
			out = append(out, core.ProfileCandidate{Exe: a.Exe, Name: a.Name})
		}
	}
	for i := range out {
		_, out[i].Chosen = chosen[strings.ToLower(out[i].Exe)]
	}
	if len(out) > 80 {
		out = out[:80]
	}
	return out
}

func displayName(p proc) string {
	return strings.TrimSuffix(strings.TrimSuffix(p.Name, ".exe"), ".EXE")
}

func sortByMem(cs []core.ProfileCandidate) {
	for i := 1; i < len(cs); i++ {
		for j := i; j > 0 && cs[j].Mem > cs[j-1].Mem; j-- {
			cs[j], cs[j-1] = cs[j-1], cs[j]
		}
	}
}

// record writes the switch to the activity history.
func (s *Service) record(r core.ProfileResult) {
	if s.rec == nil || r.Again {
		return
	}
	a := core.Activity{Kind: "profiles.switch", Title: Summary(r), Outcome: core.OutcomeSuccess, Summary: "Profiles", At: s.now()}
	if !r.OK {
		a.Outcome = core.OutcomeFailed
	}
	if _, err := s.rec.AddActivity(context.Background(), a); err != nil {
		s.log.Error("record activity", "error", err)
	}
}

// Summary is one line about a switch, as StellarHub's toast.
func Summary(r core.ProfileResult) string {
	head := map[string]string{config.ProfileGaming: "Gaming profile on", config.ProfileQuiet: "Quiet profile on"}[r.Active]
	if head == "" {
		head = "Back to normal. Everything is as it was."
	}
	parts := []string{head}
	switch {
	case r.Closed == 1:
		parts = append(parts, "1 app closed")
	case r.Closed > 1:
		parts = append(parts, itoa(r.Closed)+" apps closed")
	}
	for _, st := range r.Steps {
		if st.K == "power" && st.St == "skip" {
			parts = append(parts, "Your power plan decides the power mode.")
		}
	}
	for _, app := range r.Refused {
		parts = append(parts, app+" didn’t close: it may have unsaved work.")
	}
	for _, st := range r.Steps {
		if st.K == "power" && st.St == "bad" {
			parts = append(parts, "Couldn’t change the power mode. The rest is on.")
		}
		if st.K == "mute" && st.St == "bad" {
			parts = append(parts, "Couldn’t turn the notifications off.")
		}
	}
	return strings.Join(parts, " · ")
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func readJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// writeJSON writes atomically and flushes, so it is on disk before the
// change it announces is made.
func writeJSON(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	var last error
	for range 5 { // an antivirus or indexer may hold the file a moment
		if last = os.Rename(tmp.Name(), path); last == nil {
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	os.Remove(tmp.Name())
	return last
}
