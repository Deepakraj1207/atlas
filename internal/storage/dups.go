package storage

import (
	"context"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

	"golang.org/x/crypto/blake2b"

	"github.com/deepakraj1207/atlas/internal/core"
)

// Duplicates, as StellarHub finds them: files of the same size, then the
// same start and end (64 KB each), then the same content. Files in the
// system's own folders and in program and game folders are left out:
// programs keep identical files on purpose, and deleting a "copy" breaks
// them. The search stops at 300 groups and keeps the 200 that free most.

const (
	dupStop    = 300
	dupKeep    = 200
	partBlock  = 64 << 10
	wholeFloor = 2 * partBlock // smaller files are read whole by the partial hash
	readBlock  = 4 << 20
)

// dupSkipped is true for files the search never offers.
func dupSkipped(path string) bool {
	low := strings.ToLower(path) + string(filepath.Separator)
	if runtime.GOOS == "windows" {
		low = strings.ReplaceAll(low, "/", `\`)
		for _, k := range []string{`\windows\`, `\$recycle.bin\`, `\system volume information\`, `\windowsapps\`, `\winsxs\`,
			`\program files\`, `\program files (x86)\`, `\programdata\`, `\appdata\`,
			`\steamapps\`, `\steamlibrary\`, `\steam\`, `\epic games\`, `\gog games\`, `\gog galaxy\`,
			`\xboxgames\`, `\riot games\`, `\ea games\`, `\origin games\`, `\ubisoft game launcher\`,
			`\battle.net\`, `\games\`, `\node_modules\`, `\site-packages\`} {
			if strings.Contains(low, k) {
				return true
			}
		}
		for _, env := range []string{"ProgramFiles", "ProgramFiles(x86)", "ProgramW6432", "ProgramData", "APPDATA", "LOCALAPPDATA"} {
			if root := os.Getenv(env); root != "" && strings.HasPrefix(low, strings.ToLower(strings.TrimRight(root, `\`))+`\`) {
				return true
			}
		}
		return false
	}
	// The same folders where Linux and macOS keep them.
	for _, k := range []string{"/usr/", "/lib/", "/lib32/", "/lib64/", "/bin/", "/sbin/", "/boot/", "/etc/", "/opt/", "/snap/",
		"/var/lib/", "/nix/", "/proc/", "/sys/", "/.local/share/trash/", "/applications/", "/library/", "/system/"} {
		if strings.HasPrefix(low, k) {
			return true
		}
	}
	for _, k := range []string{"/.local/", "/.cache/", "/.config/", "/.var/app/", "/.cargo/", "/.rustup/", "/go/pkg/",
		"/steamapps/", "/steamlibrary/", "/steam/", "/games/", "/node_modules/", "/site-packages/", "/.wine/", "/library/"} {
		if strings.Contains(low, k) {
			return true
		}
	}
	return false
}

// Duplicates compares files (at least minMB each) by content.
func (s *Service) Duplicates(ctx context.Context, files []core.StorageFile, minMB int, progress func(core.StorageDupProgress)) (core.StorageDups, error) {
	out := core.StorageDups{MinMB: minMB}
	minB := int64(minMB) << 20
	bySize := map[int64][]core.StorageFile{}
	for _, f := range files {
		if f.Size >= minB && f.Size > 0 {
			bySize[f.Size] = append(bySize[f.Size], f)
		}
	}
	type sizeGroup struct {
		size  int64
		files []core.StorageFile
	}
	var groups []sizeGroup
	for size, lst := range bySize {
		if len(lst) < 2 {
			continue
		}
		var keep []core.StorageFile
		for _, f := range lst {
			if dupSkipped(f.Path) {
				out.SkippedPrograms++
			} else {
				keep = append(keep, f)
			}
		}
		if len(keep) > 1 {
			sort.SliceStable(keep, func(i, j int) bool { return keep[i].Path < keep[j].Path })
			groups = append(groups, sizeGroup{size, keep})
		}
	}
	sort.SliceStable(groups, func(i, j int) bool {
		a, b := groups[i].size*int64(len(groups[i].files)-1), groups[j].size*int64(len(groups[j].files)-1)
		if a != b {
			return a > b
		}
		return groups[i].size > groups[j].size
	})
	var total int64
	for _, g := range groups {
		total += g.size * int64(len(g.files))
	}
	total = max(total, 1)

	var paths []string
	for _, g := range groups {
		paths = append(paths, g.files[0].Path)
	}
	workers := s.dupWorkers(paths)
	ahead := workers * 4
	halt, stop := context.WithCancel(ctx)
	defer stop()
	sem := make(chan struct{}, workers)
	results := make([]chan [][]core.StorageFile, len(groups))
	start := func(i int) {
		ch := make(chan [][]core.StorageFile, 1)
		results[i] = ch
		g := groups[i]
		go func() { ch <- s.sameContent(halt, sem, g.size, g.files) }()
	}
	var found []core.StorageDupGroup
	var done int64
	for i := range groups {
		if err := ctx.Err(); err != nil {
			return core.StorageDups{}, err
		}
		for j := i; j < min(len(groups), i+ahead); j++ {
			if results[j] == nil {
				start(j)
			}
		}
		var sets [][]core.StorageFile
		select {
		case sets = <-results[i]:
		case <-ctx.Done():
			return core.StorageDups{}, ctx.Err()
		}
		results[i] = nil
		for _, set := range sets {
			sort.SliceStable(set, func(a, b int) bool {
				if !set[a].Mod.Equal(set[b].Mod) {
					return set[a].Mod.Before(set[b].Mod) // the oldest copy is kept
				}
				return set[a].Path < set[b].Path
			})
			first := set[0]
			g := core.StorageDupGroup{Name: first.Name, Size: first.Size, Ext: first.Ext, Type: core.StorageFileType(first.Name, first.Ext)}
			for _, f := range set {
				g.Copies = append(g.Copies, core.StorageCopy{Path: f.Path, Dir: filepath.Dir(f.Path), Mod: f.Mod})
			}
			found = append(found, g)
		}
		done += groups[i].size * int64(len(groups[i].files))
		if progress != nil {
			progress(core.StorageDupProgress{Frac: float64(done) / float64(total), Path: groups[i].files[len(groups[i].files)-1].Path, Groups: len(found)})
		}
		if len(found) >= dupStop {
			break
		}
	}
	if err := ctx.Err(); err != nil {
		return core.StorageDups{}, err
	}
	sort.SliceStable(found, func(i, j int) bool {
		return found[i].Size*int64(len(found[i].Copies)-1) > found[j].Size*int64(len(found[j].Copies)-1)
	})
	for _, g := range found {
		out.Wasted += g.Size * int64(len(g.Copies)-1)
	}
	out.Groups = found[:min(len(found), dupKeep)]
	return out, nil
}

// sameContent splits files of one size into sets with the same content.
func (s *Service) sameContent(ctx context.Context, sem chan struct{}, size int64, files []core.StorageFile) [][]core.StorageFile {
	hashAll := func(lst []core.StorageFile, h func(string) (string, error)) map[string][]core.StorageFile {
		out := map[string][]core.StorageFile{}
		var mu sync.Mutex
		var wg sync.WaitGroup
		for _, f := range lst {
			wg.Add(1)
			go func(f core.StorageFile) {
				defer wg.Done()
				select {
				case sem <- struct{}{}:
				case <-ctx.Done():
					return
				}
				defer func() { <-sem }()
				sum, err := h(f.Path)
				if err != nil { // unreadable or gone: not a match
					return
				}
				mu.Lock()
				out[sum] = append(out[sum], f)
				mu.Unlock()
			}(f)
		}
		wg.Wait()
		return out
	}
	slot := "start"
	if size > wholeFloor {
		slot = "start+end"
	}
	var sets [][]core.StorageFile
	for _, part := range hashAll(files, func(p string) (string, error) {
		return s.hashes.remembered(p, slot, func() (string, error) { return partHash(p, size) })
	}) {
		if len(part) < 2 {
			continue
		}
		if size <= wholeFloor { // the partial hash already read all of it
			sets = append(sets, part)
			continue
		}
		for _, whole := range hashAll(part, func(p string) (string, error) {
			return s.hashes.remembered(p, "whole", func() (string, error) { return fullHash(ctx, p) })
		}) {
			if len(whole) > 1 {
				sets = append(sets, whole)
			}
		}
	}
	sort.SliceStable(sets, func(i, j int) bool { return sets[i][0].Path < sets[j][0].Path })
	return sets
}

func partHash(path string, size int64) (string, error) {
	fh, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer fh.Close()
	h, _ := blake2b.New(16, nil)
	buf := make([]byte, partBlock)
	n, err := io.ReadFull(fh, buf)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return "", err
	}
	h.Write(buf[:n])
	if size > wholeFloor {
		if _, err := fh.Seek(-partBlock, io.SeekEnd); err != nil {
			return "", err
		}
		n, err = io.ReadFull(fh, buf)
		if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
			return "", err
		}
		h.Write(buf[:n])
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func fullHash(ctx context.Context, path string) (string, error) {
	fh, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer fh.Close()
	h, _ := blake2b.New(20, nil)
	buf := make([]byte, readBlock)
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		n, err := fh.Read(buf)
		h.Write(buf[:n])
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// dupWorkers: one file at a time on a spinning disk (several readers make
// it seek back and forth), six on SSDs, three when it can't be told.
func (s *Service) dupWorkers(paths []string) int {
	seen := map[string]bool{}
	var pens []*bool
	for _, p := range paths {
		v := volumeOf(p)
		if seen[v] {
			continue
		}
		seen[v] = true
		pens = append(pens, s.seek(p))
	}
	all := len(pens) > 0
	for _, x := range pens {
		if x != nil && *x {
			return 1
		}
		if x == nil {
			all = false
		}
	}
	if all {
		return 6
	}
	return 3
}

// hashCache keeps the hashes of earlier searches while the program runs, so
// a search run again reads only the files that changed. A hash is used
// again only while the file is provably the same one, unchanged (see
// identity); a hash is kept only if the file didn't change while read.
type hashCache struct {
	mu sync.Mutex
	m  map[string]hashEntry
}

type hashEntry struct {
	id    string
	slots map[string]string
}

const hashCacheMax = 200_000

func (c *hashCache) remembered(path, slot string, compute func() (string, error)) (string, error) {
	k := normCase(path)
	before, ok := identity(path)
	if ok {
		c.mu.Lock()
		if e, hit := c.m[k]; hit && e.id == before {
			if v, hit := e.slots[slot]; hit {
				c.mu.Unlock()
				return v, nil
			}
		}
		c.mu.Unlock()
	}
	v, err := compute()
	if err != nil {
		return "", err
	}
	if after, ok2 := identity(path); ok && ok2 && after == before {
		c.mu.Lock()
		if c.m == nil || len(c.m) >= hashCacheMax {
			c.m = map[string]hashEntry{}
		}
		e, hit := c.m[k]
		if !hit || e.id != before {
			e = hashEntry{id: before, slots: map[string]string{}}
			c.m[k] = e
		}
		e.slots[slot] = v
		c.mu.Unlock()
	}
	return v, nil
}
