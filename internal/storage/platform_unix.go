//go:build !windows

package storage

import (
	"bufio"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

func deviceOf(info os.FileInfo) uint64 {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return uint64(st.Dev)
	}
	return 0
}

// sameDevice keeps the scan on the drive it started on, so scanning "/"
// doesn't wander into /proc or a mounted network share.
func sameDevice(info os.FileInfo, dev uint64) bool {
	return dev == 0 || deviceOf(info) == dev
}

func diskSpace(path string) (total, free uint64) {
	var st syscall.Statfs_t
	if syscall.Statfs(path, &st) != nil {
		return 0, 0
	}
	return st.Blocks * uint64(st.Bsize), st.Bavail * uint64(st.Bsize)
}

func cloudOnly(os.FileInfo) bool { return false }

func systemDrive(path string) bool { return path == "/" }

// isDriveRoot is true for "/" and for a mount point.
func isDriveRoot(path string) bool {
	if path == "/" {
		return true
	}
	a, err1 := os.Stat(path)
	b, err2 := os.Stat(filepath.Dir(path))
	return err1 == nil && err2 == nil && deviceOf(a) != deviceOf(b)
}

func volumeOf(path string) string {
	if st, err := os.Stat(path); err == nil {
		return strconv.FormatUint(deviceOf(st), 10)
	}
	return ""
}

// seekPenalty reads whether the file's disk spins (Linux only).
func seekPenalty(path string) *bool {
	if runtime.GOOS != "linux" {
		return nil
	}
	st, err := os.Stat(path)
	if err != nil {
		return nil
	}
	s, ok := st.Sys().(*syscall.Stat_t)
	if !ok {
		return nil
	}
	dev := uint64(s.Dev)
	major, minor := (dev>>8)&0xfff|(dev>>32)&^0xfff, dev&0xff|(dev>>12)&^0xff
	base := fmt.Sprintf("/sys/dev/block/%d:%d", major, minor)
	for _, p := range []string{base + "/queue/rotational", base + "/../queue/rotational"} {
		if b, err := os.ReadFile(p); err == nil {
			v := strings.TrimSpace(string(b)) == "1"
			return &v
		}
	}
	return nil
}

func binFailure(err error) string {
	return "It couldn't be moved to the Trash: " + core.Sentence(err.Error())
}

