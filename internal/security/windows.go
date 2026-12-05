//go:build windows

package security

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/winps"
)

type winPlatform struct{}

func newPlatform() platform { return winPlatform{} }

// factsScript reads what only PowerShell or COM can tell. Each part is
// independent so one failure doesn't hide the rest.
const factsScript = `$o=@{}
try{$o.av=@(Get-CimInstance -Namespace root/SecurityCenter2 -ClassName AntiVirusProduct -ErrorAction Stop|%{@{name=[string]$_.displayName;state=[int]$_.productState}})}catch{$o.averr=$_.Exception.Message}
try{$m=Get-MpComputerStatus -ErrorAction Stop;$o.def=@{on=[bool]$m.AntivirusEnabled;rt=[bool]$m.RealTimeProtectionEnabled;age=[int]$m.AntivirusSignatureAge}}catch{}
try{$o.fw=@(Get-NetFirewallProfile -ErrorAction Stop|%{@{n=[string]$_.Name;on=("$($_.Enabled)" -eq 'True')}})}catch{}
try{$h=Get-HotFix -ErrorAction Stop|?{$_.InstalledOn}|sort InstalledOn -Descending|select -First 1;if($h){$o.patch=$h.InstalledOn.ToString('yyyy-MM-dd')}}catch{}
try{$o.tpm=[bool](Get-PnpDevice -Class SecurityDevices -PresentOnly -ErrorAction Stop|?{$_.FriendlyName -like '*Trusted Platform*'})}catch{}
try{$v=(New-Object -ComObject Shell.Application).NameSpace('shell:MyComputerFolder').ParseName($env:SystemDrive).ExtendedProperty('System.Volume.BitLockerProtection');if($v -ne $null){$o.bl=[int]$v}}catch{}
$o|ConvertTo-Json -Compress -Depth 4`

type psFacts struct {
	AV    []avProduct     `json:"av"`
	AVErr string          `json:"averr"`
	Def   *defenderStatus `json:"def"`
	FW    []struct {
		N  string `json:"n"`
		On bool   `json:"on"`
	} `json:"fw"`
	Patch string `json:"patch"`
	TPM   *bool  `json:"tpm"`
	BL    *int   `json:"bl"`
}

func (winPlatform) facts(ctx context.Context) (facts, []string) {
	f := facts{windows: true, bitlocker: bitlockerUnknown}
	var problems []string
	var ps psFacts
	if err := winps.JSON(ctx, factsScript, &ps); err != nil {
		problems = append(problems, "Some checks couldn't run: "+err.Error())
	}
	f.av, f.avErr, f.defender, f.tpm = ps.AV, ps.AVErr, ps.Def, ps.TPM
	if len(ps.FW) > 0 {
		f.firewall = map[string]bool{}
		for _, p := range ps.FW {
			f.firewall[p.N] = p.On
		}
	}
	if t, err := time.Parse("2006-01-02", ps.Patch); err == nil {
		f.lastPatch = t
	}
	if ps.BL != nil {
		f.bitlocker = *ps.BL
	}

	if v, ok := dword(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control`, "PEFirmwareType"); ok {
		f.uefi = ptr(v == 2)
	}
	if v, ok := dword(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\SecureBoot\State`, "UEFISecureBootEnabled"); ok {
		f.secureBoot = ptr(v == 1)
	}
	if v, ok := dword(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows\CurrentVersion\Policies\System`, "EnableLUA"); ok {
		f.uac = ptr(v != 0)
	}
	if v, ok := dword(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\Terminal Server`, "fDenyTSConnections"); ok {
		f.rdp = ptr(v == 0)
	}
	if v, ok := dword(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Services\mrxsmb10`, "Start"); ok {
		f.smb1 = ptr(v != 4)
	} else {
		f.smb1 = ptr(false)
	}
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows NT\CurrentVersion\Winlogon`, registry.QUERY_VALUE); err == nil {
		on, _, _ := k.GetStringValue("AutoAdminLogon")
		// Only whether a saved password exists is checked; it is never read.
		_, _, perr := k.GetValue("DefaultPassword", nil)
		f.autoLogon = on == "1" && perr == nil
		k.Close()
	}
	return f, problems
}

