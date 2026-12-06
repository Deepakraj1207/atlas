package storage

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/deepakraj1207/atlas/internal/core"
)

// Each scan leaves a summary of its target (the heavy folders and the
// files over 300 MB), with the previous one and the totals of the last 24
// scans: Compare reads them, and the Map shows when the last scan ran.
// StellarHub's format (v2), one file per target.

type snapshot struct {
	V      int                 `json:"v"`
	Target string              `json:"target"`
	When   float64             `json:"when"` // Unix seconds
	Size   int64               `json:"size"`
	Files  int64               `json:"files"`
	Dirs   map[string][2]int64 `json:"dirs"` // path -> [size, files]
	Big    [][3]any            `json:"big"`  // [path, size, mtime seconds]
}

type snapFile struct {
	Last    *snapshot    `json:"last"`
	Prev    *snapshot    `json:"prev"`
	History [][2]float64 `json:"history"` // [when, size]
}

const (
	snapDirFloor = 50 << 20  // folders from this size are kept (or 0.05% of the total)
	snapBigFloor = 300 << 20 // files from this size are kept
	snapDepth    = 7
	snapHistory  = 24
	changeFloor  = 64 << 20 // smaller changes aren't listed
)

func oldKey(target string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(target) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	k := strings.Trim(b.String(), "_")
	if k == "" {
		return "root"
	}
	return k
}

func normCase(p string) string {
	if runtime.GOOS == "windows" {
		return strings.ToLower(p)
	}
	return p
}

// key is the summary's file name: readable, plus a hash of the whole path
// ("C:\a b" and "C:\a_b" mustn't share one).
func key(target string) string {
	sum := sha1.Sum([]byte(normCase(cleanTarget(target))))
	k := oldKey(target)
	if r := []rune(k); len(r) > 60 {
		k = string(r[:60])
	}
	return k + "-" + hex.EncodeToString(sum[:])[:10]
}

func (s *Service) snapPath(target string) string {
	if s.data == "" {
		return ""
	}
	return filepath.Join(s.data, key(target)+".json")
}

func readSnap(path string) *snapFile {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var f snapFile
	if json.Unmarshal(b, &f) != nil {
		return nil
	}
	return &f
}

func writeSnap(path string, f *snapFile) error {
	b, err := json.Marshal(f)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	fh, err := os.Create(tmp)
	if err != nil {
		return err
	}
	_, err = fh.Write(b)
	if err == nil {
		err = fh.Sync()
	}
	if cerr := fh.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}

func unix(t time.Time) float64 { return float64(t.UnixNano()) / 1e9 }

func fromUnix(f float64) time.Time {
	sec, frac := math.Modf(f)
	return time.Unix(int64(sec), int64(frac*1e9))
}

// saveSnapshot keeps the scan's summary. Comparing is an extra: a failure
// here never breaks the scan.
func (s *Service) saveSnapshot(sc *core.StorageScan) {
	path := s.snapPath(sc.Target)
	if path == "" {
		return
	}
	root := sc.Root
	dirs := map[string][2]int64{}
	floor := max(int64(snapDirFloor), int64(float64(root.Size)*.0005))
	type item struct {
		n     *core.StorageNode
		depth int
	}
	stack := []item{{root, 0}}
	for len(stack) > 0 {
		it := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if it.n.Size < floor || it.depth > snapDepth {
			continue
		}
		dirs[it.n.Path] = [2]int64{it.n.Size, it.n.Files}
		for _, c := range it.n.Children {
			stack = append(stack, item{c, it.depth + 1})
		}
	}
	var bigs [][3]any
	for _, f := range sc.Largest {
		if f.Size >= snapBigFloor {
			bigs = append(bigs, [3]any{f.Path, f.Size, f.Mod.Unix()})
		}
	}
	when := unix(sc.Started.Add(sc.Took))
	snap := &snapshot{V: 2, Target: sc.Target, When: when, Size: root.Size, Files: root.Files, Dirs: dirs, Big: bigs}
	old := readSnap(path) // damaged: start again
	f := &snapFile{Last: snap}
	if old != nil {
		f.Prev, f.History = old.Last, old.History
	}
	f.History = append(f.History, [2]float64{when, float64(root.Size)})
	if len(f.History) > snapHistory {
		f.History = f.History[len(f.History)-snapHistory:]
	}
	if err := writeSnap(path, f); err != nil {
		s.log.Warn("keep the storage scan's summary", "error", err)
	}
}

