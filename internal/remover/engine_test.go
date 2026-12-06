package remover

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

func TestDetectKindAndCommands(t *testing.T) {
	f := newFakeWin()
	for _, c := range []struct {
		u, key, want string
		wi           bool
	}{
		{`MsiExec.exe /X{12345678-1234-1234-1234-123456789012}`, "{12345678-1234-1234-1234-123456789012}", "msi", false},
		{`"C:\Program Files\Acme\unins000.exe"`, "Acme_is1", "inno", false},
		{`"C:\Users\a\AppData\Local\Discord\Update.exe" --uninstall`, "Discord", "squirrel", false},
		{`"C:\Program Files (x86)\Steam\steam.exe" steam://uninstall/570`, "Steam App 570", "steam", false},
		{`"C:\ProgramData\Package Cache\{x}\setup.exe" /uninstall`, "x", "burn", false},
		{`"C:\Program Files\Google\Chrome\Application\1\Installer\setup.exe" --uninstall --system-level`, "Chrome", "chromium", false},
		{`"C:\Program Files\7-Zip\Uninstall.exe"`, "7-Zip", "nsis", false},
		{`C:\Program Files\Acme\acme.exe /remove`, "Acme", "other", false},
		{``, "x", "msi", true},
	} {
		if got := DetectKind(c.u, c.key, c.wi, f); got != c.want {
			t.Errorf("%q: %s, want %s", c.u, got, c.want)
		}
	}
	p := Program{Kind: "inno", Uninstall: `"C:\A\unins000.exe"`}
	if cmd, q := UninstallCommand(p, true); cmd != `"C:\A\unins000.exe" /VERYSILENT /SUPPRESSMSGBOXES /NORESTART` || !q {
		t.Errorf("%s %v", cmd, q)
	}
	p = Program{Kind: "msi", MSICode: "{X}", Uninstall: "MsiExec.exe /I{X}"}
	if cmd, _ := UninstallCommand(p, true); cmd != "msiexec.exe /x {X} /qn /norestart" {
		t.Error(cmd)
	}
	p = Program{Kind: "other", Uninstall: "a.exe", Quiet: "a.exe /quiet"}
	if cmd, q := UninstallCommand(p, true); cmd != "a.exe /quiet" || !q || !CanQuiet(p) {
		t.Error(cmd, q)
	}
	if CanQuiet(Program{Kind: "other"}) {
		t.Error("other can't be quiet")
	}
}

func TestProgramFromEntry(t *testing.T) {
	f := newFakeWin()
	f.file(`C:\Program Files\Acme Paint\paint.exe`, 1)
	r := newRules(f)
	e := UninstallEntry{Hive: "HKLM", View: V32, KeyName: "AcmePaint", Path: uninstallKey + `\AcmePaint`, Vals: map[string]string{
		"DisplayName": " Acme Paint ", "DisplayVersion": "2.1", "Publisher": "Acme Inc.", "UninstallString": `"C:\Program Files\Acme Paint\gone.exe"`,
		"DisplayIcon": `C:\Program Files\Acme Paint\paint.exe,0`, "InstallDate": "20260102", "EstimatedSize": "100"}}
	p, ok := ProgramFromEntry(e, f, r, nil)
	if !ok || p.Name != "Acme Paint" || p.Arch != "32-bit" || p.Date != "2026-01-02" || p.Size != 102400 ||
		p.Location != `C:\Program Files\Acme Paint` || !p.LocationInferred || !p.Broken || p.Kind != "other" {
		t.Fatalf("%+v", p)
	}
	for _, v := range []map[string]string{{"DisplayName": "KB1", "ReleaseType": "Update"}, {"DisplayName": "x", "SystemComponent": "1"},
		{"DisplayName": "x", "ParentKeyName": "y"}, {}} {
		if _, ok := ProgramFromEntry(UninstallEntry{Hive: "HKCU", Vals: v}, f, r, nil); ok {
			t.Errorf("listed %v", v)
		}
	}
	// "C:\Program Files" is never a program's folder.
	e.Vals["InstallLocation"] = `C:\Program Files`
	if p, _ := ProgramFromEntry(e, f, r, nil); p.Location != "" {
		t.Errorf("location %q", p.Location)
	}
	if p := StoreProgram("Microsoft.WindowsStore", "f", "fam", "1", "", "", "", ""); p.Protected == nil || !p.Protected.Blocked {
		t.Error("essential Store app not blocked")
	}
	if p := StoreProgram("Microsoft.WindowsNotepad", "f", "fam", "1", "", "", "Microsoft Corporation", ""); p.Name != "Windows Notepad" || p.Protected != nil {
		t.Errorf("%+v", p)
	}
}

