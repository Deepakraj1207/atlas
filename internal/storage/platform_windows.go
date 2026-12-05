//go:build windows

package storage

import (
	"os"
	"os/exec"

	"golang.org/x/sys/windows"
)

func deviceOf(os.FileInfo) uint64 { return 0 }

// sameDevice is always true: Windows junctions and mount points are links,
// which the scan already skips.
func sameDevice(os.FileInfo, uint64) bool { return true }

func diskSpace(path string) (total, free uint64) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, 0
	}
	var totalFree uint64
	if windows.GetDiskFreeSpaceEx(p, &free, &total, &totalFree) != nil {
		return 0, 0
	}
	return total, free
}

func reveal(path string) error {
	cmd := exec.Command("explorer.exe", path)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }() // Explorer exits 1 even when it worked
	return nil
}
