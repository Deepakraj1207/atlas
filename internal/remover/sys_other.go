//go:build !windows

package remover

// NewSystem is this computer's System; self are ATLAS's own folders.
func NewSystem(self []string) System { return NewPosix("", self) }
