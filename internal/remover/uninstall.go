package remover

import (
	"context"
	"errors"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

// Running uninstallers (StellarHub's uninstaller.py).
//
// NSIS and Inno copy themselves to the temp folder, start the copy and
// exit at once, so the uninstaller runs inside a Windows job and ATLAS
// waits until the whole job is empty, not just the first process.
//
// Two things can keep that wait going after the work is done or stuck: an
// uninstaller that opens something of its own at the end (a survey page, the
// program's helper) leaves the job busy after the program is gone from
// Windows' list, and a "silent" uninstaller can stop on a question in a
// window nobody sees. The first is noticed (the entry is gone and only
// processes that aren't an uninstaller are left) and ATLAS stops waiting;
// the second is told to you, and you choose (show the window, run it again
// with windows, or stop waiting). Nothing is ever closed or killed here.

// Proc is a running process.
type Proc struct {
	PID  int
	Name string
	Path string
}

// RunResult is how a tracked command went.
type RunResult struct {
	ExitCode  int
	HasExit   bool
	Processes int
	Seconds   float64
	Cancelled bool
	Timeout   bool
	Abandoned bool
	Lingering []string
}

// Machine is what uninstalling needs from Windows.
type Machine interface {
	Admin() bool
	PendingReboot() bool
	// ProcessesIn are the processes running from these folders.
	ProcessesIn(dirs []string) []Proc
	Kill(pid int) bool
	// RunTracked runs a command line and waits for it and everything it
	// starts (a job object), reporting to w.
	RunTracked(ctx context.Context, cmd string, timeout time.Duration, w *Watch) RunResult
	// ShowWindows brings the processes' titled windows to the front.
	ShowWindows(pids []int) int
	RemoveStoreApp(ctx context.Context, p Program) error
	StoreRegistered(ctx context.Context, p Program) bool
	MSIInstalled(code string) bool
	KeyExists(r RegRef) bool
	RestorePoint(ctx context.Context, desc string) core.RestorePointResult
	// StoreApps are the removable Microsoft Store apps.
	StoreApps(ctx context.Context) []Program
	// MSILocation is where Windows Installer says a product is.
	MSILocation(code string) string
}

// Watch is what happens while an uninstaller runs.
type Watch struct {
	// Gone says the program has left Windows' list (asked every few seconds).
	Gone func() bool
	// OnStall is called once when the job has done nothing for StallAfter
	// (with the seconds idle), and again with 0 when it moves.
	OnStall func(idle int)

	LingerFor  time.Duration
	StallAfter time.Duration
	LookEvery  time.Duration

	mu          sync.Mutex
	abandon     chan struct{}
	once        sync.Once
	interactive bool
	pids        []int
	stalled     bool
}

// NewWatch has StellarHub's timings: 20 s of lingering, 150 s of stall,
// a look every 4 s.
func NewWatch(gone func() bool, onStall func(int)) *Watch {
	return &Watch{Gone: gone, OnStall: onStall, LingerFor: 20 * time.Second, StallAfter: 150 * time.Second,
		LookEvery: 4 * time.Second, abandon: make(chan struct{})}
}

// StopWaiting stops waiting at once (nothing is closed); interactive runs
// the uninstaller again with its windows.
func (w *Watch) StopWaiting(interactive bool) {
	w.mu.Lock()
	w.interactive = interactive
	w.mu.Unlock()
	w.once.Do(func() { close(w.abandon) })
}

// Abandoned is closed when you stop waiting.
func (w *Watch) Abandoned() <-chan struct{} { return w.abandon }

func (w *Watch) isAbandoned() bool {
	select {
	case <-w.abandon:
		return true
	default:
		return false
	}
}

func (w *Watch) reset() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.abandon, w.once, w.interactive = make(chan struct{}), sync.Once{}, false
}

// SetPIDs records the job's processes at the last look.
func (w *Watch) SetPIDs(p []int) { w.mu.Lock(); w.pids = p; w.mu.Unlock() }

// PIDs are the job's processes at the last look.
func (w *Watch) PIDs() []int { w.mu.Lock(); defer w.mu.Unlock(); return append([]int(nil), w.pids...) }

// Stalled is whether the job is doing nothing.
func (w *Watch) Stalled() bool { w.mu.Lock(); defer w.mu.Unlock(); return w.stalled }

// Stall reports idle seconds (0: it moves again).
func (w *Watch) Stall(idle int) {
	w.mu.Lock()
	w.stalled = idle > 0
	f := w.OnStall
	w.mu.Unlock()
	if f != nil {
		f(idle)
	}
}

// What an uninstaller runs (its own copy, a setup engine, Windows Installer,
// the shell that started it): while one of these is left, it may still be
// working.
var uninstallerish = regexp.MustCompile(`(?i)unins|uninst|setup|install|msiexec|^au_|^un_a|_iu14d2n|^_is|isbew|^cmd\.exe$|` +
	`rundll32|dllhost|bootstrap|remov|deinst|cleanup|^powershell|^pwsh|wscript|cscript|mshta`)

