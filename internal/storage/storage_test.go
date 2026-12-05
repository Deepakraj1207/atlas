package storage

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/deepakraj1207/atlas/internal/core"
)

func mk(t *testing.T, path string, size int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, make([]byte, size), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestScanAddsUpFolders(t *testing.T) {
	root := t.TempDir()
	mk(t, filepath.Join(root, "a.bin"), 100)
	mk(t, filepath.Join(root, "videos", "film.mp4"), 5000)
	mk(t, filepath.Join(root, "videos", "clips", "c1.mp4"), 700)
	mk(t, filepath.Join(root, "videos", "clips", "c2.mp4"), 300)
	mk(t, filepath.Join(root, "docs", "note.txt"), 10)
	if err := os.MkdirAll(filepath.Join(root, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		// A link back to the root must not be followed.
		if err := os.Symlink(root, filepath.Join(root, "docs", "loop")); err != nil {
			t.Fatal(err)
		}
	}

	var calls atomic.Int64
	s := New(root)
	res, err := s.Scan(context.Background(), root, func(core.StorageProgress) { calls.Add(1) })
	if err != nil {
		t.Fatal(err)
	}
	r := res.Root
	if r.Size != 6110 || r.Files != 5 || r.Own != 100 {
		t.Errorf("root size %d files %d own %d", r.Size, r.Files, r.Own)
	}
	if len(r.Children) != 3 || r.Children[0].Name != "videos" || r.Children[0].Size != 6000 || r.Children[2].Name != "empty" {
		t.Fatalf("children: %+v", r.Children)
	}
	clips := r.Children[0].Children[0]
	if clips.Name != "clips" || clips.Size != 1000 || clips.Parent != r.Children[0] {
		t.Errorf("clips: %+v", clips)
	}
	if len(res.Largest) != 5 || !strings.HasSuffix(res.Largest[0].Path, "film.mp4") || res.Largest[4].Size != 10 {
		t.Errorf("largest: %+v", res.Largest)
	}
	if res.Cancelled || res.DiskTotal == 0 {
		t.Errorf("%+v", res)
	}
	if calls.Load() == 0 {
		t.Error("progress should be reported at least once")
	}
}

func TestScanKeepsOnlyTheLargest(t *testing.T) {
	root := t.TempDir()
	for i := range keepLargest + 20 {
		mk(t, filepath.Join(root, "d"+string(rune('a'+i%5)), "f"+string(rune('A'+i/5))+".bin"), i+1)
	}
	res, err := New(root).Scan(context.Background(), root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Largest) != keepLargest || res.Largest[0].Size != keepLargest+20 || res.Largest[keepLargest-1].Size != 21 {
		t.Errorf("got %d, first %d last %d", len(res.Largest), res.Largest[0].Size, res.Largest[len(res.Largest)-1].Size)
	}
}

func TestScanCancelled(t *testing.T) {
	root := t.TempDir()
	mk(t, filepath.Join(root, "x", "y.bin"), 10)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	res, err := New(root).Scan(ctx, root, nil)
	if err != nil || !res.Cancelled {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestScanUnreadableFolder(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a folder this user can't read")
	}
	root := t.TempDir()
	mk(t, filepath.Join(root, "locked", "secret.bin"), 10)
	if err := os.Chmod(filepath.Join(root, "locked"), 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(filepath.Join(root, "locked"), 0o755) })
	res, err := New(root).Scan(context.Background(), root, nil)
	if err != nil || res.Skipped != 1 || !res.Root.Children[0].Denied {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestScanRejectsAFile(t *testing.T) {
	root := t.TempDir()
	mk(t, filepath.Join(root, "f"), 1)
	if _, err := New(root).Scan(context.Background(), filepath.Join(root, "f"), nil); err == nil {
		t.Error("a file isn't a folder to scan")
	}
	if _, err := New(root).Scan(context.Background(), filepath.Join(root, "missing"), nil); err == nil {
		t.Error("a missing folder should fail")
	}
}

func TestPlacesAndReveal(t *testing.T) {
	root := t.TempDir()
	mk(t, filepath.Join(root, "f.txt"), 1)
	var opened []string
	s := &Service{home: root, drives: func() []core.DiskStats {
		return []core.DiskStats{{Mount: "D:", Label: "Games", Total: 10, Free: 5}, {Mount: "/data", Total: 3}}
	}, open: func(p string) error { opened = append(opened, p); return nil }}
	pl := s.Places(context.Background())
	if len(pl) != 3 || pl[0].Label != "Your home folder" || pl[1].Label != "D: Games" || pl[1].Path != "D:"+string(filepath.Separator) || pl[2].Path != "/data" {
		t.Errorf("%+v", pl)
	}
	_ = s.Reveal(filepath.Join(root, "f.txt"))
	_ = s.Reveal(root)
	if len(opened) != 2 || opened[0] != root || opened[1] != root {
		t.Errorf("a file opens its folder: %v", opened)
	}
}
