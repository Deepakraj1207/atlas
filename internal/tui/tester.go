package tui

import (
	"context"
	"errors"
	"math"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/components"
	"github.com/deepakraj1207/atlas/internal/tui/screens"
)

// Device Tester: the root starts and stops what the open tab needs (the
// keys a terminal can't see, the microphone, the controllers, sounds) and
// passes what they report to the screen. Nothing runs while the tab isn't
// on screen.

// testerState is what the tester has running.
type testerState struct {
	opened bool
	load   struct{ displays, mics, cams bool }

	keys, mic, pads *stream
	keysFailed      bool
	ticking         bool

	rec       []float32
	recording bool
	playUntil time.Time
}

// stream is a background reader whose messages come back one at a time.
type stream struct {
	ch     chan tea.Msg
	cancel context.CancelFunc
}

func (s *stream) stop() {
	if s != nil {
		s.cancel()
	}
}

type (
	streamMsg struct {
		msg tea.Msg
		ch  chan tea.Msg
	}
	streamEndMsg struct{ err error }
	keyWatched   struct {
		code string
		down bool
	}
	micFrameMsg     struct{ f core.MicFrame }
	padsReadMsg     struct{ pads []core.PadState }
	displaysReadMsg struct {
		ds  []core.Display
		err error
	}
	micsReadMsg struct {
		ms  []core.AudioInput
		err error
	}
	camerasReadMsg struct {
		cs  []core.Device
		err error
	}
	testerErrMsg  struct{ text string }
	testerTickMsg struct{}
)

// testerTickEvery redraws the moving parts (0: never, for tests).
var testerTickEvery = 100 * time.Millisecond

func testerModule() *screens.Module {
	var tabs []screens.ModuleTab
	for i, name := range screens.TesterTabNames() {
		tabs = append(tabs, screens.ModuleTab{Name: name, Screen: screens.NewTester(i)})
	}
	return screens.NewModule("Device Tester", tabs...)
}

// streamIdle ends a wait for a stream's next message after this long
// (0: wait until the stream ends). Tests set it so that draining commands
// doesn't wait on a controller that never moves.
var streamIdle time.Duration

// startStream runs read in the background until the stream is stopped.
// Frames that come faster than they are drawn are dropped; the end always
// arrives, and the channel closes after it.
func startStream(read func(ctx context.Context, send func(tea.Msg)) error) (*stream, tea.Cmd) {
	ctx, cancel := context.WithCancel(context.Background())
	s := &stream{ch: make(chan tea.Msg, 256), cancel: cancel}
	var mu sync.Mutex
	closed := false
	go func() {
		err := read(ctx, func(m tea.Msg) {
			mu.Lock()
			defer mu.Unlock()
			if closed {
				return
			}
			select {
			case s.ch <- m:
			default:
			}
		})
		mu.Lock()
		defer mu.Unlock()
		if ctx.Err() == nil {
			select {
			case s.ch <- streamEndMsg{err: err}:
			default:
				// Full of frames nobody reads any more.
			}
		}
		closed = true
		close(s.ch)
	}()
	return s, waitStream(s.ch)
}

func waitStream(ch chan tea.Msg) tea.Cmd {
	return func() tea.Msg {
		var idle <-chan time.Time
		if streamIdle > 0 {
			idle = time.After(streamIdle)
		}
		select {
		case m, ok := <-ch:
			if !ok {
				return nil
			}
			return streamMsg{msg: m, ch: ch}
		case <-idle:
			return nil
		}
	}
}

func (m Model) testerLeaf() *screens.Tester {
	s, _ := m.leaf().(*screens.Tester)
	return s
}

// ensureTester reads what the open tab shows, the first time.
func (m Model) ensureTester(s *screens.Tester) (Model, tea.Cmd) {
	svc, x, d := m.more.tester, &m.more.tst, &m.data
	if svc == nil {
		return m, nil
	}
	if !x.opened {
		x.opened = true
		d.TesterPrefs, d.TesterPrefsRead = svc.Prefs(), true
		d.KbDetected = svc.KeyboardLayout()
		d.KbWatchable = svc.CanWatchKeys()
	}
	switch s.Tab() {
	case screens.TestScreen:
		if !d.DisplaysRead && !x.load.displays {
			x.load.displays = true
			return m, loadDisplays(svc)
		}
	case screens.TestMic:
		if !d.MicsRead && !x.load.mics {
			x.load.mics = true
			return m, loadMics(svc)
		}
	case screens.TestCamera:
		if !d.CamerasRead && !x.load.cams {
			x.load.cams = true
			return m, loadCameras(svc)
		}
	}
	return m, nil
}

