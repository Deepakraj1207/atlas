// Package storage is the Storage Checker's engine, after StellarHub's: it
// walks a drive or a folder in parallel, adds up every folder's size and
// file types, keeps the large files by name, finds duplicates by content,
// compares a scan with the previous one, and sends files to the Recycle
// Bin (or the Trash) with a way back. Scanning only reads. It stays on one
// drive and never follows links, so it can't loop or count a file twice
// through a shortcut.
package storage

import (
	"container/heap"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/sysmon"
)

// bigKeep is how many of the biggest files a scan collects; the Largest
// tab shows core.StorageLargestKept of them.
const bigKeep = 400

// Service implements core.StorageService.
type Service struct {
	home   string
	data   string // where the scans' summaries are kept, for Compare
	rec    core.ActivityRecorder
	log    *slog.Logger
	open   func(path string) error
	drives func() []core.DiskStats
	now    func() time.Time
	safety *safety
	bin    recycler
	hashes hashCache
	// seek says whether a file's drive spins (true), doesn't (false) or
	// can't be told (nil): the duplicate search reads one file at a time
	// on a spinning disk.
	seek func(path string) *bool
	// dupSkip is the duplicate search's rule for folders it leaves out.
	dupSkip func(path string) bool
}

// New creates the service. home is the user's home folder, dataDir ATLAS's
// data folder.
func New(home, dataDir string, rec core.ActivityRecorder, log *slog.Logger) *Service {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	data := ""
	if dataDir != "" {
		data = filepath.Join(dataDir, "storage")
	}
	return &Service{
		home: home, data: data, rec: rec, log: log,
		open: reveal, drives: sysmon.Drives, now: time.Now,
		safety: newSafety(home, dataDir), bin: newRecycler(home), seek: seekPenalty, dupSkip: dupSkipped,
	}
}

// Places lists the drives (the system's first) and, outside Windows, the
// home folder.
func (s *Service) Places(ctx context.Context) []core.StoragePlace {
	var out []core.StoragePlace
	for _, d := range s.drives() {
		label := d.Mount
		if d.Label != "" {
			label += " " + d.Label
		}
		path := d.Mount
		if len(path) == 2 && path[1] == ':' {
			path += string(filepath.Separator)
		}
		out = append(out, core.StoragePlace{Label: label, Path: path, Total: d.Total, Free: d.Free, Drive: true, System: systemDrive(path)})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].System && !out[j].System })
	if s.home != "" && runtime.GOOS != "windows" {
		t, f := diskSpace(s.home)
		out = append(out, core.StoragePlace{Label: "Your home folder", Path: s.home, Total: t, Free: f})
	}
	return out
}

// Reveal shows a file (selected, on Windows) or a folder in the file manager.
func (s *Service) Reveal(path string) error {
	if _, err := os.Stat(path); err != nil {
		if st, err := os.Stat(filepath.Dir(path)); err != nil || !st.IsDir() {
			return errors.New("not found: it may no longer exist")
		}
		path = filepath.Dir(path)
	}
	return s.open(path)
}

type scanner struct {
	ctx     context.Context
	dev     uint64
	sem     chan struct{}
	wg      sync.WaitGroup
	files   atomic.Int64
	folders atomic.Int64
	bytes   atomic.Int64
	skipped atomic.Int64
	current atomic.Value // string
	mu      sync.Mutex
	big     fileHeap
	exts    map[string]*extTotal
}

type extTotal struct{ size, count int64 }

