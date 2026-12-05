//go:build windows

package security

import (
	"context"
	"os"
	"testing"
	"time"
)

// TestSecurityReadsThisComputer runs every check on the real computer. It
// only reads.
func TestSecurityReadsThisComputer(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	s := New(t.TempDir(), nil, nil)
	r, err := s.Check(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range r.Problems {
		t.Errorf("problem: %s", p)
	}
	for _, c := range r.Checks {
		t.Logf("%-10s %-8s %s | %s", c.ID, c.State, c.Summary, c.Detail)
	}
	if len(r.Checks) < 8 {
		t.Errorf("only %d checks", len(r.Checks))
	}
	for _, u := range r.Uses {
		t.Logf("use: %s %s %v in use %v", u.App, u.Capability, u.LastUsed, u.InUse)
	}
	if len(r.Listeners) == 0 {
		t.Error("no listeners: Windows always listens on 135 (RPC)")
	}
	for _, l := range r.Listeners {
		t.Logf("listen: %s:%d %s (%d) public %v", l.Address, l.Port, l.Process, l.PID, l.Public)
	}
	for _, tw := range r.Tweaks {
		t.Logf("tweak %s applied %v can %v", tw.ID, tw.Applied, tw.CanChange)
	}
	d, err := s.Debloat(ctx)
	if err != nil || !d.Supported {
		t.Fatalf("debloat %v supported %v", err, d.Supported)
	}
	for _, p := range d.Problems {
		t.Errorf("debloat problem: %s", p)
	}
	for _, a := range d.Apps {
		t.Logf("app: %s (%s) removable %v", a.Name, a.Package, a.CanRemove)
	}
}

// TestTweakRoundTripOnCI applies and undoes one per-user setting. It only
// runs on CI machines, which are thrown away afterwards.
func TestTweakRoundTripOnCI(t *testing.T) {
	if os.Getenv("GITHUB_ACTIONS") != "true" {
		t.Skip("changes a setting; CI only")
	}
	s := New(t.TempDir(), nil, nil)
	ctx := context.Background()
	r, _ := s.Check(ctx)
	for _, tw := range r.Tweaks {
		if tw.ID != "feedback" {
			continue
		}
		before := tw.Applied
		if _, err := s.SetTweak(ctx, tw, !before); err != nil {
			t.Fatal(err)
		}
		r2, _ := s.Check(ctx)
		for _, x := range r2.Tweaks {
			if x.ID == "feedback" && x.Applied == before {
				t.Error("change didn't show")
			}
		}
		if _, err := s.SetTweak(ctx, tw, before); err != nil {
			t.Fatal(err)
		}
		r3, _ := s.Check(ctx)
		for _, x := range r3.Tweaks {
			if x.ID == "feedback" && x.Applied != before {
				t.Error("undo didn't restore it")
			}
		}
		return
	}
	t.Fatal("feedback tweak not found")
}
