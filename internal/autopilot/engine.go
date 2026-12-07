// Package autopilot runs Scheduled Tasks (StellarHub's Autopilot,
// engine/autopilot.py): it keeps the routines, notices their triggers,
// checks their conditions, runs their steps and keeps a log.
//
// ATLAS's rule for runs nobody asked for just now: steps that only read
// (checking for drivers, analysing a drive, finding duplicates…) run;
// steps that change the PC are prepared and wait for you, and run only
// after you confirm them in ATLAS. "Run now" runs every step, after the
// preview ATLAS shows.
package autopilot

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/routines"
)

// Deps are the services routines use.
type Deps struct {
	DataDir  string
	Exe      string
	Home     string
	Elevated bool
	// Background is true in "atlas -autopilot".
	Background bool
	// Calm is true while a profile with "Calm ATLAS" is on (Gaming by
	// default): runs wait as in full screen, and only errors notify.
	Calm func() bool
	// OnTick runs on every check while this process runs the routines (the
	// weekly report).
	OnTick func(ctx context.Context)

	Junk      core.JunkService
	Drivers   core.DriverService
	Storage   core.StorageService
	Optimizer core.OptimizerService
	Updates   core.UpdateService
	Monitor   core.MonitorService
	Rec       core.ActivityRecorder
	Log       *slog.Logger
}

// CatchUp is how late a timed routine may still run (the PC was off or
// asleep at the time): StellarHub's 12 hours.
const CatchUp = 12 * time.Hour

// Tick is how often triggers are checked.
var Tick = 10 * time.Second

// Service implements core.AutopilotService.
type Service struct {
	d     Deps
	p     probe
	log   *slog.Logger
	now   func() time.Time
	retry time.Duration // between attempts of a failed step

	mu      sync.Mutex // state file, running, queue
	running map[string]bool
	queue   []queued
	wake    chan struct{}
	holding bool
}

type queued struct {
	rid, reason string
	prio        int
}

// New creates the service.
func New(d Deps) *Service { return newService(d, newProbe()) }

func newService(d Deps, p probe) *Service {
	log := d.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Service{d: d, p: p, log: log, now: time.Now, retry: 5 * time.Second,
		running: map[string]bool{}, wake: make(chan struct{}, 1)}
}

var _ core.AutopilotService = (*Service)(nil)

// ---------------------------------------------------------------- settings

func (s *Service) Routines() ([]core.Routine, error) { return s.loadRoutines() }

func (s *Service) SaveRoutines(rs []core.Routine) error {
	if s.d.DataDir == "" {
		return fmt.Errorf("ATLAS has no data folder to keep routines in")
	}
	for i := range rs {
		fix(&rs[i])
	}
	defer s.lock()()
	return writeJSON(s.path(routinesFile), rs)
}

func (s *Service) Notify() core.NotifySettings {
	n := routines.DefaultNotifySettings()
	_ = readJSON(s.path(notifyFile), &n)
	return n
}

func (s *Service) SaveNotify(n core.NotifySettings) error {
	defer s.lock()()
	return writeJSON(s.path(notifyFile), n)
}

func (s *Service) Log() []core.RunEntry { return s.loadLog() }

func (s *Service) ClearLog() error {
	defer s.lock()()
	return writeJSON(s.path(logFile), []core.RunEntry{})
}

func (s *Service) Decisions() []core.Decision { return s.loadDecisions() }

func (s *Service) Dismiss(id string) error {
	defer s.lock()()
	ds := s.loadDecisions()
	out := ds[:0]
	for _, d := range ds {
		if d.ID != id {
			out = append(out, d)
		}
	}
	return s.saveDecisions(out)
}

// Drives are the drives a trigger or action can look at.
func (s *Service) Drives(ctx context.Context) []string {
	var out []string
	if s.d.Monitor != nil {
		if snap, err := s.d.Monitor.Sample(ctx); err == nil {
			for _, d := range snap.Disks {
				out = append(out, d.Mount)
			}
		}
	}
	if len(out) == 0 {
		out = []string{routines.DefaultDrive}
	}
	return out
}

// ---------------------------------------------------------------- engine

type beat struct {
	PID   int    `json:"pid"`
	Beat  int64  `json:"beat"`
	Where string `json:"where"` // "background" or "app"
}

