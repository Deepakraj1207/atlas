//go:build windows

package tester

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/winps"
)

type platform = winPlatform

type winPlatform struct {
	mu    *sync.Mutex
	sound []byte // kept alive while PlaySound reads it
}

func newPlatform() platform { return winPlatform{mu: &sync.Mutex{}} }

var (
	user32  = windows.NewLazySystemDLL("user32.dll")
	winmm   = windows.NewLazySystemDLL("winmm.dll")
	xinput  = windows.NewLazySystemDLL("xinput1_4.dll")
	xinput9 = windows.NewLazySystemDLL("xinput9_1_0.dll")

	pGetAsyncKeyState         = user32.NewProc("GetAsyncKeyState")
	pGetKeyboardLayout        = user32.NewProc("GetKeyboardLayout")
	pGetForegroundWindow      = user32.NewProc("GetForegroundWindow")
	pGetWindowThreadProcessId = user32.NewProc("GetWindowThreadProcessId")
	pEnumDisplayDevicesW      = user32.NewProc("EnumDisplayDevicesW")
	pEnumDisplaySettingsW     = user32.NewProc("EnumDisplaySettingsW")

	pPlaySoundW          = winmm.NewProc("PlaySoundW")
	pWaveInGetNumDevs    = winmm.NewProc("waveInGetNumDevs")
	pWaveInGetDevCapsW   = winmm.NewProc("waveInGetDevCapsW")
	pWaveInOpen          = winmm.NewProc("waveInOpen")
	pWaveInClose         = winmm.NewProc("waveInClose")
	pWaveInPrepareHeader = winmm.NewProc("waveInPrepareHeader")
	pWaveInUnprepare     = winmm.NewProc("waveInUnprepareHeader")
	pWaveInAddBuffer     = winmm.NewProc("waveInAddBuffer")
	pWaveInStart         = winmm.NewProc("waveInStart")
	pWaveInReset         = winmm.NewProc("waveInReset")
)

// KeyboardLayout is the layout of the window in front (the terminal), or
// ATLAS's own when no window is in front (a server with nobody signed in
// at the screen).
func (winPlatform) KeyboardLayout() string {
	if hwnd, _, _ := pGetForegroundWindow.Call(); hwnd != 0 {
		if tid, _, _ := pGetWindowThreadProcessId.Call(hwnd, 0); tid != 0 {
			if hkl, _, _ := pGetKeyboardLayout.Call(tid); hkl != 0 {
				return langFromLCID(uint16(hkl & 0xffff))
			}
		}
	}
	hkl, _, _ := pGetKeyboardLayout.Call(0)
	return langFromLCID(uint16(hkl & 0xffff))
}

// The keys a terminal never passes on, by virtual-key code. Only these
// are read: never letters, digits or anything that types text.
var watchVK = []struct {
	vk   uintptr
	code string
}{
	{0xA0, "ShiftLeft"}, {0xA1, "ShiftRight"}, {0xA2, "ControlLeft"}, {0xA3, "ControlRight"},
	{0xA4, "AltLeft"}, {0xA5, "AltRight"}, {0x5B, "MetaLeft"}, {0x5C, "MetaRight"}, {0x5D, "ContextMenu"},
	{0x14, "CapsLock"}, {0x90, "NumLock"}, {0x91, "ScrollLock"}, {0x2C, "PrintScreen"}, {0x13, "Pause"},
}

func (winPlatform) CanWatchKeys() []string {
	out := make([]string, len(watchVK))
	for i, k := range watchVK {
		out[i] = k.code
	}
	return out
}

