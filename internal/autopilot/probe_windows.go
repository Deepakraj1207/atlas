//go:build windows

package autopilot

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/deepakraj1207/atlas/internal/winps"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	powrprof = windows.NewLazySystemDLL("powrprof.dll")

	procGetLastInputInfo     = user32.NewProc("GetLastInputInfo")
	procGetTickCount         = kernel32.NewProc("GetTickCount")
	procGetSystemPowerStatus = kernel32.NewProc("GetSystemPowerStatus")
	procSHQueryUserNotif     = shell32.NewProc("SHQueryUserNotificationState")
	procSetSuspendState      = powrprof.NewProc("SetSuspendState")
)

type winProbe struct{}

func newProbe() probe { return winProbe{} }

func hide(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
}

func (winProbe) idle() (time.Duration, bool) {
	var li struct{ size, time uint32 }
	li.size = 8
	if r, _, _ := procGetLastInputInfo.Call(uintptr(unsafe.Pointer(&li))); r == 0 {
		return 0, false
	}
	now, _, _ := procGetTickCount.Call()
	return time.Duration(uint32(now)-li.time) * time.Millisecond, true
}

// locked: the lock screen is LogonUI.exe.
func (p winProbe) locked(context.Context) (bool, bool) {
	ps := p.procs()
	if len(ps) == 0 {
		return false, false
	}
	return ps["logonui"], true
}

func (winProbe) fullscreen() int {
	var st int32
	if procSHQueryUserNotif.Find() != nil {
		return -1
	}
	if r, _, _ := procSHQueryUserNotif.Call(uintptr(unsafe.Pointer(&st))); r != 0 {
		return -1
	}
	switch st {
	case 2, 3, 4: // busy (an app in full screen), Direct3D full screen, presentation
		return int(st)
	}
	return 0
}

func (winProbe) wifi(ctx context.Context) (string, bool) {
	out, err := runOut(ctx, "netsh", "wlan", "show", "interfaces")
	if err != nil {
		return "", false
	}
	return parseNetsh(out), true
}

