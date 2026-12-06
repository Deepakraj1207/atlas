//go:build linux

package storage

import (
	"fmt"
	"os"
	"syscall"
)

// identity is the file's device, inode, size, and change and modify times:
// any write moves the change time, even when a program puts the date back.
func identity(path string) (string, bool) {
	st, err := os.Stat(path)
	if err != nil {
		return "", false
	}
	s, ok := st.Sys().(*syscall.Stat_t)
	if !ok {
		return "", false
	}
	return fmt.Sprintf("%d:%d:%d:%d.%d:%d.%d", s.Dev, s.Ino, s.Size, s.Mtim.Sec, s.Mtim.Nsec, s.Ctim.Sec, s.Ctim.Nsec), true
}