// WatchKeys polls the modifier and lock keys every 8 ms while the test
// runs.
func (winPlatform) WatchKeys(ctx context.Context, key func(string, bool)) error {
	down := make([]bool, len(watchVK))
	for i, k := range watchVK {
		r, _, _ := pGetAsyncKeyState.Call(k.vk)
		down[i] = r&0x8000 != 0 // already held when the test starts: not a press
	}
	t := time.NewTicker(8 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
			for i, k := range watchVK {
				r, _, _ := pGetAsyncKeyState.Call(k.vk)
				now := r&0x8000 != 0
				if now != down[i] {
					down[i] = now
					key(k.code, now)
				}
			}
		}
	}
}

// ---- displays ------------------------------------------------------------------

type displayDevice struct {
	cb           uint32
	DeviceName   [32]uint16
	DeviceString [128]uint16
	StateFlags   uint32
	DeviceID     [128]uint16
	DeviceKey    [128]uint16
}

// devMode is DEVMODEW, up to the fields read here.
type devMode struct {
	DeviceName       [32]uint16
	SpecVersion      uint16
	DriverVersion    uint16
	Size             uint16
	DriverExtra      uint16
	Fields           uint32
	Position         [2]int32
	DisplayOrient    uint32
	DisplayFixed     uint32
	Color            int16
	Duplex           int16
	YResolution      int16
	TTOption         int16
	Collate          int16
	FormName         [32]uint16
	LogPixels        uint16
	BitsPerPel       uint32
	PelsWidth        uint32
	PelsHeight       uint32
	DisplayFlags     uint32
	DisplayFrequency uint32
	ICMMethod        uint32
	ICMIntent        uint32
	MediaType        uint32
	DitherType       uint32
	Reserved1        uint32
	Reserved2        uint32
	PanningWidth     uint32
	PanningHeight    uint32
}

const (
	ddActive  = 0x1
	ddPrimary = 0x4
)

func (winPlatform) Displays(context.Context) ([]core.Display, error) {
	var out []core.Display
	for i := uint32(0); i < 32; i++ {
		var dd displayDevice
		dd.cb = uint32(unsafe.Sizeof(dd))
		if r, _, _ := pEnumDisplayDevicesW.Call(0, uintptr(i), uintptr(unsafe.Pointer(&dd)), 0); r == 0 {
			break
		}
		if dd.StateFlags&ddActive == 0 {
			continue
		}
		var dm devMode
		dm.Size = uint16(unsafe.Sizeof(dm))
		const enumCurrent = 0xFFFFFFFF
		if r, _, _ := pEnumDisplaySettingsW.Call(uintptr(unsafe.Pointer(&dd.DeviceName[0])), enumCurrent, uintptr(unsafe.Pointer(&dm))); r == 0 {
			continue
		}
		name := windows.UTF16ToString(dd.DeviceString[:])
		var mon displayDevice
		mon.cb = uint32(unsafe.Sizeof(mon))
		if r, _, _ := pEnumDisplayDevicesW.Call(uintptr(unsafe.Pointer(&dd.DeviceName[0])), 0, uintptr(unsafe.Pointer(&mon)), 0); r != 0 {
			if m := windows.UTF16ToString(mon.DeviceString[:]); m != "" {
				name = m
			}
		}
		out = append(out, core.Display{Name: name, Width: int(dm.PelsWidth), Height: int(dm.PelsHeight), Hz: int(dm.DisplayFrequency), Primary: dd.StateFlags&ddPrimary != 0})
	}
	runtime.KeepAlive(out)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Primary && !out[j].Primary })
	return out, nil
}

// ---- sounds -----------------------------------------------------------------------

const (
	sndAsync     = 0x0001
	sndNoDefault = 0x0002
	sndMemory    = 0x0004
)

// PlaySound plays a WAV file from memory without waiting.
func (p *winPlatform) PlaySound(wav []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	pPlaySoundW.Call(0, 0, 0) // stop what plays, so the old buffer is free
	p.sound = wav
	if r, _, err := pPlaySoundW.Call(uintptr(unsafe.Pointer(&p.sound[0])), 0, sndMemory|sndAsync|sndNoDefault); r == 0 {
		return fmt.Errorf("Windows couldn't play the sound: %v", err)
	}
	return nil
}

