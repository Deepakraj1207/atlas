package remover

import (
	"bytes"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Installed programs from the Uninstall keys (StellarHub's programs.py).

// KindLabel names each installer family.
var KindLabel = map[string]string{"msi": "Windows Installer", "inno": "Inno Setup", "nsis": "NSIS", "winget": "WinGet",
	"c2r": "Click-to-Run", "squirrel": "Squirrel", "other": "Built into the program", "store": "Microsoft Store",
	"steam": "Steam", "burn": "WiX Burn", "chromium": "Chromium", "installshield": "InstallShield", "package": "Package manager"}

// Silent switches per installer family (the ones Bulk Crap Uninstaller uses).
// uninstallKey is where programs register to be uninstalled.
const uninstallKey = `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`

var silent = map[string]string{"inno": "/VERYSILENT /SUPPRESSMSGBOXES /NORESTART", "nsis": "/S", "burn": "/quiet /norestart",
	"chromium": "--force-uninstall", "squirrel": "-s"}

var (
	reInno      = regexp.MustCompile(`unins\d{3}\.exe`)
	reSquirrel  = regexp.MustCompile(`update\.exe.*--uninstall`)
	reChromium  = regexp.MustCompile(`setup\.exe"?\s.*--uninstall`)
	reNsisNamed = regexp.MustCompile(`(?i)\\(7-zip|winrar)\\uninstall\.exe$`)
	reUninstExe = regexp.MustCompile(`(?i)(uninst|unins|uninstall|remove)[^\\]*\.exe$`)
	reGUIDKey   = regexp.MustCompile(`^\{[0-9A-Fa-f-]{36}\}$`)
	reGUIDIn    = regexp.MustCompile(`(\{[0-9A-Fa-f-]{36}\})`)
	reDate8     = regexp.MustCompile(`^\d{8}$`)
	reIconIdx   = regexp.MustCompile(`,\s*-?\d+$`)
	reBadLoc    = regexp.MustCompile(`(?i)\\(uninstall(er)?s?|_uninstaller|setup|installer|package cache|temp|installshield installation information)(\\|$)`)
	rePubSuffix = regexp.MustCompile(`(?i)[,.]?\s*\b(inc|ltd|llc|gmbh|corp|corporation|records|software|technologies|limited|co)\b\.?`)
)

// isNSIS: an uninstaller made by NSIS says so inside.
func isNSIS(exe string) bool {
	fi, err := os.Stat(exe)
	if err != nil || fi.IsDir() || fi.Size() > 40<<20 {
		return false
	}
	b, err := os.ReadFile(exe)
	return err == nil && bytes.Contains(b, []byte("Nullsoft"))
}

// DetectKind is the installer family of an entry.
func DetectKind(uninstall, keyName string, windowsInstaller bool, sys System) string {
	u, key := strings.ToLower(uninstall), strings.ToLower(keyName)
	switch {
	case windowsInstaller || strings.Contains(u, "msiexec"):
		return "msi"
	case strings.HasSuffix(key, "_is1") || reInno.MatchString(u):
		return "inno"
	case strings.Contains(u, "winget") || strings.Contains(key, "winget"):
		return "winget"
	case strings.Contains(u, "officeclicktorun"):
		return "c2r"
	case reSquirrel.MatchString(u):
		return "squirrel"
	case strings.Contains(u, "steam://uninstall"):
		return "steam"
	case strings.Contains(u, "package cache") && strings.Contains(u, "/uninstall"):
		return "burn"
	case reChromium.MatchString(u):
		return "chromium"
	case strings.Contains(u, "installshield installation information"):
		return "installshield"
	}
	exe := ExeFromCommand(uninstall, sys)
	if reNsisNamed.MatchString(exe) {
		return "nsis" // they accept /S like NSIS
	}
	if reUninstExe.MatchString(exe) && isNSIS(exe) {
		return "nsis"
	}
	return "other"
}

// CanQuiet: the program can be uninstalled without its windows.
func CanQuiet(p Program) bool {
	if p.Quiet != "" {
		return true
	}
	switch p.Kind {
	case "msi", "inno", "nsis", "winget", "burn", "chromium", "squirrel", "store", "package":
		return true
	}
	return false
}

// UninstallCommand is the command to run and whether it is the silent one.
func UninstallCommand(p Program, quiet bool) (string, bool) {
	if p.Kind == "msi" && p.MSICode != "" {
		if quiet {
			return "msiexec.exe /x " + p.MSICode + " /qn /norestart", true
		}
		return "msiexec.exe /x " + p.MSICode, false
	}
	base := strings.TrimSpace(p.Uninstall)
	if quiet && p.Quiet != "" {
		return strings.TrimSpace(p.Quiet), true
	}
	if base == "" {
		return "", false
	}
	if sw, ok := silent[p.Kind]; ok && quiet {
		return base + " " + sw, true
	}
	if quiet && p.Kind == "winget" && !strings.Contains(strings.ToLower(base), "--silent") {
		return base + " --silent", true
	}
	return base, false
}

func fmtDate(s string) string {
	if reDate8.MatchString(s) {
		return s[:4] + "-" + s[4:6] + "-" + s[6:]
	}
	return ""
}

func baseName(p string) string {
	p = strings.TrimRight(p, `\/`)
	if i := strings.LastIndexAny(p, `\/`); i >= 0 {
		return p[i+1:]
	}
	return p
}

func dirName(p string) string {
	if i := strings.LastIndexAny(p, `\/`); i > 0 {
		return p[:i]
	}
	return ""
}

// inferLocation: the program's folder when the entry doesn't say, from its
// icon or uninstaller — never the vendor's folder, Windows' or a protected
// one.
func inferLocation(p Program, sys System, r *rules) string {
	icon := p.Icon
	if reIconIdx.MatchString(icon) {
		icon = icon[:strings.LastIndex(icon, ",")]
	}
	win := sys.Norm(sys.Known()["Windows"])
	wingetPkgs := sys.Norm(winJoin(sys.Known()["LocalAppData"], "Microsoft", "WinGet", "Packages"))
	pubFirst := NormName(strings.SplitN(p.Publisher, " ", 2)[0])
	pub := NormName(rePubSuffix.ReplaceAllString(p.Publisher, ""))
	for _, cand := range []string{ExeFromCommand(icon, sys), ExeFromCommand(p.Uninstall, sys)} {
		if cand == "" || !sys.IsAbs(cand) {
			continue
		}
		d := sys.Norm(dirName(cand))
		if d == "" || r.protected[d] || (win != "" && within(d, win, sys)) || reBadLoc.MatchString(d) {
			continue
		}
		base := NormName(baseName(d))
		if base != "" && (base == pub || base == pubFirst || (pub != "" && strings.HasPrefix(pub, base) && len(base) >= 3)) {
			continue
		}
		forbidden := false
		for f := range r.forbidden {
			if within(d, f, sys) && !within(d, wingetPkgs, sys) {
				forbidden = true
				break
			}
		}
		if forbidden {
			continue
		}
		if sys.IsDir(dirName(cand)) {
			return dirName(cand)
		}
	}
	return ""
}

// ProgramFromEntry turns an Uninstall key into a program, or false for
// entries that aren't programs (system components, updates, children).
func ProgramFromEntry(e UninstallEntry, sys System, r *rules, msiLocation func(code string) string) (Program, bool) {
	v := e.Vals
	name := strings.TrimSpace(v["DisplayName"])
	if name == "" || v["SystemComponent"] == "1" || v["ParentKeyName"] != "" {
		return Program{}, false
	}
	switch v["ReleaseType"] {
	case "Update", "Hotfix", "Security Update":
		return Program{}, false
	}
	arch := "Current user"
	if e.Hive == "HKLM" {
		arch = "64-bit"
		if e.View == V32 {
			arch = "32-bit"
		}
	}
	p := Program{
		ID: fmt.Sprintf("%s|%d|%s", e.Hive, e.View, e.KeyName), Source: SourceWin32, KeyName: e.KeyName,
		Key:  RegRef{Hive: e.Hive, Path: e.Path, View: e.View}.String(),
		Name: name, Version: strings.TrimSpace(v["DisplayVersion"]), Publisher: strings.TrimSpace(v["Publisher"]),
		Location:  strings.Trim(strings.TrimSpace(v["InstallLocation"]), `"`),
		Uninstall: v["UninstallString"], Quiet: v["QuietUninstallString"],
		Icon: strings.Trim(strings.TrimSpace(v["DisplayIcon"]), `"`), User: e.Hive == "HKCU",
		Date: fmtDate(v["InstallDate"]), URL: v["URLInfoAbout"], NoRemove: v["NoRemove"] == "1", Arch: arch,
	}
	if p.URL == "" {
		p.URL = v["HelpLink"]
	}
	if n, err := strconv.ParseInt(v["EstimatedSize"], 10, 64); err == nil {
		p.Size = n * 1024
	}
	wi := v["WindowsInstaller"] == "1"
	lowU := strings.ToLower(p.Uninstall)
	if reGUIDKey.MatchString(e.KeyName) && (wi || strings.Contains(lowU, "msiexec")) {
		p.MSICode = strings.ToUpper(e.KeyName)
	} else if strings.Contains(lowU, "msiexec") {
		if m := reGUIDIn.FindString(p.Uninstall); m != "" {
			p.MSICode = strings.ToUpper(m)
		}
	}
	p.Kind = DetectKind(p.Uninstall, e.KeyName, wi, sys)
	if p.Location == "" && p.MSICode != "" && msiLocation != nil {
		p.Location = strings.Trim(msiLocation(p.MSICode), `"`)
	}
	if p.Location == "" {
		p.Location = inferLocation(p, sys, r)
		p.LocationInferred = p.Location != ""
	}
	if p.Location != "" && r.protected[sys.Norm(p.Location)] {
		p.Location = "" // "C:\Program Files" is not the program's folder
	}
	exe := ExeFromCommand(p.Uninstall, sys)
	p.Broken = p.Uninstall != "" && p.Kind != "msi" && p.Kind != "winget" && exe != "" && sys.IsAbs(exe) && !sys.Lexists(exe)
	p.Orphan = p.Location != "" && !sys.IsDir(p.Location)
	p.NoUninstaller = p.Uninstall == "" && p.MSICode == ""
	p.Protected = ClassifyProgram(p.Name, p.Publisher)
	p.KindLabel = KindLabel[p.Kind]
	p.CanQuiet = CanQuiet(p)
	return p, true
}

// Win32Programs lists the programs of the Uninstall keys; an entry seen
// through both registry views is listed once.
func Win32Programs(sys System, msiLocation func(string) string) []Program {
	r := newRules(sys)
	seen := map[string]bool{}
	var out []Program
	for _, e := range sys.UninstallEntries() {
		p, ok := ProgramFromEntry(e, sys, r, msiLocation)
		if !ok {
			continue
		}
		id := strings.ToLower(p.Name) + "|" + strings.ToLower(p.Version) + "|" + strconv.FormatBool(p.User)
		if seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, p)
	}
	SortPrograms(out)
	return out
}

// SortPrograms sorts by name.
func SortPrograms(ps []Program) {
	sort.SliceStable(ps, func(i, j int) bool { return strings.ToLower(ps[i].Name) < strings.ToLower(ps[j].Name) })
}

// StoreEssential are Store packages Windows needs: never removed.
var StoreEssential = toSet("Microsoft.WindowsStore Microsoft.DesktopAppInstaller Microsoft.StorePurchaseApp " +
	"Microsoft.SecHealthUI Microsoft.WindowsAppRuntime Microsoft.Winget.Source Microsoft.Services.Store.Engagement " +
	"Microsoft.WidgetsPlatformRuntime Microsoft.WebMediaExtensions Microsoft.HEIFImageExtension " +
	"Microsoft.VP9VideoExtensions Microsoft.WebpImageExtension Microsoft.HEVCVideoExtension Microsoft.AV1VideoExtension " +
	"Microsoft.RawImageExtension Microsoft.MPEG2VideoExtension MicrosoftWindows.Client.WebExperience " +
	"Microsoft.ApplicationCompatibilityEnhancements")

var camelSplit = regexp.MustCompile(`([a-z])([A-Z])`)

// PrettyPackageName: "Microsoft.WindowsNotepad" → "Windows Notepad".
func PrettyPackageName(n string) string {
	if i := strings.LastIndex(n, "."); i >= 0 {
		n = n[i+1:]
	}
	return camelSplit.ReplaceAllString(n, "$1 $2")
}

// StoreProgram is a Store package as a program.
func StoreProgram(name, full, family, version, location, display, publisher, date string) Program {
	if display == "" {
		display = PrettyPackageName(name)
	}
	p := Program{ID: "store|" + full, Source: SourceStore, KeyName: full, Name: display, Version: version, Publisher: publisher,
		Location: location, User: true, Kind: "store", KindLabel: KindLabel["store"], Package: full, Family: family,
		PackageName: name, CanQuiet: true, Date: date}
	if StoreEssential[name] {
		p.Protected = &ProgramProtection{Category: "windows", Label: "Essential part of Windows", NoForce: true,
			ScanLevelMax: LevelSafe, Blocked: true}
	} else if pr := ClassifyProgram(p.Name, p.Publisher); pr != nil && pr.Category != "microsoft" && pr.Category != "windows" {
		p.Protected = pr // Microsoft's own Store apps can be removed safely
	}
	return p
}
