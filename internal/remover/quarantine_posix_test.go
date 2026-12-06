//go:build !windows

package remover

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

func TestQuarantineFilesRoundTrip(t *testing.T) {
	sys, home := homeSys(t)
	q := &Quarantine{Root: filepath.Join(home, ".local", "share", "atlas", "quarantine"), Sys: sys, Ops: PosixOps{}}
	cfg := filepath.Join(home, ".config", "inkscape")
	write(t, filepath.Join(cfg, "prefs.xml"), "hello")
	write(t, filepath.Join(cfg, "sub", "a.txt"), "world!")
	cache := filepath.Join(home, ".cache", "inkscape.log")
	write(t, cache, "x")
	write(t, filepath.Join(home, "stuff", "song.ogg"), "la")
	link := filepath.Join(home, ".config", "inkscape-link")
	if err := os.Symlink(filepath.Join(home, "stuff"), link); err != nil {
		t.Fatal(err)
	}
	gimp := filepath.Join(home, ".config", "gimp")
	write(t, filepath.Join(gimp, "x"), "x")
	p := Program{ID: "1", Name: "Inkscape"}
	others := []Program{p, {ID: "2", Name: "GIMP", Location: gimp}}

	var labels []string
	res, err := q.Remove(p, []core.Leftover{leftover("folder", cfg), leftover("file", cache), leftover("file", link),
		leftover("folder", gimp), leftover("folder", home)}, others, "quarantine", func(_ float64, l string) { labels = append(labels, l) })
	if err != nil {
		t.Fatal(err)
	}
	if res.OK != 3 || res.Skipped != 2 || res.Failed != 0 || res.Freed != 12 {
		t.Fatalf("result %+v", res)
	}
	for _, gone := range []string{cfg, cache, link} {
		if _, err := os.Lstat(gone); err == nil {
			t.Errorf("%s still there", gone)
		}
	}
	if _, err := os.Stat(filepath.Join(home, "stuff", "song.ogg")); err != nil {
		t.Error("removing a link touched what it points to")
	}
	if _, err := os.Stat(gimp); err != nil {
		t.Error("another program's folder was removed")
	}
	if labels[len(labels)-1] != "Done" {
		t.Errorf("progress %v", labels)
	}

	ss := q.Sessions()
	if len(ss) != 1 || !ss[0].Restorable || ss[0].Count != 3 || ss[0].Size != 12 {
		t.Fatalf("sessions %+v", ss)
	}
	var skipped int
	for _, it := range ss[0].Items {
		if it.Status == "skipped" {
			skipped++
			if !strings.HasPrefix(it.Error, "Blocked for safety: ") {
				t.Errorf("skip reason %q", it.Error)
			}
		}
	}
	if skipped != 2 {
		t.Errorf("skipped %d", skipped)
	}

	// Something new in the old place blocks that item only.
	write(t, cache, "new")
	rr, err := q.Restore(ss[0].ID, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if rr.OK != 2 || rr.Failed != 1 || !strings.Contains(rr.Errors[0], "already exists") {
		t.Fatalf("restore %+v", rr)
	}
	if b, _ := os.ReadFile(filepath.Join(cfg, "sub", "a.txt")); string(b) != "world!" {
		t.Error("folder not restored")
	}
	if tgt, err := os.Readlink(link); err != nil || tgt != filepath.Join(home, "stuff") {
		t.Errorf("link not made again: %q %v", tgt, err)
	}
	// The blocked item can be restored alone once the way is clear.
	os.Remove(cache)
	ss = q.Sessions()
	if !ss[0].Restorable || ss[0].Restored {
		t.Fatalf("after a partial restore: %+v", ss[0])
	}
	idx := -1
	for _, it := range ss[0].Items {
		if it.Target == cache {
			idx = it.Idx
		}
	}
	if rr, _ := q.Restore(ss[0].ID, []int{idx}, nil); rr.OK != 1 {
		t.Fatalf("single restore %+v", rr)
	}
	if b, _ := os.ReadFile(cache); string(b) != "x" {
		t.Error("file not restored")
	}
	if ss = q.Sessions(); !ss[0].Restored || ss[0].Restorable {
		t.Errorf("after restoring everything: %+v", ss[0])
	}
}


func TestDeleteModeIsNotRestorable(t *testing.T) {
	sys, home := homeSys(t)
	q := &Quarantine{Root: filepath.Join(home, "q"), Sys: sys, Ops: PosixOps{}}
	d := filepath.Join(home, ".cache", "inkscape")
	write(t, filepath.Join(d, "a"), "abc")
	res, err := q.Remove(Program{ID: "1", Name: "Inkscape"}, []core.Leftover{leftover("folder", d)}, nil, "delete", nil)
	if err != nil || res.OK != 1 || res.Freed != 3 {
		t.Fatalf("%+v %v", res, err)
	}
	if _, err := os.Stat(d); err == nil {
		t.Error("not deleted")
	}
	if ss := q.Sessions(); len(ss) != 1 || ss[0].Restorable {
		t.Errorf("%+v", ss)
	}
}


func TestSessionsAreUniqueAndPurged(t *testing.T) {
	sys, home := homeSys(t)
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.Local)
	q := &Quarantine{Root: filepath.Join(home, "q"), Sys: sys, Ops: PosixOps{}, Now: func() time.Time { return now }}
	for i := 0; i < 2; i++ {
		f := filepath.Join(home, ".cache", "inkscape"+string(rune('a'+i)))
		write(t, f, "x")
		if _, err := q.Remove(Program{ID: "1", Name: "Inkscape"}, []core.Leftover{leftover("file", f)}, nil, "quarantine", nil); err != nil {
			t.Fatal(err)
		}
	}
	ss := q.Sessions()
	if len(ss) != 2 || ss[0].ID == ss[1].ID {
		t.Fatalf("%+v", ss)
	}
	// A damaged manifest is left out without hiding the others.
	os.MkdirAll(filepath.Join(q.Root, "zzz"), 0o755)
	os.WriteFile(filepath.Join(q.Root, "zzz", "manifest.json"), []byte("{not json"), 0o644)
	if len(q.Sessions()) != 2 {
		t.Error("damaged manifest hid sessions")
	}
	now = now.AddDate(0, 0, 15)
	if n, _ := q.Purge(14); n != 2 {
		t.Errorf("purged %d", n)
	}
	if q.DeleteSession("..") == nil || q.DeleteSession("") == nil {
		t.Error("deleted outside the quarantine")
	}
}