// LastScan is when the last scan of target ran and what it found, or nil.
func (s *Service) LastScan(ctx context.Context, target string) *core.StorageLast {
	path := s.snapPath(target)
	if path == "" {
		return nil
	}
	f := readSnap(path)
	if f == nil || f.Last == nil || f.Last.When == 0 {
		return nil
	}
	if f.Last.Target != "" && normCase(cleanTarget(f.Last.Target)) != normCase(cleanTarget(target)) {
		return nil
	}
	t := f.Last.Target
	if t == "" {
		t = cleanTarget(target)
	}
	return &core.StorageLast{Target: t, When: fromUnix(f.Last.When), Size: f.Last.Size, Files: f.Last.Files}
}

// Compare reads the last two scans of target: the folders that changed by
// 64 MB or more (a parent left out when one of its folders explains 80% of
// its change), and the files over 300 MB that are new.
func (s *Service) Compare(ctx context.Context, target string) (core.StorageCompare, error) {
	var out core.StorageCompare
	path := s.snapPath(target)
	if path == "" {
		return out, errors.New("ATLAS has no data folder to keep scans in")
	}
	f := readSnap(path)
	if f == nil || f.Last == nil {
		return out, nil
	}
	for _, h := range f.History {
		out.History = append(out.History, core.StorageHistoryPoint{When: fromUnix(h[0]), Size: int64(h[1])})
	}
	cur, prev := f.Last, f.Prev
	if prev == nil || prev.V != 2 { // an older format can't be compared
		return out, nil
	}
	out.Prev, out.Now = fromUnix(prev.When), fromUnix(cur.When)
	out.Delta, out.DFiles = cur.Size-prev.Size, cur.Files-prev.Files
	root := normCase(strings.TrimRight(cur.Target, `\/`))
	seen := map[string]bool{}
	var changes []core.StorageChange
	for _, m := range []map[string][2]int64{prev.Dirs, cur.Dirs} {
		for p := range m {
			if seen[p] {
				continue
			}
			seen[p] = true
			if normCase(strings.TrimRight(p, `\/`)) == root {
				continue // the root is the total: it's already in the header
			}
			a, b := prev.Dirs[p], cur.Dirs[p]
			if d := b[0] - a[0]; abs(d) >= changeFloor {
				changes = append(changes, core.StorageChange{Path: p, Delta: d, DFiles: b[1] - a[1]})
			}
		}
	}
	byChange(changes)
	var picked []core.StorageChange
	sep := string(filepath.Separator)
	under := func(p string) string { return strings.ToLower(strings.TrimRight(p, `\/`)) + sep }
	for _, c := range changes {
		pl := under(c.Path)
		redundant := false
		for _, q := range picked {
			if strings.HasPrefix(strings.ToLower(q.Path), pl) && float64(abs(q.Delta)) >= float64(abs(c.Delta))*.8 {
				redundant = true
				break
			}
		}
		if redundant {
			continue
		}
		kept := picked[:0:0]
		for _, q := range picked {
			if !(strings.HasPrefix(pl, under(q.Path)) && float64(abs(c.Delta)) >= float64(abs(q.Delta))*.8) {
				kept = append(kept, q)
			}
		}
		picked = append(kept, c)
		if len(picked) >= 14 {
			break
		}
	}
	byChange(picked)
	out.Changes = picked
	for _, b := range cur.Big {
		p, _ := b[0].(string)
		size, _ := b[1].(float64)
		mod, _ := b[2].(float64)
		if mod > prev.When {
			out.NewBig = append(out.NewBig, core.StorageNewFile{Path: p, Size: int64(size), Mod: fromUnix(mod)})
		}
	}
	sort.SliceStable(out.NewBig, func(i, j int) bool { return out.NewBig[i].Size > out.NewBig[j].Size })
	out.NewBig = out.NewBig[:min(len(out.NewBig), 12)]
	return out, nil
}

func byChange(c []core.StorageChange) {
	sort.SliceStable(c, func(i, j int) bool {
		if abs(c[i].Delta) != abs(c[j].Delta) {
			return abs(c[i].Delta) > abs(c[j].Delta)
		}
		return c[i].Path < c[j].Path
	})
}

func abs(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}
