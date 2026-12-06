package profiles

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/deepakraj1207/atlas/internal/winps"
)

const (
	powerSchemes = `SYSTEM\CurrentControlSet\Control\Power\User\PowerSchemes`
	gameBarKey   = `Software\Microsoft\GameBar`
	toastKey     = `Software\Microsoft\Windows\CurrentVersion\PushNotifications`
	runOnceKey   = `Software\Microsoft\Windows\CurrentVersion\RunOnce`
	runOnceValue = "ATLASProfileRestore"
	balancedPlan = "381b4222-f694-41f0-9685-ff5bb260df2e"
	wmClose      = 0x0010
	gwOwner      = 4
)

var (
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	powrprof = windows.NewLazySystemDLL("powrprof.dll")
	user32   = windows.NewLazySystemDLL("user32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")

	procPowerStatus     = kernel32.NewProc("GetSystemPowerStatus")
	procMemInfo         = kernel32.NewProc("K32GetProcessMemoryInfo")
	procSetOverlay      = powrprof.NewProc("PowerSetActiveOverlayScheme")
	procEffective       = powrprof.NewProc("PowerGetEffectiveOverlayScheme")
	procActiveScheme    = powrprof.NewProc("PowerGetActiveScheme")
	procEnumWindows     = user32.NewProc("EnumWindows")
	procIsVisible       = user32.NewProc("IsWindowVisible")
	procGetWindow       = user32.NewProc("GetWindow")
	procWindowPID       = user32.NewProc("GetWindowThreadProcessId")
	procPostMessage     = user32.NewProc("PostMessageW")
	procForeground      = user32.NewProc("GetForegroundWindow")
	procQueryNotifState = shell32.NewProc("SHQueryUserNotificationState")
)

type winPlatform struct {
	avOnce sync.Mutex
	avAt   time.Time
	av     map[string]bool
}

func newPlatform() platform { return &winPlatform{} }

func (*winPlatform) supported() bool { return true }

type powerStatus struct {
	ACLineStatus, BatteryFlag, BatteryLifePercent, SystemStatusFlag byte
	BatteryLifeTime, BatteryFullLifeTime                            uint32
}

func (*winPlatform) source() string {
	var s powerStatus
	if r, _, _ := procPowerStatus.Call(uintptr(unsafe.Pointer(&s))); r == 0 {
		return "ac"
	}
	if s.ACLineStatus == 0 {
		return "dc"
	}
	return "ac" // plugged in, a desktop, or unknown
}

func overlayReg(name string) string {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, powerSchemes, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return guidBalanced
	}
	defer k.Close()
	v, _, err := k.GetStringValue(name)
	if err != nil || v == "" {
		return guidBalanced
	}
	return strings.ToLower(strings.Trim(v, "{}"))
}

func (p *winPlatform) overlay() (ac, dc, now string, err error) {
	ac, dc = overlayReg("ActiveOverlayAcPowerScheme"), overlayReg("ActiveOverlayDcPowerScheme")
	if procEffective.Find() == nil {
		var g windows.GUID
		if r, _, _ := procEffective.Call(uintptr(unsafe.Pointer(&g))); r == 0 {
			now = guidString(g)
		}
	}
	if now == "" {
		if p.source() == "dc" {
			now = dc
		} else {
			now = ac
		}
	}
	return ac, dc, now, nil
}

func guidString(g windows.GUID) string {
	return strings.ToLower(strings.Trim(g.String(), "{}"))
}

func (p *winPlatform) setOverlay(guid, src string) error {
	g, err := windows.GUIDFromString("{" + guid + "}")
	if err != nil {
		return err
	}
	if src == "" || src == p.source() {
		if r, _, _ := procSetOverlay.Call(uintptr(unsafe.Pointer(&g))); r != 0 {
			return fmt.Errorf("Windows didn't accept the mode (code %d)", r)
		}
		return nil
	}
	if !p.elevated() {
		return errNeedAdmin
	}
	name := map[string]string{"ac": "ActiveOverlayAcPowerScheme", "dc": "ActiveOverlayDcPowerScheme"}[src]
	k, _, err := registry.CreateKey(registry.LOCAL_MACHINE, powerSchemes, registry.SET_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetStringValue(name, guid)
}

func (*winPlatform) planBalanced() (bool, error) {
	var p *windows.GUID
	if r, _, _ := procActiveScheme.Call(0, uintptr(unsafe.Pointer(&p))); r != 0 || p == nil {
		return false, errors.New("Windows can't say which power plan is on")
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(p)))
	return guidString(*p) == balancedPlan, nil
}

