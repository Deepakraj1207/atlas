//go:build windows

package optimizer

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/winps"
)

type winPlatform struct {
	dataDir string
}

func newPlatform(dataDir string) platform { return &winPlatform{dataDir: dataDir} }

func elevated() bool { return windows.GetCurrentProcessToken().IsElevated() }

func (*winPlatform) catalogue() []entry { return windowsServices }
func (*winPlatform) admin() bool        { return elevated() }
func (*winPlatform) elevation() core.Elevation {
	return core.ElevationAdmin
}

func (*winPlatform) blocked() string {
	if elevated() {
		return ""
	}
	return "Changing how Windows services start needs administrator rights. Start ATLAS as administrator."
}

func (*winPlatform) set(u unit, to core.ServiceStart) []core.Command { return scSet(u, to) }
func (*winPlatform) restore(u unit) []core.Command                   { return scRestore(u) }

// unitsScript reads the services.
const unitsScript = `$o=@{}
$o.svc=@(Get-CimInstance Win32_Service -ErrorAction Stop|?{$names -contains $_.Name}|%{@{name=[string]$_.Name;mode=[string]$_.StartMode;state=[string]$_.State;delayed=[bool]$_.DelayedAutoStart}})
$o|ConvertTo-Json -Compress -Depth 4`

func (p *winPlatform) units(ctx context.Context, names []string) (map[string]unit, error) {
	q := make([]string, len(names))
	for i, n := range names {
		q[i] = winps.Quote(n)
	}
	var out struct {
		Svc []struct {
			Name, Mode, State string
			Delayed           bool
		} `json:"svc"`
	}
	if err := winps.JSON(ctx, "$names=@("+strings.Join(q, ",")+");"+unitsScript, &out); err != nil {
		return nil, fmt.Errorf("couldn't read the services from Windows: %w", err)
	}
	res := map[string]unit{}
	for _, s := range out.Svc {
		start := core.StartManual
		switch s.Mode {
		case "Auto", "Boot", "System":
			start = core.StartAuto
		case "Disabled":
			start = core.StartDisabled
		}
		res[s.Name] = unit{Name: s.Name, Start: start, Delayed: start == core.StartAuto && s.Delayed, Running: s.State == "Running", Raw: s.Mode}
	}
	return res, nil
}