func TestLingering(t *testing.T) {
	if Lingering([]Proc{{Name: "unins000.exe"}}, "", nil) != nil {
		t.Error("an uninstaller lingers")
	}
	if Lingering([]Proc{{Name: "a.tmp", Path: `c:\temp\is-x\a.tmp`}}, `C:\Temp`, nil) != nil {
		t.Error("a copy in temp lingers")
	}
	if got := Lingering([]Proc{{Name: "conhost.exe"}, {Name: "msedge.exe", Path: `c:\edge\msedge.exe`}}, `C:\Temp`, nil); len(got) != 1 || got[0] != "msedge.exe" {
		t.Errorf("%v", got)
	}
}

// fakeMachine runs nothing: the "uninstaller" deletes the registry key.
type fakeMachine struct {
	mu      sync.Mutex
	f       *fakeWin
	admin   bool
	cmds    []string
	stall   bool
	killed  []int
	procs   []Proc
	rp      int
	removed bool
}

func (m *fakeMachine) Admin() bool                         { return m.admin }
func (m *fakeMachine) PendingReboot() bool                 { return false }
func (m *fakeMachine) ProcessesIn([]string) []Proc         { return m.procs }
func (m *fakeMachine) Kill(pid int) bool                   { m.killed = append(m.killed, pid); return true }
func (m *fakeMachine) ShowWindows(p []int) int             { return len(p) }
func (m *fakeMachine) MSIInstalled(string) bool            { return false }
func (m *fakeMachine) KeyExists(r RegRef) bool             { return m.f.KeyExists(r) }
func (m *fakeMachine) StoreApps(context.Context) []Program { return nil }
func (m *fakeMachine) MSILocation(string) string           { return "" }
func (m *fakeMachine) RemoveStoreApp(context.Context, Program) error {
	m.removed = true
	return nil
}
func (m *fakeMachine) StoreRegistered(context.Context, Program) bool { return !m.removed }
func (m *fakeMachine) RestorePoint(context.Context, string) core.RestorePointResult {
	m.rp++
	return core.RestorePointResult{OK: true}
}
func (m *fakeMachine) RunTracked(ctx context.Context, cmd string, _ time.Duration, w *Watch) RunResult {
	m.mu.Lock()
	m.cmds = append(m.cmds, cmd)
	stall := m.stall
	m.mu.Unlock()
	if stall {
		w.SetPIDs([]int{42})
		w.Stall(150)
		select {
		case <-w.Abandoned():
			return RunResult{Abandoned: true}
		case <-ctx.Done():
			return RunResult{Cancelled: true}
		}
	}
	delete(m.f.keys, keyID("HKLM", V64, uninstallKey+`\AcmePaint`))
	return RunResult{HasExit: true, Processes: 2, Seconds: 1}
}

func engineWithAcme(t *testing.T) (*Engine, *fakeMachine, Program) {
	f := newFakeWin()
	f.file(`C:\Program Files\Acme Paint\paint.exe`, 10)
	f.file(`C:\Users\ana\AppData\Roaming\Acme Paint\x.ini`, 1)
	f.key("HKLM", V64, uninstallKey+`\AcmePaint`, map[string]string{"DisplayName": "Acme Paint", "Publisher": "Acme",
		"UninstallString": `"C:\Program Files\Acme Paint\unins000.exe"`, "InstallLocation": `C:\Program Files\Acme Paint`})
	m := &fakeMachine{f: f, admin: true, procs: []Proc{{PID: 7, Name: "paint.exe"}}}
	e := NewWith(t.TempDir(), f, newFakeOps(), m)
	p, ok := ProgramFromEntry(UninstallEntry{Hive: "HKLM", View: V64, KeyName: "AcmePaint", Path: uninstallKey + `\AcmePaint`,
		Vals: f.keys[keyID("HKLM", V64, uninstallKey+`\AcmePaint`)]}, f, newRules(f), nil)
	if !ok {
		t.Fatal("no program")
	}
	e.progs = []Program{p}
	return e, m, p
}

