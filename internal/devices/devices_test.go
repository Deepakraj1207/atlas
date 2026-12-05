package devices

import (
	"bytes"
	"context"
	"encoding/binary"
	"os"
	"testing"

	"github.com/deepakraj1207/atlas/internal/core"
)

type fake struct {
	played []byte
	ds     []core.Device
}

func (f *fake) devices(context.Context) ([]core.Device, error) { return f.ds, nil }
func (f *fake) play(_ context.Context, wav string) error {
	f.played, _ = os.ReadFile(wav)
	return nil
}
func (f *fake) openCamera() error { return nil }

func TestTone(t *testing.T) {
	b := Tone("left", 440, 0.1)
	if !bytes.HasPrefix(b, []byte("RIFF")) || string(b[8:16]) != "WAVEfmt " {
		t.Fatal("not a WAV file")
	}
	if got := binary.LittleEndian.Uint32(b[4:]); int(got) != len(b)-8 {
		t.Errorf("RIFF size %d, file %d", got, len(b))
	}
	pcm := b[44:]
	var leftLoud, rightLoud bool
	for i := 0; i+4 <= len(pcm); i += 4 {
		l := int16(binary.LittleEndian.Uint16(pcm[i:]))
		r := int16(binary.LittleEndian.Uint16(pcm[i+2:]))
		leftLoud = leftLoud || l > 1000
		rightLoud = rightLoud || r != 0
	}
	if !leftLoud || rightLoud {
		t.Errorf("left %v right %v", leftLoud, rightLoud)
	}
}

func TestPlayToneCleansUp(t *testing.T) {
	f := &fake{}
	s := &Service{p: f}
	if err := s.PlayTone(context.Background(), "both"); err != nil {
		t.Fatal(err)
	}
	if len(f.played) < 44 {
		t.Error("nothing played")
	}
	if err := s.PlayTone(context.Background(), "middle"); err == nil {
		t.Error("accepted an unknown speaker")
	}
}

func TestDevicesOrder(t *testing.T) {
	s := &Service{p: &fake{ds: []core.Device{{Kind: "camera"}, {Kind: "screen"}, {Kind: "microphone"}}}}
	ds, _ := s.Devices(context.Background())
	if ds[0].Kind != "screen" || ds[2].Kind != "camera" {
		t.Errorf("%+v", ds)
	}
}