func reveal(path string) error {
	if st, err := os.Stat(path); err == nil && !st.IsDir() {
		path = filepath.Dir(path) // file managers open folders
	}
	opener := "xdg-open"
	if runtime.GOOS == "darwin" {
		opener = "open"
	}
	cmd := exec.Command(opener, path)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// --- The Trash (freedesktop.org) -------------------------------------------

type trashBin struct{ dir string }

func newRecycler(home string) recycler {
	d := os.Getenv("XDG_DATA_HOME")
	if d == "" && home != "" {
		d = filepath.Join(home, ".local", "share")
	}
	if d == "" {
		return trashBin{}
	}
	return trashBin{dir: filepath.Join(d, "Trash")}
}

// noBin: only files on the same drive as the Trash can go there.
func (t trashBin) noBin(path string) string {
	if t.dir == "" {
		return "drive"
	}
	base := t.dir
	for {
		if _, err := os.Stat(base); err == nil {
			break
		}
		parent := filepath.Dir(base)
		if parent == base {
			return "drive"
		}
		base = parent
	}
	if volumeOf(base) != volumeOf(path) {
		return "drive"
	}
	return ""
}

func (t trashBin) recycle(path string) error {
	files, info := filepath.Join(t.dir, "files"), filepath.Join(t.dir, "info")
	if err := os.MkdirAll(files, 0o700); err != nil {
		return err
	}
	if err := os.MkdirAll(info, 0o700); err != nil {
		return err
	}
	base := filepath.Base(path)
	for i := 1; i < 10000; i++ {
		name := base
		if i > 1 {
			ext := filepath.Ext(base)
			name = strings.TrimSuffix(base, ext) + "." + strconv.Itoa(i) + ext
		}
		ti := filepath.Join(info, name+".trashinfo")
		fh, err := os.OpenFile(ti, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return err
		}
		u := (&url.URL{Path: path}).EscapedPath()
		_, err = fmt.Fprintf(fh, "[Trash Info]\nPath=%s\nDeletionDate=%s\n", u, time.Now().Format("2006-01-02T15:04:05"))
		if cerr := fh.Close(); err == nil {
			err = cerr
		}
		if err == nil {
			err = os.Rename(path, filepath.Join(files, name))
		}
		if err != nil {
			os.Remove(ti)
		}
		return err
	}
	return errors.New("the Trash has too many files with that name")
}

func (trashBin) remove(path string) error { return os.Remove(path) }

func (t trashBin) restore(path string) error {
	if t.dir == "" {
		return errNotInBin
	}
	infos, _ := filepath.Glob(filepath.Join(t.dir, "info", "*.trashinfo"))
	var best, bestInfo string
	var bestWhen time.Time
	for _, ti := range infos {
		p, when, ok := readTrashInfo(ti)
		if !ok || p != path {
			continue
		}
		if best == "" || when.After(bestWhen) {
			best = filepath.Join(t.dir, "files", strings.TrimSuffix(filepath.Base(ti), ".trashinfo"))
			bestInfo, bestWhen = ti, when
		}
	}
	if best == "" {
		return errNotInBin
	}
	if _, err := os.Lstat(path); err == nil {
		return errTaken
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.Rename(best, path); err != nil {
		return errors.New("couldn't restore it from here: open the Trash to put it back")
	}
	os.Remove(bestInfo)
	return nil
}

func readTrashInfo(path string) (string, time.Time, bool) {
	fh, err := os.Open(path)
	if err != nil {
		return "", time.Time{}, false
	}
	defer fh.Close()
	var p string
	var when time.Time
	sc := bufio.NewScanner(fh)
	for sc.Scan() {
		line := sc.Text()
		if v, ok := strings.CutPrefix(line, "Path="); ok {
			if u, err := url.PathUnescape(v); err == nil {
				p = u
			}
		} else if v, ok := strings.CutPrefix(line, "DeletionDate="); ok {
			when, _ = time.ParseInLocation("2006-01-02T15:04:05", v, time.Local)
		}
	}
	return p, when, p != ""
}

// --- What is never deleted --------------------------------------------------

type safety struct {
	never    []string // nothing inside them is touched
	programs []string // program folders: removed from Program Remover
	exact    []string // the profile's main folders: neither them nor a folder holding them
	users    string   // the folder that holds every user's home
	home     string
}

func newSafety(home, dataDir string) *safety {
	s := &safety{home: home}
	for _, d := range []string{"/proc", "/sys", "/dev", "/run", "/boot", "/etc", "/usr", "/bin", "/sbin", "/lib", "/lib32",
		"/lib64", "/libx32", "/var", "/snap", "/nix", "/System", "/Library", "/private"} {
		s.never = append(s.never, d)
	}
	if dataDir != "" {
		s.never = append(s.never, dataDir)
	}
	if exe, err := os.Executable(); err == nil {
		s.never = append(s.never, filepath.Dir(exe))
	}
	if b, ok := newRecycler(home).(trashBin); ok && b.dir != "" {
		s.never = append(s.never, b.dir)
	}
	s.programs = []string{"/opt", "/Applications"}
	if home != "" {
		s.exact = append(s.exact, home)
		for _, n := range []string{"Desktop", "Documents", "Downloads", "Music", "Pictures", "Videos", "Public", "Templates"} {
			s.exact = append(s.exact, filepath.Join(home, n))
		}
		s.users = filepath.Dir(home)
		if u, err := user.Current(); err == nil && u.HomeDir != "" && u.HomeDir != home {
			s.exact = append(s.exact, u.HomeDir)
		}
	}
	for _, list := range [][]string{s.never, s.programs, s.exact} {
		for j, p := range list {
			list[j] = realPath(p)
		}
	}
	return s
}

// realPath is p with its folders' links resolved.
func realPath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	if r, err := filepath.EvalSymlinks(filepath.Dir(p)); err == nil {
		return filepath.Join(r, filepath.Base(p))
	}
	return filepath.Clean(p)
}

func (s *safety) why(path string) string {
	for _, n := range uniq(filepath.Clean(path), realPath(path)) {
		if n == "/" {
			return "It's the root of a drive."
		}
		if core.StorageIsSystemFile(filepath.Base(n)) {
			return "It's a Windows file (virtual memory or hibernation)."
		}
		for _, p := range s.exact {
			if within(p, n) {
				return "It's one of the main folders of your profile."
			}
		}
		for _, p := range s.never {
			if within(n, p) {
				return neverTouch
			}
		}
		for _, p := range s.programs {
			if within(n, p) {
				return "It's a program folder: uninstall it from Program Remover."
			}
		}
		if s.users != "" && s.users != "/" && within(n, s.users) && !within(n, s.home) && !within(n, realPath(s.home)) {
			return "It belongs to another user."
		}
	}
	return ""
}

func uniq(a ...string) []string {
	var out []string
	for _, x := range a {
		dup := false
		for _, y := range out {
			dup = dup || x == y
		}
		if !dup {
			out = append(out, x)
		}
	}
	return out
}
