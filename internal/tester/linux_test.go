//go:build !windows

package tester

import "testing"

func TestParseXrandr(t *testing.T) {
	out := `Screen 0: minimum 320 x 200, current 4480 x 1440, maximum 16384 x 16384
eDP-1 connected primary 1920x1080+0+0 (normal left inverted right x axis y axis) 309mm x 174mm
   1920x1080     60.01*+  59.97    48.00
   1680x1050     59.95
HDMI-1 connected 2560x1440+1920+0 (normal left inverted right x axis y axis) 597mm x 336mm
   2560x1440     59.95 +  143.91*
DP-1 disconnected (normal left inverted right x axis y axis)
   1024x768      60.00*
`
	ds := parseXrandr(out)
	if len(ds) != 2 {
		t.Fatalf("%d screens: %+v", len(ds), ds)
	}
	if d := ds[0]; d.Name != "eDP-1" || !d.Primary || d.Width != 1920 || d.Height != 1080 || d.Hz != 60 {
		t.Errorf("first %+v", d)
	}
	if d := ds[1]; d.Name != "HDMI-1" || d.Primary || d.Width != 2560 || d.Hz != 144 {
		t.Errorf("second %+v", d)
	}
}

func TestParsePactl(t *testing.T) {
	out := `Source #0
	State: SUSPENDED
	Name: alsa_output.pci-0000_00_1f.3.analog-stereo.monitor
	Description: Monitor of Built-in Audio
Source #1
	State: RUNNING
	Name: alsa_input.pci-0000_00_1f.3.analog-stereo
	Description: Built-in Audio Analog Stereo
Source #2
	Name: alsa_input.usb-Blue_Yeti
	Description: Yeti Stereo Microphone
`
	ms := parsePactl(out, "alsa_input.usb-Blue_Yeti")
	if len(ms) != 2 {
		t.Fatalf("%d microphones: %+v", len(ms), ms)
	}
	if ms[0].Name != "Built-in Audio Analog Stereo" || ms[0].Default || ms[1].Name != "Yeti Stereo Microphone" || !ms[1].Default {
		t.Errorf("microphones %+v", ms)
	}
}

func TestJsPad(t *testing.T) {
	if !isXpad("Microsoft X-Box 360 pad") || !isXpad("Xbox Wireless Controller") || isXpad("Sony Interactive Entertainment Wireless Controller") {
		t.Error("isXpad")
	}
	// xpad: axes LX LY LT RX RY RT HatX HatY; buttons A B X Y LB RB Back
	// Start Guide LS RS.
	p := &jsPad{slot: 1, name: "Xbox controller", std: true,
		axes:    []float64{.5, -1, 1, 0, .25, -1, -1, 1},
		buttons: []float64{1, 0, 0, 0, 0, 1, 0, 1, 0, 1, 0}}
	s := p.state(120)
	want := map[int]float64{0: 1, 5: 1, 6: 1, 7: 0, 9: 1, 10: 1, 13: 1, 14: 1}
	for i, v := range s.Buttons {
		if v != want[i] {
			t.Errorf("button %d = %v, want %v", i, v, want[i])
		}
	}
	if s.Axes != [4]float64{.5, -1, 0, .25} || s.Hz != 120 || s.Slot != 1 || !s.Standard {
		t.Errorf("state %+v", s)
	}
	raw := (&jsPad{name: "Generic pad", buttons: []float64{0, 1, 0}, axes: []float64{.1, .2}}).state(0)
	if raw.Standard || len(raw.Buttons) != 3 || raw.Axes != [4]float64{.1, .2, 0, 0} {
		t.Errorf("raw state %+v", raw)
	}
}
