package tui

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/nav"
	"github.com/deepakraj1207/atlas/internal/tui/screens"
)

type fakeTester struct {
	mu       sync.Mutex
	prefs    core.TesterPrefs
	saved    int
	notes    []string
	sweeps   int
	stops    int
	played   int
	opened   []string
	vibrated []int
	listens  int
	padsOpen int
	micErr   error
	pads     []core.PadState
	watch    []string
}

func newFakeTester() *fakeTester {
	return &fakeTester{pads: []core.PadState{{Slot: 0, Name: "Xbox controller", Standard: true, Buttons: make([]float64, 16), Rumble: true, Connected: true}}}
}

func (f *fakeTester) KeyboardLayout() string { return "en-US" }
func (f *fakeTester) WatchKeys(ctx context.Context, key func(string, bool)) error {
	if len(f.watch) == 0 {
		return nil
	}
	key("ShiftLeft", true)
	key("ShiftLeft", false)
	<-ctx.Done()
	return nil
}
func (f *fakeTester) CanWatchKeys() []string { return f.watch }
func (f *fakeTester) Displays(context.Context) ([]core.Display, error) {
	return []core.Display{{Name: "Generic monitor", Width: 2560, Height: 1440, Hz: 144, Primary: true}}, nil
}
func (f *fakeTester) PlayNotes(side string, _ float64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.notes = append(f.notes, side)
	return nil
}
func (f *fakeTester) PlaySweep(float64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sweeps++
	return nil
}
func (f *fakeTester) PlayBack([]float32, int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.played++
	return nil
}
func (f *fakeTester) StopSound() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stops++
	return nil
}
func (f *fakeTester) Microphones(context.Context) ([]core.AudioInput, error) {
	return []core.AudioInput{{ID: "", Name: "Default microphone", Default: true}, {ID: "1", Name: "USB microphone"}}, nil
}
func (f *fakeTester) Listen(ctx context.Context, _ string, frame func(core.MicFrame)) error {
	f.mu.Lock()
	f.listens++
	err := f.micErr
	f.mu.Unlock()
	if err != nil {
		return err
	}
	frame(core.MicFrame{Samples: []float32{0.5, -0.5, 0.5, -0.5}, Rate: 16000, Channels: 1})
	<-ctx.Done()
	return nil
}
func (f *fakeTester) Cameras(context.Context) ([]core.Device, error) {
	return []core.Device{{Kind: "camera", Name: "Integrated Camera", Status: "Not working"}}, nil
}
func (f *fakeTester) OpenCamera() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.opened = append(f.opened, "camera")
	return nil
}
func (f *fakeTester) OpenPrivacy(what string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.opened = append(f.opened, "privacy-"+what)
	return nil
}
func (f *fakeTester) WatchPads(ctx context.Context, pads func([]core.PadState)) error {
	f.mu.Lock()
	f.padsOpen++
	ps := f.pads
	f.mu.Unlock()
	pads(ps)
	<-ctx.Done()
	f.mu.Lock()
	f.padsOpen--
	f.mu.Unlock()
	return nil
}
func (f *fakeTester) Vibrate(slot int, _, _ float64, _ time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.vibrated = append(f.vibrated, slot)
	return nil
}
func (f *fakeTester) Prefs() core.TesterPrefs { return f.prefs }
func (f *fakeTester) SavePrefs(p core.TesterPrefs) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.prefs = p
	f.saved++
	return nil
}

// clock makes the model's time move only when the test says.
type clock struct{ t time.Time }

func (c *clock) add(d time.Duration) { c.t = c.t.Add(d) }

func withClock(m Model) (Model, *clock) {
	// After any key pressed on the real clock before it: a fixed date
	// fails on the day it names, once the real time passes it.
	c := &clock{t: time.Now().Add(time.Hour)}
	m.now = func() time.Time { return c.t }
	return m, c
}

// holdEsc holds Esc down for over a second: a press, then the terminal's
// repeats.
func holdEsc(t *testing.T, m Model) Model {
	t.Helper()
	m, c := withClock(m)
	for range 40 {
		m = press(t, m, "esc")
		c.add(30 * time.Millisecond)
	}
	// Let go: the repeats stop.
	c.add(time.Second)
	next, cmd := m.Update(testerTickMsg{})
	return drain(t, next.(Model), cmd)
}

