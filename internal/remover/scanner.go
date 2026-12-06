package remover

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

// ProgramProtection is why a program needs care.
type ProgramProtection = core.ProgramProtection

var getenv = os.Getenv

// Groups the review shows (StellarHub's).
const (
	GroupFiles    = "Files and folders"
	GroupRegistry = "Registry"
	GroupServices = "Services and tasks"
	GroupStartup  = "Startup"
	GroupShortcut = "Shortcuts"
	GroupBlocked  = "Blocked for safety"
	GroupPersonal = "Personal data"
)

func groupOf(kind string) string {
	switch kind {
	case "folder", "file":
		return GroupFiles
	case "regkey", "regvalue", "envpath":
		return GroupRegistry
	case "service", "task", "fwrule":
		return GroupServices
	}
	return "Other"
}

type found struct {
	kind, target, display, group string
	score                        int
	reasons                      []string
	isLocation, isUninstallKey   bool
	fwData                       string
	svc                          *Service
	covered                      bool
}

// scanner looks for one program's leftovers (StellarHub's Scanner).
type scanner struct {
	sys        System
	p          Program
	all        []Program
	level      string
	id         *Identity
	r          *rules
	ctx        *Context
	items      map[string]*found
	order      []string
	progress   func(float64, string)
	still      bool
	vendorDirs map[string]bool
	exclusions []string
}

func newScanner(sys System, p Program, all []Program, level string, still *bool, progress func(float64, string)) *scanner {
	if p.Protected != nil && p.Protected.ScanLevelMax != "" && levelIndex(level) > levelIndex(p.Protected.ScanLevelMax) {
		level = p.Protected.ScanLevelMax
	}
	if _, ok := levelMin[level]; !ok {
		level = LevelModerate
	}
	r := newRules(sys)
	s := &scanner{sys: sys, p: p, all: all, level: level, r: r, items: map[string]*found{}, vendorDirs: map[string]bool{}}
	s.id = newIdentity(p, all, sys, r.protected)
	s.ctx = newContext(r, &p, all)
	s.progress = progress
	if s.progress == nil {
		s.progress = func(float64, string) {}
	}
	if still != nil {
		s.still = *still
	} else if p.Source == SourceWin32 && p.Key != "" {
		if ref, err := ParseRegRef(p.Key); err == nil {
			s.still = sys.KeyExists(ref)
		}
	}
	return s
}

func (s *scanner) add(kind, target string, score int, reason string, opt ...func(*found)) {
	if score < levelMin[LevelAdvanced] {
		return
	}
	display := target
	if kind == "folder" || kind == "file" {
		target = s.sys.Clean(target)
		display = target
	}
	k := kind + ":" + strings.ToLower(target)
	if it, ok := s.items[k]; ok {
		if score > it.score {
			it.score = score
		}
		if !contains(it.reasons, reason) {
			it.reasons = append(it.reasons, reason)
		}
		return
	}
	f := &found{kind: kind, target: target, display: display, score: score, reasons: []string{reason}}
	for _, o := range opt {
		o(f)
	}
	s.items[k] = f
	s.order = append(s.order, k)
}

func withGroup(g string) func(*found) { return func(f *found) { f.group = g } }
func withDisplay(d string) func(*found) {
	return func(f *found) {
		if d != "" {
			f.display = d
		}
	}
}

// ---- files --------------------------------------------------------------------

func (s *scanner) scanDir(root string, vendorDepth bool, label string, bonus int) {
	if root == "" || !s.sys.IsDir(root) {
		return
	}
	if label != "" {
		label = " · " + label
	}
	for _, e := range s.sys.ReadDir(root) {
		m, ok := s.id.Match(e.Name, false)
		if ok && bonus > 0 && m.Pts >= 70 {
			m.Pts = min(m.Pts+bonus, 95)
		}
		switch {
		case ok:
			s.add(kindOf(e.Dir), e.Path, m.Pts, "Name matches ("+m.Why+")"+label)
		case e.Dir && vendorDepth && s.id.IsVendor(e.Name):
			s.vendorDirs[e.Path] = true
			for _, e2 := range s.sys.ReadDir(e.Path) {
				if m2, ok := s.id.Match(e2.Name, true); ok {
					s.add(kindOf(e2.Dir), e2.Path, m2.Pts, "Inside the vendor’s folder ("+m2.Why+")"+label)
				}
			}
		}
	}
}

