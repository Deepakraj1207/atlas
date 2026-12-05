package hwinfo

import (
	"testing"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

func TestGroupJoinsRepeatsNewestFirst(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	evs := []core.HealthEvent{
		{Source: "disk", ID: 7, Level: 2, Message: "Bad block on \\Device\\Harddisk0\nmore", Last: t0},
		{Source: "disk", ID: 7, Level: 1, Message: "Bad block again", Last: t0.Add(time.Hour)},
		{Source: "kernel", Level: 2, Message: "usb 1-2: device not accepting address 12", Last: t0.Add(2 * time.Hour)},
		{Source: "kernel", Level: 2, Message: "usb 1-3: device not accepting address 15", Last: t0.Add(3 * time.Hour)},
		{Source: "kernel", Level: 2, Message: "something else", Last: t0},
	}
	got := group(evs)
	if len(got) != 3 {
		t.Fatalf("%+v", got)
	}
	if got[0].Source != "kernel" || got[0].Count != 2 || got[0].Message != "usb 1-3: device not accepting address 15" {
		t.Errorf("first %+v", got[0])
	}
	if got[1].Source != "disk" || got[1].Count != 2 || got[1].Level != 1 || got[1].Message != "Bad block again" {
		t.Errorf("second %+v", got[1])
	}
}
