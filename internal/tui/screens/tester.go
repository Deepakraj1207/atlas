package screens

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/components"
	"github.com/deepakraj1207/atlas/internal/tui/theme"
)

// Device Tester: StellarHub's seven tabs (ui/js/modules/tester.js).
// Keyboard, Screen, Speakers, Microphone, Camera, Mouse and Controller.
// None of the tests changes anything on the PC.

const (
	TestKeyboard = iota
	TestScreen
	TestSpeakers
	TestMic
	TestCamera
	TestMouse
	TestController
)

var testTabs = []string{"Keyboard", "Screen", "Speakers", "Microphone", "Camera", "Mouse", "Controller"}

// TesterTabNames are the tabs' names, in order.
func TesterTabNames() []string { return append([]string(nil), testTabs...) }

// Tester is one of the Device Tester's tabs.
type Tester struct {
	tab   int
	prefs bool // the remembered choices were read

	kb  kbTest
	scr screenTest
	sp  speakerTest
	ms  mouseCheck
	pd  padTest
	mic struct{ sel int }
	off int
}

// NewTester creates one of the tabs (TestKeyboard … TestController).
func NewTester(tab int) *Tester {
	t := &Tester{tab: tab}
	t.kb.reset()
	t.sp.vol = 50
	t.pd.reset()
	t.pd.dz, t.pd.strong, t.pd.weak = 10, 60, 50
	return t
}

// Tab is which tab this is.
func (s *Tester) Tab() int { return s.tab }

// SelfScrolling: each tab fits itself to the height.
func (s *Tester) SelfScrolling() bool { return true }

// CapturesInput is true while a test takes every key.
func (s *Tester) CapturesInput() bool {
	switch s.tab {
	case TestKeyboard:
		return s.kb.capturing || s.kb.marking || s.kb.swallow
	case TestScreen:
		return s.scr.open
	case TestMouse:
		return s.ms.running
	}
	return false
}

// Capturing is true while the keyboard test runs, so the root watches the
// keys a terminal can't see.
func (s *Tester) Capturing() bool { return s.tab == TestKeyboard && s.kb.capturing }

// Ticking is true while something on screen moves with the clock.
func (s *Tester) Ticking(d DataView, now time.Time) bool {
	switch s.tab {
	case TestSpeakers:
		return d.Sweep != nil || now.Before(d.NotesUntil)
	case TestMic:
		return d.Mic != nil && d.Mic.Rec != nil
	case TestMouse:
		return s.ms.cpsRunning
	case TestKeyboard:
		return s.kb.capturing || s.kb.swallow
	}
	return false
}

func (s *Tester) loadPrefs(d DataView) {
	if s.prefs || !d.TesterPrefsRead {
		return
	}
	s.prefs = true
	p := d.TesterPrefs
	if p.KbFormat != "" {
		s.kb.format = p.KbFormat
	}
	s.kb.pick = p.KbPick
	s.kb.missAll = p.KbMiss
	s.ms.best = p.CPSBest
	if p.PadDz != nil {
		s.pd.dz = *p.PadDz
	}
}

func (s *Tester) savePrefs(d DataView) tea.Cmd {
	p := d.TesterPrefs
	switch s.tab {
	case TestKeyboard:
		p.KbFormat, p.KbPick, p.KbMiss = s.kb.format, s.kb.pick, s.kb.missAll
	case TestMouse:
		p.CPSBest = s.ms.best
	case TestController:
		dz := s.pd.dz
		p.PadDz = &dz
	}
	return send(SaveTesterPrefsMsg{Prefs: p})
}

// Update handles keys, the mouse and what the root reads for the tests.
func (s *Tester) Update(msg tea.Msg, ctx Context) (Screen, tea.Cmd) {
	d := ctx.Data
	s.loadPrefs(d)
	switch msg := msg.(type) {
	case KeyWatchMsg:
		if s.tab == TestKeyboard {
			s.kb.watched(msg.Code, msg.Down, ctx.Now)
		}
		return s, nil
	case PadsMsg:
		if s.tab == TestController {
			s.pd.update(msg.Pads, ctx.Now)
		}
		return s, nil
	case TesterTickMsg:
		if s.tab == TestMouse {
			return s, s.ms.tick(ctx.Now, s, d)
		}
		if s.tab == TestKeyboard {
			s.kb.tick(ctx.Now)
		}
		return s, nil
	case tea.MouseMsg:
		if s.tab == TestMouse && s.ms.running {
			return s, s.ms.mouse(msg, ctx.Now, s, d)
		}
		return s, nil
	case tea.KeyMsg:
		if !d.TesterAvailable {
			return s, nil
		}
		k := msg.String()
		switch s.tab {
		case TestKeyboard:
			return s, s.kbKey(k, ctx)
		case TestScreen:
			return s, s.screenKey(k, ctx)
		case TestSpeakers:
			return s, s.speakersKey(k, ctx)
		case TestMic:
			return s, s.micKey(k, ctx)
		case TestCamera:
			return s, s.cameraKey(k)
		case TestMouse:
			return s, s.mouseKey(k, ctx)
		}
		return s, s.padKey(k, ctx)
	}
	return s, nil
}

// Hints lists the open tab's keys.
func (s *Tester) Hints(ctx Context) []components.KeyHint {
	d := ctx.Data
	if !d.TesterAvailable {
		return nil
	}
	h := func(k, desc string) components.KeyHint { return components.KeyHint{Key: k, Desc: desc} }
	switch s.tab {
	case TestKeyboard:
		switch {
		case s.kb.capturing:
			return []components.KeyHint{h("any key", "test it"), h("hold esc", "end the test")}
		case s.kb.marking:
			return []components.KeyHint{h("arrows", "choose a key"), h("space", "missing or not"), h("d", "restore defaults"), h("esc", "done")}
		}
		out := []components.KeyHint{h("enter", "start"), h("f", "format"), h("g", "language")}
		if s.kb.detected(d) != "" && s.kb.lang(d) != s.kb.detected(d) {
			out = append(out, h("w", "use the system's layout"))
		}
		return append(out, h("k", "missing keys"), h("c", "reset"))
	case TestScreen:
		if s.scr.open {
			return []components.KeyHint{h("space", "next"), h("←", "back"), h("esc", "exit")}
		}
		return []components.KeyHint{h("enter", "start full screen"), h("↑/↓", "choose"), h("s", "read the screens again")}
	case TestSpeakers:
		sw := "start the sweep"
		if d.Sweep != nil {
			sw = "stop"
		}
		return []components.KeyHint{h("[ ]", "left / right"), h("enter", "both"), h("s", sw), h("↑/↓", "volume")}
	case TestMic:
		if d.Mic != nil {
			out := []components.KeyHint{h("r", "record 5 s"), h("↑/↓", "microphone"), h("esc", "turn off")}
			return out
		}
		out := []components.KeyHint{h("enter", "allow the microphone"), h("↑/↓", "microphone"), h("s", "refresh")}
		if d.MicDenied {
			out = append(out, h("o", "open the privacy settings"))
		}
		return out
	case TestCamera:
		return []components.KeyHint{h("enter", "open the camera app"), h("o", "privacy settings"), h("s", "refresh")}
	case TestMouse:
		if s.ms.running {
			return []components.KeyHint{h("click, scroll", "test"), h("esc", "end the test")}
		}
		return []components.KeyHint{h("enter", "start"), h("c", "reset")}
	}
	out := []components.KeyHint{h("[ ]", "dead zone"), h("c", "reset")}
	if p := s.pd.pad(d.Pads); p != nil && p.Rumble {
		out = append(out, h("v", "vibrate"), h("< >", "motors"))
	}
	if len(d.Pads) > 1 {
		out = append(out, h("n", "next controller"))
	}
	return out
}

func (s *Tester) subtitle(d DataView) string {
	switch s.tab {
	case TestKeyboard:
		return "Press every key and see which ones work"
	case TestScreen:
		return "Dead pixels, uniformity and the refresh rate"
	case TestSpeakers:
		return "Left, right and a frequency sweep"
	case TestMic:
		return "The level and the waveform, live. Nothing is recorded or sent anywhere"
	case TestCamera:
		return "Your cameras and the camera app"
	case TestMouse:
		return "Every button, the wheel and clicks per second"
	}
	return "Every button, both sticks, the triggers and vibration"
}

