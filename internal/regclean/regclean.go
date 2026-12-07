// Package regclean is StellarHub's registry cleaner (engine/optimizer.py,
// GPL-3.0), opt-in and Windows only. It offers only entries that point to
// files that surely no longer exist, never one Windows keeps to itself,
// backs each entry up before deleting it (a value as its exact bytes and
// type, a key as a .reg export) and checks each one again just before.
package regclean

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

// Registry views (KEY_WOW64_64KEY, KEY_WOW64_32KEY).
const (
	view64 uint32 = 0x0100
	view32 uint32 = 0x0200
)

// ref names a registry key, or one value in it.
type ref struct {
	Hive     string // HKLM or HKCU
	Path     string
	View     uint32
	Value    string
	HasValue bool
}

func keyRef(hive, path string, view uint32) ref { return ref{Hive: hive, Path: path, View: view} }

func valueRef(hive, path string, view uint32, name string) ref {
	return ref{Hive: hive, Path: path, View: view, Value: name, HasValue: true}
}

// display is the entry as people read it.
func (r ref) display() string {
	p := r.Hive + `\` + r.Path
	if r.View == view32 && r.Hive == "HKLM" && strings.HasPrefix(strings.ToLower(r.Path), `software\`) {
		p = `HKLM\SOFTWARE\WOW6432Node\` + r.Path[9:]
	}
	if r.HasValue {
		p += "  →  " + r.Value
	}
	return p
}

// id is StellarHub's "hive|path|view|value|has value".
func (r ref) id() string {
	flag := "0"
	if r.HasValue {
		flag = "1"
	}
	return r.Hive + "|" + r.Path + "|" + strconv.Itoa(int(r.View)) + "|" + r.Value + "|" + flag
}

// parseRef reads an id. A value or key name may itself hold "|": the view
// is the first field after the path that is a view, the flag is the last
// field, and the value is what lies between.
func parseRef(s string) (ref, error) {
	bad := fmt.Errorf("not a registry reference: %q", s)
	parts := strings.Split(s, "|")
	if len(parts) < 5 || (parts[len(parts)-1] != "0" && parts[len(parts)-1] != "1") {
		return ref{}, bad
	}
	views := map[string]uint32{"0": 0, strconv.Itoa(int(view64)): view64, strconv.Itoa(int(view32)): view32}
	at := -1
	for i := 2; i < len(parts)-1; i++ {
		if _, ok := views[parts[i]]; ok {
			at = i
			break
		}
	}
	if at < 0 {
		return ref{}, bad
	}
	r := ref{Hive: parts[0], Path: strings.Join(parts[1:at], "|"), View: views[parts[at]],
		Value: strings.Join(parts[at+1:len(parts)-1], "|"), HasValue: parts[len(parts)-1] == "1"}
	if !r.HasValue && r.Value != "" {
		return ref{}, bad
	}
	if r.Hive != "HKLM" && r.Hive != "HKCU" {
		return ref{}, bad
	}
	return r, nil
}

// needsAdmin: HKLM, and HKCU\Software\Policies (an ordinary user can only
// read it), need administrator rights.
func needsAdmin(r ref) bool {
	return r.Hive == "HKLM" || (r.Hive == "HKCU" && strings.HasPrefix(strings.ToLower(strings.TrimLeft(strings.ReplaceAll(r.Path, "/", `\`), `\`)), `software\policies`))
}

type namedValue struct{ Name, Data string }

// registry is what the cleaner reads and changes.
type regAPI interface {
	subkeys(hive, path string, view uint32) []string
	// values lists a key's values with their text (empty for non-text).
	values(hive, path string, view uint32) []namedValue
	// str reads a text value ("" is the key's default value), unexpanded.
	str(hive, path, name string, view uint32) (string, bool)
	dword(hive, path, name string, view uint32) (uint64, bool)
	exists(hive, path string, view uint32) bool
	// protected reports whether Windows keeps the entry to itself: owned
	// by TrustedInstaller, unreadable, or (where this run could change it)
	// refusing the access the fix needs.
	protected(r ref, admin bool) bool
	raw(r ref) (data []byte, typ uint32, ok bool)
	setRaw(r ref, data []byte, typ uint32) error
	deleteValue(r ref) error
	deleteTree(r ref) error
	export(r ref, file string) bool
	importFile(file string, view uint32) (bool, string)
}

type statKind int

const (
	statExists statKind = iota
	statMissing
	statUnknown
)

// system is the file system and environment, the Windows way.
type system interface {
	admin() bool
	// driveReady is true only for a local fixed drive that answers now.
	driveReady(root string) bool
	stat(p string) statKind
	env(name string) string
}

// Service is the registry cleaner.
type Service struct {
	reg regAPI
	sys system
	dir string
	rec core.ActivityRecorder
	log *slog.Logger
	now func() time.Time
}

func newService(reg regAPI, sys system, dataDir string, rec core.ActivityRecorder, log *slog.Logger) *Service {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	s := &Service{reg: reg, sys: sys, rec: rec, log: log, now: time.Now}
	if dataDir != "" {
		s.dir = filepath.Join(dataDir, "optimizer", "registry")
	}
	return s
}

// Admin reports whether ATLAS has administrator rights.
func (s *Service) Admin() bool { return s.sys.admin() }

// NeedsAdmin reports whether fixing this entry needs administrator rights.
func (s *Service) NeedsAdmin(id string) bool {
	r, err := parseRef(id)
	return err != nil || needsAdmin(r)
}

// ---- paths, the Windows way ----

var envVar = regexp.MustCompile(`%([^%]+)%`)

// expand replaces %NAME% with its value, leaving unknown names as they are.
func (s *Service) expand(p string) string {
	return envVar.ReplaceAllStringFunc(p, func(m string) string {
		if v := s.sys.env(m[1 : len(m)-1]); v != "" {
			return v
		}
		return m
	})
}

func trimPath(p string) string { return strings.Trim(strings.TrimSpace(p), `"`) }

func isAbs(p string) bool {
	return len(p) >= 3 && isLetter(p[0]) && p[1] == ':' && (p[2] == '\\' || p[2] == '/')
}

func isLetter(c byte) bool { return (c|0x20) >= 'a' && (c|0x20) <= 'z' }

func base(p string) string {
	if i := strings.LastIndexAny(p, `\/`); i >= 0 {
		return p[i+1:]
	}
	return p
}

// normcase is os.path.normcase(os.path.normpath(p)) on Windows, for the
// prefix tests.
func normcase(p string) string {
	p = strings.ToLower(strings.ReplaceAll(p, "/", `\`))
	var parts []string
	for _, seg := range strings.Split(p, `\`) {
		switch seg {
		case "", ".":
			if len(parts) == 0 && seg == "" {
				parts = append(parts, "")
			}
		case "..":
			if len(parts) > 1 {
				parts = parts[:len(parts)-1]
			}
		default:
			parts = append(parts, seg)
		}
	}
	return strings.Join(parts, `\`)
}

type pair struct{ a, b string }

// pfPairs: Common Files (64, x86), then Program Files (64, x86).
func (s *Service) pfPairs() [2]pair {
	or := func(def string, names ...string) string {
		for _, n := range names {
			if v := s.sys.env(n); v != "" {
				return v
			}
		}
		return def
	}
	pf64 := or(`C:\Program Files`, "ProgramW6432", "ProgramFiles")
	pf86 := or(`C:\Program Files (x86)`, "ProgramFiles(x86)")
	cf64 := or(strings.TrimRight(pf64, `\`)+`\Common Files`, "CommonProgramW6432")
	cf86 := or(strings.TrimRight(pf86, `\`)+`\Common Files`, "CommonProgramFiles(x86)")
	tr := func(p string) string { return strings.TrimRight(p, `\`) }
	return [2]pair{{tr(cf64), tr(cf86)}, {tr(pf64), tr(pf86)}}
}

var sys32 = regexp.MustCompile(`(?i)([\\/])system32([\\/]|$)`)

// variants are the paths a program could mean: System32 is SysWOW64 for a
// 32-bit one, and Program Files (and Common Files) are tried both ways.
func (s *Service) variants(p string, view uint32) []string {
	out := []string{p}
	if view != view64 {
		if w := sys32.ReplaceAllString(p, "${1}SysWOW64${2}"); w != p {
			out = append(out, w)
		}
	}
	low := strings.ToLower(p)
	for _, pr := range s.pfPairs() {
		for _, xy := range [2]pair{{pr.a, pr.b}, {pr.b, pr.a}} {
			if xy.a != "" && xy.b != "" && strings.HasPrefix(low, strings.ToLower(xy.a)+`\`) {
				out = append(out, xy.b+p[len(xy.a):])
			}
		}
	}
	return out
}

var pf32Swaps = [][2]string{{"%ProgramFiles%", "%ProgramFiles(x86)%"}, {"%CommonProgramFiles%", "%CommonProgramFiles(x86)%"}}

// definitelyMissing is true only when the path surely doesn't exist.
// Unknown is never missing: relative or network paths, drives that aren't a
// ready local fixed drive, and anything that can't be looked at are left
// alone, so a healthy entry is never offered.
func (s *Service) definitelyMissing(path string, view uint32, expand bool) bool {
	p := trimPath(path)
	if expand {
		if view != view64 { // a 32-bit program's %ProgramFiles% is the x86 folder
			for _, sw := range pf32Swaps {
				re := regexp.MustCompile(`(?i)` + regexp.QuoteMeta(sw[0]))
				if q := re.ReplaceAllLiteralString(p, sw[1]); q != p {
					p = q
					break
				}
			}
		}
		p = s.expand(p)
	}
	if p == "" || strings.HasPrefix(p, `\\`) || strings.HasPrefix(p, "//") || !isAbs(p) {
		return false
	}
	if !s.sys.driveReady(p[:2] + `\`) {
		return false
	}
	for _, c := range s.variants(p, view) {
		switch s.sys.stat(c) {
		case statExists, statUnknown:
			return false
		}
	}
	return true
}

func (s *Service) exists(p string, view uint32) bool { return !s.definitelyMissing(p, view, true) }

var exeRe = regexp.MustCompile(`(?i)^(.+?\.(exe|sys|dll))\b`)

// imagePath is the program a command starts.
func (s *Service) imagePath(cmd string) string {
	cmd = s.expand(strings.TrimSpace(cmd))
	if strings.HasPrefix(strings.ToLower(cmd), `\systemroot\`) {
		win := s.sys.env("SystemRoot")
		if win == "" {
			win = `C:\Windows`
		}
		cmd = strings.TrimRight(win, `\`) + `\` + cmd[12:]
	}
	if strings.HasPrefix(cmd, `"`) {
		rest := cmd[1:]
		if i := strings.IndexByte(rest, '"'); i >= 0 {
			return rest[:i]
		}
		return rest
	}
	if m := exeRe.FindStringSubmatch(cmd); m != nil {
		return m[1]
	}
	return strings.SplitN(cmd, " ", 2)[0]
}

// absMissing is the program of a command when it is an absolute path that
// surely no longer exists, or "".
func (s *Service) absMissing(cmd string, view uint32) string {
	exe := s.imagePath(cmd)
	if exe == "" || !isAbs(exe) {
		return ""
	}
	if l := strings.ToLower(exe); strings.HasSuffix(l, "msiexec.exe") || strings.HasSuffix(l, "rundll32.exe") {
		return ""
	}
	if !s.definitelyMissing(exe, view, true) {
		return ""
	}
	// an unquoted command with no .exe, .dll or .sys is cut at its first
	// space ("C:\Program Files\Foo\run.bat" gives "C:\Program"): it is only
	// broken when no longer reading of it exists either
	c := s.expand(strings.TrimSpace(cmd))
	if !strings.HasPrefix(c, `"`) && !exeRe.MatchString(c) {
		words := strings.Split(c, " ")
		for i := 2; i <= len(words); i++ {
			if !s.definitelyMissing(strings.Join(words[:i], " "), view, true) {
				return ""
			}
		}
	}
	return exe
}

// inboxAppPath is true for an App Path that belongs to Windows itself.
func (s *Service) inboxAppPath(name, target string) bool {
	if strings.EqualFold(name, "tabtip.exe") { // the touch keyboard
		return true
	}
	if target == "" {
		return false
	}
	t := normcase(target)
	win := s.sys.env("SystemRoot")
	if win == "" {
		win = s.sys.env("windir")
	}
	if win == "" {
		win = `C:\Windows`
	}
	pp := s.pfPairs()
	for _, r := range []string{win, pp[0].a + `\microsoft shared`, pp[0].b + `\microsoft shared`} {
		r = normcase(r)
		if t == r || strings.HasPrefix(t, r+`\`) {
			return true
		}
	}
	for _, pf := range []string{pp[1].a, pp[1].b} {
		pre := normcase(pf) + `\`
		if strings.HasPrefix(t, pre) {
			first := strings.SplitN(t[len(pre):], `\`, 2)[0]
			if strings.HasPrefix(first, "windows") || first == "internet explorer" {
				return true
			}
		}
	}
	return false
}

// menuDll is the DLL a context-menu handler names through its CLSID, and
// the view it was found in.
func (s *Service) menuDll(hive, key, name string) (string, uint32) {
	clsid, _ := s.reg.str(hive, key, "", 0)
	if clsid == "" && strings.HasPrefix(name, "{") {
		clsid = name
	}
	if !strings.HasPrefix(clsid, "{") {
		return "", 0
	}
	for _, v := range []struct {
		hive, base string
		view       uint32
	}{{"HKLM", `SOFTWARE\Classes`, view64}, {"HKCU", `Software\Classes`, 0}, {"HKLM", `SOFTWARE\Classes`, view32}} {
		if dll, _ := s.reg.str(v.hive, v.base+`\CLSID\`+clsid+`\InprocServer32`, "", v.view); dll != "" {
			return dll, v.view
		}
	}
	return "", 0
}

// ---- scan ----

const cver = `SOFTWARE\Microsoft\Windows\CurrentVersion`

// Group names, in StellarHub's order.
const (
	GroupUninstallers = "Broken uninstallers"
	GroupAppPaths     = "Broken app paths"
	GroupFileTypes    = "Orphaned file types"
	GroupStartup      = "Startup entries pointing nowhere"
	GroupSharedFiles  = "Missing shared files"
	GroupContextMenu  = "Broken context menu entries"
)

var groupOrder = []string{GroupUninstallers, GroupAppPaths, GroupFileTypes, GroupStartup, GroupSharedFiles, GroupContextMenu}

type place struct {
	hive string
	view uint32
}

var machineAndUser = []place{{"HKLM", view64}, {"HKLM", view32}, {"HKCU", 0}}

// Scan looks for entries that point to files that no longer exist. It
// changes nothing.
func (s *Service) Scan(ctx context.Context, progress func(string)) ([]core.RegGroup, error) {
	if progress == nil {
		progress = func(string) {}
	}
	admin := s.sys.admin()
	groups := map[string][]core.RegEntry{}
	add := func(g string, r ref, why string) {
		if s.reg.protected(r, admin) { // it could only fail to be fixed: not offered
			return
		}
		groups[g] = append(groups[g], core.RegEntry{ID: r.id(), Key: r.display(), Why: why})
	}

	progress("Uninstallers")
	for _, pl := range machineAndUser {
		b := cver + `\Uninstall`
		for _, sub := range s.reg.subkeys(pl.hive, b, pl.view) {
			p := b + `\` + sub
			us, _ := s.reg.str(pl.hive, p, "UninstallString", pl.view)
			name, _ := s.reg.str(pl.hive, p, "DisplayName", pl.view)
			if sc, _ := s.reg.dword(pl.hive, p, "SystemComponent", pl.view); us == "" || name == "" || sc == 1 {
				continue
			}
			miss := s.absMissing(us, pl.view)
			loc, _ := s.reg.str(pl.hive, p, "InstallLocation", pl.view)
			if miss != "" && !(loc != "" && s.exists(loc, pl.view)) {
				add(GroupUninstallers, keyRef(pl.hive, p, pl.view), fmt.Sprintf("\"%s\": the uninstaller %s no longer exists.", name, miss))
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	progress("App paths")
	for _, pl := range machineAndUser {
		b := cver + `\App Paths`
		for _, sub := range s.reg.subkeys(pl.hive, b, pl.view) {
			p := b + `\` + sub
			d, _ := s.reg.str(pl.hive, p, "", pl.view)
			if d == "" {
				continue
			}
			target := s.expand(trimPath(d))
			if s.inboxAppPath(sub, target) {
				continue
			}
			if s.definitelyMissing(d, pl.view, true) {
				add(GroupAppPaths, keyRef(pl.hive, p, pl.view), fmt.Sprintf("Points to %s, which no longer exists.", target))
			}
		}
	}

	progress("Startup")
	for _, pl := range []place{{"HKCU", 0}, {"HKLM", view64}, {"HKLM", view32}} {
		b := cver + `\Run`
		for _, v := range s.reg.values(pl.hive, b, pl.view) {
			if miss := s.absMissing(v.Data, pl.view); miss != "" {
				add(GroupStartup, valueRef(pl.hive, b, pl.view, v.Name), fmt.Sprintf("Starts %s, which doesn't exist.", miss))
			}
		}
	}

	progress("Shared files")
	for _, view := range []uint32{view64, view32} {
		b := cver + `\SharedDLLs`
		for _, v := range s.reg.values("HKLM", b, view) {
			if s.definitelyMissing(v.Name, view, false) {
				add(GroupSharedFiles, valueRef("HKLM", b, view, v.Name), "The file no longer exists.")
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	progress("File types")
	const cls = `Software\Classes`
	subs := s.reg.subkeys("HKCU", cls, 0)
	for _, sub := range subs {
		if !strings.HasPrefix(sub, ".") {
			continue
		}
		prog, _ := s.reg.str("HKCU", cls+`\`+sub, "", 0)
		if prog == "" {
			continue
		}
		if !s.reg.exists("HKCU", cls+`\`+prog, 0) && !s.reg.exists("HKLM", `SOFTWARE\Classes\`+prog, 0) && len(s.reg.subkeys("HKCU", cls+`\`+sub, 0)) == 0 {
			add(GroupFileTypes, keyRef("HKCU", cls+`\`+sub, 0), fmt.Sprintf("Says it opens with \"%s\", which no longer exists.", prog))
		}
	}
	for _, sub := range subs {
		if strings.HasPrefix(sub, ".") || strings.HasPrefix(sub, "{") {
			continue
		}
		cmd, _ := s.reg.str("HKCU", cls+`\`+sub+`\shell\open\command`, "", 0)
		if cmd == "" {
			continue
		}
		if miss := s.absMissing(cmd, 0); miss != "" {
			add(GroupFileTypes, keyRef("HKCU", cls+`\`+sub, 0), fmt.Sprintf("Class of a program that is gone (%s).", miss))
		}
	}

	progress("Context menu")
	for _, scope := range []string{"*", "Directory", `Directory\Background`, "Folder"} {
		for _, hb := range []struct{ hive, base string }{{"HKLM", `SOFTWARE\Classes`}, {"HKCU", cls}} {
			hp := hb.base + `\` + scope + `\shellex\ContextMenuHandlers`
			for _, h := range s.reg.subkeys(hb.hive, hp, 0) {
				dll, dview := s.menuDll(hb.hive, hp+`\`+h, h)
				if dll == "" {
					continue
				}
				if s.definitelyMissing(dll, dview, true) {
					add(GroupContextMenu, keyRef(hb.hive, hp+`\`+h, 0),
						fmt.Sprintf("Adds \"%s\" to the right-click menu, but %s no longer exists.", h, base(s.expand(strings.Trim(dll, `"`)))))
				}
			}
		}
	}

	var out []core.RegGroup
	for _, g := range groupOrder {
		if len(groups[g]) > 0 {
			out = append(out, core.RegGroup{Name: g, Items: groups[g]})
		}
	}
	return out, ctx.Err()
}

