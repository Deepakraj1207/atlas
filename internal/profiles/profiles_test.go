package profiles

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/deepakraj1207/atlas/internal/config"
	"github.com/deepakraj1207/atlas/internal/core"
)

type fakeWin struct {
	src           string
	ac, dc        string
	balanced      bool
	gm            int
	toastV        string
	runOnceOn     bool
	ps            []proc
	wins          map[uint32][]uintptr
	closesOn      map[uint32]bool // the process ends on WM_CLOSE
	ignoresTerm   map[uint32]bool
	dead          map[uint32]bool
	posted        []uintptr
	terminated    []uint32
	full          uint32
	av            map[string]bool
	started       []string
	files         map[string]bool
	admin         bool
	setOverlayErr error
}

func newFakeWin() *fakeWin {
	return &fakeWin{src: "ac", ac: guidBalanced, dc: guidBalanced, balanced: true, gm: 0, toastV: "1",
		wins: map[uint32][]uintptr{}, closesOn: map[uint32]bool{}, ignoresTerm: map[uint32]bool{}, dead: map[uint32]bool{},
		av: map[string]bool{}, files: map[string]bool{}}
}

func (f *fakeWin) supported() bool { return true }
func (f *fakeWin) source() string  { return f.src }
func (f *fakeWin) overlay() (string, string, string, error) {
	now := f.ac
	if f.src == "dc" {
		now = f.dc
	}
	return f.ac, f.dc, now, nil
}
func (f *fakeWin) setOverlay(g, src string) error {
	if f.setOverlayErr != nil {
		return f.setOverlayErr
	}
	if src != f.src && !f.admin {
		return errNeedAdmin
	}
	if src == "dc" {
		f.dc = g
	} else {
		f.ac = g
	}
	return nil
}
func (f *fakeWin) planBalanced() (bool, error) { return f.balanced, nil }
func (f *fakeWin) gameMode() (int, error)      { return f.gm, nil }
func (f *fakeWin) setGameMode(v int) error     { f.gm = v; return nil }
func (f *fakeWin) toast() (string, error)      { return f.toastV, nil }
func (f *fakeWin) setToast(v string) error     { f.toastV = v; return nil }
func (f *fakeWin) runOnce(on bool) error       { f.runOnceOn = on; return nil }
func (f *fakeWin) procs() ([]proc, error) {
	var out []proc
	for _, p := range f.ps {
		if !f.dead[p.PID] {
			out = append(out, p)
		}
	}
	return out, nil
}
func (f *fakeWin) windows() map[uint32][]uintptr {
	out := map[uint32][]uintptr{}
	for pid, w := range f.wins {
		if !f.dead[pid] {
			out[pid] = w
		}
	}
	return out
}
func (f *fakeWin) postClose(h uintptr) {
	f.posted = append(f.posted, h)
	for pid, ws := range f.wins {
		if slices.Contains(ws, h) && f.closesOn[pid] {
			f.dead[pid] = true
		}
	}
}
func (f *fakeWin) foregroundFull() uint32 { return f.full }
func (f *fakeWin) alive(pid uint32) bool  { return !f.dead[pid] }
func (f *fakeWin) terminate(pid uint32) error {
	f.terminated = append(f.terminated, pid)
	if !f.ignoresTerm[pid] {
		f.dead[pid] = true
	}
	return nil
}
func (f *fakeWin) antivirus() map[string]bool { return f.av }
func (f *fakeWin) start(p string) error       { f.started = append(f.started, p); return nil }
func (f *fakeWin) isFile(p string) bool       { return f.files[p] }
func (f *fakeWin) elevated() bool             { return f.admin }

type fakeRec struct{ acts []core.Activity }

func (r *fakeRec) AddActivity(_ context.Context, a core.Activity) (int64, error) {
	r.acts = append(r.acts, a)
	return int64(len(r.acts)), nil
}

func init() { closeWait, termWait = 0, 0 }

func setup(t *testing.T, cfg config.ProfilesConfig) (*Service, *fakeWin, *fakeRec) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	c := config.Default()
	c.Profiles = cfg
	if err := config.Save(path, c, false); err != nil {
		t.Fatal(err)
	}
	f, r := newFakeWin(), &fakeRec{}
	return newService(filepath.Join(dir, "profiles"), path, f, r, nil), f, r
}

func gamingWith(apps ...config.ProfileApp) config.ProfilesConfig {
	c := config.DefaultProfiles()
	c.Gaming.Apps = apps
	return c
}

