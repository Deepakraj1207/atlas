package junk

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

type fakePlatform struct {
	cats    []cat
	running []proc
	isAdmin bool
}

func (f *fakePlatform) categories() []cat                 { return f.cats }
func (f *fakePlatform) procs() []proc                     { return f.running }
func (f *fakePlatform) admin() bool                       { return f.isAdmin }
func (f *fakePlatform) recycleInfo() (int64, int64, bool) { return 0, 0, false }
func (f *fakePlatform) emptyRecycle() error               { return nil }
func (f *fakePlatform) owned(fs.FileInfo) bool            { return true }
func (f *fakePlatform) link(_ string, info fs.FileInfo) bool {
	return info.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0
}
func (f *fakePlatform) norm(p string) string {
	if p == "" {
		return ""
	}
	return filepath.Clean(p)
}

type recorder struct{ acts []core.Activity }

func (r *recorder) AddActivity(_ context.Context, a core.Activity) (int64, error) {
	r.acts = append(r.acts, a)
	return int64(len(r.acts)), nil
}

func write(t *testing.T, p string, size int, age time.Duration) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, make([]byte, size), 0o644); err != nil {
		t.Fatal(err)
	}
	when := time.Now().Add(-age)
	if err := os.Chtimes(p, when, when); err != nil {
		t.Fatal(err)
	}
}

func age(t *testing.T, p string, d time.Duration) {
	t.Helper()
	when := time.Now().Add(-d)
	if err := os.Chtimes(p, when, when); err != nil {
		t.Fatal(err)
	}
}

func exists(p string) bool { _, err := os.Lstat(p); return err == nil }

const old = 10 * 24 * time.Hour

// tempFixture: a temporary folder with every kind of first-level entry.
func tempFixture(t *testing.T) (root, outside string) {
	t.Helper()
	base := t.TempDir()
	root = filepath.Join(base, "Temp")
	outside = filepath.Join(base, "precious")
	write(t, filepath.Join(root, "oldbuild", "a.bin"), 1000, old)
	write(t, filepath.Join(root, "oldbuild", "sub", "b.bin"), 500, old)
	age(t, filepath.Join(root, "oldbuild", "sub"), old)
	age(t, filepath.Join(root, "oldbuild"), old)
	write(t, filepath.Join(root, "fresh", "c.bin"), 700, time.Hour)
	write(t, filepath.Join(root, "working", "d.bin"), 300, old)
	age(t, filepath.Join(root, "working"), old)
	write(t, filepath.Join(root, "keepme", "e.bin"), 200, old)
	age(t, filepath.Join(root, "keepme"), old)
	write(t, filepath.Join(root, "old.log"), 50, old)
	write(t, filepath.Join(root, "new.log"), 60, time.Minute)
	write(t, filepath.Join(outside, "f.txt"), 10, old)
	if runtime.GOOS != "windows" {
		if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
			t.Fatal(err)
		}
	}
	return root, outside
}

func newTest(t *testing.T, f *fakePlatform) (*Service, *recorder) {
	r := &recorder{}
	return newService(f, t.TempDir(), r, nil), r
}

