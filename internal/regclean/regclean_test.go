package regclean

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

// fakeKey is one key: its values (text or DWORD) and nothing else; subkeys
// are found by path.
type fakeKey struct {
	str   map[string]string
	dword map[string]uint64
	raw   map[string][]byte
}

type fakeReg struct {
	keys      map[string]*fakeKey // "HKLM|256|path" lower-case
	protect   map[string]bool     // display() of protected entries
	exported  map[string]*fakeKey // file → key, for import
	failDel   bool
	deleted   []string
	imported  []string
	setValues []string
}

func newFakeReg() *fakeReg {
	return &fakeReg{keys: map[string]*fakeKey{}, protect: map[string]bool{}, exported: map[string]*fakeKey{}}
}

// views HKLM is read in: 64-bit by default, WOW6432Node with view32.
func kid(hive, path string, view uint32) string {
	if hive == "HKCU" {
		view = 0
	}
	if hive == "HKLM" && view == 0 {
		view = view64
	}
	return strings.ToLower(hive + "|" + string(rune('0'+view/256)) + "|" + path)
}

func (f *fakeReg) key(hive, path string, view uint32) *fakeKey {
	id := kid(hive, path, view)
	k := f.keys[id]
	if k == nil {
		k = &fakeKey{str: map[string]string{}, dword: map[string]uint64{}, raw: map[string][]byte{}}
		f.keys[id] = k
	}
	// parents exist too
	if i := strings.LastIndex(path, `\`); i > 0 {
		f.key(hive, path[:i], view)
	}
	return k
}

func (f *fakeReg) subkeys(hive, path string, view uint32) []string {
	pre := kid(hive, path, view) + `\`
	var out []string
	for id := range f.keys {
		if strings.HasPrefix(id, pre) && !strings.Contains(id[len(pre):], `\`) {
			// the original case is lost in the id; tests use lower-case names below parents
			out = append(out, id[len(pre):])
		}
	}
	return out
}

func (f *fakeReg) values(hive, path string, view uint32) []namedValue {
	k := f.keys[kid(hive, path, view)]
	if k == nil {
		return nil
	}
	var out []namedValue
	for n, v := range k.str {
		if n != "" {
			out = append(out, namedValue{n, v})
		}
	}
	return out
}

func (f *fakeReg) str(hive, path, name string, view uint32) (string, bool) {
	k := f.keys[kid(hive, path, view)]
	if k == nil {
		return "", false
	}
	v, ok := k.str[name]
	return v, ok
}

func (f *fakeReg) dword(hive, path, name string, view uint32) (uint64, bool) {
	k := f.keys[kid(hive, path, view)]
	if k == nil {
		return 0, false
	}
	v, ok := k.dword[name]
	return v, ok
}

func (f *fakeReg) exists(hive, path string, view uint32) bool {
	return f.keys[kid(hive, path, view)] != nil
}

func (f *fakeReg) protected(r ref, admin bool) bool { return f.protect[r.display()] }

func (f *fakeReg) raw(r ref) ([]byte, uint32, bool) {
	v, ok := f.str(r.Hive, r.Path, r.Value, r.View)
	return []byte(v), 1, ok
}

func (f *fakeReg) setRaw(r ref, data []byte, typ uint32) error {
	f.key(r.Hive, r.Path, r.View).str[r.Value] = string(data)
	f.setValues = append(f.setValues, r.display())
	return nil
}

func (f *fakeReg) deleteValue(r ref) error {
	if f.failDel {
		return os.ErrPermission
	}
	delete(f.keys[kid(r.Hive, r.Path, r.View)].str, r.Value)
	f.deleted = append(f.deleted, r.display())
	return nil
}

func (f *fakeReg) deleteTree(r ref) error {
	if f.failDel {
		return errors.New("access is denied")
	}
	pre := kid(r.Hive, r.Path, r.View)
	for id := range f.keys {
		if id == pre || strings.HasPrefix(id, pre+`\`) {
			delete(f.keys, id)
		}
	}
	f.deleted = append(f.deleted, r.display())
	return nil
}

func (f *fakeReg) export(r ref, file string) bool {
	k := f.keys[kid(r.Hive, r.Path, r.View)]
	if k == nil || os.WriteFile(file, []byte("Windows Registry Editor Version 5.00\r\n"), 0o600) != nil {
		return false
	}
	f.exported[file] = k
	f.exported[file+"#"] = &fakeKey{str: map[string]string{"": r.Hive + "|" + r.Path}}
	return true
}

func (f *fakeReg) importFile(file string, view uint32) (bool, string) {
	k, ok := f.exported[file]
	if !ok {
		return false, "not found"
	}
	hp := strings.SplitN(f.exported[file+"#"].str[""], "|", 2)
	*f.key(hp[0], hp[1], view) = *k
	f.imported = append(f.imported, hp[1])
	return true, ""
}

type fakeSys struct {
	isAdmin bool
	files   map[string]bool // lower-case paths that exist
	unknown map[string]bool
	drives  map[string]bool
	vars    map[string]string
}

func (s *fakeSys) admin() bool { return s.isAdmin }
func (s *fakeSys) driveReady(r string) bool {
	return s.drives[strings.ToUpper(r)]
}
func (s *fakeSys) stat(p string) statKind {
	p = strings.ToLower(strings.ReplaceAll(p, "/", `\`))
	switch {
	case s.unknown[p]:
		return statUnknown
	case s.files[p]:
		return statExists
	}
	return statMissing
}
func (s *fakeSys) env(n string) string { return s.vars[n] }

func newFakeSys(files ...string) *fakeSys {
	s := &fakeSys{files: map[string]bool{}, unknown: map[string]bool{}, drives: map[string]bool{`C:\`: true},
		vars: map[string]string{"SystemRoot": `C:\Windows`, "ProgramFiles": `C:\Program Files`,
			"ProgramW6432": `C:\Program Files`, "ProgramFiles(x86)": `C:\Program Files (x86)`,
			"CommonProgramFiles(x86)": `C:\Program Files (x86)\Common Files`, "LOCALAPPDATA": `C:\Users\me\AppData\Local`}}
	for _, f := range files {
		s.files[strings.ToLower(f)] = true
	}
	return s
}

type recorder struct{ got []core.Activity }

func (r *recorder) AddActivity(_ context.Context, a core.Activity) (int64, error) {
	r.got = append(r.got, a)
	return 1, nil
}

const unin = `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`

func TestRefRoundTripsAndKeepsPipesInNames(t *testing.T) {
	for _, r := range []ref{
		keyRef("HKLM", unin+`\foo`, view32),
		valueRef("HKCU", `Software\Microsoft\Windows\CurrentVersion\Run`, 0, "Foo|bar"),
		valueRef("HKLM", `x`, view64, ""),
	} {
		got, err := parseRef(r.id())
		if err != nil || got != r {
			t.Fatalf("%q → %+v, %v; want %+v", r.id(), got, err, r)
		}
	}
	if _, err := parseRef("HKLM|x|0|value|0"); err == nil {
		t.Fatal("a key with a value name must be refused")
	}
	if _, err := parseRef("HKU|x|0||0"); err == nil {
		t.Fatal("only HKLM and HKCU are cleaned")
	}
	if got := keyRef("HKLM", `SOFTWARE\Microsoft\x`, view32).display(); got != `HKLM\SOFTWARE\WOW6432Node\Microsoft\x` {
		t.Fatal(got)
	}
	if got := valueRef("HKCU", `a\Run`, 0, "Tool").display(); got != `HKCU\a\Run  →  Tool` {
		t.Fatal(got)
	}
}

func TestOnlySurelyMissingPathsCount(t *testing.T) {
	s := newService(newFakeReg(), newFakeSys(`C:\Program Files (x86)\Foo\app.exe`, `C:\Windows\SysWOW64\tool.exe`), "", nil, nil)
	sys := s.sys.(*fakeSys)
	sys.unknown[`c:\locked\x.exe`] = true
	for _, c := range []struct {
		path string
		view uint32
		want bool
	}{
		{`C:\Gone\app.exe`, 0, true},
		{`"C:\Gone\app.exe"`, 0, true},
		{`C:\Program Files\Foo\app.exe`, view64, false}, // found in the x86 folder
		{`C:\Windows\System32\tool.exe`, view32, false}, // System32 is SysWOW64 for 32-bit
		{`C:\Windows\System32\tool.exe`, view64, true},
		{`%ProgramFiles%\Foo\app.exe`, view32, false}, // the x86 folder for a 32-bit program
		{`D:\Games\x.exe`, 0, false},                  // not a ready fixed drive
		{`\\server\share\x.exe`, 0, false},            // network
		{`app.exe`, 0, false},                         // relative
		{`C:\locked\x.exe`, 0, false},                 // can't look at it
		{`%NOPE%\x.exe`, 0, false},
	} {
		if got := s.definitelyMissing(c.path, c.view, true); got != c.want {
			t.Errorf("definitelyMissing(%q, %d) = %v, want %v", c.path, c.view, got, c.want)
		}
	}
}

func TestCommandsAndTheirPrograms(t *testing.T) {
	s := newService(newFakeReg(), newFakeSys(`C:\Program Files\Tool\run.bat`), "", nil, nil)
	for _, c := range []struct{ cmd, want string }{
		{`"C:\Gone\uninst.exe" /S`, `C:\Gone\uninst.exe`},
		{`C:\Gone\uninst.exe /S`, `C:\Gone\uninst.exe`},
		{`MsiExec.exe /X{123}`, ""},                           // not absolute
		{`C:\Windows\System32\msiexec.exe /X{1}`, ""},         // Windows Installer
		{`C:\Program Files\Tool\run.bat --now`, ""},           // a longer reading exists
		{`C:\Program Files\Gone\run.bat --now`, `C:\Program`}, // no reading exists
		{`\SystemRoot\System32\gone.exe`, `C:\Windows\System32\gone.exe`},
	} {
		if got := s.absMissing(c.cmd, view64); got != c.want {
			t.Errorf("absMissing(%q) = %q, want %q", c.cmd, got, c.want)
		}
	}
}

func TestWindowsOwnAppPathsAreNeverOffered(t *testing.T) {
	s := newService(newFakeReg(), newFakeSys(), "", nil, nil)
	for _, c := range []struct {
		name, target string
		want         bool
	}{
		{"TabTip.exe", `C:\Gone\tabtip.exe`, true},
		{"x.exe", `C:\Windows\x.exe`, true},
		{"x.exe", `C:\Program Files\Windows Mail\x.exe`, true},
		{"x.exe", `C:\Program Files (x86)\Internet Explorer\iexplore.exe`, true},
		{"x.exe", `C:\Program Files\Common Files\microsoft shared\ink\x.exe`, true},
		{"x.exe", `C:\Program Files\Blender\blender.exe`, false},
		{"x.exe", `C:\Windowsy\x.exe`, false},
	} {
		if got := s.inboxAppPath(c.name, c.target); got != c.want {
			t.Errorf("inboxAppPath(%q) = %v, want %v", c.target, got, c.want)
		}
	}
}

// brokenPC has one broken entry of each kind, and healthy ones that look
// alike.
func brokenPC() (*fakeReg, *fakeSys) {
	reg := newFakeReg()
	// uninstallers
	k := reg.key("HKLM", unin+`\movavi`, view64)
	k.str["UninstallString"], k.str["DisplayName"] = `"C:\Program Files\Movavi\uninst.exe"`, "Movavi Video Editor 26"
	k = reg.key("HKLM", unin+`\healthy`, view64)
	k.str["UninstallString"], k.str["DisplayName"] = `"C:\Program Files\Healthy\uninst.exe"`, "Healthy"
	k = reg.key("HKLM", unin+`\system`, view32)
	k.str["UninstallString"], k.str["DisplayName"], k.dword["SystemComponent"] = `C:\Gone\u.exe`, "Hidden", 1
	k = reg.key("HKCU", unin+`\keepsfolder`, 0)
	k.str["UninstallString"], k.str["DisplayName"], k.str["InstallLocation"] = `C:\Gone2\u.exe`, "Keeps folder", `C:\Users\me\Tool`
	// app paths
	reg.key("HKLM", `SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\blender.exe`, view64).str[""] = `C:\Program Files\Blender 4.1\blender.exe`
	reg.key("HKLM", `SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\tabtip.exe`, view64).str[""] = `C:\Gone\TabTip.exe`
	// startup
	reg.key("HKCU", `SOFTWARE\Microsoft\Windows\CurrentVersion\Run`, 0).str["UpdaterHelper"] = `%LOCALAPPDATA%\Temp\upd_1b2.exe --bg`
	reg.key("HKCU", `SOFTWARE\Microsoft\Windows\CurrentVersion\Run`, 0).str["OneDrive"] = `"C:\Users\me\AppData\Local\OneDrive\OneDrive.exe" /background`
	// shared files
	reg.key("HKLM", `SOFTWARE\Microsoft\Windows\CurrentVersion\SharedDLLs`, view32).str[`C:\Program Files (x86)\OldUpdater\helper.dll`] = ""
	// file types
	reg.key("HKCU", `Software\Classes\.mepx`, 0).str[""] = "Movavi.Project"
	reg.key("HKCU", `Software\Classes\.txt`, 0).str[""] = "txtfile"
	reg.key("HKLM", `SOFTWARE\Classes\txtfile`, view64)
	reg.key("HKCU", `Software\Classes\movavi.videoeditor.26\shell\open\command`, 0).str[""] = `"C:\Program Files\Movavi\editor.exe" "%1"`
	// context menu
	reg.key("HKLM", `SOFTWARE\Classes\*\shellex\ContextMenuHandlers\movavishell`, view64).str[""] = "{AAA}"
	reg.key("HKLM", `SOFTWARE\Classes\CLSID\{AAA}\InprocServer32`, view64).str[""] = `C:\Program Files\Movavi\shell.dll`
	reg.key("HKCU", `Software\Classes\Folder\shellex\ContextMenuHandlers\{BBB}`, 0)
	reg.key("HKLM", `SOFTWARE\Classes\CLSID\{BBB}\InprocServer32`, view64).str[""] = `C:\Program Files\Good\shell.dll`
	sys := newFakeSys(`C:\Program Files\Healthy\uninst.exe`, `C:\Users\me\Tool`,
		`C:\Users\me\AppData\Local\OneDrive\OneDrive.exe`, `C:\Program Files\Good\shell.dll`)
	return reg, sys
}

func scan(t *testing.T, s *Service) map[string][]core.RegEntry {
	t.Helper()
	var steps []string
	groups, err := s.Scan(context.Background(), func(st string) { steps = append(steps, st) })
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(steps, ",") != "Uninstallers,App paths,Startup,Shared files,File types,Context menu" {
		t.Fatalf("steps: %v", steps)
	}
	out := map[string][]core.RegEntry{}
	var order []string
	for _, g := range groups {
		out[g.Name] = g.Items
		order = append(order, g.Name)
	}
	out["order"] = []core.RegEntry{{Key: strings.Join(order, ",")}}
	return out
}

func TestScanFindsOnlyBrokenEntriesInStellarHubsGroups(t *testing.T) {
	reg, sys := brokenPC()
	got := scan(t, newService(reg, sys, "", nil, nil))
	want := map[string][]string{
		GroupUninstallers: {`HKLM\` + unin + `\movavi`},
		GroupAppPaths:     {`HKLM\SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\blender.exe`},
		GroupFileTypes:    {`HKCU\Software\Classes\.mepx`, `HKCU\Software\Classes\movavi.videoeditor.26`},
		GroupStartup:      {`HKCU\SOFTWARE\Microsoft\Windows\CurrentVersion\Run  →  UpdaterHelper`},
		GroupSharedFiles:  {`HKLM\SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\SharedDLLs  →  C:\Program Files (x86)\OldUpdater\helper.dll`},
		GroupContextMenu:  {`HKLM\SOFTWARE\Classes\*\shellex\ContextMenuHandlers\movavishell`},
	}
	for g, keys := range want {
		var have []string
		for _, e := range got[g] {
			have = append(have, e.Key)
		}
		if strings.Join(sorted(have), "\n") != strings.Join(sorted(keys), "\n") {
			t.Errorf("%s:\n got %v\nwant %v", g, have, keys)
		}
	}
	if o := got["order"][0].Key; o != strings.Join(groupOrder, ",") {
		t.Errorf("order: %s", o)
	}
	why := got[GroupUninstallers][0].Why
	if why != `"Movavi Video Editor 26": the uninstaller C:\Program Files\Movavi\uninst.exe no longer exists.` {
		t.Errorf("why: %s", why)
	}
	if w := got[GroupStartup][0].Why; w != `Starts C:\Users\me\AppData\Local\Temp\upd_1b2.exe, which doesn't exist.` {
		t.Errorf("why: %s", w)
	}
	if w := got[GroupContextMenu][0].Why; w != `Adds "movavishell" to the right-click menu, but shell.dll no longer exists.` {
		t.Errorf("why: %s", w)
	}
}

