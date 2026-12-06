package remover

import (
	"path/filepath"
	"regexp"
	"strings"
)

// Hard safety rules (StellarHub's safety.py): nothing is removed without
// going through here. When in doubt, block: a leftover that stays is an
// annoyance, a system file that goes is a broken PC.

var sharedOnEveryDrive = []string{"Program Files", "Program Files (x86)", `Program Files\Common Files`,
	"Games", "SteamLibrary", "XboxGames", "Epic Games", "Riot Games", "GOG Games",
	"Program Files (Arm)", "Programs", "Apps", "Software", "Tools"}

var systemOnEveryDrive = []string{"$Recycle.Bin", "System Volume Information", "WindowsApps", "$WinREAgent", "Recovery",
	`Program Files\WindowsApps`, `Program Files\ModifiableWindowsApps`}

func join(base string, parts ...string) string {
	if base == "" {
		return ""
	}
	return filepath.Join(append([]string{base}, parts...)...)
}

// winJoin joins with backslashes whatever the platform (tests run the
// Windows rules on Linux).
func winJoin(base string, parts ...string) string {
	if base == "" {
		return ""
	}
	return strings.TrimRight(base, `\`) + `\` + strings.Join(parts, `\`)
}

func (r *rules) normSet(items []string) map[string]bool {
	out := map[string]bool{}
	for _, p := range items {
		if p == "" {
			continue
		}
		for _, f := range r.sys.Forms(r.sys.Norm(p)) {
			out[f] = true
		}
	}
	return out
}

// rules are the protected folders of this PC, worked out once per scan.
type rules struct {
	sys        System
	protected  map[string]bool // never removed, nor anything holding them
	forbidden  map[string]bool // nothing inside is touched…
	exceptions map[string]bool // …except in these
	personal   map[string]bool
	desktops   map[string]bool
}

func newRules(sys System) *rules {
	r := &rules{sys: sys}
	k := sys.Known()
	if sys.Windows() {
		r.windows(k)
	} else {
		r.linux(k)
	}
	for _, p := range sys.SelfPaths() {
		for _, f := range sys.Forms(sys.Norm(p)) {
			r.protected[f] = true
			r.forbidden[f] = true
		}
	}
	return r
}

func (r *rules) windows(k map[string]string) {
	j := winJoin
	pf, pf86, cf, cf86 := k["ProgramFiles"], k["ProgramFilesX86"], k["ProgramFilesCommon"], k["ProgramFilesCommonX86"]
	local, roam, pd, prof := k["LocalAppData"], k["RoamingAppData"], k["ProgramData"], k["Profile"]
	prot := []string{k["SystemDrive"], k["Windows"], pf, pf86, cf, cf86, pd, prof, local, roam, k["LocalAppDataLow"],
		k["Desktop"], k["Documents"], k["Downloads"], k["Music"], k["Pictures"], k["Videos"], k["SavedGames"], k["OneDrive"],
		k["Public"], k["PublicDesktop"], k["StartMenu"], k["CommonStartMenu"], k["Programs"], k["CommonPrograms"],
		k["Startup"], k["CommonStartup"], k["Temp"], k["UserProgramFiles"],
		j(prof, "AppData"), j(local, "Programs"), j(local, "Temp"), j(local, "Microsoft", "WinGet", "Packages"),
		j(cf, "VST3"), j(cf, "VST2"), j(cf, "VST"), j(cf, "CLAP"), j(cf, "Avid"), j(cf, "Avid", "Audio"),
		j(cf, "Avid", "Audio", "Plug-Ins"), j(pf, "VSTPlugins"), j(pf, "Steinberg"), j(pf, "Steinberg", "VSTPlugins"),
		j(pf, "Common Files", "Steinberg"), j(pf86, "VSTPlugins"), j(pf86, "Steinberg", "VSTPlugins"), j(cf86, "VST3")}
	if prof != "" {
		prot = append(prot, filepath.Dir(strings.ReplaceAll(prof, `\`, "/")))
		if i := strings.LastIndex(prof, `\`); i > 0 {
			prot = append(prot, prof[:i])
		}
		for _, n := range []string{"Desktop", "Documents", "Downloads", "Music", "Pictures", "Videos", "Saved Games",
			"Contacts", "Favorites", "Links", "Searches", "OneDrive"} {
			prot = append(prot, j(prof, n))
		}
	}
	for c := 'A'; c <= 'Z'; c++ {
		prot = append(prot, string(c)+`:\`)
	}
	for _, d := range r.sys.Drives() {
		for _, n := range sharedOnEveryDrive {
			prot = append(prot, j(d, n))
		}
	}
	r.protected = r.normSet(prot)
	sysd := k["SystemDrive"]
	if sysd == "" {
		sysd = `C:\`
	}
	var users string
	if i := strings.LastIndex(prof, `\`); i > 0 {
		users = prof[:i]
	}
	forb := []string{k["Windows"], j(pf, "WindowsApps"), j(pf, "Windows Defender"), j(pf, "Windows Defender Advanced Threat Protection"),
		j(pf, "Windows NT"), j(pf, "Windows Mail"), j(pf, "Windows Media Player"), j(pf, "Windows Photo Viewer"),
		j(pf, "Windows Sidebar"), j(pf, "Windows Security"), j(pf, "Internet Explorer"), j(pf, "ModifiableWindowsApps"),
		j(pf86, "Windows Defender"), j(pf86, "Windows NT"), j(pf86, "Windows Mail"), j(pf86, "Windows Media Player"),
		j(pf86, "Windows Photo Viewer"), j(pf86, "Windows Sidebar"), j(pf86, "Internet Explorer"),
		j(pf, "dotnet"), j(pf86, "dotnet"), j(pf, "Windows Kits"), j(pf86, "Windows Kits"),
		j(cf, "microsoft shared"), j(cf, "System"), j(cf, "Services"),
		j(cf86, "microsoft shared"), j(cf86, "System"), j(cf86, "Services"),
		j(pd, "Microsoft"), j(pd, "Package Cache"), j(pd, "Packages"),
		j(local, "Microsoft"), j(roam, "Microsoft"), j(local, "Packages"), j(local, "Windows"),
		j(users, "Default"), j(users, "All Users"), j(users, "Default User"),
		j(sysd, "System Volume Information"), j(sysd, "$Recycle.Bin"), j(sysd, "Recovery"), j(sysd, "Boot"),
		j(sysd, "PerfLogs"), j(sysd, "$WinREAgent"), j(sysd, "Config.Msi")}
	for _, d := range r.sys.Drives() {
		for _, n := range systemOnEveryDrive {
			forb = append(forb, j(d, n))
		}
	}
	r.forbidden = r.normSet(forb)
	r.exceptions = r.normSet([]string{k["Programs"], k["CommonPrograms"], k["Startup"], k["CommonStartup"],
		j(local, "Microsoft", "WinGet", "Packages"), j(roam, "Microsoft", "Internet Explorer", "Quick Launch")})
	pers := []string{k["Documents"], k["Pictures"], k["Music"], k["Videos"], k["Downloads"], k["OneDrive"], k["SavedGames"]}
	for _, n := range []string{"Documents", "Pictures", "Music", "Videos", "Downloads", "OneDrive", "Saved Games"} {
		pers = append(pers, j(prof, n))
	}
	r.personal = r.normSet(pers)
	r.desktops = r.normSet([]string{k["Desktop"], j(prof, "Desktop")})
}

// linux: the same rules for a Linux home. System folders are the package
// manager's; the remover only looks in the home folder and /opt.
func (r *rules) linux(k map[string]string) {
	home := k["Home"]
	prot := []string{"/", "/home", "/opt", "/usr", "/usr/local", "/usr/local/bin", "/tmp", "/var", "/var/tmp", "/root", home,
		k["Config"], k["Data"], k["Cache"], k["State"], k["Desktop"], k["Documents"], k["Downloads"], k["Music"],
		k["Pictures"], k["Videos"], k["Public"], k["Templates"], k["Applications"], k["Autostart"], k["SystemdUser"],
		join(home, ".local"), join(home, ".local", "bin"), join(home, ".local", "lib"), join(home, ".var"), join(home, ".var", "app"),
		join(k["Data"], "icons"), join(k["Data"], "fonts"), join(k["Data"], "flatpak"), join(home, "snap"),
		join(k["Config"], "systemd")}
	r.protected = r.normSet(prot)
	r.forbidden = r.normSet([]string{"/usr", "/etc", "/bin", "/sbin", "/lib", "/lib32", "/lib64", "/boot", "/sys", "/proc",
		"/dev", "/var", "/snap", "/run", "/srv", "/root",
		join(home, ".ssh"), join(home, ".gnupg"), join(home, ".pki"), join(k["Data"], "keyrings"), join(k["Data"], "Trash"),
		join(k["Config"], "dconf"), join(k["Data"], "flatpak"), join(home, ".local", "bin")})
	r.exceptions = map[string]bool{}
	r.personal = r.normSet([]string{k["Documents"], k["Pictures"], k["Music"], k["Videos"], k["Downloads"], k["Public"], k["Templates"]})
	r.desktops = r.normSet([]string{k["Desktop"]})
}

// Context decides whether something may be removed when cleaning up one
// program (StellarHub's safety.Context).
type Context struct {
	r          *rules
	sharedDLLs map[string]int
	targetLoc  string
	others     [][2]string // normalized folder, name
}

func newContext(r *rules, target *Program, programs []Program) *Context {
	c := &Context{r: r, sharedDLLs: map[string]int{}}
	sys := r.sys
	for _, d := range sys.SharedDLLs() {
		n := sys.Norm(d.Name)
		if d.Count > c.sharedDLLs[n] {
			c.sharedDLLs[n] = d.Count
		}
	}
	if target != nil {
		if t := sys.Norm(target.Location); t != "" && !r.protected[t] {
			c.targetLoc = t
		}
	}
	for _, p := range programs {
		if target != nil && p.ID == target.ID {
			continue
		}
		loc := sys.Norm(p.Location)
		if loc != "" && !r.protected[loc] && sys.IsAbs(loc) {
			c.others = append(c.others, [2]string{loc, p.Name})
		}
	}
	return c
}

// CheckPath says why a path can't be removed ("" if it can) and whether it
// is the user's own data. Every spelling of the path is checked.
func (c *Context) CheckPath(path string) (string, bool) {
	sys := c.r.sys
	n := sys.Norm(path)
	forms := sys.Forms(n)
	if len(forms) == 0 {
		return "Drive root or invalid path", false
	}
	personal := false
	for _, f := range forms {
		why, pers := c.checkNorm(f, path)
		if why != "" {
			return why, false
		}
		personal = personal || pers
	}
	return "", personal
}

func (c *Context) checkNorm(n, path string) (string, bool) {
	sys := c.r.sys
	if n == "" || !sys.IsAbs(n) || len(n) <= 3 && sys.Windows() || n == "/" {
		return "Drive root or invalid path", false
	}
	w := func(a, b string) bool { return within(a, b, sys) }
	for p := range c.r.protected {
		if w(p, n) {
			if p == n {
				return "Protected system folder", false
			}
			return "Contains a protected system folder", false
		}
	}
	for f := range c.r.forbidden {
		if w(n, f) {
			exc := false
			for e := range c.r.exceptions {
				if w(n, e) {
					exc = true
					break
				}
			}
			if !exc {
				return "Protected system area", false
			}
		}
		if w(f, n) {
			return "Contains a protected system area", false
		}
	}
	for _, o := range c.others {
		if w(o[0], n) {
			return "Contains “" + o[1] + "”, which is still installed", false
		}
		if w(n, o[0]) && !(c.targetLoc != "" && w(c.targetLoc, o[0]) && w(n, c.targetLoc)) {
			return "Belongs to “" + o[1] + "”, which is still installed", false
		}
	}
	for dll, count := range c.sharedDLLs {
		if count > 1 && w(dll, n) {
			return "Contains files shared with other programs (SharedDLLs)", false
		}
	}
	personal := false
	for p := range c.r.personal {
		if w(n, p) {
			personal = true
			break
		}
	}
	if !personal {
		for d := range c.r.desktops {
			if w(n, d) && n != d && sys.IsDir(path) {
				personal = true
				break
			}
		}
	}
	return "", personal
}

// ---- registry ----------------------------------------------------------------

var swBlock = toSet("microsoft classes policies wow6432node clients registeredapplications odbc intel realtek amd khronos partner regex")
var swBlockMulti = map[string]bool{"nvidia corporation": true, "ati technologies": true}

var classesBlock = map[string]bool{}

func init() {
	for _, s := range strings.Split("*|directory|folder|drive|allfilesystemobjects|clsid|interface|typelib|appid|installer|"+
		"wow6432node|applications|systemfileassociations|mime|local settings|protocols|exefile|lnkfile|batfile|cmdfile|comfile|"+
		"dllfile|msi.package|unknown|http|https|ftp|mailto|file|network|drivefile|zapfile|inffile|regfile|txtfile|htmlfile|"+
		"jsfile|vbsfile|microsoft.powershellscript.1|progid", "|") {
		classesBlock[s] = true
	}
}

func blockedSW(s string) bool { return swBlock[s] || swBlockMulti[s] }

const cv = `software\\(?:wow6432node\\)?microsoft\\windows\\currentversion`

var (
	reRunVal       = regexp.MustCompile(`^` + cv + `\\(run|runonce|runonceex)$`)
	reApprovedVal  = regexp.MustCompile(`^` + cv + `\\explorer\\startupapproved\\[^\\]+$`)
	reSharedVal    = regexp.MustCompile(`^` + cv + `\\shareddlls$`)
	reOpenWithVal  = regexp.MustCompile(`^software\\classes\\\.[^\\]+\\openwithprogids$`)
	reAppsVal      = regexp.MustCompile(`^software\\classes\\applications\\[^\\]+$`)
	reRegApps      = regexp.MustCompile(`^software\\(wow6432node\\)?registeredapplications$`)
	reUninstKey    = regexp.MustCompile(`^` + cv + `\\(uninstall|app paths)\\[^\\]+$`)
	reInstUserData = regexp.MustCompile(`^` + cv + `\\installer\\userdata\\[^\\]+\\products\\[0-9a-f]{32}$`)
	reServiceKey   = regexp.MustCompile(`^system\\(currentcontrolset|controlset00\d)\\services\\[^\\]+$`)
	reGUID         = regexp.MustCompile(`^\{[0-9a-f-]{36}\}$`)
	rePacked       = regexp.MustCompile(`^[0-9a-f]{32}$`)
)

func canon(r RegRef) (string, string) {
	hive := strings.ToUpper(r.Hive)
	p := strings.Trim(strings.ToLower(r.Path), `\`)
	if hive == "HKU" {
		parts := strings.SplitN(p, `\`, 2)
		hive, p = "HKCU", ""
		if len(parts) > 1 {
			p = parts[1]
		}
	}
	if hive == "HKCR" {
		hive, p = "HKLM", `software\classes\`+p
	}
	return strings.ToLower(hive), p
}

// RegRule says why a registry key or value can't be removed ("" if it can).
func RegRule(r RegRef, sys System) string {
	hive, p := canon(r)
	var parts []string
	if p != "" {
		parts = strings.Split(p, `\`)
	}
	if r.Value != nil {
		switch {
		case reRunVal.MatchString(p), reApprovedVal.MatchString(p), reSharedVal.MatchString(p),
			reOpenWithVal.MatchString(p), reAppsVal.MatchString(p), reRegApps.MatchString(p):
			return ""
		case strings.HasPrefix(p, `software\`) && len(parts) >= 3 && !blockedSW(parts[1]):
			return ""
		}
		return "Value in a protected registry area"
	}
	if len(parts) < 2 {
		return "Registry root key"
	}
	if reUninstKey.MatchString(p) || reInstUserData.MatchString(p) {
		return ""
	}
	if hive == "hklm" && reServiceKey.MatchString(p) {
		return ServiceRule(parts[len(parts)-1], sys.ServiceInfo(parts[len(parts)-1]), sys)
	}
	if strings.HasPrefix(p, `software\classes\`) || strings.HasPrefix(p, `software\wow6432node\classes\`) {
		rest := strings.Split(strings.SplitN(p, `classes\`, 2)[1], `\`)
		head := rest[0]
		switch {
		case (head == "clsid" || head == "appid" || head == "typelib") && len(rest) == 2 && reGUID.MatchString(rest[1]):
			return ""
		case head == "installer" && len(rest) == 3 && (rest[1] == "products" || rest[1] == "features" || rest[1] == "upgradecodes") &&
			rePacked.MatchString(rest[2]):
			return ""
		case head == "applications" && len(rest) == 2 && strings.HasSuffix(rest[1], ".exe"):
			return ""
		case len(rest) == 1 && head != "" && !strings.HasPrefix(head, ".") && !classesBlock[head] &&
			!strings.HasPrefix(head, "windows.") && !strings.HasPrefix(head, "microsoft."):
			return ""
		}
		return "Protected registry area (Classes)"
	}
	if strings.HasPrefix(p, `software\`) {
		sub := parts[1]
		depth := len(parts)
		if sub == "wow6432node" {
			sub, depth = "", len(parts)-1
			if len(parts) > 2 {
				sub = parts[2]
			}
		}
		if sub == "" || blockedSW(sub) {
			return "Protected registry area"
		}
		if sub == "appdatalow" {
			if len(parts) >= 4 && parts[2] == "software" && !blockedSW(parts[3]) {
				return ""
			}
			return "Protected registry area"
		}
		if depth >= 2 {
			return ""
		}
	}
	return "Protected registry area"
}

var criticalSvc = toSet("wuauserv bits cryptsvc eventlog rpcss lsm winmgmt windefend mpssvc bfe dhcp dnscache netlogon " +
	"schedule plugplay power audiosrv audioendpointbuilder msiserver trustedinstaller wscsvc sense")

// ServiceRule says why a service can't be removed ("" if it can).
func ServiceRule(name string, info Service, sys System) string {
	if criticalSvc[strings.ToLower(name)] {
		return "Essential Windows service"
	}
	if !info.HasInfo {
		return "" // gone: its key is a leftover
	}
	if info.Type&0x0F != 0 {
		return "System driver: only its official uninstaller can remove it"
	}
	if info.Start <= 1 {
		return "Loads when Windows starts: removing it could stop Windows from booting"
	}
	img := ImagePath(info.Image, sys)
	if win := sys.Known()["Windows"]; img != "" && win != "" {
		for _, f := range sys.Forms(sys.Norm(img)) {
			for _, w := range sys.Forms(sys.Norm(win)) {
				if within(f, w, sys) {
					return "Service hosted in Windows"
				}
			}
		}
	}
	return ""
}

var exeInCmd = regexp.MustCompile(`(?i)^(.+?\.(exe|sys|dll))\b`)

// ImagePath is the program file of a service's command line.
func ImagePath(cmd string, sys System) string {
	cmd = strings.TrimSpace(expandEnv(cmd, sys))
	if strings.HasPrefix(strings.ToLower(cmd), `\systemroot\`) {
		win := sys.Known()["Windows"]
		if win == "" {
			win = `C:\Windows`
		}
		cmd = win + `\` + cmd[12:]
	}
	if strings.HasPrefix(cmd, `"`) {
		rest := cmd[1:]
		if i := strings.Index(rest, `"`); i >= 0 {
			return rest[:i]
		}
		return rest
	}
	if m := exeInCmd.FindStringSubmatch(cmd); m != nil {
		return m[1]
	}
	return strings.SplitN(cmd, " ", 2)[0]
}

