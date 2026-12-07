// Package junk is Super Optimizer's Cleanup, ported from StellarHub
// (GPL-3.0): a closed list of places with junk files. It only ever empties
// the contents of those places, never the places themselves.
//
// Temporary folders are where other programs keep their working files, so
// they get extra care:
//   - decisions are made per first-level entry of the folder, never file by
//     file inside a folder;
//   - a first-level folder is kept whole if anything inside it changed
//     within the chosen days (1, 7 or 30), if a running program uses it (its
//     program file, working folder, a path in its command line or an open
//     file), if the user excluded it, or if it is a link;
//   - loose files directly in the folder follow the same rules one by one.
//
// Links are never followed anywhere, and files that can't be deleted are
// skipped once and counted.
package junk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

// DayChoices are the ages a temporary folder can be kept for.
var DayChoices = []int{1, 7, 30}

// DefaultDays is the default age.
const DefaultDays = 7

// cat is one category.
type cat struct {
	id, label, group, desc string
	// globs are folders whose contents are emptied; files are single files.
	globs, files []string
	// process is the program whose cache it is (lower case); skipped while open.
	process string
	def     bool
	admin   bool
	temp    bool
	recycle bool
	refused string
}

// proc is one running program and the paths it uses.
type proc struct {
	name  string
	paths []string
}

// platform is one operating system.
type platform interface {
	categories() []cat
	procs() []proc
	admin() bool
	// recycleInfo measures the Recycle Bin; ok is false where there is none.
	recycleInfo() (size, count int64, ok bool)
	emptyRecycle() error
	// owned is false for files that belong to another user.
	owned(info fs.FileInfo) bool
	// link is true for links, junctions and other reparse points.
	link(path string, info fs.FileInfo) bool
	norm(p string) string
}

// Service implements core.JunkService.
type Service struct {
	p    platform
	file string
	rec  core.ActivityRecorder
	log  *slog.Logger
	now  func() time.Time

	mu   sync.Mutex
	opts core.JunkOptions
}

var _ core.JunkService = (*Service)(nil)

// New returns the cleaner for this computer. dataDir keeps the options.
func New(dataDir string, rec core.ActivityRecorder, log *slog.Logger) *Service {
	return newService(newPlatform(), dataDir, rec, log)
}

func newService(p platform, dataDir string, rec core.ActivityRecorder, log *slog.Logger) *Service {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	s := &Service{p: p, rec: rec, log: log, now: time.Now, opts: core.JunkOptions{Days: DefaultDays}}
	if dataDir != "" {
		s.file = filepath.Join(dataDir, "optimizer", "cleanup.json")
		if b, err := os.ReadFile(s.file); err == nil {
			var o core.JunkOptions
			if json.Unmarshal(b, &o) == nil {
				s.opts = clean(o)
			}
		}
	}
	return s
}

func clean(o core.JunkOptions) core.JunkOptions {
	if !slices.Contains(DayChoices, o.Days) {
		o.Days = DefaultDays
	}
	var ex []string
	for _, x := range o.Exclude {
		if x = strings.TrimSpace(x); x != "" && !slices.Contains(ex, x) {
			ex = append(ex, x)
		}
	}
	o.Exclude = ex
	return o
}

// Options returns the saved choices.
func (s *Service) Options() core.JunkOptions {
	s.mu.Lock()
	defer s.mu.Unlock()
	o := s.opts
	o.Exclude = slices.Clone(o.Exclude)
	return o
}

// SetOptions saves the choices.
func (s *Service) SetOptions(o core.JunkOptions) error {
	o = clean(o)
	s.mu.Lock()
	s.opts = o
	s.mu.Unlock()
	if s.file == "" {
		return nil
	}
	b, err := json.MarshalIndent(o, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.file), 0o755); err != nil {
		return err
	}
	tmp := s.file + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.file)
}

