//go:build !linux && !windows

package pcinfo

import (
	"context"
	"errors"

	"github.com/deepakraj1207/atlas/internal/core"
)

func query(ctx context.Context) (raw, error) {
	return raw{}, errors.New("not available on this system")
}

func readHealth(ctx context.Context) (core.PCHealth, error) { return core.PCHealth{}, nil }