func (*winPlatform) gameMode() (int, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, gameBarKey, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return -1, nil
	}
	if err != nil {
		return 0, err
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("AutoGameModeEnabled")
	if err != nil {
		return -1, nil // not set: Windows' default, on
	}
	return int(v), nil
}

func (*winPlatform) setGameMode(v int) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, gameBarKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if v < 0 {
		if err := k.DeleteValue("AutoGameModeEnabled"); err != nil && !errors.Is(err, registry.ErrNotExist) {
			return err
		}
		return nil
	}
	return k.SetDWordValue("AutoGameModeEnabled", uint32(v))
}

func (*winPlatform) toast() (string, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, toastKey, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("ToastEnabled")
	if errors.Is(err, registry.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if v == 0 {
		return "0", nil
	}
	return "1", nil
}

func (*winPlatform) setToast(v string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, toastKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	switch v {
	case "":
		if err := k.DeleteValue("ToastEnabled"); err != nil && !errors.Is(err, registry.ErrNotExist) {
			return err
		}
		return nil
	case "0":
		return k.SetDWordValue("ToastEnabled", 0)
	}
	return k.SetDWordValue("ToastEnabled", 1)
}

// runOnce is the safety net for the notifications: at the next sign-in
// Windows runs "atlas -restore-profile" once, so they come back even if
// ATLAS never opens again. A normal restore removes it.
func (*winPlatform) runOnce(on bool) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runOnceKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if !on {
		if err := k.DeleteValue(runOnceValue); err != nil && !errors.Is(err, registry.ErrNotExist) {
			return err
		}
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return k.SetStringValue(runOnceValue, `"`+exe+`" -restore-profile`)
}

func tokenUser(h windows.Handle) (string, bool) {
	var tok windows.Token
	if windows.OpenProcessToken(h, windows.TOKEN_QUERY, &tok) != nil {
		return "", false
	}
	defer tok.Close()
	u, err := tok.GetTokenUser()
	if err != nil {
		return "", false
	}
	return u.User.Sid.String(), true
}

type memCounters struct {
	cb                         uint32
	PageFaultCount             uint32
	PeakWorkingSetSize         uintptr
	WorkingSetSize             uintptr
	QuotaPeakPagedPoolUsage    uintptr
	QuotaPagedPoolUsage        uintptr
	QuotaPeakNonPagedPoolUsage uintptr
	QuotaNonPagedPoolUsage     uintptr
	PagefileUsage              uintptr
	PeakPagefileUsage          uintptr
}

func (*winPlatform) procs() ([]proc, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snap)
	me, _ := tokenUser(windows.CurrentProcess())
	windir, _ := windows.GetSystemWindowsDirectory()
	windir = strings.ToLower(strings.TrimRight(windir, `\`)) + `\`
	self := uint32(os.Getpid())
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	var out []proc
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		p := proc{PID: e.ProcessID, Name: windows.UTF16ToString(e.ExeFile[:])}
		if p.PID == 0 || p.PID == self {
			continue
		}
		h, herr := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, p.PID)
		if herr == nil {
			buf := make([]uint16, windows.MAX_LONG_PATH)
			n := uint32(len(buf))
			if windows.QueryFullProcessImageName(h, 0, &buf[0], &n) == nil {
				p.Path = windows.UTF16ToString(buf[:n])
			}
			var mc memCounters
			mc.cb = uint32(unsafe.Sizeof(mc))
			if r, _, _ := procMemInfo.Call(uintptr(h), uintptr(unsafe.Pointer(&mc)), uintptr(mc.cb)); r != 0 {
				p.Mem = uint64(mc.WorkingSetSize)
			}
			// Only your own programs: never another account's or
			// Windows' own (from an elevated ATLAS it could end anything).
			if sid, ok := tokenUser(h); ok && me != "" && sid == me && p.Path != "" &&
				!strings.HasPrefix(strings.ToLower(p.Path), windir) {
				p.Own = true
			}
			windows.CloseHandle(h)
		}
		out = append(out, p)
	}
	return out, nil
}

// Windows allows only so many callbacks per process, so EnumWindows'
// is made once and fills enumOut under enumMu.
var (
	enumMu  sync.Mutex
	enumOut map[uint32][]uintptr
	enumCB  = syscall.NewCallback(func(h uintptr, _ uintptr) uintptr {
		if v, _, _ := procIsVisible.Call(h); v != 0 {
			if o, _, _ := procGetWindow.Call(h, gwOwner); o == 0 {
				var pid uint32
				procWindowPID.Call(h, uintptr(unsafe.Pointer(&pid)))
				enumOut[pid] = append(enumOut[pid], h)
			}
		}
		return 1
	})
)

// windows are the visible top-level windows (not owned by another one) of
// each process.
func (*winPlatform) windows() map[uint32][]uintptr {
	enumMu.Lock()
	defer enumMu.Unlock()
	enumOut = map[uint32][]uintptr{}
	procEnumWindows.Call(enumCB, 0)
	out := enumOut
	enumOut = nil
	return out
}

func (*winPlatform) postClose(h uintptr) { procPostMessage.Call(h, wmClose, 0, 0) }

// foregroundFull is the process in full screen in the foreground now (it
// could be the game), or 0.
func (*winPlatform) foregroundFull() uint32 {
	if procQueryNotifState.Find() != nil {
		return 0
	}
	var st int32
	if r, _, _ := procQueryNotifState.Call(uintptr(unsafe.Pointer(&st))); r != 0 || (st != 2 && st != 3 && st != 4) {
		return 0
	}
	h, _, _ := procForeground.Call()
	if h == 0 {
		return 0
	}
	var pid uint32
	procWindowPID.Call(h, uintptr(unsafe.Pointer(&pid)))
	return pid
}

func (*winPlatform) alive(pid uint32) bool {
	h, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	ev, _ := windows.WaitForSingleObject(h, 0)
	return ev == uint32(windows.WAIT_TIMEOUT)
}

func (*winPlatform) terminate(pid uint32) error {
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, pid)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	return windows.TerminateProcess(h, 1)
}

// antivirus are the programs Windows Security Center reports, cached for
// 10 minutes; nothing when it can't say (the fixed list still applies).
func (p *winPlatform) antivirus() map[string]bool {
	p.avOnce.Lock()
	defer p.avOnce.Unlock()
	if p.av != nil && time.Since(p.avAt) < 10*time.Minute {
		return p.av
	}
	names := map[string]bool{}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	var rows []struct {
		Product   string `json:"pathToSignedProductExe"`
		Reporting string `json:"pathToSignedReportingExe"`
	}
	const ps = `@(Get-CimInstance -Namespace root/SecurityCenter2 -ClassName AntiVirusProduct -ErrorAction Stop | Select-Object pathToSignedProductExe,pathToSignedReportingExe) | ConvertTo-Json -Compress`
	if err := winps.JSON(ctx, ps, &rows); err == nil {
		for _, r := range rows {
			for _, x := range []string{r.Product, r.Reporting} {
				if x != "" { // only the file name matters: the folder may hold %ProgramFiles%
					names[base(x)] = true
				}
			}
		}
	}
	p.av, p.avAt = names, time.Now()
	return names
}

func (*winPlatform) start(path string) error {
	verb, _ := windows.UTF16PtrFromString("open")
	file, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, verb, file, nil, nil, windows.SW_SHOWNORMAL)
}

func (*winPlatform) isFile(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Mode().IsRegular()
}

func (*winPlatform) elevated() bool { return windows.GetCurrentProcessToken().IsElevated() }