// printers lists installed printers from where the print spooler keeps
// them, so it works while the spooler is stopped: local printers and the
// user's network connections. Virtual printers (PDF, XPS, OneNote…) don't
// count, as in StellarHub.
func (p *winPlatform) printers(context.Context) ([]string, bool) {
	var names []string
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\Print\Printers`, registry.ENUMERATE_SUB_KEYS|registry.WOW64_64KEY)
	if err != nil && !errors.Is(err, registry.ErrNotExist) {
		return nil, false
	}
	if err == nil {
		local, _ := k.ReadSubKeyNames(-1)
		k.Close()
		names = append(names, local...)
	}
	if c, err := registry.OpenKey(registry.CURRENT_USER, `Printers\Connections`, registry.ENUMERATE_SUB_KEYS); err == nil {
		conns, _ := c.ReadSubKeyNames(-1)
		c.Close()
		for _, n := range conns {
			// ",,server,printer" → "\\server\printer"
			names = append(names, `\\`+strings.ReplaceAll(strings.TrimLeft(n, ","), ",", `\`))
		}
	}
	return realPrinters(names), true
}

func (p *winPlatform) repairs() []repairDef {
	net := ""
	if p.dataDir != "" {
		net = filepath.Join(p.dataDir, "network")
	}
	return windowsRepairs(elevated(), os.Getenv("SystemDrive"), net)
}

// ---- performance ----

var overlayName = map[string]string{
	"961cc777-2547-4f9d-8174-7d86181b8a7a": "efficiency", "00000000-0000-0000-0000-000000000000": "balanced",
	"ded574b5-45a0-4f42-8737-46345c09c238": "best", "3af9b8d9-7c97-431d-ad78-34a8bfea439f": "efficiency",
}
var overlayGUID = map[string]string{
	"efficiency": "961cc777-2547-4f9d-8174-7d86181b8a7a", "balanced": "00000000-0000-0000-0000-000000000000", "best": "ded574b5-45a0-4f42-8737-46345c09c238",
}

const (
	powerSchemes = `SYSTEM\CurrentControlSet\Control\Power\User\PowerSchemes`
	visualKey    = `Software\Microsoft\Windows\CurrentVersion\Explorer\VisualEffects`
	gameBarKey   = `Software\Microsoft\GameBar`
	graphicsKey  = `SYSTEM\CurrentControlSet\Control\GraphicsDrivers`
	bgKey        = `Software\Microsoft\Windows\CurrentVersion\BackgroundAccessApplications`
)

var visualName = map[uint64]string{0: "auto", 1: "appearance", 2: "performance", 3: "custom"}

func regString(root registry.Key, path, name string) (string, bool) {
	k, err := registry.OpenKey(root, path, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return "", false
	}
	defer k.Close()
	s, _, err := k.GetStringValue(name)
	return s, err == nil
}

func regInt(root registry.Key, path, name string) (uint64, bool) {
	k, err := registry.OpenKey(root, path, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return 0, false
	}
	defer k.Close()
	n, _, err := k.GetIntegerValue(name)
	return n, err == nil
}

func overlay(name string) string {
	if v, ok := regString(registry.LOCAL_MACHINE, powerSchemes, name); ok {
		if o, ok := overlayName[strings.ToLower(strings.Trim(v, "{}"))]; ok {
			return o
		}
	}
	return "balanced"
}

type systemPowerStatus struct {
	ACLineStatus, BatteryFlag, BatteryLifePercent, SystemStatusFlag byte
	BatteryLifeTime, BatteryFullLifeTime                            uint32
}

var (
	kernel32         = windows.NewLazySystemDLL("kernel32.dll")
	powrprof         = windows.NewLazySystemDLL("powrprof.dll")
	user32           = windows.NewLazySystemDLL("user32.dll")
	getPowerStatus   = kernel32.NewProc("GetSystemPowerStatus")
	setOverlay       = powrprof.NewProc("PowerSetActiveOverlayScheme")
	systemParameters = user32.NewProc("SystemParametersInfoW")
)

func powerStatus() (plugged, battery bool) {
	var s systemPowerStatus
	if r, _, _ := getPowerStatus.Call(uintptr(unsafe.Pointer(&s))); r == 0 {
		return true, false
	}
	return s.ACLineStatus != 0, s.BatteryFlag != 128 && s.BatteryFlag != 255
}

var planLine = regexp.MustCompile(`(?i)([0-9a-f]{8}-[0-9a-f-]{27})\s+\(([^)]+)\)\s*(\*)?`)

func powercfg(ctx context.Context, args ...string) (string, error) {
	out, err := exec.CommandContext(ctx, "powercfg", args...).Output()
	return string(out), err
}

func (*winPlatform) perf(ctx context.Context) (core.PerfState, error) {
	st := core.PerfState{AC: overlay("ActiveOverlayAcPowerScheme"), DC: overlay("ActiveOverlayDcPowerScheme"), Admin: elevated()}
	st.Plugged, st.HasBattery = powerStatus()
	if out, err := powercfg(ctx, "/list"); err == nil {
		for _, m := range planLine.FindAllStringSubmatch(out, -1) {
			st.Plans = append(st.Plans, core.PowerPlan{GUID: m[1], Name: m[2], Active: m[3] != ""})
		}
	} else {
		st.Problems = append(st.Problems, "Power plans: "+err.Error())
	}
	if out, err := powercfg(ctx, "/a"); err == nil {
		first, _, _ := strings.Cut(strings.ReplaceAll(out, "\r\n", "\n"), "\n\n")
		st.Standby = strings.Contains(first, "S0")
	}
	st.Visual = "auto"
	if v, ok := regInt(registry.CURRENT_USER, visualKey, "VisualFXSetting"); ok {
		if n, ok := visualName[v]; ok {
			st.Visual = n
		}
	}
	gm := true
	if v, ok := regInt(registry.CURRENT_USER, gameBarKey, "AutoGameModeEnabled"); ok {
		gm = v != 0
	}
	st.GameMode = &gm
	if v, ok := regInt(registry.LOCAL_MACHINE, graphicsKey, "HwSchMode"); ok {
		on := v == 2
		st.HAGS = &on
	}
	st.Background = backgroundApps(ctx, &st.Problems)
	return st, nil
}

// backgroundApps is StellarHub's _bg_apps: the Start menu apps that have a
// background permission.
func backgroundApps(ctx context.Context, problems *[]string) []core.BackgroundApp {
	k, err := registry.OpenKey(registry.CURRENT_USER, bgKey, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return nil
	}
	pfns, _ := k.ReadSubKeyNames(-1)
	k.Close()
	if len(pfns) == 0 {
		return nil
	}
	var apps []struct{ Name, AppID string }
	if err := winps.JSON(ctx, "@(Get-StartApps|%{@{Name=[string]$_.Name;AppID=[string]$_.AppID}})|ConvertTo-Json -Compress", &apps); err != nil {
		*problems = append(*problems, "Background apps: "+err.Error())
		return nil
	}
	names := map[string]string{}
	for _, a := range apps {
		if pfn, _, ok := strings.Cut(a.AppID, "!"); ok {
			if _, has := names[pfn]; !has {
				names[pfn] = a.Name
			}
		}
	}
	var out []core.BackgroundApp
	for _, pfn := range pfns {
		name, ok := names[pfn]
		if !ok {
			continue
		}
		path := bgKey + `\` + pfn
		dbu, hasDBU := regInt(registry.CURRENT_USER, path, "DisabledByUser")
		dis, hasDis := regInt(registry.CURRENT_USER, path, "Disabled")
		mode := "opt"
		switch {
		case hasDBU && dbu == 1 || hasDis && dis == 1:
			mode = "never"
		case hasDBU && dbu == 0 && hasDis && dis == 0:
			mode = "always"
		}
		out = append(out, core.BackgroundApp{ID: pfn, Name: name, Mode: mode})
	}
	slices.SortFunc(out, func(a, b core.BackgroundApp) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return out
}

func parseGUID(s string) (windows.GUID, error) {
	return windows.GUIDFromString("{" + strings.Trim(s, "{}") + "}")
}

func setDWord(root registry.Key, path, name string, v uint32) error {
	k, _, err := registry.CreateKey(root, path, registry.SET_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return friendly(err)
	}
	defer k.Close()
	return friendly(k.SetDWordValue(name, v))
}

func friendly(err error) error {
	if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		return errors.New("Windows refused: this needs administrator rights. Start ATLAS as administrator")
	}
	return err
}

var needAdmin = errors.New("this needs administrator rights. Start ATLAS as administrator")

func (*winPlatform) setPerf(ctx context.Context, key, value string) error {
	switch {
	case key == "ac" || key == "dc":
		g, ok := overlayGUID[value]
		if !ok {
			return fmt.Errorf("unknown power mode %q", value)
		}
		plugged, _ := powerStatus()
		if (key == "ac") == plugged {
			guid, err := parseGUID(g)
			if err != nil {
				return err
			}
			if r, _, _ := setOverlay.Call(uintptr(unsafe.Pointer(&guid))); r != 0 {
				return fmt.Errorf("Windows didn't accept the mode (code %d)", r)
			}
			return nil
		}
		if !elevated() {
			return needAdmin
		}
		name := map[string]string{"ac": "ActiveOverlayAcPowerScheme", "dc": "ActiveOverlayDcPowerScheme"}[key]
		k, _, err := registry.CreateKey(registry.LOCAL_MACHINE, powerSchemes, registry.SET_VALUE|registry.WOW64_64KEY)
		if err != nil {
			return friendly(err)
		}
		defer k.Close()
		return friendly(k.SetStringValue(name, g))
	case key == "visual":
		n := -1
		for k, v := range visualName {
			if v == value {
				n = int(k)
			}
		}
		if n < 0 || value == "custom" {
			return fmt.Errorf("unknown visual effects setting %q", value)
		}
		if err := setDWord(registry.CURRENT_USER, visualKey, "VisualFXSetting", uint32(n)); err != nil {
			return err
		}
		applyVisual(value != "performance")
		return nil
	case key == "gameMode":
		return setDWord(registry.CURRENT_USER, gameBarKey, "AutoGameModeEnabled", map[string]uint32{"true": 1}[value])
	case key == "hags":
		if !elevated() {
			return needAdmin
		}
		v := uint32(1)
		if value == "true" {
			v = 2
		}
		return setDWord(registry.LOCAL_MACHINE, graphicsKey, "HwSchMode", v)
	case key == "plan":
		if !regexp.MustCompile(`^[0-9a-fA-F-]{36}$`).MatchString(value) {
			return fmt.Errorf("not a power plan: %q", value)
		}
		if out, err := exec.CommandContext(ctx, "powercfg", "/setactive", value).CombinedOutput(); err != nil {
			return fmt.Errorf("powercfg: %s", strings.TrimSpace(string(out)))
		}
		return nil
	case strings.HasPrefix(key, "bg:"):
		pfn := strings.TrimPrefix(key, "bg:")
		if pfn == "" || strings.ContainsAny(pfn, `\/`) {
			return fmt.Errorf("not an app: %q", pfn)
		}
		path := bgKey + `\` + pfn
		k, _, err := registry.CreateKey(registry.CURRENT_USER, path, registry.SET_VALUE)
		if err != nil {
			return friendly(err)
		}
		defer k.Close()
		switch value {
		case "never":
			return errors.Join(k.SetDWordValue("DisabledByUser", 1), k.SetDWordValue("Disabled", 1))
		case "always":
			return errors.Join(k.SetDWordValue("DisabledByUser", 0), k.SetDWordValue("Disabled", 0))
		case "opt":
			for _, n := range []string{"DisabledByUser", "Disabled"} {
				if err := k.DeleteValue(n); err != nil && !errors.Is(err, registry.ErrNotExist) {
					return err
				}
			}
			return nil
		}
		return fmt.Errorf("unknown background setting %q", value)
	}
	return fmt.Errorf("unknown setting %q", key)
}

// applyVisual is StellarHub's _apply_visual: the effects change now, not
// only after signing in again.
func applyVisual(on bool) {
	v := uintptr(0)
	if on {
		v = 1
	}
	type animationInfo struct {
		size    uint32
		animate int32
	}
	ai := animationInfo{size: uint32(unsafe.Sizeof(animationInfo{})), animate: int32(v)}
	systemParameters.Call(0x0049, uintptr(ai.size), uintptr(unsafe.Pointer(&ai)), 3) // SPI_SETANIMATION
	for _, code := range []uintptr{0x1043, 0x1025, 0x1003, 0x1017, 0x1005, 0x1007, 0x101B} {
		systemParameters.Call(code, 0, v, 3)
	}
}

func (*winPlatform) restorePoint(ctx context.Context, name string) error {
	if !elevated() {
		return needAdmin
	}
	// Windows makes at most one restore point a day unless told otherwise.
	script := `$k='HKLM:\SOFTWARE\Microsoft\Windows NT\CurrentVersion\SystemRestore'
$old=(Get-ItemProperty -Path $k -Name SystemRestorePointCreationFrequency -ErrorAction SilentlyContinue).SystemRestorePointCreationFrequency
Set-ItemProperty -Path $k -Name SystemRestorePointCreationFrequency -Value 0 -Type DWord
try{Checkpoint-Computer -Description ` + winps.Quote(name) + ` -RestorePointType MODIFY_SETTINGS -ErrorAction Stop}
finally{if($null -eq $old){Remove-ItemProperty -Path $k -Name SystemRestorePointCreationFrequency -ErrorAction SilentlyContinue}else{Set-ItemProperty -Path $k -Name SystemRestorePointCreationFrequency -Value $old -Type DWord}}`
	if _, err := winps.Run(ctx, script); err != nil {
		return fmt.Errorf("Windows didn't create it: %w", err)
	}
	return nil
}

func openPage(page string) error {
	if !strings.HasPrefix(page, "ms-settings:") {
		return fmt.Errorf("not a Settings page: %q", page)
	}
	return winps.Open(page)
}
