//go:build windows

package remover

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// WinSys is the System of Windows: the registry, the file system and the
// known folders, with an index of the slow parts (services, tasks,
// classes…) built once and kept for ten minutes (StellarHub's index.py).
type WinSys struct {
	winPaths
	known map[string]string
	self  []string

	mu    sync.Mutex
	cache map[string]any
	built map[string]time.Time
}

const indexTTL = 10 * time.Minute

// NewSystem is this PC's System; self are ATLAS's own folders.
func NewSystem(self []string) System {
	w := &WinSys{self: self, cache: map[string]any{}, built: map[string]time.Time{}}
	w.winPaths = winPaths{getenv: os.Getenv, long: longName, short: shortName, real: finalPath}
	w.known = knownFolders()
	return w
}

func knownFolders() map[string]string {
	ids := map[string]*windows.KNOWNFOLDERID{
		"Desktop": windows.FOLDERID_Desktop, "Documents": windows.FOLDERID_Documents, "Downloads": windows.FOLDERID_Downloads,
		"Music": windows.FOLDERID_Music, "Pictures": windows.FOLDERID_Pictures, "Videos": windows.FOLDERID_Videos,
		"Profile": windows.FOLDERID_Profile, "LocalAppData": windows.FOLDERID_LocalAppData,
		"RoamingAppData": windows.FOLDERID_RoamingAppData, "LocalAppDataLow": windows.FOLDERID_LocalAppDataLow,
		"ProgramData": windows.FOLDERID_ProgramData, "ProgramFiles": windows.FOLDERID_ProgramFiles,
		"ProgramFilesX86": windows.FOLDERID_ProgramFilesX86, "ProgramFilesCommon": windows.FOLDERID_ProgramFilesCommon,
		"ProgramFilesCommonX86": windows.FOLDERID_ProgramFilesCommonX86, "UserProgramFiles": windows.FOLDERID_UserProgramFiles,
		"Windows": windows.FOLDERID_Windows, "StartMenu": windows.FOLDERID_StartMenu,
		"CommonStartMenu": windows.FOLDERID_CommonStartMenu, "Programs": windows.FOLDERID_Programs,
		"CommonPrograms": windows.FOLDERID_CommonPrograms, "Startup": windows.FOLDERID_Startup,
		"CommonStartup": windows.FOLDERID_CommonStartup, "PublicDesktop": windows.FOLDERID_PublicDesktop,
		"Public": windows.FOLDERID_Public, "SavedGames": windows.FOLDERID_SavedGames, "OneDrive": windows.FOLDERID_SkyDrive,
	}
	out := map[string]string{}
	for k, id := range ids {
		if p, err := windows.KnownFolderPath(id, 0); err == nil && p != "" {
			out[k] = p
		}
	}
	if t := os.TempDir(); t != "" {
		out["Temp"] = strings.TrimRight(t, `\`)
	}
	if out["OneDrive"] == "" && os.Getenv("OneDrive") != "" {
		out["OneDrive"] = os.Getenv("OneDrive")
	}
	sd := os.Getenv("SystemDrive")
	if sd == "" {
		sd = "C:"
	}
	out["SystemDrive"] = sd + `\`
	return out
}

func longName(p string) string {
	head, tail := p, ""
	for head != "" && strings.Contains(head, "~") {
		in, err := windows.UTF16PtrFromString(head)
		if err != nil {
			break
		}
		buf := make([]uint16, 1024)
		if n, err := windows.GetLongPathName(in, &buf[0], 1024); err == nil && n > 0 && n <= 1024 {
			return windows.UTF16ToString(buf[:n]) + tail
		}
		i := strings.LastIndex(head, `\`)
		if i <= 2 {
			break
		}
		head, tail = head[:i], head[i:]+tail
	}
	return p
}

func shortName(p string) string {
	in, err := windows.UTF16PtrFromString(p)
	if err != nil {
		return ""
	}
	buf := make([]uint16, 1024)
	n, err := windows.GetShortPathName(in, &buf[0], 1024)
	if err != nil || n == 0 || n > 1024 {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}

// finalPath is where a path really is (junctions, links, case), or "" when
// it doesn't exist. For a path that doesn't exist yet the existing part is
// resolved and the rest appended.
func finalPath(p string) string {
	tail := ""
	for {
		if r := openFinal(p); r != "" {
			return r + tail
		}
		i := strings.LastIndex(p, `\`)
		if i <= 2 {
			return ""
		}
		p, tail = p[:i], p[i:]+tail
	}
}

func openFinal(p string) string {
	in, err := windows.UTF16PtrFromString(p)
	if err != nil {
		return ""
	}
	h, err := windows.CreateFile(in, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, 1024)
	n, err := windows.GetFinalPathNameByHandle(h, &buf[0], 1024, 0)
	if err != nil || n == 0 || n > 1024 {
		return ""
	}
	s := windows.UTF16ToString(buf[:n])
	switch {
	case strings.HasPrefix(s, `\\?\UNC\`):
		s = `\\` + s[8:]
	case strings.HasPrefix(s, `\\?\`):
		s = s[4:]
	}
	return s
}

func (w *WinSys) Known() map[string]string { return w.known }

func (w *WinSys) Drives() []string {
	var out []string
	mask, _ := windows.GetLogicalDrives()
	for i := 0; i < 26; i++ {
		if mask&(1<<i) != 0 {
			d := string(rune('A'+i)) + `:\`
			if t := windows.GetDriveType(windows.StringToUTF16Ptr(d)); t == windows.DRIVE_FIXED {
				out = append(out, d)
			}
		}
	}
	return out
}

func (w *WinSys) ReadDir(dir string) []Entry {
	if dir == "" {
		return nil
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	out := make([]Entry, 0, len(ents))
	for _, e := range ents {
		p := filepath.Join(dir, e.Name())
		isDir := e.IsDir() || e.Type()&fs.ModeSymlink != 0 && w.IsDir(p)
		out = append(out, Entry{Name: e.Name(), Path: p, Dir: isDir})
	}
	return out
}

func attrs(p string) uint32 {
	in, err := windows.UTF16PtrFromString(p)
	if err != nil {
		return windows.INVALID_FILE_ATTRIBUTES
	}
	a, err := windows.GetFileAttributes(in)
	if err != nil {
		return windows.INVALID_FILE_ATTRIBUTES
	}
	return a
}

func (w *WinSys) Lexists(p string) bool {
	return p != "" && attrs(p) != windows.INVALID_FILE_ATTRIBUTES
}
func (w *WinSys) IsDir(p string) bool {
	a := attrs(p)
	return p != "" && a != windows.INVALID_FILE_ATTRIBUTES && a&windows.FILE_ATTRIBUTE_DIRECTORY != 0
}

// IsLink: a folder that is a reparse point (junction, mount point…) or a
// file that is a symbolic link. A compressed or OneDrive file holding its
// own data is not a link.
func (w *WinSys) IsLink(p string) bool {
	a := attrs(p)
	if a == windows.INVALID_FILE_ATTRIBUTES || a&windows.FILE_ATTRIBUTE_REPARSE_POINT == 0 {
		return false
	}
	if a&windows.FILE_ATTRIBUTE_DIRECTORY != 0 {
		return true
	}
	fi, err := os.Lstat(p)
	return err == nil && fi.Mode()&fs.ModeSymlink != 0
}

func (w *WinSys) Size(p string) int64 {
	if !w.IsDir(p) {
		if fi, err := os.Lstat(p); err == nil {
			return fi.Size()
		}
		return 0
	}
	if w.IsLink(p) {
		return 0
	}
	var total int64
	_ = filepath.WalkDir(p, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if path != p && d.IsDir() && attrs(path)&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			return filepath.SkipDir
		}
		if d.Type().IsRegular() {
			if fi, err := d.Info(); err == nil {
				total += fi.Size()
			}
		}
		return nil
	})
	return total
}

// ---- registry -----------------------------------------------------------------

func hiveKey(h string) registry.Key {
	switch h {
	case "HKLM":
		return registry.LOCAL_MACHINE
	case "HKCU":
		return registry.CURRENT_USER
	case "HKU":
		return registry.USERS
	case "HKCR":
		return registry.CLASSES_ROOT
	}
	return 0
}

func openKey(r RegRef) (registry.Key, error) {
	return registry.OpenKey(hiveKey(r.Hive), r.Path, registry.READ|uint32(r.View))
}

func subkeys(hive, path string, view int) []string {
	k, err := openKey(RegRef{Hive: hive, Path: path, View: view})
	if err != nil {
		return nil
	}
	defer k.Close()
	names, _ := k.ReadSubKeyNames(-1)
	return names
}

type regVal struct{ name, data string }

// regString reads any value as text (numbers in decimal, lists joined).
func regString(k registry.Key, name string) (string, bool) {
	_, typ, err := k.GetValue(name, nil)
	if err != nil {
		return "", false
	}
	switch typ {
	case registry.SZ, registry.EXPAND_SZ:
		s, _, err := k.GetStringValue(name)
		return s, err == nil
	case registry.DWORD, registry.QWORD:
		n, _, err := k.GetIntegerValue(name)
		return strconv.FormatUint(n, 10), err == nil
	case registry.MULTI_SZ:
		s, _, err := k.GetStringsValue(name)
		return strings.Join(s, " "), err == nil
	case registry.BINARY:
		b, _, err := k.GetBinaryValue(name)
		if err != nil {
			return "", false
		}
		if len(b) >= 2 && len(b)%2 == 0 { // often a UTF-16 string
			u := make([]uint16, len(b)/2)
			for i := range u {
				u[i] = uint16(b[2*i]) | uint16(b[2*i+1])<<8
			}
			return strings.TrimRight(string(utf16.Decode(u)), "\x00"), true
		}
		return "", true
	}
	return "", true
}

func values(hive, path string, view int) []regVal {
	k, err := openKey(RegRef{Hive: hive, Path: path, View: view})
	if err != nil {
		return nil
	}
	defer k.Close()
	names, _ := k.ReadValueNames(-1)
	out := make([]regVal, 0, len(names))
	for _, n := range names {
		s, _ := regString(k, n)
		out = append(out, regVal{n, s})
	}
	return out
}

func getValue(hive, path, name string, view int) string {
	k, err := openKey(RegRef{Hive: hive, Path: path, View: view})
	if err != nil {
		return ""
	}
	defer k.Close()
	s, _ := regString(k, name)
	return s
}

func (w *WinSys) Subkeys(r RegRef) []string { return subkeys(r.Hive, r.Path, r.View) }

func (w *WinSys) ValueNames(r RegRef) []string {
	var out []string
	for _, v := range values(r.Hive, r.Path, r.View) {
		out = append(out, v.name)
	}
	return out
}

func (w *WinSys) Value(r RegRef) string {
	if r.Value == nil {
		return ""
	}
	return getValue(r.Hive, r.Path, *r.Value, r.View)
}

func (w *WinSys) HasValues(r RegRef) bool {
	k, err := openKey(r)
	if err != nil {
		return false
	}
	defer k.Close()
	st, err := k.Stat()
	return err == nil && st.ValueCount > 0
}

func (w *WinSys) KeyExists(r RegRef) bool {
	k, err := openKey(r)
	if err != nil {
		return false
	}
	k.Close()
	return true
}

func (w *WinSys) ValueExists(r RegRef) bool {
	if r.Value == nil {
		return w.KeyExists(r)
	}
	k, err := openKey(r)
	if err != nil {
		return false
	}
	defer k.Close()
	_, _, err = k.GetValue(*r.Value, nil)
	return err == nil || err == registry.ErrShortBuffer
}

var (
	msi               = windows.NewLazySystemDLL("msi.dll")
	msiQueryProdState = msi.NewProc("MsiQueryProductStateW")
)

// MSIInstalled: Windows Installer still knows the product.
func (w *WinSys) MSIInstalled(code string) bool {
	if msiQueryProdState.Find() != nil {
		return true // can't tell: keep its registration
	}
	p, err := windows.UTF16PtrFromString(code)
	if err != nil {
		return true
	}
	r, _, _ := msiQueryProdState.Call(uintptr(unsafe.Pointer(p)))
	return int32(r) == 5 // INSTALLSTATE_DEFAULT
}

func (w *WinSys) SelfPaths() []string { return w.self }

func (w *WinSys) Invalidate() {
	w.mu.Lock()
	w.cache = map[string]any{}
	w.built = map[string]time.Time{}
	w.mu.Unlock()
}

func cached[T any](w *WinSys, name string, build func() T) T {
	w.mu.Lock()
	if v, ok := w.cache[name]; ok && time.Since(w.built[name]) < indexTTL {
		w.mu.Unlock()
		return v.(T)
	}
	w.mu.Unlock()
	v := build()
	w.mu.Lock()
	w.cache[name], w.built[name] = v, time.Now()
	w.mu.Unlock()
	return v
}

// ---- index ----------------------------------------------------------------------

var uninstallSources = []struct {
	hive string
	view int
}{{"HKLM", V64}, {"HKLM", V32}, {"HKCU", 0}}

func (w *WinSys) Services() []Service {
	return cached(w, "services", func() []Service {
		base := `SYSTEM\CurrentControlSet\Services`
		var out []Service
		for _, name := range subkeys("HKLM", base, 0) {
			k, err := openKey(RegRef{Hive: "HKLM", Path: base + `\` + name})
			if err != nil {
				continue
			}
			img, _ := regString(k, "ImagePath")
			if img == "" {
				k.Close()
				continue
			}
			disp, _ := regString(k, "DisplayName")
			if disp == "" || strings.HasPrefix(disp, "@") {
				disp = name
			}
			start, _ := regString(k, "Start")
			typ, _ := regString(k, "Type")
			k.Close()
			s, _ := strconv.Atoi(start)
			t, _ := strconv.Atoi(typ)
			out = append(out, Service{Name: name, Display: disp, Image: img, Exe: ImagePath(img, w), Start: s, Type: t, HasInfo: true})
		}
		return out
	})
}

func (w *WinSys) ServiceInfo(name string) Service {
	for _, s := range w.Services() {
		if strings.EqualFold(s.Name, name) {
			return s
		}
	}
	return Service{Name: name}
}

func hidden(cmd *exec.Cmd) *exec.Cmd {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	return cmd
}

func (w *WinSys) Tasks() []Task {
	return cached(w, "tasks", func() []Task {
		// Every task in one XML, in UTF-8 so names with accents come out right.
		out, err := hidden(exec.Command("cmd", "/d", "/c", "chcp 65001 >nul & schtasks /query /xml ONE")).Output()
		if err != nil {
			return nil
		}
		return ParseTaskDump(string(out), w.expand)
	})
}

func (w *WinSys) RunValues() []RunValue {
	return cached(w, "run", func() []RunValue {
		var out []RunValue
		for _, s := range []struct {
			hive string
			view int
		}{{"HKCU", 0}, {"HKLM", V64}, {"HKLM", V32}} {
			for _, sub := range []string{"Run", "RunOnce"} {
				base := `Software\Microsoft\Windows\CurrentVersion\` + sub
				for _, v := range values(s.hive, base, s.view) {
					out = append(out, RunValue{Hive: s.hive, Base: base, View: s.view, Name: v.name, Data: v.data})
				}
			}
		}
		return out
	})
}

func (w *WinSys) StartupApproved() map[string][]Approved {
	return cached(w, "approved", func() map[string][]Approved {
		out := map[string][]Approved{}
		for _, hive := range []string{"HKCU", "HKLM"} {
			for _, sa := range []string{"Run", "Run32", "StartupFolder"} {
				base := `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\` + sa
				for _, v := range values(hive, base, 0) {
					l := strings.ToLower(v.name)
					out[l] = append(out[l], Approved{Hive: hive, Base: base, Name: v.name})
				}
			}
		}
		return out
	})
}

func (w *WinSys) AppPaths() []AppPath {
	return cached(w, "apppaths", func() []AppPath {
		base := `SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths`
		var out []AppPath
		for _, s := range []struct {
			hive string
			view int
		}{{"HKLM", V64}, {"HKLM", V32}, {"HKCU", 0}} {
			for _, sub := range subkeys(s.hive, base, s.view) {
				p := base + `\` + sub
				out = append(out, AppPath{Hive: s.hive, View: s.view, Path: p, Sub: sub,
					Default: getValue(s.hive, p, "", s.view), Extr: getValue(s.hive, p, "Path", s.view)})
			}
		}
		return out
	})
}

func (w *WinSys) UninstallEntries() []UninstallEntry {
	return cached(w, "uninstall", func() []UninstallEntry {
		var out []UninstallEntry
		for _, s := range uninstallSources {
			for _, kn := range subkeys(s.hive, uninstallKey, s.view) {
				p := uninstallKey + `\` + kn
				vals := map[string]string{}
				for _, v := range values(s.hive, p, s.view) {
					vals[v.name] = v.data
				}
				out = append(out, UninstallEntry{Hive: s.hive, View: s.view, KeyName: kn, Path: p, Vals: vals})
			}
		}
		return out
	})
}

func (w *WinSys) SharedDLLs() []SharedDLL {
	return cached(w, "shareddlls", func() []SharedDLL {
		base := `SOFTWARE\Microsoft\Windows\CurrentVersion\SharedDLLs`
		var out []SharedDLL
		for _, view := range []int{V64, V32} {
			for _, v := range values("HKLM", base, view) {
				n, _ := strconv.Atoi(v.data)
				out = append(out, SharedDLL{View: view, Base: base, Name: v.name, Count: n})
			}
		}
		return out
	})
}

func (w *WinSys) FirewallRules() []FwRule {
	return cached(w, "firewall", func() []FwRule {
		var out []FwRule
		for _, v := range values("HKLM", `SYSTEM\CurrentControlSet\Services\SharedAccess\Parameters\FirewallPolicy\FirewallRules`, 0) {
			out = append(out, FwRule{Name: v.name, Data: v.data})
		}
		return out
	})
}

func (w *WinSys) EnvPaths() []EnvPath {
	return cached(w, "env", func() []EnvPath {
		var out []EnvPath
		for _, s := range []struct{ scope, hive, path string }{{"user", "HKCU", "Environment"},
			{"machine", "HKLM", `SYSTEM\CurrentControlSet\Control\Session Manager\Environment`}} {
			k, err := openKey(RegRef{Hive: s.hive, Path: s.path})
			if err != nil {
				continue
			}
			// Unexpanded: PATH entries are compared and put back as written.
			val, _, err := k.GetStringValue("Path")
			k.Close()
			if err != nil {
				continue
			}
			for _, e := range strings.Split(val, ";") {
				if e != "" {
					out = append(out, EnvPath{Scope: s.scope, Entry: e})
				}
			}
		}
		return out
	})
}

func (w *WinSys) Classes() Classes {
	return cached(w, "classes", func() Classes {
		c := Classes{Apps: map[[2]string]bool{}}
		skip := toSet("clsid appid typelib interface installer wow6432node")
		for _, s := range []struct{ hive, base string }{{"HKLM", `SOFTWARE\Classes`}, {"HKCU", `Software\Classes`}} {
			for _, sub := range subkeys(s.hive, s.base, 0) {
				low := strings.ToLower(sub)
				switch {
				case strings.HasPrefix(low, "."):
					for _, v := range values(s.hive, s.base+`\`+sub+`\OpenWithProgids`, 0) {
						c.OpenWith = append(c.OpenWith, OpenWith{Hive: s.hive, Base: s.base, Ext: sub, Name: v.name})
					}
					continue
				case skip[low]:
					continue
				case low == "applications":
					for _, a := range subkeys(s.hive, s.base+`\Applications`, 0) {
						c.Apps[[2]string{s.hive, strings.ToLower(a)}] = true
					}
					continue
				}
				cmd := getValue(s.hive, s.base+`\`+sub+`\shell\open\command`, "", 0)
				icon := getValue(s.hive, s.base+`\`+sub+`\DefaultIcon`, "", 0)
				if cmd != "" || icon != "" {
					c.ProgIDs = append(c.ProgIDs, ProgID{Hive: s.hive, Base: s.base, Sub: sub, Cmd: cmd, Icon: icon})
				}
			}
			for _, id := range subkeys(s.hive, s.base+`\CLSID`, 0) {
				cp := s.base + `\CLSID\` + id
				for _, srv := range []string{"InprocServer32", "LocalServer32"} {
					if v := getValue(s.hive, cp+`\`+srv, "", 0); v != "" {
						c.CLSIDs = append(c.CLSIDs, CLSID{Hive: s.hive, Path: cp, Server: v})
						break
					}
				}
			}
		}
		return c
	})
}

func (w *WinSys) Shortcuts() []Shortcut {
	return cached(w, "shortcuts", func() []Shortcut {
		k := w.known
		var files []string
		isShortcut := func(n string) bool {
			l := strings.ToLower(n)
			return strings.HasSuffix(l, ".lnk") || strings.HasSuffix(l, ".url")
		}
		for _, r := range []string{k["Programs"], k["CommonPrograms"]} {
			if r == "" {
				continue
			}
			_ = filepath.WalkDir(r, func(p string, d fs.DirEntry, err error) error {
				if err == nil && !d.IsDir() && isShortcut(d.Name()) {
					files = append(files, p)
				}
				return nil
			})
		}
		roam := k["RoamingAppData"]
		ql := filepath.Join(roam, "Microsoft", "Internet Explorer", "Quick Launch")
		for _, r := range []string{k["Desktop"], k["PublicDesktop"], k["Startup"], k["CommonStartup"], ql,
			filepath.Join(ql, "User Pinned", "TaskBar")} {
			if r == "" {
				continue
			}
			for _, e := range w.ReadDir(r) {
				if !e.Dir && isShortcut(e.Name) {
					files = append(files, e.Path)
				}
			}
		}
		out := make([]Shortcut, 0, len(files))
		for _, f := range files {
			out = append(out, readShortcut(f, w.expand))
		}
		return out
	})
}
