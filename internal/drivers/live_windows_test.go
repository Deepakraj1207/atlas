//go:build windows

package drivers

import (
	"context"
	"testing"
	"time"
)

func TestDriversReadThisComputer(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	s := New()
	r, err := s.Drivers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Drivers) == 0 {
		t.Fatal("no drivers")
	}
	for i, d := range r.Drivers {
		if i < 40 {
			t.Logf("%-18s %-50s %-25s %s %s signed=%v %s", d.Class, d.Device, d.Provider, d.Version, d.Date, d.Signed, d.File)
		}
	}
	t.Logf("%d drivers, %d problems, %d unplugged", len(r.Drivers), len(r.Problems), r.Unplugged)
	for _, p := range r.Problems {
		t.Logf("problem: %s (%s) code %d: %s", p.Device, p.Class, p.Code, p.Problem)
	}
	// Windows Update may be slow or turned off on build machines; report,
	// don't fail.
	u, err := s.CheckUpdates(ctx)
	t.Logf("updates from %s: %d, err %v", u.Source, len(u.Updates), err)
	for _, x := range u.Updates {
		t.Logf("update: %s %s", x.Title, x.Date)
	}
}