// Lingering are the names of the processes that are clearly not an
// uninstaller at work, or nil while any of them could be one.
func Lingering(procs []Proc, temp string, norm func(string) string) []string {
	if norm == nil {
		norm = strings.ToLower
	}
	if temp != "" {
		temp = norm(temp)
	}
	var names []string
	for _, p := range procs {
		if p.Name == "" || strings.EqualFold(p.Name, "conhost.exe") {
			continue
		}
		if uninstallerish.MatchString(p.Name) {
			return nil
		}
		if temp != "" && p.Path != "" && strings.HasPrefix(norm(p.Path), strings.TrimRight(temp, `\/`)+string(filepath.Separator)) {
			return nil // an uninstaller's copy of itself in the temp folder
		}
		if temp != "" && p.Path != "" && strings.HasPrefix(norm(p.Path), strings.TrimRight(temp, `\/`)+`\`) {
			return nil
		}
		names = append(names, p.Name)
	}
	return names
}

// Uninstaller runs a program's own uninstaller.
type Uninstaller struct {
	M   Machine
	Sys System
}

// StillRegistered: Windows still lists the program.
func (u *Uninstaller) StillRegistered(ctx context.Context, p Program) bool {
	if p.Source == SourceStore {
		return u.M.StoreRegistered(ctx, p)
	}
	if p.MSICode != "" && u.M.MSIInstalled(p.MSICode) {
		return true
	}
	if p.Key == "" {
		return false
	}
	ref, err := ParseRegRef(p.Key)
	return err == nil && u.M.KeyExists(ref)
}

// Prepare is what is known before uninstalling.
func (u *Uninstaller) Prepare(p Program) core.UninstallPrep {
	var procs []string
	if p.Location != "" && u.Sys.IsDir(p.Location) {
		for _, pr := range u.M.ProcessesIn([]string{p.Location}) {
			procs = append(procs, pr.Name)
		}
	}
	cmd, _ := UninstallCommand(p, false)
	q, can := UninstallCommand(p, true)
	if !can {
		q = ""
	}
	if p.Source == SourceStore {
		cmd, q = "Remove-AppxPackage", "Remove-AppxPackage"
	}
	return core.UninstallPrep{Command: cmd, QuietCommand: q, HasUninstall: cmd != "", Processes: procs, Admin: u.M.Admin()}
}

// CloseProcesses closes what runs from the program's folder.
func (u *Uninstaller) CloseProcesses(p Program) []string {
	if p.Location == "" || !u.Sys.IsDir(p.Location) {
		return nil
	}
	var closed []string
	for _, pr := range u.M.ProcessesIn([]string{p.Location}) {
		if u.M.Kill(pr.PID) {
			closed = append(closed, pr.Name)
		}
	}
	if len(closed) > 0 {
		time.Sleep(600 * time.Millisecond)
	}
	return closed
}

// ErrNoUninstaller: the entry gives no way to uninstall.
var ErrNoUninstaller = errors.New("The program has no uninstaller")

// Run runs the official uninstaller and waits for it.
func (u *Uninstaller) Run(ctx context.Context, p Program, quiet bool, w *Watch) core.UninstallRun {
	t0 := time.Now()
	if p.Source == SourceStore {
		err := u.M.RemoveStoreApp(ctx, p)
		u.Sys.Invalidate()
		r := core.UninstallRun{OK: err == nil, Seconds: time.Since(t0).Seconds(), Command: "Remove-AppxPackage", Quiet: true}
		if err != nil {
			r.Error = trunc(err.Error(), 400)
		}
		r.StillRegistered = u.StillRegistered(ctx, p)
		r.OK = r.OK && !r.StillRegistered
		return r
	}
	cmd, isQuiet := UninstallCommand(p, quiet)
	if cmd == "" {
		return core.UninstallRun{Error: ErrNoUninstaller.Error(), StillRegistered: true}
	}
	res := u.M.RunTracked(ctx, cmd, time.Hour, w)
	retried := false
	if res.Abandoned && w != nil {
		w.mu.Lock()
		again := w.interactive
		w.mu.Unlock()
		if again {
			// "Run it with windows": the silent run is left as it is.
			if icmd, _ := UninstallCommand(p, false); icmd != "" {
				w.reset()
				cmd, isQuiet, retried = icmd, false, true
				res = u.M.RunTracked(ctx, icmd, time.Hour, w)
			}
		}
	}
	// Steam and other launchers hand over to a process that was already
	// running: wait for the entry to go.
	if !res.Cancelled && p.Kind == "steam" {
		end := time.Now().Add(5 * time.Minute)
		for u.StillRegistered(ctx, p) && time.Now().Before(end) && ctx.Err() == nil {
			time.Sleep(time.Second)
		}
	}
	time.Sleep(500 * time.Millisecond)
	u.Sys.Invalidate()
	reg := u.StillRegistered(ctx, p)
	return core.UninstallRun{OK: !reg && !res.Cancelled, ExitCode: res.ExitCode, Seconds: res.Seconds, Processes: res.Processes,
		Cancelled: res.Cancelled, Timeout: res.Timeout, Abandoned: res.Abandoned, Retried: retried, Lingering: res.Lingering,
		StillRegistered: reg, Command: cmd, Quiet: isQuiet}
}
