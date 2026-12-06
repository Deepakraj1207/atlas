package core

import (
	"context"
	"errors"
	"time"
)

// Device Tester (StellarHub's tester.js): the keyboard, screen, speakers,
// microphone, camera, mouse and game controller tests. The tests change
// nothing on the PC; the service only reads devices and plays sounds.

// Display is a screen and the mode the system has it set to.
type Display struct {
	Name    string
	Width   int
	Height  int
	Hz      int
	Primary bool
}

// AudioInput is a microphone.
type AudioInput struct {
	ID      string
	Name    string
	Default bool
}

// MicFrame is a slice of what the microphone hears: mono samples from -1
// to 1, about a thirtieth of a second.
type MicFrame struct {
	Samples  []float32
	Rate     int
	Channels int
}

// PadState is one game controller as last read. Buttons follow the
// standard layout (StellarHub's PD_BTN): 0 A, 1 B, 2 X, 3 Y, 4 LB, 5 RB,
// 6 LT, 7 RT, 8 View, 9 Menu, 10 left stick, 11 right stick, 12–15 the
// D-pad up, down, left, right. A controller without the standard layout
// reports its raw buttons and Standard is false.
type PadState struct {
	Slot     int
	Name     string
	Standard bool
	Buttons  []float64 // 0 to 1; the triggers are analog
	Axes     [4]float64
	// Hz is how many reports the controller sent in the last second while
	// something moved (0 when unknown).
	Hz        float64
	Rumble    bool
	Wireless  bool
	Battery   string // "", "empty", "low", "medium", "full", "wired"
	Connected bool
}

// TesterPrefs are the tester's remembered choices (StellarHub's settings).
type TesterPrefs struct {
	KbFormat string              `json:"kbFormat,omitempty"`
	KbPick   *KbPick             `json:"kbPick,omitempty"`
	KbMiss   map[string][]string `json:"kbMissing,omitempty"`
	CPSBest  float64             `json:"cpsBest,omitempty"`
	PadDz    *int                `json:"padDz,omitempty"`
}

// KbPick is a keyboard layout chosen by hand, with the one the system used
// then: when the system changes keyboards, the detected one comes back.
type KbPick struct {
	Lang string `json:"lang"`
	Over string `json:"over"`
}

// TesterService is what the Device Tester needs from the computer.
type TesterService interface {
	// KeyboardLayout is the layout the system uses ("en-US", "es-ES"…),
	// or "" when unknown.
	KeyboardLayout() string
	// WatchKeys reports the keys a terminal can't see (Shift, Ctrl, Alt,
	// Win, the lock keys, Print Screen, Pause, Menu) going down and up,
	// by their KeyboardEvent.code names, until ctx ends. Nil on systems
	// where they can't be read.
	WatchKeys(ctx context.Context, key func(code string, down bool)) error
	// CanWatchKeys lists the codes WatchKeys can report.
	CanWatchKeys() []string

	// Displays lists the screens and the mode each is set to.
	Displays(ctx context.Context) ([]Display, error)

	// PlayNotes plays StellarHub's three notes on "L", "R" or "C" (both);
	// PlaySweep its 20 Hz to 20 kHz sweep; PlayBack what the microphone
	// recorded. Volume is 0 to 1. None of them waits; StopSound cuts the
	// sound.
	PlayNotes(side string, vol float64) error
	PlaySweep(vol float64) error
	PlayBack(samples []float32, rate int) error
	StopSound() error

	// Microphones lists the microphones; Listen streams one (the default
	// when id is "") until ctx ends.
	Microphones(ctx context.Context) ([]AudioInput, error)
	Listen(ctx context.Context, id string, frame func(MicFrame)) error

	// Cameras lists the cameras; OpenCamera opens the system's camera app.
	Cameras(ctx context.Context) ([]Device, error)
	OpenCamera() error
	OpenPrivacy(what string) error

	// WatchPads reads the game controllers until ctx ends, calling pads
	// at most 30 times a second; Vibrate runs the motors.
	WatchPads(ctx context.Context, pads func([]PadState)) error
	Vibrate(slot int, strong, weak float64, d time.Duration) error

	Prefs() TesterPrefs
	SavePrefs(TesterPrefs) error
}

// ErrMicDenied is returned when the system's privacy settings block the
// microphone for desktop apps.
var ErrMicDenied = errors.New("access to the microphone is turned off in the privacy settings")

// ErrMicBusy is returned when another program holds the microphone.
var ErrMicBusy = errors.New("another program is using the microphone")

// ErrNoMic is returned when there is no microphone.
var ErrNoMic = errors.New("no microphone was found")
