package remover

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

// Watched install (StellarHub's monitor.py): a snapshot of the PC before
// and after; the difference is the program's trace. It sees everything an
// installer leaves created when it finishes — what has to be removed later.

var noiseWin = []string{`\temp\`, `\cache`, `\crashdumps`, `\logs\`, `\microsoft\`, `\packages\`, `\windows\`,
	`\inetcache`, `\history`, `\d3dscache`, `\nvidia\dxcache`, `\gpucache`}
var noisePosix = []string{"/.cache/", "/cache/", "/logs/", "/crashdumps/", "/tmp/", "/.local/state/", "/trash/", "/recently-used"}

type snapshot struct {
	Files  []string  `json:"files"`
	Keys   []string  `json:"keys"`
	Values []string  `json:"values"`
	Tasks  []string  `json:"tasks"`
	Time   time.Time `json:"time"`
}

type traceItem struct {
	Kind    string `json:"kind"`
	Target  string `json:"target"`
	Display string `json:"display"`
	FwData  string `json:"fw_data,omitempty"`
}

type traceMeta struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	Status        string    `json:"status"`
	Started       time.Time `json:"started"`
	Stopped       time.Time `json:"stopped,omitempty"`
	Count         int       `json:"count"`
	Files         int       `json:"files"`
	Keys          int       `json:"keys"`
	Size          int64     `json:"size"`
	UninstallKeys []string  `json:"uninstall_keys,omitempty"`
}

// Monitor keeps watched installs in Root.
type Monitor struct {
	Root string
	Sys  System
	Now  func() time.Time
}

func (m *Monitor) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

func (m *Monitor) fileRoots() []string {
	k := m.Sys.Known()
	var roots []string
	if m.Sys.Windows() {
		cf := k["ProgramFilesCommon"]
		roots = []string{k["ProgramFiles"], k["ProgramFilesX86"], cf, k["ProgramFilesCommonX86"], k["ProgramData"],
			k["LocalAppData"], k["RoamingAppData"], k["LocalAppDataLow"], winJoin(k["LocalAppData"], "Programs"),
			k["Programs"], k["CommonPrograms"], k["Desktop"], k["PublicDesktop"], k["Startup"], k["CommonStartup"], k["Documents"]}
		if cf != "" {
			roots = append(roots, winJoin(cf, "VST3"), winJoin(cf, "CLAP"), winJoin(cf, "VST2"))
		}
	} else {
		roots = []string{k["Home"], k["Config"], k["Data"], k["State"], k["Opt"], k["Applications"], k["Autostart"],
			k["SystemdUser"], filepath.Join(k["Home"], ".var", "app"), k["Desktop"], k["Documents"]}
	}
	seen := map[string]bool{}
	var out []string
	for _, r := range roots {
		n := m.Sys.Norm(r)
		if r != "" && !seen[n] && m.Sys.IsDir(r) {
			seen[n] = true
			out = append(out, r)
		}
	}
	return out
}

func (m *Monitor) lower(p string) string {
	if m.Sys.Windows() {
		return strings.ToLower(p)
	}
	return p
}

// snapFiles lists two levels under each root, never entering links.
func (m *Monitor) snapFiles() []string {
	set := map[string]bool{}
	for _, r := range m.fileRoots() {
		type lv struct {
			d string
			n int
		}
		stack := []lv{{r, 0}}
		for len(stack) > 0 {
			cur := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			for _, e := range m.Sys.ReadDir(cur.d) {
				set[m.lower(e.Path)] = true
				if cur.n+1 < 2 && e.Dir && !m.Sys.IsLink(e.Path) {
					stack = append(stack, lv{e.Path, cur.n + 1})
				}
			}
		}
	}
	return sortedKeys(set)
}

var regRoots = []struct {
	hive, base  string
	view, depth int
}{{"HKCU", "Software", 0, 2}, {"HKLM", "SOFTWARE", V64, 2}, {"HKLM", "SOFTWARE", V32, 2},
	{"HKCU", `Software\Classes`, 0, 1}, {"HKLM", `SOFTWARE\Classes`, 0, 1}, {"HKLM", `SOFTWARE\Classes\CLSID`, 0, 1},
	{"HKLM", uninstallKey, V64, 1}, {"HKLM", uninstallKey, V32, 1},
	{"HKCU", `Software\Microsoft\Windows\CurrentVersion\Uninstall`, 0, 1},
	{"HKLM", `SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths`, V64, 1},
	{"HKLM", `SYSTEM\CurrentControlSet\Services`, 0, 1}}

var valRoots = []struct {
	hive, base string
	view       int
}{{"HKCU", `Software\Microsoft\Windows\CurrentVersion\Run`, 0}, {"HKLM", `SOFTWARE\Microsoft\Windows\CurrentVersion\Run`, V64},
	{"HKLM", `SOFTWARE\Microsoft\Windows\CurrentVersion\Run`, V32}, {"HKLM", fwRulesKey, 0}}

func (m *Monitor) snapReg() ([]string, []string) {
	keys, vals := map[string]bool{}, map[string]bool{}
	if !m.Sys.Windows() {
		return nil, nil
	}
	skip := toSet("microsoft classes wow6432node policies")
	for _, r := range regRoots {
		type lv struct {
			p string
			n int
		}
		stack := []lv{{r.base, 0}}
		for len(stack) > 0 {
			cur := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			for _, s := range m.Sys.Subkeys(RegRef{Hive: r.hive, Path: cur.p, View: r.view}) {
				sp := cur.p + `\` + s
				keys[RegRef{Hive: r.hive, Path: sp, View: r.view}.String()] = true
				if cur.n+1 < r.depth && !skip[strings.ToLower(s)] {
					stack = append(stack, lv{sp, cur.n + 1})
				}
			}
		}
	}
	for _, r := range valRoots {
		for _, n := range m.Sys.ValueNames(RegRef{Hive: r.hive, Path: r.base, View: r.view}) {
			vals[Val(r.hive, r.base, r.view, n).String()] = true
		}
	}
	return sortedKeys(keys), sortedKeys(vals)
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func (m *Monitor) snapshot() snapshot {
	m.Sys.Invalidate()
	s := snapshot{Files: m.snapFiles(), Time: m.now()}
	s.Keys, s.Values = m.snapReg()
	for _, t := range m.Sys.Tasks() {
		s.Tasks = append(s.Tasks, t.Path)
	}
	sort.Strings(s.Tasks)
	return s
}

func (m *Monitor) dir(id string) string { return filepath.Join(m.Root, id) }

func writeJSON(path string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func readJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// Start takes the "before" snapshot.
func (m *Monitor) Start(name string) (core.WatchTrace, error) {
	if strings.TrimSpace(name) == "" {
		name = "Watched install"
	}
	id := m.now().Format("20060102-150405")
	for n := 2; ; n++ {
		if _, err := os.Stat(m.dir(id)); errors.Is(err, os.ErrNotExist) {
			break
		}
		id = m.now().Format("20060102-150405") + "-" + strconv.Itoa(n)
	}
	snap := m.snapshot()
	if err := os.MkdirAll(m.dir(id), 0o755); err != nil {
		return core.WatchTrace{}, err
	}
	if err := writeJSON(filepath.Join(m.dir(id), "before.json"), snap); err != nil {
		return core.WatchTrace{}, err
	}
	meta := traceMeta{ID: id, Name: name, Status: "running", Started: m.now()}
	return meta.trace(), writeJSON(filepath.Join(m.dir(id), "meta.json"), meta)
}

func (t traceMeta) trace() core.WatchTrace {
	return core.WatchTrace{ID: t.ID, Name: t.Name, Status: t.Status, Started: t.Started, Stopped: t.Stopped,
		Count: t.Count, Files: t.Files, Keys: t.Keys, Size: t.Size}
}

// topmost drops paths inside another path of the list.
func topmost(paths []string, sep string) []string {
	sort.SliceStable(paths, func(i, j int) bool { return len(paths[i]) < len(paths[j]) })
	var out []string
	for _, p := range paths {
		inside := false
		for _, q := range out {
			if strings.HasPrefix(p, q+sep) {
				inside = true
				break
			}
		}
		if !inside {
			out = append(out, p)
		}
	}
	return out
}

func topmostKeys(keys []string) []string {
	type k struct {
		raw  string
		hive string
		view int
		path string
	}
	var ps []k
	for _, s := range keys {
		r, err := ParseRegRef(s)
		if err == nil {
			ps = append(ps, k{s, r.Hive, r.View, strings.ToLower(r.Path)})
		}
	}
	sort.SliceStable(ps, func(i, j int) bool { return len(ps[i].path) < len(ps[j].path) })
	var seen []k
	var out []string
	for _, p := range ps {
		inside := false
		for _, s := range seen {
			if s.hive == p.hive && s.view == p.view && strings.HasPrefix(p.path, s.path+`\`) {
				inside = true
				break
			}
		}
		if !inside {
			seen = append(seen, p)
			out = append(out, p.raw)
		}
	}
	return out
}

// realCase is a lowercased Windows path with its real capitalization.
func (m *Monitor) realCase(p string) string {
	if !m.Sys.Windows() || len(p) < 3 {
		return p
	}
	cur := strings.ToUpper(p[:2]) + `\`
	for _, part := range strings.Split(p[3:], `\`) {
		if part == "" {
			continue
		}
		match := part
		for _, e := range m.Sys.ReadDir(cur) {
			if strings.EqualFold(e.Name, part) {
				match = e.Name
				break
			}
		}
		cur = strings.TrimRight(cur, `\`) + `\` + match
	}
	return cur
}

func diff(after, before []string) []string {
	b := map[string]bool{}
	for _, x := range before {
		b[x] = true
	}
	var out []string
	for _, x := range after {
		if !b[x] {
			out = append(out, x)
		}
	}
	return out
}

// Stop takes the "after" snapshot and keeps what is new.
func (m *Monitor) Stop(id string) (core.WatchTrace, error) {
	d := m.dir(id)
	var before snapshot
	if err := readJSON(filepath.Join(d, "before.json"), &before); err != nil {
		return core.WatchTrace{}, err
	}
	var meta traceMeta
	if err := readJSON(filepath.Join(d, "meta.json"), &meta); err != nil {
		return core.WatchTrace{}, err
	}
	after := m.snapshot()
	sep, noise := `\`, noiseWin
	if !m.Sys.Windows() {
		sep, noise = "/", noisePosix
	}
	k := m.Sys.Known()
	startMenu := []string{m.Sys.Norm(k["Programs"]), m.Sys.Norm(k["CommonPrograms"]), m.Sys.Norm(k["Applications"])}
	var items []traceItem
	for _, f := range topmost(diff(after.Files, before.Files), sep) {
		lf := strings.ToLower(f) + sep
		noisy := false
		for _, n := range noise {
			if strings.Contains(lf, n) {
				noisy = true
				break
			}
		}
		for _, sm := range startMenu {
			if sm != "" && within(m.Sys.Norm(f), sm, m.Sys) {
				noisy = false
			}
		}
		if noisy {
			continue
		}
		real := m.realCase(f)
		kind := "file"
		if m.Sys.IsDir(real) {
			kind = "folder"
		}
		items = append(items, traceItem{Kind: kind, Target: real, Display: real})
		meta.Files++
	}
	newKeys := topmostKeys(diff(after.Keys, before.Keys))
	for _, s := range newKeys {
		r, _ := ParseRegRef(s)
		if strings.HasPrefix(strings.ToLower(r.Path), `system\currentcontrolset\services`) {
			name := r.Path[strings.LastIndex(r.Path, `\`)+1:]
			items = append(items, traceItem{Kind: "service", Target: name, Display: "Service: " + name})
		} else {
			items = append(items, traceItem{Kind: "regkey", Target: s, Display: r.Display()})
		}
		meta.Keys++
		if strings.Contains(strings.ToLower(r.Path), `\currentversion\uninstall\`) {
			meta.UninstallKeys = append(meta.UninstallKeys, s)
		}
	}
	for _, s := range diff(after.Values, before.Values) {
		r, _ := ParseRegRef(s)
		if strings.Contains(strings.ToLower(r.Path), "firewallrules") && r.Value != nil {
			items = append(items, traceItem{Kind: "fwrule", Target: *r.Value, Display: "Firewall: " + *r.Value, FwData: m.Sys.Value(r)})
		} else {
			items = append(items, traceItem{Kind: "regvalue", Target: s, Display: r.Display()})
		}
		meta.Keys++
	}
	for _, t := range diff(after.Tasks, before.Tasks) {
		items = append(items, traceItem{Kind: "task", Target: t, Display: "Task: " + t})
	}
	for _, it := range items {
		if it.Kind == "file" || it.Kind == "folder" {
			meta.Size += m.Sys.Size(it.Target)
		}
	}
	meta.Status, meta.Stopped, meta.Count = "done", m.now(), len(items)
	if err := writeJSON(filepath.Join(d, "trace.json"), map[string]any{"items": items}); err != nil {
		return core.WatchTrace{}, err
	}
	if err := writeJSON(filepath.Join(d, "meta.json"), meta); err != nil {
		return core.WatchTrace{}, err
	}
	_ = os.Remove(filepath.Join(d, "before.json"))
	return meta.trace(), nil
}

// Traces are the watched installs, newest first.
func (m *Monitor) Traces() []core.WatchTrace {
	ents, _ := os.ReadDir(m.Root)
	var out []core.WatchTrace
	for i := len(ents) - 1; i >= 0; i-- {
		var meta traceMeta
		if ents[i].IsDir() && readJSON(filepath.Join(m.dir(ents[i].Name()), "meta.json"), &meta) == nil {
			out = append(out, meta.trace())
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	return out
}

func validID(id string) bool {
	return id != "" && id != "." && id != ".." && !strings.ContainsAny(id, `/\`)
}

// Delete forgets a watched install (also one still running: "Cancel").
func (m *Monitor) Delete(id string) error {
	if !validID(id) {
		return errors.New("not a watched install")
	}
	if _, err := os.Stat(filepath.Join(m.dir(id), "meta.json")); err != nil {
		return err
	}
	return os.RemoveAll(m.dir(id))
}

// Items are the trace's things that still exist, through the same safety
// rules as a search.
func (m *Monitor) Items(id string, programs []Program) ([]core.Leftover, error) {
	if !validID(id) {
		return nil, errors.New("not a watched install")
	}
	var tr struct {
		Items []traceItem `json:"items"`
	}
	if err := readJSON(filepath.Join(m.dir(id), "trace.json"), &tr); err != nil {
		return nil, err
	}
	ctx := newContext(newRules(m.Sys), nil, programs)
	var out []core.Leftover
	for n, it := range tr.Items {
		exists, blocked, personal := true, "", false
		var size int64
		switch it.Kind {
		case "file", "folder":
			exists = m.Sys.Lexists(it.Target)
			if exists {
				blocked, personal = ctx.CheckPath(it.Target)
				if blocked == "" {
					size = m.Sys.Size(it.Target)
				}
			}
		case "regkey", "regvalue":
			r, err := ParseRegRef(it.Target)
			if err != nil {
				continue
			}
			if it.Kind == "regkey" {
				exists = m.Sys.KeyExists(r)
			} else {
				exists = m.Sys.ValueExists(r)
			}
			blocked = RegRule(r, m.Sys)
		case "service":
			exists = m.Sys.KeyExists(RegRef{Hive: "HKLM", Path: `SYSTEM\CurrentControlSet\Services\` + it.Target})
			blocked = ServiceRule(it.Target, m.Sys.ServiceInfo(it.Target), m.Sys)
		}
		if !exists {
			continue
		}
		group := groupOf(it.Kind)
		switch {
		case blocked != "":
			group = GroupBlocked
		case personal:
			group = GroupPersonal
		}
		out = append(out, core.Leftover{ID: "t" + strconv.Itoa(n), Kind: it.Kind, Target: it.Target, Display: it.Display, Group: group,
			Score: 100, Level: LevelSafe, Reasons: []string{"Created during the watched install"}, Blocked: blocked,
			Personal: personal, Selected: blocked == "" && !personal, Size: size, FwData: it.FwData})
	}
	return out, nil
}
