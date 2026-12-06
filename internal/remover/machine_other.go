//go:build !windows

package remover

// NewMachine is this computer's Machine: nil off Windows, where programs
// are removed by their package manager.
func NewMachine(System) Machine { return nil }
