//go:build windows

package sysmon

import (
	"context"
	"testing"
	"time"
)

// TestWindowsSampleReadsTheNewFigures logs what this computer reports.
func TestWindowsSampleReadsTheNewFigures(t *testing.T) {
	s := New(nil)
	if _, err := s.Sample(context.Background()); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1100 * time.Millisecond)
	snap, err := s.Sample(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	m := snap.Mem
	t.Logf("memory: used %d of %d, cached %d, committed %d of %d, paged %d, non-paged %d", m.Used, m.Total, m.Cached, m.Committed, m.CommitLimit, m.Paged, m.NonPaged)
	if m.CommitLimit == 0 || m.Committed == 0 {
		t.Error("the commit figures weren't read")
	}
	t.Logf("disks: %+v", snap.DiskIO)
	if !snap.DiskIO.Known {
		t.Log("disk activity isn't reported here")
	}
	for _, g := range snap.GPUs {
		t.Logf("graphics: %+v", g)
	}
	if luid, typ := gpuInstance("pid_1234_luid_0x00000000_0x0000D1A5_phys_0_eng_0_engtype_3D"); luid != "0x00000000_0x0000d1a5" || typ != "3d" {
		t.Errorf("instance read as %q %q", luid, typ)
	}
	if k := (luid{Low: 0xD1A5, High: 0}).key(); k != "0x00000000_0x0000d1a5" {
		t.Errorf("luid key %q", k)
	}
}
