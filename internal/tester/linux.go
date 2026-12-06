//go:build !windows

package tester

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

type platform = linuxPlatform

type linuxPlatform struct {
	root string
	mu   *sync.Mutex
	cur  *exec.Cmd // the sound playing now
	tmp  string
}

func newPlatform() platform { return linuxPlatform{root: "/", mu: &sync.Mutex{}} }

func (p linuxPlatform) read(s string) string {
	b, _ := os.ReadFile(filepath.Join(p.root, s))
	return strings.TrimSpace(string(b))
}

// KeyboardLayout reads the console keyboard configuration, or X's.
func (p linuxPlatform) KeyboardLayout() string {
	conf := p.read("etc/default/keyboard")
	var layout, variant string
	for _, line := range strings.Split(conf, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		v = strings.Trim(v, `"'`)
		switch k {
		case "XKBLAYOUT":
			layout = v
		case "XKBVARIANT":
			variant = v
		}
	}
	if layout == "" {
		if out, err := exec.Command("setxkbmap", "-query").Output(); err == nil {
			for _, line := range strings.Split(string(out), "\n") {
				if k, v, ok := strings.Cut(line, ":"); ok && strings.TrimSpace(k) == "layout" {
					layout = strings.TrimSpace(v)
				}
			}
		}
	}
	return langFromXKB(layout, variant)
}

// WatchKeys: a terminal on Linux can't read the keyboard itself without
// root, so the modifier keys can't be seen.
func (linuxPlatform) WatchKeys(context.Context, func(string, bool)) error {
	return errors.New("reading the keyboard directly needs root on Linux")
}

func (linuxPlatform) CanWatchKeys() []string { return nil }

var xrandrMode = regexp.MustCompile(`^\s+(\d+)x(\d+)\s+(.*)$`)

// Displays reads the connected screens; the refresh rate comes from xrandr
// when an X or XWayland display is there.
func (p linuxPlatform) Displays(ctx context.Context) ([]core.Display, error) {
	if os.Getenv("DISPLAY") != "" {
		if out, err := exec.CommandContext(ctx, "xrandr", "--current").Output(); err == nil {
			if ds := parseXrandr(string(out)); len(ds) > 0 {
				return ds, nil
			}
		}
	}
	var out []core.Display
	cons, _ := filepath.Glob(filepath.Join(p.root, "sys/class/drm/card*-*"))
	sort.Strings(cons)
	for _, c := range cons {
		rel, _ := filepath.Rel(p.root, c)
		if p.read(filepath.Join(rel, "status")) != "connected" {
			continue
		}
		d := core.Display{Name: connector(filepath.Base(c))}
		mode := strings.SplitN(p.read(filepath.Join(rel, "modes")), "\n", 2)[0]
		if w, h, ok := strings.Cut(mode, "x"); ok {
			d.Width, _ = strconv.Atoi(w)
			d.Height, _ = strconv.Atoi(strings.TrimRightFunc(h, func(r rune) bool { return r < '0' || r > '9' }))
		}
		out = append(out, d)
	}
	if len(out) > 0 {
		out[0].Primary = true
	}
	return out, nil
}

func connector(name string) string {
	if _, after, ok := strings.Cut(name, "-"); ok {
		return after
	}
	return name
}

// parseXrandr reads `xrandr --current`: the connected outputs and the
// mode marked with "*".
func parseXrandr(s string) []core.Display {
	var out []core.Display
	var cur *core.Display
	for _, line := range strings.Split(s, "\n") {
		if f := strings.Fields(line); len(f) >= 2 && !strings.HasPrefix(line, " ") {
			cur = nil
			if f[1] == "connected" {
				out = append(out, core.Display{Name: f[0], Primary: len(f) > 2 && f[2] == "primary"})
				cur = &out[len(out)-1]
			}
			continue
		}
		m := xrandrMode.FindStringSubmatch(line)
		if cur == nil || m == nil || !strings.Contains(m[3], "*") {
			continue
		}
		cur.Width, _ = strconv.Atoi(m[1])
		cur.Height, _ = strconv.Atoi(m[2])
		for _, r := range strings.Fields(m[3]) {
			if strings.Contains(r, "*") {
				hz, _ := strconv.ParseFloat(strings.TrimRight(r, "*+"), 64)
				cur.Hz = int(hz + .5)
			}
		}
	}
	return out
}

