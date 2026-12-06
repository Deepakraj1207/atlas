package autopilot

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/routines"
)

type fakeProbe struct {
	idleD    time.Duration
	lock     bool
	fs       int
	ssid     string
	ps       map[string]bool
	notified []string
	notif    string
	slept    int
	dl       string
}

func (f *fakeProbe) idle() (time.Duration, bool)                       { return f.idleD, true }
func (f *fakeProbe) locked(context.Context) (bool, bool)               { return f.lock, true }
func (f *fakeProbe) fullscreen() int                                   { return f.fs }
func (f *fakeProbe) wifi(context.Context) (string, bool)               { return f.ssid, true }
func (f *fakeProbe) metered(context.Context) (bool, bool)              { return false, true }
func (f *fakeProbe) inCall(context.Context) (bool, bool)               { return false, true }
func (f *fakeProbe) loginTime() (time.Time, bool)                      { return time.Time{}, false }
func (f *fakeProbe) batterySaver() bool                                { return false }
func (f *fakeProbe) procs() map[string]bool                            { return f.ps }
func (f *fakeProbe) notifications() (string, error)                    { return f.notif, nil }
func (f *fakeProbe) setNotifications(v string) error                   { f.notif = v; return nil }
func (f *fakeProbe) sleep() error                                      { f.slept++; return nil }
func (f *fakeProbe) open(string) error                                 { return nil }
func (f *fakeProbe) downloads() string                                 { return f.dl }
func (f *fakeProbe) startup() (bool, error)                            { return false, nil }
func (f *fakeProbe) setStartup(context.Context, bool, string) error    { return nil }
func (f *fakeProbe) unavailable() map[string]string                    { return map[string]string{"t:shutdown": "no"} }
func (f *fakeProbe) powerOff(context.Context, bool, int, string) error { return nil }

// shell runs this test binary as a stand-in command (Windows has no
// /bin/sh): it appends the command's text to the file named after ">>",
// and exits with the code after "exit".
func (f *fakeProbe) shell(ctx context.Context, c string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestHelperCommand$")
	cmd.Env = append(os.Environ(), "ATLAS_HELPER_CMD="+c)
	return cmd
}

