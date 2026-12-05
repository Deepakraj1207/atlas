//go:build windows

package bench

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"

	"github.com/deepakraj1207/atlas/internal/core"
)

const (
	shareAll      = windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE | windows.FILE_SHARE_DELETE
	attrTemporary = 0x100
	unbuffered    = windows.FILE_FLAG_NO_BUFFERING | windows.FILE_FLAG_WRITE_THROUGH
)

type winFile struct{ h windows.Handle }

func (f winFile) ReadAt(p []byte, off int64) (int, error) {
	var n uint32
	ov := windows.Overlapped{Offset: uint32(off), OffsetHigh: uint32(off >> 32)}
	err := windows.ReadFile(f.h, p, &n, &ov)
	return int(n), err
}

func (f winFile) WriteAt(p []byte, off int64) (int, error) {
	var n uint32
	ov := windows.Overlapped{Offset: uint32(off), OffsetHigh: uint32(off >> 32)}
	err := windows.WriteFile(f.h, p, &n, &ov)
	return int(n), err
}

func (f winFile) Close() error { return windows.CloseHandle(f.h) }

// testFile is the disk test's file. The keeper handle makes Windows delete
// it when it is closed, even if ATLAS stops unexpectedly.
type testFile struct {
	path   string
	keeper ioFile
}

func openWin(path string, flags uint32, disposition uint32) (winFile, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return winFile{}, err
	}
	h, err := windows.CreateFile(p, windows.GENERIC_READ|windows.GENERIC_WRITE, shareAll, nil, disposition, flags, 0)
	if err != nil {
		return winFile{}, err
	}
	return winFile{h}, nil
}

func createTestFile(dir string) (*testFile, error) {
	path := filepath.Join(dir, fmt.Sprintf("%s%d-%d.tmp", tmpPrefix, os.Getpid(), time.Now().UnixMilli()))
	k, err := openWin(path, unbuffered|windows.FILE_FLAG_DELETE_ON_CLOSE|attrTemporary, windows.CREATE_ALWAYS)
	if err != nil {
		return nil, err
	}
	return &testFile{path: path, keeper: k}, nil
}

func (t *testFile) open() (ioFile, error) {
	return openWin(t.path, unbuffered, windows.OPEN_EXISTING)
}

func (t *testFile) close() {
	t.keeper.Close()
	for range 10 {
		if err := os.Remove(t.path); err == nil || os.IsNotExist(err) {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func systemDrive() string {
	if d := os.Getenv("SystemDrive"); len(d) >= 2 {
		return strings.ToUpper(d[:2])
	}
	return "C:"
}

// tmpDir is the folder for the test file on a drive: %TEMP% when it is on
// that drive, otherwise a folder at the drive's root, which is removed
// afterwards (own).
func tmpDir(drive string) (string, bool) {
	drive = strings.ToUpper(drive[:min(2, len(drive))])
	temp := os.Getenv("TEMP")
	if temp == "" {
		temp = os.Getenv("TMP")
	}
	if len(temp) >= 2 && strings.ToUpper(temp[:2]) == drive {
		return temp, false
	}
	return drive + `\ATLAS benchmark`, true
}

func diskSpace(drive string) (free, total uint64, ok bool) {
	root := drive
	if len(root) == 2 {
		root += `\`
	}
	p, err := windows.UTF16PtrFromString(root)
	if err != nil {
		return 0, 0, false
	}
	if windows.GetDiskFreeSpaceEx(p, &free, &total, nil) != nil {
		return 0, 0, false
	}
	return free, total, true
}

func listDrives() []core.BenchDrive {
	buf := make([]uint16, 512)
	n, err := windows.GetLogicalDriveStrings(uint32(len(buf)), &buf[0])
	if err != nil || n == 0 {
		return nil
	}
	sys := systemDrive()
	var out []core.BenchDrive
	// the buffer holds "C:\<NUL>D:\<NUL>…<NUL><NUL>"
	var roots []string
	start := 0
	for i := 0; i < int(n); i++ {
		if buf[i] == 0 {
			if i > start {
				roots = append(roots, windows.UTF16ToString(buf[start:i]))
			}
			start = i + 1
		}
	}
	for _, root := range roots {
		p, err := windows.UTF16PtrFromString(root)
		if err != nil || windows.GetDriveType(p) != windows.DRIVE_FIXED {
			continue
		}
		letter := strings.ToUpper(root[:2])
		free, total, ok := diskSpace(letter)
		if !ok {
			continue
		}
		label := make([]uint16, 261)
		windows.GetVolumeInformation(p, &label[0], uint32(len(label)), nil, nil, nil, nil, 0)
		dir, own := tmpDir(letter)
		sweep(dir)
		if own {
			os.Remove(dir) // only if a crashed run left it empty
		}
		out = append(out, core.BenchDrive{Path: letter, Label: windows.UTF16ToString(label), Free: free, Total: total, System: letter == sys})
	}
	return out
}
