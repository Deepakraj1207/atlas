//go:build windows

package drivers

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/deepakraj1207/atlas/internal/core"
	atlasplatform "github.com/deepakraj1207/atlas/internal/platform"
	"github.com/deepakraj1207/atlas/internal/winps"
)

type winPlatform struct{}

func newPlatform() platform { return winPlatform{} }

func (winPlatform) caps() core.DriverCaps {
	return core.DriverCaps{Install: true, Problems: true, Backup: true, Versions: true, Store: true, Toggle: true, Source: "Windows Update"}
}

func (winPlatform) admin() bool { return atlasplatform.IsElevated() }

func (winPlatform) documents() string {
	if p, err := windows.KnownFolderPath(windows.FOLDERID_Documents, 0); err == nil && p != "" {
		return p
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Documents")
}

func winDir() string {
	if d := os.Getenv("WINDIR"); d != "" {
		return d
	}
	return `C:\Windows`
}

// ---- inventory: the PnP manager through SetupAPI ---------------------------------

var (
	setupapi    = windows.NewLazySystemDLL("setupapi.dll")
	procGetProp = setupapi.NewProc("SetupDiGetDevicePropertyW")
	newdev      = windows.NewLazySystemDLL("newdev.dll")
	procUpdate  = newdev.NewProc("UpdateDriverForPlugAndPlayDevicesW")
)

func devKey(guid string, pid uint32) windows.DEVPROPKEY {
	g, _ := windows.GUIDFromString(guid)
	return windows.DEVPROPKEY{FmtID: windows.DEVPROPGUID(g), PID: windows.DEVPROPID(pid)}
}

const (
	devGUID = "{a45c254e-df1c-4efd-8020-67d146a850e0}" // DEVPKEY_Device_*
	drvGUID = "{a8b865dd-2e3d-4094-ad97-e593a70c75d6}" // DEVPKEY_Device_Driver*
)

var (
	keyDesc     = devKey(devGUID, 2)
	keyHWIDs    = devKey(devGUID, 3)
	keyService  = devKey(devGUID, 6)
	keyClass    = devKey(devGUID, 9)
	keyMfg      = devKey(devGUID, 13)
	keyFriendly = devKey(devGUID, 14)
	keyDate     = devKey(drvGUID, 2)
	keyVersion  = devKey(drvGUID, 3)
	keyInf      = devKey(drvGUID, 5)
	keyProvider = devKey(drvGUID, 9)
)

// prop reads a string, the first of a string list, or a FILETIME date as
// YYYY-MM-DD (driver dates are midnight UTC of the INF's date).
func prop(set windows.DevInfo, data *windows.DevInfoData, key windows.DEVPROPKEY) string {
	buf := make([]byte, 2048)
	for range 2 {
		var typ uint32
		var need uint32
		r, _, err := procGetProp.Call(uintptr(set), uintptr(unsafe.Pointer(data)), uintptr(unsafe.Pointer(&key)),
			uintptr(unsafe.Pointer(&typ)), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), uintptr(unsafe.Pointer(&need)), 0)
		if r == 0 {
			if errors.Is(err, windows.ERROR_INSUFFICIENT_BUFFER) && int(need) > len(buf) {
				buf = make([]byte, need)
				continue
			}
			return ""
		}
		raw := buf[:need]
		switch typ {
		case 0x12: // DEVPROP_TYPE_STRING
			return utf16Bytes(raw)
		case 0x2012: // DEVPROP_TYPE_STRING_LIST: the first one (the most specific hardware id)
			s := utf16Bytes(raw)
			return s
		case 0x10: // DEVPROP_TYPE_FILETIME
			if len(raw) < 8 {
				return ""
			}
			ft := binary.LittleEndian.Uint64(raw[:8])
			if ft == 0 {
				return ""
			}
			// Filetime.Nanoseconds counts from 1970; a time.Duration from 1601
			// overflows (it holds 292 years).
			f := windows.Filetime{LowDateTime: uint32(ft), HighDateTime: uint32(ft >> 32)}
			return time.Unix(0, f.Nanoseconds()).UTC().Format("2006-01-02")
		}
		return ""
	}
	return ""
}