func (p *winPlatform) StopSound() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	pPlaySoundW.Call(0, 0, 0)
	return nil
}

// ---- microphone --------------------------------------------------------------------

type waveInCaps struct {
	Mid, Pid      uint16
	DriverVersion uint32
	Pname         [32]uint16
	Formats       uint32
	Channels      uint16
	Reserved      uint16
}

type waveFormat struct {
	FormatTag      uint16
	Channels       uint16
	SamplesPerSec  uint32
	AvgBytesPerSec uint32
	BlockAlign     uint16
	BitsPerSample  uint16
	Size           uint16
}

type waveHdr struct {
	Data          uintptr
	BufferLength  uint32
	BytesRecorded uint32
	User          uintptr
	Flags         uint32
	Loops         uint32
	Next          uintptr
	Reserved      uintptr
}

const (
	waveMapper  = 0xFFFFFFFF
	whdrDone    = 0x1
	mmAllocated = 4
	mmBadDevice = 2
	mmNoDriver  = 6
	micRate     = 16000
)

func (winPlatform) Microphones(context.Context) ([]core.AudioInput, error) {
	n, _, _ := pWaveInGetNumDevs.Call()
	if n == 0 {
		return nil, ErrNoMic
	}
	out := []core.AudioInput{{ID: "", Name: "Default microphone", Default: true}}
	for i := uintptr(0); i < n; i++ {
		var c waveInCaps
		if r, _, _ := pWaveInGetDevCapsW.Call(i, uintptr(unsafe.Pointer(&c)), unsafe.Sizeof(c)); r != 0 {
			continue
		}
		out = append(out, core.AudioInput{ID: fmt.Sprint(i), Name: windows.UTF16ToString(c.Pname[:])})
	}
	return out, nil
}

// micDenied reads Windows' privacy switches for the microphone: the
// whole switch and the one for desktop apps.
func micDenied() bool {
	for _, path := range []string{
		`Software\Microsoft\Windows\CurrentVersion\CapabilityAccessManager\ConsentStore\microphone`,
		`Software\Microsoft\Windows\CurrentVersion\CapabilityAccessManager\ConsentStore\microphone\NonPackaged`,
	} {
		for _, root := range []registry.Key{registry.LOCAL_MACHINE, registry.CURRENT_USER} {
			k, err := registry.OpenKey(root, path, registry.QUERY_VALUE)
			if err != nil {
				continue
			}
			v, _, err := k.GetStringValue("Value")
			k.Close()
			if err == nil && strings.EqualFold(v, "Deny") {
				return true
			}
		}
	}
	return false
}

