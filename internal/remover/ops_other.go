//go:build !windows

package remover

// NewOps is this computer's Ops.
func NewOps() Ops { return PosixOps{} }