func TestHelperCommand(t *testing.T) {
	c := os.Getenv("ATLAS_HELPER_CMD")
	if c == "" {
		return
	}
	if _, after, ok := strings.Cut(c, ">> "); ok {
		file, _, _ := strings.Cut(after, ";")
		fh, err := os.OpenFile(strings.TrimSpace(file), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err == nil {
			fh.WriteString("x\n")
			fh.Close()
		}
	}
	code := 0
	if _, after, ok := strings.Cut(c, "exit "); ok {
		fmt.Sscanf(after, "%d", &code)
	}
	os.Exit(code)
}
func (f *fakeProbe) notify(_ context.Context, title, body string, _ bool) error {
	f.notified = append(f.notified, title+" | "+body)
	return nil
}

type fakeJunk struct {
	core.JunkService
	cleaned [][]string
}

func (j *fakeJunk) Clean(_ context.Context, ids, _ []string, _ func(core.CleanProgress)) (core.CleanResult, error) {
	j.cleaned = append(j.cleaned, ids)
	return core.CleanResult{Freed: 3 << 30}, nil
}

type fakeDrivers struct {
	core.DriverService
	searches int
	last     core.DriverSearch
}

func (d *fakeDrivers) Search(context.Context, func(core.DriverSearchProgress)) (core.DriverSearch, error) {
	d.searches++
	return core.DriverSearch{At: time.Now(), Updates: []core.DriverOffer{{ID: "a"}, {ID: "b"}}}, nil
}
func (d *fakeDrivers) LastSearch() core.DriverSearch { return d.last }

type fakeMonitor struct {
	core.MonitorService
	snap core.SystemSnapshot
}

func (m *fakeMonitor) Sample(context.Context) (core.SystemSnapshot, error) { return m.snap, nil }

type fixture struct {
	s   *Service
	p   *fakeProbe
	j   *fakeJunk
	drv *fakeDrivers
	mon *fakeMonitor
	now time.Time
}

func setup(t *testing.T) *fixture {
	t.Helper()
	dir := t.TempDir()
	f := &fixture{p: &fakeProbe{ps: map[string]bool{}, notif: "1", dl: filepath.Join(dir, "dl")}, j: &fakeJunk{}, drv: &fakeDrivers{},
		mon: &fakeMonitor{snap: core.SystemSnapshot{Uptime: time.Hour, Disks: []core.DiskStats{{Mount: "C:", Total: 500 << 30, Free: 80 << 30}}, Mem: core.MemStats{Total: 100, Used: 50}}},
		now: time.Date(2026, 12, 6, 9, 0, 0, 0, time.Local)}
	f.s = newService(Deps{DataDir: dir, Home: dir, Junk: f.j, Drivers: f.drv, Monitor: f.mon}, f.p)
	f.s.now = func() time.Time { return f.now }
	f.s.retry = time.Millisecond
	return f
}

func (f *fixture) save(t *testing.T, rs ...core.Routine) {
	t.Helper()
	if err := f.s.SaveRoutines(rs); err != nil {
		t.Fatal(err)
	}
}

// step checks triggers once and runs what is due, as the worker would.
func (f *fixture) step(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	f.s.tick(ctx)
	for {
		f.s.mu.Lock()
		if len(f.s.queue) == 0 {
			f.s.mu.Unlock()
			return
		}
		q := f.s.queue[0]
		f.s.queue = f.s.queue[1:]
		f.s.mu.Unlock()
		rs, _ := f.s.loadRoutines()
		for _, r := range rs {
			if r.ID == q.rid {
				f.s.run(ctx, r, r.Acts, false, false, q.reason, nil)
			}
		}
	}
}

func weekly() core.Routine {
	r := routines.Templates[0].Make() // Sundays 10:00: restore, clean, drvScan, apps
	r.ID = "weekly"
	r.Conds = nil
	return r
}

func TestTimedRoutineRunsOnceAndPreparesWhatChangesThePC(t *testing.T) {
	f := setup(t)
	f.save(t, weekly())
	f.step(t) // Sunday 09:00: a new trigger never fires for the past
	if l := f.s.Log(); len(l) != 0 {
		t.Fatalf("ran before its time: %+v", l)
	}
	f.now = f.now.Add(61 * time.Minute) // 10:01
	f.step(t)
	l := f.s.Log()
	if len(l) != 1 {
		t.Fatalf("want one run, got %d", len(l))
	}
	e := l[0]
	if e.St != "warn" || e.Manual {
		t.Errorf("run = %+v", e)
	}
	if f.drv.searches != 1 {
		t.Errorf("the driver check (it only reads) should run once, ran %d", f.drv.searches)
	}
	if len(f.j.cleaned) != 0 {
		t.Errorf("cleanup changes the PC: it must wait for you, but it ran %v", f.j.cleaned)
	}
	kinds := map[string]int{}
	for _, s := range e.Steps {
		kinds[s.Kind]++
	}
	if kinds["decide"] != 3 || !strings.HasPrefix(e.Steps[0].Text, "Started because scheduled for today 10:00") {
		t.Errorf("steps = %+v", e.Steps)
	}
	ds := f.s.Decisions()
	if len(ds) != 1 || len(ds[0].Acts) != 3 || ds[0].Acts[0].K != "restore" || ds[0].Acts[1].K != "clean" || ds[0].Acts[2].K != "apps" {
		t.Fatalf("prepared = %+v", ds)
	}
	if len(f.p.notified) != 1 || !strings.Contains(f.p.notified[0], "waiting for you") {
		t.Errorf("notifications = %q", f.p.notified)
	}
	f.now = f.now.Add(time.Minute)
	f.step(t)
	if len(f.s.Log()) != 1 {
		t.Errorf("ran twice for one time")
	}

	// You confirm: the prepared steps run now, every one.
	f.s.d.Elevated = true
	opt := &fakeOpt{}
	f.s.d.Optimizer = opt
	e2, err := f.s.RunDecision(context.Background(), ds[0].ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.j.cleaned) != 1 || opt.restore != 1 {
		t.Errorf("confirmed steps didn't run: clean %v, restore %d", f.j.cleaned, opt.restore)
	}
	if e2.GB != 3 || len(f.s.Decisions()) != 0 {
		t.Errorf("entry %+v, decisions left %+v", e2, f.s.Decisions())
	}
}

type fakeOpt struct {
	core.OptimizerService
	restore int
	perf    []string
}

func (o *fakeOpt) RestorePoint(context.Context, string) error { o.restore++; return nil }
func (o *fakeOpt) SetPerf(_ context.Context, k, v string) (string, error) {
	o.perf = append(o.perf, k+"="+v)
	return "", nil
}

func TestCatchUpOnlyWithinTwelveHours(t *testing.T) {
	f := setup(t)
	r := weekly()
	r.Acts = []core.RoutineItem{routines.NewItem("a", "drvScan")}
	f.save(t, r)
	f.step(t)                                          // Sunday 09:00, trigger is new
	f.now = f.now.AddDate(0, 0, 7).Add(14 * time.Hour) // next Sunday 23:00: 13 h late
	f.step(t)
	if len(f.s.Log()) != 0 {
		t.Fatalf("ran a run that was more than 12 h late")
	}
	f.now = f.now.AddDate(0, 0, 7).Add(-12 * time.Hour) // the Sunday after, 11:00: 1 h late
	f.step(t)
	if len(f.s.Log()) != 1 {
		t.Fatalf("a run 1 h late should catch up")
	}
}

func TestConditionNotMetIsLoggedAsSkipped(t *testing.T) {
	f := setup(t)
	r := weekly()
	r.Acts = []core.RoutineItem{routines.NewItem("a", "drvScan")}
	r.Conds = []core.RoutineItem{routines.NewItem("c", "idle")} // unused for 5 min
	f.save(t, r)
	f.step(t)
	f.now = f.now.Add(time.Hour + time.Minute)
	f.step(t)
	l := f.s.Log()
	if len(l) != 1 || l[0].St != "skip" || !strings.Contains(l[0].Res[0], "you’re using it right now") {
		t.Fatalf("log = %+v", l)
	}
	if f.drv.searches != 0 {
		t.Errorf("it ran although a condition wasn't met")
	}
}

func TestFullScreenHoldsRunsBack(t *testing.T) {
	f := setup(t)
	r := weekly()
	r.Acts = []core.RoutineItem{routines.NewItem("a", "drvScan")}
	f.save(t, r)
	f.step(t)
	f.p.fs = 3
	f.now = f.now.Add(time.Hour + time.Minute)
	f.step(t)
	if f.drv.searches != 0 {
		t.Fatal("ran while a game was in full screen")
	}
	f.p.fs = 0
	f.now = f.now.Add(time.Minute)
	f.step(t)
	l := f.s.Log()
	if f.drv.searches != 1 || !strings.Contains(l[0].Steps[0].Text, "held back while something was in full screen") {
		t.Fatalf("searches %d, log %+v", f.drv.searches, l)
	}
}

func TestEdgeTriggers(t *testing.T) {
	f := setup(t)
	r := routines.New("app")
	r.ID = "app"
	r.Triggers = []core.RoutineItem{routines.NewItem("t", "appOpen")} // Steam
	r.Acts = []core.RoutineItem{routines.NewItem("a", "drvScan")}
	idle := routines.New("idle")
	idle.ID = "idle"
	idle.Triggers = []core.RoutineItem{routines.NewItem("t", "idle")} // 15 min
	idle.Acts = []core.RoutineItem{routines.NewItem("a", "drvScan")}
	f.save(t, r, idle)
	f.p.ps["steam"] = true
	f.step(t) // already open when the trigger was made: nothing
	f.p.ps["steam"] = false
	f.step(t)
	f.p.ps["steam"] = true
	f.step(t) // opened
	if f.drv.searches != 1 {
		t.Fatalf("appOpen: searches = %d", f.drv.searches)
	}
	f.p.idleD = 20 * time.Minute
	f.step(t)
	f.step(t) // stays idle: once only
	if f.drv.searches != 2 {
		t.Fatalf("idle: searches = %d", f.drv.searches)
	}
	f.p.idleD = 5 * time.Second
	f.step(t)
	f.p.idleD = 16 * time.Minute
	f.step(t)
	if f.drv.searches != 3 {
		t.Fatalf("idle again after using the PC: searches = %d", f.drv.searches)
	}
}

func TestDownloadFinishesWhenItsSizeStopsChanging(t *testing.T) {
	f := setup(t)
	os.MkdirAll(f.p.dl, 0o700)
	r := routines.New("dl")
	r.ID = "dl"
	r.Triggers = []core.RoutineItem{routines.NewItem("t", "download")}
	r.Acts = []core.RoutineItem{routines.NewItem("a", "drvScan")}
	f.save(t, r)
	os.WriteFile(filepath.Join(f.p.dl, "old.zip"), []byte("x"), 0o600)
	f.step(t)
	os.WriteFile(filepath.Join(f.p.dl, "new.iso.crdownload"), []byte("xx"), 0o600)
	os.WriteFile(filepath.Join(f.p.dl, "new.iso"), []byte("xx"), 0o600)
	f.step(t) // seen once
	if f.drv.searches != 0 {
		t.Fatal("fired before the size settled")
	}
	f.step(t)
	l := f.s.Log()
	if f.drv.searches != 1 || !strings.Contains(l[0].Steps[0].Text, "new.iso finished downloading") {
		t.Fatalf("log %+v", l)
	}
}

func TestRetryAndStop(t *testing.T) {
	f := setup(t)
	r := routines.New("cmd")
	r.ID = "cmd"
	r.After.OnFail = "retry"
	r.After.Retries = 2
	cnt := filepath.Join(f.s.d.DataDir, "count")
	r.Acts = []core.RoutineItem{{K: "cmd", P: map[string]any{"cmd": "echo x >> " + cnt + "; exit 3"}}, routines.NewItem("a", "drvScan")}
	f.save(t, r)
	e, err := f.s.Run(context.Background(), "cmd", nil)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(cnt)
	if strings.Count(string(b), "x") != 3 {
		t.Errorf("tries = %q", b)
	}
	if e.St != "bad" || f.drv.searches != 0 || e.Steps[len(e.Steps)-1].Text != "The rest was skipped because a step failed" {
		t.Errorf("entry %+v", e)
	}
}

func TestPreparedKeepsWaitsBeforeChanges(t *testing.T) {
	a := func(k string) core.RoutineItem { return routines.NewItem("a", k) }
	got := prepared([]core.RoutineItem{a("drvScan"), a("wait"), a("clean"), a("wait"), a("scanDisk"), a("wait"), a("recycle")})
	want := []bool{false, false, true, false, false, true, true}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("prepared = %v, want %v", got, want)
		}
	}
	w := routines.NewItem("a", "winUpd")
	if routines.Changes(w) {
		t.Error("Windows Update “Only check” only reads")
	}
}

