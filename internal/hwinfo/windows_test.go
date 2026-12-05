//go:build windows

package hwinfo

import (
	"context"
	"testing"
)

// TestReadsThisComputer logs what this computer reports. It only reads.
func TestReadsThisComputer(t *testing.T) {
	s := New()
	h, err := s.Hardware(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("disks %+v", h.Disks)
	t.Logf("memory %+v (slots %d)", h.Memory, h.MemorySlots)
	t.Logf("battery %+v", h.Battery)
	for _, a := range h.Adapters {
		t.Logf("adapter %+v", a)
	}
	t.Logf("problems %v", h.Problems)
	if len(h.Disks) == 0 || len(h.Adapters) == 0 {
		t.Error("no disks or no network adapters")
	}
	r, err := s.Health(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if r.EventsErr != "" {
		t.Errorf("events: %s", r.EventsErr)
	}
	for _, e := range r.Events {
		t.Logf("%d× %s %d (level %d): %s", e.Count, e.Source, e.ID, e.Level, e.Message)
	}
	t.Logf("fast startup %v", r.FastStartup)
}