// ---- sounds ------------------------------------------------------------------------

func players() (string, []string) {
	for _, pl := range []string{"pw-play", "paplay", "aplay"} {
		if path, err := exec.LookPath(pl); err == nil {
			if pl == "aplay" {
				return path, []string{"-q"}
			}
			return path, nil
		}
	}
	return "", nil
}

// PlaySound plays a WAV file with PipeWire, PulseAudio or ALSA.
func (p *linuxPlatform) PlaySound(wavData []byte) error {
	path, args := players()
	if path == "" {
		return errors.New("no sound player was found (pw-play, paplay or aplay)")
	}
	_ = p.StopSound()
	f, err := os.CreateTemp("", "atlas-sound-*.wav")
	if err != nil {
		return err
	}
	if _, err := f.Write(wavData); err != nil {
		f.Close()
		os.Remove(f.Name())
		return err
	}
	f.Close()
	cmd := exec.Command(path, append(args, f.Name())...)
	if err := cmd.Start(); err != nil {
		os.Remove(f.Name())
		return err
	}
	p.mu.Lock()
	p.cur, p.tmp = cmd, f.Name()
	p.mu.Unlock()
	go func(name string) {
		_ = cmd.Wait()
		os.Remove(name)
	}(f.Name())
	return nil
}

// StopSound stops the sound playing.
func (p *linuxPlatform) StopSound() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cur != nil && p.cur.Process != nil && p.cur.ProcessState == nil {
		_ = p.cur.Process.Kill()
	}
	p.cur = nil
	return nil
}

// ---- microphone ----------------------------------------------------------------------

// Microphones lists PulseAudio or PipeWire sources (not the monitors of
// the outputs), or ALSA's default.
func (linuxPlatform) Microphones(ctx context.Context) ([]core.AudioInput, error) {
	if _, err := exec.LookPath("pactl"); err == nil {
		def := ""
		if out, err := exec.CommandContext(ctx, "pactl", "get-default-source").Output(); err == nil {
			def = strings.TrimSpace(string(out))
		}
		out, err := exec.CommandContext(ctx, "pactl", "list", "sources").Output()
		if err == nil {
			ins := parsePactl(string(out), def)
			if len(ins) > 0 {
				return ins, nil
			}
		}
	}
	if recorder() == "" {
		return nil, ErrNoMic
	}
	return []core.AudioInput{{ID: "", Name: "Default microphone", Default: true}}, nil
}

// parsePactl reads `pactl list sources`.
func parsePactl(s, def string) []core.AudioInput {
	var out []core.AudioInput
	var name, desc string
	flush := func() {
		if name != "" && !strings.HasSuffix(name, ".monitor") {
			if desc == "" {
				desc = name
			}
			out = append(out, core.AudioInput{ID: name, Name: desc, Default: name == def})
		}
		name, desc = "", ""
	}
	for _, line := range strings.Split(s, "\n") {
		t := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "Source #"):
			flush()
		case strings.HasPrefix(t, "Name: "):
			name = strings.TrimPrefix(t, "Name: ")
		case strings.HasPrefix(t, "Description: "):
			desc = strings.TrimPrefix(t, "Description: ")
		}
	}
	flush()
	return out
}

func recorder() string {
	for _, r := range []string{"parec", "pw-record", "arecord"} {
		if _, err := exec.LookPath(r); err == nil {
			return r
		}
	}
	return ""
}

const micRate = 16000

