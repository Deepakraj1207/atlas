//go:build !windows

package storage

import (
	"os"
	"os/exec"
	"runtime"
	"syscall"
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

func reveal(path string) error {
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
