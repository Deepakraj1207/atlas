//go:build !linux && !windows

package hwinfo

import (
	"context"
	"errors"
	"runtime"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

func readHardware(context.Context) (core.Hardware, error) {
	return core.Hardware{Problems: []string{"not supported on " + runtime.GOOS}}, nil
}

func readEvents(context.Context, time.Time) ([]core.HealthEvent, error) {
	return nil, errors.New("not supported on " + runtime.GOOS)
}

func fastStartup() bool { return false }