// parseNetsh finds "SSID : name" (not "BSSID") in netsh's output, connected
// interfaces only.
func parseNetsh(out string) string {
	for _, l := range strings.Split(out, "\n") {
		k, v, ok := strings.Cut(l, ":")
		if ok && strings.TrimSpace(k) == "SSID" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

const meteredScript = `[void][Windows.Networking.Connectivity.NetworkInformation,Windows.Networking.Connectivity,ContentType=WindowsRuntime];` +
	`$p=[Windows.Networking.Connectivity.NetworkInformation]::GetInternetConnectionProfile();` +
	`if($p){[int]$p.GetConnectionCost().NetworkCostType}else{-1}`

func (winProbe) metered(ctx context.Context) (bool, bool) {
	out, err := winps.Run(ctx, meteredScript)
	if err != nil {
		return false, false
	}
	switch strings.TrimSpace(string(out)) {
	case "1": // unrestricted
		return false, true
	case "2", "3": // fixed, variable
		return true, true
	}
	return false, false
}

// inCall: an app is using the microphone or the camera right now, as the
// privacy settings record it (a use with a start and no end yet).
func (winProbe) inCall(context.Context) (bool, bool) {
	base := `Software\Microsoft\Windows\CurrentVersion\CapabilityAccessManager\ConsentStore\`
	known := false
	for _, dev := range []string{"microphone", "webcam"} {
		for _, sub := range []string{base + dev, base + dev + `\NonPackaged`} {
			k, err := registry.OpenKey(registry.CURRENT_USER, sub, registry.ENUMERATE_SUB_KEYS)
			if err != nil {
				continue
			}
			known = true
			names, _ := k.ReadSubKeyNames(-1)
			k.Close()
			for _, n := range names {
				a, err := registry.OpenKey(registry.CURRENT_USER, sub+`\`+n, registry.QUERY_VALUE)
				if err != nil {
					continue
				}
				start, _, e1 := a.GetIntegerValue("LastUsedTimeStart")
				stop, _, e2 := a.GetIntegerValue("LastUsedTimeStop")
				a.Close()
				if e1 == nil && e2 == nil && start > 0 && stop == 0 {
					return true, true
				}
			}
		}
	}
	return false, known
}

// loginTime: when this session's oldest explorer.exe started.
func (winProbe) loginTime() (time.Time, bool) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return time.Time{}, false
	}
	defer windows.CloseHandle(snap)
	var mine uint32
	_ = windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &mine)
	var best time.Time
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		if !strings.EqualFold(windows.UTF16ToString(e.ExeFile[:]), "explorer.exe") {
			continue
		}
		var sid uint32
		if windows.ProcessIdToSessionId(e.ProcessID, &sid) != nil || sid != mine {
			continue
		}
		h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, e.ProcessID)
		if err != nil {
			continue
		}
		var c, x, k, u windows.Filetime
		if windows.GetProcessTimes(h, &c, &x, &k, &u) == nil {
			t := time.Unix(0, c.Nanoseconds())
			if best.IsZero() || t.Before(best) {
				best = t
			}
		}
		windows.CloseHandle(h)
	}
	return best, !best.IsZero()
}

func (winProbe) batterySaver() bool {
	var s struct {
		ac, flag, pct, status byte
		life, full            uint32
	}
	if procGetSystemPowerStatus.Find() != nil {
		return false
	}
	if r, _, _ := procGetSystemPowerStatus.Call(uintptr(unsafe.Pointer(&s))); r == 0 {
		return false
	}
	return s.status == 1
}

func (winProbe) procs() map[string]bool {
	out := map[string]bool{}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return out
	}
	defer windows.CloseHandle(snap)
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		n := strings.ToLower(windows.UTF16ToString(e.ExeFile[:]))
		out[strings.TrimSuffix(n, ".exe")] = true
	}
	return out
}

// notify shows a Windows notification through PowerShell's own app id.
// The title and text go in environment variables, never in the script.
const toastScript = `[void][Windows.UI.Notifications.ToastNotificationManager,Windows.UI.Notifications,ContentType=WindowsRuntime];` +
	`$x=[Windows.UI.Notifications.ToastNotificationManager]::GetTemplateContent([Windows.UI.Notifications.ToastTemplateType]::ToastText02);` +
	`$t=$x.GetElementsByTagName('text');[void]$t.Item(0).AppendChild($x.CreateTextNode($env:ATLAS_TITLE));` +
	`[void]$t.Item(1).AppendChild($x.CreateTextNode($env:ATLAS_BODY));` +
	`if($env:ATLAS_QUIET -eq '1'){$a=$x.CreateElement('audio');$a.SetAttribute('silent','true');[void]$x.DocumentElement.AppendChild($a)};` +
	`[Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier('{1AC14E77-02E7-4E5D-B744-2EB1AE5198B7}\WindowsPowerShell\v1.0\powershell.exe').Show([Windows.UI.Notifications.ToastNotification]::new($x))`

func (winProbe) notify(ctx context.Context, title, body string, sound bool) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", toastScript)
	quiet := "1"
	if sound {
		quiet = "0"
	}
	cmd.Env = append(os.Environ(), "ATLAS_TITLE="+title, "ATLAS_BODY="+body, "ATLAS_QUIET="+quiet)
	hide(cmd)
	if out, err := cmd.CombinedOutput(); err != nil {
		return errors.New(strings.TrimSpace(string(out) + " " + err.Error()))
	}
	return nil
}

const toastKey = `Software\Microsoft\Windows\CurrentVersion\PushNotifications`

func (winProbe) notifications() (string, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, toastKey, registry.QUERY_VALUE)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return "", nil
		}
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

func (winProbe) setNotifications(v string) error {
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

func (winProbe) sleep() error {
	if r, _, err := procSetSuspendState.Call(0, 0, 0); r == 0 {
		return err
	}
	return nil
}

func (winProbe) powerOff(ctx context.Context, restart bool, secs int, msg string) error {
	flag := "/s"
	if restart {
		flag = "/r"
	}
	cmd := exec.CommandContext(ctx, "shutdown.exe", flag, "/t", itoa(max(secs, 0)), "/c", msg)
	hide(cmd)
	if out, err := cmd.CombinedOutput(); err != nil {
		return errors.New(strings.TrimSpace(string(out)))
	}
	return nil
}

func (winProbe) open(path string) error { return winps.Open(path) }

func (winProbe) shell(ctx context.Context, c string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "cmd.exe")
	// cmd.exe parses its own command line: pass it as typed.
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW, CmdLine: `cmd.exe /d /c "` + c + `"`}
	return cmd
}

func (winProbe) downloads() string {
	p, err := windows.KnownFolderPath(windows.FOLDERID_Downloads, 0)
	if err != nil {
		home, _ := os.UserHomeDir()
		return home + `\Downloads`
	}
	return p
}

const startupTask = `ATLAS\routines`

func (winProbe) startup() (bool, error) {
	cmd := exec.Command("schtasks.exe", "/Query", "/TN", startupTask)
	hide(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil {
		low := strings.ToLower(string(out))
		if strings.Contains(low, "cannot find") || strings.Contains(low, "does not exist") || strings.Contains(low, "no se") {
			return false, nil
		}
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func (winProbe) setStartup(ctx context.Context, on bool, exe string) error {
	if !on {
		cmd := exec.CommandContext(ctx, "schtasks.exe", "/Delete", "/F", "/TN", startupTask)
		hide(cmd)
		out, err := cmd.CombinedOutput()
		if err != nil && !strings.Contains(strings.ToLower(string(out)), "cannot find") {
			return errors.New(strings.TrimPrefix(strings.TrimSpace(string(out)), "ERROR: "))
		}
		return nil
	}
	f, err := os.CreateTemp("", "atlas-routines-*.xml")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(utf16File(logonTaskXML(exe)))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "schtasks.exe", "/Create", "/F", "/TN", startupTask, "/XML", f.Name())
	hide(cmd)
	if out, err := cmd.CombinedOutput(); err != nil {
		return errors.New(strings.TrimPrefix(strings.TrimSpace(string(out)), "ERROR: "))
	}
	return nil
}

func (winProbe) unavailable() map[string]string {
	return map[string]string{
		"t:shutdown": "Windows only tells the app in front that it’s shutting down, so ATLAS can’t run things on shutdown.",
	}
}

// startBackground starts the background process now, without a window.
func startBackground(exe string) error {
	cmd := exec.Command(exe, "-autopilot")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW | windows.CREATE_NEW_PROCESS_GROUP}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

func pidAlive(pid int) bool {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	var code uint32
	return windows.GetExitCodeProcess(h, &code) == nil && code == 259 // STILL_ACTIVE
}