// utf16Bytes decodes UTF-16 up to the first NUL.
func utf16Bytes(b []byte) string {
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = binary.LittleEndian.Uint16(b[2*i:])
	}
	for i, c := range u {
		if c == 0 {
			u = u[:i]
			break
		}
	}
	return string(utf16.Decode(u))
}

// infText turns "@oem12.inf,%desc%;NVIDIA High Definition Audio" into the
// INF's own text (what Win32_PnPSignedDriver reports).
func infText(v string) string {
	if strings.HasPrefix(v, "@") {
		if _, after, ok := strings.Cut(v, ";"); ok {
			return after
		}
		return ""
	}
	return v
}

// enumText is a device's DeviceDesc and Mfg from the Enum key (readable
// without administrator rights).
func enumText(iid string) (string, string) {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Enum\`+iid, registry.QUERY_VALUE)
	if err != nil {
		return "", ""
	}
	defer k.Close()
	desc, _, _ := k.GetStringValue("DeviceDesc")
	mfg, _, _ := k.GetStringValue("Mfg")
	return infText(desc), infText(mfg)
}

func (winPlatform) inventory(ctx context.Context) ([]core.Driver, []core.DeviceProblem, []string, error) {
	ds, probs, err := setupInventory()
	if err == nil && len(ds) > 0 {
		return ds, probs, nil, nil
	}
	return psInventory(ctx)
}

func setupInventory() ([]core.Driver, []core.DeviceProblem, error) {
	set, err := windows.SetupDiGetClassDevsEx(nil, "", 0, windows.DIGCF_PRESENT|windows.DIGCF_ALLCLASSES, 0, "")
	if err != nil {
		return nil, nil, err
	}
	defer set.Close()
	var ds []core.Driver
	var probs []core.DeviceProblem
	for i := 0; ; i++ {
		data, err := set.EnumDeviceInfo(i)
		if err != nil {
			break
		}
		iid, err := set.DeviceInstanceID(data)
		if err != nil {
			continue
		}
		var status, problem uint32
		code := 0
		if windows.CM_Get_DevNode_Status(&status, &problem, data.DevInst, 0) == nil && status&windows.DN_HAS_PROBLEM != 0 {
			code = int(problem)
		}
		if code != 0 && code != 45 {
			name := prop(set, data, keyFriendly)
			if name == "" {
				name = prop(set, data, keyDesc)
			}
			probs = append(probs, core.DeviceProblem{Device: name, Class: prop(set, data, keyClass), ID: iid, Code: code})
		}
		ver := prop(set, data, keyVersion)
		if ver == "" {
			continue
		}
		name, mfg := enumText(iid)
		if name == "" {
			name = prop(set, data, keyDesc)
		}
		if name == "" {
			continue
		}
		if mfg == "" {
			mfg = prop(set, data, keyMfg)
		}
		ds = append(ds, core.Driver{Name: name, Class: strings.ToUpper(prop(set, data, keyClass)), Provider: prop(set, data, keyProvider),
			Version: ver, Date: prop(set, data, keyDate), Inf: prop(set, data, keyInf), Service: prop(set, data, keyService),
			HW: prop(set, data, keyHWIDs), Instance: iid, Maker: mfg, Code: code})
	}
	return ds, probs, nil
}

const inventoryScript = `$st=@{}; Get-CimInstance Win32_PnPEntity -Property DeviceID,ConfigManagerErrorCode,Name,PNPClass | ForEach-Object { $st[$_.DeviceID] = $_ }
$d=@(Get-CimInstance Win32_PnPSignedDriver -Property DeviceName,DeviceClass,DriverProviderName,DriverVersion,DriverDate,InfName,HardWareID,DeviceID,Manufacturer | Where-Object { $_.DeviceName -and $_.DriverVersion } | ForEach-Object {
  [pscustomobject]@{ n=$_.DeviceName; c="$($_.DeviceClass)"; p=$_.DriverProviderName; v=$_.DriverVersion
    d= if ($_.DriverDate) { $_.DriverDate.ToString('yyyy-MM-dd') } else { '' }
    inf=$_.InfName; hw=$_.HardWareID; id=$_.DeviceID; m=$_.Manufacturer; e=[int]$st[$_.DeviceID].ConfigManagerErrorCode } })
$p=@($st.Values | Where-Object { $_.ConfigManagerErrorCode -and $_.ConfigManagerErrorCode -ne 45 } | ForEach-Object { [pscustomobject]@{ n=[string]$_.Name; c=[string]$_.PNPClass; id=$_.DeviceID; e=[int]$_.ConfigManagerErrorCode } })
ConvertTo-Json -Compress -Depth 3 -InputObject @{d=$d;p=$p}`

func psInventory(ctx context.Context) ([]core.Driver, []core.DeviceProblem, []string, error) {
	var out struct {
		D []struct {
			N, C, P, V, D, Inf, HW, ID, M string
			E                             int
		}
		P []struct {
			N, C, ID string
			E        int
		}
	}
	if err := winps.JSON(ctx, inventoryScript, &out); err != nil {
		return nil, nil, nil, fmt.Errorf("couldn't read the drivers: %w", err)
	}
	var ds []core.Driver
	for _, r := range out.D {
		ds = append(ds, core.Driver{Name: r.N, Class: strings.ToUpper(r.C), Provider: r.P, Version: r.V, Date: r.D, Inf: r.Inf, HW: r.HW, Instance: r.ID, Maker: r.M, Code: r.E})
	}
	var probs []core.DeviceProblem
	for _, r := range out.P {
		probs = append(probs, core.DeviceProblem{Device: r.N, Class: r.C, ID: r.ID, Code: r.E})
	}
	return ds, probs, nil, nil
}

// ---- Windows Update -----------------------------------------------------------------

const searchScript = `$pp = [powershell]::Create().AddScript({
  @(Get-PnpDevice -ErrorAction SilentlyContinue | Where-Object { $_.HardwareID -or $_.CompatibleID } | ForEach-Object {
    [pscustomobject]@{ p=[bool]$_.Present; n=[string]$_.FriendlyName; c=[string]$_.Class; hw=@($_.HardwareID); cid=@($_.CompatibleID) } }) })
$ph = $pp.BeginInvoke()
$s = New-Object -ComObject Microsoft.Update.Session
$s.ClientApplicationID = 'ATLAS'
$r = $s.CreateUpdateSearcher().Search("IsInstalled=0 and Type='Driver' and IsHidden=0")
$out = foreach ($u in $r.Updates) {
  $dv = $null; try { $dv = [datetime]$u.DriverVerDate } catch {}
  [pscustomobject]@{ id=[string]$u.Identity.UpdateID; title=[string]$u.Title; cls=[string]$u.DriverClass
    maker=[string]$u.DriverManufacturer; provider=[string]$u.DriverProvider; model=[string]$u.DriverModel; hw=[string]$u.DriverHardwareID
    date= if ($dv -and $dv.Year -ge 1995) { $dv.ToString('yyyy-MM-dd') } else { '' }
    mb=[math]::Round($u.MaxDownloadSize / 1MB, 1); reboot=[bool]($u.InstallationBehavior.RebootBehavior -ne 0)
    browse=[bool]$u.BrowseOnly }
}
$dev = $null; try { $dev = @($pp.EndInvoke($ph)) } catch {}; $pp.Dispose()
ConvertTo-Json -InputObject ([pscustomobject]@{ u=@($out); d=$dev }) -Depth 4 -Compress`

func (winPlatform) search(ctx context.Context) ([]rawOffer, []pnpDevice, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	var out struct {
		U []rawOffer   `json:"u"`
		D *[]pnpDevice `json:"d"`
	}
	raw, err := winps.Run(ctx, searchScript)
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return nil, nil, false, errors.New("Windows Update did not respond in time")
		}
		if ctx.Err() != nil {
			return nil, nil, false, ctx.Err()
		}
		return nil, nil, false, fmt.Errorf("Windows Update did not respond: %w", err)
	}
	if err := json.Unmarshal(bytes.TrimSpace(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))), &out); err != nil {
		return nil, nil, false, fmt.Errorf("Windows Update returned an error: %w", err)
	}
	if out.D == nil {
		return out.U, nil, false, nil
	}
	return out.U, *out.D, true, nil
}

const installScript = `$ids = __IDS__ | ConvertFrom-Json
function Say($o) { [Console]::Out.WriteLine(($o | ConvertTo-Json -Compress)); [Console]::Out.Flush() }
$s = New-Object -ComObject Microsoft.Update.Session
$s.ClientApplicationID = 'ATLAS'
Say @{ step='search' }
$r = $s.CreateUpdateSearcher().Search("IsInstalled=0 and Type='Driver' and IsHidden=0")
$todo = @(); foreach ($u in $r.Updates) { if ($ids -contains [string]$u.Identity.UpdateID) { $todo += $u } }
if ($todo.Count -eq 0) { Say @{ step='none' }; return }
foreach ($u in $todo) {
  $id = [string]$u.Identity.UpdateID
  try {
    if (-not $u.EulaAccepted) { $u.AcceptEula() }
    $col = New-Object -ComObject Microsoft.Update.UpdateColl; [void]$col.Add($u)
    Say @{ step='download'; id=$id }
    $dl = $s.CreateUpdateDownloader(); $dl.Updates = $col; $dr = $dl.Download()
    if ($dr.ResultCode -ne 2 -and $dr.ResultCode -ne 3) { Say @{ step='error'; id=$id; code=$dr.ResultCode; msg='The download failed' }; continue }
    Say @{ step='install'; id=$id }
    $ins = $s.CreateUpdateInstaller(); $ins.Updates = $col; $res = $ins.Install()
    $c = $res.GetUpdateResult(0).ResultCode; $h = '{0:X8}' -f $res.GetUpdateResult(0).HResult
    Say @{ step='done'; id=$id; code=$c; ok=($c -eq 2 -or $c -eq 3); reboot=[bool]$res.RebootRequired; hresult=$h }
  } catch { Say @{ step='error'; id=$id; msg=$_.Exception.Message } }
}
Say @{ step='end' }`

func (winPlatform) install(ctx context.Context, ids []string, step func(installMsg)) error {
	raw, _ := json.Marshal(ids)
	script := strings.Replace(installScript, "__IDS__", winps.Quote(string(raw)), 1)
	ctx, cancel := context.WithTimeout(ctx, time.Hour)
	defer cancel()
	return winps.Lines(ctx, script, func(line string) {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "{") {
			return
		}
		var m installMsg
		if json.Unmarshal([]byte(line), &m) == nil {
			step(m)
		}
	})
}

// ---- problems -----------------------------------------------------------------------

const problemsScript = `$err = @(Get-CimInstance Win32_PnPEntity -Filter 'ConfigManagerErrorCode<>0' -Property Name,PNPClass,DeviceID,ConfigManagerErrorCode,Manufacturer | ForEach-Object {
  [pscustomobject]@{ name=$_.Name; cls=[string]$_.PNPClass; id=$_.DeviceID; code=[int]$_.ConfigManagerErrorCode; maker=$_.Manufacturer } })
$keep = @('DiskDrive','USB','HIDClass','Printer','Bluetooth','Media','Net','Image','Camera','WPD','Monitor','AudioEndpoint','Keyboard','Mouse','PrintQueue','SmartCardReader','Ports','Biometric','MEDIA','USBDevice','AndroidUsbDeviceClass')
$g = @(Get-PnpDevice -ErrorAction SilentlyContinue | Where-Object { -not $_.Present -and $keep -contains $_.Class -and $_.FriendlyName } | Select-Object -First 120)
$last = @{}
if ($g.Count) { try { Get-PnpDeviceProperty -InstanceId $g.InstanceId -KeyName 'DEVPKEY_Device_LastArrivalDate' -ErrorAction SilentlyContinue | ForEach-Object { if ($_.Data) { $last[$_.InstanceId] = ([datetime]$_.Data).ToUniversalTime().ToString('o') } } } catch {} }
$gh = @($g | ForEach-Object { [pscustomobject]@{ name=$_.FriendlyName; cls=[string]$_.Class; id=$_.InstanceId; last=[string]$last[$_.InstanceId] } })
ConvertTo-Json -Compress -Depth 3 -InputObject ([pscustomobject]@{ errors=$err; ghosts=$gh })`

func (winPlatform) problems(ctx context.Context) (rawProblems, error) {
	var r rawProblems
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	if err := winps.JSON(ctx, problemsScript, &r); err != nil {
		return r, fmt.Errorf("couldn't check the devices: %w", err)
	}
	return r, nil
}

func (winPlatform) setEnabled(ctx context.Context, instance string, enable bool) error {
	cmd := "Disable-PnpDevice"
	if enable {
		cmd = "Enable-PnpDevice"
	}
	_, err := winps.Run(ctx, cmd+" -InstanceId "+winps.Quote(instance)+" -Confirm:$false -ErrorAction Stop")
	if err != nil {
		return fmt.Errorf("Windows did not allow it: %w", err)
	}
	return nil
}

func (winPlatform) removeDevice(ctx context.Context, instance string) error {
	code, out, err := pnputil(ctx, nil, "/remove-device", instance)
	if err != nil {
		return err
	}
	if code != 0 {
		return fmt.Errorf("Windows did not remove it: %s", lastLine(out))
	}
	return nil
}

// ---- history ------------------------------------------------------------------------

const historyScript = `$s = New-Object -ComObject Microsoft.Update.Session; $se = $s.CreateUpdateSearcher()
$n = $se.GetTotalHistoryCount(); if ($n -le 0) { '[]'; return }
$h = $se.QueryHistory(0, [Math]::Min($n, 400))
$out = foreach ($e in $h) {
  $isDrv = $false
  try { foreach ($c in $e.Categories) { if ($c.Name -eq 'Drivers' -or $c.Type -eq 'UpdateClassification' -and $c.Name -match 'Driver') { $isDrv = $true } } } catch {}
  if (-not $isDrv -and $e.Title -match '^.+ - .+ - [\d.]+$') { $isDrv = $true }
  if ($isDrv -and $e.Operation -eq 1) {
    [pscustomobject]@{ date=$e.Date.ToUniversalTime().ToString('o'); title=[string]$e.Title; code=[int]$e.ResultCode; hr=('{0:X8}' -f $e.HResult) } }
}
ConvertTo-Json -Compress -InputObject @($out)`

func (winPlatform) history(ctx context.Context) ([]rawHistory, error) {
	var out []rawHistory
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	if err := winps.JSON(ctx, historyScript, &out); err != nil {
		return nil, fmt.Errorf("couldn't read Windows Update's history: %w", err)
	}
	return out, nil
}

// ---- pnputil ------------------------------------------------------------------------

// pnputil runs pnputil, decoding its output (in the console's code page)
// and passing each line to line as it comes.
func pnputil(ctx context.Context, line func(string), args ...string) (int, string, error) {
	cmd := exec.CommandContext(ctx, filepath.Join(winDir(), "System32", "pnputil.exe"), args...)
	cmd.SysProcAttr = &windows.SysProcAttr{HideWindow: true}
	cmd.WaitDelay = 2 * time.Second
	out, err := cmd.StdoutPipe()
	if err != nil {
		return -1, "", err
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		return -1, "", fmt.Errorf("couldn't run pnputil: %w", err)
	}
	var all strings.Builder
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	for sc.Scan() {
		l := oemString(sc.Bytes())
		all.WriteString(l + "\n")
		if line != nil {
			line(l)
		}
	}
	err = cmd.Wait()
	if ctx.Err() != nil {
		return -1, all.String(), ctx.Err()
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode(), all.String(), nil
	}
	if err != nil {
		return -1, all.String(), err
	}
	return 0, all.String(), nil
}

// oemString decodes text in the console's (OEM) code page.
func oemString(b []byte) string {
	b = bytes.TrimRight(b, "\r")
	if len(b) == 0 {
		return ""
	}
	n, err := windows.MultiByteToWideChar(cpOEM, 0, &b[0], int32(len(b)), nil, 0)
	if err != nil || n == 0 {
		return string(b)
	}
	u := make([]uint16, n)
	if _, err := windows.MultiByteToWideChar(cpOEM, 0, &b[0], int32(len(b)), &u[0], n); err != nil {
		return string(b)
	}
	return string(utf16.Decode(u))
}

// cpOEM is the console's (OEM) code page.
const cpOEM = 1

var oemFileRE = regexp.MustCompile(`(?i)^oem\d+\.inf$`)

func (winPlatform) thirdPartyCount() int {
	entries, err := os.ReadDir(filepath.Join(winDir(), "INF"))
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range entries {
		if oemFileRE.MatchString(e.Name()) {
			n++
		}
	}
	return n
}

func (winPlatform) exportDrivers(ctx context.Context, dest string, line func(string)) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Hour)
	defer cancel()
	code, out, err := pnputil(ctx, line, "/export-driver", "*", dest)
	if err != nil {
		return out, err
	}
	if code != 0 && !strings.Contains(strings.ToLower(out), ".inf") {
		return out, fmt.Errorf("pnputil: %s", lastLine(out))
	}
	return out, nil
}

func (winPlatform) addDrivers(ctx context.Context, path string, line func(string)) (int, string, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Hour)
	defer cancel()
	return pnputil(ctx, line, "/add-driver", filepath.Join(path, "*.inf"), "/subdirs", "/install")
}

func (winPlatform) enumVersions(ctx context.Context, instance string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	code, out, err := pnputil(ctx, nil, "/enum-devices", "/instanceid", instance, "/drivers")
	if err != nil {
		return "", err
	}
	if code != 0 {
		return "", nil
	}
	return out, nil
}

func (winPlatform) infPath(inf string) string { return filepath.Join(winDir(), "INF", inf) }

func (winPlatform) rollback(ctx context.Context, hw, path string) (bool, error) {
	if err := procUpdate.Find(); err != nil {
		return false, err
	}
	h, err := windows.UTF16PtrFromString(hw)
	if err != nil {
		return false, err
	}
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return false, err
	}
	var reboot int32
	r, _, cerr := procUpdate.Call(0, uintptr(unsafe.Pointer(h)), uintptr(unsafe.Pointer(p)), 1 /* INSTALLFLAG_FORCE */, uintptr(unsafe.Pointer(&reboot)))
	if r == 0 {
		code := uint32(0)
		var en windows.Errno
		if errors.As(cerr, &en) {
			code = uint32(en)
		}
		return false, fmt.Errorf("Windows returned error 0x%08X", code)
	}
	return reboot != 0, nil
}

func (winPlatform) storeXML(ctx context.Context) []byte {
	tmp := filepath.Join(os.TempDir(), fmt.Sprintf("atlas_pnp_%d_%d.xml", os.Getpid(), time.Now().UnixNano()))
	defer os.Remove(tmp)
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	if _, _, err := pnputil(ctx, nil, "/enum-drivers", "/devices", "/format", "xml", "/output-file", tmp); err != nil {
		return nil
	}
	raw, err := os.ReadFile(tmp)
	if err != nil || len(raw) == 0 {
		return nil // pnputil before Windows 11 22H2 has no /format xml
	}
	return raw
}

// packageFolder is the FileRepository folder whose copy of the INF is the
// same as INF\oemN.inf.
func (winPlatform) packageFolder(oem, original string) string {
	ref, err := os.ReadFile(filepath.Join(winDir(), "INF", oem))
	if err != nil || original == "" {
		return ""
	}
	repo := filepath.Join(winDir(), "System32", "DriverStore", "FileRepository")
	entries, err := os.ReadDir(repo)
	if err != nil {
		return ""
	}
	prefix := strings.ToLower(original) + "_"
	for _, e := range entries {
		if !strings.HasPrefix(strings.ToLower(e.Name()), prefix) {
			continue
		}
		p := filepath.Join(repo, e.Name(), original)
		if info, err := os.Stat(p); err == nil && info.Size() == int64(len(ref)) {
			if b, err := os.ReadFile(p); err == nil && bytes.Equal(b, ref) {
				return filepath.Join(repo, e.Name())
			}
		}
	}
	return ""
}

func (winPlatform) deletePackage(ctx context.Context, inf string) (int, string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	return pnputil(ctx, nil, "/delete-driver", inf) // never /force: Windows refuses anything in use
}

// ---- the Recycle Bin ----------------------------------------------------------------

type shFileOp struct {
	hwnd    uintptr
	wFunc   uint32
	pFrom   *uint16
	pTo     *uint16
	fFlags  uint16
	aborted int32
	maps    uintptr
	title   *uint16
}

var procSHFileOp = windows.NewLazySystemDLL("shell32.dll").NewProc("SHFileOperationW")

func (winPlatform) recycle(path string) error {
	u := utf16.Encode([]rune(path))
	u = append(u, 0, 0)
	op := shFileOp{wFunc: 3 /* FO_DELETE */, pFrom: &u[0], fFlags: 0x0040 | 0x0010 | 0x0004 | 0x0400}
	r, _, _ := procSHFileOp.Call(uintptr(unsafe.Pointer(&op)))
	if r != 0 || op.aborted != 0 {
		return fmt.Errorf("it could not be moved to the Recycle Bin (code %d)", r)
	}
	if _, err := os.Stat(path); err == nil {
		return errors.New("it is still there")
	}
	return nil
}

// ---- restore points (StellarHub's engine/backups.py) ----------------------------------

const restorePointScript = `$d = [Text.Encoding]::UTF8.GetString([Convert]::FromBase64String('__DESC__'))
$r = [ordered]@{ policy=$false; off=@(); before=$null; after=$null; err=$null; hr=$null; warn=@() }
$pk = 'HKLM:\SOFTWARE\Policies\Microsoft\Windows NT\SystemRestore'
$pv = Get-ItemProperty -Path $pk -ErrorAction SilentlyContinue
if ($pv -and ($pv.DisableSR -eq 1 -or $pv.DisableConfig -eq 1)) { $r.policy = $true; [pscustomobject]$r | ConvertTo-Json -Compress; return }
foreach ($n in 'VSS','swprv') { $sv = Get-ItemProperty -Path "HKLM:\SYSTEM\CurrentControlSet\Services\$n" -Name Start -ErrorAction SilentlyContinue; if ($sv -and $sv.Start -eq 4) { $r.off += $n } }
if ($r.off.Count) { [pscustomobject]$r | ConvertTo-Json -Compress; return }
$k = 'HKLM:\SOFTWARE\Microsoft\Windows NT\CurrentVersion\SystemRestore'
$old = (Get-ItemProperty -Path $k -Name SystemRestorePointCreationFrequency -ErrorAction SilentlyContinue).SystemRestorePointCreationFrequency
try {
  Set-ItemProperty -Path $k -Name SystemRestorePointCreationFrequency -Value 0 -Type DWord -ErrorAction SilentlyContinue
  try { $p = @(Get-ComputerRestorePoint -ErrorAction Stop); if ($p.Count) { $r.before = [int](($p | Measure-Object SequenceNumber -Maximum).Maximum) } } catch { }
  $wv = @()
  try { Checkpoint-Computer -Description $d -RestorePointType __KIND__ -ErrorAction Stop -WarningVariable wv -WarningAction SilentlyContinue }
  catch { $r.err = $_.Exception.Message; $r.hr = '{0:X8}' -f $_.Exception.HResult }
  $r.warn = @($wv | ForEach-Object { [string]$_ })
  try { $l = Get-ComputerRestorePoint -ErrorAction Stop | Sort-Object SequenceNumber | Select-Object -Last 1; if ($l) { $r.after = [int]$l.SequenceNumber } } catch { }
} finally {
  if ($null -eq $old) { Remove-ItemProperty -Path $k -Name SystemRestorePointCreationFrequency -ErrorAction SilentlyContinue } else { Set-ItemProperty -Path $k -Name SystemRestorePointCreationFrequency -Value $old -Type DWord }
}
[pscustomobject]$r | ConvertTo-Json -Compress`

func (w winPlatform) restorePoint(ctx context.Context, desc string) core.RestorePointResult {
	return w.restorePointOf(ctx, desc, "DEVICE_DRIVER_INSTALL")
}

// CreateRestorePoint makes a restore point of the given kind
// (APPLICATION_UNINSTALL, DEVICE_DRIVER_INSTALL…), lifting Windows'
// once-a-day limit for that one call, and checks one really appeared.
func CreateRestorePoint(ctx context.Context, desc, kind string) core.RestorePointResult {
	return winPlatform{}.restorePointOf(ctx, desc, kind)
}

func (w winPlatform) restorePointOf(ctx context.Context, desc, kind string) core.RestorePointResult {
	if !w.admin() {
		return core.RestorePointResult{Reason: "needs_admin"}
	}
	script := strings.Replace(restorePointScript, "__DESC__", b64(desc), 1)
	script = strings.Replace(script, "__KIND__", kind, 1)
	ctx, cancel := context.WithTimeout(ctx, 7*time.Minute)
	defer cancel()
	var out struct {
		Policy bool
		Off    []string
		Before *int
		After  *int
		Err    string
		HR     string
		Warn   []string
	}
	if err := winps.JSON(ctx, script, &out); err != nil {
		return core.RestorePointResult{Tried: true, Reason: "failed", Msg: err.Error()}
	}
	switch {
	case out.Policy:
		return core.RestorePointResult{Reason: "policy"}
	case len(out.Off) > 0:
		return core.RestorePointResult{Reason: "service_disabled", Msg: strings.Join(out.Off, ", ")}
	case out.After != nil && (out.Before == nil || *out.After > *out.Before):
		return core.RestorePointResult{OK: true, Tried: true, Reason: "created"}
	}
	return classifyRestoreFailure(out.HR, out.Err, strings.Join(out.Warn, " "))
}

// classifyRestoreFailure reads why no restore point appeared.
func classifyRestoreFailure(hr, msg, warn string) core.RestorePointResult {
	hr = strings.ToUpper(hr)
	low := strings.ToLower(msg)
	switch {
	case strings.HasSuffix(hr, "80070422") || strings.HasSuffix(hr, "8007042C") || strings.Contains(low, "0x80070422"):
		return core.RestorePointResult{Tried: true, Reason: "protection_off", Msg: msg}
	case strings.HasSuffix(hr, "80070005") || strings.Contains(low, "0x80070005"):
		return core.RestorePointResult{Tried: true, Reason: "needs_admin", Msg: msg}
	}
	if msg == "" {
		msg = warn
	}
	return core.RestorePointResult{Tried: true, Reason: "failed", Msg: msg}
}

func b64(s string) string {
	const enc = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	b := []byte(s)
	var out strings.Builder
	for i := 0; i < len(b); i += 3 {
		var n uint32
		k := min(3, len(b)-i)
		for j := 0; j < 3; j++ {
			n <<= 8
			if j < k {
				n |= uint32(b[i+j])
			}
		}
		for j := 0; j < 4; j++ {
			if j <= k {
				out.WriteByte(enc[(n>>(18-6*j))&63])
			} else {
				out.WriteByte('=')
			}
		}
	}
	return out.String()
}

// ---- the rest -----------------------------------------------------------------------

func (winPlatform) restart(seconds int) error {
	cmd := exec.Command(filepath.Join(winDir(), "System32", "shutdown.exe"), "/r", "/t", fmt.Sprint(seconds), "/c", "ATLAS is restarting the PC to finish installing drivers.")
	cmd.SysProcAttr = &windows.SysProcAttr{HideWindow: true}
	return cmd.Run()
}

func (winPlatform) cancelRestart() error {
	cmd := exec.Command(filepath.Join(winDir(), "System32", "shutdown.exe"), "/a")
	cmd.SysProcAttr = &windows.SysProcAttr{HideWindow: true}
	return cmd.Run()
}

func (winPlatform) openDeviceManager() error { return winps.Open("devmgmt.msc") }

func (winPlatform) openRestorePoints() error {
	cmd := exec.Command(filepath.Join(winDir(), "System32", "rstrui.exe"))
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

func (winPlatform) openFolder(path string) error { return winps.Open(path) }
