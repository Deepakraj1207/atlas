package junk

import (
	"context"
	"os"
	"testing"
	"time"
)

// TestLiveMeasuresThisComputer measures this computer's categories. It is
// read-only: nothing is deleted. Run it with ATLAS_LIVE=1.
func TestLiveMeasuresThisComputer(t *testing.T) {
	if os.Getenv("ATLAS_LIVE") == "" {
		t.Skip("set ATLAS_LIVE=1")
	}
	s := newService(newPlatform(), "", nil, nil)
	start := time.Now()
	sc, err := s.Scan(context.Background(), func(string) {})
	t.Logf("scan: err=%v admin=%v took=%s total=%s", err, sc.Admin, time.Since(start).Round(time.Millisecond), HumanBytes(sc.Bytes()))
	for _, c := range sc.Items {
		t.Logf("  %-30s %-9s %9s %7d files def=%v busy=%q needsAdmin=%v refused=%q kept=%d (%s) paths=%v",
			c.Label, c.Group, HumanBytes(c.Size), c.Files, c.Default, c.Busy, c.NeedsAdmin, c.Refused, c.KeptCount, HumanBytes(c.KeptSize), c.Paths)
		for i, r := range c.Rows {
			if i == 8 {
				break
			}
			t.Logf("      %-8s %-40.40s %9s %s", r.Status, r.Name, HumanBytes(r.Size), r.Reason)
		}
	}
}
