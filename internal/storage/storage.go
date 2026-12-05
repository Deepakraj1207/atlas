// Package storage finds out what takes up disk space: it walks a folder in
// parallel, adds up every folder's size, and keeps the largest files. It
// only reads. It stays on one drive and never follows links, so it can't
// loop or count a file twice through a shortcut.
package storage

import (
	"container/heap"
	"context"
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

// keepLargest is how many of the biggest files a scan remembers.
const keepLargest = 100

// Service implements core.StorageService.
type Service struct {
	home   string
	open   func(path string) error
	drives func() []core.DiskStats
	now    func() time.Time
}

// New creates the service. home is the user's home folder.
func New(home string) *Service {
	return &Service{home: home, open: reveal, drives: sysmon.Drives, now: time.Now}
}

// Places lists the home folder and each drive.
func (s *Service) Places(ctx context.Context) []core.StoragePlace {
	var out []core.StoragePlace
	if s.home != "" {
		t, f := diskSpace(s.home)
		out = append(out, core.StoragePlace{Label: "Your home folder", Path: s.home, Total: t, Free: f})
	}
	for _, d := range s.drives() {
		label := d.Mount
		if d.Label != "" {
			label += " " + d.Label
		}
		path := d.Mount
		if len(path) == 2 && path[1] == ':' {
			path += string(filepath.Separator)
		}
		out = append(out, core.StoragePlace{Label: label, Path: path, Total: d.Total, Free: d.Free})
	}
	return out
}

// Reveal opens a folder in the file manager.
func (s *Service) Reveal(path string) error {
	if st, err := os.Stat(path); err != nil || !st.IsDir() {
		path = filepath.Dir(path)
	}
	return s.open(path)
}

type scanner struct {
	ctx      context.Context
	dev      uint64
	sem      chan struct{}
	wg       sync.WaitGroup
	files    atomic.Int64
	folders  atomic.Int64
	bytes    atomic.Int64
	skipped  atomic.Int64
	current  atomic.Value // string
	mu       sync.Mutex
	largest  fileHeap
	smallest atomic.Int64 // size a file must beat to be kept, once full
}

// Scan walks root and adds up the sizes.
func (s *Service) Scan(ctx context.Context, root string, progress func(core.StorageProgress)) (*core.StorageScan, error) {
	root = filepath.Clean(root)
	st, err := os.Stat(root)
	if err != nil {
		return nil, err
	}
	if !st.IsDir() {
		return nil, &os.PathError{Op: "scan", Path: root, Err: os.ErrInvalid}
	}
	sc := &scanner{ctx: ctx, dev: deviceOf(st), sem: make(chan struct{}, max(runtime.NumCPU()*2, 8))}
	sc.current.Store(root)
	started := s.now()
	top := &core.StorageNode{Name: root, Path: root}

	stop := make(chan struct{})
	var reporter sync.WaitGroup
	if progress != nil {
		reporter.Add(1)
		go func() {
			defer reporter.Done()
			tick := time.NewTicker(150 * time.Millisecond)
			defer tick.Stop()
			for {
				select {
				case <-stop:
					return
				case <-tick.C:
					progress(sc.progress())
				}
			}
		}()
	}

	sc.wg.Add(1)
	sc.walk(top)
	sc.wg.Wait()
	close(stop)
	reporter.Wait()

	total(top)
	out := &core.StorageScan{
		Root:      top,
		Started:   started,
		Took:      s.now().Sub(started),
		Skipped:   int(sc.skipped.Load()),
		Cancelled: ctx.Err() != nil,
	}
	out.DiskTotal, out.DiskFree = diskSpace(root)
	out.Largest = append([]core.StorageFile(nil), sc.largest...)
	sort.SliceStable(out.Largest, func(i, j int) bool { return out.Largest[i].Size > out.Largest[j].Size })
	if progress != nil {
		progress(sc.progress())
	}
	return out, nil
}

func (sc *scanner) progress() core.StorageProgress {
	cur, _ := sc.current.Load().(string)
	return core.StorageProgress{Files: sc.files.Load(), Folders: sc.folders.Load(), Bytes: sc.bytes.Load(), Current: cur}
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
	var subdirs []*core.StorageNode
	for _, e := range ents {
		p := filepath.Join(n.Path, e.Name())
		switch {
		case e.IsDir():
			info, err := e.Info()
			if err != nil || !sameDevice(info, sc.dev) {
				continue
			}
			c := &core.StorageNode{Name: e.Name(), Path: p, Parent: n}
			subdirs = append(subdirs, c)
		case e.Type().IsRegular():
			info, err := e.Info()
			if err != nil {
				continue
			}
			size := info.Size()
			n.Own += size
			n.Files++
			sc.files.Add(1)
			sc.bytes.Add(size)
			sc.keep(core.StorageFile{Path: p, Size: size, Mod: info.ModTime()})
		}
		// Links, junctions, devices and pipes are skipped.
	}
	n.Children = subdirs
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

func (sc *scanner) keep(f core.StorageFile) {
	if f.Size <= 0 || (sc.smallest.Load() > 0 && f.Size <= sc.smallest.Load()) {
		return
	}
	sc.mu.Lock()
	defer sc.mu.Unlock()
	heap.Push(&sc.largest, f)
	if sc.largest.Len() > keepLargest {
		heap.Pop(&sc.largest)
	}
	if sc.largest.Len() == keepLargest {
		sc.smallest.Store(sc.largest[0].Size)
	}
}

// total adds up sizes from the bottom and sorts each folder's subfolders,
// biggest first.
func total(n *core.StorageNode) {
	n.Size = n.Own // n.Files holds the files directly in it so far
	for _, c := range n.Children {
		total(c)
		n.Size += c.Size
		n.Files += c.Files
	}
	sort.SliceStable(n.Children, func(i, j int) bool { return n.Children[i].Size > n.Children[j].Size })
}

// fileHeap is a min-heap by size, so the smallest kept file is dropped first.
type fileHeap []core.StorageFile

func (h fileHeap) Len() int           { return len(h) }
func (h fileHeap) Less(i, j int) bool { return h[i].Size < h[j].Size }
func (h fileHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *fileHeap) Push(x any)        { *h = append(*h, x.(core.StorageFile)) }
func (h *fileHeap) Pop() any {
	old := *h
	x := old[len(old)-1]
	*h = old[:len(old)-1]
	return x
}

var _ core.StorageService = (*Service)(nil)
