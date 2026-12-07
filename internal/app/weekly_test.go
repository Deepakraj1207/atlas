package app

import (
	"testing"
	"time"
)

func TestCimTime(t *testing.T) {
	got, ok := cimTime("20261201123456.000000+060")
	if !ok || !got.Equal(time.Date(2026, 12, 1, 11, 34, 56, 0, time.UTC)) {
		t.Fatalf("%v %v", got, ok)
	}
	if _, ok := cimTime("bad"); ok {
		t.Fatal("a bad date")
	}
}