func TestEntriesWindowsProtectsAreNotOffered(t *testing.T) {
	reg, sys := brokenPC()
	reg.protect[`HKLM\`+unin+`\movavi`] = true
	got := scan(t, newService(reg, sys, "", nil, nil))
	if len(got[GroupUninstallers]) != 0 {
		t.Fatalf("a protected entry was offered: %v", got[GroupUninstallers])
	}
}

func TestFixBacksUpThenDeletesAndUndoPutsItBack(t *testing.T) {
	reg, sys := brokenPC()
	sys.isAdmin = true
	rec := &recorder{}
	dir := t.TempDir()
	s := newService(reg, sys, dir, rec, nil)
	s.now = func() time.Time { return time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC) }
	groups, _ := s.Scan(context.Background(), nil)
	var ids []string
	for _, g := range groups {
		for _, e := range g.Items {
			ids = append(ids, e.ID)
		}
	}
	if len(ids) != 7 {
		t.Fatalf("found %d", len(ids))
	}
	// one entry works again before the fix runs: it stays
	sys.files[`c:\program files\blender 4.1\blender.exe`] = true
	var steps int
	res, err := s.Fix(context.Background(), ids, func(done, total int, key string) { steps++ })
	if err != nil {
		t.Fatal(err)
	}
	if res.Fixed != 6 || len(res.Failed) != 1 || !strings.Contains(res.Failed[0], "It works again") {
		t.Fatalf("result: %+v", res)
	}
	if res.Backup != "20261205T100000" || res.Folder != filepath.Join(dir, "optimizer", "registry", res.Backup) {
		t.Fatalf("backup: %+v", res)
	}
	if reg.exists("HKLM", unin+`\movavi`, view64) || reg.exists("HKCU", `Software\Classes\.mepx`, 0) {
		t.Fatal("keys still there")
	}
	if _, ok := reg.str("HKCU", `SOFTWARE\Microsoft\Windows\CurrentVersion\Run`, "UpdaterHelper", 0); ok {
		t.Fatal("value still there")
	}
	if _, ok := reg.str("HKCU", `SOFTWARE\Microsoft\Windows\CurrentVersion\Run`, "OneDrive", 0); !ok {
		t.Fatal("a healthy value went too")
	}
	if !reg.exists("HKLM", `SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\blender.exe`, view64) {
		t.Fatal("an entry that works again was deleted")
	}
	b, err := os.ReadFile(filepath.Join(res.Folder, "manifest.json"))
	if err != nil || !strings.Contains(string(b), `"kind": "value"`) || !strings.Contains(string(b), `"file": "000.reg"`) {
		t.Fatalf("manifest: %s %v", b, err)
	}
	if len(rec.got) != 1 || rec.got[0].Title != "6 registry entries fixed" || rec.got[0].Outcome != core.OutcomePartial {
		t.Fatalf("recorded %+v", rec.got)
	}

	u, err := s.Undo(context.Background(), res.Backup, nil)
	if err != nil || !u.OK || u.Restored != 6 || u.Total != 6 {
		t.Fatalf("undo %+v %v", u, err)
	}
	if !reg.exists("HKLM", unin+`\movavi`, view64) {
		t.Fatal("key not put back")
	}
	if v, _ := reg.str("HKLM", unin+`\movavi`, "DisplayName", view64); v != "Movavi Video Editor 26" {
		t.Fatalf("key put back without its values: %q", v)
	}
	if v, _ := reg.str("HKCU", `SOFTWARE\Microsoft\Windows\CurrentVersion\Run`, "UpdaterHelper", 0); v != `%LOCALAPPDATA%\Temp\upd_1b2.exe --bg` {
		t.Fatalf("value put back as %q", v)
	}
	if len(rec.got) != 2 || rec.got[1].Title != "Registry restored from the backup" {
		t.Fatalf("recorded %+v", rec.got)
	}
	if _, err := s.Undo(context.Background(), "nope", nil); err == nil {
		t.Fatal("a missing backup must say so")
	}
}

func TestFixNeedsAdminForTheWholeComputer(t *testing.T) {
	reg, sys := brokenPC()
	s := newService(reg, sys, t.TempDir(), nil, nil)
	groups, _ := s.Scan(context.Background(), nil)
	id := groups[0].Items[0].ID // HKLM
	if !s.NeedsAdmin(id) {
		t.Fatal("HKLM needs administrator rights")
	}
	if _, err := s.Fix(context.Background(), []string{id}, nil); !errors.Is(err, core.ErrRegNeedsAdmin) {
		t.Fatalf("err %v", err)
	}
	if len(reg.deleted) != 0 {
		t.Fatal("something was deleted")
	}
	if s.NeedsAdmin(valueRef("HKCU", `Software\Microsoft\Windows\CurrentVersion\Run`, 0, "x").id()) {
		t.Fatal("the user's own entries don't")
	}
	if !s.NeedsAdmin(keyRef("HKCU", `Software\Policies\x`, 0).id()) {
		t.Fatal("the user's policies do")
	}
}

func TestAFailedDeleteKeepsNothingInTheBackupAndPutsTheKeyBack(t *testing.T) {
	reg, sys := brokenPC()
	sys.isAdmin = true
	reg.failDel = true
	dir := t.TempDir()
	s := newService(reg, sys, dir, nil, nil)
	r := keyRef("HKLM", unin+`\movavi`, view64)
	res, err := s.Fix(context.Background(), []string{r.id()}, nil)
	if err != nil || res.Fixed != 0 || len(res.Failed) != 1 || res.Backup != "" {
		t.Fatalf("%+v %v", res, err)
	}
	if len(reg.imported) != 1 {
		t.Fatal("the key wasn't put back from its export")
	}
	if left, _ := os.ReadDir(filepath.Join(dir, "optimizer", "registry")); len(left) != 0 {
		t.Fatalf("an empty backup was left: %v", left)
	}
}

func sorted(s []string) []string {
	out := append([]string(nil), s...)
	for i := range out {
		for j := i + 1; j < len(out); j++ {
			if out[j] < out[i] {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}