func TestUninstallFlow(t *testing.T) {
	e, m, p := engineWithAcme(t)
	var steps []string
	res, err := e.Uninstall(context.Background(), p, core.UninstallOptions{Mode: "quiet", RestorePoint: true},
		func(u core.UninstallProgress) {
			if u.Step != "scan" || u.Status != "running" {
				steps = append(steps, u.Step+":"+u.Status)
			}
		})
	if err != nil {
		t.Fatal(err)
	}
	want := "restore:running restore:done close:running close:done uninstall:running uninstall:done scan:done"
	if strings.Join(steps, " ") != want {
		t.Errorf("steps %v", steps)
	}
	if m.rp != 1 || len(m.killed) != 1 || !strings.HasSuffix(m.cmds[0], "/VERYSILENT /SUPPRESSMSGBOXES /NORESTART") {
		t.Errorf("rp %d killed %v cmds %v", m.rp, m.killed, m.cmds)
	}
	if res.Run == nil || !res.Run.OK || res.StillRegistered || res.Scan == nil {
		t.Fatalf("%+v", res)
	}
	found := false
	for _, it := range res.Scan.Items {
		if it.Target == `C:\Users\ana\AppData\Roaming\Acme Paint` {
			found = true
		}
	}
	if !found {
		t.Errorf("leftover not found: %+v", res.Scan.Items)
	}
	if h := e.History(); len(h) != 1 || h[0].Action != "uninstall" || h[0].Title != "Acme Paint" {
		t.Errorf("history %+v", h)
	}
	// The leftovers go to the quarantine when chosen.
	var ids []string
	for _, it := range res.Scan.Items {
		if it.Selected {
			ids = append(ids, it.ID)
		}
	}
	if _, err := e.Remove(context.Background(), "nope", ids, nil); err != ErrScanExpired {
		t.Errorf("expired scan: %v", err)
	}
}

func TestUninstallProtections(t *testing.T) {
	e, _, p := engineWithAcme(t)
	p.Protected = &ProgramProtection{Blocked: true}
	if _, err := e.Uninstall(context.Background(), p, core.UninstallOptions{}, nil); err == nil {
		t.Error("blocked program uninstalled")
	}
	p.Protected = &ProgramProtection{NoForce: true}
	if _, err := e.Uninstall(context.Background(), p, core.UninstallOptions{Mode: "forced"}, nil); err == nil {
		t.Error("forced on a no-force program")
	}
	// Without a Machine (Linux) only forced (leftovers only) works.
	l := NewWith(t.TempDir(), newFakeWin(), newFakeOps(), nil)
	if _, err := l.Uninstall(context.Background(), Program{ID: "x", Name: "X"}, core.UninstallOptions{}, nil); err != ErrNeedsPackageManager {
		t.Errorf("%v", err)
	}
	if r, err := l.Uninstall(context.Background(), Program{ID: "x", Name: "X"}, core.UninstallOptions{Mode: "forced"}, nil); err != nil || r.Scan == nil {
		t.Errorf("%+v %v", r, err)
	}
}

func TestStalledUninstallerAndRetryWithWindows(t *testing.T) {
	e, m, p := engineWithAcme(t)
	m.stall = true
	stalled := make(chan int, 4)
	done := make(chan core.UninstallResult)
	go func() {
		r, _ := e.Uninstall(context.Background(), p, core.UninstallOptions{Mode: "quiet"}, func(u core.UninstallProgress) {
			if u.Stalled > 0 {
				stalled <- u.Stalled
			}
		})
		done <- r
	}()
	if s := <-stalled; s != 150 {
		t.Errorf("stalled %d", s)
	}
	if !e.StopWaiting(p.ID, "show") {
		t.Error("no window shown")
	}
	m.mu.Lock()
	m.stall = false
	m.mu.Unlock()
	if !e.StopWaiting(p.ID, "windows") {
		t.Fatal("not waiting")
	}
	r := <-done
	if r.Run == nil || !r.Run.Retried || r.Run.Quiet || len(m.cmds) != 2 || strings.Contains(m.cmds[1], "VERYSILENT") {
		t.Fatalf("%+v %v", r.Run, m.cmds)
	}
	if e.StopWaiting(p.ID, "stop") {
		t.Error("still waiting after the end")
	}
}

