package tester

import (
	"encoding/binary"
	"math"
	"path/filepath"
	"testing"

	"github.com/deepakraj1207/atlas/internal/core"
)

func wavInfo(t *testing.T, b []byte) (channels, rate, samples int) {
	t.Helper()
	if len(b) < 44 || string(b[:4]) != "RIFF" || string(b[8:16]) != "WAVEfmt " || string(b[36:40]) != "data" {
		t.Fatalf("not a WAV file: % x", b[:min(len(b), 44)])
	}
	channels = int(binary.LittleEndian.Uint16(b[22:]))
	rate = int(binary.LittleEndian.Uint32(b[24:]))
	n := int(binary.LittleEndian.Uint32(b[40:]))
	if n != len(b)-44 {
		t.Fatalf("data size %d, file has %d", n, len(b)-44)
	}
	return channels, rate, n / 2 / channels
}

// peak is the loudest sample on a channel.
func peak(b []byte, ch int) float64 {
	m := 0.0
	for i := 44 + ch*2; i+1 < len(b); i += 4 {
		m = math.Max(m, math.Abs(float64(int16(binary.LittleEndian.Uint16(b[i:])))))
	}
	return m / math.MaxInt16
}

func TestNotes(t *testing.T) {
	ch, r, n := wavInfo(t, Notes("C", 1))
	if ch != 2 || r != 44100 || n != int(44100*0.99) {
		t.Errorf("channels %d rate %d samples %d", ch, r, n)
	}
	l, rr := Notes("L", 1), Notes("R", 1)
	if peak(l, 0) < .2 || peak(l, 1) != 0 {
		t.Errorf("left notes: left %.2f right %.2f", peak(l, 0), peak(l, 1))
	}
	if peak(rr, 1) < .2 || peak(rr, 0) != 0 {
		t.Errorf("right notes: left %.2f right %.2f", peak(rr, 0), peak(rr, 1))
	}
	if q := peak(Notes("C", .5), 0); math.Abs(q-peak(Notes("C", 1), 0)/2) > .01 {
		t.Errorf("half volume peaks at %.2f", q)
	}
}

func TestSweep(t *testing.T) {
	_, _, n := wavInfo(t, Sweep(1))
	if n != 44100*12 {
		t.Errorf("sweep has %d samples", n)
	}
	for secs, want := range map[float64]float64{0: 20, 6: 632.5, 12: 20000, 20: 20000, -1: 20} {
		if got := SweepHz(secs); math.Abs(got-want) > 1 {
			t.Errorf("SweepHz(%v) = %.1f, want %.1f", secs, got, want)
		}
	}
}

func TestRecording(t *testing.T) {
	ch, r, n := wavInfo(t, Recording([]float32{0, .5, -.5, 1}, 16000))
	if ch != 2 || r != 16000 || n != 4 {
		t.Errorf("channels %d rate %d samples %d", ch, r, n)
	}
	got := pcm16([]byte{0x00, 0x40, 0x00, 0xc0})
	if got[0] != .5 || got[1] != -.5 {
		t.Errorf("pcm16 %v", got)
	}
}

func TestLayouts(t *testing.T) {
	for in, want := range map[[2]string]string{{"us", ""}: "en-US", {"gb", ""}: "en-GB", {"es,us", ""}: "es-ES", {"latam", ""}: "es-419", {"fr", ""}: "fr-FR", {"de", "nodeadkeys"}: "de-DE", {"br", ""}: "pt-BR", {"ru", ""}: ""} {
		if got := langFromXKB(in[0], in[1]); got != want {
			t.Errorf("langFromXKB(%q) = %q, want %q", in[0], got, want)
		}
	}
	for in, want := range map[uint16]string{0x0409: "en-US", 0x0809: "en-GB", 0x0c0a: "es-ES", 0x080a: "es-419", 0x040c: "fr-FR", 0x0407: "de-DE", 0x0416: "pt-BR", 0x0419: ""} {
		if got := langFromLCID(in); got != want {
			t.Errorf("langFromLCID(%#x) = %q, want %q", in, got, want)
		}
	}
}

func TestPrefs(t *testing.T) {
	dir := t.TempDir()
	s := New(filepath.Join(dir, "atlas"))
	if p := s.Prefs(); p.KbFormat != "" || p.PadDz != nil {
		t.Errorf("fresh prefs %+v", p)
	}
	dz := 14
	want := core.TesterPrefs{KbFormat: "tkl", KbPick: &core.KbPick{Lang: "de-DE", Over: "en-US"}, KbMiss: map[string][]string{"tkl": {"Insert"}}, CPSBest: 7.4, PadDz: &dz}
	if err := s.SavePrefs(want); err != nil {
		t.Fatal(err)
	}
	got := New(filepath.Join(dir, "atlas")).Prefs()
	if got.KbFormat != "tkl" || got.KbPick == nil || got.KbPick.Lang != "de-DE" || got.KbMiss["tkl"][0] != "Insert" || got.CPSBest != 7.4 || got.PadDz == nil || *got.PadDz != 14 {
		t.Errorf("prefs read back as %+v", got)
	}
	if err := New("").SavePrefs(want); err != nil {
		t.Errorf("no data folder: %v", err)
	}
}
