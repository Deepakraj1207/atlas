//go:build !windows

package backups

import (
	"context"
	"errors"
	"os/exec"
	"runtime"

	"github.com/deepakraj1207/atlas/internal/core"
)

// otherPlatform has no restore points: only ATLAS's own backups are listed.
type otherPlatform struct{}

func newPlatform() platform { return otherPlatform{} }

func (otherPlatform) supported() bool                       { return false }
func (otherPlatform) admin() bool                           { return false }
func (otherPlatform) systemDrive() string                   { return "" }
func (otherPlatform) services() map[string]string           { return nil }
func (otherPlatform) policy() bool                          { return false }
func (otherPlatform) protected() map[string]string          { return nil }
func (otherPlatform) volumeGUID(string) string              { return "" }
func (otherPlatform) fixedDrives() []string                 { return nil }
func (otherPlatform) total(string) int64                    { return 0 }
func (otherPlatform) enable(context.Context, string) string { return "not available" }
func (otherPlatform) srRemove(int) error                    { return errors.ErrUnsupported }

func (otherPlatform) query(context.Context) ([]core.RestorePoint, string, []storage, []rawShadow) {
	return nil, "not available", nil, nil
}

func (otherPlatform) create(context.Context, string) core.RestorePointResult {
	return core.RestorePointResult{Reason: "unsupported", Msg: "Restore points are part of Windows."}
}

func (otherPlatform) resize(context.Context, string, int) (bool, string) { return false, "" }

func (otherPlatform) removeShadow(context.Context, string) (bool, string) { return false, "" }

func (otherPlatform) open(path string) error {
	name := "xdg-open"
	if runtime.GOOS == "darwin" {
		name = "open"
	}
	cmd := exec.Command(name, path)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
