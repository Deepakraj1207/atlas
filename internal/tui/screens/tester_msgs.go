package screens

import (
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

// Device Tester messages: the screen asks, the root does.

// SaveTesterPrefsMsg remembers the tester's choices.
type SaveTesterPrefsMsg struct{ Prefs core.TesterPrefs }

// KeyWatchMsg is a key the terminal can't see, going down or up.
type KeyWatchMsg struct {
	Code string
	Down bool
}

// PadsMsg is the game controllers as last read.
type PadsMsg struct{ Pads []core.PadState }

// TesterTickMsg moves what the tester shows with the clock.
type TesterTickMsg struct{}

// LoadDisplaysMsg reads the screens again.
type LoadDisplaysMsg struct{}

// PlayNotesMsg plays the three notes on "L", "R" or "C" (both).
type PlayNotesMsg struct {
	Side string
	Vol  float64
}

// PlaySweepMsg plays the frequency sweep.
type PlaySweepMsg struct{ Vol float64 }

// StopSoundMsg cuts the sound.
type StopSoundMsg struct{}

// StartMicMsg listens to a microphone ("" for the default).
type StartMicMsg struct{ ID string }

// StopMicMsg turns the microphone off.
type StopMicMsg struct{}

// RecordMicMsg records five seconds and plays them back.
type RecordMicMsg struct{}

// LoadMicsMsg lists the microphones again.
type LoadMicsMsg struct{}

// LoadCamerasMsg lists the cameras again.
type LoadCamerasMsg struct{}

// OpenPrivacyMsg opens the system's privacy settings for "microphone" or
// "camera".
type OpenPrivacyMsg struct{ What string }

// VibrateMsg runs a controller's motors for 0.7 s.
type VibrateMsg struct {
	Slot         int
	Strong, Weak float64
}

// SoundRun is the sweep while it plays.
type SoundRun struct{ Started time.Time }

// MicView is the microphone while it listens.
type MicView struct {
	ID   string
	Rate int
	// Wave is the last frame; Level and Peak are 0 to 1, DB the level in
	// decibels.
	Wave        []float32
	Level, Peak float64
	DB          float64
	Rec         *MicRec
}

// MicRec is a five-second recording and its playback.
type MicRec struct {
	Started time.Time
	Playing bool
}

// TesterView is the Device Tester's part of DataView.
type TesterView struct {
	TesterAvailable bool
	TesterPrefs     core.TesterPrefs
	TesterPrefsRead bool

	// KbDetected is the system's keyboard layout; KbWatchable the keys the
	// system lets ATLAS see beyond what the terminal sends.
	KbDetected  string
	KbWatchable []string

	Displays     []core.Display
	DisplaysRead bool
	DisplaysErr  string

	Sweep      *SoundRun
	SweepDone  string
	NotesUntil time.Time
	NotesSide  string

	Mics        []core.AudioInput
	MicsRead    bool
	MicsErr     string
	Mic         *MicView
	MicErr      string
	MicErrTitle string
	MicDenied   bool

	Cameras     []core.Device
	CamerasRead bool
	CamerasErr  string

	Pads    []core.PadState
	PadsErr string
}
