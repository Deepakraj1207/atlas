//go:build !windows

package regclean

import (
	"log/slog"

	"github.com/deepakraj1207/atlas/internal/core"
)

// New returns nil: only Windows has a registry.
func New(dataDir string, rec core.ActivityRecorder, log *slog.Logger) core.RegistryCleaner {
	return nil
}