// Listen records 16-bit mono at 16 kHz with the waveIn API, in four
// buffers of a thirtieth of a second each, until ctx ends.
func (winPlatform) Listen(ctx context.Context, id string, frame func(core.MicFrame)) error {
	if micDenied() {
		return ErrDenied
	}
	dev := uintptr(waveMapper)
	if id != "" {
		var n uint32
		if _, err := fmt.Sscan(id, &n); err == nil {
			dev = uintptr(n)
		}
	}
	wf := waveFormat{FormatTag: 1, Channels: 1, SamplesPerSec: micRate, AvgBytesPerSec: micRate * 2, BlockAlign: 2, BitsPerSample: 16}
	var h uintptr
	if r, _, _ := pWaveInOpen.Call(uintptr(unsafe.Pointer(&h)), dev, uintptr(unsafe.Pointer(&wf)), 0, 0, 0); r != 0 {
		switch r {
		case mmAllocated:
			return ErrBusy
		case mmBadDevice, mmNoDriver:
			return ErrNoMic
		}
		return fmt.Errorf("Windows couldn't open the microphone (error %d)", r)
	}
	const nbuf, size = 4, micRate / 30 * 2
	bufs := make([][]byte, nbuf)
	hdrs := make([]waveHdr, nbuf)
	for i := range hdrs {
		bufs[i] = make([]byte, size)
		hdrs[i] = waveHdr{Data: uintptr(unsafe.Pointer(&bufs[i][0])), BufferLength: size}
		pWaveInPrepareHeader.Call(h, uintptr(unsafe.Pointer(&hdrs[i])), unsafe.Sizeof(hdrs[i]))
		pWaveInAddBuffer.Call(h, uintptr(unsafe.Pointer(&hdrs[i])), unsafe.Sizeof(hdrs[i]))
	}
	defer func() {
		pWaveInReset.Call(h)
		for i := range hdrs {
			pWaveInUnprepare.Call(h, uintptr(unsafe.Pointer(&hdrs[i])), unsafe.Sizeof(hdrs[i]))
		}
		pWaveInClose.Call(h)
		runtime.KeepAlive(bufs)
		runtime.KeepAlive(hdrs)
	}()
	pWaveInStart.Call(h)
	t := time.NewTicker(5 * time.Millisecond)
	defer t.Stop()
	next := 0
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
		for hdrs[next].Flags&whdrDone != 0 {
			n := hdrs[next].BytesRecorded
			frame(core.MicFrame{Samples: pcm16(bufs[next][:n]), Rate: micRate, Channels: 1})
			hdrs[next].Flags &^= whdrDone
			hdrs[next].BytesRecorded = 0
			pWaveInAddBuffer.Call(h, uintptr(unsafe.Pointer(&hdrs[next])), unsafe.Sizeof(hdrs[next]))
			next = (next + 1) % nbuf
		}
	}
}

// ---- cameras ---------------------------------------------------------------------

const camerasScript = `ConvertTo-Json -Compress -InputObject @(Get-PnpDevice -PresentOnly -Class Camera,Image -ErrorAction SilentlyContinue|%{@{n=[string]$_.FriendlyName;s=[string]$_.Status}})`

func (winPlatform) Cameras(ctx context.Context) ([]core.Device, error) {
	var raw []struct{ N, S string }
	if err := winps.JSON(ctx, camerasScript, &raw); err != nil {
		return nil, err
	}
	var out []core.Device
	for _, d := range raw {
		st := "Working"
		switch d.S {
		case "OK":
		case "Error":
			st = "Not working"
		default:
			st = d.S
		}
		out = append(out, core.Device{Kind: "camera", Name: d.N, Status: st, OK: d.S == "OK"})
	}
	return out, nil
}

func (winPlatform) OpenCamera() error { return winps.Open("microsoft.windows.camera:") }

func (winPlatform) OpenPrivacy(what string) error {
	if what == "camera" {
		return winps.Open("ms-settings:privacy-webcam")
	}
	return winps.Open("ms-settings:privacy-microphone")
}

// ---- game controllers ----------------------------------------------------------------

type xinputState struct {
	Packet  uint32
	Buttons uint16
	LT, RT  uint8
	LX, LY  int16
	RX, RY  int16
}

type xinputCaps struct {
	Type, SubType uint8
	Flags         uint16
	Gamepad       [12]byte
	Vibration     [2]uint16
}

type xinputBattery struct{ Type, Level uint8 }

func xproc(name string) *windows.LazyProc {
	if xinput.Load() == nil {
		return xinput.NewProc(name)
	}
	return xinput9.NewProc(name)
}

// The standard layout's buttons, as XInput's bits.
var xButtons = []uint16{0x1000, 0x2000, 0x4000, 0x8000, 0x0100, 0x0200, 0, 0, 0x0020, 0x0010, 0x0040, 0x0080, 0x0001, 0x0002, 0x0004, 0x0008}

