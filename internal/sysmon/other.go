//go:build !linux && !windows

package sysmon

import (
	"errors"
	"runtime"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

type otherReader struct{}

func newReader() reader { return otherReader{} }

func (otherReader) read() raw {
	return raw{at: time.Now(), cores: make([]cpuTimes, runtime.NumCPU()), procsErr: "not supported on " + runtime.GOOS}
}

func (otherReader) end(int) error { return errors.New("not supported on " + runtime.GOOS) }

func endedSummary(name string) string { return "Ended " + name + "." }

func readDrivesNow() []core.DiskStats { return nil }