func tester(m Model) *screens.Tester {
	s, _ := leafOf(m, nav.DeviceTester).(*screens.Tester)
	return s
}

func TestTesterKeyboard(t *testing.T) {
	m, f := bootMore(t)
	m = open(t, m, nav.DeviceTester, "Keyboard")
	mustShow(t, m.View(), "Device Tester", "[Keyboard]", "Controller", "Press Enter to start", "Layout: English (US)", "The system uses English (US)", "0 of ")

	m = press(t, m, "enter")
	if !tester(m).CapturesInput() {
		t.Fatal("enter didn't start the test")
	}
	for _, k := range []string{"a", "Q", "1", "!", "-", "right"} {
		m = press(t, m, k)
	}
	// Every key went to the test, even the arrows that switch tabs.
	if m.Section() != nav.DeviceTester || m.Screen(nav.DeviceTester).(*screens.Module).TabName() != "Keyboard" {
		t.Fatal("keys leaked out of the keyboard test")
	}
	mustShow(t, m.View(), "Testing: press every key", "5 of ", "Last key right  (ArrowRight)")

	// A single Esc doesn't end it; holding it does.
	m = press(t, m, "esc")
	if !tester(m).CapturesInput() {
		t.Fatal("one esc ended the test")
	}
	m = holdEsc(t, m)
	if tester(m).CapturesInput() {
		t.Fatal("holding esc didn't end the test")
	}
	mustShow(t, m.View(), "Test paused")

	// The format and the language are remembered.
	m = press(t, m, "f")
	if f.tst.prefs.KbFormat != "laptopnum" {
		t.Errorf("format saved %q", f.tst.prefs.KbFormat)
	}
	m = press(t, m, "g")
	if p := f.tst.prefs.KbPick; p == nil || p.Lang == "en-US" || p.Over != "en-US" {
		t.Errorf("language saved %+v", p)
	}
	mustShow(t, m.View(), "not this one", "w uses it")
	m = press(t, m, "w")
	if f.tst.prefs.KbPick != nil {
		t.Error("w didn't go back to the system's layout")
	}

	// Missing keys: marked keys leave the total.
	before := m.View()
	m = press(t, m, "k")
	m = press(t, m, " ")
	m = press(t, m, "esc")
	if len(f.tst.prefs.KbMiss["laptopnum"]) != 1 {
		t.Errorf("missing keys saved %v", f.tst.prefs.KbMiss)
	}
	mustShow(t, m.View(), "1 key marked as missing")
	if before == m.View() {
		t.Error("marking a key changed nothing")
	}
	m = press(t, m, "c")
	mustShow(t, m.View(), "Keyboard test reset")
}

func TestTesterKeyboardWatchesModifiers(t *testing.T) {
	m, f := bootMore(t)
	f.tst.watch = []string{"ShiftLeft", "ShiftRight", "ControlLeft"}
	m = open(t, m, nav.DeviceTester, "Keyboard")
	m = press(t, m, "enter")
	if m.more.tst.keys == nil {
		t.Fatal("the keys a terminal can't see aren't watched during the test")
	}
	mustShow(t, m.View(), "Last key ShiftLeft")
	m = holdEsc(t, m)
	if m.more.tst.keys != nil {
		t.Error("still watching keys after the test")
	}
}

func TestTesterScreen(t *testing.T) {
	m, _ := bootMore(t)
	m = open(t, m, nav.DeviceTester, "Screen")
	mustShow(t, m.View(), "[Screen]", "Dead pixels and uniformity", "Black", "Grid", "144 Hz", "2560×1440", "Seen 0 of 9")
	m = press(t, m, "enter")
	lines := strings.Split(m.View(), "\n")
	if len(lines) != 40 || !strings.Contains(m.View(), "Black · Look for bright dots") {
		t.Fatalf("full screen: %d lines\n%s", len(lines), m.View())
	}
	m = press(t, m, " ")
	mustShow(t, m.View(), "White · Look for dark dots")
	m = press(t, m, "h")
	if strings.Contains(m.View(), "White") {
		t.Error("h didn't hide the caption")
	}
	m = press(t, m, "esc")
	mustShow(t, m.View(), "[Screen]", "Seen 2 of 9")
}

