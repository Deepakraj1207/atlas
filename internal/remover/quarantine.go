package remover

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

// Safe removal with a restorable quarantine (StellarHub's quarantine.py).
//
// Every removal is a session in <data>/quarantine/<id> with manifest.json
// (what was removed, from where and how to put it back), files/ (moved
// files and folders), reg/ (.reg backups of keys and services) and tasks/
// (scheduled tasks' XML). Safety is checked again item by item right before
// anything is touched.
//
// Write-ahead: before each step that changes the PC the item is saved as
// "moving" with everything needed to undo it; only then is the step taken
// and the item becomes "done". A crash in between leaves a "moving" item,
// which reconcile settles from what is really there the next time the
// session is read.

// LinkInfo is a link removed as a link, to make it again.
type LinkInfo struct {
	Path     string `json:"path"`
	Target   string `json:"target"`
	Dir      bool   `json:"dir"`
	Junction bool   `json:"junction"`
}

// RegValue is a registry value as saved for putting it back.
type RegValue struct {
	Type    uint32   `json:"type"`
	S       string   `json:"v,omitempty"`
	Strings []string `json:"m,omitempty"`
	N       uint64   `json:"n,omitempty"`
	B       []byte   `json:"b64,omitempty"`
}

// ErrGone: the thing is no longer there.
var ErrGone = errors.New("no longer exists")

// Ops are the changes the quarantine makes outside the file system. On
// Linux only links are supported; everything else returns ErrUnsupported.
type Ops interface {
	KeyExists(r RegRef) bool
	ExportKey(r RegRef, file string) error
	DeleteKey(r RegRef) error
	ImportReg(file string, view int) error
	ReadValue(r RegRef) (RegValue, bool)
	SetValue(r RegRef, v RegValue) error
	DeleteValue(r RegRef) error
	// DeleteService stops and deletes a service (nil when already gone).
	DeleteService(name string) error
	ExportTask(path string) (string, error)
	DeleteTask(path string) error
	CreateTask(path, xmlFile string) error
	// RemoveFirewallRules removes rules through the firewall first (best
	// effort); their registry values are deleted after.
	RemoveFirewallRules(names []string)
	EnvPath(scope string) (string, error)
	SetEnvPath(scope, value string) error
	// MoveOnReboot and DeleteOnReboot schedule a locked file for the next
	// restart.
	MoveOnReboot(src, dst string) bool
	DeleteOnReboot(p string) bool
	IsLink(p string) bool
	ReadLink(p string) (LinkInfo, error)
	MakeLink(p string, l LinkInfo) error
	RemoveLink(p string) error
}

// ErrUnsupported is what Ops answer on a system without that thing.
var ErrUnsupported = errors.New("not supported on this system")

const fwRulesKey = `SYSTEM\CurrentControlSet\Services\SharedAccess\Parameters\FirewallPolicy\FirewallRules`

var kindOrder = map[string]int{"service": 0, "task": 1, "fwrule": 2, "regvalue": 3, "regkey": 4, "envpath": 5, "file": 6, "folder": 7}

func orderOf(k string) int {
	if o, ok := kindOrder[k]; ok {
		return o
	}
	return 9
}

type envRemoved struct {
	Index int    `json:"i"`
	Text  string `json:"t"`
}

type mItem struct {
	Kind            string       `json:"kind"`
	Target          string       `json:"target"`
	Display         string       `json:"display"`
	Status          string       `json:"status"` // pending, moving, done, gone, skipped, failed, restored
	Error           string       `json:"error,omitempty"`
	Stored          string       `json:"stored,omitempty"`
	Size            int64        `json:"size,omitempty"`
	Restorable      *bool        `json:"restorable,omitempty"`
	Reboot          int          `json:"reboot,omitempty"`
	RestartRequired bool         `json:"restart_required,omitempty"`
	Unrestorable    int          `json:"unrestorable,omitempty"`
	Left            int          `json:"left,omitempty"`
	PendingMoves    [][2]string  `json:"pending_moves,omitempty"`
	Link            *LinkInfo    `json:"link,omitempty"`
	Links           []LinkInfo   `json:"links,omitempty"`
	RegFile         string       `json:"reg_file,omitempty"`
	View            int          `json:"view,omitempty"`
	Value           *RegValue    `json:"value,omitempty"`
	TaskFile        string       `json:"task_file,omitempty"`
	FwData          string       `json:"fw_data,omitempty"`
	EnvRemoved      []envRemoved `json:"env_removed,omitempty"`
}