// Scan measures every category. Nothing is deleted.
func (s *Service) Scan(ctx context.Context, progress func(string)) (core.JunkScan, error) {
	if progress == nil {
		progress = func(string) {}
	}
	o := s.Options()
	cats := s.p.categories()
	admin := s.p.admin()
	progress("Checking which folders running programs are using…")
	procs := s.p.procs()
	running := names(procs)
	inUse := s.users(procs)
	out := make([]core.JunkCategory, len(cats))
	var wg sync.WaitGroup
	var mu sync.Mutex
	done := 0
	sem := make(chan struct{}, 3)
	for i, c := range cats {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			item := core.JunkCategory{ID: c.id, Label: c.label, Group: c.group, Desc: c.desc, Admin: c.admin,
				NeedsAdmin: c.admin && !admin, Temp: c.temp, Refused: c.refused, Paths: s.shown(c)}
			if c.process != "" && running[c.process] {
				item.Busy = c.label
			}
			if ctx.Err() == nil {
				item.Size, item.Files, item.Rows = s.measure(ctx, c, o, inUse)
			}
			for _, r := range item.Rows {
				if r.Status != "clean" {
					item.KeptSize += r.Size
					item.KeptCount++
				}
			}
			if len(item.Rows) > 300 {
				item.Rows = item.Rows[:300]
			}
			item.Default = c.def && item.Size > 0 && c.refused == ""
			out[i] = item
			mu.Lock()
			done++
			progress(fmt.Sprintf("Measured %d of %d categories", done, len(cats)))
			mu.Unlock()
		}()
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return core.JunkScan{}, err
	}
	return core.JunkScan{At: s.now(), Items: out, Admin: admin, Days: o.Days}, nil
}

func names(ps []proc) map[string]bool {
	m := map[string]bool{}
	for _, p := range ps {
		m[strings.ToLower(p.name)] = true
	}
	return m
}

// users maps every path a program uses, and every folder above it, to the
// program's name.
func (s *Service) users(ps []proc) map[string]string {
	idx := map[string]string{}
	for _, p := range ps {
		for _, x := range p.paths {
			n := s.p.norm(x)
			if n == "" {
				continue
			}
			for {
				if _, ok := idx[n]; !ok {
					idx[n] = p.name
				}
				up := filepath.Dir(n)
				if up == n || up == "." {
					break
				}
				n = up
			}
		}
	}
	return idx
}

// shown lists a few of the category's folders, with the home folder
// shortened.
func (s *Service) shown(c cat) []string {
	if c.recycle {
		return []string{"All drives"}
	}
	dirs, files := s.expand(c)
	var out []string
	for _, d := range append(dirs, files...) {
		if len(out) == 4 {
			break
		}
		out = append(out, short(d))
	}
	if len(out) == 0 {
		out = []string{"(not on this computer)"}
	}
	return out
}

func short(p string) string {
	if h, err := os.UserHomeDir(); err == nil && h != "" && strings.HasPrefix(strings.ToLower(p), strings.ToLower(h)) {
		return "~" + p[len(h):]
	}
	return p
}

// expand finds the category's folders and files. Only absolute paths: an
// unknown folder must never become one relative to the working folder.
func (s *Service) expand(c cat) (dirs, files []string) {
	if c.refused != "" {
		return nil, nil
	}
	for _, g := range c.globs {
		if !filepath.IsAbs(g) {
			continue
		}
		m, _ := filepath.Glob(g)
		for _, d := range m {
			if info, err := os.Lstat(d); err == nil && info.IsDir() && !s.p.link(d, info) {
				dirs = append(dirs, d)
			}
		}
	}
	for _, g := range c.files {
		if !filepath.IsAbs(g) {
			continue
		}
		m, _ := filepath.Glob(g)
		for _, f := range m {
			if info, err := os.Lstat(f); err == nil && info.Mode().IsRegular() && s.p.owned(info) {
				files = append(files, f)
			}
		}
	}
	return dirs, files
}

// item is one file to delete.
type item struct {
	path string
	size int64
}

// walk lists the regular files under dirs, never through links. Files of
// other users are left out.
func (s *Service) walk(ctx context.Context, dirs []string, collect bool) (files, size int64, found []item, newest time.Time) {
	for _, root := range dirs {
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				if d != nil && d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if ctx.Err() != nil {
				return fs.SkipAll
			}
			info, err := d.Info()
			if err != nil {
				return nil
			}
			if info.ModTime().After(newest) {
				newest = info.ModTime()
			}
			if d.IsDir() {
				if p != root && s.p.link(p, info) {
					return fs.SkipDir
				}
				return nil
			}
			if !d.Type().IsRegular() || s.p.link(p, info) || !s.p.owned(info) {
				return nil
			}
			files++
			size += info.Size()
			if collect {
				found = append(found, item{p, info.Size()})
			}
			return nil
		})
	}
	return files, size, found, newest
}

