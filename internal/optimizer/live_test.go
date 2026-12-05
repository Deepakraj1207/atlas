package optimizer

import (
	"context"
	"os"
	"testing"
)

func TestLiveReadsThisComputer(t *testing.T) {
	if os.Getenv("ATLAS_LIVE") == "" {
		t.Skip("set ATLAS_LIVE=1")
	}
	s := New(t.TempDir(), nil, nil)
	ctx := context.Background()
	r, err := s.Services(ctx)
	t.Logf("services: err=%v admin=%v blocked=%q", err, r.Admin, r.Blocked)
	for _, it := range r.Items {
		t.Logf("  %-28s %-8s running=%v delayed=%v units=%v bal=%q max=%q warn=%q", it.Name, it.Start, it.Running, it.Delayed, it.Units, it.Balanced, it.Maximum, it.Warn)
	}
	p, err := s.Perf(ctx)
	t.Logf("perf: err=%v %+v", err, p)
	for _, rp := range s.Repairs() {
		t.Logf("repair %s blocked=%q", rp.ID, rp.Blocked)
	}
}