func TestTesterSpeakers(t *testing.T) {
	m, f := bootMore(t)
	m, c := withClock(m)
	m = open(t, m, nav.DeviceTester, "Speakers")
	mustShow(t, m.View(), "[Speakers]", "Left", "Right", "Test volume", "50%", "Frequency sweep", "20 Hz", "ready to start")
	m = press(t, m, "[")
	m = press(t, m, "enter")
	m = press(t, m, "+")
	if strings.Join(f.tst.notes, ",") != "L,C" {
		t.Errorf("notes %v", f.tst.notes)
	}
	mustShow(t, m.View(), "60%", "((●)) Left", "((●)) Right")
	m = press(t, m, "s")
	if f.tst.sweeps != 1 || m.data.Sweep == nil {
		t.Fatal("s didn't start the sweep")
	}
	c.add(6 * time.Second)
	mustShow(t, m.View(), "632 Hz", "playing now", "s stops it")
	// Leaving the tab stops the sound.
	m = press(t, m, "right")
	if f.tst.stops != 1 || m.data.Sweep != nil {
		t.Errorf("stops %d, sweep %v", f.tst.stops, m.data.Sweep)
	}
	m = press(t, m, "left")
	m = press(t, m, "s")
	c.add(13 * time.Second)
	next, cmd := m.Update(testerTickMsg{})
	m = drain(t, next.(Model), cmd)
	mustShow(t, m.View(), "finished", "s starts the sweep")
}

func TestTesterMicrophone(t *testing.T) {
	m, f := bootMore(t)
	m, c := withClock(m)
	m = open(t, m, nav.DeviceTester, "Microphone")
	mustShow(t, m.View(), "[Microphone]", "Enter allows the microphone", "Default microphone", "USB microphone", "Turn the microphone on first")
	m = press(t, m, "enter")
	if m.data.Mic == nil || f.tst.listens != 1 {
		t.Fatal("enter didn't start listening")
	}
	mustShow(t, m.View(), "listening", "-6", "dB", "16,000 Hz, mono", "r records 5 s")
	m = press(t, m, "r")
	next, _ := m.Update(micFrameMsg{core.MicFrame{Samples: make([]float32, 8000), Rate: 16000}})
	m = next.(Model)
	mustShow(t, m.View(), "Recording")
	c.add(5 * time.Second)
	next, cmd := m.Update(micFrameMsg{core.MicFrame{Samples: make([]float32, 8000), Rate: 16000}})
	m = drain(t, next.(Model), cmd)
	if f.tst.played != 1 {
		t.Fatalf("played %d", f.tst.played)
	}
	mustShow(t, m.View(), "Playing")
	c.add(2 * time.Second)
	next, cmd = m.Update(testerTickMsg{})
	m = drain(t, next.(Model), cmd)
	mustShow(t, m.View(), "r records 5 s")

	// Esc turns it off before leaving.
	m = press(t, m, "esc")
	if m.data.Mic != nil || m.Section() != nav.DeviceTester {
		t.Fatal("esc didn't just turn the microphone off")
	}
	// Leaving the tab turns it off too.
	m = press(t, m, "enter")
	m = press(t, m, "right")
	if m.data.Mic != nil || m.more.tst.mic != nil {
		t.Error("the microphone stayed on after leaving its tab")
	}
}

func TestTesterMicrophoneBlocked(t *testing.T) {
	m, f := bootMore(t)
	f.tst.micErr = core.ErrMicDenied
	m = open(t, m, nav.DeviceTester, "Microphone")
	m = press(t, m, "enter")
	mustShow(t, m.View(), "The microphone is blocked", "Access to the microphone is turned off", "o opens the privacy settings")
	m = press(t, m, "o")
	if len(f.tst.opened) != 1 || f.tst.opened[0] != "privacy-microphone" {
		t.Errorf("opened %v", f.tst.opened)
	}
}

func TestTesterCamera(t *testing.T) {
	m, f := bootMore(t)
	m = open(t, m, nav.DeviceTester, "Camera")
	mustShow(t, m.View(), "[Camera]", "Enter opens the camera app", "Integrated Camera", "Not working")
	m = press(t, m, "enter")
	if len(f.tst.opened) != 1 || f.tst.opened[0] != "camera" {
		t.Errorf("opened %v", f.tst.opened)
	}
}

