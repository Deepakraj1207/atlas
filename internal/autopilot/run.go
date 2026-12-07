package autopilot

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/routines"
)

// ActNames are the step names in the log (StellarHub's _ACT_NAMES).
var ActNames = map[string]string{
	"clean": "Cleanup", "recycle": "Recycle Bin", "oldDl": "Old downloads", "quar": "Quarantine", "dupes": "Duplicates",
	"drvScan": "Drivers", "drvInstall": "Drivers", "drvBackup": "Driver backup", "apps": "Apps", "winUpd": "Windows Update",
	"store": "Store apps", "defender": "Defender", "restore": "Restore point", "sfc": "Windows files", "net": "Network",
	"explorer": "File Explorer", "scanDisk": "Disk analysis", "plan": "Power plan", "game": "Game Mode",
	"closeApp": "Close app", "openApp": "Open app", "cmd": "Command", "widget": "Widget", "mute": "Notifications",
	"wait": "Wait", "power": "Power",
}

// ErrRunning: the routine is already running.
var ErrRunning = errors.New("that routine is already running")

// Run runs a routine now, every step included: you asked for it after the
// preview.
func (s *Service) Run(ctx context.Context, rid string, progress func(core.RunProgress)) (core.RunEntry, error) {
	rs, err := s.loadRoutines()
	if err != nil {
		return core.RunEntry{}, err
	}
	for _, r := range rs {
		if r.ID == rid {
			return s.run(ctx, r, r.Acts, true, true, "", progress)
		}
	}
	return core.RunEntry{}, errors.New("that routine doesn’t exist anymore")
}

// RunDecision runs the steps a routine prepared, now that you confirmed
// them.
func (s *Service) RunDecision(ctx context.Context, id string, progress func(core.RunProgress)) (core.RunEntry, error) {
	unlock := s.lock()
	ds := s.loadDecisions()
	var d *core.Decision
	rest := ds[:0]
	for i := range ds {
		if ds[i].ID == id && d == nil {
			c := ds[i]
			d = &c
		} else {
			rest = append(rest, ds[i])
		}
	}
	if d != nil {
		if err := s.saveDecisions(rest); err != nil {
			unlock()
			return core.RunEntry{}, err
		}
	}
	unlock()
	if d == nil {
		return core.RunEntry{}, errors.New("that prepared run isn’t waiting anymore")
	}
	r := routines.New(d.Name)
	r.ID = d.RID
	if rs, err := s.loadRoutines(); err == nil {
		for _, x := range rs {
			if x.ID == d.RID {
				r = x
			}
		}
	}
	return s.run(ctx, r, d.Acts, true, true, "you confirmed what it prepared "+routines.RelDay(d.When, s.now())+" at "+d.When.Format("15:04"), progress)
}

// prepared reports which steps an unattended run leaves for you: the ones
// that change the PC, and a wait with only those after it.
func prepared(acts []core.RoutineItem) []bool {
	out := make([]bool, len(acts))
	laterRuns := false
	for i := len(acts) - 1; i >= 0; i-- {
		switch {
		case acts[i].K == "wait":
			out[i] = !laterRuns
		case routines.Changes(acts[i]):
			out[i] = true
		default:
			laterRuns = true
		}
	}
	return out
}