func dword(root registry.Key, path, name string) (uint64, bool) {
	k, err := registry.OpenKey(root, path, registry.QUERY_VALUE)
	if err != nil {
		return 0, false
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue(name)
	return v, err == nil
}

const consentStore = `Software\Microsoft\Windows\CurrentVersion\CapabilityAccessManager\ConsentStore\`

// uses reads which apps Windows says used the camera, microphone or
// location (the same list as Settings › Privacy & security).
func (winPlatform) uses(ctx context.Context) []core.CapabilityUse {
	var out []core.CapabilityUse
	for _, c := range []struct{ key, name string }{{"webcam", "camera"}, {"microphone", "microphone"}, {"location", "location"}} {
		base := consentStore + c.key
		out = append(out, readConsent(base, c.name)...)
		out = append(out, readConsent(base+`\NonPackaged`, c.name)...)
	}
	return out
}

func readConsent(path, capability string) []core.CapabilityUse {
	k, err := registry.OpenKey(registry.CURRENT_USER, path, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return nil
	}
	defer k.Close()
	names, _ := k.ReadSubKeyNames(-1)
	var out []core.CapabilityUse
	for _, n := range names {
		if n == "NonPackaged" {
			continue
		}
		sk, err := registry.OpenKey(k, n, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		start, _, err1 := sk.GetIntegerValue("LastUsedTimeStart")
		stop, _, _ := sk.GetIntegerValue("LastUsedTimeStop")
		sk.Close()
		if err1 != nil || start == 0 {
			continue
		}
		last := stop
		if last == 0 {
			last = start
		}
		out = append(out, core.CapabilityUse{App: consentApp(n, fileDescription), Capability: capability, LastUsed: filetime(last), InUse: stop == 0 || start > stop})
	}
	return out
}

func filetime(v uint64) time.Time {
	ft := windows.Filetime{LowDateTime: uint32(v), HighDateTime: uint32(v >> 32)}
	return time.Unix(0, ft.Nanoseconds())
}

func (winPlatform) listeners(ctx context.Context) ([]core.Listener, string) {
	cmd := exec.CommandContext(ctx, "netstat.exe", "-ano", "-p", "TCP")
	out, err := cmd.Output()
	if err != nil {
		return nil, err.Error()
	}
	ls := parseNetstat(string(out))
	// netstat -p TCP leaves out IPv6; ask again for it.
	if out6, err := exec.CommandContext(ctx, "netstat.exe", "-ano", "-p", "TCPv6").Output(); err == nil {
		ls = append(ls, parseNetstat(strings.ReplaceAll(string(out6), "TCPv6", "TCP"))...)
	}
	names := processNames()
	for i := range ls {
		ls[i].Process = names[ls[i].PID]
		if ls[i].PID == 4 {
			ls[i].Process = "Windows (System)"
		}
	}
	return ls, ""
}

func processNames() map[int]string {
	out := map[int]string{}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return out
	}
	defer windows.CloseHandle(snap)
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		out[int(e.ProcessID)] = windows.UTF16ToString(e.ExeFile[:])
	}
	return out
}

// --- settings ----------------------------------------------------------------

func (winPlatform) tweakDefs() []tweakDef { return windowsTweaks }

func hiveKey(h string) registry.Key {
	if h == "HKLM" {
		return registry.LOCAL_MACHINE
	}
	return registry.CURRENT_USER
}

// readVal reads a tracking value as text; ok is false when it doesn't exist.
func readVal(v trackVal) (string, bool) {
	k, err := registry.OpenKey(hiveKey(v.Hive), v.Key, registry.QUERY_VALUE)
	if err != nil {
		return "", false
	}
	defer k.Close()
	if s, _, err := k.GetStringValue(v.Name); err == nil {
		return s, true
	}
	if n, _, err := k.GetIntegerValue(v.Name); err == nil {
		return fmt.Sprint(n), true
	}
	return "", false
}

// elevated reports whether ATLAS runs with administrator rights.
func elevated() bool { return windows.GetCurrentProcessToken().IsElevated() }

// readTracking is StellarHub's tracking_state: the first value that exists
// says whether the feature is on.
func readTracking(d tweakDef) (bool, bool, string) {
	on := d.DefaultOn
	for _, v := range d.Vals {
		if data, ok := readVal(v); ok {
			on = !strings.EqualFold(strings.TrimSpace(data), v.Off)
			break
		}
	}
	for _, l := range d.Lock {
		if _, ok := readVal(l); ok {
			return !on, false, "Your organization manages this setting."
		}
	}
	if d.admin() && !elevated() {
		return !on, false, "Changing it needs administrator rights: start ATLAS as administrator."
	}
	return !on, true, ""
}

func setVal(v trackVal, data string, exists bool) error {
	k, _, err := registry.CreateKey(hiveKey(v.Hive), v.Key, registry.SET_VALUE|registry.QUERY_VALUE)
	if err != nil {
		return friendly(err)
	}
	defer k.Close()
	switch {
	case !exists:
		err = k.DeleteValue(v.Name)
		if errors.Is(err, registry.ErrNotExist) {
			err = nil
		}
	case v.Str:
		err = k.SetStringValue(v.Name, data)
	default:
		var n uint32
		if _, serr := fmt.Sscan(data, &n); serr != nil {
			return fmt.Errorf("%s isn't a number ATLAS can write", v.Name)
		}
		err = k.SetDWordValue(v.Name, n)
	}
	return friendly(err)
}

func (winPlatform) readTweak(d tweakDef) (bool, bool, string) {
	if len(d.Vals) > 0 {
		return readTracking(d)
	}
	applied := true
	for _, r := range d.Reg {
		v, ok := dword(registry.CURRENT_USER, r.Key, r.Name)
		if !ok || uint32(v) != r.Applied {
			applied = false
		}
	}
	return applied, true, ""
}

func (winPlatform) saveTweak(d tweakDef) ([]savedValue, error) {
	var out []savedValue
	for _, v := range d.Vals {
		data, ok := readVal(v)
		out = append(out, savedValue{Where: v.Hive + `\` + v.Key + `\` + v.Name, Existed: ok, Value: data})
	}
	for _, r := range d.Reg {
		sv := savedValue{Where: r.Key + `\` + r.Name}
		k, err := registry.OpenKey(registry.CURRENT_USER, r.Key, registry.QUERY_VALUE)
		if err == nil {
			v, typ, gerr := k.GetIntegerValue(r.Name)
			k.Close()
			switch {
			case gerr == nil && typ == registry.DWORD:
				sv.Existed, sv.Value = true, fmt.Sprint(v)
			case gerr == nil || !errors.Is(gerr, registry.ErrNotExist):
				return nil, fmt.Errorf("%s isn't a number ATLAS can restore", r.Name)
			}
		} else if !errors.Is(err, registry.ErrNotExist) {
			return nil, err
		}
		out = append(out, sv)
	}
	return out, nil
}

func (winPlatform) setTweak(d tweakDef, apply bool, saved []savedValue, hadSaved bool) error {
	old := map[string]savedValue{}
	for _, s := range saved {
		old[s.Where] = s
	}
	for _, v := range d.Vals {
		var err error
		switch sv, ok := old[v.Hive+`\`+v.Key+`\`+v.Name]; {
		case apply:
			err = setVal(v, v.Off, true)
		case ok:
			// Put back what was there before ATLAS turned it off.
			err = setVal(v, sv.Value, sv.Existed)
		default:
			// ATLAS didn't note this value, so turn the feature on.
			err = setVal(v, v.On, v.On != "")
		}
		if err != nil {
			return err
		}
	}
	for _, r := range d.Reg {
		k, _, err := registry.CreateKey(registry.CURRENT_USER, r.Key, registry.SET_VALUE|registry.QUERY_VALUE)
		if err != nil {
			return friendly(err)
		}
		switch sv, ok := old[r.Key+`\`+r.Name]; {
		case apply:
			err = k.SetDWordValue(r.Name, r.Applied)
		case ok && sv.Existed:
			var v uint32
			_, _ = fmt.Sscan(sv.Value, &v)
			err = k.SetDWordValue(r.Name, v)
		case ok || !hadSaved:
			// It didn't exist before, so remove it: Windows goes back to
			// its own default.
			err = k.DeleteValue(r.Name)
			if errors.Is(err, registry.ErrNotExist) {
				err = nil
			}
		}
		k.Close()
		if err != nil {
			return friendly(err)
		}
	}
	return nil
}

func friendly(err error) error {
	if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		return errors.New("Windows doesn't allow this setting to be changed by other programs")
	}
	return err
}

// --- preinstalled apps ---------------------------------------------------------

const appsScript = `ConvertTo-Json -Compress -InputObject @(Get-AppxPackage -ErrorAction Stop|?{$_.SignatureKind -ne 'System'}|%{@{Name=$_.Name;PackageFullName=$_.PackageFullName;PackageFamilyName=$_.PackageFamilyName;NonRemovable=[bool]$_.NonRemovable}})`

func (winPlatform) bloat(ctx context.Context) ([]core.BloatApp, error) {
	var pkgs []appxPackage
	if err := winps.JSON(ctx, appsScript, &pkgs); err != nil {
		return nil, err
	}
	return matchBloat(pkgs), nil
}

func (winPlatform) removeApp(ctx context.Context, a core.BloatApp) error {
	if a.Package == "" || strings.ContainsAny(a.Package, "\r\n") {
		return errors.New("its package name is missing")
	}
	script := "Remove-AppxPackage -Package " + winps.Quote(a.Package) + " -ErrorAction Stop;" +
		"if(Get-AppxPackage|?{$_.PackageFullName -eq " + winps.Quote(a.Package) + "}){'still'}"
	out, err := winps.Run(ctx, script)
	if err != nil {
		return err
	}
	if strings.Contains(string(out), "still") {
		return errors.New("Windows says it's still installed")
	}
	return nil
}

// fileDescription reads the FileDescription from a program's version
// information ("Microsoft Edge" for msedge.exe), or "" if it has none.
func fileDescription(path string) string {
	size, err := windows.GetFileVersionInfoSize(path, nil)
	if err != nil || size == 0 {
		return ""
	}
	buf := make([]byte, size)
	block := unsafe.Pointer(&buf[0])
	if windows.GetFileVersionInfo(path, 0, size, block) != nil {
		return ""
	}
	var p unsafe.Pointer
	var n uint32
	if windows.VerQueryValue(block, `\VarFileInfo\Translation`, unsafe.Pointer(&p), &n) != nil || n < 4 {
		return ""
	}
	lang, cp := *(*uint16)(p), *(*uint16)(unsafe.Add(p, 2))
	sub := fmt.Sprintf(`\StringFileInfo\%04x%04x\FileDescription`, lang, cp)
	if windows.VerQueryValue(block, sub, unsafe.Pointer(&p), &n) != nil || n == 0 {
		return ""
	}
	return windows.UTF16PtrToString((*uint16)(p))
}