// measure returns what a category would free, and for a temporary folder
// one row per first-level entry.
func (s *Service) measure(ctx context.Context, c cat, o core.JunkOptions, inUse map[string]string) (int64, int64, []core.JunkRow) {
	if c.recycle {
		if size, n, ok := s.p.recycleInfo(); ok {
			return size, n, nil
		}
	}
	dirs, files := s.expand(c)
	if c.temp {
		var rows []core.JunkRow
		var size, n int64
		for _, d := range dirs {
			rs, _ := s.entries(ctx, d, o, inUse)
			rows = append(rows, rs...)
		}
		for _, r := range rows {
			if r.Status == "clean" {
				size += r.Size
				n += r.Files
			}
		}
		sortRows(rows)
		return size, n, rows
	}
	n, size, _, _ := s.walk(ctx, dirs, false)
	for _, f := range files {
		if info, err := os.Lstat(f); err == nil {
			size += info.Size()
			n++
		}
	}
	return size, n, nil
}

func sortRows(rows []core.JunkRow) {
	sort.SliceStable(rows, func(i, j int) bool {
		ci, cj := rows[i].Status == "clean", rows[j].Status == "clean"
		if ci != cj {
			return ci
		}
		return rows[i].Size > rows[j].Size
	})
}

// loose are the files directly in a temporary folder that would be deleted.
type loose struct{ items []item }

// entries is the first-level view of a temporary folder.
func (s *Service) entries(ctx context.Context, root string, o core.JunkOptions, inUse map[string]string) ([]core.JunkRow, loose) {
	list, err := os.ReadDir(root)
	if err != nil {
		return nil, loose{}
	}
	limit := time.Duration(o.Days) * 24 * time.Hour
	now := s.now()
	skipLoose := slices.ContainsFunc(o.Exclude, func(x string) bool {
		return strings.HasPrefix(x, core.JunkLoose) && s.p.norm(x[len(core.JunkLoose):]) == s.p.norm(root)
	})
	var rows []core.JunkRow
	lr := core.JunkRow{Name: "(files directly in this folder)", Path: root, Root: root, Kind: "files", Status: "clean"}
	var kept, keptSize int64
	var lz loose
	for _, e := range list {
		if ctx.Err() != nil {
			return nil, loose{}
		}
		p := filepath.Join(root, e.Name())
		info, err := os.Lstat(p)
		if err != nil {
			continue
		}
		if s.p.link(p, info) {
			rows = append(rows, core.JunkRow{Name: e.Name(), Path: p, Root: root, Kind: "link", Status: "link", Reason: "Link to another folder: never followed"})
			continue
		}
		user := inUse[s.p.norm(p)]
		if info.IsDir() {
			n, size, _, newest := s.walk(ctx, []string{p}, false)
			r := core.JunkRow{Name: e.Name(), Path: p, Root: root, Kind: "dir", Size: size, Files: n, Status: "clean"}
			if info.ModTime().After(newest) {
				newest = info.ModTime()
			}
			switch {
			case !s.p.owned(info):
				r.Status, r.Reason = "other", "Belongs to another user"
			case s.excluded(p, o.Exclude):
				r.Status, r.Reason = "excluded", "You chose to always keep it"
			case user != "":
				r.Status, r.Reason = "in_use", "In use by "+user
			case now.Sub(newest) < limit:
				r.Status, r.Reason = "recent", "Used recently"
			}
			rows = append(rows, r)
			continue
		}
		if !info.Mode().IsRegular() || !s.p.owned(info) {
			continue
		}
		if skipLoose || s.excluded(p, o.Exclude) || user != "" || now.Sub(info.ModTime()) < limit {
			kept++
			keptSize += info.Size()
			continue
		}
		lr.Files++
		lr.Size += info.Size()
		lz.items = append(lz.items, item{p, info.Size()})
	}
	switch {
	case lr.Files == 0 && kept == 0:
		sortRows(rows)
		return rows, lz
	case skipLoose:
		lr.Status, lr.Reason, lr.Files, lr.Size = "excluded", "You chose to keep them", kept, keptSize
		lz = loose{}
	case lr.Files == 0:
		lr.Status, lr.Reason, lr.Files, lr.Size = "recent", "All of them are recent or in use", kept, keptSize
	}
	rows = append(rows, lr)
	sortRows(rows)
	return rows, lz
}

// excluded: the user chose to always keep it (a path, or a name).
func (s *Service) excluded(p string, ex []string) bool {
	n, base := s.p.norm(p), strings.ToLower(filepath.Base(p))
	for _, x := range ex {
		switch {
		case strings.HasPrefix(x, core.JunkLoose):
		case filepath.IsAbs(x):
			xn := s.p.norm(x)
			if n == xn || strings.HasPrefix(n, strings.TrimRight(xn, `\/`)+string(filepath.Separator)) {
				return true
			}
		case strings.ToLower(x) == base:
			return true
		}
	}
	return false
}

