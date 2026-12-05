package screens

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/theme"
)

// Windows clocks can give two quick scans the same timestamp; staleness
// must not depend on timestamps differing.
func TestAnalysisStaleWithIdenticalTimestamps(t *testing.T) {
	at := time.Date(2026, 11, 13, 2, 0, 0, 0, time.UTC)
	d := DataView{
		Summary:  &core.ScanSummary{ID: 2, FinishedAt: at},
		Analysis: &core.AnalysisResult{BasedOnScanID: 1, BasedOnScan: at, FinishedAt: at},
	}
	if !d.AnalysisStale() {
		t.Error("a newer scan with the same timestamp must still make the analysis stale")
	}
	d.Analysis.BasedOnScanID = 2
	if d.AnalysisStale() {
		t.Error("an analysis of the latest scan is not stale")
	}
	d.RemovedSinceAnalysis = true
	if !d.AnalysisStale() {
		t.Error("removing software after the analysis makes it stale")
	}
}

func TestSystemFormatting(t *testing.T) {
	for n, want := range map[int64]string{0: "0", 999: "999", 1000: "1,000", 266702: "266,702", 1234567: "1,234,567", -1234: "-1,234"} {
		if got := grouped(n); got != want {
			t.Errorf("grouped(%d) = %q, want %q", n, got, want)
		}
	}
	for b, want := range map[uint64]string{512: "512 B", 2048: "2 KB", 3 << 20: "3.0 MB", 640 << 20: "640 MB", 15 << 30: "15.0 GB", 476 << 30: "476 GB", 2 << 40: "2.0 TB"} {
		if got := sizeText(b); got != want {
			t.Errorf("sizeText(%d) = %q, want %q", b, got, want)
		}
	}
	if got := spanText(50 * time.Hour); got != "2 d 2 h" {
		t.Error(got)
	}
	if got := sparkline([]float64{0, 50, 100, 120}, 3); got != "▄██" {
		t.Errorf("sparkline = %q", got)
	}
}

func TestBreadcrumbKeepsTheCurrentFolder(t *testing.T) {
	th := theme.ByName("dark")
	long := "/tmp/a-very-long-folder-name-that-goes-on/and-on/scratchpad/home"
	for _, tc := range []struct {
		crumbs []string
		width  int
		want   string
	}{
		{[]string{"C:\\", "Users", "me"}, 40, "C:\\ › Users › me"},
		{[]string{long, "Videos", "Holiday"}, 30, "… › Videos › Holiday"},
		{[]string{long, "Videos"}, 20, "… › Videos"},
		{[]string{long}, 20, "scratchpad/home"},
	} {
		got := ansi.Strip(breadcrumb(th, tc.crumbs, tc.width))
		if !strings.HasSuffix(got, tc.want) || lipgloss.Width(got) > tc.width {
			t.Errorf("%v at %d = %q, want …%q", tc.crumbs, tc.width, got, tc.want)
		}
	}
}
