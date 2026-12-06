//go:build !linux && !windows

package storage

// identity isn't read here: every search reads the files again.
func identity(string) (string, bool) { return "", false }