func kindOf(dir bool) string {
	if dir {
		return "folder"
	}
	return "file"
}

func (s *scanner) scanFiles() {
	k := s.sys.Known()
	for _, loc := range s.id.locationPaths {
		if !s.sys.Lexists(loc) {
			continue
		}
		mark := func(f *found) { f.isLocation = true }
		switch {
		case s.id.vendorLocation != "":
			s.add("folder", loc, 90, "Product folder inside the vendor’s install folder", mark)
		case s.p.LocationInferred:
			s.add("folder", loc, 80, "Folder deduced from the icon or the uninstaller", mark)
		default:
			s.add("folder", loc, 100, "The program’s install folder", mark)
		}
	}
	if s.id.vendorLocation != "" {
		s.vendorDirs[s.id.vendorLocation] = true
	}
	if !s.sys.Windows() {
		s.scanLinuxFiles(k)
		return
	}
	// Inno Setup's uninstaller outside the folder.
	if u := ExeFromCommand(s.p.Uninstall, s.sys); u != "" && s.p.Kind == "inno" && s.sys.Lexists(u) {
		inside := false
		for _, l := range s.id.locations {
			if within(s.sys.Norm(u), l, s.sys) {
				inside = true
			}
		}
		if !inside {
			base := u[:len(u)-4]
			for _, f := range []string{u, base + ".dat", base + ".msg"} {
				if s.sys.Lexists(f) {
					s.add("file", f, 95, "The program’s uninstaller")
				}
			}
		}
	}
	pf, pf86, cf, cf86 := k["ProgramFiles"], k["ProgramFilesX86"], k["ProgramFilesCommon"], k["ProgramFilesCommonX86"]
	local := k["LocalAppData"]
	for _, r := range []string{pf, pf86, cf, cf86, k["ProgramData"], local, k["RoamingAppData"], k["LocalAppDataLow"],
		winJoin(local, "Programs"), k["UserProgramFiles"]} {
		s.scanDir(r, true, "", 0)
	}
	for _, r := range []string{winJoin(cf, "VST3"), winJoin(cf, "VST2"), winJoin(cf, "VST"), winJoin(cf, "CLAP"),
		winJoin(cf, "Avid", "Audio", "Plug-Ins"), winJoin(pf, "VSTPlugins"), winJoin(pf, "Steinberg", "VSTPlugins"),
		winJoin(pf86, "VSTPlugins"), winJoin(pf86, "Steinberg", "VSTPlugins"), winJoin(cf86, "VST3")} {
		s.scanDir(r, true, "audio plugin", 10)
	}
	s.scanDir(k["Temp"], false, "temp file", 0)
	for _, r := range []string{k["Documents"], k["SavedGames"]} {
		s.scanDir(r, true, "user data", 0)
	}
	if local != "" {
		wg := winJoin(local, "Microsoft", "WinGet", "Packages")
		kn := NormName(strings.Split(s.p.KeyName, "_")[0])
		for _, e := range s.sys.ReadDir(wg) {
			if kn != "" && NormName(strings.Split(e.Name, "_")[0]) == kn {
				s.add("folder", e.Path, 95, "The program’s WinGet package")
			}
		}
	}
	if s.p.Source == SourceStore && s.p.Family != "" && local != "" {
		if d := winJoin(local, "Packages", s.p.Family); s.sys.IsDir(d) {
			s.add("folder", d, 95, "Store app data")
		}
	}
}