func TestGamingSetsEverythingAndNormalPutsItBack(t *testing.T) {
	s, f, r := setup(t, gamingWith(config.ProfileApp{Exe: "Discord.exe", Name: "Discord"}, config.ProfileApp{Exe: "Word.exe", Name: "Word"},
		config.ProfileApp{Exe: "Tray.exe", Name: "Tray"}, config.ProfileApp{Exe: "Steam.exe", Name: "Steam"}))
	f.ps = []proc{
		{PID: 10, Name: "Discord.exe", Path: `C:\Apps\Discord.exe`, Own: true},
		{PID: 11, Name: "Discord.exe", Path: `C:\Apps\Discord.exe`, Own: true},
		{PID: 20, Name: "WORD.EXE", Path: `C:\Office\WORD.EXE`, Own: true},
		{PID: 30, Name: "Tray.exe", Path: `C:\Apps\Tray.exe`, Own: true},
	}
	f.wins = map[uint32][]uintptr{10: {100}, 20: {200}}
	f.closesOn = map[uint32]bool{10: true}
	f.dead[11] = false
	// Discord's helper (11) has no window: it ends when asked.
	if got := s.Closes("gaming"); strings.Join(got, ",") != "Discord,Word,Tray" {
		t.Fatalf("closes %v", got)
	}
	var steps []string
	res := s.Apply(context.Background(), "gaming", func(k string) { steps = append(steps, k) })
	if !res.OK || res.Active != "gaming" || res.Closed != 2 || strings.Join(res.Refused, ",") != "Word" {
		t.Fatalf("%+v", res)
	}
	if strings.Join(steps, ",") != "power,apps,done" {
		t.Errorf("steps %v", steps)
	}
	if f.ac != guidBest || f.gm != 1 || f.toastV != "0" || !f.runOnceOn {
		t.Fatalf("windows %+v", f)
	}
	if slices.Contains(f.terminated, 20) {
		t.Error("an app with a window still up is never ended")
	}
	if got := Summary(res); got != "Gaming profile on · 2 apps closed · Word didn’t close: it may have unsaved work." {
		t.Errorf("summary %q", got)
	}
	st := s.State()
	if st.Active != "gaming" || !st.Calm || st.Lite || !s.Calm() {
		t.Errorf("state %+v", st)
	}
	if again := s.Apply(context.Background(), "gaming", nil); !again.Again {
		t.Error("the same profile again changes nothing")
	}

	// Back to Normal: everything as it was, and the apps open again.
	f.files[`C:\Apps\Discord.exe`], f.files[`C:\Apps\Tray.exe`] = true, true
	back := s.Restore(context.Background(), true)
	if !back.OK || back.Active != "normal" || f.ac != guidBalanced || f.gm != 0 || f.toastV != "1" || f.runOnceOn {
		t.Fatalf("restore %+v / %+v", back, f)
	}
	if strings.Join(f.started, ",") != `C:\Apps\Discord.exe,C:\Apps\Tray.exe` {
		t.Errorf("reopened %v", f.started)
	}
	if s.Active() != "normal" || s.Calm() {
		t.Error("normal")
	}
	if _, err := os.Stat(s.file()); !os.IsNotExist(err) {
		t.Error("active.json is removed")
	}
	if len(r.acts) != 2 || r.acts[0].Title != Summary(res) || r.acts[1].Title != "Back to normal. Everything is as it was." {
		t.Errorf("recorded %+v", r.acts)
	}
}

func TestYourChangesWin(t *testing.T) {
	s, f, _ := setup(t, config.DefaultProfiles())
	s.Apply(context.Background(), "gaming", nil)
	f.ac, f.gm, f.toastV = guidEfficiency, 0, "1" // changed meanwhile
	s.Restore(context.Background(), true)
	if f.ac != guidEfficiency || f.gm != 0 || f.toastV != "1" {
		t.Errorf("a value you changed is kept: %+v", f)
	}
}

func TestNeverClosed(t *testing.T) {
	s, f, _ := setup(t, gamingWith(
		config.ProfileApp{Exe: "explorer.exe"}, config.ProfileApp{Exe: "atlas.exe"}, config.ProfileApp{Exe: "AvastUI.exe"},
		config.ProfileApp{Exe: "Game.exe"}, config.ProfileApp{Exe: "Other.exe"}, config.ProfileApp{Exe: "armourycrate.service.exe"}))
	f.ps = []proc{
		{PID: 1, Name: "explorer.exe", Own: true}, {PID: 2, Name: "atlas.exe", Own: true}, {PID: 3, Name: "AvastUI.exe", Own: true},
		{PID: 4, Name: "Game.exe", Own: true}, {PID: 5, Name: "Other.exe", Own: false}, {PID: 6, Name: "armourycrate.service.exe", Own: true},
	}
	f.av = map[string]bool{"avastui": true}
	f.full = 4
	if got := s.Closes("gaming"); len(got) != 0 {
		t.Fatalf("closes %v", got)
	}
	for _, x := range []string{"explorer.exe", "ATLAS.exe", "conhost.exe", `C:\x\RoGLiveService.exe`, ""} {
		if !s.Denied(x) {
			t.Errorf("%q is never closed", x)
		}
	}
	if s.Denied("Discord.exe") {
		t.Error("Discord may be closed")
	}
}

