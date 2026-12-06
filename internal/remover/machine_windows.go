//go:build windows

package remover

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/drivers"
	"github.com/deepakraj1207/atlas/internal/winps"
)

// WinMachine runs uninstallers on Windows.
type WinMachine struct{ Sys System }

// NewMachine is this PC's Machine (nil off Windows).
func NewMachine(sys System) Machine { return &WinMachine{Sys: sys} }

func (m *WinMachine) Admin() bool { return windows.GetCurrentProcessToken().IsElevated() }

func (m *WinMachine) PendingReboot() bool {
	if v := getValue("HKLM", `SYSTEM\CurrentControlSet\Control\Session Manager`, "PendingFileRenameOperations", 0); v != "" {
		return true
	}
	for _, k := range []string{`SOFTWARE\Microsoft\Windows\CurrentVersion\Component Based Servicing\RebootPending`,
		`SOFTWARE\Microsoft\Windows\CurrentVersion\WindowsUpdate\Auto Update\RebootRequired`} {
		if m.KeyExists(RegRef{Hive: "HKLM", Path: k, View: V64}) {
			return true
		}
	}
	return false
}

func (m *WinMachine) KeyExists(r RegRef) bool { return WinOps{}.KeyExists(r) }

func (m *WinMachine) MSIInstalled(code string) bool { return m.Sys.MSIInstalled(code) }

func procImage(pid uint32) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, 1024)
	n := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &n); err != nil {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}

func allProcs() []Proc {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(snap)
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	var out []Proc
	self := uint32(os.Getpid())
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		if e.ProcessID == 0 || e.ProcessID == 4 || e.ProcessID == self {
			continue
		}
		out = append(out, Proc{PID: int(e.ProcessID), Name: windows.UTF16ToString(e.ExeFile[:]), Path: procImage(e.ProcessID)})
	}
	return out
}

func (m *WinMachine) ProcessesIn(dirs []string) []Proc {
	var norm []string
	for _, d := range dirs {
		if n := m.Sys.Norm(d); n != "" {
			norm = append(norm, m.Sys.Forms(n)...)
		}
	}
	var out []Proc
	for _, p := range allProcs() {
		if p.Path == "" {
			continue
		}
		pp := m.Sys.Norm(p.Path)
		for _, d := range norm {
			if within(pp, d, m.Sys) {
				out = append(out, p)
				break
			}
		}
	}
	return out
}

func (m *WinMachine) Kill(pid int) bool {
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	return windows.TerminateProcess(h, 1) == nil
}

type jobBasic struct {
	TotalUserTime, TotalKernelTime, ThisPeriodUser, ThisPeriodKernel      int64
	TotalPageFaultCount, TotalProcesses, ActiveProcesses, TotalTerminated uint32
}

type ioCounters struct{ ReadOps, WriteOps, OtherOps, ReadBytes, WriteBytes, OtherBytes uint64 }

type jobBasicIO struct {
	Basic jobBasic
	IO    ioCounters
}

func jobActive(job windows.Handle) (int, int) {
	var info jobBasic
	if err := windows.QueryInformationJobObject(job, 1, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)), nil); err != nil {
		return -1, 0
	}
	return int(info.ActiveProcesses), int(info.TotalProcesses)
}

// jobWork grows while the job's processes do anything: CPU time plus write
// and other I/O operations (deleting files and keys counts as "other").
func jobWork(job windows.Handle) (int64, bool) {
	var info jobBasicIO
	if err := windows.QueryInformationJobObject(job, 8, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)), nil); err != nil {
		return 0, false
	}
	return info.Basic.TotalUserTime + info.Basic.TotalKernelTime + 20000*int64(info.IO.WriteOps+info.IO.OtherOps), true
}

func jobPIDs(job windows.Handle) []int {
	const n = 256
	var info struct {
		Assigned, InList uint32
		IDs              [n]uintptr
	}
	if err := windows.QueryInformationJobObject(job, 3, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)), nil); err != nil {
		return nil
	}
	out := make([]int, 0, info.InList)
	for i := 0; i < int(min(info.InList, n)); i++ {
		out = append(out, int(info.IDs[i]))
	}
	return out
}

var (
	ntdll           = windows.NewLazySystemDLL("ntdll.dll")
	ntResumeProcess = ntdll.NewProc("NtResumeProcess")
)