func TestTempFolderIsDecidedPerFirstLevelEntry(t *testing.T) {
	root, outside := tempFixture(t)
	f := &fakePlatform{cats: []cat{{id: "user_temp", label: "User temporary files", group: "Windows", temp: true, def: true, globs: []string{root}}},
		running: []proc{{name: "builder.exe", paths: []string{filepath.Join(root, "working", "d.bin")}}}}
	s, rec := newTest(t, f)
	if err := s.SetOptions(core.JunkOptions{Days: 7, Exclude: []string{"keepme"}}); err != nil {
		t.Fatal(err)
	}
	sc, err := s.Scan(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	c := sc.Items[0]
	status := map[string]string{}
	for _, r := range c.Rows {
		status[r.Name] = r.Status + "|" + r.Reason
	}
	want := map[string]string{
		"oldbuild":                        "clean|",
		"fresh":                           "recent|Used recently",
		"working":                         "in_use|In use by builder.exe",
		"keepme":                          "excluded|You chose to always keep it",
		"(files directly in this folder)": "clean|",
	}
	if runtime.GOOS != "windows" {
		want["link"] = "link|Link to another folder: never followed"
	}
	for k, v := range want {
		if status[k] != v {
			t.Errorf("%s: %q, want %q", k, status[k], v)
		}
	}
	if c.Size != 1550 || c.Files != 3 || !c.Default {
		t.Errorf("size %d files %d default %v", c.Size, c.Files, c.Default)
	}
	if c.Rows[0].Status != "clean" {
		t.Error("rows that will be cleaned come first")
	}

	// Clean, keeping the loose files this time.
	res, err := s.Clean(context.Background(), []string{"user_temp"}, []string{core.JunkLoose + root}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Freed != 1500 || res.Deleted != 2 {
		t.Errorf("freed %d deleted %d", res.Freed, res.Deleted)
	}
	for p, want := range map[string]bool{
		filepath.Join(root, "oldbuild"):         false, // emptied and removed
		filepath.Join(root, "fresh", "c.bin"):   true,
		filepath.Join(root, "working", "d.bin"): true,
		filepath.Join(root, "keepme", "e.bin"):  true,
		filepath.Join(root, "old.log"):          true, // skipped this time
		filepath.Join(root, "new.log"):          true,
		filepath.Join(outside, "f.txt"):         true,
		root:                                    true,
	} {
		if exists(p) != want {
			t.Errorf("%s exists=%v, want %v", p, exists(p), want)
		}
	}
	if len(rec.acts) != 1 || !strings.Contains(rec.acts[0].Summary, "0 MB freed; 2 files deleted.") {
		t.Errorf("recorded %+v", rec.acts)
	}

	// The days decide what is recent.
	_ = s.SetOptions(core.JunkOptions{Days: 30})
	sc, _ = s.Scan(context.Background(), nil)
	for _, r := range sc.Items[0].Rows {
		if r.Name == "keepme" && r.Status != "recent" {
			t.Errorf("30 days: keepme is %s", r.Status)
		}
	}
}

func TestCategoryContentsOnlyAndNeverThroughLinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	base := t.TempDir()
	cache := filepath.Join(base, "Cache")
	outside := filepath.Join(base, "precious")
	write(t, filepath.Join(cache, "x", "1"), 100, time.Minute)
	write(t, filepath.Join(cache, "2"), 200, time.Minute)
	write(t, filepath.Join(outside, "keep"), 10, time.Minute)
	if err := os.Symlink(outside, filepath.Join(cache, "x", "out")); err != nil {
		t.Fatal(err)
	}
	f := &fakePlatform{cats: []cat{{id: "edge", label: "Microsoft Edge", group: "Browsers", def: true, globs: []string{filepath.Join(base, "Cach?")}}}}
	s, _ := newTest(t, f)
	sc, _ := s.Scan(context.Background(), nil)
	if sc.Items[0].Size != 300 || sc.Items[0].Files != 2 {
		t.Fatalf("measured %d bytes, %d files", sc.Items[0].Size, sc.Items[0].Files)
	}
	var last core.CleanProgress
	res, _ := s.Clean(context.Background(), []string{"edge"}, nil, func(p core.CleanProgress) { last = p })
	if res.Freed != 300 || !exists(cache) || exists(filepath.Join(cache, "2")) || !exists(filepath.Join(outside, "keep")) {
		t.Errorf("freed %d; cache %v; outside %v", res.Freed, exists(cache), exists(filepath.Join(outside, "keep")))
	}
	if last.Total != 2 || last.Deleted != 2 || last.TotalBytes != 300 {
		t.Errorf("progress %+v", last)
	}
}

func TestOpenProgramsAndAdminCategoriesAreSkipped(t *testing.T) {
	base := t.TempDir()
	write(t, filepath.Join(base, "b", "1"), 100, old)
	write(t, filepath.Join(base, "w", "1"), 100, old)
	f := &fakePlatform{cats: []cat{
		{id: "brave", label: "Brave", process: "brave.exe", globs: []string{filepath.Join(base, "b")}},
		{id: "wu_cache", label: "Windows Update downloads", admin: true, globs: []string{filepath.Join(base, "w")}},
	}, running: []proc{{name: "brave.exe"}}}
	s, _ := newTest(t, f)
	sc, _ := s.Scan(context.Background(), nil)
	if sc.Items[0].Busy != "Brave" || !sc.Items[1].NeedsAdmin || sc.Items[1].Default {
		t.Errorf("scan %+v", sc.Items)
	}
	res, _ := s.Clean(context.Background(), []string{"brave", "wu_cache"}, nil, nil)
	if !slices.Equal(res.Busy, []string{"Brave"}) || !slices.Equal(res.SkippedAdmin, []string{"Windows Update downloads"}) || res.Freed != 0 {
		t.Errorf("result %+v", res)
	}
	if !exists(filepath.Join(base, "b", "1")) || !exists(filepath.Join(base, "w", "1")) {
		t.Error("deleted something that should have been skipped")
	}
}

func TestRefusedAndRelativeFoldersAreNeverTouched(t *testing.T) {
	cwd := t.TempDir()
	t.Chdir(cwd)
	write(t, filepath.Join(cwd, "Cache", "1"), 100, old)
	f := &fakePlatform{cats: []cat{
		{id: "a", label: "A", globs: []string{"Cache"}}, // an unknown known-folder makes a relative path
		{id: "b", label: "B", temp: true, refused: "Skipped for safety", globs: []string{cwd}},
	}}
	s, _ := newTest(t, f)
	sc, _ := s.Scan(context.Background(), nil)
	if sc.Items[0].Size != 0 || sc.Items[1].Size != 0 || sc.Items[1].Default {
		t.Errorf("%+v", sc.Items)
	}
	_, _ = s.Clean(context.Background(), []string{"a", "b"}, nil, nil)
	if !exists(filepath.Join(cwd, "Cache", "1")) {
		t.Fatal("deleted a file outside the list")
	}
}

func TestOptionsAreSavedAndChecked(t *testing.T) {
	dir := t.TempDir()
	s := newService(&fakePlatform{}, dir, nil, nil)
	if s.Options().Days != DefaultDays {
		t.Fatal("default days")
	}
	if err := s.SetOptions(core.JunkOptions{Days: 30, Exclude: []string{" a ", "a", ""}}); err != nil {
		t.Fatal(err)
	}
	s2 := newService(&fakePlatform{}, dir, nil, nil)
	if o := s2.Options(); o.Days != 30 || !slices.Equal(o.Exclude, []string{"a"}) {
		t.Errorf("reloaded %+v", o)
	}
	_ = s2.SetOptions(core.JunkOptions{Days: 3})
	if s2.Options().Days != DefaultDays {
		t.Error("only 1, 7 or 30 days")
	}
}

func TestCommandLinePaths(t *testing.T) {
	got := cmdPaths([]string{`"C:\Tools\app.exe" C:\Temp\work --out=C:\Temp\x y`}, ";")
	for _, w := range []string{`C:\Tools\app.exe`, `C:\Temp\work`, `C:\Temp\x y`} {
		if !slices.ContainsFunc(got, func(s string) bool { return strings.HasPrefix(s, w) }) {
			t.Errorf("missing %s in %q", w, got)
		}
	}
	got = cmdPaths([]string{"/usr/bin/python3", "/tmp/build/run.py", "--cache=/tmp/c"}, ":")
	for _, w := range []string{"/usr/bin/python3", "/tmp/build/run.py", "/tmp/c"} {
		if !slices.Contains(got, w) {
			t.Errorf("missing %s in %q", w, got)
		}
	}
}

func TestHumanBytes(t *testing.T) {
	for n, w := range map[int64]string{999: "0 MB", 1500e3: "2 MB", 640e6: "640 MB", 2.84e9: "2.8 GB"} {
		if HumanBytes(n) != w {
			t.Errorf("%d: %s", n, HumanBytes(n))
		}
	}
}
