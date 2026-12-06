package autopilot

import (
	"testing"

	"github.com/deepakraj1207/atlas/internal/core"
)

// The Schedule tab's "Never touch" list matches the name winget shows, the
// package ID or the name without its version.
func TestSkipped(t *testing.T) {
	skip := []string{"VLC media player", "Git.Git"}
	for _, c := range []struct {
		u    core.Update
		want bool
	}{
		{core.Update{Name: "VLC media player", PackageID: "VideoLAN.VLC"}, true},
		{core.Update{Name: "Git", PackageID: "Git.Git"}, true},
		{core.Update{Name: "Mozilla Firefox (x64 en-US)", PackageID: "Mozilla.Firefox"}, false},
	} {
		if got := skipped(c.u, skip); got != c.want {
			t.Errorf("%s: skipped = %v", c.u.Name, got)
		}
	}
}
