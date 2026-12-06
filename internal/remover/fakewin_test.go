package remover

import (
	"encoding/binary"
	"sort"
	"strings"
	"testing"
	"unicode/utf16"
)

// fakeWin is a Windows PC in memory: files and the registry.
type fakeWin struct {
	winPaths
	known    map[string]string
	files    map[string]int64 // lowercase path → size; folders are -1
	names    map[string]string
	keys     map[string]map[string]string // "HIVE|view|path" lowercase → values
	keyNames map[string]string
	svcs     []Service
	tasks    []Task
	shorts   []Shortcut
	fw       []FwRule
	env      []EnvPath
	shared   []SharedDLL
	run      []RunValue
	msi      map[string]bool
}

func newFakeWin() *fakeWin {
	f := &fakeWin{files: map[string]int64{}, names: map[string]string{}, keys: map[string]map[string]string{},
		keyNames: map[string]string{}, msi: map[string]bool{}}
	f.winPaths = winPaths{getenv: func(k string) string {
		return map[string]string{"ProgramFiles": `C:\Program Files`, "LOCALAPPDATA": `C:\Users\ana\AppData\Local`}[k]
	}}
	f.known = map[string]string{
		"Windows": `C:\Windows`, "ProgramFiles": `C:\Program Files`, "ProgramFilesX86": `C:\Program Files (x86)`,
		"ProgramFilesCommon": `C:\Program Files\Common Files`, "ProgramFilesCommonX86": `C:\Program Files (x86)\Common Files`,
		"ProgramData": `C:\ProgramData`, "Profile": `C:\Users\ana`, "LocalAppData": `C:\Users\ana\AppData\Local`,
		"RoamingAppData": `C:\Users\ana\AppData\Roaming`, "LocalAppDataLow": `C:\Users\ana\AppData\LocalLow`,
		"Documents": `C:\Users\ana\Documents`, "Desktop": `C:\Users\ana\Desktop`, "Downloads": `C:\Users\ana\Downloads`,
		"Programs":       `C:\Users\ana\AppData\Roaming\Microsoft\Windows\Start Menu\Programs`,
		"CommonPrograms": `C:\ProgramData\Microsoft\Windows\Start Menu\Programs`,
		"Temp":           `C:\Users\ana\AppData\Local\Temp`, "SystemDrive": `C:\`,
	}
	for _, d := range f.known {
		f.mkdir(d)
	}
	return f
}

func (f *fakeWin) mkdir(p string) {
	for p != "" && len(p) > 3 {
		f.files[strings.ToLower(p)] = -1
		f.names[strings.ToLower(p)] = p
		i := strings.LastIndex(p, `\`)
		if i < 0 {
			break
		}
		p = p[:i]
	}
}

func (f *fakeWin) file(p string, size int64) {
	f.mkdir(p[:strings.LastIndex(p, `\`)])
	f.files[strings.ToLower(p)] = size
	f.names[strings.ToLower(p)] = p
}

func keyID(hive string, view int, path string) string {
	if hive != "HKLM" {
		view = 0
	}
	if view == 0 && hive == "HKLM" {
		view = V64
	}
	return strings.ToLower(hive + "|" + string(rune('0'+view/0x100)) + "|" + path)
}

func (f *fakeWin) key(hive string, view int, path string, vals map[string]string) {
	parts := strings.Split(path, `\`)
	for i := 1; i <= len(parts); i++ {
		p := strings.Join(parts[:i], `\`)
		id := keyID(hive, view, p)
		if f.keys[id] == nil {
			f.keys[id] = map[string]string{}
		}
		f.keyNames[id] = p
	}
	for k, v := range vals {
		f.keys[keyID(hive, view, path)][k] = v
	}
}

func (f *fakeWin) Known() map[string]string { return f.known }
func (f *fakeWin) Drives() []string         { return []string{`C:\`} }
func (f *fakeWin) ReadDir(dir string) []Entry {
	d := strings.ToLower(strings.TrimRight(dir, `\`)) + `\`
	var out []Entry
	for k, size := range f.files {
		if strings.HasPrefix(k, d) && !strings.Contains(k[len(d):], `\`) {
			name := f.names[k]
			out = append(out, Entry{Name: name[strings.LastIndex(name, `\`)+1:], Path: name, Dir: size < 0})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}
func (f *fakeWin) Lexists(p string) bool { _, ok := f.files[strings.ToLower(f.Clean(p))]; return ok }
func (f *fakeWin) IsDir(p string) bool {
	return f.files[strings.ToLower(f.Clean(p))] < 0 && f.Lexists(p)
}
func (f *fakeWin) IsLink(string) bool { return false }
func (f *fakeWin) Size(p string) int64 {
	var t int64
	pre := strings.ToLower(f.Clean(p))
	for k, s := range f.files {
		if (k == pre || strings.HasPrefix(k, pre+`\`)) && s > 0 {
			t += s
		}
	}
	return t
}
func (f *fakeWin) Shortcuts() []Shortcut { return f.shorts }
func (f *fakeWin) Services() []Service   { return f.svcs }
func (f *fakeWin) ServiceInfo(n string) Service {
	for _, s := range f.svcs {
		if strings.EqualFold(s.Name, n) {
			return s
		}
	}
	return Service{Name: n}
}
func (f *fakeWin) Tasks() []Task                          { return f.tasks }
func (f *fakeWin) RunValues() []RunValue                  { return f.run }
func (f *fakeWin) StartupApproved() map[string][]Approved { return nil }
func (f *fakeWin) AppPaths() []AppPath                    { return nil }
func (f *fakeWin) UninstallEntries() []UninstallEntry     { return nil }
func (f *fakeWin) SharedDLLs() []SharedDLL                { return f.shared }
func (f *fakeWin) FirewallRules() []FwRule                { return f.fw }
func (f *fakeWin) EnvPaths() []EnvPath                    { return f.env }
func (f *fakeWin) Classes() Classes                       { return Classes{} }
func (f *fakeWin) Subkeys(r RegRef) []string {
	pre := keyID(r.Hive, r.View, r.Path) + `\`
	var out []string
	for id := range f.keys {
		if strings.HasPrefix(id, pre) && !strings.Contains(id[len(pre):], `\`) {
			n := f.keyNames[id]
			out = append(out, n[strings.LastIndex(n, `\`)+1:])
		}
	}
	sort.Strings(out)
	return out
}
func (f *fakeWin) ValueNames(r RegRef) []string {
	var out []string
	for n := range f.keys[keyID(r.Hive, r.View, r.Path)] {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}
func (f *fakeWin) Value(r RegRef) string {
	if r.Value == nil {
		return ""
	}
	return f.keys[keyID(r.Hive, r.View, r.Path)][*r.Value]
}
func (f *fakeWin) HasValues(r RegRef) bool { return len(f.keys[keyID(r.Hive, r.View, r.Path)]) > 0 }
func (f *fakeWin) KeyExists(r RegRef) bool { _, ok := f.keys[keyID(r.Hive, r.View, r.Path)]; return ok }
func (f *fakeWin) ValueExists(r RegRef) bool {
	if r.Value == nil {
		return f.KeyExists(r)
	}
	_, ok := f.keys[keyID(r.Hive, r.View, r.Path)][*r.Value]
	return ok
}
func (f *fakeWin) MSIInstalled(c string) bool { return f.msi[c] }
func (f *fakeWin) SelfPaths() []string        { return []string{`C:\Users\ana\AppData\Local\ATLAS`} }
func (f *fakeWin) Invalidate()                {}

func TestWindowsLeftovers(t *testing.T) {
	f := newFakeWin()
	loc := `C:\Program Files\Acme Paint`
	f.file(loc+`\paint.exe`, 100)
	f.file(`C:\Users\ana\AppData\Roaming\Acme Paint\settings.ini`, 10)
	f.file(`C:\Users\ana\AppData\Local\Acme\Acme Paint\cache.bin`, 20)
	f.file(`C:\ProgramData\Acme\Acme Paint\lic.dat`, 5)
	f.file(`C:\Users\ana\Documents\Acme Paint\picture.apx`, 7)
	f.file(`C:\Program Files\Common Files\VST3\Acme Paint.vst3`, 3)
	f.file(`C:\Program Files\Other\other.exe`, 1)
	f.key("HKCU", 0, `Software\Acme\Acme Paint`, map[string]string{"x": "1"})
	f.key("HKLM", V64, `SOFTWARE\Acme Paint`, nil)
	f.key("HKLM", V64, `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\AcmePaint`, map[string]string{"DisplayName": "Acme Paint"})
	f.svcs = []Service{
		{Name: "AcmePaintUpdate", Display: "Acme Paint Updater", Image: `"` + loc + `\upd.exe"`, Exe: loc + `\upd.exe`, Start: 2, Type: 16, HasInfo: true},
		{Name: "wuauserv", Display: "Windows Update", Image: `C:\Windows\system32\svchost.exe -k netsvcs`, Exe: `C:\Windows\system32\svchost.exe`, HasInfo: true},
	}
	f.tasks = []Task{{Path: `\Acme Paint Update`, Name: "Acme Paint Update", Commands: [][2]string{{loc + `\upd.exe`, "/check"}}},
		{Path: `\Microsoft\Windows\Defrag`, Name: "Defrag"}}
	f.run = []RunValue{{Hive: "HKCU", Base: `Software\Microsoft\Windows\CurrentVersion\Run`, Name: "AcmeTray", Data: `"` + loc + `\tray.exe"`}}
	f.fw = []FwRule{{Name: "{1}", Data: `v2.31|Action=Allow|App=` + loc + `\paint.exe|Name=Acme Paint|`}}
	f.env = []EnvPath{{Scope: "user", Entry: loc + `\bin`}, {Scope: "user", Entry: `C:\Tools`}}
	f.shorts = []Shortcut{
		{Path: f.known["Programs"] + `\Acme Paint.lnk`, Target: loc + `\paint.exe`},
		{Path: f.known["Desktop"] + `\Notes.lnk`, Target: `C:\Program Files\Other\other.exe`},
	}
	f.file(f.known["Programs"]+`\Acme Paint.lnk`, 1)
	f.file(f.known["Desktop"]+`\Notes.lnk`, 1)
	f.mkdir(loc)

	p := Program{ID: "HKLM|256|AcmePaint", Name: "Acme Paint", Publisher: "Acme Inc.", Location: loc, Source: SourceWin32,
		Key: Val("HKLM", `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\AcmePaint`, V64, "").String()}
	p.Key = RegRef{Hive: "HKLM", Path: `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\AcmePaint`, View: V64}.String()
	other := Program{ID: "o", Name: "Other", Location: `C:\Program Files\Other`, Source: SourceWin32}
	still := false
	scan := newScanner(f, p, []Program{p, other}, LevelModerate, &still, nil).run()

	got := map[string]string{}
	for _, it := range scan.Items {
		got[it.Kind+" "+it.Target] = it.Group
	}
	want := map[string]string{
		"folder " + loc: GroupFiles,
		`folder C:\Users\ana\AppData\Roaming\Acme Paint`:                                                                            GroupFiles,
		`folder C:\Users\ana\AppData\Local\Acme\Acme Paint`:                                                                         GroupFiles,
		`folder C:\ProgramData\Acme\Acme Paint`:                                                                                     GroupFiles,
		`folder C:\Users\ana\Documents\Acme Paint`:                                                                                  GroupPersonal,
		`file C:\Program Files\Common Files\VST3\Acme Paint.vst3`:                                                                   GroupFiles,
		"regkey " + RegRef{Hive: "HKCU", Path: `Software\Acme\Acme Paint`}.String():                                                 GroupRegistry,
		"regkey " + RegRef{Hive: "HKLM", Path: `SOFTWARE\Acme Paint`, View: V64}.String():                                           GroupRegistry,
		"regkey " + RegRef{Hive: "HKLM", Path: `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\AcmePaint`, View: V64}.String(): GroupRegistry,
		"service AcmePaintUpdate":                                                                                                   GroupServices,
		`task \Acme Paint Update`:                                                                                                   GroupServices,
		"regvalue " + Val("HKCU", `Software\Microsoft\Windows\CurrentVersion\Run`, 0, "AcmeTray").String():                          GroupStartup,
		"fwrule {1}":                   GroupServices,
		"envpath user|" + loc + `\bin`: GroupRegistry,
		"file " + f.known["Programs"] + `\Acme Paint.lnk`: GroupFiles, // found by the Start menu pass first, as in StellarHub
	}
	for k, g := range want {
		if got[k] != g {
			t.Errorf("%s: group %q, want %q", k, got[k], g)
		}
	}
	for k := range got {
		if strings.Contains(k, "Other") || strings.Contains(k, "Notes") || strings.Contains(k, "wuauserv") ||
			strings.Contains(k, "Defrag") || strings.Contains(k, `C:\Tools`) {
			t.Errorf("someone else's: %s", k)
		}
	}
	// The Run value, the service and the folder are ticked; the documents aren't.
	for _, it := range scan.Items {
		if it.Target == `C:\Users\ana\Documents\Acme Paint` && it.Selected {
			t.Error("personal data ticked")
		}
		if it.Target == loc && !it.Selected {
			t.Errorf("install folder not ticked: %+v", it)
		}
	}
}

func TestWindowsSafetyBlocksSystemThings(t *testing.T) {
	f := newFakeWin()
	// A program "installed" in Program Files itself and named like Windows.
	f.file(`C:\Windows\System32\drivers\etc\hosts`, 1)
	f.svcs = []Service{{Name: "wuauserv", Display: "Windows Update", Image: `C:\Program Files\svchost.exe`, Exe: `C:\Program Files\svchost.exe`, HasInfo: true}}
	p := Program{ID: "x", Name: "Windows Update", Location: `C:\Program Files`, Source: SourceWin32}
	scan := newScanner(f, p, []Program{p}, LevelAdvanced, nil, nil).run()
	for _, it := range scan.Items {
		if it.Selected {
			t.Errorf("ticked: %+v", it)
		}
		if (it.Target == `C:\Program Files` || it.Target == "wuauserv") && it.Blocked == "" {
			t.Errorf("not blocked: %+v", it)
		}
	}
}

func TestWinNorm(t *testing.T) {
	w := winPaths{getenv: func(k string) string {
		if k == "ProgramFiles" {
			return `C:\Program Files`
		}
		return ""
	}}
	for in, want := range map[string]string{
		`"C:\Program Files\Acme\"`:      `c:\program files\acme`,
		`%ProgramFiles%\Acme.\x.. `:     `c:\program files\acme\x`,
		`\\?\C:\A\..\B`:                 `c:\b`,
		`C:/Users//ana/`:                `c:\users\ana`,
		`C:\`:                           `c:\`,
		`\??\C:\Windows\system32\a.sys`: `c:\windows\system32\a.sys`,
	} {
		if got := w.Norm(in); got != want {
			t.Errorf("Norm(%q) = %q, want %q", in, got, want)
		}
	}
	if !containsPath(w.ForCompare(`"%ProgramFiles%\Acme\a.exe" /s`), `c:\program files\acme`, newFakeWin()) {
		t.Error("command not matched")
	}
	if containsPath(`c:\program files\acme2\a.exe`, `c:\program files\acme`, newFakeWin()) {
		t.Error("prefix matched another folder")
	}
}

func utf16le(s string) []byte {
	u := utf16.Encode([]rune(s))
	b := make([]byte, 2*len(u)+2)
	for i, c := range u {
		binary.LittleEndian.PutUint16(b[2*i:], c)
	}
	return b
}

func TestParseLnk(t *testing.T) {
	// Header + LinkInfo (local base path) + working dir and icon (Unicode).
	b := make([]byte, 0x4C)
	binary.LittleEndian.PutUint32(b, 0x4C)
	binary.LittleEndian.PutUint32(b[0x14:], lnkLinkInfo|lnkWorkDir|lnkIcon|lnkUnicode)
	base := []byte(`C:\Program Files\Acme\a.exe` + "\x00")
	li := make([]byte, 0x1C)
	size := len(li) + len(base) + 1
	binary.LittleEndian.PutUint32(li[0:], uint32(size))
	binary.LittleEndian.PutUint32(li[4:], 0x1C)
	binary.LittleEndian.PutUint32(li[8:], 1)
	binary.LittleEndian.PutUint32(li[16:], 0x1C)
	binary.LittleEndian.PutUint32(li[24:], uint32(0x1C+len(base)))
	b = append(b, li...)
	b = append(b, base...)
	b = append(b, 0)
	for _, s := range []string{`%ProgramFiles%\Acme`, `C:\Program Files\Acme\a.exe,0`} {
		u := utf16.Encode([]rune(s))
		n := make([]byte, 2)
		binary.LittleEndian.PutUint16(n, uint16(len(u)))
		b = append(b, n...)
		b = append(b, utf16le(s)[:2*len(u)]...)
	}
	b = append(b, 0, 0, 0, 0)
	w := winPaths{getenv: func(string) string { return `C:\Program Files` }}
	l := ParseLnk(b, `C:\x`, w.expand)
	if l.Target != `C:\Program Files\Acme\a.exe` || l.WorkDir != `C:\Program Files\Acme` || l.Icon != `C:\Program Files\Acme\a.exe,0` {
		t.Errorf("%+v", l)
	}
	if got := ParseLnk([]byte("garbage"), "", nil); got.Target != "" {
		t.Errorf("garbage: %+v", got)
	}
	if got := ParseLnk(b[:0x60], "", nil); got.Target != "" && !strings.HasPrefix(got.Target, "C:") {
		t.Errorf("truncated: %+v", got)
	}
}

func TestParseURLAndTasks(t *testing.T) {
	u, icon := ParseURLFile([]byte("[InternetShortcut]\r\nURL=https://acme.example/\r\nIconFile=C:\\a.ico\r\n"))
	if u != "https://acme.example/" || icon != `C:\a.ico` {
		t.Errorf("%q %q", u, icon)
	}
	dump := `<?xml version="1.0" encoding="UTF-16"?>
<Tasks>
<!-- \Acme Update -->
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <Actions Context="Author"><Exec><Command>"%ProgramFiles%\Acme\upd.exe"</Command><Arguments>/check</Arguments></Exec></Actions>
</Task>
<!-- \Microsoft\Windows\Defrag\ScheduledDefrag -->
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task"><Actions><Exec><Command>defrag.exe</Command></Exec></Actions></Task>
</Tasks>`
	w := winPaths{getenv: func(string) string { return `C:\Program Files` }}
	ts := ParseTaskDump(dump, w.expand)
	if len(ts) != 1 || ts[0].Path != `\Acme Update` || ts[0].Name != "Acme Update" ||
		ts[0].Commands[0] != [2]string{`C:\Program Files\Acme\upd.exe`, "/check"} {
		t.Errorf("%+v", ts)
	}
}

func TestPackGUID(t *testing.T) {
	if got := PackGUID("{12345678-90AB-CDEF-1234-567890ABCDEF}"); got != "87654321BA09FEDC2143658709BADCFE" {
		t.Errorf("PackGUID = %s", got)
	}
	if PackGUID("nope") != "" {
		t.Error("bad code packed")
	}
}

func TestRegRefRoundTrip(t *testing.T) {
	for _, r := range []RegRef{
		{Hive: "HKLM", Path: `SOFTWARE\Acme`, View: V32},
		Val("HKCU", `Software\Microsoft\Windows\CurrentVersion\Run`, 0, "Acme|Tray"),
		Val("HKCU", `Software\A|B`, 0, ""),
	} {
		got, err := ParseRegRef(r.String())
		if err != nil || got.String() != r.String() {
			t.Errorf("%s → %+v %v", r, got, err)
		}
	}
	if d := (RegRef{Hive: "HKLM", Path: `SOFTWARE\Acme`, View: V32}).Display(); d != `HKLM\SOFTWARE\WOW6432Node\Acme` {
		t.Errorf("display %s", d)
	}
}