func TestTesterMouse(t *testing.T) {
	m, f := bootMore(t)
	m, c := withClock(m)
	m = open(t, m, nav.DeviceTester, "Mouse")
	mustShow(t, m.View(), "[Mouse]", "CPS test", "Enter starts the test")
	m = press(t, m, "enter")
	click := func(b tea.MouseButton) {
		next, _ := m.Update(tea.MouseMsg{X: 5, Y: 7, Action: tea.MouseActionPress, Button: b})
		m = next.(Model)
	}
	for range 10 {
		click(tea.MouseButtonLeft)
		c.add(100 * time.Millisecond)
	}
	click(tea.MouseButtonRight)
	click(tea.MouseButtonWheelDown)
	click(tea.MouseButtonBackward)
	c.add(70 * time.Millisecond)
	click(tea.MouseButtonBackward)
	c.add(10 * time.Millisecond)
	click(tea.MouseButtonBackward)
	mustShow(t, m.View(), "Keep going", "Side back: two presses in under 60 ms")
	c.add(5 * time.Second)
	next, cmd := m.Update(testerTickMsg{})
	m = drain(t, next.(Model), cmd)
	mustShow(t, m.View(), "New best", "Best 2.0", "Double clicks")
	if f.tst.prefs.CPSBest != 2 {
		t.Errorf("best saved %v", f.tst.prefs.CPSBest)
	}
	m = press(t, m, "esc")
	if tester(m).CapturesInput() {
		t.Error("esc didn't end the mouse test")
	}
}

func TestTesterController(t *testing.T) {
	m, f := bootMore(t)
	m = open(t, m, nav.DeviceTester, "Controller")
	next, _ := m.Update(tea.WindowSizeMsg{Width: 160, Height: 80})
	m = next.(Model)
	if f.tst.padsOpen != 1 {
		t.Fatalf("controllers read %d times", f.tst.padsOpen)
	}
	mustShow(t, m.View(), "Xbox controller", "Controller 1 · standard layout · 16 buttons", "Left stick", "0 of 24 controls", "Waiting", "Dead zone 10%", "v vibrates", "○ A")
	// Pressing A and pushing the left stick up tick them off.
	p := f.tst.pads[0]
	p.Buttons = append([]float64(nil), p.Buttons...)
	p.Buttons[0] = 1
	p.Axes = [4]float64{0, -1, 0, 0}
	next, _ = m.Update(padsReadMsg{[]core.PadState{p}})
	m = next.(Model)
	mustShow(t, m.View(), "2 of 24 controls", "✓ A", "✓ Left stick up", "Pressed: A")
	m = press(t, m, "]")
	if f.tst.prefs.PadDz == nil || *f.tst.prefs.PadDz != 11 {
		t.Errorf("dead zone saved %v", f.tst.prefs.PadDz)
	}
	m = press(t, m, "v")
	if len(f.tst.vibrated) != 1 {
		t.Error("v didn't vibrate")
	}
	// Leaving the tab stops reading.
	m = press(t, m, "left")
	time.Sleep(20 * time.Millisecond)
	f.tst.mu.Lock()
	open := f.tst.padsOpen
	f.tst.mu.Unlock()
	if open != 0 || m.more.tst.pads != nil {
		t.Error("controllers still read after leaving the tab")
	}
}

func TestTesterNoController(t *testing.T) {
	m, f := bootMore(t)
	f.tst.pads = nil
	m = open(t, m, nav.DeviceTester, "Controller")
	mustShow(t, m.View(), "Connect a controller and press any button", "Bluetooth", "USB")
}

func TestTesterFitsEverySize(t *testing.T) {
	m, f := bootMore(t)
	f.tst.watch = []string{"ShiftLeft"}
	for _, tab := range screens.TesterTabNames() {
		m = open(t, m, nav.DeviceTester, tab)
		if tab == "Microphone" {
			m = press(t, m, "enter")
		}
		for _, sz := range [][2]int{{80, 24}, {100, 30}, {160, 45}} {
			next, _ := m.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
			lines := strings.Split(next.(Model).View(), "\n")
			if len(lines) > sz[1] {
				t.Errorf("%s at %dx%d: %d lines", tab, sz[0], sz[1], len(lines))
			}
			for i, l := range lines {
				if w := lipgloss.Width(l); w > sz[0] {
					t.Errorf("%s at %dx%d line %d is %d wide: %q", tab, sz[0], sz[1], i, w, l)
				}
			}
		}
		if tab == "Microphone" {
			m = press(t, m, "esc")
		}
	}
}
