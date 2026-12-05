//go:build windows

package devices

import (
	"context"
	"testing"
	"time"
)

func TestDevicesReadThisComputer(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	ds, err := New().Devices(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range ds {
		t.Logf("%s: %s (%s)", d.Kind, d.Name, d.Status)
	}
}
