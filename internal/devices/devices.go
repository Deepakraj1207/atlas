// Package devices lists cameras, microphones, speakers and screens and
// plays short test tones. The keyboard, mouse and screen tests themselves
// run in the terminal and need nothing from here.
package devices

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"

	"github.com/deepakraj1207/atlas/internal/core"
)

type platform interface {
	devices(ctx context.Context) ([]core.Device, error)
	play(ctx context.Context, wav string) error
	openCamera() error
}

// Service implements core.DeviceService.
type Service struct{ p platform }

// New creates the service for this computer.
func New() *Service { return &Service{p: newPlatform()} }

var kindOrder = map[string]int{"screen": 0, "speaker": 1, "microphone": 2, "camera": 3, "sound card": 4}

// Devices lists the devices, screens first.
func (s *Service) Devices(ctx context.Context) ([]core.Device, error) {
	ds, err := s.p.devices(ctx)
	sort.SliceStable(ds, func(i, j int) bool { return kindOrder[ds[i].Kind] < kindOrder[ds[j].Kind] })
	return ds, err
}

// PlayTone plays a short tone on "left", "right" or "both" speakers.
func (s *Service) PlayTone(ctx context.Context, channel string) error {
	if channel != "left" && channel != "right" && channel != "both" {
		return fmt.Errorf("unknown speaker %q", channel)
	}
	f, err := os.CreateTemp("", "atlas-tone-*.wav")
	if err != nil {
		return err
	}
	path := f.Name()
	defer os.Remove(path)
	if _, err := f.Write(Tone(channel, 440, 0.8)); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return s.p.play(ctx, filepath.Clean(path))
}

// OpenCamera opens the system's camera app.
func (s *Service) OpenCamera() error { return s.p.openCamera() }

// Tone builds a 16-bit stereo WAV file with a sine wave on one or both
// channels, faded in and out so it doesn't click.
func Tone(channel string, hz float64, secs float64) []byte {
	const rate = 44100
	n := int(rate * secs)
	var pcm bytes.Buffer
	for i := range n {
		t := float64(i) / rate
		fade := math.Min(1, math.Min(float64(i), float64(n-i))/(rate*0.02))
		v := int16(math.Sin(2*math.Pi*hz*t) * 0.4 * fade * math.MaxInt16)
		l, r := v, v
		if channel == "right" {
			l = 0
		}
		if channel == "left" {
			r = 0
		}
		_ = binary.Write(&pcm, binary.LittleEndian, [2]int16{l, r})
	}
	var b bytes.Buffer
	b.WriteString("RIFF")
	_ = binary.Write(&b, binary.LittleEndian, uint32(36+pcm.Len()))
	b.WriteString("WAVEfmt ")
	for _, v := range []any{uint32(16), uint16(1), uint16(2), uint32(rate), uint32(rate * 4), uint16(4), uint16(16)} {
		_ = binary.Write(&b, binary.LittleEndian, v)
	}
	b.WriteString("data")
	_ = binary.Write(&b, binary.LittleEndian, uint32(pcm.Len()))
	b.Write(pcm.Bytes())
	return b.Bytes()
}

var _ core.DeviceService = (*Service)(nil)
