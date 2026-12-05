//go:build windows

package schedule

import (
	"context"
	"os"
	"strings"
	"testing"
)

// TestScheduleRoundTripOnCI creates, reads and removes a real Task
// Scheduler task. CI machines only.
func TestScheduleRoundTripOnCI(t *testing.T) {
	if os.Getenv("GITHUB_ACTIONS") != "true" {
		t.Skip("creates a scheduled task; CI only")
	}
	exe := `C:\Program Files\ATLAS O'Test\atlas.exe`
	s := New(exe, t.TempDir(), nil, nil)
	ctx := context.Background()
	if _, err := s.Set(ctx, "tidy", "weekly"); err != nil {
		t.Fatal(err)
	}
	r, err := s.List(ctx)
	if err != nil || !r.Supported {
		t.Fatalf("%v %+v", err, r)
	}
	tidy := r.Tasks[2]
	t.Logf("%+v", tidy)
	if tidy.Every != "weekly" || tidy.NextRun == "" {
		t.Errorf("task not listed: %+v", tidy)
	}
	out, _ := schtasksQuery(ctx)
	t.Log(out)
	if !strings.Contains(out, "-run tidy") || !strings.Contains(out, "O''Test") {
		t.Errorf("action wrong:\n%s", out)
	}
	if _, err := s.Set(ctx, "tidy", ""); err != nil {
		t.Fatal(err)
	}
	r, _ = s.List(ctx)
	if r.Tasks[2].Every != "" {
		t.Errorf("not removed: %+v", r.Tasks[2])
	}
}
