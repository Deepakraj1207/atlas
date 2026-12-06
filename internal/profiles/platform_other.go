//go:build !windows

package profiles

import "errors"

// Profiles change Windows' power mode, notifications, Game Mode and apps;
// elsewhere there is nothing to change.
type otherPlatform struct{}

func newPlatform() platform { return otherPlatform{} }

var errUnsupported = errors.New("profiles only work on Windows")

func (otherPlatform) supported() bool                          { return false }
func (otherPlatform) source() string                           { return "ac" }
func (otherPlatform) overlay() (string, string, string, error) { return "", "", "", errUnsupported }
func (otherPlatform) setOverlay(string, string) error          { return errUnsupported }
func (otherPlatform) planBalanced() (bool, error)              { return false, errUnsupported }
func (otherPlatform) gameMode() (int, error)                   { return 0, errUnsupported }
func (otherPlatform) setGameMode(int) error                    { return errUnsupported }
func (otherPlatform) toast() (string, error)                   { return "", errUnsupported }
func (otherPlatform) setToast(string) error                    { return errUnsupported }
func (otherPlatform) runOnce(bool) error                       { return nil }
func (otherPlatform) procs() ([]proc, error)                   { return nil, nil }
func (otherPlatform) windows() map[uint32][]uintptr            { return nil }
func (otherPlatform) postClose(uintptr)                        {}
func (otherPlatform) foregroundFull() uint32                   { return 0 }
func (otherPlatform) alive(uint32) bool                        { return false }
func (otherPlatform) terminate(uint32) error                   { return errUnsupported }
func (otherPlatform) antivirus() map[string]bool               { return nil }
func (otherPlatform) start(string) error                       { return errUnsupported }
func (otherPlatform) isFile(string) bool                       { return false }
func (otherPlatform) elevated() bool                           { return false }