// View draws the open tab.
func (s *Tester) View(ctx Context) string {
	d := ctx.Data
	s.loadPrefs(d)
	t := ctx.Theme
	w := ctx.Width()
	head := pageHead(ctx, testTabs[s.tab], s.subtitle(d), w) + "\n\n"
	avail := max(ctx.Height()-strings.Count(head, "\n"), 3)
	if !d.TesterAvailable {
		return head + components.ErrorState{Title: "The Device Tester is unavailable", Summary: "Devices can't be read on this system."}.Render(t, w)
	}
	var lines []string
	switch s.tab {
	case TestKeyboard:
		lines = s.kbView(ctx, w, avail)
	case TestScreen:
		lines = s.screenView(ctx, w)
	case TestSpeakers:
		lines = s.speakersView(ctx, w)
	case TestMic:
		lines = s.micView(ctx, w)
	case TestCamera:
		lines = s.cameraView(ctx, w)
	case TestMouse:
		lines = s.mouseView(ctx, w)
	default:
		lines = s.padView(ctx, w)
	}
	return head + scrollLines(t, lines, avail, &s.off)
}

// FullScreen fills the terminal with a test pattern while the screen test
// is open.
func (s *Tester) FullScreen(width, height int) (string, bool) {
	if s.tab != TestScreen || !s.scr.open {
		return "", false
	}
	return s.scr.render(width, height), true
}

// ---- shared ----------------------------------------------------------------------

// panel is a titled box.
func panel(t theme.Theme, title string, lines []string, w int) []string {
	return box(t, title, lines, w)
}

func chipText(t theme.Theme, kind, s string) string { return chip(t, kind, s) }

// sideBySide puts two columns next to each other when there is room.
func sideBySide(t theme.Theme, left, right []string, w, lw int) []string {
	var out []string
	rw := w - lw - 2
	for i := 0; i < max(len(left), len(right)); i++ {
		l, r := "", ""
		if i < len(left) {
			l = left[i]
		}
		if i < len(right) {
			r = right[i]
		}
		out = append(out, components.PadRight(components.Truncate(l, lw), lw)+"  "+components.Truncate(r, rw))
	}
	return out
}

func percent(v float64) string { return fmt.Sprintf("%d%%", int(math.Round(v*100))) }

// ---- Keyboard ---------------------------------------------------------------------

type kbTest struct {
	format  string
	pick    *core.KbPick
	missAll map[string][]string

	capturing, marking bool
	cursor             int // the key chosen while marking

	tested  map[string]bool
	down    map[string]time.Time // keys the system reports held (Windows: the modifiers)
	last    map[string]time.Time // each key's last event from the terminal
	hold    map[string]time.Time // when the key's current run of repeats began
	chatN   map[string]int
	chatter map[string]bool
	stuck   map[string]bool
	maxRoll int
	presses int
	lastKey string
	ended   bool
	// swallow eats Esc's last repeats after holding it ended the test,
	// until it is let go.
	swallow bool
}

func (k *kbTest) reset() {
	k.tested, k.down, k.last, k.hold = map[string]bool{}, map[string]time.Time{}, map[string]time.Time{}, map[string]time.Time{}
	k.chatN, k.chatter, k.stuck = map[string]int{}, map[string]bool{}, map[string]bool{}
	k.maxRoll, k.presses, k.lastKey, k.ended = 0, 0, "", false
}

func (k *kbTest) fmt() string {
	if k.format == "" {
		return "laptop"
	}
	return k.format
}

func (k *kbTest) detected(d DataView) string {
	if _, ok := kbLangByID(d.KbDetected); ok {
		return d.KbDetected
	}
	return ""
}

// lang is the layout drawn: one picked by hand while the system still uses
// the layout it replaced, else the system's.
func (k *kbTest) lang(d DataView) string {
	det := k.detected(d)
	if k.pick != nil && k.pick.Over == det {
		if _, ok := kbLangByID(k.pick.Lang); ok {
			return k.pick.Lang
		}
	}
	if det != "" {
		return det
	}
	return "en-US"
}

func (k *kbTest) missing() map[string]bool {
	m := map[string]bool{}
	if list, ok := k.missAll[k.fmt()]; ok {
		for _, c := range list {
			m[c] = true
		}
	}
	return m
}

func (k *kbTest) setMissing(m map[string]bool) {
	if k.missAll == nil {
		k.missAll = map[string][]string{}
	}
	var list []string
	for c, on := range m {
		if on {
			list = append(list, c)
		}
	}
	sort.Strings(list)
	k.missAll[k.fmt()] = list
}

// unseen are the keys this terminal can't report: the numeric keypad (it
// types the same as the top row), and the modifiers and lock keys unless
// the system lets ATLAS read them.
func unseen(d DataView) map[string]bool {
	u := map[string]bool{"Fn": true}
	for _, c := range []string{"NumLock", "NumpadDivide", "NumpadMultiply", "NumpadSubtract", "NumpadAdd", "NumpadEnter", "NumpadDecimal",
		"Numpad0", "Numpad1", "Numpad2", "Numpad3", "Numpad4", "Numpad5", "Numpad6", "Numpad7", "Numpad8", "Numpad9",
		"ShiftLeft", "ShiftRight", "ControlLeft", "ControlRight", "AltLeft", "AltRight", "MetaLeft", "MetaRight", "ContextMenu",
		"CapsLock", "ScrollLock", "PrintScreen", "Pause"} {
		u[c] = true
	}
	for _, c := range d.KbWatchable {
		delete(u, c)
	}
	return u
}

func (k *kbTest) counts(b kbBoard, d DataView) (done, total, miss, hidden int) {
	m, u := k.missing(), unseen(d)
	for _, c := range b.codes() {
		switch {
		case m[c]:
			miss++
		case u[c]:
			hidden++
		default:
			total++
			if k.tested[c] {
				done++
			}
		}
	}
	return
}

// press records a key the terminal reported. A terminal sends repeats
// while a key is held, about 30 a second after half a second; there are
// no key-ups.
func (k *kbTest) press(codes []string, label string, now time.Time) {
	for _, c := range codes {
		prev, seen := k.last[c]
		gap := now.Sub(prev)
		if !seen || gap > 600*time.Millisecond {
			k.hold[c] = now
			k.presses++
			delete(k.stuck, c)
		}
		// Chatter: a second press within 30 ms of a press that came alone
		// (faster than any key repeat), more than once.
		if seen && gap < 30*time.Millisecond && now.Sub(k.hold[c]) < 40*time.Millisecond && !k.chatter[c] {
			k.chatN[c]++
			if k.chatN[c] >= 2 {
				k.chatter[c] = true
			}
		}
		k.last[c] = now
		k.tested[c] = true
		if c != "Escape" && now.Sub(k.hold[c]) > 5*time.Second {
			k.stuck[c] = true
		}
		k.maxRoll = max(k.maxRoll, len(k.down)+1)
	}
	k.lastKey = label
}

func (k *kbTest) watched(code string, down bool, now time.Time) {
	if !k.capturing {
		return
	}
	if down {
		k.down[code] = now
		k.tested[code] = true
		k.presses++
		k.maxRoll = max(k.maxRoll, len(k.down))
		k.lastKey = code
		return
	}
	delete(k.down, code)
	delete(k.stuck, code)
}

func (k *kbTest) tick(now time.Time) {
	if k.swallow && now.Sub(k.last["Escape"]) >= 600*time.Millisecond {
		k.swallow = false
	}
	for c, t := range k.down {
		if now.Sub(t) > 5*time.Second && c != "CapsLock" && c != "NumLock" && c != "ScrollLock" {
			k.stuck[c] = true
		}
	}
	for c := range k.stuck {
		if l, ok := k.last[c]; ok && now.Sub(l) > 600*time.Millisecond {
			if _, held := k.down[c]; !held {
				delete(k.stuck, c)
			}
		}
	}
}

func (s *Tester) kbKey(key string, ctx Context) tea.Cmd {
	d := ctx.Data
	k := &s.kb
	b := kbLayout(k.fmt(), k.lang(d))
	if key == "alt+esc" {
		key = "esc" // two repeats read together
	}
	if k.capturing {
		l, _ := kbLangByID(b.lang)
		codes := l.codesFor(key)
		label := key
		if key == " " {
			label = "Space"
		}
		if len(codes) > 0 {
			label += "  (" + strings.Join(codes, ", ") + ")"
		}
		k.press(codes, label, ctx.Now)
		// Hold Esc for a second to end the test: its repeats keep coming,
		// and press keeps when this run of them began.
		if key == "esc" && ctx.Now.Sub(k.hold["Escape"]) >= time.Second {
			k.capturing, k.swallow = false, true
			k.down = map[string]time.Time{}
			done, total, _, _ := k.counts(b, d)
			k.ended = done >= total
		}
		return nil
	}
	if k.swallow {
		if key == "esc" && ctx.Now.Sub(k.last["Escape"]) < 600*time.Millisecond {
			k.last["Escape"] = ctx.Now
			return nil
		}
		k.swallow = false
	}
	if k.marking {
		return s.markKey(key, b, d)
	}
	switch key {
	case "enter", " ":
		k.capturing = true
	case "f":
		for i, f := range kbFormats {
			if f.id == k.fmt() {
				k.format = kbFormats[(i+1)%len(kbFormats)].id
				break
			}
		}
		return s.savePrefs(d)
	case "g":
		cur := k.lang(d)
		for i, l := range kbLangs {
			if l.id == cur {
				next := kbLangs[(i+1)%len(kbLangs)].id
				if next == k.detected(d) {
					k.pick = nil
				} else {
					k.pick = &core.KbPick{Lang: next, Over: k.detected(d)}
				}
				break
			}
		}
		return s.savePrefs(d)
	case "w":
		k.pick = nil
		return s.savePrefs(d)
	case "k":
		k.marking, k.cursor = true, 0
	case "c":
		k.reset()
		return send(StatusMsg{Status: components.Status{Text: "Keyboard test reset."}})
	}
	return nil
}

