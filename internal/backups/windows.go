//go:build windows

package backups

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf16"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/drivers"
	"github.com/deepakraj1207/atlas/internal/winps"
)

const (
	sppKey    = `SOFTWARE\Microsoft\Windows NT\CurrentVersion\SPP\Clients`
	sppSR     = "{09F7EDC5-294E-4180-AF6A-FB0E6A0E9513}" // the System Restore client: one entry per protected volume
	policyKey = `SOFTWARE\Policies\Microsoft\Windows NT\SystemRestore`
)

type winPlatform struct{}

func newPlatform() platform { return winPlatform{} }

func (winPlatform) supported() bool { return true }
func (winPlatform) admin() bool     { return windows.GetCurrentProcessToken().IsElevated() }

func (winPlatform) systemDrive() string {
	d := strings.ToUpper(os.Getenv("SystemDrive"))
	if len(d) < 2 {
		return "C:"
	}
	return d[:2]
}

// services reads the services' start type from the registry (readable
// without administrator rights).
func (winPlatform) services() map[string]string {
	names := map[uint64]string{0: "boot", 1: "system", 2: "auto", 3: "manual", 4: "disabled"}
	out := map[string]string{}
	for _, n := range services {
		k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Services\`+n, registry.QUERY_VALUE|registry.WOW64_64KEY)
		if err != nil {
			continue
		}
		if v, _, err := k.GetIntegerValue("Start"); err == nil {
			out[n] = names[v]
		}
		k.Close()
	}
	return out
}

func (winPlatform) policy() bool {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, policyKey, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return false
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("DisableSR")
	return err == nil && v == 1
}

// protected reads the volumes with System Protection on; nil when Windows
// denies the read (normal mode).
func (winPlatform) protected() map[string]string {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, sppKey, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if errors.Is(err, registry.ErrNotExist) {
		return map[string]string{}
	}
	if err != nil {
		return nil
	}
	defer k.Close()
	v, _, err := k.GetStringsValue(sppSR)
	if errors.Is(err, registry.ErrNotExist) {
		return map[string]string{}
	}
	if err != nil {
		if s, _, err2 := k.GetStringValue(sppSR); err2 == nil {
			return parseSPPClients([]string{s})
		}
		return nil
	}
	return parseSPPClients(v)
}

func (winPlatform) volumeGUID(drive string) string {
	if len(drive) < 2 {
		return ""
	}
	root, _ := windows.UTF16PtrFromString(drive[:2] + `\`)
	buf := make([]uint16, 64)
	if err := windows.GetVolumeNameForVolumeMountPoint(root, &buf[0], uint32(len(buf))); err != nil {
		return ""
	}
	if m := volRE.FindStringSubmatch(windows.UTF16ToString(buf)); m != nil {
		return strings.ToLower(m[1])
	}
	return ""
}

func (w winPlatform) fixedDrives() []string {
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return []string{w.systemDrive()}
	}
	var out []string
	for i := 0; i < 26; i++ {
		if mask&(1<<i) == 0 {
			continue
		}
		d := string(rune('A'+i)) + ":"
		p, _ := windows.UTF16PtrFromString(d + `\`)
		if windows.GetDriveType(p) == windows.DRIVE_FIXED {
			out = append(out, d)
		}
	}
	return out
}

func (winPlatform) total(drive string) int64 {
	p, _ := windows.UTF16PtrFromString(drive + `\`)
	var free, total, totalFree uint64
	if err := windows.GetDiskFreeSpaceEx(p, &free, &total, &totalFree); err != nil {
		return 0
	}
	return int64(total)
}

const queryScript = `$o = [ordered]@{ points=$null; perr=$null; storage=$null; serr=$null; shadows=$null }
try { $o.points = @(Get-ComputerRestorePoint -ErrorAction Stop | ForEach-Object { [pscustomobject]@{ seq=[int]$_.SequenceNumber; desc=[string]$_.Description; type=[int]$_.RestorePointType; t=[string]$_.CreationTime } }) } catch { $o.perr = $_.Exception.Message }
try { $o.storage = @(Get-CimInstance Win32_ShadowStorage -ErrorAction Stop | ForEach-Object { [pscustomobject]@{ vol=[string]$_.Volume.DeviceID; used=[uint64]$_.UsedSpace; alloc=[uint64]$_.AllocatedSpace; max=[uint64]$_.MaxSpace } }) } catch { $o.serr = $_.Exception.Message }
try { $o.shadows = @(Get-CimInstance Win32_ShadowCopy -ErrorAction Stop | ForEach-Object { [pscustomobject]@{ id=[string]$_.ID; vol=[string]$_.VolumeName; t=$_.InstallDate.ToUniversalTime().ToString('o') } }) } catch { }
[pscustomobject]$o | ConvertTo-Json -Depth 5 -Compress`

// query reads the restore points, shadow storage and shadow copies
// (administrator only).
func (winPlatform) query(ctx context.Context) ([]core.RestorePoint, string, []storage, []rawShadow) {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	var q struct {
		Points  []rawPoint   `json:"points"`
		Perr    *string      `json:"perr"`
		Storage []cimStorage `json:"storage"`
		Serr    *string      `json:"serr"`
		Shadows []rawShadow  `json:"shadows"`
	}
	if err := winps.JSON(ctx, queryScript, &q); err != nil {
		return nil, "PowerShell did not answer.", nil, nil
	}
	var stor []storage
	if q.Serr == nil {
		stor = storageFromCIM(q.Storage)
	} else if code, txt := vssadmin(ctx, "list", "shadowstorage"); code == 0 { // WMI failed: the console tool says the same as text
		stor = parseShadowStorage(txt)
	}
	if q.Perr != nil {
		return nil, *q.Perr, stor, q.Shadows
	}
	return parsePoints(q.Points), "", stor, q.Shadows
}

func (winPlatform) create(ctx context.Context, desc string) core.RestorePointResult {
	return drivers.CreateRestorePoint(ctx, desc, "MODIFY_SETTINGS")
}

func (winPlatform) enable(ctx context.Context, drive string) string {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	var r struct{ Err *string }
	err := winps.JSON(ctx, `$e=$null; try { Enable-ComputerRestore -Drive `+winps.Quote(drive+`\`)+` -ErrorAction Stop } catch { $e=$_.Exception.Message }
[pscustomobject]@{ err=$e } | ConvertTo-Json -Compress`, &r)
	if err != nil {
		return err.Error()
	}
	if r.Err != nil {
		return *r.Err
	}
	return ""
}

func (winPlatform) resize(ctx context.Context, drive string, pct int) (bool, string) {
	code, txt := vssadmin(ctx, "resize", "shadowstorage", "/for="+drive, "/on="+drive, fmt.Sprintf("/maxsize=%d%%", pct))
	return code == 0, txt
}

func (winPlatform) removeShadow(ctx context.Context, id string) (bool, string) {
	code, txt := vssadmin(ctx, "delete", "shadows", "/shadow={"+id+"}", "/quiet")
	return code == 0, txt
}

var procSRRemove = windows.NewLazySystemDLL("srclient.dll").NewProc("SRRemoveRestorePoint")

func (winPlatform) srRemove(seq int) error {
	if err := procSRRemove.Find(); err != nil {
		return err
	}
	r, _, _ := procSRRemove.Call(uintptr(uint32(seq)))
	if r != 0 {
		return fmt.Errorf("Windows returned error %d.", r)
	}
	return nil
}

func (winPlatform) open(path string) error {
	if info, err := os.Stat(path); err == nil && !info.IsDir() {
		cmd := exec.Command(filepath.Join(os.Getenv("windir"), "explorer.exe"), "/select,"+path)
		if err := cmd.Start(); err != nil {
			return err
		}
		go func() { _ = cmd.Wait() }() // Explorer exits 1 even when it worked
		return nil
	}
	return winps.Open(path)
}

// vssadmin runs the console tool and decodes its answer.
func vssadmin(ctx context.Context, args ...string) (int, string) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(os.Getenv("windir"), "System32", "vssadmin.exe"), args...)
	cmd.SysProcAttr = &windows.SysProcAttr{HideWindow: true}
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	txt := oemString(out.Bytes())
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit):
		return exit.ExitCode(), txt
	case err != nil:
		return -1, err.Error()
	}
	return 0, txt
}

// oemString decodes text in the console's (OEM) code page.
func oemString(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	const cpOEM = 1
	n, err := windows.MultiByteToWideChar(cpOEM, 0, &b[0], int32(len(b)), nil, 0)
	if err != nil || n == 0 {
		return string(b)
	}
	u := make([]uint16, n)
	if _, err := windows.MultiByteToWideChar(cpOEM, 0, &b[0], int32(len(b)), &u[0], n); err != nil {
		return string(b)
	}
	return strings.ReplaceAll(string(utf16.Decode(u)), "\r", "")
}