// stillBroken checks an entry the scan offered again, the same way: the fix
// may run long after the scan, and an entry that works again must stay.
// Anything that isn't one of the scan's kinds of entry is not broken.
func (s *Service) stillBroken(r ref) bool {
	v := r.View
	p := strings.ToLower(r.Path)
	lcver := strings.ToLower(cver)
	if r.HasValue {
		switch {
		case p == lcver+`\run`:
			data, ok := s.reg.str(r.Hive, r.Path, r.Value, v)
			return ok && s.absMissing(data, v) != ""
		case p == lcver+`\shareddlls` && r.Hive == "HKLM":
			return s.definitelyMissing(r.Value, v, false)
		}
		return false
	}
	i := strings.LastIndex(r.Path, `\`)
	if i < 0 {
		return false
	}
	parent, sub := strings.ToLower(r.Path[:i]), r.Path[i+1:]
	switch {
	case parent == lcver+`\uninstall`:
		us, _ := s.reg.str(r.Hive, r.Path, "UninstallString", v)
		name, _ := s.reg.str(r.Hive, r.Path, "DisplayName", v)
		if sc, _ := s.reg.dword(r.Hive, r.Path, "SystemComponent", v); us == "" || name == "" || sc == 1 {
			return false
		}
		loc, _ := s.reg.str(r.Hive, r.Path, "InstallLocation", v)
		return s.absMissing(us, v) != "" && !(loc != "" && s.exists(loc, v))
	case parent == lcver+`\app paths`:
		d, _ := s.reg.str(r.Hive, r.Path, "", v)
		if d == "" || s.inboxAppPath(sub, s.expand(trimPath(d))) {
			return false
		}
		return s.definitelyMissing(d, v, true)
	case strings.HasSuffix(parent, `\shellex\contextmenuhandlers`):
		dll, dview := s.menuDll(r.Hive, r.Path, sub)
		return dll != "" && s.definitelyMissing(dll, dview, true)
	case r.Hive == "HKCU" && parent == `software\classes` && sub != "":
		const cls = `Software\Classes`
		if strings.HasPrefix(sub, ".") {
			prog, _ := s.reg.str("HKCU", r.Path, "", 0)
			return prog != "" && !s.reg.exists("HKCU", cls+`\`+prog, 0) && !s.reg.exists("HKLM", `SOFTWARE\Classes\`+prog, 0) && len(s.reg.subkeys("HKCU", r.Path, 0)) == 0
		}
		if !strings.HasPrefix(sub, "{") {
			cmd, _ := s.reg.str("HKCU", r.Path+`\shell\open\command`, "", 0)
			return cmd != "" && s.absMissing(cmd, 0) != ""
		}
	}
	return false
}

// ---- fix and undo ----

// entry is one line of a backup's manifest.
type entry struct {
	Kind string `json:"kind"` // value or key
	Hive string `json:"hive"`
	Path string `json:"path"`
	View uint32 `json:"view"`
	Name string `json:"name,omitempty"`
	Type uint32 `json:"type,omitempty"`
	Data string `json:"data,omitempty"` // hex
	File string `json:"file,omitempty"`
	Key  string `json:"k"`
}

const protectedMsg = "Windows protects this entry; it was left as is."

// Fix backs up and deletes each entry. Each backup is written to disk
// before its entry is deleted; if one can't be written, nothing else is
// touched.
func (s *Service) Fix(ctx context.Context, ids []string, progress func(done, total int, key string)) (core.RegFixResult, error) {
	var res core.RegFixResult
	if progress == nil {
		progress = func(int, int, string) {}
	}
	refs := make([]ref, 0, len(ids))
	for _, id := range ids {
		r, err := parseRef(id)
		if err != nil {
			return res, err
		}
		refs = append(refs, r)
	}
	admin := s.sys.admin()
	for _, r := range refs {
		if needsAdmin(r) && !admin {
			return res, core.ErrRegNeedsAdmin
		}
	}
	if s.dir == "" {
		return res, errors.New("ATLAS has no data folder to keep a backup in, so nothing was changed")
	}
	bid, folder, err := s.newBackup()
	if err != nil {
		res.Failed = []string{fmt.Sprintf("Nothing was changed: the backup couldn't be saved (%v).", err)}
		return res, nil
	}
	manifest := filepath.Join(folder, "manifest.json")
	var man []entry
	abort := ""
	for n, r := range refs {
		progress(n, len(refs), r.display())
		if ctx.Err() != nil && abort == "" {
			abort = "not changed, the fix was stopped"
		}
		if abort != "" {
			res.Failed = append(res.Failed, r.display()+": "+abort)
			continue
		}
		if s.reg.protected(r, admin) {
			res.Failed = append(res.Failed, r.display()+": "+protectedMsg)
			continue
		}
		var e entry
		if r.HasValue {
			data, typ, ok := s.reg.raw(r)
			if !ok {
				continue // already gone: nothing to delete or restore
			}
			if !s.stillBroken(r) {
				res.Failed = append(res.Failed, r.display()+": It works again, so it was left as it is.")
				continue
			}
			e = entry{Kind: "value", Hive: r.Hive, Path: r.Path, View: r.View, Name: r.Value, Type: typ, Data: hex.EncodeToString(data), Key: r.display()}
		} else {
			if !s.stillBroken(r) {
				res.Failed = append(res.Failed, r.display()+": It works again, so it was left as it is.")
				continue
			}
			f := filepath.Join(folder, fmt.Sprintf("%03d.reg", len(man)))
			if !s.reg.export(r, f) {
				res.Failed = append(res.Failed, r.display()+": the key could not be saved")
				continue
			}
			e = entry{Kind: "key", Hive: r.Hive, Path: r.Path, View: r.View, File: filepath.Base(f), Key: r.display()}
		}
		man = append(man, e)
		if err := writeJSON(manifest, man); err != nil {
			man = man[:len(man)-1]
			abort = fmt.Sprintf("not changed, its backup couldn't be saved (%v)", err)
			res.Failed = append(res.Failed, r.display()+": "+abort)
			continue
		}
		if r.HasValue {
			err = s.reg.deleteValue(r)
		} else {
			err = s.reg.deleteTree(r)
		}
		if err != nil {
			gone := man[len(man)-1]
			man = man[:len(man)-1]
			if gone.Kind == "key" { // some subkeys may be gone already: the whole key goes back
				s.reg.importFile(filepath.Join(folder, gone.File), gone.View)
			}
			_ = writeJSON(manifest, man)
			msg := err.Error()
			if errors.Is(err, os.ErrPermission) {
				msg = protectedMsg
			}
			res.Failed = append(res.Failed, r.display()+": "+msg)
			continue
		}
		res.Fixed++
	}
	progress(len(refs), len(refs), "")
	if len(man) == 0 { // nothing was saved: no empty backup is left
		_ = os.RemoveAll(folder)
	} else {
		res.Backup, res.Folder = bid, folder
	}
	s.recordFix(ctx, res)
	return res, nil
}

func (s *Service) newBackup() (string, string, error) {
	id := s.now().UTC().Format("20060102T150405")
	for i := 0; ; i++ {
		cand := id
		if i > 0 {
			cand = fmt.Sprintf("%s-%d", id, i)
		}
		folder := filepath.Join(s.dir, cand)
		if err := os.MkdirAll(s.dir, 0o700); err != nil {
			return "", "", err
		}
		if err := os.Mkdir(folder, 0o700); err == nil {
			return cand, folder, nil
		} else if !errors.Is(err, os.ErrExist) {
			return "", "", err
		}
	}
}

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// Undo puts a backup back: each value exactly as it was, each key from its
// .reg export.
func (s *Service) Undo(ctx context.Context, backup string, progress func(done, total int)) (core.RegUndoResult, error) {
	var res core.RegUndoResult
	if progress == nil {
		progress = func(int, int) {}
	}
	backup = filepath.Base(backup)
	if s.dir == "" || backup == "" || backup == "." || backup == string(filepath.Separator) {
		return res, errors.New("that backup is gone")
	}
	folder := filepath.Join(s.dir, backup)
	b, err := os.ReadFile(filepath.Join(folder, "manifest.json"))
	if err != nil {
		return res, errors.New("that backup is gone")
	}
	var man []entry
	if err := json.Unmarshal(b, &man); err != nil {
		return res, fmt.Errorf("the backup can't be read: %w", err)
	}
	for _, m := range man {
		if m.Hive == "HKLM" && !s.sys.admin() {
			return res, core.ErrRegNeedsAdmin
		}
	}
	res.Total = len(man)
	var failed []string
	for n, m := range man {
		progress(n, len(man))
		ok := false
		if m.Kind == "value" {
			data, err := hex.DecodeString(m.Data)
			ok = err == nil && s.reg.setRaw(valueRef(m.Hive, m.Path, m.View, m.Name), data, m.Type) == nil
		} else {
			ok, _ = s.reg.importFile(filepath.Join(folder, filepath.Base(m.File)), m.View)
		}
		if ok {
			res.Restored++
		} else {
			failed = append(failed, m.Key)
		}
	}
	progress(len(man), len(man))
	res.OK = res.Restored == len(man)
	s.recordUndo(ctx, res, failed)
	return res, nil
}

// ---- activity ----

func entries(n int) string {
	if n == 1 {
		return "1 registry entry"
	}
	return strconv.Itoa(n) + " registry entries"
}

func (s *Service) recordFix(ctx context.Context, r core.RegFixResult) {
	if s.rec == nil {
		return
	}
	a := core.Activity{Kind: "optimizer.registry", Title: entries(r.Fixed) + " fixed", Outcome: core.OutcomeSuccess,
		Summary: "Each one was backed up first (" + r.Folder + ")."}
	if r.Fixed > 0 {
		a.X = core.Tally{K: "fixed", N: r.Fixed}
	}
	if r.Fixed == 0 {
		a.Summary = "Nothing was changed."
	}
	if len(r.Failed) > 0 {
		a.Outcome = core.OutcomePartial
		if r.Fixed == 0 {
			a.Outcome = core.OutcomeFailed
		}
		a.Summary += fmt.Sprintf(" %d couldn't be fixed.", len(r.Failed))
		a.Details = strings.Join(r.Failed, "\n")
	}
	if _, err := s.rec.AddActivity(ctx, a); err != nil {
		s.log.Warn("couldn't record the registry fix", "err", err)
	}
}

func (s *Service) recordUndo(ctx context.Context, r core.RegUndoResult, failed []string) {
	if s.rec == nil {
		return
	}
	a := core.Activity{Kind: "optimizer.registry.undo", Title: "Registry restored from the backup", Outcome: core.OutcomeSuccess,
		Summary: entries(r.Restored) + " put back."}
	if !r.OK {
		a.Outcome = core.OutcomePartial
		a.Summary += " Windows did not accept some of them."
		a.Details = strings.Join(failed, "\n")
	}
	if _, err := s.rec.AddActivity(ctx, a); err != nil {
		s.log.Warn("couldn't record the registry restore", "err", err)
	}
}