func (s *Tester) markKey(key string, b kbBoard, d DataView) tea.Cmd {
	k := &s.kb
	keys := markable(b)
	if len(keys) == 0 {
		k.marking = false
		return nil
	}
	k.cursor = min(k.cursor, len(keys)-1)
	cur := keys[k.cursor]
	switch key {
	case "esc", "k", "enter":
		k.marking = false
		return s.savePrefs(d)
	case "left", "h":
		k.cursor = max(k.cursor-1, 0)
	case "right", "l":
		k.cursor = min(k.cursor+1, len(keys)-1)
	case "up", "down", "j":
		dir := 1.0
		if key == "up" {
			dir = -1
		}
		best, bestD := k.cursor, math.MaxFloat64
		cx := cur.x + cur.w/2
		for i, o := range keys {
			dy := (o.y - cur.y) * dir
			if dy < .3 {
				continue
			}
			dist := dy*10 + math.Abs(o.x+o.w/2-cx)
			if dist < bestD {
				best, bestD = i, dist
			}
		}
		k.cursor = best
	case " ", "x":
		m := k.missing()
		m[cur.code] = !m[cur.code]
		k.setMissing(m)
	case "d":
		k.setMissing(map[string]bool{})
	}
	return nil
}

// markable are the keys that can be marked as missing, left to right, top
// to bottom.
func markable(b kbBoard) []kbKey {
	var out []kbKey
	seen := map[string]bool{}
	for _, k := range b.keys {
		if k.code != "Fn" && !seen[k.code] {
			seen[k.code] = true
			out = append(out, k)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if math.Abs(out[i].y-out[j].y) > .3 {
			return out[i].y < out[j].y
		}
		return out[i].x < out[j].x
	})
	return out
}

// drawBoard draws the keyboard in text: one line per row of keys.
func (s *Tester) drawBoard(t theme.Theme, b kbBoard, d DataView, w int) []string {
	k := &s.kb
	u := int(float64(w-1) / b.w)
	if u < 2 {
		return []string{t.Muted.Render("Make the window wider to see the keyboard.")}
	}
	u = min(u, 6)
	col := func(x float64) int { return int(math.Round(x * float64(u))) }
	// Rows: every distinct height, so the laptop's half-height arrows get
	// their own line.
	var ys []float64
	for _, key := range b.keys {
		found := false
		for _, y := range ys {
			if math.Abs(y-key.y) < .05 {
				found = true
			}
		}
		if !found {
			ys = append(ys, key.y)
		}
	}
	sort.Float64s(ys)
	row := func(y float64) int {
		for i, v := range ys {
			if math.Abs(v-y) < .05 {
				return i
			}
		}
		return 0
	}
	type cell struct {
		start, width int
		text         string
	}
	lines := make([][]cell, len(ys))
	m, un := k.missing(), unseen(d)
	var cursor string
	if k.marking {
		if keys := markable(b); len(keys) > 0 {
			cursor = keys[min(k.cursor, len(keys)-1)].code
		}
	}
	base := t.Selected.Bold(false)
	for _, key := range b.keys {
		x0, x1 := col(key.x), col(key.x+key.w)-1
		width := max(x1-x0, 1)
		lbl := key.label
		if key.code == "Space" {
			lbl = ""
		}
		text := components.PadRight(centre(components.Truncate(lbl, width), width), width)
		var st lipgloss.Style
		_, held := k.down[key.code]
		switch {
		case key.code == cursor:
			st = t.ButtonOn.Padding(0)
		case held:
			st = t.ButtonOn.Padding(0)
		case k.stuck[key.code]:
			st = t.Warning.Bold(true).Inherit(base)
		case m[key.code]:
			st = t.Subtle.Strikethrough(true)
		case un[key.code]:
			st = t.Subtle
		case k.tested[key.code]:
			st = t.Success.Bold(true).Inherit(base)
		default:
			st = t.Muted.Inherit(base)
		}
		r := row(key.y)
		lines[r] = append(lines[r], cell{x0, width, st.Render(text)})
		if key.h >= 2 && r+1 < len(lines) {
			lines[r+1] = append(lines[r+1], cell{x0, width, st.Render(strings.Repeat(" ", width))})
		}
	}
	var out []string
	for _, cs := range lines {
		sort.Slice(cs, func(i, j int) bool { return cs[i].start < cs[j].start })
		var sb strings.Builder
		at := 0
		for _, c := range cs {
			if c.start < at {
				continue // the ISO Enter's lower half
			}
			sb.WriteString(strings.Repeat(" ", c.start-at))
			sb.WriteString(c.text)
			at = c.start + c.width
		}
		out = append(out, sb.String())
	}
	return out
}

func centre(s string, w int) string {
	n := lipgloss.Width(s)
	if n >= w {
		return s
	}
	return strings.Repeat(" ", (w-n)/2) + s
}

func (s *Tester) kbView(ctx Context, w, avail int) []string {
	t := ctx.Theme
	d := ctx.Data
	k := &s.kb
	b := kbLayout(k.fmt(), k.lang(d))
	var out []string
	// The toolbar: the format, the layout and what the system uses.
	var segs []string
	for _, f := range kbFormats {
		if f.id == k.fmt() {
			segs = append(segs, t.ButtonOn.Padding(0, 1).Render(f.name))
		} else {
			segs = append(segs, t.Muted.Render(f.name))
		}
	}
	bar := strings.Join(segs, "  ") + t.Subtle.Render("   f")
	if lipgloss.Width(bar) > w {
		name := ""
		for _, f := range kbFormats {
			if f.id == k.fmt() {
				name = f.name
			}
		}
		bar = t.ButtonOn.Padding(0, 1).Render(name) + t.Subtle.Render("  f changes the format")
	}
	out = append(out, bar)
	l, _ := kbLangByID(b.lang)
	langLine := t.Muted.Render("Layout: ") + t.Body.Render(l.name) + t.Subtle.Render("  g changes it")
	if det := k.detected(d); det != "" {
		dl, _ := kbLangByID(det)
		if det == b.lang {
			langLine += "  " + chip(t, "ok", "✓ The system uses "+dl.name)
		} else {
			langLine += "  " + chip(t, "warn", "The system uses "+dl.name+", not this one") + t.Subtle.Render(" w uses it")
		}
	}
	out = append(out, components.Truncate(langLine, w), "")
	board := s.drawBoard(t, b, d, w)
	done, total, miss, hidden := k.counts(b, d)
	// The cover over the keyboard before the test starts.
	switch {
	case k.marking:
		out = append(out, wrapStyled(t.Accent, "Choose the keys your keyboard doesn't have: they won't count toward the progress. Space marks or unmarks the chosen key.", w)...)
	case !k.capturing:
		title := "Press Enter to start, then press every key"
		switch {
		case k.ended:
			title = "Every key works"
		case k.presses > 0:
			title = "Test paused. Enter keeps testing"
		}
		out = append(out, t.Heading.Render(title))
		out = append(out, wrapStyled(t.Subtle, "While the test runs, ATLAS ignores its own shortcuts. Hold Esc for a second to end it. The system keeps Win + any key, Alt + Tab and Fn for itself.", w)...)
	default:
		out = append(out, t.Accent.Render("Testing: press every key. Hold Esc for a second to end."))
	}
	out = append(out, "")
	out = append(out, board...)
	out = append(out, "")
	// Progress and stats.
	frac := 0.0
	if total > 0 {
		frac = math.Min(1, float64(done)/float64(total))
	}
	prog := t.Strong.Render(fmt.Sprint(done)) + t.Muted.Render(fmt.Sprintf(" of %d keys  ", total)) + meterBar(t, frac*100, min(30, max(w-50, 10)), theme.ToneOK)
	out = append(out, prog)
	var notes []string
	if miss > 0 {
		notes = append(notes, components.Plural(miss, "key")+" marked as missing")
	}
	if hidden > 0 {
		notes = append(notes, fmt.Sprintf("%d this terminal can't see (shown dimmed)", hidden))
	}
	if len(notes) > 0 {
		out = append(out, t.Subtle.Render(components.Truncate(strings.Join(notes, " · "), w)))
	}
	last := k.lastKey
	if last == "" {
		last = "–"
	}
	out = append(out, components.Truncate(t.Muted.Render("Keys at once (max) ")+t.Strong.Render(fmt.Sprint(k.maxRoll))+
		t.Muted.Render("   Keystrokes ")+t.Strong.Render(grouped(int64(k.presses)))+t.Muted.Render("   Last key ")+t.Strong.Render(last), w))
	// Warnings.
	var warn []string
	for _, c := range sortedKeys(k.stuck) {
		warn = append(warn, chip(t, "warn", "! "+keyName(b, c)+" has been held for over 5 s"))
	}
	if len(k.chatter) > 0 {
		var names []string
		for _, c := range sortedKeys(k.chatter) {
			names = append(names, keyName(b, c))
		}
		warn = append(warn, chip(t, "bad", "! Possible chatter: "+strings.Join(names, ", ")))
	}
	if len(warn) == 0 {
		out = append(out, t.Subtle.Render("Warnings: nothing odd so far."))
	} else {
		out = append(out, components.Truncate(t.Muted.Render("Warnings: ")+strings.Join(warn, " "), w))
	}
	_ = avail
	return out
}