// Listen records raw 16-bit mono at 16 kHz with parec, pw-record or arecord
// and passes it on in thirtieths of a second. Nothing is saved.
func (linuxPlatform) Listen(ctx context.Context, id string, frame func(core.MicFrame)) error {
	var args []string
	r := recorder()
	switch r {
	case "parec":
		args = []string{"--raw", "--format=s16le", "--rate=16000", "--channels=1", "--latency-msec=30"}
		if id != "" {
			args = append(args, "--device="+id)
		}
	case "pw-record":
		args = []string{"--format", "s16", "--rate", "16000", "--channels", "1"}
		if id != "" {
			args = append(args, "--target", id)
		}
		args = append(args, "-")
	case "arecord":
		args = []string{"-q", "-f", "S16_LE", "-r", "16000", "-c", "1", "-t", "raw"}
	default:
		return errors.New("no recorder was found (parec, pw-record or arecord)")
	}
	cmd := exec.CommandContext(ctx, r, args...)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	br := bufio.NewReaderSize(out, 4096)
	buf := make([]byte, micRate/30*2)
	got := false
	for {
		if _, err := io.ReadFull(br, buf); err != nil {
			_ = cmd.Wait()
			if ctx.Err() != nil {
				return nil
			}
			if !got {
				msg := strings.TrimSpace(stderr.String())
				if strings.Contains(strings.ToLower(msg), "busy") {
					return ErrBusy
				}
				if msg != "" {
					return errors.New(r + ": " + msg)
				}
				return ErrNoMic
			}
			return fmt.Errorf("the microphone stopped: %w", err)
		}
		got = true
		frame(core.MicFrame{Samples: pcm16(buf), Rate: micRate, Channels: 1})
	}
}

// ---- cameras ---------------------------------------------------------------------------

func (p linuxPlatform) Cameras(context.Context) ([]core.Device, error) {
	var out []core.Device
	vids, _ := filepath.Glob(filepath.Join(p.root, "sys/class/video4linux/video*"))
	sort.Strings(vids)
	seen := map[string]bool{}
	for _, v := range vids {
		rel, _ := filepath.Rel(p.root, v)
		name := p.read(filepath.Join(rel, "name"))
		if name == "" || seen[name] {
			continue // each camera has several nodes
		}
		seen[name] = true
		out = append(out, core.Device{Kind: "camera", Name: name, Status: "Working", OK: true})
	}
	return out, nil
}

func (linuxPlatform) OpenCamera() error {
	for _, app := range []string{"snapshot", "cheese", "guvcview", "kamoso"} {
		if path, err := exec.LookPath(app); err == nil {
			cmd := exec.Command(path)
			if err := cmd.Start(); err != nil {
				return err
			}
			go func() { _ = cmd.Wait() }()
			return nil
		}
	}
	return errors.New("no camera app was found; install Snapshot or Cheese")
}

func (linuxPlatform) OpenPrivacy(string) error {
	return errors.New("Linux has no privacy settings for this; check that the device isn't muted or switched off")
}

// ---- game controllers -------------------------------------------------------------------

// js_event: time u32, value s16, type u8, number u8.
const (
	jsButton = 0x01
	jsAxis   = 0x02
	jsInit   = 0x80
)

type jsPad struct {
	slot    int
	name    string
	std     bool
	buttons []float64
	axes    []float64
	events  []time.Time
	gone    bool
}