func loadDisplays(svc core.TesterService) tea.Cmd {
	return run(30*time.Second, func(ctx context.Context) tea.Msg {
		ds, err := svc.Displays(ctx)
		return displaysReadMsg{ds: ds, err: err}
	})
}

func loadMics(svc core.TesterService) tea.Cmd {
	return run(30*time.Second, func(ctx context.Context) tea.Msg {
		ms, err := svc.Microphones(ctx)
		return micsReadMsg{ms: ms, err: err}
	})
}

func loadCameras(svc core.TesterService) tea.Cmd {
	return run(time.Minute, func(ctx context.Context) tea.Msg {
		cs, err := svc.Cameras(ctx)
		return camerasReadMsg{cs: cs, err: err}
	})
}

// syncTester starts and stops what the tester runs to match what is on
// screen. It runs after every message.
func (m Model) syncTester() (Model, tea.Cmd) {
	svc, x, d := m.more.tester, &m.more.tst, &m.data
	if svc == nil {
		return m, nil
	}
	s := m.testerLeaf()
	tab := -1
	if s != nil {
		tab = s.Tab()
	}
	var cmds []tea.Cmd
	// The keys the terminal can't see, while the keyboard test runs.
	wantKeys := s != nil && s.Capturing() && len(d.KbWatchable) > 0 && !x.keysFailed
	switch {
	case wantKeys && x.keys == nil:
		var c tea.Cmd
		x.keys, c = startStream(func(ctx context.Context, send func(tea.Msg)) error {
			return svc.WatchKeys(ctx, func(code string, down bool) { send(keyWatched{code, down}) })
		})
		cmds = append(cmds, c)
	case !wantKeys && x.keys != nil:
		x.keys.stop()
		x.keys = nil
	}
	// The controllers, while their tab is open.
	wantPads := tab == screens.TestController
	switch {
	case wantPads && x.pads == nil && d.PadsErr == "":
		var c tea.Cmd
		x.pads, c = startStream(func(ctx context.Context, send func(tea.Msg)) error {
			return svc.WatchPads(ctx, func(p []core.PadState) { send(padsReadMsg{p}) })
		})
		cmds = append(cmds, c)
	case !wantPads && x.pads != nil:
		x.pads.stop()
		x.pads = nil
		d.Pads = nil
	case !wantPads:
		d.PadsErr = ""
	}
	// The microphone turns off when its tab is left.
	if tab != screens.TestMic && x.mic != nil {
		m.stopMic()
	}
	// So does the sound when the speakers' tab is left.
	if tab != screens.TestSpeakers && (d.Sweep != nil || m.now().Before(d.NotesUntil)) {
		d.Sweep, d.NotesUntil = nil, time.Time{}
		cmds = append(cmds, stopSound(svc))
	}
	if s != nil && !x.ticking && testerTickEvery > 0 && (s.Ticking(m.dataView(), m.now()) || x.recording || !x.playUntil.IsZero()) {
		x.ticking = true
		cmds = append(cmds, tea.Tick(testerTickEvery, func(time.Time) tea.Msg { return testerTickMsg{} }))
	}
	return m, tea.Batch(cmds...)
}

func stopSound(svc core.TesterService) tea.Cmd {
	return func() tea.Msg {
		_ = svc.StopSound()
		return nil
	}
}

func (m *Model) stopMic() {
	x, d := &m.more.tst, &m.data
	x.mic.stop()
	x.mic, x.recording, x.rec, x.playUntil = nil, false, nil, time.Time{}
	d.Mic = nil
}

func (x *testerState) stopAll() {
	for _, s := range []*stream{x.keys, x.mic, x.pads} {
		s.stop()
	}
}