func TestMuteComesBack(t *testing.T) {
	f := setup(t)
	if k, txt := f.s.mute(30); k != "ok" || f.p.notif != "0" {
		t.Fatalf("mute: %s %s, notifications %q", k, txt, f.p.notif)
	}
	f.s.restoreMute(false)
	if f.p.notif != "0" {
		t.Fatal("came back too early")
	}
	f.now = f.now.Add(31 * time.Minute)
	f.s.restoreMute(false)
	if f.p.notif != "1" {
		t.Fatalf("notifications = %q after the mute", f.p.notif)
	}
}

func TestOnlyOneEngine(t *testing.T) {
	f := setup(t)
	if !f.s.claim() {
		t.Fatal("first claim")
	}
	other := newService(Deps{DataDir: f.s.d.DataDir}, f.p)
	other.now = f.s.now
	// Same process: pretend the beat belongs to a live other process.
	writeJSON(other.path(engineFile), beat{PID: os.Getppid(), Beat: f.now.Unix(), Where: "background"})
	if f.s.claim() {
		t.Error("claimed while the background process runs routines")
	}
	if st := f.s.Status(); st.Engine != "background" {
		t.Errorf("status %+v", st)
	}
	f.now = f.now.Add(2 * time.Minute) // its beat stopped
	if !f.s.claim() {
		t.Error("should take over from a process that stopped")
	}
}

func TestCheckExplains(t *testing.T) {
	f := setup(t)
	r := routines.Templates[0].Make()
	res := f.s.Check(context.Background(), r)
	if len(res.Acts) != 4 || !res.Acts[0].Changes || res.Acts[0].OK {
		t.Errorf("restore point needs administrator: %+v", res.Acts[0])
	}
	if res.Acts[2].Changes {
		t.Errorf("checking drivers only reads: %+v", res.Acts[2])
	}
}

func TestCalmProfileHoldsRunsBack(t *testing.T) {
	f := setup(t)
	calm := true
	f.s.d.Calm = func() bool { return calm }
	r := weekly()
	r.Acts = []core.RoutineItem{routines.NewItem("a", "drvScan")}
	f.save(t, r)
	f.step(t)
	f.now = f.now.Add(time.Hour + time.Minute)
	f.step(t)
	if f.drv.searches != 0 {
		t.Fatal("ran while a profile with Calm ATLAS was on")
	}
	calm = false
	f.now = f.now.Add(time.Minute)
	f.step(t)
	if f.drv.searches != 1 {
		t.Fatalf("searches %d", f.drv.searches)
	}
}