func TestStopWaitingLeavesItOpen(t *testing.T) {
	e, m, p := engineWithAcme(t)
	m.stall = true
	done := make(chan core.UninstallResult)
	go func() {
		r, _ := e.Uninstall(context.Background(), p, core.UninstallOptions{Mode: "quiet"}, nil)
		done <- r
	}()
	for !e.StopWaiting(p.ID, "stop") {
		time.Sleep(5 * time.Millisecond)
	}
	r := <-done
	if !r.Abandoned || !r.Cancelled || r.Scan != nil {
		t.Errorf("%+v", r)
	}
}

func TestBatch(t *testing.T) {
	e, m, p := engineWithAcme(t)
	blocked := Program{ID: "b", Name: "Defender", Protected: &ProgramProtection{Blocked: true}}
	var ends []string
	res, err := e.BatchUninstall(context.Background(), []Program{blocked, p}, true, func(u core.UninstallProgress) {
		if u.Step == "end" {
			ends = append(ends, u.Status)
		}
	})
	if err != nil || len(res) != 2 || res[0].Err == "" || res[1].Scan == nil || res[1].Scan.Level != LevelSafe {
		t.Fatalf("%+v %v", res, err)
	}
	if strings.Join(ends, " ") != "error done" || m.rp != 1 {
		t.Errorf("%v rp %d", ends, m.rp)
	}
}

func TestSettings(t *testing.T) {
	e := NewWith(t.TempDir(), newFakeWin(), newFakeOps(), nil)
	if s := e.Settings(); s.DeleteMode != "quarantine" || s.QuarantineDays != 14 || s.DefaultLevel != LevelModerate || !s.RestorePoint || !s.ShowStore {
		t.Errorf("defaults %+v", s)
	}
	n, err := e.SaveSettings(core.RemoverSettings{DeleteMode: "delete", QuarantineDays: 9, DefaultLevel: "deep", Exclusions: []string{`D:\Keep`}})
	if err != nil || n.QuarantineDays != 14 || n.DefaultLevel != LevelModerate || n.RestorePoint {
		t.Errorf("%+v %v", n, err)
	}
	if s := e.Settings(); s.DeleteMode != "delete" || s.RestorePoint || s.Exclusions[0] != `D:\Keep` {
		t.Errorf("saved %+v", s)
	}
	os.WriteFile(filepath.Join(e.Dir, "settings.json"), []byte(`{"delete_mode":"shred","quarantine_days":"x"}`), 0o644)
	if s := e.Settings(); s.DeleteMode != "quarantine" {
		t.Errorf("bad file %+v", s)
	}
	e.log("remove", "A", nil)
	e.log("restore", "B", map[string]any{"ok": 1})
	if h := e.History(); len(h) != 2 || h[0].Title != "B" {
		t.Errorf("%+v", h)
	}
	if e.ClearHistory() != nil || len(e.History()) != 0 || e.ClearHistory() != nil {
		t.Error("clear")
	}
}

func TestWatchedInstallOnWindows(t *testing.T) {
	f := newFakeWin()
	f.key("HKCU", 0, `Software\Old`, nil)
	f.key("HKCU", 0, `Software\Microsoft\Windows\CurrentVersion\Run`, nil)
	f.key("HKLM", V64, uninstallKey+`\Other`, nil)
	e := NewWith(t.TempDir(), f, newFakeOps(), nil)
	tr, err := e.WatchStart(context.Background(), "")
	if err != nil || tr.Status != "running" || tr.Name != "Watched install" {
		t.Fatalf("%+v %v", tr, err)
	}
	// The "installer" runs.
	f.file(`C:\Program Files\NewApp\app.exe`, 50)
	f.file(`C:\Program Files\NewApp\lib\x.dll`, 5)
	f.file(`C:\Users\ana\AppData\Local\Temp\setup.log`, 1)
	f.key("HKCU", 0, `Software\NewApp\Settings`, map[string]string{"a": "1"})
	f.key("HKLM", V64, uninstallKey+`\NewApp`, map[string]string{"DisplayName": "NewApp"})
	f.key("HKCU", 0, `Software\Microsoft\Windows\CurrentVersion\Run`, map[string]string{"NewApp": "app.exe"})
	f.tasks = []Task{{Path: `\NewApp Update`}}
	tr, err = e.WatchStop(context.Background(), tr.ID)
	if err != nil || tr.Status != "done" {
		t.Fatalf("%+v %v", tr, err)
	}
	sc, err := e.TraceScan(context.Background(), tr.ID)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, it := range sc.Items {
		got[it.Kind+" "+it.Display] = true
	}
	for _, w := range []string{`folder C:\Program Files\NewApp`, `regkey HKCU\Software\NewApp`,
		`regkey HKLM\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\NewApp`, `task Task: \NewApp Update`,
		`regvalue HKCU\Software\Microsoft\Windows\CurrentVersion\Run  →  NewApp`} {
		if !got[w] {
			t.Errorf("missing %s in %v", w, got)
		}
	}
	for k := range got {
		if strings.Contains(k, "Temp") || strings.Contains(k, `\Old`) || strings.Contains(k, `lib`) {
			t.Errorf("noise: %s", k)
		}
	}
	if len(e.Traces()) != 1 || e.DeleteTrace(tr.ID) != nil || len(e.Traces()) != 0 || e.DeleteTrace("..") == nil {
		t.Error("delete trace")
	}
}