// run is StellarHub's run(): the steps in order, with retries, the time
// limit and what happens afterwards. attended: you confirmed this run, so
// every step runs; otherwise steps that change the PC are prepared.
func (s *Service) run(ctx context.Context, r core.Routine, acts []core.RoutineItem, manual, attended bool, reason string, progress func(core.RunProgress)) (core.RunEntry, error) {
	ctx = core.WithRoutine(ctx) // its work counts in the run log, not as activity
	s.mu.Lock()
	if s.running[r.ID] {
		s.mu.Unlock()
		return core.RunEntry{}, ErrRunning
	}
	s.running[r.ID] = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.running, r.ID)
		s.mu.Unlock()
	}()
	if progress == nil {
		progress = func(core.RunProgress) {}
	}
	started := s.now()
	after := r.After
	limit := time.Duration(max(after.Limit, 1) * float64(time.Minute))
	var steps []core.RunStep
	var gb float64
	upd := 0
	failed, cancelled := false, false
	if reason != "" {
		steps = append(steps, core.RunStep{Kind: "ok", Text: "Started because " + reason})
	}
	var later []core.RoutineItem
	prep := prepared(acts)
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	for i, a := range acts {
		name := ActNames[a.K]
		if name == "" {
			name = a.K
		}
		if !attended && prep[i] {
			later = append(later, a)
			steps = append(steps, core.RunStep{Kind: "decide", Text: name + ": " + routines.Say("a", a) + " — waiting for you in ATLAS"})
			continue
		}
		if ctx.Err() != nil {
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				steps = append(steps, core.RunStep{Kind: "bad", Text: fmt.Sprintf("Stopped: it went over the %d min limit", int(limit.Minutes()))})
				failed = true
			} else {
				steps = append(steps, core.RunStep{Kind: "skip", Text: "Cancelled"})
				cancelled = true
			}
			break
		}
		progress(core.RunProgress{RID: r.ID, Step: i, Total: len(acts), Text: fmt.Sprintf("Step %d of %d: %s", i+1, len(acts), routines.Say("a", a))})
		tries := 1
		if after.OnFail == "retry" {
			tries += max(after.Retries, 0)
		}
		var res actResult
		for attempt := 0; attempt < tries; attempt++ {
			res = s.act(ctx, a, r, attended)
			if res.kind != "bad" || attempt == tries-1 || ctx.Err() != nil {
				break
			}
			select {
			case <-ctx.Done():
			case <-time.After(s.retry):
			}
		}
		gb += res.gb
		upd += res.upd
		steps = append(steps, core.RunStep{Kind: res.kind, Text: name + ": " + res.text})
		if res.kind == "bad" {
			failed = true
			if after.OnFail == "stop" || after.OnFail == "retry" {
				if i < len(acts)-1 {
					steps = append(steps, core.RunStep{Kind: "skip", Text: "The rest was skipped because a step failed"})
				}
				break
			}
		}
	}
	progress(core.RunProgress{RID: r.ID, Step: len(acts), Total: len(acts), Text: "Finished"})
	dc, sk := 0, 0
	for _, x := range steps {
		switch x.Kind {
		case "decide":
			dc++
		case "skip":
			sk++
		}
	}
	st := "ok"
	if failed {
		st = "bad"
	} else if dc+sk > 0 {
		st = "warn"
	}
	var res []string
	if gb >= .05 {
		res = append(res, n1(gb)+" GB freed")
	}
	if upd > 0 {
		res = append(res, fmt.Sprintf("%d updated", upd))
	}
	if dc > 0 {
		res = append(res, fmt.Sprintf("%d waiting for you", dc))
	}
	if sk == 1 {
		res = append(res, "1 step skipped")
	} else if sk > 1 {
		res = append(res, fmt.Sprintf("%d steps skipped", sk))
	}
	if failed {
		res = append(res, "something failed")
	}
	if len(res) == 0 {
		res = []string{"Done"}
	}
	e := core.RunEntry{ID: logID(), RID: r.ID, When: started, Name: r.Name, Color: r.Color, St: st, GB: float64(int(gb*100)) / 100,
		Upd: upd, Manual: manual, Res: res, Steps: steps, Secs: int(s.now().Sub(started).Seconds())}
	s.appendLog(e)
	if len(later) > 0 {
		s.prepare(r, later, reason)
	}
	s.mu.Lock()
	sst := s.loadState()
	sst.Last[r.ID] = s.now().Unix()
	if failed && !manual && after.Tomorrow {
		sst.Retry[r.ID] = s.now().AddDate(0, 0, 1).Unix()
	} else {
		delete(sst.Retry, r.ID)
	}
	s.saveState(sst)
	s.mu.Unlock()
	nst := st
	if failed {
		nst = "bad"
	} else if dc > 0 {
		nst = "decide"
	}
	s.maybeNotify(context.WithoutCancel(ctx), r, nst, res, failed && after.FailThen == "notify")
	if !failed && !cancelled && dc == 0 && (after.OkThen == "sleep" || after.OkThen == "off") {
		s.afterPower(after.OkThen, r)
	}
	next := ""
	if failed && after.FailThen == "routine" {
		next = after.FailRoutine
	} else if !failed && after.OkThen == "routine" {
		next = after.OkRoutine
	}
	if next != "" && next != r.ID {
		why := "“" + r.Name + "” finished"
		if failed {
			why = "“" + r.Name + "” failed"
		}
		rs, _ := s.loadRoutines()
		s.enqueue(next, why, rs)
	}
	return e, nil
}