// Scan walks root and adds everything up. A cancelled scan returns ctx's
// error and nothing else: the views keep the scan they had.
func (s *Service) Scan(ctx context.Context, root string, progress func(core.StorageProgress)) (*core.StorageScan, error) {
	root = cleanTarget(root)
	st, err := os.Stat(root)
	if err != nil || !st.IsDir() {
		return nil, errors.New("the folder " + root + " doesn't exist")
	}
	sc := &scanner{ctx: ctx, dev: deviceOf(st), sem: make(chan struct{}, max(runtime.NumCPU()*2, 8)), exts: map[string]*extTotal{}}
	sc.current.Store(root)
	started := s.now()
	t0 := time.Now()
	total, free := diskSpace(root)
	whole := isDriveRoot(root)
	var expect int64
	if whole && total > free {
		expect = int64(total - free)
	}
	top := &core.StorageNode{Name: root, Path: root}

	stop := make(chan struct{})
	var reporter sync.WaitGroup
	if progress != nil {
		reporter.Add(1)
		go func() {
			defer reporter.Done()
			tick := time.NewTicker(120 * time.Millisecond)
			defer tick.Stop()
			for {
				select {
				case <-stop:
					return
				case <-tick.C:
					progress(sc.progress(time.Since(t0), expect))
				}
			}
		}()
	}
	sc.wg.Add(1)
	sc.walk(top)
	sc.wg.Wait()
	close(stop)
	reporter.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	finish(top)
	out := &core.StorageScan{
		Target: root, WholeDrive: whole, Root: top,
		Started: started, Took: time.Since(t0),
		Skipped:   int(sc.skipped.Load()),
		DiskTotal: total, DiskFree: free,
	}
	big := append(fileHeap(nil), sc.big...)
	sort.SliceStable(big, func(i, j int) bool { return big[i].Size > big[j].Size })
	out.Largest = big[:min(len(big), core.StorageLargestKept)]
	out.Types = typeTotals(sc.exts)
	if progress != nil {
		p := sc.progress(time.Since(t0), expect)
		p.Frac = 1
		progress(p)
	}
	s.saveSnapshot(out)
	return out, nil
}

func (sc *scanner) progress(el time.Duration, expect int64) core.StorageProgress {
	cur, _ := sc.current.Load().(string)
	p := core.StorageProgress{Files: sc.files.Load(), Folders: sc.folders.Load(), Bytes: sc.bytes.Load(), Current: cur}
	secs := el.Seconds()
	if expect > 0 {
		p.Frac, p.Exact = min(.99, float64(p.Bytes)/float64(expect)), true
	} else {
		p.Frac = min(.95, 1-1/(1+secs/20))
	}
	p.Rate = float64(p.Files) / max(secs, .1)
	return p
}

// walk reads one folder, then its subfolders: in new goroutines while
// there's room, otherwise in this one.
func (sc *scanner) walk(n *core.StorageNode) {
	defer sc.wg.Done()
	if sc.ctx.Err() != nil {
		return
	}
	sc.folders.Add(1)
	sc.current.Store(n.Path)
	ents, err := os.ReadDir(n.Path)
	if err != nil && len(ents) == 0 {
		n.Denied = true
		sc.skipped.Add(1)
		return
	}
	exts := map[string]*extTotal{}
	var subdirs []*core.StorageNode
	var big []*core.StorageFile
	var nb int64
	for _, e := range ents {
		p := filepath.Join(n.Path, e.Name())
		switch {
		case e.IsDir():
			info, err := e.Info()
			if err != nil || !sameDevice(info, sc.dev) {
				continue
			}
			subdirs = append(subdirs, &core.StorageNode{Name: e.Name(), Path: p, Parent: n})
		case e.Type().IsRegular():
			info, err := e.Info()
			if err != nil || cloudOnly(info) { // a OneDrive placeholder isn't stored on this disk
				continue
			}
			name, size := e.Name(), info.Size()
			ext := core.StorageExt(name)
			typ := core.StorageFileType(name, ext)
			n.Files++
			nb += size
			if mod := info.ModTime(); mod.After(n.Mod) {
				n.Mod = mod
			}
			x := exts[ext]
			if x == nil {
				x = &extTotal{}
				exts[ext] = x
			}
			x.size += size
			x.count++
			if size >= core.StorageFileMin {
				big = append(big, &core.StorageFile{Path: p, Name: name, Size: size, Mod: info.ModTime(), Ext: ext, Type: typ, Dir: n})
			} else {
				n.Small.Size += size
				n.Small.Count++
				if n.Small.Cats == nil {
					n.Small.Cats = map[string]int64{}
				}
				n.Small.Cats[typ] += size
			}
		}
		// Links, junctions, devices and pipes are skipped.
	}
	n.Own = nb
	n.Big = big
	n.Children = subdirs
	sc.files.Add(n.Files)
	sc.bytes.Add(nb)
	sc.mu.Lock()
	for e, x := range exts {
		t := sc.exts[e]
		if t == nil {
			t = &extTotal{}
			sc.exts[e] = t
		}
		t.size += x.size
		t.count += x.count
	}
	for _, f := range big {
		if sc.big.Len() < bigKeep {
			heap.Push(&sc.big, f)
		} else if f.Size > sc.big[0].Size {
			sc.big[0] = f
			heap.Fix(&sc.big, 0)
		}
	}
	sc.mu.Unlock()
	for _, c := range subdirs {
		sc.wg.Add(1)
		select {
		case sc.sem <- struct{}{}:
			go func(c *core.StorageNode) {
				defer func() { <-sc.sem }()
				sc.walk(c)
			}(c)
		default:
			sc.walk(c)
		}
	}
}