// plan is what one category will delete.
type plan struct {
	c     cat
	found []item
	// tidy are folders emptied of empty subfolders afterwards; whole are
	// removed too when empty (first-level folders of a temporary folder).
	tidy  []string
	whole []string
	// bin: the Recycle Bin, with its size and count measured before.
	bin           bool
	rsize, rcount int64
}

// Clean empties the chosen categories.
func (s *Service) Clean(ctx context.Context, ids, skip []string, progress func(core.CleanProgress)) (core.CleanResult, error) {
	if progress == nil {
		progress = func(core.CleanProgress) {}
	}
	o := s.Options()
	byID := map[string]cat{}
	for _, c := range s.p.categories() {
		byID[c.id] = c
	}
	admin := s.p.admin()
	res := core.CleanResult{Per: map[string]int64{}}
	progress(core.CleanProgress{Current: "Checking which folders running programs are using…"})
	procs := s.p.procs()
	running := names(procs)
	inUse := s.users(procs)
	var plans []plan
	var total, totalBytes int64
	for _, id := range ids {
		c, ok := byID[id]
		switch {
		case !ok || c.refused != "":
			continue
		case c.admin && !admin:
			res.SkippedAdmin = append(res.SkippedAdmin, c.label)
			continue
		case c.process != "" && running[c.process]:
			res.Busy = append(res.Busy, c.label)
			continue
		}
		pl := plan{c: c}
		if c.recycle {
			if size, n, ok := s.p.recycleInfo(); ok {
				pl.bin, pl.rsize, pl.rcount = true, size, n
				plans = append(plans, pl)
				total += n
				totalBytes += size
				continue
			}
		}
		dirs, files := s.expand(c)
		if c.temp {
			for _, d := range dirs {
				rows, lz := s.entries(ctx, d, o, inUse)
				var whole []string
				for _, r := range rows {
					if r.Status != "clean" || slices.Contains(skip, r.Key()) {
						continue
					}
					if r.Kind == "files" {
						pl.found = append(pl.found, lz.items...)
					} else {
						whole = append(whole, r.Path)
					}
				}
				_, _, found, _ := s.walk(ctx, whole, true)
				pl.found = append(pl.found, found...)
				pl.whole = append(pl.whole, whole...)
			}
		} else {
			_, _, found, _ := s.walk(ctx, dirs, true)
			pl.found = found
			pl.tidy = dirs
			for _, f := range files {
				if info, err := os.Lstat(f); err == nil {
					pl.found = append(pl.found, item{f, info.Size()})
				}
			}
		}
		for _, f := range pl.found {
			total++
			totalBytes += f.size
		}
		plans = append(plans, pl)
	}
	if err := ctx.Err(); err != nil {
		res.Cancelled = true
		s.record(ctx, res)
		return res, nil
	}
	pr := core.CleanProgress{Total: total, TotalBytes: totalBytes}
	start, last := s.now(), time.Time{}
	tick := func(force bool) {
		now := s.now()
		if !force && now.Sub(last) < 150*time.Millisecond {
			return
		}
		last = now
		el := now.Sub(start).Seconds()
		if el > 0 {
			pr.Rate = int64(float64(pr.Deleted) / el)
		}
		pr.Left = 0
		if pr.Rate > 1 {
			pr.Left = time.Duration(float64(pr.Total-pr.Deleted-pr.Skipped)/float64(pr.Rate)) * time.Second
		}
		progress(pr)
	}
	for _, pl := range plans {
		if ctx.Err() != nil {
			break
		}
		before := pr.Freed
		if pl.bin {
			pr.Current = pl.c.label
			if err := s.p.emptyRecycle(); err == nil {
				pr.Freed += pl.rsize
				pr.Deleted += pl.rcount
			} else {
				pr.Skipped += pl.rcount
			}
			res.Per[pl.c.id] = pr.Freed - before
			tick(true)
			continue
		}
		for _, f := range pl.found {
			if ctx.Err() != nil {
				break
			}
			if pl.c.temp {
				pr.Current = short(filepath.Dir(f.path))
			} else {
				pr.Current = pl.c.label
			}
			if err := os.Remove(f.path); err == nil || errors.Is(err, fs.ErrNotExist) {
				pr.Deleted++
				pr.Freed += f.size
			} else {
				pr.Skipped++
			}
			tick(false)
		}
		for _, d := range pl.tidy {
			s.removeEmpty(d, false)
		}
		for _, d := range pl.whole {
			s.removeEmpty(d, true)
		}
		res.Per[pl.c.id] = pr.Freed - before
		tick(true)
	}
	res.Freed, res.Deleted, res.Skipped = pr.Freed, pr.Deleted, pr.Skipped
	res.Cancelled = ctx.Err() != nil
	tick(true)
	s.record(context.WithoutCancel(ctx), res)
	return res, nil
}