// prepare keeps the steps an unattended run left for you; a newer run of
// the same routine replaces what it prepared before.
func (s *Service) prepare(r core.Routine, acts []core.RoutineItem, reason string) {
	defer s.lock()()
	ds := s.loadDecisions()
	out := ds[:0]
	for _, d := range ds {
		if d.RID != r.ID {
			out = append(out, d)
		}
	}
	if reason == "" {
		reason = "it ran on its own"
	}
	out = append(out, core.Decision{ID: logID(), RID: r.ID, Name: r.Name, When: s.now(), Reason: reason, Acts: acts})
	if err := s.saveDecisions(out); err != nil {
		s.log.Error("save prepared steps", "error", err)
	}
}

// afterPower: "When it finishes: sleep / shut down", with 60 s to cancel
// by using the PC (or shutdown /a on Windows).
func (s *Service) afterPower(what string, r core.Routine) {
	ctx := context.Background()
	if what == "off" && s.p.powerOff(ctx, false, 60, "ATLAS finished the scheduled task “"+r.Name+"”. To cancel: shutdown /a") == nil {
		return
	}
	_ = s.p.notify(ctx, "ATLAS scheduled tasks", "“"+r.Name+"” finished. The PC will "+map[bool]string{true: "shut down", false: "sleep"}[what == "off"]+" in 60 s unless you use it.", false)
	go func() {
		if !s.countdown(ctx, 60*time.Second) {
			return
		}
		if what == "off" {
			_ = s.p.powerOff(ctx, false, 0, "")
		} else {
			_ = s.p.sleep()
		}
	}()
}

// countdown waits, and returns false as soon as you use the PC.
func (s *Service) countdown(ctx context.Context, d time.Duration) bool {
	end := s.now().Add(d)
	for s.now().Before(end) {
		if ctx.Err() != nil {
			return false
		}
		if idle, ok := s.p.idle(); ok && idle < 2*time.Second {
			return false
		}
		time.Sleep(time.Second)
	}
	return true
}

// Check evaluates a routine now without running anything: its conditions
// as they are, and what each step would do.
func (s *Service) Check(ctx context.Context, r core.Routine) core.CheckResult {
	s.mu.Lock()
	st := s.loadState()
	s.mu.Unlock()
	pr := &probes{s: s, ctx: ctx}
	ok, lines := s.conds(r, st, pr)
	res := core.CheckResult{CondsOK: ok, Conds: lines}
	un := s.unavailable()
	for _, a := range r.Acts {
		l := core.CheckLine{OK: true, Text: routines.Say("a", a), Changes: routines.Changes(a)}
		d, _ := routines.Find("a", a.K)
		switch {
		case un["a:"+a.K] != "":
			l.OK, l.Text = false, l.Text+": would be skipped — "+un["a:"+a.K]
		case d.Admin && !s.d.Elevated && !noAdminNeeded(a):
			l.OK, l.Text = false, l.Text+": would be skipped — needs ATLAS running as administrator"
		case a.K == "cmd" && s.d.Elevated:
			l.OK, l.Text = false, l.Text+": would be skipped — "+asUserElevated
		case a.K == "clean" && len(cleanIDs(a)) == 0:
			l.OK, l.Text = false, l.Text+": would be skipped — none of the chosen categories can be cleaned"
		case a.K == "drvInstall" && routines.Str(a.P, "mode") == "ask":
			l.Text += ": would ask you first"
		}
		res.Acts = append(res.Acts, l)
	}
	return res
}

// noAdminNeeded: administrator actions that only look, or ask first.
func noAdminNeeded(a core.RoutineItem) bool {
	m := routines.Str(a.P, "mode")
	return (a.K == "winUpd" && (m == "search" || m == "download" || m == "")) || (a.K == "drvInstall" && (m == "ask" || m == ""))
}

const asUserElevated = "ATLAS is running as administrator, so a command meant to run as you would run with administrator rights. Run it from a normal ATLAS."

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf(one, n)
	}
	return fmt.Sprintf(many, n)
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}