func TestQuarantineThroughEngine(t *testing.T) {
	e, _, p := engineWithAcme(t)
	ops := e.Ops.(*fakeOps)
	key := RegRef{Hive: "HKCU", Path: `Software\Acme Paint`}
	ops.keys[kid(key)] = true
	e.scans["k"] = scanEntry{program: p, items: []core.Leftover{
		{ID: "a", Kind: "regkey", Target: key.String(), Display: "k"},
		{ID: "b", Kind: "regkey", Target: RegRef{Hive: "HKCU", Path: `Software\Blocked`}.String(), Blocked: "x"}}}
	res, err := e.Remove(context.Background(), "k", []string{"a", "b"}, nil)
	if err != nil || res.OK != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	ss := e.Quarantine()
	if len(ss) != 1 || len(ss[0].Items) != 1 {
		t.Fatalf("%+v", ss)
	}
	if r, err := e.Restore(context.Background(), ss[0].ID, nil, nil); err != nil || r.OK != 1 || !ops.keys[kid(key)] {
		t.Fatalf("%+v %v", r, err)
	}
	if ss := e.Quarantine(); len(ss) != 1 || !ss[0].Restored || ss[0].Count != 0 {
		t.Errorf("restored session %+v", ss)
	}
	e.scans["k"] = scanEntry{program: p, items: []core.Leftover{{ID: "a", Kind: "regkey", Target: key.String(), Display: "k"}}}
	if _, err := e.Remove(context.Background(), "k", []string{"a"}, nil); err != nil {
		t.Fatal(err)
	}
	if n, err := e.EmptyQuarantine(); err != nil || n != 1 || len(e.Quarantine()) != 0 {
		t.Errorf("empty %d %v", n, err)
	}
	if h := e.History(); h[0].Action != "empty" || h[2].Action != "restore" || h[3].Action != "remove" {
		t.Errorf("%+v", h)
	}
}

type recs struct{ got []core.Activity }

func (r *recs) AddActivity(_ context.Context, a core.Activity) (int64, error) {
	r.got = append(r.got, a)
	return int64(len(r.got)), nil
}

func TestPackageModeAndActivity(t *testing.T) {
	l := NewWith(t.TempDir(), newFakeWin(), newFakeOps(), nil)
	rec := &recs{}
	l.Rec = rec
	var steps []string
	r, err := l.Uninstall(context.Background(), Program{ID: "apt|x", Name: "X"}, core.UninstallOptions{Mode: "package"}, func(u core.UninstallProgress) {
		if u.Step == "uninstall" {
			steps = append(steps, u.Status+":"+u.Detail)
		}
	})
	if err != nil || r.Scan == nil || len(steps) != 1 || steps[0] != "done:Removed by its package manager" {
		t.Fatalf("%+v %v %v", r, err, steps)
	}
	if len(rec.got) != 1 || rec.got[0].Kind != "remover.uninstall" || rec.got[0].Title != "X uninstalled" || rec.got[0].Summary != "Package manager mode." {
		t.Errorf("%+v", rec.got)
	}
	if h := l.History(); h[0].Detail["mode"] != "package" {
		t.Errorf("%+v", h)
	}
}
