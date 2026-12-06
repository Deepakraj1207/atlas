//go:build windows

package tester

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

// The tester's reads on this computer. None of them changes anything, and
// no sound is played: build machines usually have no speakers, microphone,
// camera or controller, so only the calls themselves are checked.
func TestTesterReadsThisComputer(t *testing.T) {
	s := New(t.TempDir())
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	t.Logf("keyboard layout %q", s.KeyboardLayout())
	if got := s.CanWatchKeys(); len(got) < 10 {
		t.Errorf("watchable keys %v", got)
	}

	ds, err := s.Displays(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("displays %+v", ds)
	for _, d := range ds {
		if d.Width < 0 || d.Height < 0 || d.Hz < 0 || d.Hz > 1000 {
			t.Errorf("display %+v", d)
		}
	}

	ms, err := s.Microphones(ctx)
	switch {
	case errors.Is(err, core.ErrNoMic):
		t.Log("no microphone")
	case err != nil:
		t.Errorf("microphones: %v", err)
	default:
		t.Logf("microphones %+v", ms)
	}

	cs, err := s.Cameras(ctx)
	if err != nil {
		t.Errorf("cameras: %v", err)
	}
	t.Logf("cameras %+v", cs)

	// The keys and the controllers are read until told to stop.
	for name, watch := range map[string]func(context.Context) error{
		"keys": func(c context.Context) error { return s.WatchKeys(c, func(string, bool) {}) },
		"pads": func(c context.Context) error { return s.WatchPads(c, func([]core.PadState) {}) },
	} {
		c, stop := context.WithTimeout(ctx, 300*time.Millisecond)
		start := time.Now()
		err := watch(c)
		stop()
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if el := time.Since(start); el < 250*time.Millisecond || el > 5*time.Second {
			t.Errorf("%s returned after %v", name, el)
		}
	}

	// Listening ends when told to, or says why it can't start.
	c, stop := context.WithTimeout(ctx, 500*time.Millisecond)
	frames := 0
	err = s.Listen(c, "", func(f core.MicFrame) {
		frames++
		if f.Rate <= 0 || len(f.Samples) == 0 {
			t.Errorf("frame %+v", f)
		}
	})
	stop()
	t.Logf("listening: %d frames, %v", frames, err)
	if err != nil && !errors.Is(err, core.ErrNoMic) && !errors.Is(err, core.ErrMicDenied) && !errors.Is(err, core.ErrMicBusy) {
		t.Errorf("listen: %v", err)
	}
}