// WatchPads reads /dev/input/js*: Xbox controllers (the xpad driver) get
// the standard layout, others report their raw buttons.
func (p linuxPlatform) WatchPads(ctx context.Context, pads func([]core.PadState)) error {
	var mu sync.Mutex
	open := map[string]*jsPad{}
	changed := true
	scan := func() {
		devs, _ := filepath.Glob(filepath.Join(p.root, "dev/input/js*"))
		for _, dev := range devs {
			mu.Lock()
			_, ok := open[dev]
			mu.Unlock()
			if ok {
				continue
			}
			f, err := os.Open(dev)
			if err != nil {
				continue
			}
			n, _ := strconv.Atoi(strings.TrimPrefix(filepath.Base(dev), "js"))
			name := p.read(filepath.Join("sys/class/input", filepath.Base(dev), "device/name"))
			if name == "" {
				name = "Controller"
			}
			pad := &jsPad{slot: n, name: name, std: isXpad(name)}
			mu.Lock()
			open[dev] = pad
			changed = true
			mu.Unlock()
			go func(dev string, f *os.File) {
				defer f.Close()
				ev := make([]byte, 8)
				for {
					if _, err := io.ReadFull(f, ev); err != nil {
						mu.Lock()
						delete(open, dev)
						changed = true
						mu.Unlock()
						return
					}
					val := float64(int16(binary.LittleEndian.Uint16(ev[4:]))) / 32767
					typ, num := ev[6], int(ev[7])
					mu.Lock()
					switch typ &^ jsInit {
					case jsButton:
						for len(pad.buttons) <= num {
							pad.buttons = append(pad.buttons, 0)
						}
						pad.buttons[num] = val
					case jsAxis:
						for len(pad.axes) <= num {
							pad.axes = append(pad.axes, 0)
						}
						pad.axes[num] = val
					}
					if typ&jsInit == 0 {
						pad.events = append(pad.events, time.Now())
					}
					changed = true
					mu.Unlock()
				}
			}(dev, f)
		}
	}
	scan()
	tick := time.NewTicker(time.Second / 30)
	defer tick.Stop()
	rescan := time.NewTicker(2 * time.Second)
	defer rescan.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-rescan.C:
			scan()
		case <-tick.C:
			mu.Lock()
			if !changed {
				mu.Unlock()
				continue
			}
			changed = false
			var list []core.PadState
			now := time.Now()
			for _, pad := range open {
				for len(pad.events) > 0 && now.Sub(pad.events[0]) > time.Second {
					pad.events = pad.events[1:]
				}
				list = append(list, pad.state(len(pad.events)))
			}
			mu.Unlock()
			sort.Slice(list, func(i, j int) bool { return list[i].Slot < list[j].Slot })
			pads(list)
		}
	}
}

func isXpad(name string) bool {
	n := strings.ToLower(name)
	return strings.Contains(n, "xbox") || strings.Contains(n, "x-box") || strings.Contains(n, "microsoft x")
}

// state turns the joystick's buttons and axes into the standard layout
// for the xpad driver: axes LX LY LT RX RY RT HatX HatY, buttons A B X Y
// LB RB Back Start Guide LS RS.
func (p *jsPad) state(events int) core.PadState {
	s := core.PadState{Slot: p.slot, Name: p.name, Standard: p.std, Connected: true, Hz: float64(events)}
	ax := func(i int) float64 {
		if i < len(p.axes) {
			return p.axes[i]
		}
		return 0
	}
	bt := func(i int) float64 {
		if i < len(p.buttons) {
			return p.buttons[i]
		}
		return 0
	}
	if !p.std {
		s.Buttons = append([]float64(nil), p.buttons...)
		for i := range 4 {
			s.Axes[i] = ax(i)
		}
		return s
	}
	trig := func(v float64) float64 { return (v + 1) / 2 }
	hat := func(v float64, neg bool) float64 {
		if (neg && v < -.5) || (!neg && v > .5) {
			return 1
		}
		return 0
	}
	s.Buttons = []float64{bt(0), bt(1), bt(2), bt(3), bt(4), bt(5), trig(ax(2)), trig(ax(5)), bt(6), bt(7), bt(9), bt(10),
		hat(ax(7), true), hat(ax(7), false), hat(ax(6), true), hat(ax(6), false), bt(8)}
	s.Axes = [4]float64{ax(0), ax(1), ax(3), ax(4)}
	return s
}

func (linuxPlatform) Vibrate(int, float64, float64, time.Duration) error {
	return errors.New("vibration isn't available for controllers on Linux here")
}