// advanceTester ends the sweep and the recording when their time is up.
func (m *Model) advanceTester(now time.Time) tea.Cmd {
	svc, x, d := m.more.tester, &m.more.tst, &m.data
	if r := d.Sweep; r != nil && now.Sub(r.Started).Seconds() >= 12 {
		d.Sweep, d.SweepDone = nil, "finished"
	}
	if mic := d.Mic; mic != nil && mic.Rec != nil {
		switch {
		case x.recording && now.Sub(mic.Rec.Started) >= 5*time.Second:
			x.recording = false
			mic.Rec.Playing = true
			rate := max(mic.Rate, 1)
			samples := x.rec
			x.rec = nil
			x.playUntil = now.Add(time.Duration(float64(len(samples))/float64(rate)*float64(time.Second)) + 300*time.Millisecond)
			return func() tea.Msg {
				if err := svc.PlayBack(samples, rate); err != nil {
					return testerErrMsg{"Couldn't play the recording: " + err.Error()}
				}
				return nil
			}
		case mic.Rec.Playing && now.After(x.playUntil):
			mic.Rec, x.playUntil = nil, time.Time{}
		}
	}
	return nil
}

func micTitle(err error) (string, bool) {
	switch {
	case errors.Is(err, core.ErrMicDenied):
		return "The microphone is blocked", true
	case errors.Is(err, core.ErrMicBusy):
		return "The microphone is busy", false
	case errors.Is(err, core.ErrNoMic):
		return "No microphone found", false
	}
	return "Couldn't open the microphone", false
}