func TestGamingToQuietGoesThroughNormal(t *testing.T) {
	c := gamingWith(config.ProfileApp{Exe: "Spotify.exe", Name: "Spotify"})
	c.Quiet.Apps = []config.ProfileApp{{Exe: "Spotify.exe", Name: "Spotify"}}
	s, f, _ := setup(t, c)
	f.ps = []proc{{PID: 7, Name: "Spotify.exe", Path: `C:\S\Spotify.exe`, Own: true}}
	f.wins = map[uint32][]uintptr{7: {70}}
	f.closesOn = map[uint32]bool{7: true}
	f.files[`C:\S\Spotify.exe`] = true
	s.Apply(context.Background(), "gaming", nil)
	var steps []string
	res := s.Apply(context.Background(), "quiet", func(k string) { steps = append(steps, k) })
	if res.Active != "quiet" || steps[0] != "restore" || len(f.started) != 0 {
		t.Fatalf("%+v %v started %v", res, steps, f.started)
	}
	if f.ac != guidEfficiency || f.toastV != "1" || f.gm != 0 {
		t.Errorf("Quiet: efficiency, notifications back, Game Mode back: %+v", f)
	}
	if st := s.State(); !st.Lite || st.Calm {
		t.Errorf("quiet %+v", st)
	}
}

func TestPowerPlanAndOtherSource(t *testing.T) {
	s, f, _ := setup(t, config.DefaultProfiles())
	f.balanced = false
	res := s.Apply(context.Background(), "gaming", nil)
	if res.Steps[0].St != "skip" || f.ac != guidBalanced || !strings.Contains(Summary(res), "Your power plan decides the power mode.") {
		t.Fatalf("%+v", res)
	}
	s.Restore(context.Background(), false)

	// Unplugged while Gaming is on: the battery's mode is set too (Tick).
	f.balanced = true
	s.Apply(context.Background(), "gaming", nil)
	f.src = "dc"
	s.Tick()
	if f.dc != guidBest {
		t.Fatalf("dc %q", f.dc)
	}
	// Plugged in again and back to Normal, not administrator: the battery's
	// mode waits until the PC runs on battery.
	f.src = "ac"
	s.Restore(context.Background(), false)
	if f.ac != guidBalanced || f.dc != guidBest {
		t.Fatalf("ac %q dc %q", f.ac, f.dc)
	}
	f.src = "dc"
	s.Tick()
	if f.dc != guidBalanced {
		t.Errorf("settled %q", f.dc)
	}
	if _, err := os.Stat(s.pending()); !os.IsNotExist(err) {
		t.Error("pending.json is removed")
	}
}

func TestLeftOverIsUndoneAtStart(t *testing.T) {
	s, f, _ := setup(t, gamingWith(config.ProfileApp{Exe: "Discord.exe", Name: "Discord"}))
	f.ps = []proc{{PID: 10, Name: "Discord.exe", Path: `C:\D\Discord.exe`, Own: true}}
	f.wins = map[uint32][]uintptr{10: {1}}
	f.closesOn = map[uint32]bool{10: true}
	f.files[`C:\D\Discord.exe`] = true
	s.Apply(context.Background(), "gaming", nil)
	// ATLAS ended without going back to Normal; a new start:
	s2 := newService(s.dir, s.cfgPath, f, nil, nil)
	if !s2.RestoreLeftOver(false) {
		t.Fatal("undone")
	}
	if f.toastV != "1" || f.ac != guidBalanced || len(f.started) != 0 {
		t.Errorf("put back, apps left closed: %+v", f)
	}
	if !s2.State().Leftover || s2.State().Leftover {
		t.Error("said once")
	}
	if s2.RestoreLeftOver(true) {
		t.Error("nothing left")
	}
}

func TestCandidates(t *testing.T) {
	c := gamingWith(config.ProfileApp{Exe: "Old.exe", Name: "Old app"}, config.ProfileApp{Exe: "Steam.exe", Name: "Steam"})
	s, f, _ := setup(t, c)
	f.ps = []proc{
		{PID: 1, Name: "Steam.exe", Mem: 100, Own: true}, {PID: 2, Name: "Steam.exe", Mem: 50, Own: true},
		{PID: 3, Name: "chrome.exe", Mem: 900, Own: true}, {PID: 4, Name: "explorer.exe", Mem: 999, Own: true},
		{PID: 5, Name: "Tray.exe", Mem: 10, Own: true}, {PID: 6, Name: "Admin.exe", Mem: 10, Own: false},
	}
	f.wins = map[uint32][]uintptr{1: {1}, 3: {3}, 4: {4}, 6: {6}}
	got := s.Candidates(context.Background())
	var rows []string
	for _, x := range got {
		rows = append(rows, x.Exe+":"+map[bool]string{true: "chosen", false: "-"}[x.Chosen]+":"+itoa(int(x.Mem)))
	}
	if strings.Join(rows, " ") != "chrome.exe:-:900 Steam.exe:chosen:150 Old.exe:chosen:0" {
		t.Errorf("%v", rows)
	}
}

func TestStateFileSurvivesARestart(t *testing.T) {
	s, _, _ := setup(t, config.DefaultProfiles())
	s.now = func() time.Time { return time.Unix(1_700_000_000, 0) }
	s.Apply(context.Background(), "quiet", nil)
	s2 := newService(s.dir, s.cfgPath, newFakeWin(), nil, nil)
	if st := s2.State(); st.Active != "quiet" || st.Since.Unix() != 1_700_000_000 {
		t.Errorf("%+v", st)
	}
}
