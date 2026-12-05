//go:build !windows

package bench

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/deepakraj1207/atlas/internal/core"
)

// testFile is the disk test's file. On Linux it is unlinked as soon as it
// is created and reopened through /proc, so nothing is left behind even if
// ATLAS stops unexpectedly.
type testFile struct {
	path     string
	keeper   *os.File
	flags    int
	unlinked bool
}

func createTestFile(dir string) (*testFile, error) {
	path := filepath.Join(dir, fmt.Sprintf("%s%d-%d.tmp", tmpPrefix, os.Getpid(), time.Now().UnixMilli()))
	flags := os.O_RDWR | directFlag | unix.O_DSYNC
	f, err := os.OpenFile(path, flags|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, syscall.EINVAL) && directFlag != 0 {
		// the file system doesn't support unbuffered I/O (tmpfs)
		flags &^= directFlag
		f, err = os.OpenFile(path, flags|os.O_CREATE|os.O_EXCL, 0o600)
	}
	if err != nil {
		return nil, err
	}
	t := &testFile{path: path, keeper: f, flags: flags}
	if _, err := os.Stat(t.procPath()); err == nil && os.Remove(path) == nil {
		t.unlinked = true
	}
	return t, nil
}

func (t *testFile) procPath() string { return fmt.Sprintf("/proc/self/fd/%d", t.keeper.Fd()) }

func (t *testFile) open() (ioFile, error) {
	if t.unlinked {
		return os.OpenFile(t.procPath(), t.flags, 0)
	}
	return os.OpenFile(t.path, t.flags, 0)
}

func (t *testFile) close() {
	t.keeper.Close()
	if !t.unlinked {
		os.Remove(t.path)
	}
}

// tmpDir is the folder itself: the drives offered are folders.
func tmpDir(drive string) (string, bool) { return drive, false }

func diskSpace(dir string) (free, total uint64, ok bool) {
	var st unix.Statfs_t
	if unix.Statfs(dir, &st) != nil {
		return 0, 0, false
	}
	return st.Bavail * uint64(st.Bsize), st.Blocks * uint64(st.Bsize), true
}

const (
	tmpfsMagic = 0x01021994
	ramfsMagic = 0x858458f6
)

// listDrives offers the home folder and the temporary folder, once per
// file system, leaving out those held in memory.
func listDrives() []core.BenchDrive {
	var root unix.Stat_t
	unix.Stat("/", &root)
	seen := map[uint64]bool{}
	var out []core.BenchDrive
	home, _ := os.UserHomeDir()
	for _, c := range []struct{ dir, label string }{{home, "Home folder"}, {os.TempDir(), "Temporary files"}} {
		if c.dir == "" {
			continue
		}
		var st unix.Stat_t
		var fs unix.Statfs_t
		if unix.Stat(c.dir, &st) != nil || unix.Statfs(c.dir, &fs) != nil || unix.Access(c.dir, unix.W_OK) != nil {
			continue
		}
		if int64(fs.Type) == tmpfsMagic || int64(fs.Type) == ramfsMagic || seen[uint64(st.Dev)] {
			continue
		}
		seen[uint64(st.Dev)] = true
		sweep(c.dir)
		out = append(out, core.BenchDrive{Path: c.dir, Label: c.label, Free: fs.Bavail * uint64(fs.Bsize),
			Total: fs.Blocks * uint64(fs.Bsize), System: st.Dev == root.Dev})
	}
	return out
}