// alive: a beat younger than a minute from a process that still runs.
func (b beat) alive(now time.Time) bool {
	return b.PID > 0 && now.Unix()-b.Beat < 60 && (b.PID == os.Getpid() || pidAlive(b.PID))
}

// claim makes this process the one that runs routines, unless another
// ATLAS already does.
func (s *Service) claim() bool {
	defer s.lock()()
	var b beat
	_ = readJSON(s.path(engineFile), &b)
	now := s.now()
	if b.PID != os.Getpid() && b.alive(now) {
		s.holding = false
		return false
	}
	where := "app"
	if s.d.Background {
		where = "background"
	}
	if err := writeJSON(s.path(engineFile), beat{PID: os.Getpid(), Beat: now.Unix(), Where: where}); err != nil {
		s.log.Error("routines engine file", "error", err)
	}
	s.holding = true
	return true
}

func (s *Service) release() {
	defer s.lock()()
	var b beat
	if readJSON(s.path(engineFile), &b) == nil && b.PID == os.Getpid() {
		os.Remove(s.path(engineFile))
	}
	s.holding = false
}

// Engine runs routines while ctx lasts, unless another ATLAS does; then it
// waits and takes over when that one stops.
func (s *Service) Engine(ctx context.Context) {
	if s.d.DataDir == "" {
		return
	}
	s.restoreMute(false)
	go s.worker(ctx)
	t := time.NewTicker(Tick)
	defer t.Stop()
	defer s.release()
	for {
		if s.claim() {
			s.tick(ctx)
			if s.d.OnTick != nil {
				s.d.OnTick(ctx)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func prio(p string) int {
	if p == "high" {
		return 0
	}
	return 1
}

func (s *Service) enqueue(rid, reason string, all []core.Routine) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.enqueueLocked(rid, reason, all)
}

func (s *Service) enqueueLocked(rid, reason string, all []core.Routine) bool {
	if s.running[rid] {
		return false
	}
	for _, q := range s.queue {
		if q.rid == rid {
			return false
		}
	}
	p := 1
	for _, r := range all {
		if r.ID == rid {
			p = prio(r.Priority)
		}
	}
	i := sort.Search(len(s.queue), func(i int) bool { return s.queue[i].prio > p })
	s.queue = append(s.queue, queued{})
	copy(s.queue[i+1:], s.queue[i:])
	s.queue[i] = queued{rid: rid, reason: reason, prio: p}
	select {
	case s.wake <- struct{}{}:
	default:
	}
	return true
}

// worker runs queued routines one at a time.
func (s *Service) worker(ctx context.Context) {
	for {
		s.mu.Lock()
		var q *queued
		if len(s.queue) > 0 {
			q = &s.queue[0]
			s.queue = s.queue[1:]
		}
		s.mu.Unlock()
		if q == nil {
			select {
			case <-ctx.Done():
				return
			case <-s.wake:
			}
			continue
		}
		rs, _ := s.loadRoutines()
		for _, r := range rs {
			if r.ID == q.rid {
				s.run(ctx, r, r.Acts, false, false, q.reason, nil)
			}
		}
	}
}

// tick checks every routine's triggers once (StellarHub's _tick).
func (s *Service) tick(ctx context.Context) {
	s.restoreMute(false)
	rs, err := s.loadRoutines()
	if err != nil {
		s.log.Error("routines", "error", err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.loadState()
	now := s.now()
	pr := &probes{s: s, ctx: ctx}
	nt := s.Notify()
	gaming := nt.NoGame && pr.full() > 0 || s.calm()
	known := map[string]bool{}
	for _, r := range rs {
		known[r.ID] = true
	}
	if !gaming {
		for rid, why := range st.Deferred {
			delete(st.Deferred, rid)
			if known[rid] {
				s.enqueueLocked(rid, why+" (held back while something was in full screen)", rs)
			}
		}
	}
	for rid, at := range st.Retry {
		if !known[rid] {
			delete(st.Retry, rid)
		} else if now.Unix() >= at && !gaming {
			delete(st.Retry, rid)
			s.enqueueLocked(rid, "it failed yesterday and is trying again", rs)
		}
	}
	alive := map[string]bool{}
	for _, r := range rs {
		for i, t := range r.Triggers {
			alive[trigKey(r.ID, i, t)] = true
		}
		if !r.On || len(r.Acts) == 0 || paused(r, now) {
			continue
		}
		reason := s.checkTriggers(r, st, now, pr)
		if reason == "" || s.running[r.ID] {
			continue
		}
		ok, lines := s.conds(r, st, pr)
		if !ok {
			var failed []string
			for _, l := range lines {
				if !l.OK {
					failed = append(failed, l.Text)
				}
			}
			why := "a condition was not met"
			if len(failed) > 0 {
				why = failed[0]
			}
			steps := []core.RunStep{{Kind: "ok", Text: "Started because " + reason}}
			for _, f := range failed {
				steps = append(steps, core.RunStep{Kind: "skip", Text: "Not met: " + f})
			}
			s.appendLog(core.RunEntry{ID: logID(), RID: r.ID, When: now, Name: r.Name, Color: r.Color, St: "skip",
				Res: []string{"Skipped: " + why}, Steps: steps})
			continue
		}
		if gaming {
			st.Deferred[r.ID] = reason
			continue
		}
		s.enqueueLocked(r.ID, reason, rs)
	}
	for k := range st.Ev {
		if !alive[k] {
			delete(st.Ev, k)
			delete(st.Fired, k)
		}
	}
	s.saveState(st)
}

// calm is true while a profile with "Calm ATLAS" is on.
func (s *Service) calm() bool { return s.d.Calm != nil && s.d.Calm() }

func paused(r core.Routine, now time.Time) bool {
	if r.PausedUntil == "" {
		return false
	}
	until, err := time.ParseInLocation("2006-01-02", r.PausedUntil, now.Location())
	return err == nil && now.Before(until.AddDate(0, 0, 1))
}

func trigKey(rid string, i int, t core.RoutineItem) string {
	return fmt.Sprintf("%s:%d:%s", rid, i, t.K)
}

func sig(p map[string]any) string {
	keys := make([]string, 0, len(p))
	for k := range p {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		fmt.Fprintf(&b, "%s=%v;", k, p[k])
	}
	return b.String()
}

func bp(v bool) *bool { return &v }

func near(a, b int64) bool { return a-b < 120 && b-a < 120 }

func n1(v float64) string { return fmt.Sprintf("%.1f", v) }

// checkTriggers returns why a routine is due now, or "" (StellarHub's
// _check_triggers). It keeps each trigger's memory in st.
func (s *Service) checkTriggers(r core.Routine, st *state, now time.Time, pr *probes) string {
	reason := ""
	for i, t := range r.Triggers {
		key := trigKey(r.ID, i, t)
		ev := st.Ev[key]
		p := t.P
		init := false
		if ev == nil || ev.Sig != sig(p) { // new or edited: start from now, never fire for the past
			ev = &evState{Sig: sig(p)}
			st.Ev[key] = ev
			st.Fired[key] = now.Unix()
			init = true
		}
		fired := st.Fired[key]
		hit := ""
		switch t.K {
		case "once", "daily", "weekdays", "monthly":
			occ := routines.LastOccurrence(t, now)
			if !occ.IsZero() && occ.Unix() > fired && now.Sub(occ) <= CatchUp {
				hit = "scheduled for " + routines.RelDay(occ, now) + " " + occ.Format("15:04")
				st.Fired[key] = occ.Unix()
			}
		case "everyN":
			every := int64(max(routines.Int(p, "hours"), 1)) * 3600
			if now.Unix()-fired >= every {
				hit = fmt.Sprintf("every %d h", routines.Int(p, "hours"))
				st.Fired[key] = now.Unix()
			}
		case "boot":
			if up, ok := pr.uptime(); ok {
				boot := now.Add(-up).Unix()
				delay := int64(routines.Int(p, "delay")) * 60
				u := int64(up.Seconds())
				switch {
				case init:
					ev.Boot = boot // a new trigger never fires for a startup that already happened
				case !near(ev.Boot, boot) && delay <= u && u <= delay+1800:
					ev.Boot = boot
					hit = routines.System + " started"
				case !near(ev.Boot, boot) && u > delay+1800:
					ev.Boot = boot
				}
			}
		case "login":
			if at, ok := s.p.loginTime(); ok && !near(ev.Login, at.Unix()) {
				if now.Sub(at) <= 30*time.Minute && !init {
					hit = "you signed in"
				}
				ev.Login = at.Unix()
			}
		case "lock", "unlock":
			if cur, ok := pr.locked(); ok {
				prev := ev.V
				ev.V = bp(cur)
				if prev != nil && *prev != cur && cur == (t.K == "lock") {
					hit = map[bool]string{true: "the PC was locked", false: "the PC was unlocked"}[cur]
				}
			}
		case "idle":
			if idle, ok := pr.idle(); ok {
				need := time.Duration(routines.Int(p, "min")) * time.Minute
				if idle < time.Minute {
					ev.Armed = bp(true)
				} else if idle >= need && (ev.Armed == nil || *ev.Armed) {
					ev.Armed = bp(false)
					hit = fmt.Sprintf("%d min without using the PC", int(idle.Minutes()))
				}
			}
		case "plugIn", "plugOut":
			if ac, _, ok := pr.power(); ok {
				prev := ev.V
				ev.V = bp(ac)
				if prev != nil && *prev != ac && ac == (t.K == "plugIn") {
					hit = map[bool]string{true: "the charger was plugged in", false: "the charger was unplugged"}[ac]
				}
			}
		case "batteryBelow":
			if _, pct, ok := pr.power(); ok {
				below := float64(pct) < float64(routines.Int(p, "pct"))
				if below && ev.V != nil && !*ev.V {
					hit = fmt.Sprintf("battery at %d%%", pct)
				}
				ev.V = bp(below)
			}
		case "diskBelow":
			drive := routines.Str(p, "drive")
			if fg, ok := pr.freeGB(drive); ok {
				lim := float64(routines.Int(p, "gb"))
				if fg < lim && (ev.V == nil || !*ev.V) {
					hit = drive + " has " + n1(fg) + " GB free"
					ev.V = bp(true)
				} else if fg >= lim+1 {
					ev.V = bp(false)
				}
			}
		case "download":
			hit = s.downloadDone(ev, routines.Str(p, "folder"))
		case "newDrivers", "newUpdates":
			at, n := pr.pending(t.K)
			if !ev.Ready {
				ev.At, ev.Ready = at, true
			} else if at != 0 && at != ev.At {
				if n > 0 {
					hit = map[bool]string{true: fmt.Sprintf("%d drivers waiting", n), false: fmt.Sprintf("%d apps waiting", n)}[t.K == "newDrivers"]
				}
				ev.At = at
			}
		case "wifi":
			if ssid, ok := pr.wifi(); ok {
				want := strings.TrimSpace(routines.Str(p, "ssid"))
				cur := want != "" && strings.EqualFold(ssid, want)
				if cur && ev.V != nil && !*ev.V {
					hit = "connected to " + ssid
				}
				ev.V = bp(cur)
			}
		case "appOpen", "appClose":
			app := routines.Str(p, "app")
			cur := appRunning(pr.procs(), app)
			prev := ev.V
			ev.V = bp(cur)
			if prev != nil && *prev != cur && cur == (t.K == "appOpen") {
				hit = app + map[bool]string{true: " opened", false: " closed"}[cur]
			}
		case "temp", "ram":
			var val float64
			var ok, over bool
			if t.K == "temp" {
				val, ok = pr.temp(routines.Str(p, "sensor"))
				over = ok && val > float64(routines.Int(p, "deg"))
			} else {
				val, ok = pr.memPct()
				over = ok && val > float64(routines.Int(p, "pct"))
			}
			if over {
				if ev.Since == 0 {
					ev.Since = now.Unix()
				}
				if now.Unix()-ev.Since >= int64(routines.Int(p, "min"))*60 && !ev.Done {
					ev.Done = true
					switch {
					case t.K == "ram":
						hit = fmt.Sprintf("memory at %d%%", int(math.Round(val)))
					case routines.Str(p, "sensor") == "cpu":
						hit = fmt.Sprintf("processor at %d °C", int(math.Round(val)))
					default:
						hit = fmt.Sprintf("graphics card at %d °C", int(math.Round(val)))
					}
				}
			} else if ok {
				ev.Since, ev.Done = 0, false
			}
		}
		if hit != "" && reason == "" {
			reason = hit
		}
	}
	return reason
}

var partial = []string{".crdownload", ".part", ".partial", ".tmp", ".download", ".opdownload"}

// downloadDone: a new file whose size stayed the same for a whole check.
func (s *Service) downloadDone(ev *evState, folder string) string {
	dir := s.downloadsDir(folder)
	ents, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	cur := map[string]int64{}
	for _, e := range ents {
		if !e.Type().IsRegular() {
			continue
		}
		low := strings.ToLower(e.Name())
		skip := false
		for _, x := range partial {
			if strings.HasSuffix(low, x) {
				skip = true
			}
		}
		if info, err := e.Info(); err == nil && !skip {
			cur[e.Name()] = info.Size()
		}
	}
	if !ev.Ready {
		ev.Files, ev.Ready = cur, true
		return ""
	}
	if ev.Pend == nil {
		ev.Pend = map[string]int64{}
	}
	if ev.Files == nil {
		ev.Files = map[string]int64{}
	}
	hit := ""
	names := make([]string, 0, len(cur))
	for n := range cur {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		sz := cur[n]
		if _, seen := ev.Files[n]; seen {
			continue
		}
		if was, ok := ev.Pend[n]; ok && was == sz {
			if hit == "" {
				hit = n + " finished downloading"
			}
			delete(ev.Pend, n)
			ev.Files[n] = sz
		} else {
			ev.Pend[n] = sz
		}
	}
	for n := range ev.Pend {
		if _, ok := cur[n]; !ok {
			delete(ev.Pend, n)
		}
	}
	for n := range ev.Files {
		if _, ok := cur[n]; !ok {
			delete(ev.Files, n)
		}
	}
	return hit
}

func (s *Service) downloadsDir(folder string) string {
	f := strings.TrimSpace(folder)
	switch {
	case f == "" || strings.EqualFold(f, "Downloads"):
		return s.p.downloads()
	case filepath.IsAbs(f):
		return f
	}
	return filepath.Join(s.d.Home, f)
}

// conds evaluates a routine's conditions now (StellarHub's _conds_ok).
func (s *Service) conds(r core.Routine, st *state, pr *probes) (bool, []core.CheckLine) {
	var lines []core.CheckLine
	for _, c := range r.Conds {
		ok, text := s.cond(c, r, st, pr)
		lines = append(lines, core.CheckLine{OK: ok, Text: text})
	}
	if len(lines) == 0 {
		return true, nil
	}
	any_, all := false, true
	for _, l := range lines {
		any_ = any_ || l.OK
		all = all && l.OK
	}
	if r.CondMode == "any" {
		return any_, lines
	}
	return all, lines
}

func (s *Service) cond(c core.RoutineItem, r core.Routine, st *state, pr *probes) (bool, string) {
	p := c.P
	now := s.now()
	switch c.K {
	case "plugged":
		ac, _, ok := pr.power()
		if !ok {
			return true, "this PC has no battery: always plugged in"
		}
		return ac, map[bool]string{true: "it’s plugged in", false: "it’s on battery"}[ac]
	case "battery":
		_, pct, ok := pr.power()
		if !ok {
			return true, "this PC has no battery"
		}
		return pct >= routines.Int(p, "pct"), fmt.Sprintf("the battery is at %d%%", pct)
	case "idle":
		idle, ok := pr.idle()
		if !ok {
			return false, "the system doesn’t say how long the PC has been unused"
		}
		if idle < time.Minute {
			return idle >= time.Duration(routines.Int(p, "min"))*time.Minute, "you’re using it right now"
		}
		return idle >= time.Duration(routines.Int(p, "min"))*time.Minute, fmt.Sprintf("unused for %d min", int(idle.Minutes()))
	case "noFull":
		switch pr.full() {
		case -1:
			return true, "the system doesn’t say whether something is in full screen"
		case 2:
			return false, "an app is in full screen"
		case 3:
			return false, "a game is in full screen"
		case 4:
			return false, "a presentation is running"
		}
		return true, "nothing is in full screen"
	case "cpu":
		v, ok := pr.cpu()
		if !ok {
			return false, "the processor’s use couldn’t be read"
		}
		return v < float64(routines.Int(p, "pct")), fmt.Sprintf("the processor is at %d%%", int(math.Round(v)))
	case "noMeeting":
		busy, ok := pr.call()
		if !ok {
			return true, "the system doesn’t say whether the microphone or camera is in use"
		}
		return !busy, map[bool]string{true: "the microphone or camera is in use", false: "microphone and camera are free"}[busy]
	case "window":
		t := now.Format("15:04")
		a, b := routines.Str(p, "from"), routines.Str(p, "to")
		in := (a <= t && t < b)
		if a > b {
			in = t >= a || t < b
		}
		return in, "it’s " + t + " now"
	case "days":
		wd := (int(now.Weekday()) + 6) % 7
		for _, d := range routines.Days(p, "days") {
			if d == wd {
				return true, "today is " + now.Weekday().String()
			}
		}
		return false, "today is " + now.Weekday().String()
	case "unmetered":
		m, ok := pr.metered()
		if !ok {
			return true, "the system didn’t say whether the connection is metered"
		}
		return !m, map[bool]string{true: "the connection is metered", false: "the connection isn’t metered"}[m]
	case "onWifi":
		ssid, _ := pr.wifi()
		want := strings.TrimSpace(routines.Str(p, "ssid"))
		if ssid == "" {
			return false, "you’re not on Wi-Fi"
		}
		return strings.EqualFold(ssid, want), "you’re on “" + ssid + "”"
	case "junk":
		gb, ok := pr.junkGB(st)
		if !ok {
			return false, "the junk couldn’t be measured"
		}
		return gb >= float64(routines.Int(p, "gb")), "there are " + n1(gb) + " GB of junk"
	case "diskFree":
		drive := routines.Str(p, "drive")
		fg, ok := pr.freeGB(drive)
		if !ok {
			return false, drive + " isn’t available"
		}
		return fg < float64(routines.Int(p, "gb")), fmt.Sprintf("%s has %d GB free", drive, int(math.Round(fg)))
	case "admin":
		return s.d.Elevated, map[bool]string{true: "ATLAS is running as administrator", false: "ATLAS is in normal mode"}[s.d.Elevated]
	case "notSince":
		last := st.Last[r.ID]
		if last == 0 {
			return true, "it has never run"
		}
		h := now.Sub(time.Unix(last, 0)).Hours()
		return h >= float64(routines.Int(p, "hours")), fmt.Sprintf("it ran %d h ago", max(1, int(math.Round(h))))
	case "app":
		app := routines.Str(p, "app")
		on := appRunning(pr.procs(), app)
		return on == (routines.Str(p, "st") == "open"), app + map[bool]string{true: " is open", false: " is closed"}[on]
	}
	return true, ""
}

// ---------------------------------------------------------------- status

// Status is how routines run on this PC.
func (s *Service) Status() core.AutopilotStatus {
	st := core.AutopilotStatus{Unavailable: s.unavailable()}
	var b beat
	_ = readJSON(s.path(engineFile), &b)
	switch {
	case s.holding:
		st.Engine = "here"
	case b.alive(s.now()) && b.Where == "background":
		st.Engine = "background"
	case b.alive(s.now()):
		st.Engine = "other"
	}
	on, err := s.p.startup()
	st.Startup = on
	if err != nil {
		st.StartupErr = err.Error()
	}
	return st
}

func (s *Service) unavailable() map[string]string {
	out := map[string]string{}
	for k, v := range s.p.unavailable() {
		out[k] = v
	}
	out["a:quar"] = "Program Remover’s quarantine isn’t in ATLAS yet."
	out["a:widget"] = "ATLAS has no desktop widget."
	if s.d.Updates == nil {
		why := "Update checks need ATLAS’s database, which couldn’t be opened."
		out["a:apps"], out["t:newUpdates"] = why, why
		if _, ok := out["a:store"]; !ok {
			out["a:store"] = why
		}
	}
	if s.d.Drivers == nil {
		for _, k := range []string{"a:drvScan", "a:drvInstall", "a:drvBackup", "t:newDrivers"} {
			out[k] = "Driver Updater isn’t available."
		}
	}
	return out
}

// SetStartup makes the background process start when you sign in, and
// starts it now; or stops both.
func (s *Service) SetStartup(ctx context.Context, on bool) error {
	if s.d.Exe == "" {
		return fmt.Errorf("ATLAS couldn’t find its own program file")
	}
	err := s.p.setStartup(ctx, on, s.d.Exe)
	title := "Scheduled tasks start with the PC"
	if !on {
		title = "Scheduled tasks no longer start with the PC"
	}
	a := core.Activity{At: s.now(), Kind: "autopilot.startup", Title: title, Outcome: core.OutcomeSuccess,
		Summary: "Runs " + s.d.Exe + " -autopilot when you sign in."}
	if err != nil {
		a.Outcome, a.Summary = core.OutcomeFailed, "Not changed: "+err.Error()
	}
	s.record(ctx, a)
	if err != nil {
		return err
	}
	if on {
		var b beat
		_ = readJSON(s.path(engineFile), &b)
		if !(b.alive(s.now()) && b.Where == "background") {
			if err := startBackground(s.d.Exe); err != nil {
				s.log.Error("start routines in the background", "error", err)
			}
		}
	}
	return nil
}

func (s *Service) record(ctx context.Context, a core.Activity) {
	if s.d.Rec == nil {
		return
	}
	if _, err := s.d.Rec.AddActivity(context.WithoutCancel(ctx), a); err != nil {
		s.log.Error("record activity", "error", err)
	}
}

// ---------------------------------------------------------------- notify

func inWindow(t, a, b string) bool {
	if a <= b {
		return a <= t && t < b
	}
	return t >= a || t < b
}

// maybeNotify is StellarHub's _maybe_notify. st is "ok", "warn", "bad" or
// "decide".
func (s *Service) maybeNotify(ctx context.Context, r core.Routine, st string, res []string, force bool) {
	nt := s.Notify()
	when := r.Notify.When
	if when == "" {
		when = nt.When
	}
	want := force || when == "always" || (when == "decide" && (st == "bad" || st == "decide")) || (when == "errors" && st == "bad")
	if nt.BatterySaver && s.p.batterySaver() && st != "bad" && st != "decide" {
		want = false
	}
	if !want || (nt.Quiet && inWindow(s.now().Format("15:04"), nt.QFrom, nt.QTo)) || (nt.NoGame && s.p.fullscreen() > 0) {
		return
	}
	if st != "bad" && s.calm() { // a profile with "Calm ATLAS" on: only errors speak
		return
	}
	if !r.Notify.Toast || !nt.Toast {
		return
	}
	body := strings.Join(res, ", ")
	if st == "decide" {
		body += ". Open ATLAS › Scheduled Tasks to confirm."
	}
	if err := s.p.notify(ctx, "Scheduled task: "+r.Name, body, r.Notify.Sound || nt.Sound); err != nil {
		s.log.Warn("notification", "error", err)
	}
}

// ---------------------------------------------------------------- mute

type muteState struct {
	Prev  string `json:"prev"`
	Until int64  `json:"until"`
}

func (s *Service) mute(minutes int) (string, string) {
	defer s.lock()()
	var old muteState
	prev := ""
	if readJSON(s.path(muteFile), &old) == nil {
		prev = old.Prev // a mute already running: keep the value from before it
	} else {
		v, err := s.p.notifications()
		if err != nil {
			return "bad", "couldn’t mute notifications (" + err.Error() + ")"
		}
		prev = v
	}
	if err := writeJSON(s.path(muteFile), muteState{Prev: prev, Until: s.now().Add(time.Duration(minutes) * time.Minute).Unix()}); err != nil {
		return "bad", "couldn’t mute notifications (" + err.Error() + ")"
	}
	if err := s.p.setNotifications("0"); err != nil {
		os.Remove(s.path(muteFile))
		return "bad", "couldn’t mute notifications (" + err.Error() + ")"
	}
	return "ok", fmt.Sprintf("notifications muted for %d min", minutes)
}

// restoreMute puts notifications back once a mute's time is up (or now,
// with force), unless you turned them on yourself meanwhile.
func (s *Service) restoreMute(force bool) {
	var m muteState
	if readJSON(s.path(muteFile), &m) != nil {
		return
	}
	if !force && s.now().Unix() < m.Until {
		return
	}
	defer s.lock()()
	if cur, err := s.p.notifications(); err == nil && cur == "0" {
		if err := s.p.setNotifications(m.Prev); err != nil {
			s.log.Error("restore notifications", "error", err)
			return
		}
	}
	os.Remove(s.path(muteFile))
}