// ExeFromCommand is the program a command line runs.
func ExeFromCommand(cmd string, sys System) string {
	cmd = strings.TrimSpace(expandEnv(cmd, sys))
	if cmd == "" {
		return ""
	}
	if strings.HasPrefix(cmd, `"`) {
		rest := cmd[1:]
		if i := strings.Index(rest, `"`); i >= 0 {
			return rest[:i]
		}
		return rest
	}
	if m := regexp.MustCompile(`(?i)^(.+?\.exe)\b`).FindStringSubmatch(cmd); m != nil {
		return m[1]
	}
	return strings.SplitN(cmd, " ", 2)[0]
}

var envVar = regexp.MustCompile(`%([^%]+)%`)

func expandEnv(s string, sys System) string {
	if !strings.Contains(s, "%") {
		return s
	}
	return envVar.ReplaceAllStringFunc(s, func(m string) string {
		if v := getenv(m[1 : len(m)-1]); v != "" {
			return v
		}
		return m
	})
}

// ---- programs --------------------------------------------------------------

var protectedPrograms = []struct {
	cat, label string
	re         *regexp.Regexp
}{
	{"security", "Antivirus / security", regexp.MustCompile(`kaspersky|avast|\bavg\b|norton|mcafee|\beset\b|bitdefender|malwarebytes|sophos|trend ?micro|panda dome|` +
		`avira|webroot|f-secure|comodo|zonealarm|windows defender|microsoft defender|360 total security|gdata|g data`)},
	{"runtime", "Shared component (other programs depend on it)", regexp.MustCompile(`visual c\+\+|\.net (runtime|framework|desktop runtime)|desktop runtime|asp\.net|directx|webview2|` +
		`microsoft windows desktop runtime|vcredist|redistributable|java\(tm\)|java \d+|openjdk|python launcher|` +
		`microsoft gameinput|windows sdk|windows software development kit|universal crt|msvc|xna framework|` +
		`physx|vulkan runtime|openal|microsoft update health|windows pc health|application compatibility`)},
	{"driver", "Driver or hardware software", regexp.MustCompile(`driver|controlador|chipset|nvidia|realtek|intel\(r\)|intel .*(management|serial|graphics|wireless|` +
		`bluetooth|rapid)|amd (chipset|software|radeon)|radeon|thunderbolt|bluetooth|touchpad|synaptics|elan |` +
		`dolby|asio|framework service|armoury|aura (service|lighting)|rog live|asus .*service|logitech g hub|` +
		`razer synapse|icue|wintun|tap-windows|npcap|winpcap|usb|vbcable|vb-audio|virtual audio`)},
	{"network", "Network / VPN (installs network drivers)", regexp.MustCompile(`\bvpn\b|wireguard|openvpn|zerotier|tailscale|hamachi`)},
	{"windows", "Windows component", regexp.MustCompile(`^microsoft edge|^microsoft onedrive|^windows |^microsoft windows|^update for|^security update|` +
		`^microsoft 365|^microsoft office|^office 16|click-to-run|^copilot$|^microsoft teams`)},
}

// ClassifyProgram says why a program needs care, or nil.
func ClassifyProgram(name, publisher string) *ProgramProtection {
	text := strings.ToLower(name + " | " + publisher)
	for _, c := range protectedPrograms {
		if c.re.MatchString(text) {
			max := LevelModerate
			if c.cat == "security" || c.cat == "windows" || c.cat == "runtime" {
				max = LevelSafe
			}
			return &ProgramProtection{Category: c.cat, Label: c.label, NoForce: true, ScanLevelMax: max}
		}
	}
	if strings.Contains(strings.ToLower(publisher), "microsoft") {
		return &ProgramProtection{Category: "microsoft", Label: "Microsoft software", ScanLevelMax: LevelModerate}
	}
	return nil
}