// finish adds sizes, counts, dates and types up from the bottom, and sorts
// each folder's subfolders and files biggest first. It walks without
// recursion: some trees are very deep.
func finish(root *core.StorageNode) {
	var order []*core.StorageNode
	stack := []*core.StorageNode{root}
	for len(stack) > 0 {
		d := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		order = append(order, d)
		stack = append(stack, d.Children...)
	}
	for i := len(order) - 1; i >= 0; i-- {
		d := order[i]
		cats := map[string]int64{}
		for _, f := range d.Big {
			cats[f.Type] += f.Size
		}
		for t, b := range d.Small.Cats {
			cats[t] += b
		}
		d.Size = d.Own
		for _, c := range d.Children {
			d.Size += c.Size
			d.Files += c.Files
			d.Dirs += 1 + c.Dirs
			if c.Mod.After(d.Mod) {
				d.Mod = c.Mod
			}
			for t, b := range c.Cats {
				cats[t] += b
			}
		}
		d.Cats = cats
		sort.SliceStable(d.Children, func(i, j int) bool { return d.Children[i].Size > d.Children[j].Size })
		sort.SliceStable(d.Big, func(i, j int) bool { return d.Big[i].Size > d.Big[j].Size })
	}
}

// typeTotals groups the extensions by type, biggest first, each with its
// six largest extensions. As in StellarHub, an extension's type ignores
// the file's name (pagefile.sys counts with the .sys files here).
func typeTotals(exts map[string]*extTotal) []core.StorageTypeTotal {
	by := map[string]*core.StorageTypeTotal{}
	for e, x := range exts {
		t := core.StorageFileType("", e)
		b := by[t]
		if b == nil {
			b = &core.StorageTypeTotal{Type: t}
			by[t] = b
		}
		b.Size += x.size
		b.Count += x.count
		b.Exts = append(b.Exts, core.StorageExtTotal{Ext: e, Size: x.size})
	}
	out := make([]core.StorageTypeTotal, 0, len(by))
	for _, b := range by {
		sort.SliceStable(b.Exts, func(i, j int) bool {
			if b.Exts[i].Size != b.Exts[j].Size {
				return b.Exts[i].Size > b.Exts[j].Size
			}
			return b.Exts[i].Ext < b.Exts[j].Ext
		})
		b.Exts = b.Exts[:min(len(b.Exts), 6)]
		out = append(out, *b)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Size != out[j].Size {
			return out[i].Size > out[j].Size
		}
		return out[i].Type < out[j].Type
	})
	return out
}

// cleanTarget makes "C:" the drive's root, not its current folder.
func cleanTarget(p string) string {
	if len(p) == 2 && p[1] == ':' {
		p += string(filepath.Separator)
	}
	if a, err := filepath.Abs(p); err == nil {
		p = a
	}
	return filepath.Clean(p)
}

// fileHeap is a min-heap by size, so the smallest kept file goes first.
type fileHeap []*core.StorageFile

func (h fileHeap) Len() int           { return len(h) }
func (h fileHeap) Less(i, j int) bool { return h[i].Size < h[j].Size }
func (h fileHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *fileHeap) Push(x any)        { *h = append(*h, x.(*core.StorageFile)) }
func (h *fileHeap) Pop() any {
	old := *h
	x := old[len(old)-1]
	*h = old[:len(old)-1]
	return x
}

var _ core.StorageService = (*Service)(nil)