// RunTracked runs cmd through cmd.exe, suspended until it is in a job,
// and waits for the whole job.
func (m *WinMachine) RunTracked(ctx context.Context, cmdline string, timeout time.Duration, w *Watch) RunResult {
	t0 := time.Now()
	res := RunResult{Processes: 1}
	done := func() RunResult { res.Seconds = float64(time.Since(t0).Milliseconds()) / 1000; return res }
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		job = 0
	} else {
		defer windows.CloseHandle(job)
	}
	comspec := os.Getenv("ComSpec")
	if comspec == "" {
		comspec = filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe")
	}
	argv0, _ := windows.UTF16PtrFromString(comspec)
	line, _ := windows.UTF16PtrFromString(`"` + comspec + `" /d /s /c "` + cmdline + `"`)
	var si windows.StartupInfo
	si.Cb = uint32(unsafe.Sizeof(si))
	var pi windows.ProcessInformation
	if err := windows.CreateProcess(argv0, line, nil, nil, false, windows.CREATE_SUSPENDED, nil, nil, &si, &pi); err != nil {
		res.HasExit, res.ExitCode = true, -1
		return done()
	}
	defer windows.CloseHandle(pi.Process)
	defer windows.CloseHandle(pi.Thread)
	assigned := job != 0 && windows.AssignProcessToJobObject(job, pi.Process) == nil
	ntResumeProcess.Call(uintptr(pi.Process))
	if w != nil {
		defer func() {
			if w.Stalled() {
				w.Stall(0)
			}
		}()
	}
	exit := func() {
		var code uint32
		if windows.GetExitCodeProcess(pi.Process, &code) == nil && code != 259 { // STILL_ACTIVE
			res.HasExit, res.ExitCode = true, int(code)
		}
	}
	var work int64
	haveWork := false
	busyAt, lookAt := time.Now(), time.Time{}
	var lingerAt time.Time
	temp := os.TempDir()
	tick := time.NewTicker(400 * time.Millisecond)
	defer tick.Stop()
	for {
		if ctx.Err() != nil {
			res.Cancelled = true
			return done()
		}
		if time.Since(t0) > timeout {
			res.Timeout = true
			return done()
		}
		if w != nil && w.isAbandoned() {
			res.Abandoned = true
			exit()
			return done()
		}
		if assigned {
			active, total := jobActive(job)
			res.Processes = max(total, 1)
			if active == 0 {
				break
			}
			if w != nil {
				now := time.Now()
				if wk, ok := jobWork(job); ok && (!haveWork || wk-work > 2_000_000) {
					work, haveWork, busyAt = wk, true, now
					if w.Stalled() {
						w.Stall(0)
					}
				} else if !w.Stalled() && now.Sub(busyAt) >= w.StallAfter {
					w.Stall(int(now.Sub(busyAt).Seconds()))
				}
				if now.Sub(lookAt) >= w.LookEvery {
					lookAt = now
					pids := jobPIDs(job)
					w.SetPIDs(pids)
					var left []string
					if w.Gone != nil && w.Gone() {
						var procs []Proc
						for _, pid := range pids {
							img := procImage(uint32(pid))
							procs = append(procs, Proc{PID: pid, Name: filepath.Base(img), Path: img})
						}
						left = Lingering(procs, temp, m.Sys.Norm)
					}
					switch {
					case left == nil:
						lingerAt = time.Time{}
					case lingerAt.IsZero():
						lingerAt = now
					case now.Sub(lingerAt) >= w.LingerFor:
						exit()
						res.Lingering = left
						return done()
					}
				}
			}
		} else if ev, _ := windows.WaitForSingleObject(pi.Process, 0); ev == windows.WAIT_OBJECT_0 {
			break
		}
		select {
		case <-tick.C:
		case <-ctx.Done():
		}
	}
	exit()
	return done()
}

var (
	user32w                  = windows.NewLazySystemDLL("user32.dll")
	procEnumWindows          = user32w.NewProc("EnumWindows")
	procGetWindowTextLength  = user32w.NewProc("GetWindowTextLengthW")
	procGetWindow            = user32w.NewProc("GetWindow")
	procGetWindowLong        = user32w.NewProc("GetWindowLongW")
	procShowWindow           = user32w.NewProc("ShowWindow")
	procIsIconic             = user32w.NewProc("IsIconic")
	procSetForegroundWindow  = user32w.NewProc("SetForegroundWindow")
	procGetWindowThreadProcs = user32w.NewProc("GetWindowThreadProcessId")
)

// ShowWindows brings the titled, unowned windows of these processes to
// the front (an uninstaller's dialog), never their hidden helper windows.
func (m *WinMachine) ShowWindows(pids []int) int {
	want := map[uint32]bool{}
	for _, p := range pids {
		want[uint32(p)] = true
	}
	if len(want) == 0 {
		return 0
	}
	var found []uintptr
	cb := syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
		var pid uint32
		procGetWindowThreadProcs.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		if want[pid] {
			if n, _, _ := procGetWindowTextLength.Call(hwnd); n > 0 {
				if owner, _, _ := procGetWindow.Call(hwnd, 4); owner == 0 { // GW_OWNER
					gwlStyle := -16
					if style, _, _ := procGetWindowLong.Call(hwnd, uintptr(gwlStyle)); style&0x00C00000 != 0 { // WS_CAPTION
						found = append(found, hwnd)
					}
				}
			}
		}
		return 1
	})
	procEnumWindows.Call(cb, 0)
	for _, h := range found {
		show := uintptr(5) // SW_SHOW
		if ic, _, _ := procIsIconic.Call(h); ic != 0 {
			show = 9 // SW_RESTORE
		}
		procShowWindow.Call(h, show)
	}
	if len(found) > 0 {
		procSetForegroundWindow.Call(found[0])
	}
	return len(found)
}

// RemoveStoreApp removes a Store app by family (name and publisher), not
// by full name: the app may have been updated since the list was read.
func (m *WinMachine) RemoveStoreApp(ctx context.Context, p Program) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	var script string
	if p.PackageName != "" && p.Family != "" {
		script = "$p = @(Get-AppxPackage -Name " + winps.Quote(p.PackageName) + " | Where-Object { $_.PackageFamilyName -eq " +
			winps.Quote(p.Family) + " }); if (-not $p) { throw 'The app is no longer installed' }; $p | Remove-AppxPackage -ErrorAction Stop"
	} else if p.Package != "" {
		script = "Remove-AppxPackage -Package " + winps.Quote(p.Package) + " -ErrorAction Stop"
	} else {
		return errors.New("not a Store app")
	}
	_, err := winps.Run(ctx, script)
	m.Sys.Invalidate()
	return err
}

func (m *WinMachine) StoreRegistered(ctx context.Context, p Program) bool {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	out, err := winps.Run(ctx, "if (Get-AppxPackage -Name "+winps.Quote(p.PackageName)+") { 'yes' }")
	return err == nil && strings.Contains(string(out), "yes")
}

func (m *WinMachine) RestorePoint(ctx context.Context, desc string) core.RestorePointResult {
	return drivers.CreateRestorePoint(ctx, desc, "APPLICATION_UNINSTALL")
}