func (it *mItem) restorable() bool { return it.Restorable == nil || *it.Restorable }

func no() *bool { b := false; return &b }

type manifest struct {
	ID        string         `json:"id"`
	Program   string         `json:"program"`
	Publisher string         `json:"publisher"`
	Created   float64        `json:"created"`
	Mode      string         `json:"mode"`
	Restored  bool           `json:"restored"`
	Items     []*mItem       `json:"items"`
	Result    map[string]any `json:"result,omitempty"`
}

// Quarantine keeps removed things restorable.
type Quarantine struct {
	Root string
	Sys  System
	Ops  Ops
	Now  func() time.Time
}

func (q *Quarantine) now() time.Time {
	if q.Now != nil {
		return q.Now()
	}
	return time.Now()
}

func (q *Quarantine) dir(sid string) string { return filepath.Join(q.Root, sid) }

func (q *Quarantine) save(m *manifest) error {
	d := q.dir(m.ID)
	if err := os.MkdirAll(d, 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(m, "", " ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(d, "manifest.json.tmp")
	var last error
	for attempt := 0; attempt < 5; attempt++ { // the antivirus may hold it open a moment
		if last = os.WriteFile(tmp, b, 0o644); last == nil {
			if last = os.Rename(tmp, filepath.Join(d, "manifest.json")); last == nil {
				return nil
			}
		}
		time.Sleep(time.Duration(100*(attempt+1)) * time.Millisecond)
	}
	return last
}

var slugRe = regexp.MustCompile(`[^A-Za-z0-9]+`)

func slug(s string) string {
	s = strings.Trim(slugRe.ReplaceAllString(s, "-"), "-")
	if len(s) > 30 {
		s = strings.Trim(s[:30], "-")
	}
	if s == "" {
		return "x"
	}
	return s
}

type removeState struct {
	res     core.RemoveResult
	pending [][2]string
	links   []LinkInfo
	left    int
	leftB   int64
}

// Remove removes the items ("quarantine" keeps them, "delete" deletes them
// permanently). Each item is checked against the safety rules again first.
func (q *Quarantine) Remove(p Program, items []core.Leftover, programs []Program, mode string, progress func(float64, string)) (core.RemoveResult, error) {
	if progress == nil {
		progress = func(float64, string) {}
	}
	if err := os.MkdirAll(q.Root, 0o755); err != nil {
		return core.RemoveResult{}, err
	}
	base := q.now().Format("20060102-150405") + "-" + slug(p.Name)
	sid := base
	for n := 2; ; n++ {
		if err := os.Mkdir(q.dir(sid), 0o755); err == nil {
			break
		} else if !errors.Is(err, fs.ErrExist) {
			return core.RemoveResult{}, err
		}
		sid = fmt.Sprintf("%s-%d", base, n)
	}
	sdir := q.dir(sid)
	m := &manifest{ID: sid, Program: p.Name, Publisher: p.Publisher, Created: float64(q.now().UnixNano()) / 1e9, Mode: mode}
	ctx := newContext(newRules(q.Sys), &p, programs)
	st := &removeState{res: core.RemoveResult{Session: sid}}
	items = append([]core.Leftover(nil), items...)
	sort.SliceStable(items, func(i, j int) bool { return orderOf(items[i].Kind) < orderOf(items[j].Kind) })
	var fw []*mItem
	for n, it := range items {
		progress(float64(n)/float64(max(len(items), 1)), trunc(it.Display, 80))
		rec := &mItem{Kind: it.Kind, Target: it.Target, Display: it.Display, Status: "pending"}
		m.Items = append(m.Items, rec)
		ahead := func(undo func(*mItem)) error {
			undo(rec)
			rec.Status = "moving"
			return q.save(m)
		}
		err := func() error {
			if why := q.recheck(it, ctx); why != "" {
				rec.Status, rec.Error = "skipped", "Blocked for safety: "+why
				st.res.Skipped++
				return nil
			}
			switch it.Kind {
			case "file", "folder":
				if err := q.doPath(rec, sdir, n, mode, st, ahead); err != nil {
					return err
				}
			case "regkey":
				ref, err := ParseRegRef(it.Target)
				if err != nil {
					return err
				}
				if !q.Ops.KeyExists(ref) {
					rec.Status = "gone"
					return nil
				}
				regf := filepath.Join(sdir, "reg", fmt.Sprintf("%d.reg", n))
				if err := q.Ops.ExportKey(ref, regf); err != nil {
					return errors.New("Could not make the .reg backup; not deleting for safety")
				}
				if err := ahead(func(r *mItem) { r.RegFile, r.View = regf, ref.View }); err != nil {
					return err
				}
				if err := q.Ops.DeleteKey(ref); err != nil {
					return err
				}
			case "regvalue":
				ref, err := ParseRegRef(it.Target)
				if err != nil {
					return err
				}
				cur, ok := q.Ops.ReadValue(ref)
				if !ok {
					rec.Status = "gone"
					return nil
				}
				if err := ahead(func(r *mItem) { r.Value = &cur }); err != nil {
					return err
				}
				if err := q.Ops.DeleteValue(ref); err != nil {
					return err
				}
			case "service":
				regf := filepath.Join(sdir, "reg", fmt.Sprintf("%d.reg", n))
				svc := RegRef{Hive: "HKLM", Path: `SYSTEM\CurrentControlSet\Services\` + it.Target}
				if err := q.Ops.ExportKey(svc, regf); err != nil && q.Ops.KeyExists(svc) {
					return errors.New("Could not make the .reg backup; not deleting for safety")
				}
				if err := ahead(func(r *mItem) { r.RegFile = regf }); err != nil {
					return err
				}
				if err := q.Ops.DeleteService(it.Target); err != nil {
					return err
				}
			case "task":
				xml, err := q.Ops.ExportTask(it.Target)
				if err != nil || xml == "" {
					return errors.New("Nothing was changed: the backup couldn't be saved (schtasks /Query /XML).")
				}
				tf := filepath.Join(sdir, "tasks", fmt.Sprintf("%d.xml", n))
				if err := writeUTF16(tf, xml); err != nil {
					return err
				}
				if err := ahead(func(r *mItem) { r.TaskFile = tf }); err != nil {
					return err
				}
				if err := q.Ops.DeleteTask(it.Target); err != nil {
					return err
				}
			case "fwrule":
				rec.FwData = it.FwData
				fw = append(fw, rec)
				return errSkipCount
			case "envpath":
				if err := q.doEnvPath(rec, ahead); err != nil {
					return err
				}
			default:
				return fmt.Errorf("unknown kind %q", it.Kind)
			}
			if rec.Status == "pending" || rec.Status == "moving" {
				rec.Status = "done"
			}
			if rec.Status == "done" {
				st.res.OK++
			}
			return nil
		}()
		if err != nil && err != errSkipCount {
			if (it.Kind == "file" || it.Kind == "folder") && rec.Stored != "" && exists(rec.Stored) {
				// Part of it reached the quarantine before the error: what moved stays restorable.
				rec.Status, rec.Error = "done", trunc(err.Error(), 300)
				if rec.Left == 0 {
					rec.Left = 1
				}
				if rec.Size == 0 {
					rec.Size = q.Sys.Size(rec.Stored)
				}
			} else {
				rec.Status, rec.Error = "failed", trunc(err.Error(), 300)
			}
			st.res.Failed++
			st.res.Errors = append(st.res.Errors, trunc(rec.Display, 90)+": "+trunc(err.Error(), 160))
		}
		_ = q.save(m)
	}
	if len(fw) > 0 {
		var names []string
		for _, r := range fw {
			r.Status = "moving"
			names = append(names, r.Target)
		}
		_ = q.save(m)
		q.Ops.RemoveFirewallRules(names)
		for _, r := range fw {
			ref := Val("HKLM", fwRulesKey, 0, r.Target)
			if _, ok := q.Ops.ReadValue(ref); ok {
				if err := q.Ops.DeleteValue(ref); err != nil {
					r.Status, r.Error = "failed", err.Error()
					st.res.Failed++
					continue
				}
			}
			r.Status = "done"
			st.res.OK++
		}
	}
	st.res.RestartRequired = st.res.Reboot > 0
	m.Result = map[string]any{"ok": st.res.OK, "failed": st.res.Failed, "skipped": st.res.Skipped, "reboot": st.res.Reboot,
		"freed": st.res.Freed, "restart_required": st.res.RestartRequired}
	err := q.save(m)
	q.Sys.Invalidate()
	progress(1, "Done")
	return st.res, err
}

var errSkipCount = errors.New("counted later")

func trunc(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

func (q *Quarantine) recheck(it core.Leftover, ctx *Context) string {
	switch it.Kind {
	case "file", "folder":
		if !q.Sys.Lexists(it.Target) {
			return ""
		}
		why, _ := ctx.CheckPath(it.Target)
		return why
	case "regkey", "regvalue":
		ref, err := ParseRegRef(it.Target)
		if err != nil {
			return "Not a registry reference"
		}
		return RegRule(ref, q.Sys)
	case "service":
		return ServiceRule(it.Target, q.Sys.ServiceInfo(it.Target), q.Sys)
	case "task":
		if strings.HasPrefix(strings.ToLower(it.Target), `\microsoft\`) {
			return "Microsoft task"
		}
	}
	return ""
}

func (q *Quarantine) doPath(rec *mItem, sdir string, n int, mode string, st *removeState, ahead func(func(*mItem)) error) error {
	src := rec.Target
	if !q.Sys.Lexists(src) {
		rec.Status = "gone"
		return nil
	}
	if q.Ops.IsLink(src) {
		// Only the link goes, never what it points to; restore makes it again.
		info, err := q.Ops.ReadLink(src)
		if err != nil {
			return err
		}
		if mode == "delete" {
			rec.Restorable = no()
		} else if err := ahead(func(r *mItem) { r.Link = &info }); err != nil {
			return err
		}
		if err := q.Ops.RemoveLink(src); err != nil {
			return err
		}
		rec.Status = "done"
		return nil
	}
	size := q.Sys.Size(src)
	before, lost0, pend0 := st.res.Reboot, st.res.RebootUnrestorable, len(st.pending)
	left0, leftB0 := st.left, st.leftB
	if mode == "delete" {
		if err := q.deleteTree(src, st); err != nil {
			return err
		}
	} else {
		dst := filepath.Join(sdir, "files", fmt.Sprintf("%d_%s", n, slug(filepath.Base(strings.ReplaceAll(src, `\`, "/")))))
		links0 := len(st.links)
		if err := ahead(func(r *mItem) { r.Stored = dst }); err != nil {
			return err
		}
		if err := q.moveTree(src, dst, st); err != nil {
			return err
		}
		if len(st.links) > links0 {
			rec.Links = append([]LinkInfo(nil), st.links[links0:]...)
		}
		pend := st.pending[pend0:]
		if !exists(dst) && len(pend) == 0 {
			rec.Stored = ""
			rec.Restorable = no() // nothing reached the quarantine
		}
		if len(pend) > 0 {
			rec.PendingMoves = append([][2]string(nil), pend...)
		}
	}
	if st.res.Reboot > before {
		rec.Reboot, rec.RestartRequired = st.res.Reboot-before, true
	}
	if st.res.RebootUnrestorable > lost0 {
		rec.Unrestorable = st.res.RebootUnrestorable - lost0
	}
	if left := st.left - left0; left > 0 {
		rec.Left = left
		st.res.Errors = append(st.res.Errors, trunc(rec.Display, 90)+": Some of its files are in use: close the program and try again.")
		size = max(0, size-(st.leftB-leftB0))
	}
	st.res.Freed += size
	rec.Size = size
	return nil
}

func sameVolume(a, b string) bool {
	va, vb := filepath.VolumeName(a), filepath.VolumeName(b)
	return strings.EqualFold(va, vb)
}

// lockedFile: a file that can be neither moved nor copied now. On the
// quarantine's volume it is moved in at the next restart (still
// restorable); elsewhere it is deleted then.
func (q *Quarantine) lockedFile(src, dst string, st *removeState) bool {
	if sameVolume(src, dst) && q.Ops.MoveOnReboot(src, dst) {
		st.res.Reboot++
		st.pending = append(st.pending, [2]string{src, dst})
		return true
	}
	if q.Ops.DeleteOnReboot(src) {
		st.res.Reboot++
		st.res.RebootUnrestorable++
		return true
	}
	return false
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	fi, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, fi.Mode().Perm()|0o200)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(dst)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(dst)
		return err
	}
	_ = os.Chtimes(dst, fi.ModTime(), fi.ModTime())
	return nil
}

// moveFile moves one file, copying when it can't be renamed.
func moveFile(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	if err := copyFile(src, dst); err != nil {
		return err
	}
	if err := os.Remove(src); err != nil {
		os.Remove(dst) // one place only: restore would clash
		return err
	}
	return nil
}

// walkNoLinks lists a folder bottom-up without ever entering a link.
func (q *Quarantine) walkNoLinks(root string, fn func(dir string, files, dirs, links []string)) {
	var visit func(d string)
	visit = func(d string) {
		ents, err := os.ReadDir(d)
		if err != nil {
			return
		}
		var files, dirs, links []string
		for _, e := range ents {
			p := filepath.Join(d, e.Name())
			switch {
			case q.Ops.IsLink(p):
				links = append(links, p)
			case e.IsDir():
				dirs = append(dirs, p)
			default:
				files = append(files, p)
			}
		}
		for _, s := range dirs {
			visit(s)
		}
		fn(d, files, dirs, links)
	}
	visit(root)
}

// moveTree moves src to dst. What is locked moves at the next restart; a
// folder that can't be renamed is moved file by file, its links as links.
func (q *Quarantine) moveTree(src, dst string, st *removeState) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	if !q.Sys.IsDir(src) {
		if err := moveFile(src, dst); err != nil {
			if !q.lockedFile(src, dst, st) {
				return err
			}
		}
		return nil
	}
	q.walkNoLinks(src, func(dir string, files, _, links []string) {
		rel, _ := filepath.Rel(src, dir)
		tdir := filepath.Join(dst, rel)
		_ = os.MkdirAll(tdir, 0o755)
		for _, f := range files {
			t := filepath.Join(tdir, filepath.Base(f))
			if err := moveFile(f, t); err != nil && !q.lockedFile(f, t, st) {
				st.left++
				if fi, err := os.Lstat(f); err == nil {
					st.leftB += fi.Size()
				}
			}
		}
		for _, lk := range links {
			if err := os.Rename(lk, filepath.Join(tdir, filepath.Base(lk))); err != nil {
				if info, err := q.Ops.ReadLink(lk); err == nil && q.Ops.RemoveLink(lk) == nil {
					st.links = append(st.links, info)
				}
			}
		}
	})
	q.removeEmptyDirs(src, st)
	return nil
}

func (q *Quarantine) removeEmptyDirs(root string, st *removeState) {
	q.walkNoLinks(root, func(dir string, _, _, _ []string) {
		if err := os.Remove(dir); err != nil && q.Ops.DeleteOnReboot(dir) {
			st.res.Reboot++
		}
	})
}

func (q *Quarantine) deleteTree(path string, st *removeState) error {
	if !q.Sys.IsDir(path) {
		_ = os.Chmod(path, 0o666)
		if err := os.Remove(path); err != nil {
			if q.Ops.DeleteOnReboot(path) {
				st.res.Reboot++
				return nil
			}
			return err
		}
		return nil
	}
	q.walkNoLinks(path, func(dir string, files, _, links []string) {
		for _, lk := range links {
			_ = q.Ops.RemoveLink(lk)
		}
		for _, f := range files {
			_ = os.Chmod(f, 0o666)
			if err := os.Remove(f); err != nil {
				if q.Ops.DeleteOnReboot(f) {
					st.res.Reboot++
				} else {
					st.left++
					if fi, err := os.Lstat(f); err == nil {
						st.leftB += fi.Size()
					}
				}
			}
		}
	})
	q.removeEmptyDirs(path, st)
	return nil
}

func pathKey(s string) string { return strings.TrimRight(strings.ToLower(strings.TrimSpace(s)), `\`) }

// pathWithout: PATH parts without entry (any spelling), and where each was.
func pathWithout(parts []string, entry string) ([]string, []envRemoved) {
	key := pathKey(entry)
	var keep []string
	var removed []envRemoved
	for i, p := range parts {
		if pathKey(p) == key {
			removed = append(removed, envRemoved{i, p})
		} else {
			keep = append(keep, p)
		}
	}
	return keep, removed
}

// pathWith puts removed entries back at their old places.
func pathWith(parts []string, removed []envRemoved) []string {
	out := append([]string(nil), parts...)
	r := append([]envRemoved(nil), removed...)
	sort.Slice(r, func(i, j int) bool { return r[i].Index < r[j].Index })
	for _, e := range r {
		i := min(e.Index, len(out))
		out = append(out[:i], append([]string{e.Text}, out[i:]...)...)
	}
	return out
}

func (q *Quarantine) doEnvPath(rec *mItem, ahead func(func(*mItem)) error) error {
	scope, entry, _ := strings.Cut(rec.Target, "|")
	val, err := q.Ops.EnvPath(scope)
	if err != nil {
		return err
	}
	keep, removed := pathWithout(strings.Split(val, ";"), entry)
	if len(removed) == 0 {
		rec.Status = "gone"
		return nil
	}
	if err := ahead(func(r *mItem) { r.EnvRemoved = removed }); err != nil {
		return err
	}
	return q.Ops.SetEnvPath(scope, strings.Join(keep, ";"))
}

// ---- sessions -------------------------------------------------------------------

func (q *Quarantine) stillThere(it *mItem) bool {
	switch it.Kind {
	case "file", "folder":
		return q.Sys.Lexists(it.Target)
	case "regkey":
		ref, err := ParseRegRef(it.Target)
		return err != nil || q.Ops.KeyExists(ref)
	case "regvalue":
		ref, err := ParseRegRef(it.Target)
		if err != nil {
			return true
		}
		_, ok := q.Ops.ReadValue(ref)
		return ok
	case "service":
		return q.Ops.KeyExists(RegRef{Hive: "HKLM", Path: `SYSTEM\CurrentControlSet\Services\` + it.Target})
	case "fwrule":
		_, ok := q.Ops.ReadValue(Val("HKLM", fwRulesKey, 0, it.Target))
		return ok
	case "envpath":
		scope, entry, _ := strings.Cut(it.Target, "|")
		val, err := q.Ops.EnvPath(scope)
		if err != nil {
			return true
		}
		_, removed := pathWithout(strings.Split(val, ";"), entry)
		return len(removed) > 0
	}
	return false // a task: its XML was saved first
}

// reconcile settles items a crash left "moving".
func (q *Quarantine) reconcile(m *manifest) bool {
	changed := false
	for _, it := range m.Items {
		if it.Status != "moving" {
			continue
		}
		changed = true
		there := q.stillThere(it)
		if (it.Kind == "file" || it.Kind == "folder") && it.Link == nil {
			if it.Stored != "" && exists(it.Stored) {
				it.Status = "done"
				if it.Size == 0 {
					it.Size = q.Sys.Size(it.Stored)
				}
				if there && it.Left == 0 {
					it.Left = 1 // part stayed: restore puts the rest back into it
				}
				continue
			}
			it.Stored = ""
		} else if !there {
			it.Status = "done"
			continue
		}
		if there {
			it.Status, it.Error = "failed", "Interrupted before it was removed: nothing was changed."
		} else {
			it.Status, it.Error, it.Restorable = "failed", "It was deleted permanently or was a link", no()
		}
	}
	return changed
}

func (q *Quarantine) load(sid string) (*manifest, error) {
	b, err := os.ReadFile(filepath.Join(q.dir(sid), "manifest.json"))
	if err != nil {
		return nil, err
	}
	var m manifest
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	if m.ID == "" {
		m.ID = sid
	}
	for _, it := range m.Items {
		if it == nil {
			return nil, errors.New("damaged manifest")
		}
	}
	if q.reconcile(&m) {
		_ = q.save(&m)
	}
	return &m, nil
}

func (q *Quarantine) waitingRestart(items []*mItem) bool {
	for _, it := range items {
		if it.Status != "done" {
			continue
		}
		for _, pm := range it.PendingMoves {
			if q.Sys.Lexists(pm[0]) {
				return true
			}
		}
	}
	return false
}

// Sessions are every removal, newest first. A manifest that can't be read
// is left out; it never hides the others.
func (q *Quarantine) Sessions() []core.QuarantineSession {
	ents, _ := os.ReadDir(q.Root)
	var ids []string
	for _, e := range ents {
		if e.IsDir() {
			ids = append(ids, e.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(ids)))
	var out []core.QuarantineSession
	for _, sid := range ids {
		m, err := q.load(sid)
		if err != nil {
			continue
		}
		out = append(out, q.row(sid, m))
	}
	return out
}

func (q *Quarantine) row(sid string, m *manifest) core.QuarantineSession {
	s := core.QuarantineSession{ID: sid, Program: m.Program, Publisher: m.Publisher, Mode: m.Mode, Restored: m.Restored,
		Created: time.Unix(0, int64(m.Created*1e9)), WaitingRestart: q.waitingRestart(m.Items)}
	anyRestorable := false
	for n, it := range m.Items {
		if it.Status == "done" {
			s.Count++
			s.Size += it.Size
			if it.restorable() {
				anyRestorable = true
			}
			if it.RestartRequired {
				s.PendingRestart++
			}
			s.UnrestorableFiles += it.Unrestorable
		}
		s.Items = append(s.Items, core.QuarantineItem{Idx: n, Kind: it.Kind, Display: it.Display, Status: it.Status, Target: it.Target,
			Size: it.Size, Error: it.Error, Restorable: it.restorable() && it.Status == "done", PendingRestart: it.RestartRequired,
			Unrestorable: it.Unrestorable})
	}
	s.Restorable = m.Mode == "quarantine" && !m.Restored && anyRestorable
	return s
}

// mergeBack puts a stored folder's files into a target that still exists
// (some files stayed in use). Nothing there is replaced.
func (q *Quarantine) mergeBack(stored, target string) error {
	clash := 0
	q.walkNoLinks(stored, func(dir string, files, _, links []string) {
		rel, _ := filepath.Rel(stored, dir)
		tdir := filepath.Join(target, rel)
		_ = os.MkdirAll(tdir, 0o755)
		for _, f := range append(files, links...) {
			t := filepath.Join(tdir, filepath.Base(f))
			if q.Sys.Lexists(t) {
				clash++
				continue
			}
			if err := moveFile(f, t); err != nil {
				clash++
			}
		}
		if clash == 0 {
			_ = os.Remove(dir)
		}
	})
	if clash > 0 {
		return errors.New("Something already exists at the original path")
	}
	return nil
}

// Restore puts back what a session stored; only (item indexes) limits it.
func (q *Quarantine) Restore(sid string, only []int, progress func(float64, string)) (core.RestoreResult, error) {
	if progress == nil {
		progress = func(float64, string) {}
	}
	m, err := q.load(sid)
	if err != nil {
		return core.RestoreResult{}, err
	}
	want := map[int]bool{}
	for _, i := range only {
		want[i] = true
	}
	var items []*mItem
	for n, it := range m.Items {
		if it.Status == "done" && (only == nil || want[n]) {
			items = append(items, it)
		}
	}
	sort.SliceStable(items, func(i, j int) bool { return orderOf(items[i].Kind) > orderOf(items[j].Kind) })
	var res core.RestoreResult
	for n, it := range items {
		progress(float64(n)/float64(max(len(items), 1)), trunc(it.Display, 80))
		if err := q.restoreOne(it, &res); err != nil {
			res.Failed++
			res.Errors = append(res.Errors, trunc(it.Display, 90)+": "+trunc(err.Error(), 160))
			continue
		}
		it.Status = "restored"
		res.OK++
	}
	m.Restored = true
	for _, it := range m.Items {
		if it.Status == "done" {
			m.Restored = false
		}
	}
	err = q.save(m)
	q.Sys.Invalidate()
	progress(1, "Done")
	return res, err
}

func (q *Quarantine) restoreOne(it *mItem, res *core.RestoreResult) error {
	switch it.Kind {
	case "file", "folder":
		if it.Link != nil {
			if q.Sys.Lexists(it.Target) {
				return errors.New("Something already exists at the original path")
			}
			return q.Ops.MakeLink(it.Target, *it.Link)
		}
		if it.Stored == "" || !it.restorable() {
			return errors.New("It was deleted permanently or was a link")
		}
		waiting := len(it.PendingMoves) > 0 && !exists(it.Stored)
		for _, pm := range it.PendingMoves {
			if q.Sys.Lexists(pm[0]) {
				waiting = true
			}
		}
		if waiting {
			return errors.New("Restart the PC first: some files are still waiting to be moved to the quarantine")
		}
		if q.Sys.Lexists(it.Target) {
			if !(it.Left > 0 && q.Sys.IsDir(it.Target) && !q.Ops.IsLink(it.Target) && q.Sys.IsDir(it.Stored)) {
				return errors.New("Something already exists at the original path")
			}
			if err := q.mergeBack(it.Stored, it.Target); err != nil {
				return err
			}
		} else {
			if err := os.MkdirAll(filepath.Dir(it.Target), 0o755); err != nil {
				return err
			}
			if err := os.Rename(it.Stored, it.Target); err != nil {
				if q.Sys.IsDir(it.Stored) {
					return err
				}
				if err := moveFile(it.Stored, it.Target); err != nil {
					return err
				}
			}
		}
		for _, l := range it.Links {
			if !q.Sys.Lexists(l.Path) && q.Sys.IsDir(filepath.Dir(l.Path)) {
				_ = q.Ops.MakeLink(l.Path, l)
			}
		}
	case "regkey", "service":
		if err := q.Ops.ImportReg(it.RegFile, it.View); err != nil {
			return err
		}
		if it.Kind == "service" {
			res.NeedsReboot = true
		}
	case "regvalue":
		ref, err := ParseRegRef(it.Target)
		if err != nil {
			return err
		}
		if it.Value == nil {
			return errors.New("That change can no longer be undone: its backup is gone.")
		}
		return q.Ops.SetValue(ref, *it.Value)
	case "task":
		if it.TaskFile == "" || !exists(it.TaskFile) {
			return errors.New("That change can no longer be undone: its backup is gone.")
		}
		return q.Ops.CreateTask(it.Target, it.TaskFile)
	case "fwrule":
		res.NeedsReboot = true
		return q.Ops.SetValue(Val("HKLM", fwRulesKey, 0, it.Target), RegValue{Type: 1, S: it.FwData})
	case "envpath":
		scope, entry, _ := strings.Cut(it.Target, "|")
		val, err := q.Ops.EnvPath(scope)
		if err != nil {
			return err
		}
		parts := strings.Split(val, ";")
		removed := it.EnvRemoved
		if len(removed) == 0 {
			removed = []envRemoved{{len(parts), entry}}
		}
		return q.Ops.SetEnvPath(scope, strings.Join(pathWith(parts, removed), ";"))
	}
	return nil
}

// DeleteSession deletes a session's folder for good.
func (q *Quarantine) DeleteSession(sid string) error {
	if sid == "" || strings.ContainsAny(sid, `/\`) || sid == "." || sid == ".." {
		return errors.New("not a quarantine session")
	}
	d := q.dir(sid)
	if _, err := os.Stat(filepath.Join(d, "manifest.json")); err != nil {
		return err
	}
	return os.RemoveAll(d)
}

// Purge deletes sessions older than days; one still waiting for the
// restart that moves files into it is kept.
func (q *Quarantine) Purge(days int) (int, []string) {
	cutoff := q.now().AddDate(0, 0, -days)
	n := 0
	var kept []string
	for _, s := range q.Sessions() {
		if s.Created.Before(cutoff) {
			if s.WaitingRestart {
				kept = append(kept, s.ID)
				continue
			}
			if q.DeleteSession(s.ID) == nil {
				n++
			}
		}
	}
	return n, kept
}

// Stats: sessions and the size that can still be restored.
func (q *Quarantine) Stats() (int, int64) {
	ss := q.Sessions()
	var size int64
	for _, s := range ss {
		if s.Restorable {
			size += s.Size
		}
	}
	return len(ss), size
}

func writeUTF16(path, s string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	u := []byte{0xFF, 0xFE}
	for _, r := range utf16Encode(s) {
		u = append(u, byte(r), byte(r>>8))
	}
	return os.WriteFile(path, u, 0o644)
}

// exists is for the quarantine's own files, always on this disk.
func exists(p string) bool {
	_, err := os.Lstat(p)
	return p != "" && err == nil
}