func TestCrashIsReconciled(t *testing.T) {
	sys, home := homeSys(t)
	q := &Quarantine{Root: filepath.Join(home, "q"), Sys: sys, Ops: PosixOps{}}
	sdir := filepath.Join(q.Root, "s1")
	moved := filepath.Join(home, ".cache", "a")
	stayed := filepath.Join(home, ".cache", "b")
	write(t, filepath.Join(sdir, "files", "0_a"), "x") // reached the quarantine
	write(t, stayed, "y")                              // never moved
	m := manifest{ID: "s1", Program: "P", Mode: "quarantine", Items: []*mItem{
		{Kind: "file", Target: moved, Display: "a", Status: "moving", Stored: filepath.Join(sdir, "files", "0_a")},
		{Kind: "file", Target: stayed, Display: "b", Status: "moving", Stored: filepath.Join(sdir, "files", "1_b")},
	}}
	b, _ := json.Marshal(m)
	os.WriteFile(filepath.Join(sdir, "manifest.json"), b, 0o644)
	ss := q.Sessions()
	if len(ss) != 1 || ss[0].Items[0].Status != "done" || ss[0].Items[1].Status != "failed" ||
		!strings.Contains(ss[0].Items[1].Error, "nothing was changed") {
		t.Fatalf("%+v", ss)
	}
	if rr, _ := q.Restore("s1", nil, nil); rr.OK != 1 {
		t.Errorf("%+v", rr)
	}
	if _, err := os.Stat(moved); err != nil {
		t.Error("not restored after a crash")
	}
}