// WatchPads polls XInput's four slots every 4 ms. XInput sees Xbox and
// XInput-compatible controllers.
func (winPlatform) WatchPads(ctx context.Context, pads func([]core.PadState)) error {
	get := xproc("XInputGetState")
	if err := get.Find(); err != nil {
		return errors.New("XInput isn't available on this PC")
	}
	caps := xproc("XInputGetCapabilities")
	batt := xinput.NewProc("XInputGetBatteryInformation")
	type slot struct {
		last    uint32
		packets []time.Time
		info    core.PadState
		known   bool
	}
	var slots [4]slot
	poll := time.NewTicker(4 * time.Millisecond)
	defer poll.Stop()
	out := time.NewTicker(time.Second / 30)
	defer out.Stop()
	slow := time.Now()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-poll.C:
			now := time.Now()
			rescan := now.Sub(slow) > 2*time.Second
			if rescan {
				slow = now
			}
			for i := range slots {
				s := &slots[i]
				if !s.known && !rescan {
					continue // an empty slot is only checked every 2 s: it's slow
				}
				var st xinputState
				if r, _, _ := get.Call(uintptr(i), uintptr(unsafe.Pointer(&st))); r != 0 {
					s.known, s.info.Connected = false, false
					continue
				}
				if !s.known {
					s.known = true
					s.info = core.PadState{Slot: i, Name: "Xbox controller", Standard: true, Connected: true}
					var c xinputCaps
					if r, _, _ := caps.Call(uintptr(i), 1, uintptr(unsafe.Pointer(&c))); r == 0 {
						s.info.Wireless = c.Flags&0x2 != 0
						s.info.Rumble = c.Vibration[0] != 0 || c.Vibration[1] != 0
					}
				}
				if st.Packet != s.last {
					s.last = st.Packet
					s.packets = append(s.packets, now)
				}
				for len(s.packets) > 0 && now.Sub(s.packets[0]) > time.Second {
					s.packets = s.packets[1:]
				}
				s.info.Hz = float64(len(s.packets))
				b := make([]float64, 16)
				for k, bit := range xButtons {
					if bit != 0 && st.Buttons&bit != 0 {
						b[k] = 1
					}
				}
				b[6], b[7] = float64(st.LT)/255, float64(st.RT)/255
				s.info.Buttons = b
				// The browser's axes point down for up; XInput's point up.
				s.info.Axes = [4]float64{axis(st.LX), -axis(st.LY), axis(st.RX), -axis(st.RY)}
			}
		case <-out.C:
			var list []core.PadState
			for i := range slots {
				s := &slots[i]
				if !s.known {
					continue
				}
				if batt.Find() == nil && s.info.Wireless {
					var b xinputBattery
					if r, _, _ := batt.Call(uintptr(i), 0, uintptr(unsafe.Pointer(&b))); r == 0 {
						s.info.Battery = batteryText(b)
					}
				}
				list = append(list, s.info)
			}
			pads(list)
		}
	}
}

func axis(v int16) float64 {
	if v < 0 {
		return float64(v) / 32768
	}
	return float64(v) / 32767
}

func batteryText(b xinputBattery) string {
	switch b.Type {
	case 0:
		return ""
	case 1:
		return "wired"
	}
	return [...]string{"empty", "low", "medium", "full"}[b.Level&3]
}

// Vibrate runs the strong (left) and weak (right) motors for d.
func (winPlatform) Vibrate(slot int, strong, weak float64, d time.Duration) error {
	set := xproc("XInputSetState")
	if err := set.Find(); err != nil {
		return errors.New("XInput isn't available on this PC")
	}
	v := [2]uint16{uint16(strong * 65535), uint16(weak * 65535)}
	if r, _, _ := set.Call(uintptr(slot), uintptr(unsafe.Pointer(&v))); r != 0 {
		return errors.New("this controller did not accept the vibration")
	}
	go func() {
		time.Sleep(d)
		off := [2]uint16{}
		set.Call(uintptr(slot), uintptr(unsafe.Pointer(&off)))
	}()
	return nil
}