// scanLinuxFiles: a Linux program's settings, data, caches and state in the
// home folder, Flatpak's per-app data, and /opt.
func (s *scanner) scanLinuxFiles(k map[string]string) {
	for _, r := range []string{k["Config"], k["Data"], k["Cache"], k["State"], k["Opt"], filepath.Join(k["Home"], ".var", "app")} {
		s.scanDir(r, true, "", 0)
	}
	// dot-folders in the home folder: ~/.vscode, ~/.mozilla…
	if home := k["Home"]; home != "" {
		for _, e := range s.sys.ReadDir(home) {
			if !strings.HasPrefix(e.Name, ".") || !e.Dir {
				continue
			}
			if m, ok := s.id.Match(strings.TrimPrefix(e.Name, "."), false); ok {
				s.add("folder", e.Path, m.Pts, "Name matches ("+m.Why+") · hidden folder in your home")
			}
		}
	}
	for _, r := range []string{k["Documents"]} {
		s.scanDir(r, true, "user data", 0)
	}
	// Autostart entries and systemd user units are files here.
	for _, d := range []struct{ dir, group, label string }{{k["Autostart"], GroupStartup, "starts with your session"},
		{k["SystemdUser"], GroupServices, "systemd user unit"}} {
		for _, e := range s.sys.ReadDir(d.dir) {
			if e.Dir {
				continue
			}
			score, why := 0, ""
			if exec, work := readDesktop(e.Path); strings.HasSuffix(e.Name, ".desktop") && (s.id.RefsLocation(exec) || s.id.RefsLocation(work)) {
				score, why = 95, "Runs the program"
			} else if m, ok := s.id.Match(e.Name, false); ok {
				score, why = m.Pts, "Name matches ("+m.Why+")"
			}
			if score > 0 {
				s.add("file", e.Path, score, why+" · "+d.label, withGroup(d.group))
			}
		}
	}
	// Flatpak: the application ID's data folder.
	if s.p.Manager == "flatpak" && s.p.PackageID != "" {
		if d := filepath.Join(k["Home"], ".var", "app", s.p.PackageID); s.sys.IsDir(d) {
			s.add("folder", d, 95, "The Flatpak app’s data")
		}
	}
	if s.p.Manager == "snap" && s.p.PackageID != "" {
		if d := filepath.Join(k["Home"], "snap", s.p.PackageID); s.sys.IsDir(d) {
			s.add("folder", d, 95, "The snap’s data")
		}
	}
}

