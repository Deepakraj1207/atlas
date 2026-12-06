package storage

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

const mb = 1 << 20

func mk(t *testing.T, path string, size int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, make([]byte, size), 0o644); err != nil {
		t.Fatal(err)
	}
}

// sparse makes a large file without writing it.
func sparse(t *testing.T, path string, size int64) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(size); err != nil {
		t.Fatal(err)
	}
	f.Close()
}

// content writes size bytes made from seed, so files can match or differ.
func content(t *testing.T, path string, size int, seed byte, tail byte) {
	t.Helper()
	b := make([]byte, size)
	for i := range b {
		b[i] = seed + byte(i%251)
	}
	b[len(b)-1] = tail
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

type recorder struct {
	mu   sync.Mutex
	acts []core.Activity
}

func (r *recorder) AddActivity(_ context.Context, a core.Activity) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.acts = append(r.acts, a)
	return int64(len(r.acts)), nil
}

func newTest(t *testing.T) (*Service, *recorder, string) {
	t.Helper()
	base := t.TempDir()
	home := filepath.Join(base, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_DATA_HOME", filepath.Join(base, "share"))
	rec := &recorder{}
	return New(home, filepath.Join(base, "data"), rec, nil), rec, home
}

func TestScanAddsUpFoldersTypesAndLargeFiles(t *testing.T) {
	s, _, home := newTest(t)
	root := filepath.Join(home, "scan")
	mk(t, filepath.Join(root, "a.log"), 100)
	mk(t, filepath.Join(root, "videos", "film.mp4"), 3*mb)
	mk(t, filepath.Join(root, "videos", "clips", "c1.mp4"), 2*mb)
	mk(t, filepath.Join(root, "videos", "clips", "c2.mp4"), 300)
	mk(t, filepath.Join(root, "docs", "note.txt"), 10)
	mk(t, filepath.Join(root, "docs", "README"), 20)
	if err := os.MkdirAll(filepath.Join(root, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Symlink(root, filepath.Join(root, "docs", "loop")); err != nil { // never followed
			t.Fatal(err)
		}
	}
	var calls atomic.Int64
	res, err := s.Scan(context.Background(), root, func(core.StorageProgress) { calls.Add(1) })
	if err != nil {
		t.Fatal(err)
	}
	r := res.Root
	want := int64(100 + 5*mb + 300 + 30)
	if r.Size != want || r.Files != 6 || r.Own != 100 || r.Dirs != 4 {
		t.Errorf("root size %d (want %d) files %d own %d dirs %d", r.Size, want, r.Files, r.Own, r.Dirs)
	}
	if len(r.Children) != 3 || r.Children[0].Name != "videos" || r.Children[2].Name != "empty" {
		t.Fatalf("children: %+v", r.Children)
	}
	v := r.Children[0]
	if len(v.Big) != 1 || v.Big[0].Name != "film.mp4" || v.Big[0].Dir != v || v.Big[0].Type != "video" {
		t.Errorf("videos' files: %+v", v.Big)
	}
	clips := v.Children[0]
	if clips.Small.Count != 1 || clips.Small.Size != 300 || clips.Small.Cats["video"] != 300 || len(clips.Big) != 1 {
		t.Errorf("clips: %+v", clips)
	}
	if r.Cats["video"] != int64(5*mb+300) || r.Cats["cache"] != 120 || r.Cats["doc"] != 10 {
		t.Errorf("cats %v", r.Cats)
	}
	if core.StorageDominant(r.Cats) != "video" || r.Mod.IsZero() {
		t.Errorf("dominant %s mod %v", core.StorageDominant(r.Cats), r.Mod)
	}
	if len(res.Largest) != 2 || res.Largest[0].Name != "film.mp4" || res.Largest[1].Name != "c1.mp4" {
		t.Errorf("largest: %+v", res.Largest)
	}
	if len(res.Types) != 3 || res.Types[0].Type != "video" || res.Types[0].Count != 3 || res.Types[1].Type != "cache" ||
		len(res.Types[1].Exts) != 2 || res.Types[1].Exts[0].Ext != "log" || res.Types[1].Exts[1].Ext != "" {
		t.Errorf("types: %+v", res.Types)
	}
	if res.WholeDrive || res.DiskTotal == 0 || res.Target != root {
		t.Errorf("%+v", res)
	}
	if calls.Load() == 0 {
		t.Error("progress should be reported at least once")
	}
	if f := res.Find(filepath.Join(root, "videos", "clips", "c1.mp4")); f == nil || f.Size != 2*mb {
		t.Errorf("find: %+v", f)
	}
	if got := res.FilesFrom(mb); len(got) != 2 {
		t.Errorf("files from 1 MB: %d", len(got))
	}
}

func TestForgetAndPutBack(t *testing.T) {
	s, _, home := newTest(t)
	root := filepath.Join(home, "scan")
	mk(t, filepath.Join(root, "a", "big.iso"), 2*mb)
	mk(t, filepath.Join(root, "a", "b", "small.txt"), 5)
	res, err := s.Scan(context.Background(), root, nil)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(root, "a", "big.iso")
	if !res.Forget(p) || res.Root.Size != 5 || res.Root.Files != 1 || len(res.Largest) != 0 || res.Root.Cats["vm"] != 0 {
		t.Fatalf("after forget: size %d files %d largest %d", res.Root.Size, res.Root.Files, len(res.Largest))
	}
	if res.Types[0].Type == "vm" && res.Types[0].Size != 0 {
		t.Errorf("types: %+v", res.Types)
	}
	if res.Forget(p) {
		t.Error("forgot twice")
	}
	if !res.PutBack(p) || res.Root.Size != 2*mb+5 || len(res.Largest) != 1 || res.Root.Children[0].Big[0].Name != "big.iso" {
		t.Errorf("after put back: %d %d", res.Root.Size, len(res.Largest))
	}
}

func TestCancelledScanReturnsNothing(t *testing.T) {
	s, _, home := newTest(t)
	mk(t, filepath.Join(home, "x", "f.txt"), 10)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	res, err := s.Scan(ctx, home, nil)
	if !errors.Is(err, context.Canceled) || res != nil {
		t.Errorf("res %v err %v", res, err)
	}
	if s.LastScan(context.Background(), home) != nil {
		t.Error("a cancelled scan must not be kept")
	}
	if _, err := s.Scan(context.Background(), filepath.Join(home, "missing"), nil); err == nil || !strings.Contains(err.Error(), "doesn't exist") {
		t.Errorf("err = %v", err)
	}
}

func TestCompareWithThePreviousScan(t *testing.T) {
	s, _, home := newTest(t)
	root := filepath.Join(home, "scan")
	sparse(t, filepath.Join(root, "games", "old.pak"), 200*mb)
	sparse(t, filepath.Join(root, "downloads", "setup.exe"), 120*mb)
	ctx := context.Background()
	if c, err := s.Compare(ctx, root); err != nil || !c.Prev.IsZero() {
		t.Fatalf("before any scan: %+v %v", c, err)
	}
	clock := time.Now().Add(-time.Hour)
	s.now = func() time.Time { return clock }
	if _, err := s.Scan(ctx, root, nil); err != nil {
		t.Fatal(err)
	}
	last := s.LastScan(ctx, root)
	if last == nil || last.Size != 320*mb || last.Files != 2 {
		t.Fatalf("last scan: %+v", last)
	}
	if c, _ := s.Compare(ctx, root); !c.Prev.IsZero() || len(c.History) != 1 {
		t.Errorf("first scan: %+v", c)
	}
	// Later: a model downloaded, the installer gone.
	sparse(t, filepath.Join(root, "games", "models", "model.gguf"), 400*mb)
	os.Remove(filepath.Join(root, "downloads", "setup.exe"))
	clock = time.Now()
	if _, err := s.Scan(ctx, root, nil); err != nil {
		t.Fatal(err)
	}
	c, err := s.Compare(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if c.Prev.IsZero() || c.Delta != 280*mb || c.DFiles != 0 || len(c.History) != 2 {
		t.Fatalf("compare: %+v", c)
	}
	// games grew by 400 MB but games\models explains all of it: only models is listed
	var paths []string
	for _, ch := range c.Changes {
		paths = append(paths, filepath.Base(ch.Path))
	}
	if strings.Join(paths, ",") != "models,downloads" || c.Changes[1].Delta != -120*mb || c.Changes[1].DFiles != -1 {
		t.Errorf("changes %v %+v", paths, c.Changes)
	}
	if len(c.NewBig) != 1 || filepath.Base(c.NewBig[0].Path) != "model.gguf" || c.NewBig[0].Size != 400*mb {
		t.Errorf("new big %+v", c.NewBig)
	}
	// a damaged summary starts again rather than breaking scans
	if err := os.WriteFile(s.snapPath(root), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if s.LastScan(ctx, root) != nil {
		t.Error("damaged summary should read as none")
	}
	if _, err := s.Scan(ctx, root, nil); err != nil || s.LastScan(ctx, root) == nil {
		t.Errorf("scan after damage: %v", err)
	}
}

func TestSnapshotNamesDontCollide(t *testing.T) {
	if key("/a b") == key("/a_b") || key("/a b") != key("/a b") {
		t.Error("keys")
	}
	if !strings.HasPrefix(key("/home/me"), "home_me-") {
		t.Errorf("key %s", key("/home/me"))
	}
}

func TestDuplicatesByContent(t *testing.T) {
	s, _, home := newTest(t)
	root := filepath.Join(home, "scan")
	size := 1*mb + 200*1024
	content(t, filepath.Join(root, "a", "song.wav"), size, 1, 9)
	content(t, filepath.Join(root, "b", "song (1).wav"), size, 1, 9)
	content(t, filepath.Join(root, "c", "song copy.wav"), size, 1, 9)
	content(t, filepath.Join(root, "d", "other.wav"), size, 1, 7) // same size, start; different end
	content(t, filepath.Join(root, "node_modules", "song.wav"), size, 1, 9)
	content(t, filepath.Join(root, "e", "solo.bin"), size+5, 3, 3)
	res, err := s.Scan(context.Background(), root, nil)
	if err != nil {
		t.Fatal(err)
	}
	// The temporary folder is under AppData on Windows, which the search
	// leaves out: keep the rule for this test's own program folder only.
	s.dupSkip = func(p string) bool { return dupSkipped(strings.TrimPrefix(p, home)) }
	var last core.StorageDupProgress
	d, err := s.Duplicates(context.Background(), res.FilesFrom(0), 1, func(p core.StorageDupProgress) { last = p })
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Groups) != 1 || len(d.Groups[0].Copies) != 3 || d.SkippedPrograms != 1 || d.Wasted != int64(2*size) || d.MinMB != 1 {
		t.Fatalf("dups %+v", d)
	}
	g := d.Groups[0]
	if g.Type != "audio" || g.Size != int64(size) || g.Copies[0].Dir == "" {
		t.Errorf("group %+v", g)
	}
	if last.Frac != 1 || last.Groups != 1 {
		t.Errorf("progress %+v", last)
	}
	// run again: same answer (from the remembered hashes where they can be told)
	if d2, _ := s.Duplicates(context.Background(), res.FilesFrom(0), 1, nil); len(d2.Groups) != 1 {
		t.Errorf("again %+v", d2)
	}
	// from 10 MB: nothing
	if d3, _ := s.Duplicates(context.Background(), res.FilesFrom(0), 10, nil); len(d3.Groups) != 0 {
		t.Errorf("10 MB %+v", d3)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.Duplicates(ctx, res.FilesFrom(0), 1, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}

func TestDupSkipped(t *testing.T) {
	cases := map[string]bool{}
	if runtime.GOOS == "windows" {
		cases = map[string]bool{
			`C:\Windows\System32\a.dll`:                true,
			`D:\SteamLibrary\steamapps\common\x\a.pak`: true,
			`C:\Users\me\AppData\Local\x.bin`:          true,
			`C:\Users\me\Music\a.wav`:                  false,
		}
	} else {
		cases = map[string]bool{
			"/usr/lib/a.so":                     true,
			"/home/me/.cache/x.bin":             true,
			"/home/me/code/node_modules/a.js":   true,
			"/home/me/.local/share/Steam/a.vpk": true,
			"/home/me/Music/a.wav":              false,
		}
	}
	for p, want := range cases {
		if got := dupSkipped(p); got != want {
			t.Errorf("%s: %v", p, got)
		}
	}
}

func TestTrashAndRestore(t *testing.T) {
	s, rec, home := newTest(t)
	p := filepath.Join(home, "Stuff", "old.zip")
	content(t, p, 2*mb, 5, 5)
	ctx := context.Background()
	f := core.StorageFile{Path: p, Name: "old.zip", Size: 2 * mb}
	if why := s.CanDelete(p); why != "" {
		t.Fatalf("can't delete: %s", why)
	}
	res := s.Trash(ctx, core.StorageTrashRequest{Files: []core.StorageFile{f}})
	if len(res.Done) != 1 || res.Freed != 2*mb || len(res.Failed) != 0 || len(res.NoBin) != 0 {
		t.Fatalf("trash: %+v", res)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatal("still there")
	}
	if len(rec.acts) != 1 || rec.acts[0].Title != "old.zip sent to the "+core.RecycleBinName() || rec.acts[0].Summary != "2.0 MB freed." {
		t.Errorf("activity %+v", rec.acts)
	}
	n, err := s.Restore(ctx, []string{p})
	if err != nil || n != 1 {
		t.Fatalf("restore %d %v", n, err)
	}
	if b, err := os.ReadFile(p); err != nil || len(b) != 2*mb {
		t.Fatalf("restored file: %v", err)
	}
	if _, err := s.Restore(ctx, []string{p}); err == nil {
		t.Error("restoring twice should fail")
	}
	// gone files fail; protected ones are refused before anything happens
	gone := core.StorageFile{Path: filepath.Join(home, "nope.bin"), Name: "nope.bin"}
	res = s.Trash(ctx, core.StorageTrashRequest{Files: []core.StorageFile{gone}, Duplicates: true})
	if len(res.Failed) != 1 || res.Failed[0].Why != "It no longer exists." {
		t.Errorf("gone: %+v", res)
	}
	// permanent
	res = s.Trash(ctx, core.StorageTrashRequest{Files: []core.StorageFile{f}, Permanent: true, Duplicates: true})
	if len(res.Done) != 1 || !res.Permanent {
		t.Fatalf("permanent: %+v", res)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatal("still there after a permanent delete")
	}
	if last := rec.acts[len(rec.acts)-1]; last.Title != "Duplicate copies deleted permanently" {
		t.Errorf("last activity %+v", last)
	}
}

func TestNeverDeletes(t *testing.T) {
	s, _, home := newTest(t)
	var cases map[string]string
	if runtime.GOOS == "windows" {
		sr := os.Getenv("SystemRoot")
		cases = map[string]string{
			filepath.Join(sr, "notepad.exe"): neverTouch,
			`C:\pagefile.sys`:                "It's a Windows file (virtual memory or hibernation).",
			`C:\`:                            "It's the root of a drive.",
			filepath.Join(os.Getenv("ProgramFiles"), "X"): "It's a program folder: uninstall it from Program Remover.",
			filepath.Join(home, "Stuff", "a.zip"):         "",
		}
	} else {
		cases = map[string]string{
			"/usr/bin/ls":      neverTouch,
			"/":                "It's the root of a drive.",
			"/opt/app/big.bin": "It's a program folder: uninstall it from Program Remover.",
			filepath.Join(filepath.Dir(home), "someone", "a.zip"): "It belongs to another user.",
			filepath.Join(home, "Stuff", "a.zip"):                 "",
			"relative/a.zip":                                      neverTouch,
		}
		cases[home] = "It's one of the main folders of your profile."
		cases[filepath.Join(home, "Documents")] = "It's one of the main folders of your profile."
	}
	for p, want := range cases {
		if got := s.CanDelete(p); got != want {
			t.Errorf("%s: %q, want %q", p, got, want)
		}
	}
	f := core.StorageFile{Path: cases2(cases), Name: "x"}
	if res := s.Trash(context.Background(), core.StorageTrashRequest{Files: []core.StorageFile{f}}); len(res.Failed) != 1 {
		t.Errorf("protected file trashed: %+v", res)
	}
}

// cases2 picks a protected path from the table.
func cases2(m map[string]string) string {
	for p, why := range m {
		if why == neverTouch && filepath.IsAbs(p) {
			return p
		}
	}
	return ""
}

func TestPlacesPutTheSystemDriveFirst(t *testing.T) {
	s, _, home := newTest(t)
	s.drives = func() []core.DiskStats {
		return []core.DiskStats{{Mount: "/data", Total: 100, Free: 50}, {Mount: "/", Total: 200, Free: 20}}
	}
	if runtime.GOOS == "windows" {
		t.Skip("drive letters")
	}
	ps := s.Places(context.Background())
	if len(ps) != 3 || ps[0].Path != "/" || !ps[0].System || !ps[0].Drive || ps[2].Path != home {
		t.Errorf("places %+v", ps)
	}
}
