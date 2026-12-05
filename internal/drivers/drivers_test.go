package drivers

import (
	"context"
	"testing"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

type fake struct {
	ds    []core.Driver
	probs []rawProblem
}

func (f fake) drivers(context.Context) ([]core.Driver, []rawProblem, []string, error) {
	return f.ds, f.probs, nil, nil
}
func (f fake) updates(context.Context) ([]core.DriverUpdate, string, string, error) {
	return []core.DriverUpdate{{Title: "x"}}, "Windows Update", "how", nil
}
func (fake) openInstaller() error     { return nil }
func (fake) openDeviceManager() error { return nil }

func TestDrivers(t *testing.T) {
	s := &Service{p: fake{
		ds:    []core.Driver{{Device: "b", Class: "Sound"}, {Device: "a", Class: "Sound"}, {Device: "z", Class: "Display"}},
		probs: []rawProblem{{Device: "Old phone", Code: 45}, {Device: "Webcam", Code: 28}, {Device: "Card", Text: "Custom", Fix: "Do this"}, {Code: 28, Class: "Other"}, {Code: 28, Class: "Sound"}},
	}, now: time.Now}
	r, err := s.Drivers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if r.Drivers[0].Device != "z" || r.Drivers[1].Device != "a" {
		t.Errorf("order %+v", r.Drivers)
	}
	if r.Unplugged != 1 || len(r.Problems) != 4 || r.Problems[0].Problem != "Its driver isn't installed" || r.Problems[1].Problem != "Custom" {
		t.Errorf("problems %+v unplugged %d", r.Problems, r.Unplugged)
	}
	if r.Problems[2].Device != "Unknown device" || r.Problems[3].Device != "Unknown sound device" {
		t.Errorf("unnamed devices %+v", r.Problems[2:])
	}
	for in, want := range map[string]string{"KEYBOARD": "Keyboard", "SOFTWARECOMPONENT": "Software component", "Net": "Network", "Keyboard": "Keyboard", "": "Other", "USB": "USB", "AUDIOPROCESSINGOBJECT": "Audio effects", "AudioEndpoint": "Audio endpoint"} {
		if got := className(in); got != want {
			t.Errorf("className(%q) = %q, want %q", in, got, want)
		}
	}
	u, _ := s.CheckUpdates(context.Background())
	if len(u.Updates) != 1 || u.Source != "Windows Update" {
		t.Errorf("updates %+v", u)
	}
}

func TestExplainCoversCommonCodes(t *testing.T) {
	for _, c := range []int{1, 3, 10, 12, 14, 18, 19, 21, 22, 24, 28, 29, 31, 32, 37, 39, 43, 47, 48, 52, 999} {
		if p, f := Explain(c); p == "" || f == "" {
			t.Errorf("code %d not explained", c)
		}
	}
}
