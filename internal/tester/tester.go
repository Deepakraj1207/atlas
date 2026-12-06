// Package tester is what StellarHub's Device Tester needs from the
// computer: the keyboard layout, the keys a terminal can't see, the
// screens' modes, sounds, the microphone, the cameras and the game
// controllers. Every test only reads; nothing on the PC changes.
package tester

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/deepakraj1207/atlas/internal/core"
)

// Service implements core.TesterService.
type Service struct {
	platform
	dataDir string
	mu      sync.Mutex
}

// New creates the service; dataDir keeps the remembered choices.
func New(dataDir string) *Service { return &Service{platform: newPlatform(), dataDir: dataDir} }

func (s *Service) prefsPath() string {
	if s.dataDir == "" {
		return ""
	}
	return filepath.Join(s.dataDir, "tester.json")
}

// Prefs reads the remembered choices.
func (s *Service) Prefs() core.TesterPrefs {
	s.mu.Lock()
	defer s.mu.Unlock()
	var p core.TesterPrefs
	if path := s.prefsPath(); path != "" {
		if b, err := os.ReadFile(path); err == nil {
			_ = json.Unmarshal(b, &p)
		}
	}
	return p
}

// SavePrefs remembers the choices.
func (s *Service) SavePrefs(p core.TesterPrefs) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	path := s.prefsPath()
	if path == "" {
		return nil
	}
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// The microphone's errors (see core).
var (
	ErrDenied = core.ErrMicDenied
	ErrBusy   = core.ErrMicBusy
	ErrNoMic  = core.ErrNoMic
)

// ---- sounds ----------------------------------------------------------------------

// PlayNotes plays the three notes on one side or both.
func (s *Service) PlayNotes(side string, vol float64) error { return s.PlaySound(Notes(side, vol)) }

// PlaySweep plays the frequency sweep.
func (s *Service) PlaySweep(vol float64) error { return s.PlaySound(Sweep(vol)) }

// PlayBack plays what the microphone recorded.
func (s *Service) PlayBack(samples []float32, sampleRate int) error {
	if len(samples) == 0 {
		return errors.New("nothing was recorded")
	}
	return s.PlaySound(Recording(samples, sampleRate))
}

const rate = 44100

// Notes are StellarHub's three notes (C5, E5, G5), 0.22 s apart, each
// fading out over half a second, on "L", "R" or "C" (both), at vol 0–1.
func Notes(side string, vol float64) []byte {
	freqs := []float64{523.25, 659.25, 783.99}
	total := int(rate * (0.22*2 + 0.55))
	pcm := make([][2]float64, total)
	for k, f := range freqs {
		start := int(rate * 0.22 * float64(k))
		n := int(rate * 0.55)
		for i := range n {
			if start+i >= total {
				break
			}
			t := float64(i) / rate
			var g float64
			switch {
			case t < 0.02:
				g = t / 0.02
			default:
				g = math.Pow(0.001, (t-0.02)/0.48) // exponential ramp to 0.001 at 0.5 s
			}
			if t > 0.5 {
				g = 0.001 * (0.55 - t) / 0.05
			}
			v := math.Sin(2*math.Pi*f*t) * g * vol * 0.35
			pcm[start+i][0] += v
			pcm[start+i][1] += v
		}
	}
	for i := range pcm {
		switch side {
		case "L":
			pcm[i][1] = 0
		case "R":
			pcm[i][0] = 0
		}
	}
	return wav(pcm, 2)
}

// SweepSecs is how long StellarHub's frequency sweep lasts.
const SweepSecs = 12.0

// Sweep is StellarHub's frequency sweep: 20 Hz to 20 kHz in 12 seconds,
// exponential, at vol 0–1.
func Sweep(vol float64) []byte {
	n := int(rate * SweepSecs)
	pcm := make([][2]float64, n)
	phase := 0.0
	for i := range n {
		k := float64(i) / float64(n)
		f := 20 * math.Pow(1000, k)
		phase += 2 * math.Pi * f / rate
		fade := math.Min(1, math.Min(float64(i), float64(n-i))/(rate*0.02))
		v := math.Sin(phase) * vol * 0.25 * fade
		pcm[i] = [2]float64{v, v}
	}
	return wav(pcm, 2)
}

// SweepHz is the sweep's frequency after secs.
func SweepHz(secs float64) float64 {
	k := math.Min(1, math.Max(0, secs/SweepSecs))
	return 20 * math.Pow(1000, k)
}

// Recording turns what the microphone heard into a WAV file to play back.
func Recording(samples []float32, sampleRate int) []byte {
	pcm := make([][2]float64, len(samples))
	for i, v := range samples {
		pcm[i] = [2]float64{float64(v), float64(v)}
	}
	return wavRate(pcm, 2, sampleRate)
}

func wav(pcm [][2]float64, ch int) []byte { return wavRate(pcm, ch, rate) }

func wavRate(pcm [][2]float64, ch, r int) []byte {
	var data bytes.Buffer
	for _, s := range pcm {
		for c := range ch {
			v := math.Max(-1, math.Min(1, s[c]))
			_ = binary.Write(&data, binary.LittleEndian, int16(v*math.MaxInt16))
		}
	}
	var b bytes.Buffer
	b.WriteString("RIFF")
	_ = binary.Write(&b, binary.LittleEndian, uint32(36+data.Len()))
	b.WriteString("WAVEfmt ")
	for _, v := range []any{uint32(16), uint16(1), uint16(ch), uint32(r), uint32(r * ch * 2), uint16(ch * 2), uint16(16)} {
		_ = binary.Write(&b, binary.LittleEndian, v)
	}
	b.WriteString("data")
	_ = binary.Write(&b, binary.LittleEndian, uint32(data.Len()))
	b.Write(data.Bytes())
	return b.Bytes()
}

// pcm16 turns little-endian 16-bit samples into floats.
func pcm16(b []byte) []float32 {
	out := make([]float32, len(b)/2)
	for i := range out {
		out[i] = float32(int16(binary.LittleEndian.Uint16(b[i*2:]))) / 32768
	}
	return out
}

// ---- keyboard layouts --------------------------------------------------------------

// langFromXKB maps an X keyboard layout ("us", "gb", "es", "latam"…) to
// StellarHub's layouts.
func langFromXKB(layout, variant string) string {
	switch strings.ToLower(strings.TrimSpace(strings.Split(layout, ",")[0])) {
	case "us":
		return "en-US"
	case "gb", "uk":
		return "en-GB"
	case "es":
		return "es-ES"
	case "latam":
		return "es-419"
	case "fr":
		return "fr-FR"
	case "de":
		return "de-DE"
	case "br":
		return "pt-BR"
	}
	return ""
}

// langFromLCID maps a Windows keyboard layout's language ID to
// StellarHub's layouts.
func langFromLCID(id uint16) string {
	switch id {
	case 0x0409:
		return "en-US"
	case 0x0809:
		return "en-GB"
	case 0x0c0a, 0x040a, 0x0403, 0x042d, 0x0456:
		return "es-ES"
	case 0x080a, 0x2c0a, 0x340a, 0x240a, 0x140a, 0x1c0a, 0x300a, 0x440a, 0x100a, 0x480a, 0x4c0a, 0x180a, 0x3c0a, 0x280a, 0x500a, 0x380a, 0x200a, 0x540a:
		return "es-419"
	case 0x040c, 0x080c:
		return "fr-FR"
	case 0x0407, 0x0c07:
		return "de-DE"
	case 0x0416:
		return "pt-BR"
	}
	return ""
}

var _ core.TesterService = (*Service)(nil)
