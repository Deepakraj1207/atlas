//go:build !windows

package updater

// NewWindows is nil off Windows: there is no Windows Update, Store or
// Defender to manage.
func NewWindows() Windows { return nil }