func (s *scanner) scanShortcuts() {
	k := s.sys.Known()
	var roots []string
	if s.sys.Windows() {
		roots = []string{k["Programs"], k["CommonPrograms"]}
		for _, r := range roots {
			s.scanDir(r, true, "Start menu", 0)
		}
	}
	for _, sc := range s.sys.Shortcuts() {
		base := filepath.Base(strings.ReplaceAll(sc.Path, `\`, "/"))
		tgt := sc.Target
		low := strings.ToLower(tgt)
		switch {
		case s.id.RefsLocation(tgt) || s.id.RefsLocation(sc.WorkDir):
			s.add("file", sc.Path, 95, "Shortcut pointing to the program", withGroup(GroupShortcut))
		case tgt != "" && s.sys.IsAbs(tgt) && !s.sys.Lexists(tgt) && !strings.HasPrefix(low, "http") &&
			!strings.HasPrefix(low, "steam:") && !strings.HasPrefix(low, "com.epicgames"):
			if _, ok := s.id.Match(base, false); ok {
				s.add("file", sc.Path, 90, "Broken shortcut with the program’s name", withGroup(GroupShortcut))
			}
		default:
			if m, ok := s.id.Match(base, false); ok {
				s.add("file", sc.Path, m.Pts, "Shortcut with the program’s name ("+m.Why+")", withGroup(GroupShortcut))
			}
		}
	}
	// Start menu folders left with only the program's shortcuts.
	for _, r := range roots {
		for _, e := range s.sys.ReadDir(r) {
			if !e.Dir {
				continue
			}
			inner := s.filesUnder(e.Path)
			all := len(inner) > 0
			for _, x := range inner {
				if _, ok := s.items["file:"+strings.ToLower(s.sys.Clean(x))]; !ok {
					all = false
					break
				}
			}
			if all {
				s.add("folder", e.Path, 92, "Start menu folder with only the program’s shortcuts", withGroup(GroupShortcut))
			}
		}
	}
}

func (s *scanner) filesUnder(d string) []string {
	var out []string
	for _, e := range s.sys.ReadDir(d) {
		if e.Dir {
			out = append(out, s.filesUnder(e.Path)...)
		} else if !strings.EqualFold(e.Name, "desktop.ini") {
			out = append(out, e.Path)
		}
	}
	return out
}

// ---- registry -----------------------------------------------------------------

func (s *scanner) regAdd(ref RegRef, score int, reason, group string, opt ...func(*found)) {
	kind := "regkey"
	if ref.Value != nil {
		kind = "regvalue"
	}
	if group == "" {
		group = GroupRegistry
	}
	s.add(kind, ref.String(), score, reason, append([]func(*found){withDisplay(ref.Display()), withGroup(group)}, opt...)...)
}

func (s *scanner) scanRegistryNames() {
	for _, root := range []struct {
		hive, base string
		view       int
	}{{"HKCU", "Software", 0}, {"HKLM", "SOFTWARE", V64}, {"HKLM", "SOFTWARE", V32}, {"HKCU", `Software\AppDataLow\Software`, 0}} {
		for _, sub := range s.sys.Subkeys(RegRef{Hive: root.hive, Path: root.base, View: root.view}) {
			if m, ok := s.id.Match(sub, false); ok {
				s.regAdd(RegRef{Hive: root.hive, Path: root.base + `\` + sub, View: root.view}, m.Pts, "Key with the program’s name ("+m.Why+")", "")
				continue
			}
			if !s.id.IsVendor(sub) {
				continue
			}
			vend := RegRef{Hive: root.hive, Path: root.base + `\` + sub, View: root.view}
			children := s.sys.Subkeys(vend)
			hits := 0
			for _, s2 := range children {
				if m2, ok := s.id.Match(s2, true); ok {
					hits++
					s.regAdd(RegRef{Hive: root.hive, Path: vend.Path + `\` + s2, View: root.view}, m2.Pts,
						"Product key inside the vendor’s key ("+m2.Why+")", "")
				}
			}
			if len(children) > 0 && hits == len(children) && !s.sys.HasValues(vend) {
				s.regAdd(vend, 60, "Vendor key that would be left empty", "")
			}
		}
	}
}

func (s *scanner) scanRegistryRefs() {
	p := s.p
	if p.Key != "" {
		if ref, err := ParseRegRef(p.Key); err == nil && s.sys.KeyExists(ref) {
			s.add("regkey", ref.String(), 100, "The program’s uninstall entry", withDisplay(ref.Display()), withGroup(GroupRegistry),
				func(f *found) { f.isUninstallKey = true })
		}
	}
	others := map[string]bool{}
	for _, o := range s.all {
		if o.ID != p.ID {
			others[o.ID] = true
		}
	}
	for _, e := range s.sys.UninstallEntries() {
		id := fmt.Sprintf("%s|%d|%s", e.Hive, e.View, e.KeyName)
		if others[id] || id == p.ID {
			continue
		}
		for _, x := range []string{"InstallLocation", "UninstallString", "DisplayIcon"} {
			if s.id.RefsLocation(e.Vals[x]) {
				s.regAdd(RegRef{Hive: e.Hive, Path: e.Path, View: e.View}, 90, "Hidden uninstall entry pointing to the program", "")
				break
			}
		}
	}
	for _, a := range s.sys.AppPaths() {
		switch {
		case s.id.RefsLocation(a.Default) || s.id.RefsLocation(a.Extr):
			s.regAdd(RegRef{Hive: a.Hive, Path: a.Path, View: a.View}, 95, "Executable path registration (App Paths)", "")
		case s.id.exes[strings.ToLower(a.Sub)]:
			s.regAdd(RegRef{Hive: a.Hive, Path: a.Path, View: a.View}, 75, "App Paths entry with the executable’s name", "")
		}
	}
	approved := s.sys.StartupApproved()
	for _, rv := range s.sys.RunValues() {
		score := 0
		if s.id.RefsLocation(rv.Data) {
			score = 95
		} else if m, ok := s.id.Match(rv.Name, false); ok {
			score = m.Pts
		}
		if score < levelMin[LevelAdvanced] {
			continue
		}
		s.regAdd(Val(rv.Hive, rv.Base, rv.View, rv.Name), min(score, 95), "Starts with Windows", GroupStartup)
		for _, a := range approved[strings.ToLower(rv.Name)] {
			if a.Hive == rv.Hive {
				s.regAdd(Val(a.Hive, a.Base, 0, a.Name), min(score, 90), "The program’s startup state", GroupStartup)
			}
		}
	}
	win := s.sys.Known()["Windows"]
	for _, sv := range s.sys.Services() {
		score, why := 0, ""
		if s.id.RefsLocation(sv.Exe) || s.id.RefsLocation(sv.Image) {
			score, why = 95, "Service that runs one of the program’s files"
		} else {
			m, ok := s.id.Match(sv.Name, false)
			if !ok {
				m, ok = s.id.Match(sv.Display, false)
			}
			if ok && m.Pts >= 80 && !(win != "" && within(s.sys.Norm(sv.Exe), s.sys.Norm(win), s.sys)) {
				score, why = min(m.Pts, 85), "Service with the program’s name ("+m.Why+")"
			}
		}
		if score > 0 {
			sv := sv
			s.add("service", sv.Name, score, why, withDisplay("Service: "+sv.Display+" ("+sv.Name+")"),
				withGroup(GroupServices), func(f *found) { f.svc = &sv })
		}
	}
	for _, t := range s.sys.Tasks() {
		if strings.HasPrefix(strings.ToLower(t.Path), `\microsoft\`) {
			continue
		}
		score, why := 0, ""
		for _, c := range t.Commands {
			if s.id.RefsLocation(c[0]) || s.id.RefsLocation(c[1]) {
				score, why = 95, "Scheduled task that runs the program"
				break
			}
		}
		if score == 0 {
			name := strings.SplitN(strings.SplitN(t.Name, "_{", 2)[0], "-S-1-5", 2)[0]
			m, ok := s.id.Match(name, false)
			if !ok {
				continue
			}
			score, why = min(m.Pts, 85), "Task with the program’s name ("+m.Why+")"
		}
		s.add("task", t.Path, score, why, withDisplay("Task: "+t.Path), withGroup(GroupServices))
	}
	for _, d := range s.sys.SharedDLLs() {
		if s.id.RefsLocation(d.Name) && d.Count <= 1 {
			s.regAdd(Val("HKLM", d.Base, d.View, d.Name), 92, "Shared file counter (only this program uses it)", "")
		}
	}
	appRe := regexp.MustCompile(`\|App=([^|]+)`)
	nameRe := regexp.MustCompile(`\|Name=([^|]+)`)
	for _, fw := range s.sys.FirewallRules() {
		m := appRe.FindStringSubmatch(fw.Data)
		if m == nil || !s.id.RefsLocation(m[1]) {
			continue
		}
		disp := fw.Name
		if n := nameRe.FindStringSubmatch(fw.Data); n != nil {
			disp = n[1]
		}
		data := fw.Data
		s.add("fwrule", fw.Name, 95, "Firewall rule for the program", withDisplay("Firewall: "+disp), withGroup(GroupServices),
			func(f *found) { f.fwData = data })
	}
	for _, e := range s.sys.EnvPaths() {
		if s.id.RefsLocation(e.Entry) {
			label := "PATH (system): "
			if e.Scope == "user" {
				label = "PATH (user): "
			}
			s.add("envpath", e.Scope+"|"+e.Entry, 95, "PATH entry inside the program’s folder", withDisplay(label+e.Entry), withGroup(GroupRegistry))
		}
	}
	if code := p.MSICode; code != "" && !s.sys.MSIInstalled(code) {
		if packed := PackGUID(code); packed != "" {
			for _, ref := range []RegRef{
				{Hive: "HKLM", Path: `SOFTWARE\Classes\Installer\Products\` + packed},
				{Hive: "HKLM", Path: `SOFTWARE\Classes\Installer\Features\` + packed},
				{Hive: "HKCU", Path: `Software\Microsoft\Installer\Products\` + packed},
				{Hive: "HKLM", Path: `SOFTWARE\Microsoft\Windows\CurrentVersion\Installer\UserData\S-1-5-18\Products\` + packed, View: V64},
			} {
				if s.sys.KeyExists(ref) {
					s.regAdd(ref, 95, "Windows Installer registration of a product that is already uninstalled", "")
				}
			}
		}
	}
}

func (s *scanner) scanClasses() {
	if len(s.id.locations) == 0 {
		return
	}
	cl := s.sys.Classes()
	progids := map[string]bool{}
	for _, pi := range cl.ProgIDs {
		if s.id.RefsLocation(pi.Cmd) || s.id.RefsLocation(pi.Icon) {
			progids[strings.ToLower(pi.Sub)] = true
			s.regAdd(RegRef{Hive: pi.Hive, Path: pi.Base + `\` + pi.Sub}, 90, "File type registered by the program", "")
		}
	}
	for ha := range cl.Apps {
		if s.id.exes[ha[1]] {
			base := `Software\Classes`
			if ha[0] == "HKLM" {
				base = `SOFTWARE\Classes`
			}
			s.regAdd(RegRef{Hive: ha[0], Path: base + `\Applications\` + ha[1]}, 85, "App registration for “Open with”", "")
		}
	}
	for _, c := range cl.CLSIDs {
		if s.id.RefsLocation(c.Server) {
			s.regAdd(RegRef{Hive: c.Hive, Path: c.Path}, 92, "The program’s COM component", "")
		}
	}
	for _, o := range cl.OpenWith {
		if progids[strings.ToLower(o.Name)] {
			s.regAdd(Val(o.Hive, o.Base+`\`+o.Ext+`\OpenWithProgids`, 0, o.Name), 90, o.Ext+" file association", "")
		}
	}
}

// PackGUID is an MSI product code in the "packed" form Windows Installer
// keys use.
func PackGUID(code string) string {
	g := strings.ReplaceAll(strings.Trim(code, "{}"), "-", "")
	if len(g) != 32 {
		return ""
	}
	rev := func(s string) string {
		b := []byte(s)
		for i, j := 0, len(b)-1; i < j; i, j = i+1, j-1 {
			b[i], b[j] = b[j], b[i]
		}
		return string(b)
	}
	out := rev(g[0:8]) + rev(g[8:12]) + rev(g[12:16])
	rest := g[16:]
	for i := 0; i < 16; i += 2 {
		out += rev(rest[i : i+2])
	}
	return strings.ToUpper(out)
}

// ---- finish -------------------------------------------------------------------

func (s *scanner) isGameLibrary(d string) bool {
	for _, m := range []string{"steamapps", "SteamLibrary", ".egstore", "GOG Games"} {
		if s.sys.Lexists(filepath.Join(d, m)) || s.sys.Lexists(d+string(s.sys.Sep())+m) {
			return true
		}
	}
	for i, e := range s.sys.ReadDir(d) {
		if i >= 200 {
			break
		}
		if s.sys.Lexists(e.Path + string(s.sys.Sep()) + ".egstore") {
			return true
		}
	}
	return false
}

func (s *scanner) finish() []core.Leftover {
	minScore := levelMin[s.level]
	for vd := range s.vendorDirs {
		inner := s.sys.ReadDir(vd)
		all := len(inner) > 0
		for _, e := range inner {
			if _, ok1 := s.items["folder:"+strings.ToLower(s.sys.Clean(e.Path))]; ok1 {
				continue
			}
			if _, ok2 := s.items["file:"+strings.ToLower(s.sys.Clean(e.Path))]; ok2 {
				continue
			}
			all = false
			break
		}
		if all {
			s.add("folder", vd, 60, "Vendor folder that would be left empty")
		}
	}
	var items []*found
	for _, k := range s.order {
		items = append(items, s.items[k])
	}
	// Drop what is inside another item that is at least as sure.
	var folders, keys []*found
	for _, it := range items {
		switch it.kind {
		case "folder":
			folders = append(folders, it)
		case "regkey":
			keys = append(keys, it)
		}
	}
	sort.SliceStable(folders, func(i, j int) bool { return len(folders[i].target) < len(folders[j].target) })
	sort.SliceStable(keys, func(i, j int) bool { return len(keys[i].target) < len(keys[j].target) })
	for _, it := range items {
		switch it.kind {
		case "folder", "file":
			for _, par := range folders {
				if par != it && within(s.sys.Norm(it.target), s.sys.Norm(par.target), s.sys) && par.score >= it.score {
					it.covered = true
					break
				}
			}
		case "regkey", "regvalue":
			r, err := ParseRegRef(it.target)
			if err != nil {
				continue
			}
			for _, par := range keys {
				pr, err := ParseRegRef(par.target)
				if err != nil || par == it || pr.Hive != r.Hive || pr.View != r.View {
					continue
				}
				if strings.HasPrefix(strings.ToLower(r.Path)+`\`, strings.ToLower(pr.Path)+`\`) && par.score >= it.score &&
					(r.Value != nil || !strings.EqualFold(r.Path, pr.Path)) {
					it.covered = true
					break
				}
			}
		}
	}
	var out []core.Leftover
	n := 0
	for _, it := range items {
		if it.covered || it.score < minScore {
			continue
		}
		blocked, personal := "", false
		var size int64
		switch it.kind {
		case "folder", "file":
			if !s.sys.Lexists(it.target) {
				continue
			}
			blocked, personal = s.ctx.CheckPath(it.target)
			if s.excluded(it.target) {
				blocked = "In your exclusions"
			}
			if s.sys.IsLink(it.target) {
				it.reasons = append(it.reasons, "It is a link: only the link will be removed, not what it points to")
			}
			if blocked == "" && it.kind == "folder" && s.isGameLibrary(it.target) {
				personal = true
				it.reasons = append(it.reasons, "Contains a game library")
			}
			if blocked == "" {
				size = s.sys.Size(it.target)
			}
		case "regkey", "regvalue":
			if ref, err := ParseRegRef(it.target); err == nil {
				blocked = RegRule(ref, s.sys)
			}
		case "service":
			info := s.sys.ServiceInfo(it.target)
			if it.svc != nil && !info.HasInfo {
				info = *it.svc
				info.HasInfo = true
			}
			blocked = ServiceRule(it.target, info, s.sys)
		case "task":
			if strings.HasPrefix(strings.ToLower(it.target), `\microsoft\`) {
				blocked = "Microsoft task"
			}
		}
		installedPart := s.still && (it.isLocation || it.isUninstallKey)
		if installedPart {
			it.reasons = append(it.reasons, "The program is still installed: tick this only if you know it is broken")
		}
		if personal {
			it.reasons = append(it.reasons, "Contains your data (projects, presets, saves…)")
		}
		group := it.group
		if group == "" {
			group = groupOf(it.kind)
		}
		switch {
		case blocked != "":
			group = GroupBlocked
		case personal:
			group = GroupPersonal
		}
		level := LevelAdvanced
		for _, l := range LevelOrder {
			if it.score >= levelMin[l] {
				level = l
				break
			}
		}
		out = append(out, core.Leftover{ID: fmt.Sprintf("i%d", n), Kind: it.kind, Target: it.target, Display: it.display,
			Group: group, Score: it.score, Level: level, Reasons: it.reasons, Blocked: blocked, Personal: personal,
			Selected: blocked == "" && !personal && !installedPart && it.score >= Preselect, Size: size, FwData: it.fwData})
		n++
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if (a.Blocked != "") != (b.Blocked != "") {
			return a.Blocked == ""
		}
		if a.Score != b.Score {
			return a.Score > b.Score
		}
		return strings.ToLower(a.Display) < strings.ToLower(b.Display)
	})
	return out
}

func (s *scanner) excluded(target string) bool {
	n := s.sys.Norm(target)
	for _, x := range s.exclusions {
		for _, f := range s.sys.Forms(s.sys.Norm(x)) {
			if within(n, f, s.sys) {
				return true
			}
		}
	}
	return false
}

// ScanSteps are the steps of a search, in order (the review's checklist).
var ScanSteps = []string{"Files and folders", "Shortcuts", "Registry by name", "Services, tasks, startup and firewall",
	"File types and COM components"}

func (s *scanner) run() core.LeftoverScan {
	t0 := time.Now()
	steps := []struct {
		label string
		fn    func()
	}{{ScanSteps[0], s.scanFiles}, {ScanSteps[1], s.scanShortcuts}}
	if s.sys.Windows() {
		steps = append(steps, struct {
			label string
			fn    func()
		}{ScanSteps[2], s.scanRegistryNames})
	}
	steps = append(steps, struct {
		label string
		fn    func()
	}{ScanSteps[3], s.scanRegistryRefs})
	if s.level != LevelSafe && s.sys.Windows() {
		steps = append(steps, struct {
			label string
			fn    func()
		}{ScanSteps[4], s.scanClasses})
	}
	for i, st := range steps {
		s.progress(float64(i)/float64(len(steps)), st.label)
		func() {
			defer func() { _ = recover() }() // a failing step doesn't stop the search
			st.fn()
		}()
	}
	s.progress(0.97, "Applying safety rules")
	items := s.finish()
	s.progress(1, "Done")
	var total int64
	for _, it := range items {
		if it.Blocked == "" {
			total += it.Size
		}
	}
	return core.LeftoverScan{Program: s.p, Items: items, Level: s.level, StillInstalled: s.still, TotalSize: total, Elapsed: time.Since(t0)}
}