// updateTester handles the Device Tester's messages; ok is false for others.
func (m Model) updateTester(msg tea.Msg) (Model, tea.Cmd, bool) {
	svc, x, d := m.more.tester, &m.more.tst, &m.data
	switch msg := msg.(type) {
	case streamMsg:
		var cur *stream
		for _, s := range []*stream{x.keys, x.mic, x.pads} {
			if s != nil && s.ch == msg.ch {
				cur = s
			}
		}
		if cur == nil {
			return m, nil, true // a stream that was stopped
		}
		if end, ok := msg.msg.(streamEndMsg); ok {
			switch cur {
			case x.mic:
				m.stopMic()
				if end.err != nil {
					d.MicErrTitle, d.MicDenied = micTitle(end.err)
					d.MicErr = sentence(end.err.Error())
				}
			case x.pads:
				x.pads = nil
				d.Pads = nil
				d.PadsErr = "they stopped answering"
				if end.err != nil {
					d.PadsErr = end.err.Error()
				}
			case x.keys:
				x.keys, x.keysFailed = nil, true
			}
			return m, nil, true
		}
		next, cmd, _ := m.updateTester(msg.msg)
		return next, tea.Batch(cmd, waitStream(msg.ch)), true
	case keyWatched:
		next, cmd := m.updateScreen(screens.KeyWatchMsg{Code: msg.code, Down: msg.down})
		return next.(Model), cmd, true
	case padsReadMsg:
		d.Pads = msg.pads
		next, cmd := m.updateScreen(screens.PadsMsg{Pads: msg.pads})
		return next.(Model), cmd, true
	case micFrameMsg:
		mic := d.Mic
		if mic == nil {
			return m, nil, true
		}
		f := msg.f
		mic.Rate = f.Rate
		mic.Wave = f.Samples
		var sum float64
		for _, v := range f.Samples {
			sum += float64(v) * float64(v)
		}
		rms := math.Sqrt(sum / float64(max(len(f.Samples), 1)))
		db := -60.0
		if rms > 0 {
			db = math.Max(-60, 20*math.Log10(rms))
		}
		mic.DB = db
		mic.Level = (db + 60) / 60
		mic.Peak = math.Max(mic.Peak*0.97, mic.Level)
		if x.recording {
			x.rec = append(x.rec, f.Samples...)
		}
		return m, m.advanceTester(m.now()), true
	case testerTickMsg:
		x.ticking = false
		cmd := m.advanceTester(m.now())
		next, scmd := m.updateScreen(screens.TesterTickMsg{})
		return next.(Model), tea.Batch(cmd, scmd), true
	case displaysReadMsg:
		x.load.displays = false
		d.Displays, d.DisplaysRead, d.DisplaysErr = msg.ds, true, errText(msg.err)
		return m, nil, true
	case micsReadMsg:
		x.load.mics = false
		d.Mics, d.MicsRead, d.MicsErr = msg.ms, true, errText(msg.err)
		return m, nil, true
	case camerasReadMsg:
		x.load.cams = false
		d.Cameras, d.CamerasRead, d.CamerasErr = msg.cs, true, errText(msg.err)
		return m, nil, true
	case testerErrMsg:
		return m, m.setStatus(components.Status{Text: msg.text, Kind: components.StatusError}), true
	}
	if svc == nil {
		return m, nil, false
	}
	switch msg := msg.(type) {
	case screens.SaveTesterPrefsMsg:
		d.TesterPrefs = msg.Prefs
		p := msg.Prefs
		return m, func() tea.Msg {
			if err := svc.SavePrefs(p); err != nil {
				return testerErrMsg{"Couldn't remember the choice: " + err.Error()}
			}
			return nil
		}, true
	case screens.LoadDisplaysMsg:
		if x.load.displays {
			return m, nil, true
		}
		x.load.displays = true
		return m, loadDisplays(svc), true
	case screens.LoadMicsMsg:
		if x.load.mics {
			return m, nil, true
		}
		x.load.mics = true
		return m, loadMics(svc), true
	case screens.LoadCamerasMsg:
		if x.load.cams {
			return m, nil, true
		}
		x.load.cams = true
		return m, loadCameras(svc), true
	case screens.PlayNotesMsg:
		d.Sweep, d.NotesSide, d.NotesUntil = nil, msg.Side, m.now().Add(time.Second)
		side, vol := msg.Side, msg.Vol
		return m, func() tea.Msg {
			if err := svc.PlayNotes(side, vol); err != nil {
				return testerErrMsg{"Couldn't play the sound: " + err.Error()}
			}
			return nil
		}, true
	case screens.PlaySweepMsg:
		d.Sweep, d.SweepDone, d.NotesUntil = &screens.SoundRun{Started: m.now()}, "", time.Time{}
		vol := msg.Vol
		return m, func() tea.Msg {
			if err := svc.PlaySweep(vol); err != nil {
				return testerErrMsg{"Couldn't play the sweep: " + err.Error()}
			}
			return nil
		}, true
	case screens.StopSoundMsg:
		if d.Sweep != nil {
			d.SweepDone = "stopped"
		}
		d.Sweep, d.NotesUntil = nil, time.Time{}
		return m, stopSound(svc), true
	case screens.StartMicMsg:
		if x.mic != nil {
			m.stopMic()
		}
		d.MicErr, d.MicErrTitle, d.MicDenied = "", "", false
		d.Mic = &screens.MicView{ID: msg.ID}
		id := msg.ID
		var c tea.Cmd
		x.mic, c = startStream(func(ctx context.Context, send func(tea.Msg)) error {
			return svc.Listen(ctx, id, func(f core.MicFrame) { send(micFrameMsg{f}) })
		})
		return m, c, true
	case screens.StopMicMsg:
		m.stopMic()
		return m, nil, true
	case screens.RecordMicMsg:
		if d.Mic == nil || x.recording {
			return m, nil, true
		}
		x.recording, x.rec = true, nil
		d.Mic.Rec = &screens.MicRec{Started: m.now()}
		return m, nil, true
	case screens.OpenCameraMsg:
		return m, func() tea.Msg {
			if err := svc.OpenCamera(); err != nil {
				return testerErrMsg{"Couldn't open the camera app: " + err.Error()}
			}
			return nil
		}, true
	case screens.OpenPrivacyMsg:
		what := msg.What
		return m, func() tea.Msg {
			if err := svc.OpenPrivacy(what); err != nil {
				return testerErrMsg{"Couldn't open the privacy settings: " + err.Error()}
			}
			return nil
		}, true
	case screens.VibrateMsg:
		v := msg
		return m, func() tea.Msg {
			if err := svc.Vibrate(v.Slot, v.Strong, v.Weak, 700*time.Millisecond); err != nil {
				return testerErrMsg{"Couldn't vibrate the controller: " + err.Error()}
			}
			return nil
		}, true
	}
	return m, nil, false
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return sentence(err.Error())
}

// sentence starts a message with a capital and ends it with a full stop.
func sentence(s string) string {
	if s == "" {
		return s
	}
	r := []rune(s)
	if r[0] >= 'a' && r[0] <= 'z' {
		r[0] -= 'a' - 'A'
	}
	if last := r[len(r)-1]; last != '.' && last != '!' && last != '?' {
		r = append(r, '.')
	}
	return string(r)
}