// removeEmpty deletes empty subfolders, deepest first, never through links;
// the folder itself only when root is true.
func (s *Service) removeEmpty(dir string, root bool) {
	var visit func(d string)
	visit = func(d string) {
		list, err := os.ReadDir(d)
		if err != nil {
			return
		}
		for _, e := range list {
			p := filepath.Join(d, e.Name())
			info, err := os.Lstat(p)
			if err != nil || !info.IsDir() || s.p.link(p, info) {
				continue
			}
			visit(p)
			_ = os.Remove(p) // only works when it ended up empty
		}
	}
	visit(dir)
	if root {
		_ = os.Remove(dir)
	}
}

func (s *Service) record(ctx context.Context, r core.CleanResult) {
	if s.rec == nil {
		return
	}
	a := core.Activity{Kind: "optimizer.cleanup", Title: "Cleanup", Outcome: core.OutcomeSuccess,
		Summary: HumanBytes(r.Freed) + " freed; " + plural(r.Deleted, "file") + " deleted."}
	if r.Freed > 0 {
		a.X = core.Tally{K: "freed", B: r.Freed}
	}
	var lines []string
	for id, b := range r.Per {
		lines = append(lines, id+": "+HumanBytes(b))
	}
	sort.Strings(lines)
	if r.Skipped > 0 {
		a.Summary += " " + plural(r.Skipped, "file") + " in use were skipped."
	}
	if len(r.Busy) > 0 {
		a.Summary += " Skipped because they're open: " + strings.Join(r.Busy, ", ") + "."
	}
	if len(r.SkippedAdmin) > 0 {
		a.Summary += " Needed administrator rights: " + strings.Join(r.SkippedAdmin, ", ") + "."
	}
	if r.Cancelled {
		a.Title, a.Outcome = "Cleanup stopped", core.OutcomeCancelled
		a.Summary = "Stopped. " + a.Summary
	}
	a.Details = strings.Join(lines, "\n")
	if _, err := s.rec.AddActivity(ctx, a); err != nil {
		s.log.Warn("couldn't record the cleanup", "err", err)
	}
}

func plural(n int64, w string) string {
	if n == 1 {
		return "1 " + w
	}
	return fmt.Sprintf("%d %ss", n, w)
}

// HumanBytes is StellarHub's size: "2.8 GB" from 1 GB, else whole MB.
func HumanBytes(n int64) string {
	if n >= 1e9 {
		return fmt.Sprintf("%.1f GB", float64(n)/1e9)
	}
	return fmt.Sprintf("%.0f MB", math.Round(float64(max(n, 0))/1e6))
}

var pathRE = regexp.MustCompile(`(?:[A-Za-z]:\\|/)[^"'<>|*?\r\n]*`)

// cmdPaths are the absolute paths in a program's arguments. A path may hold
// spaces, so inside one argument it is also cut where another path starts.
// More paths only ever keep more folders.
func cmdPaths(args []string, sep string) []string {
	var out []string
	start := regexp.MustCompile(`(?:^|[\s=,])(?:[A-Za-z]:\\|/)`)
	for _, a := range args {
		for _, m := range pathRE.FindAllString(a, -1) {
			for _, piece := range strings.Split(m, sep) {
				idx := start.FindAllStringIndex(piece, -1)
				var starts []int
				for _, ix := range idx {
					st := ix[0]
					if st < len(piece) && (piece[st] == ' ' || piece[st] == '\t' || piece[st] == '=' || piece[st] == ',') {
						st++
					}
					starts = append(starts, st)
				}
				for i, st := range starts {
					out = append(out, strings.TrimSpace(piece[st:]))
					if i+1 < len(starts) {
						out = append(out, strings.TrimSpace(piece[st:starts[i+1]]))
					}
				}
			}
		}
	}
	var keep []string
	for _, x := range out {
		if x != "" && x != "/" {
			keep = append(keep, x)
		}
	}
	return keep
}