func wrapStyled(st lipgloss.Style, text string, w int) []string {
	var out []string
	for _, l := range wrapLines(text, w) {
		out = append(out, st.Render(l))
	}
	return out
}

func sortedKeys(m map[string]bool) []string {
	var out []string
	for k, v := range m {
		if v {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

func keyName(b kbBoard, code string) string {
	for _, k := range b.keys {
		if k.code == code && k.label != "" && len([]rune(k.label)) <= 12 {
			return k.label
		}
	}
	return strings.TrimPrefix(strings.TrimPrefix(code, "Key"), "Digit")
}

// ---- Screen -------------------------------------------------------------------------

var screenPatterns = []struct{ name, why string }{
	{"Black", "Look for bright dots: stuck pixels that never turn off."},
	{"White", "Look for dark dots: dead pixels."},
	{"Red", "A broken red subpixel shows up as a black dot."},
	{"Green", "A broken green subpixel shows up as a black dot."},
	{"Blue", "A broken blue subpixel shows up as a black dot."},
	{"Mid gray", "Look for blotches or lighter areas: panel uniformity."},
	{"Gradient", "It should look smooth, with no visible steps."},
	{"Colors", "Smooth transitions between all colors."},
	{"Grid", "Lines should be straight and sharp all the way to the edges."},
}

type screenTest struct {
	open   bool
	i, sel int
	seen   map[int]bool
	hint   bool
}

func (st *screenTest) show(i int) {
	n := len(screenPatterns)
	st.i = (i + n) % n
	if st.seen == nil {
		st.seen = map[int]bool{}
	}
	st.seen[st.i] = true
	st.hint = true
}

func hexRGB(r, g, b float64) string {
	c := func(v float64) int { return int(math.Max(0, math.Min(255, math.Round(v)))) }
	return fmt.Sprintf("#%02X%02X%02X", c(r), c(g), c(b))
}

// hue is a colour on the rainbow (0 to 1: red, yellow, green, cyan, blue,
// magenta, red).
func hue(x float64) string {
	x = math.Mod(x, 1) * 6
	f := x - math.Floor(x)
	switch int(x) {
	case 0:
		return hexRGB(255, 255*f, 0)
	case 1:
		return hexRGB(255*(1-f), 255, 0)
	case 2:
		return hexRGB(0, 255, 255*f)
	case 3:
		return hexRGB(0, 255*(1-f), 255)
	case 4:
		return hexRGB(255*f, 0, 255)
	}
	return hexRGB(255, 0, 255*(1-f))
}

func (st *screenTest) render(w, h int) string {
	w, h = max(w, 1), max(h, 1)
	p := screenPatterns[st.i]
	solid := map[string]string{"Black": "#000000", "White": "#FFFFFF", "Red": "#FF0000", "Green": "#00FF00", "Blue": "#0000FF", "Mid gray": "#808080"}
	lines := make([]string, h)
	switch p.name {
	case "Gradient", "Colors":
		var sb strings.Builder
		for x := range w {
			f := float64(x) / float64(max(w-1, 1))
			c := hexRGB(255*f, 255*f, 255*f)
			if p.name == "Colors" {
				c = hue(f)
			}
			sb.WriteString(lipgloss.NewStyle().Background(lipgloss.Color(c)).Render(" "))
		}
		for i := range lines {
			lines[i] = sb.String()
		}
	case "Grid":
		white := lipgloss.NewStyle().Background(lipgloss.Color("#FFFFFF")).Render(" ")
		black := lipgloss.NewStyle().Background(lipgloss.Color("#000000")).Render(" ")
		for y := range h {
			var sb strings.Builder
			for x := range w {
				if y%5 == 0 || x%10 == 0 {
					sb.WriteString(white)
				} else {
					sb.WriteString(black)
				}
			}
			lines[y] = sb.String()
		}
	default:
		blank := lipgloss.NewStyle().Background(lipgloss.Color(solid[p.name])).Render(strings.Repeat(" ", w))
		for i := range lines {
			lines[i] = blank
		}
	}
	if st.hint {
		fg, bg := "#FFFFFF", "#000000"
		if p.name == "White" || p.name == "Green" || p.name == "Mid gray" {
			fg, bg = "#000000", "#FFFFFF"
		}
		hint := fmt.Sprintf(" %s · %s  (space next, ← back, h hides this, esc exits) ", p.name, p.why)
		lines[h/2] = lipgloss.NewStyle().Foreground(lipgloss.Color(fg)).Background(lipgloss.Color(bg)).Render(components.PadRight(centre(components.Truncate(hint, w), w), w))
	}
	return strings.Join(lines, "\n")
}

func (s *Tester) screenKey(k string, ctx Context) tea.Cmd {
	st := &s.scr
	if st.open {
		switch k {
		case "esc", "q":
			st.open = false
		case "left", "up", "backspace":
			st.show(st.i - 1)
		case "right", "down", " ", "enter":
			st.show(st.i + 1)
		case "h":
			st.hint = !st.hint
		}
		return nil
	}
	switch k {
	case "up", "k":
		st.sel = max(st.sel-1, 0)
	case "down", "j":
		st.sel = min(st.sel+1, len(screenPatterns)-1)
	case "enter", " ":
		st.open = true
		st.show(st.sel)
	case "s":
		return send(LoadDisplaysMsg{})
	}
	return nil
}

func (s *Tester) screenView(ctx Context, w int) []string {
	t := ctx.Theme
	d := ctx.Data
	st := &s.scr
	var tiles []string
	for i, p := range screenPatterns {
		mark := "  "
		name := t.Body.Render(p.name)
		if i == st.sel {
			mark, name = t.Accent.Render("› "), t.Accent.Bold(true).Render(p.name)
		}
		seen := ""
		if st.seen[i] {
			seen = " " + t.Success.Render("✓")
		}
		swatch := screenSwatch(p.name)
		tiles = append(tiles, mark+swatch+" "+name+seen)
	}
	tiles = append(tiles, "", t.Muted.Render(fmt.Sprintf("Seen %d of %d", len(st.seen), len(screenPatterns))))
	left := panel(t, "Dead pixels and uniformity", append(wrapStyled(t.Muted, "Opens full screen. Space or the arrow keys change the color. Esc exits.", max(w/2-4, 20)), append([]string{""}, tiles...)...), min(w, max(w/2, 44)))
	var hz []string
	switch {
	case d.DisplaysErr != "":
		hz = append(hz, t.Warning.Render(components.Truncate("Couldn't read the screens: "+d.DisplaysErr, w-4)))
	case !d.DisplaysRead:
		hz = append(hz, t.Muted.Render("Reading the screens…"))
	case len(d.Displays) == 0:
		hz = append(hz, t.Muted.Render("No screen information from the system."))
	}
	for _, ds := range d.Displays {
		which := ds.Name
		if len(d.Displays) > 1 {
			if ds.Primary {
				which += " (main)"
			}
		}
		rate := "–"
		if ds.Hz > 0 {
			rate = fmt.Sprintf("%d Hz", ds.Hz)
		}
		size := ""
		if ds.Width > 0 {
			size = fmt.Sprintf("%d×%d", ds.Width, ds.Height)
		}
		hz = append(hz, t.Strong.Render(rate)+"  "+t.Muted.Render(components.Truncate(strings.TrimSpace(size+"  "+which), w-16)))
	}
	if len(d.Displays) > 0 {
		hz = append(hz, "", t.Subtle.Render("What the system has each screen set to. If a game feels slower, a power plan or a cable may be limiting it."))
	}
	if w >= 100 {
		lw := min(w, max(w/2, 44))
		right := panel(t, "Refresh rate", wrapAll(hz, w-lw-6), w-lw-2)
		return sideBySide(t, left, right, w, lw)
	}
	return append(append(left, ""), panel(t, "Refresh rate", wrapAll(hz, w-4), w)...)
}

func wrapAll(lines []string, w int) []string {
	var out []string
	for _, l := range lines {
		if lipgloss.Width(l) <= w {
			out = append(out, l)
			continue
		}
		out = append(out, wrapLines(l, w)...)
	}
	return out
}

func screenSwatch(name string) string {
	c := map[string]string{"Black": "#000000", "White": "#FFFFFF", "Red": "#FF0000", "Green": "#00FF00", "Blue": "#0000FF", "Mid gray": "#808080"}[name]
	cell := func(c string) string { return lipgloss.NewStyle().Background(lipgloss.Color(c)).Render(" ") }
	switch name {
	case "Gradient":
		return cell("#000000") + cell("#555555") + cell("#AAAAAA") + cell("#FFFFFF")
	case "Colors":
		return cell(hue(0)) + cell(hue(.33)) + cell(hue(.5)) + cell(hue(.7))
	case "Grid":
		return cell("#FFFFFF") + cell("#000000") + cell("#FFFFFF") + cell("#000000")
	}
	return strings.Repeat(cell(c), 4)
}

// ---- Speakers ------------------------------------------------------------------------

type speakerTest struct {
	vol int
}

func (s *Tester) speakersKey(k string, ctx Context) tea.Cmd {
	d := ctx.Data
	sp := &s.sp
	v := float64(sp.vol) / 100
	switch k {
	case "[":
		return send(PlayNotesMsg{Side: "L", Vol: v})
	case "]":
		return send(PlayNotesMsg{Side: "R", Vol: v})
	case "enter", " ", "b":
		return send(PlayNotesMsg{Side: "C", Vol: v})
	case "s":
		if d.Sweep != nil {
			return send(StopSoundMsg{})
		}
		return send(PlaySweepMsg{Vol: v})
	case "+", "up", "k":
		sp.vol = min(sp.vol+10, 100)
	case "_", "down", "j":
		sp.vol = max(sp.vol-10, 0)
	}
	return nil
}

func (s *Tester) speakersView(ctx Context, w int) []string {
	t := ctx.Theme
	d := ctx.Data
	playing := map[string]bool{}
	if ctx.Now.Before(d.NotesUntil) {
		switch d.NotesSide {
		case "L":
			playing["L"] = true
		case "R":
			playing["R"] = true
		default:
			playing["L"], playing["R"] = true, true
		}
	}
	if d.Sweep != nil {
		playing["L"], playing["R"] = true, true
	}
	cone := func(side, name string) string {
		if playing[side] {
			return t.Accent.Bold(true).Render("((●)) " + name)
		}
		return t.Muted.Render(" (●)  " + name)
	}
	var stage []string
	stage = append(stage, components.PadRight(cone("L", "Left"), w/2-2)+cone("R", "Right"), "")
	stage = append(stage, t.Button.Render("[  Left")+" "+t.ButtonOn.Render("Enter  Both")+" "+t.Button.Render("Right  ]"))
	stage = append(stage, wrapStyled(t.Subtle, "Each one plays three notes. If they play on the wrong side, the cables or the settings are swapped.", w-4)...)
	stage = append(stage, "", t.Muted.Render("Test volume ")+meterBar(t, float64(s.sp.vol), 20, theme.ToneOK)+" "+t.Strong.Render(fmt.Sprintf("%d%%", s.sp.vol))+t.Subtle.Render("  ↑ and ↓ change it"))
	out := panel(t, "Speakers", stage, w)
	// The sweep.
	var sw []string
	sw = append(sw, wrapStyled(t.Muted, "From 20 Hz to 20 kHz in 12 seconds. Notice where you start and stop hearing it, and whether anything rattles or buzzes.", w-4)...)
	k, hz, label := 0.0, 20.0, "ready to start"
	if r := d.Sweep; r != nil {
		el := ctx.Now.Sub(r.Started).Seconds()
		k = math.Min(1, el/12)
		hz = 20 * math.Pow(1000, k)
		label = "playing now"
	} else if d.SweepDone != "" {
		label = d.SweepDone
	}
	barW := max(w-4, 10)
	pos := int(k * float64(barW-1))
	track := t.Accent.Render(strings.Repeat("━", pos)) + t.Strong.Render("●") + t.Subtle.Render(strings.Repeat("─", max(barW-pos-1, 0)))
	sw = append(sw, "", track)
	ticks := []string{"20 Hz", "100 Hz", "1 kHz", "5 kHz", "20 kHz"}
	tickLine := make([]rune, barW)
	for i := range tickLine {
		tickLine[i] = ' '
	}
	tl := ""
	for i, tk := range ticks {
		at := int(float64(i) / float64(len(ticks)-1) * float64(barW-lipgloss.Width(tk)))
		for lipgloss.Width(tl) < at {
			tl += " "
		}
		if lipgloss.Width(tl) > at && i > 0 {
			tl += " "
		}
		tl += tk
	}
	sw = append(sw, t.Subtle.Render(components.Truncate(tl, barW)))
	hzText := fmt.Sprintf("%d Hz", int(math.Round(hz)))
	if hz >= 1000 {
		hzText = fmt.Sprintf("%.1f kHz", hz/1000)
	}
	btn := "s starts the sweep"
	if d.Sweep != nil {
		btn = "s stops it"
	}
	sw = append(sw, "", t.Heading.Render(hzText)+"  "+t.Muted.Render(label)+"   "+t.Accent.Render(btn))
	sw = append(sw, chip(t, "warn", "! Turn the volume down first: high tones can be unpleasant"))
	return append(append(out, ""), panel(t, "Frequency sweep", sw, w)...)
}

// ---- Microphone -------------------------------------------------------------------

func (s *Tester) micKey(k string, ctx Context) tea.Cmd {
	d := ctx.Data
	n := len(d.Mics)
	switch k {
	case "up", "k":
		if n > 0 {
			s.mic.sel = max(s.mic.sel-1, 0)
			if d.Mic != nil {
				return send(StartMicMsg{ID: d.Mics[s.mic.sel].ID})
			}
		}
	case "down", "j":
		if n > 0 {
			s.mic.sel = min(s.mic.sel+1, n-1)
			if d.Mic != nil {
				return send(StartMicMsg{ID: d.Mics[s.mic.sel].ID})
			}
		}
	case "enter", " ":
		if d.Mic == nil {
			id := ""
			if s.mic.sel < n {
				id = d.Mics[s.mic.sel].ID
			}
			return send(StartMicMsg{ID: id})
		}
	case "esc", "x":
		if d.Mic != nil {
			return send(StopMicMsg{})
		}
	case "r":
		if d.Mic != nil && d.Mic.Rec == nil {
			return send(RecordMicMsg{})
		}
	case "s":
		return send(LoadMicsMsg{})
	case "o":
		return send(OpenPrivacyMsg{What: "microphone"})
	}
	return nil
}

// HandlesBack: Esc turns the microphone off before it leaves the module.
func (s *Tester) HandlesBack(ctx Context) bool {
	return s.tab == TestMic && ctx.Data.Mic != nil
}

func (s *Tester) micView(ctx Context, w int) []string {
	t := ctx.Theme
	d := ctx.Data
	var main []string
	m := d.Mic
	switch {
	case m == nil && d.MicErr != "":
		main = append(main, t.Warning.Render("! "+d.MicErrTitle))
		main = append(main, wrapStyled(t.Muted, d.MicErr, w-4)...)
		main = append(main, "", t.Accent.Render("Enter tries again"))
		if d.MicDenied {
			main = append(main, t.Accent.Render("o opens the privacy settings"))
		}
	case m == nil:
		main = append(main, t.Heading.Render("Test your microphone"))
		main = append(main, wrapStyled(t.Muted, "You'll see the level and the waveform live. Nothing is recorded or sent anywhere.", w-4)...)
		main = append(main, "", t.Accent.Render("Enter allows the microphone"))
	default:
		main = append(main, waveform(t, m.Wave, w-4, 7)...)
		barW := max(w-20, 10)
		lvl := int(m.Level * float64(barW))
		pk := min(int(m.Peak*float64(barW)), barW-1)
		var sb strings.Builder
		for i := range barW {
			switch {
			case i == pk:
				sb.WriteString(t.Strong.Render("│"))
			case i < lvl:
				st := t.Success
				if float64(i)/float64(barW) > .85 {
					st = t.Danger
				} else if float64(i)/float64(barW) > .65 {
					st = t.Warning
				}
				sb.WriteString(st.Render("█"))
			default:
				sb.WriteString(t.Subtle.Render("░"))
			}
		}
		db := "−∞"
		if m.DB > -59 {
			db = fmt.Sprint(int(math.Round(m.DB)))
		}
		main = append(main, "", sb.String()+"  "+t.Strong.Render(db)+t.Muted.Render(" dB"))
	}
	out := panel(t, "Microphone", main, w)
	// The device list.
	var dev []string
	switch {
	case d.MicsErr != "":
		dev = append(dev, t.Muted.Render(components.Truncate(d.MicsErr, w-4)))
	case !d.MicsRead:
		dev = append(dev, t.Muted.Render("Reading…"))
	}
	for i, in := range d.Mics {
		mark := "  "
		name := in.Name
		if i == s.mic.sel {
			mark = t.Accent.Render("› ")
			name = t.Accent.Bold(true).Render(name)
		}
		if m != nil && m.ID == in.ID {
			name += " " + chip(t, "ok", "listening")
		}
		dev = append(dev, components.Truncate(mark+name, w-4))
	}
	if m != nil && m.Rate > 0 {
		dev = append(dev, t.Subtle.Render(fmt.Sprintf("%s Hz, mono", grouped(int64(m.Rate)))))
	}
	out = append(append(out, ""), panel(t, "Device", dev, w)...)
	// Hear yourself.
	var rec []string
	rec = append(rec, wrapStyled(t.Muted, "Record 5 seconds and they play back on their own. That's how others hear you.", w-4)...)
	switch {
	case m == nil:
		rec = append(rec, t.Subtle.Render("Turn the microphone on first."))
	case m.Rec != nil && !m.Rec.Playing:
		el := ctx.Now.Sub(m.Rec.Started).Seconds()
		rec = append(rec, t.Accent.Render("● Recording… ")+meterBar(t, math.Min(100, el/5*100), min(30, w-20), theme.ToneOK))
	case m.Rec != nil:
		rec = append(rec, t.Accent.Render("♪ Playing…"))
	default:
		rec = append(rec, t.Accent.Render("r records 5 s")+t.Subtle.Render(" · esc turns the microphone off"))
	}
	return append(append(out, ""), panel(t, "Hear yourself", rec, w)...)
}

// waveform draws samples as a line in braille dots, h rows high.
func waveform(t theme.Theme, samples []float32, w, h int) []string {
	w = max(w, 4)
	dots := make([][]bool, h*4)
	for i := range dots {
		dots[i] = make([]bool, w*2)
	}
	mid := float64(h*4-1) / 2
	if len(samples) > 0 {
		for x := range w * 2 {
			v := float64(samples[x*len(samples)/(w*2)])
			y := int(math.Round(mid - v*mid*2.2))
			y = max(0, min(h*4-1, y))
			dots[y][x] = true
		}
	} else {
		for x := range w * 2 {
			dots[int(mid)][x] = true
		}
	}
	bits := [4][2]rune{{0x01, 0x08}, {0x02, 0x10}, {0x04, 0x20}, {0x40, 0x80}}
	out := make([]string, h)
	for r := range h {
		var sb strings.Builder
		for c := range w {
			ch := rune(0x2800)
			for dy := range 4 {
				for dx := range 2 {
					if dots[r*4+dy][c*2+dx] {
						ch |= bits[dy][dx]
					}
				}
			}
			sb.WriteRune(ch)
		}
		out[r] = t.Accent.Render(sb.String())
	}
	return out
}

// ---- Camera --------------------------------------------------------------------------

func (s *Tester) cameraKey(k string) tea.Cmd {
	switch k {
	case "enter", " ":
		return send(OpenCameraMsg{})
	case "o":
		return send(OpenPrivacyMsg{What: "camera"})
	case "s":
		return send(LoadCamerasMsg{})
	}
	return nil
}

func (s *Tester) cameraView(ctx Context, w int) []string {
	t := ctx.Theme
	d := ctx.Data
	var lines []string
	lines = append(lines, t.Heading.Render("Test your camera"))
	lines = append(lines, wrapStyled(t.Muted, "A terminal can't show video, so ATLAS opens the system's camera app: there you see the live image, its resolution and its frame rate. Nothing leaves your PC.", w-4)...)
	lines = append(lines, "", t.Accent.Render("Enter opens the camera app")+t.Subtle.Render(" · o opens the privacy settings if the image stays black"))
	out := panel(t, "Camera", lines, w)
	var list []string
	switch {
	case d.CamerasErr != "":
		list = append(list, t.Warning.Render(components.Truncate("Couldn't list the cameras: "+d.CamerasErr, w-4)))
	case !d.CamerasRead:
		list = append(list, t.Muted.Render("Reading…"))
	case len(d.Cameras) == 0:
		list = append(list, t.Muted.Render("No camera connected. If it's USB, plug it in and press s."))
	}
	for _, c := range d.Cameras {
		st := chip(t, "ok", c.Status)
		if !c.OK {
			st = chip(t, "bad", c.Status)
		}
		list = append(list, components.Truncate("• "+c.Name+"  "+st, w-4))
	}
	return append(append(out, ""), panel(t, "Cameras", list, w)...)
}

// ---- Mouse -------------------------------------------------------------------------------

var mouseBtnNames = []string{"Left", "Wheel (click)", "Right", "Side back", "Side forward"}

type mouseCheck struct {
	running    bool
	count      [5]int
	up, down   int
	dbl        int
	last       [5]time.Time
	lastPos    [2]int
	bounce     map[int]bool
	trail      [][2]int
	cpsRunning bool
	cpsStart   time.Time
	cpsClicks  []time.Duration
	cpsLast    float64
	best       float64
	cool       time.Time
	msg        string
}

func (s *Tester) mouseKey(k string, ctx Context) tea.Cmd {
	ms := &s.ms
	if ms.running {
		if k == "esc" || k == "q" {
			ms.running = false
			return tea.DisableMouse
		}
		return nil
	}
	switch k {
	case "enter", " ":
		ms.running = true
		return tea.EnableMouseAllMotion
	case "c":
		best := ms.best
		*ms = mouseCheck{best: best}
	}
	return nil
}

// cpsPad is the click pad's place on screen: the top rows of the content.
func (ms *mouseCheck) mouse(m tea.MouseMsg, now time.Time, s *Tester, d DataView) tea.Cmd {
	if ms.bounce == nil {
		ms.bounce = map[int]bool{}
	}
	switch m.Action {
	case tea.MouseActionMotion:
		ms.trail = append(ms.trail, [2]int{m.X, m.Y})
		if len(ms.trail) > 24 {
			ms.trail = ms.trail[len(ms.trail)-24:]
		}
		return nil
	case tea.MouseActionPress:
	default:
		return nil
	}
	b := -1
	switch m.Button {
	case tea.MouseButtonLeft:
		b = 0
	case tea.MouseButtonMiddle:
		b = 1
	case tea.MouseButtonRight:
		b = 2
	case tea.MouseButtonBackward:
		b = 3
	case tea.MouseButtonForward:
		b = 4
	case tea.MouseButtonWheelUp:
		ms.up++
		return nil
	case tea.MouseButtonWheelDown:
		ms.down++
		return nil
	}
	if b < 0 {
		return nil
	}
	if !ms.last[b].IsZero() {
		gap := now.Sub(ms.last[b])
		if gap < 60*time.Millisecond {
			ms.bounce[b] = true
		}
		if b == 0 && gap < 500*time.Millisecond && ms.lastPos == [2]int{m.X, m.Y} {
			ms.dbl++
		}
	}
	ms.last[b] = now
	if b == 0 {
		ms.lastPos = [2]int{m.X, m.Y}
		// The CPS test: the first left click opens a 5 s window.
		if !ms.cpsRunning && now.After(ms.cool) {
			ms.cpsRunning, ms.cpsStart, ms.cpsClicks, ms.msg = true, now, nil, "Keep going…"
		}
		if ms.cpsRunning {
			ms.cpsClicks = append(ms.cpsClicks, now.Sub(ms.cpsStart))
		}
	}
	ms.count[b]++
	return nil
}

func (ms *mouseCheck) tick(now time.Time, s *Tester, d DataView) tea.Cmd {
	if !ms.cpsRunning || now.Sub(ms.cpsStart) < 5*time.Second {
		return nil
	}
	ms.cpsRunning = false
	ms.cool = now.Add(700 * time.Millisecond)
	res := float64(len(ms.cpsClicks)) / 5
	ms.cpsLast = res
	if res > ms.best {
		ms.best = res
		ms.msg = "New best! Click to go again."
		return s.savePrefs(d)
	}
	ms.msg = "Click to go again."
	return nil
}

func (s *Tester) mouseView(ctx Context, w int) []string {
	t := ctx.Theme
	ms := &s.ms
	var cps []string
	now := 0.0
	if ms.cpsRunning {
		el := math.Max(.25, ctx.Now.Sub(ms.cpsStart).Seconds())
		now = float64(len(ms.cpsClicks)) / el
	} else {
		now = ms.cpsLast
	}
	msg := ms.msg
	if msg == "" {
		msg = "Click as fast as you can"
	}
	if !ms.running {
		msg = "Enter starts the test, then click anywhere"
	}
	prog := 0.0
	if ms.cpsRunning {
		prog = math.Min(1, ctx.Now.Sub(ms.cpsStart).Seconds()/5)
	}
	cps = append(cps, t.Heading.Render(fmt.Sprintf("%.1f", now))+t.Muted.Render(" clicks per second  ")+meterBar(t, prog*100, min(20, max(w-40, 8)), theme.ToneOK))
	cps = append(cps, t.Muted.Render(msg))
	// Clicks per half second, as bars.
	bins := make([]int, 10)
	for _, c := range ms.cpsClicks {
		bins[min(9, int(c/(500*time.Millisecond)))]++
	}
	var bars strings.Builder
	for _, b := range bins {
		bars.WriteString(" " + string([]rune(" ▁▂▃▄▅▆▇█")[min(b, 8)]))
	}
	cps = append(cps, t.Accent.Render(bars.String()))
	last, best := "–", "–"
	if ms.cpsLast > 0 {
		last = fmt.Sprintf("%.1f", ms.cpsLast)
	}
	if ms.best > 0 {
		best = fmt.Sprintf("%.1f", ms.best)
	}
	cps = append(cps, t.Muted.Render("Last ")+t.Strong.Render(last)+t.Muted.Render("   Best ")+t.Strong.Render(best)+t.Muted.Render("   Clicks ")+t.Strong.Render(fmt.Sprint(len(ms.cpsClicks))))
	out := panel(t, "CPS test · clicks per second", cps, w)
	// The buttons.
	var bl []string
	for _, b := range []int{0, 2, 1, 3, 4} {
		name := mouseBtnNames[b]
		v := t.Strong.Render(fmt.Sprint(ms.count[b]))
		if ms.count[b] > 0 {
			v = t.Success.Bold(true).Render(fmt.Sprint(ms.count[b]))
		}
		bl = append(bl, components.PadRight(t.Muted.Render(name), 16)+v)
	}
	bl = append(bl, components.PadRight(t.Muted.Render("Wheel up"), 16)+t.Strong.Render(fmt.Sprint(ms.up)),
		components.PadRight(t.Muted.Render("Wheel down"), 16)+t.Strong.Render(fmt.Sprint(ms.down)),
		components.PadRight(t.Muted.Render("Double clicks"), 16)+t.Strong.Render(fmt.Sprint(ms.dbl)))
	var warn []string
	for b := range 5 {
		if ms.bounce[b] {
			warn = append(warn, chip(t, "bad", "! "+mouseBtnNames[b]+": two presses in under 60 ms. The button may be chattering."))
		}
	}
	if len(warn) == 0 {
		warn = append(warn, t.Subtle.Render("No chatter detected."))
	}
	bl = append(append(bl, ""), warn...)
	if !ms.running {
		bl = append(bl, "", t.Accent.Render("Enter starts: click every button and spin the wheel"))
	} else {
		bl = append(bl, "", t.Subtle.Render("Some terminals keep the side buttons to themselves. Esc ends the test."))
	}
	return append(append(out, ""), panel(t, "Buttons", bl, w)...)
}

// ---- Controller ------------------------------------------------------------------------

var padButtons = []string{"A", "B", "X", "Y", "LB", "RB", "LT", "RT", "View", "Menu", "Left stick click", "Right stick click", "D-pad up", "D-pad down", "D-pad left", "D-pad right"}

var padDirs = []struct{ key, label string }{
	{"ls:up", "Left stick up"}, {"ls:down", "Left stick down"}, {"ls:left", "Left stick left"}, {"ls:right", "Left stick right"},
	{"rs:up", "Right stick up"}, {"rs:down", "Right stick down"}, {"rs:left", "Right stick left"}, {"rs:right", "Right stick right"},
}

type padRest struct {
	win  []padSample
	has  bool
	x, y float64
}

type padSample struct {
	t    time.Time
	x, y float64
}

type padTest struct {
	sel          int
	tested       map[string]bool
	rest         [2]padRest
	dz           int
	strong, weak int
	hzMax        float64
	lastMove     time.Time
	lastAx       [4]float64
}

func (p *padTest) reset() {
	p.tested = map[string]bool{}
	p.rest = [2]padRest{}
	p.hzMax = 0
}

func (p *padTest) pad(pads []core.PadState) *core.PadState {
	for i := range pads {
		if pads[i].Slot == p.sel {
			return &pads[i]
		}
	}
	if len(pads) > 0 {
		return &pads[0]
	}
	return nil
}

func (p *padTest) keys(gp *core.PadState) []struct{ key, label string } {
	var out []struct{ key, label string }
	if gp != nil && !gp.Standard {
		for i := range gp.Buttons {
			out = append(out, struct{ key, label string }{fmt.Sprintf("b%d", i), fmt.Sprintf("Button %d", i)})
		}
	} else {
		for i, l := range padButtons {
			out = append(out, struct{ key, label string }{fmt.Sprintf("b%d", i), l})
		}
	}
	for _, d := range padDirs {
		out = append(out, struct{ key, label string }{d.key, d.label})
	}
	return out
}

func (p *padTest) update(pads []core.PadState, now time.Time) {
	gp := p.pad(pads)
	if gp == nil {
		return
	}
	p.sel = gp.Slot
	moved := false
	for i, b := range gp.Buttons {
		if b > .5 {
			p.tested[fmt.Sprintf("b%d", i)] = true
			moved = true
		}
	}
	for i, v := range gp.Axes {
		if math.Abs(v-p.lastAx[i]) > .004 {
			moved = true
		}
	}
	p.lastAx = gp.Axes
	if moved {
		p.lastMove = now
	}
	for i := range 2 {
		x, y := gp.Axes[i*2], gp.Axes[i*2+1]
		key := "ls"
		if i == 1 {
			key = "rs"
		}
		if math.Hypot(x, y) > .9 {
			dir := "up"
			switch {
			case math.Abs(x) > math.Abs(y) && x > 0:
				dir = "right"
			case math.Abs(x) > math.Abs(y):
				dir = "left"
			case y > 0:
				dir = "down"
			}
			p.tested[key+":"+dir] = true
		}
		// Drift: where the stick rests when left alone (still for 1.2 s and
		// near the middle).
		r := &p.rest[i]
		r.win = append(r.win, padSample{now, x, y})
		for len(r.win) > 0 && now.Sub(r.win[0].t) > 1500*time.Millisecond {
			r.win = r.win[1:]
		}
		if len(r.win) > 20 && now.Sub(r.win[0].t) > 1200*time.Millisecond {
			a, b, c, dd, sx, sy := 1e9, -1e9, 1e9, -1e9, 0.0, 0.0
			for _, s := range r.win {
				a, b, c, dd = math.Min(a, s.x), math.Max(b, s.x), math.Min(c, s.y), math.Max(dd, s.y)
				sx += s.x
				sy += s.y
			}
			mx, my := sx/float64(len(r.win)), sy/float64(len(r.win))
			if b-a < .03 && dd-c < .03 && math.Hypot(mx, my) < .5 {
				r.has, r.x, r.y = true, mx, my
			}
		}
	}
	if gp.Hz > 5 && now.Sub(p.lastMove) < 700*time.Millisecond {
		p.hzMax = math.Max(p.hzMax, gp.Hz)
	}
}

func (s *Tester) padKey(k string, ctx Context) tea.Cmd {
	d := ctx.Data
	p := &s.pd
	switch k {
	case "[":
		p.dz = max(p.dz-1, 0)
		return s.savePrefs(d)
	case "]":
		p.dz = min(p.dz+1, 30)
		return s.savePrefs(d)
	case "c":
		p.reset()
		return send(StatusMsg{Status: components.Status{Text: "Controller test reset."}})
	case "n":
		if len(d.Pads) > 1 {
			for i, gp := range d.Pads {
				if gp.Slot == p.sel {
					p.sel = d.Pads[(i+1)%len(d.Pads)].Slot
					break
				}
			}
		}
	case "<":
		p.strong = max(p.strong-5, 0)
	case ">":
		p.strong = min(p.strong+5, 100)
	case "v":
		if gp := p.pad(d.Pads); gp != nil && gp.Rumble {
			return send(VibrateMsg{Slot: gp.Slot, Strong: float64(p.strong) / 100, Weak: float64(p.weak) / 100})
		}
	}
	return nil
}

func signed(v float64) string {
	sign := "+"
	if v < 0 {
		sign = "−"
	}
	return fmt.Sprintf("%s%.1f%%", sign, math.Abs(v)*100)
}

// stickBox draws a stick's position in a small square.
func stickBox(t theme.Theme, x, y float64, dz int, pressed bool) []string {
	const W, H = 11, 5
	mag := math.Hypot(x, y)
	if mag > 1 {
		x, y = x/mag, y/mag
	}
	cx, cy := int(math.Round((x+1)/2*float64(W-1))), int(math.Round((y+1)/2*float64(H-1)))
	var out []string
	for r := range H {
		var sb strings.Builder
		for c := range W {
			switch {
			case c == cx && r == cy:
				st := t.Accent.Bold(true)
				if mag > float64(dz)/100 {
					st = t.Success.Bold(true)
				}
				if pressed {
					sb.WriteString(st.Render("◉"))
				} else {
					sb.WriteString(st.Render("●"))
				}
			case c == W/2 && r == H/2:
				sb.WriteString(t.Subtle.Render("+"))
			default:
				sb.WriteString(t.Subtle.Render("·"))
			}
		}
		out = append(out, sb.String())
	}
	return out
}

func (s *Tester) padView(ctx Context, w int) []string {
	t := ctx.Theme
	d := ctx.Data
	p := &s.pd
	gp := p.pad(d.Pads)
	if d.PadsErr != "" && gp == nil {
		return panel(t, "Controller", wrapStyled(t.Warning, "Controllers can't be read: "+d.PadsErr, w-4), w)
	}
	if gp == nil {
		var l []string
		l = append(l, t.Heading.Render("Connect a controller and press any button"))
		l = append(l, wrapStyled(t.Muted, "Xbox and XInput-compatible controllers work on Windows; on Linux any controller the system lists as a joystick.", w-4)...)
		l = append(l, "", t.Strong.Render("Bluetooth"))
		l = append(l, wrapStyled(t.Muted, "1. Put the controller in pairing mode: hold its pairing or sync button until the light flashes. 2. Open the system's Bluetooth settings and add a device. 3. Choose your controller, then press any button here.", w-4)...)
		l = append(l, "", t.Strong.Render("USB"))
		l = append(l, wrapStyled(t.Muted, "1. Plug the controller into a USB port with its cable, or plug in its wireless adapter. 2. Wait a few seconds while the system sets it up. 3. Press any button here.", w-4)...)
		return panel(t, "Controller", l, w)
	}
	// The controllers.
	var list []string
	for _, c := range d.Pads {
		mark := "  "
		if c.Slot == gp.Slot {
			mark = t.Accent.Render("› ")
		}
		layout := "standard layout"
		if !c.Standard {
			layout = "non-standard layout"
		}
		extra := ""
		if c.Battery != "" {
			extra = " · battery " + c.Battery
		}
		list = append(list, components.Truncate(mark+t.Strong.Render(c.Name)+t.Subtle.Render(fmt.Sprintf("  Controller %d · %s · %d buttons%s", c.Slot+1, layout, len(c.Buttons), extra)), w-4))
	}
	if !gp.Standard {
		list = append(list, chip(t, "warn", "! This controller does not report the standard layout: the list uses raw button numbers."))
	}
	out := panel(t, "Controllers", list, w)
	// Live: sticks, triggers, axes.
	btn := func(i int) bool { return i < len(gp.Buttons) && gp.Buttons[i] > .5 }
	ls := stickBox(t, gp.Axes[0], gp.Axes[1], p.dz, btn(10))
	rs := stickBox(t, gp.Axes[2], gp.Axes[3], p.dz, btn(11))
	trig := func(i int, name string) string {
		v := 0.0
		if i < len(gp.Buttons) {
			v = gp.Buttons[i]
		}
		return t.Muted.Render(name+" ") + meterBar(t, v*100, 12, theme.ToneOK) + " " + t.Strong.Render(percent(v))
	}
	var live []string
	live = append(live, t.Muted.Render(components.PadRight("Left stick", 14)+"Right stick"))
	for i := range ls {
		live = append(live, ls[i]+"   "+rs[i])
	}
	live = append(live, "", trig(6, "LT")+"   "+trig(7, "RT"))
	live = append(live, t.Muted.Render(fmt.Sprintf("LX %+.2f  LY %+.2f  RX %+.2f  RY %+.2f", gp.Axes[0], gp.Axes[1], gp.Axes[2], gp.Axes[3])))
	var pressed []string
	for i := range gp.Buttons {
		if btn(i) && i != 6 && i != 7 {
			name := fmt.Sprintf("Button %d", i)
			if gp.Standard && i < len(padButtons) {
				name = padButtons[i]
			}
			pressed = append(pressed, name)
		}
	}
	if len(pressed) > 0 {
		live = append(live, t.Accent.Render("Pressed: "+strings.Join(pressed, ", ")))
	} else {
		live = append(live, t.Subtle.Render("Pressed: –"))
	}
	out = append(append(out, ""), panel(t, "Live", live, w)...)
	// Progress, polling rate.
	keys := p.keys(gp)
	n := 0
	for _, k := range keys {
		if p.tested[k.key] {
			n++
		}
	}
	hz := "move a stick"
	switch {
	case gp.Hz > 5 && ctx.Now.Sub(p.lastMove) < 700*time.Millisecond:
		hz = fmt.Sprintf("~%d Hz", int(gp.Hz))
	case p.hzMax > 0:
		hz = fmt.Sprintf("~%d Hz", int(p.hzMax))
	}
	prog := []string{t.Strong.Render(fmt.Sprint(n)) + t.Muted.Render(fmt.Sprintf(" of %d controls  ", len(keys))) + meterBar(t, float64(n)/float64(max(len(keys), 1))*100, 20, theme.ToneOK) +
		t.Muted.Render("   Polling rate ") + t.Strong.Render(hz)}
	// Sticks: drift.
	for i, name := range []string{"Left stick", "Right stick"} {
		r := p.rest[i]
		var c, detail string
		if !r.has {
			c, detail = chip(t, "", "Waiting"), "Let go of the stick and keep it still to check it."
		} else {
			mag := math.Hypot(r.x, r.y) * 100
			switch {
			case mag < 3:
				c, detail = chip(t, "ok", "✓ Centered"), fmt.Sprintf("Resting at the middle: %s, %s.", signed(r.x), signed(r.y))
			case mag < float64(p.dz):
				c, detail = chip(t, "warn", "! Slight drift"), fmt.Sprintf("Rests off center (%s, %s) but inside the dead zone, so games should not notice.", signed(r.x), signed(r.y))
			default:
				c, detail = chip(t, "bad", "! Drift"), fmt.Sprintf("Rests off center (%s, %s), beyond the dead zone. Games will see input you are not making.", signed(r.x), signed(r.y))
			}
		}
		prog = append(prog, components.Truncate(t.Strong.Render(components.PadRight(name, 13))+c+" "+t.Muted.Render(detail), w-4))
	}
	prog = append(prog, t.Muted.Render("Dead zone ")+t.Strong.Render(fmt.Sprintf("%d%%", p.dz))+t.Subtle.Render("  [ and ] change it"))
	out = append(append(out, ""), panel(t, "Progress and sticks", prog, w)...)
	// Vibration.
	var vib []string
	if gp.Rumble {
		vib = append(vib, t.Muted.Render("Strong motor ")+t.Strong.Render(fmt.Sprintf("%d%%", p.strong))+t.Subtle.Render("  < and > change it")+t.Muted.Render("   Weak motor ")+t.Strong.Render(fmt.Sprintf("%d%%", p.weak)),
			t.Accent.Render("v vibrates for 0.7 s")+t.Subtle.Render(" · the strong motor is usually in the left grip and the weak one in the right grip."))
	} else {
		vib = append(vib, chip(t, "", "Vibration is not available for this controller or connection."))
	}
	out = append(append(out, ""), panel(t, "Vibration", vib, w)...)
	// The checklist.
	var chk []string
	var row strings.Builder
	rowW := 0
	for _, k := range keys {
		item := t.Subtle.Render("○ " + k.label)
		if p.tested[k.key] {
			item = t.Success.Render("✓ " + k.label)
		}
		iw := lipgloss.Width(item) + 2
		if rowW+iw > w-4 && rowW > 0 {
			chk = append(chk, row.String())
			row.Reset()
			rowW = 0
		}
		row.WriteString(item + "  ")
		rowW += iw
	}
	if rowW > 0 {
		chk = append(chk, row.String())
	}
	return append(append(out, ""), panel(t, "Controls to test", chk, w)...)
}
