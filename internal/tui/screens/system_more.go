package screens

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/components"
	"github.com/deepakraj1207/atlas/internal/tui/theme"
)

// This file holds System's Drivers, Benchmark, Devices and Schedule tabs.

// StressLength is how long a stress test runs unless stopped.
const StressLength = 10 * time.Minute

// CapturesInput is true while a device test or the schedule chooser is
// open: they need every key, including the ones that usually switch
// sections.
func (s *System) CapturesInput() bool { return s.test != "" || s.choosing || s.searching }

// TestRunning is the device test that is open ("" when none), for tests.
func (s *System) TestRunning() string { return s.test }

func (s *System) moreSubtitle(ctx Context) string {
	d := ctx.Data
	switch s.tab {
	case SysDrivers:
		r := d.Drivers
		if r == nil || len(r.Drivers)+len(r.Problems) == 0 {
			return "Devices and their drivers. Looking changes nothing"
		}
		sub := components.Plural(len(r.Drivers), "driver")
		switch n := len(r.Problems); n {
		case 0:
			sub += " · every device is working"
		case 1:
			sub += " · 1 device needs attention"
		default:
			sub += fmt.Sprintf(" · %d devices need attention", n)
		}
		return sub
	case SysBench:
		return "How fast this computer is, and a stress test"
	case SysDevices:
		return "Test the keyboard, mouse, screen and speakers"
	}
	return "Let ATLAS look for updates and things to tidy on its own"
}

// moreHints returns the keys for the new tabs, or nil for the others.
func (s *System) moreHints(ctx Context) []components.KeyHint {
	d := ctx.Data
	switch {
	case s.test == "keys":
		return []components.KeyHint{{Key: "any key", Desc: "test it"}, {Key: "esc", Desc: "finish"}}
	case s.test == "mouse":
		return []components.KeyHint{{Key: "click, scroll", Desc: "test"}, {Key: "esc", Desc: "finish"}}
	case s.choosing:
		return []components.KeyHint{{Key: "↑/↓", Desc: "choose"}, {Key: "enter", Desc: "continue…"}, {Key: "esc", Desc: "cancel"}}
	}
	var h []components.KeyHint
	windows := strings.HasPrefix(ctx.Platform, "windows")
	switch s.tab {
	case SysDrivers:
		h = append(h, components.KeyHint{Key: "↑/↓", Desc: "choose"})
		if !d.CheckingDrivers {
			h = append(h, components.KeyHint{Key: "u", Desc: "look for newer drivers"})
		}
		if u := d.DriverUpdates; u != nil && len(u.Updates) > 0 {
			h = append(h, components.KeyHint{Key: "i", Desc: "install…"})
		}
		if windows {
			h = append(h, components.KeyHint{Key: "d", Desc: "Device Manager"})
		}
		h = append(h, components.KeyHint{Key: "s", Desc: "read again"})
	case SysBench:
		switch {
		case d.BenchRun != nil:
			h = append(h, components.KeyHint{Key: "x", Desc: "stop"})
		case d.Stress != nil:
			h = append(h, components.KeyHint{Key: "x", Desc: "stop the stress test"})
		default:
			h = append(h, components.KeyHint{Key: "enter", Desc: "run benchmark"}, components.KeyHint{Key: "p", Desc: "stress test…"})
		}
	case SysDevices:
		h = append(h, components.KeyHint{Key: "↑/↓", Desc: "choose"}, components.KeyHint{Key: "enter", Desc: "start"}, components.KeyHint{Key: "s", Desc: "read again"})
	case SysSchedule:
		h = append(h, components.KeyHint{Key: "↑/↓", Desc: "choose"}, components.KeyHint{Key: "enter", Desc: "change…"}, components.KeyHint{Key: "s", Desc: "read again"})
	default:
		return nil
	}
	return h
}

// --- Drivers --------------------------------------------------------------------

func (s *System) driversKey(k string, ctx Context) tea.Cmd {
	d := ctx.Data
	n := 0
	if d.Drivers != nil {
		n = len(d.Drivers.Drivers)
	}
	moveIdx(&s.drvIdx, k, n)
	switch k {
	case "s", "f5":
		return send(RefreshDriversMsg{})
	case "u":
		if !d.CheckingDrivers && d.DriversAvailable {
			return send(ShowActionPreviewMsg{Plan: DriverCheckPlan(ctx), Confirm: CheckDriverUpdatesMsg{}})
		}
	case "i":
		if u := d.DriverUpdates; u != nil && len(u.Updates) > 0 {
			return send(OpenDriverInstallerMsg{})
		}
	case "d":
		return send(OpenDeviceManagerMsg{})
	}
	return nil
}

func (s *System) driversView(ctx Context, w, avail int) string {
	t := ctx.Theme
	d := ctx.Data
	r := d.Drivers
	switch {
	case !d.DriversAvailable:
		return components.ErrorState{Title: "Drivers are unavailable", Summary: "ATLAS couldn't set up reading them."}.Render(t, w)
	case d.DriversErr != "" && r == nil:
		return components.ErrorState{Title: "Couldn't read the drivers", Details: d.DriversErr, ShowDetails: ctx.Advanced(), Hint: "Press s to try again."}.Render(t, w)
	case r == nil:
		return t.Muted.Render("Reading the drivers… this takes a few seconds.")
	}
	var out []string
	used := 0
	// Updates.
	switch u := d.DriverUpdates; {
	case d.CheckingDrivers:
		out = append(out, t.Accent.Render(components.Truncate("Asking for newer drivers… this can take a minute.", w)))
	case d.DriverUpdatesErr != "":
		out = append(out, t.Warning.Render(components.Truncate("! Couldn't look for newer drivers: "+d.DriverUpdatesErr, w)))
	case u != nil && len(u.Updates) == 0:
		out = append(out, t.Success.Render(components.Truncate("✓ "+u.Source+" has no newer drivers for this computer.", w)))
	case u != nil:
		var lines []string
		for _, up := range u.Updates {
			line := up.Title
			if up.Date != "" {
				line += t.Subtle.Render(" · " + up.Date)
			}
			lines = append(lines, components.Truncate("• "+line, w-4))
		}
		lines = append(lines, t.Subtle.Render(components.Truncate(u.HowToInstall, w-4)))
		lines = windowLines(lines, 0, 1, min(len(lines), max(avail/3, 3)))
		out = append(out, components.Box(t, fmt.Sprintf("Newer drivers from %s (%d)", u.Source, len(u.Updates)), strings.Join(lines, "\n"), w, len(lines)+2))
	default:
		out = append(out, t.Subtle.Render(components.Truncate("Press u to ask "+map[bool]string{true: "Windows Update", false: "fwupd"}[strings.HasPrefix(ctx.Platform, "windows")]+" for newer drivers. Nothing is installed.", w)))
	}
	for _, n := range r.Notes {
		out = append(out, t.Subtle.Render(components.Truncate(n, w)))
	}
	// Problems.
	if len(r.Problems) > 0 {
		var lines []string
		for _, p := range r.Problems {
			lines = append(lines, components.Truncate(t.Warning.Render("! ")+t.Body.Bold(true).Render(p.Device)+t.Muted.Render(" · "+p.Problem), w-4))
			lines = append(lines, "  "+t.Subtle.Render(components.Truncate(p.Fix, w-6)))
		}
		lines = windowLines(lines, 0, 1, min(len(lines), max(avail/3, 4)))
		out = append(out, components.Box(t, "Needs attention", strings.Join(lines, "\n"), w, len(lines)+2))
	}
	if r.Unplugged > 0 {
		out = append(out, t.Subtle.Render(components.Truncate(fmt.Sprintf("%s remembered from before aren't connected now; that's normal.", components.Plural(r.Unplugged, "device")), w)))
	}
	for _, o := range out {
		used += strings.Count(o, "\n") + 1
	}
	// The list.
	ds := r.Drivers
	if len(ds) == 0 {
		return strings.Join(append(out, t.Muted.Render("No drivers were listed.")), "\n")
	}
	s.drvIdx = clampIdx(s.drvIdx, len(ds))
	inner := w - 4
	nameW := min(max(inner/2, 20), inner-20)
	var lines []string
	selStart, selEnd := 0, 0
	class := ""
	for i, dr := range ds {
		if dr.Class != class {
			class = dr.Class
			lines = append(lines, t.Muted.Bold(true).Render(components.Truncate(class, inner)))
		}
		prefix, style := "  ", t.Body.Render
		if i == s.drvIdx {
			prefix, style = t.Accent.Render("› "), t.Accent.Bold(true).Render
			selStart = len(lines)
		}
		row := prefix + style(components.PadRight(components.Truncate(dr.Device, nameW), nameW)) + "  " + t.Subtle.Render(dr.Version)
		if !dr.Signed {
			row += t.Warning.Render(" · unsigned")
		}
		lines = append(lines, components.Truncate(row, inner))
		if i == s.drvIdx {
			detail := "Made by " + dr.Provider
			if dr.Date != "" {
				detail += " · dated " + dr.Date
			}
			lines = append(lines, "    "+t.Muted.Render(components.Truncate(detail, inner-4)))
			if ctx.Advanced() && dr.File != "" {
				lines = append(lines, "    "+t.Subtle.Render(components.Truncate("Driver: "+dr.File, inner-4)))
			}
			selEnd = len(lines)
		}
	}
	bh := min(len(lines)+2, max(avail-used, 3))
	out = append(out, components.Box(t, "Drivers", strings.Join(windowLines(lines, selStart, max(selEnd, selStart+1), bh-2), "\n"), w, bh))
	return strings.Join(out, "\n")
}

// DriverCheckPlan previews asking for newer drivers.
func DriverCheckPlan(ctx Context) core.ActionPlan {
	windows := strings.HasPrefix(ctx.Platform, "windows")
	p := core.ActionPlan{
		Title:      "Look for newer drivers",
		Why:        "Newer drivers can fix crashes, sound and graphics problems.",
		Available:  true,
		Safety:     "Safe. It only asks; nothing is downloaded or installed.",
		Reversible: "Nothing to undo.",
	}
	if windows {
		p.WhatHappens = "ATLAS asks Windows Update which drivers it has for this computer that aren't installed yet. It can take a minute."
		p.Technical = []string{"Microsoft.Update.Session › Search(\"IsInstalled=0 and Type='Driver' and IsHidden=0\")"}
	} else {
		p.WhatHappens = "ATLAS asks fwupd (and ubuntu-drivers, if present) for firmware and driver updates."
		p.Technical = []string{"fwupdmgr get-updates --json", "ubuntu-drivers list"}
	}
	return p
}

// --- Benchmark ------------------------------------------------------------------

func (s *System) benchKey(k string, ctx Context) tea.Cmd {
	d := ctx.Data
	switch k {
	case "x":
		if d.BenchRun != nil {
			return send(CancelBenchMsg{})
		}
		if d.Stress != nil {
			return send(StopStressMsg{})
		}
	case "enter", "b":
		if d.BenchAvailable && d.BenchRun == nil && d.Stress == nil {
			return send(ShowActionPreviewMsg{Plan: BenchPlan(), Confirm: StartBenchMsg{}})
		}
	case "p":
		if d.BenchAvailable && d.BenchRun == nil && d.Stress == nil {
			return send(ShowActionPreviewMsg{Plan: StressPlan(), Confirm: StartStressMsg{Duration: StressLength}})
		}
	}
	return nil
}

// benchFull is the score a meter shows as full.
const benchFull = 2500

func (s *System) benchView(ctx Context, w, avail int) string {
	t := ctx.Theme
	d := ctx.Data
	if !d.BenchAvailable {
		return components.ErrorState{Title: "Benchmarks are unavailable", Summary: "ATLAS has no data folder to keep results in."}.Render(t, w)
	}
	var out []string
	switch {
	case d.BenchRun != nil:
		p := d.BenchRun.Progress
		msg := "Starting…"
		if p.Steps > 0 {
			msg = fmt.Sprintf("Test %d of %d: %s", p.Step, p.Steps, p.Title)
		}
		if d.BenchRun.Cancelling {
			msg = "Stopping…"
		}
		pct := 0.0
		if p.Steps > 0 {
			pct = float64(p.Step-1) / float64(p.Steps) * 100
		}
		body := t.Body.Render(msg) + "\n" + meterBar(t, pct, max(w-8, 10), theme.ToneOK) + "\n" +
			t.Subtle.Render("Keep using the computer lightly; other programs slow the results.")
		out = append(out, components.Box(t, "Running the benchmark", body, w, 5))
	case d.Stress != nil:
		out = append(out, stressBox(ctx, w))
	}
	runs := d.BenchHistory
	if len(runs) == 0 {
		if d.BenchRun == nil && d.Stress == nil {
			intro := []string{
				"The benchmark measures the processor, memory and drive in about 10 seconds.",
				"It writes a temporary test file of up to 512 MB in ATLAS's data folder and deletes it afterwards.",
				"",
				"Press Enter to run it. Press p for a stress test, which keeps every processor thread busy so you can check cooling and stability.",
			}
			out = append(out, components.Box(t, "Benchmark", components.Wrap(strings.Join(intro, "\n"), w-4), w, 0))
		}
		if d.BenchErr != "" {
			out = append(out, t.Warning.Render(components.Truncate("! "+d.BenchErr, w)))
		}
		return strings.Join(out, "\n")
	}
	last := runs[0]
	var lines []string
	labelW := 0
	for _, r := range last.Results {
		labelW = max(labelW, lipgloss.Width(r.Title))
	}
	labelW = min(labelW, max(w/3, 14))
	barW := max(w-4-labelW-26, 6)
	for _, r := range last.Results {
		label := components.PadRight(components.Truncate(r.Title, labelW), labelW)
		if r.Err != "" {
			lines = append(lines, components.Truncate(t.Body.Render(label)+"  "+t.Subtle.Render(r.Err), w-4))
			continue
		}
		pct := min(float64(r.Score)/benchFull*100, 100)
		lines = append(lines, components.Truncate(t.Body.Render(label)+"  "+meterBar(t, pct, barW, theme.ToneOK)+
			t.Muted.Render(fmt.Sprintf(" %5d", r.Score))+t.Subtle.Render("  "+benchValue(r)), w-4))
	}
	lines = append(lines, "", t.Body.Bold(true).Render(fmt.Sprintf("Overall score: %d", last.Score))+t.Subtle.Render(" · 1000 is a typical recent laptop · "+components.HumanTime(last.At, ctx.Now)))
	out = append(out, components.Box(t, "Latest result", strings.Join(lines, "\n"), w, len(lines)+2))
	if len(runs) > 1 {
		var hist []string
		for i, r := range runs {
			line := fmt.Sprintf("%-18s %6d", r.At.Local().Format("2 Jan 2006 15:04"), r.Score)
			if i+1 < len(runs) && runs[i+1].Score > 0 {
				diff := float64(r.Score-runs[i+1].Score) / float64(runs[i+1].Score) * 100
				switch {
				case diff >= 5:
					line += t.Success.Render(fmt.Sprintf("  ▲ %.0f%%", diff))
				case diff <= -5:
					line += t.Warning.Render(fmt.Sprintf("  ▼ %.0f%%", -diff))
				default:
					line += t.Subtle.Render("  about the same")
				}
			}
			hist = append(hist, line)
		}
		used := 0
		for _, o := range out {
			used += strings.Count(o, "\n") + 1
		}
		bh := min(len(hist)+2, avail-used)
		if bh >= 3 {
			out = append(out, components.Box(t, "Earlier runs", strings.Join(hist[:bh-2], "\n"), w, bh))
		}
	}
	if d.BenchErr != "" {
		out = append(out, t.Warning.Render(components.Truncate("! "+d.BenchErr, w)))
	}
	return strings.Join(out, "\n")
}

func benchValue(r core.BenchResult) string {
	switch r.Unit {
	case "writes/s":
		return grouped(int64(r.Value)) + " writes/s"
	case "GB/s":
		return fmt.Sprintf("%.1f GB/s", r.Value)
	}
	return grouped(int64(r.Value)) + " " + r.Unit
}

func stressBox(ctx Context, w int) string {
	t := ctx.Theme
	st := ctx.Data.Stress
	el := ctx.Now.Sub(st.Started)
	left := max(st.Duration-el, 0)
	var lines []string
	head := fmt.Sprintf("Running for %s · stops by itself in %s", spanText(el), spanText(left))
	if st.Stopping {
		head = "Stopping…"
	}
	lines = append(lines, t.Body.Render(components.Truncate(head, w-4)))
	if l := ctx.Data.Live; l != nil && l.Warm {
		lines = append(lines, meterRow(t, w-4, "Processor", l.CPU.Percent, true, loadTone(l.CPU.Percent), fmt.Sprintf("%.0f%%", l.CPU.Percent)))
		hottest := 0.0
		for _, tp := range l.Temps {
			hottest = max(hottest, tp.Celsius)
		}
		if hottest > 0 {
			style := t.Body
			switch {
			case hottest >= 95:
				style = t.Danger
			case hottest >= 85:
				style = t.Warning
			}
			lines = append(lines, textRow(t, w-4, "Heat", style.Render(fmt.Sprintf("%.0f °C, the hottest sensor", hottest))))
		} else {
			lines = append(lines, textRow(t, w-4, "Heat", t.Subtle.Render("this computer doesn't report temperatures to ATLAS")))
		}
	} else {
		lines = append(lines, t.Muted.Render("Reading…"))
	}
	lines = append(lines, t.Subtle.Render(components.Truncate("If the computer turns off, freezes or the heat stays above 95 °C, its cooling needs attention.", w-4)))
	return components.Box(t, "Stress test", strings.Join(lines, "\n"), w, len(lines)+2)
}

// BenchPlan previews running the benchmark.
func BenchPlan() core.ActionPlan {
	return core.ActionPlan{
		Title:       "Run the benchmark",
		Available:   true,
		WhatHappens: "ATLAS times five short tests: the processor on one thread and on all of them, memory copying, and writing to the drive in large and small pieces.",
		Why:         "To compare this computer with others, or with itself after a change.",
		WhatChanges: []string{"A temporary test file of up to 512 MB is written in ATLAS's data folder and deleted straight after"},
		Safety:      "Safe. Nothing else is written, and the drive needs four times that much free space or the drive tests are skipped.",
		Reversible:  "Nothing to undo. The result is kept in the history here.",
	}
}

// StressPlan previews a stress test.
func StressPlan() core.ActionPlan {
	return core.ActionPlan{
		Title:       "Run a stress test",
		Available:   true,
		WhatHappens: fmt.Sprintf("ATLAS keeps every processor thread fully busy for up to %d minutes, showing load and heat while it runs. Press x to stop at any time.", int(StressLength.Minutes())),
		Why:         "To check the cooling and stability under full load.",
		WhatChanges: []string{"The computer will get warm and its fans loud", "Other programs will be slow while it runs", "On battery, it uses charge quickly"},
		Safety:      "Computers protect themselves from overheating by slowing down. If it turns off or freezes, stop and have its cooling checked.",
		Reversible:  "It stops when you press x, when the time is up, or when you quit ATLAS.",
	}
}

// --- Devices ------------------------------------------------------------------

type devTest struct{ id, title, explain string }

var devTests = []devTest{
	{"keys", "Keyboard", "Press every key and see which ones the computer hears."},
	{"mouse", "Mouse", "Clicks, scrolling, and how fast you can click."},
	{"colour", "Screen colours", "Fill the screen with one colour at a time to spot dead or stuck pixels."},
	{"left", "Sound: left speaker", "Plays a short tone on the left only."},
	{"right", "Sound: right speaker", "Plays a short tone on the right only."},
	{"both", "Sound: both speakers", "Plays a short tone on both."},
	{"camera", "Camera", "Opens the camera app so you can see the picture."},
}

// tests are the device tests this tab offers.
func (s *System) tests() []devTest {
	if s.only == nil {
		return devTests
	}
	var out []devTest
	for _, dt := range devTests {
		for _, id := range s.only {
			if dt.id == id {
				out = append(out, dt)
			}
		}
	}
	return out
}

// devices are the devices this tab lists.
func (s *System) devices(all []core.Device) []core.Device {
	if s.only == nil {
		return all
	}
	var out []core.Device
	for _, d := range all {
		for _, k := range s.kinds {
			if d.Kind == k {
				out = append(out, d)
			}
		}
	}
	return out
}

func (s *System) devicesKey(k string, ctx Context) tea.Cmd {
	tests := s.tests()
	moveIdx(&s.devIdx, k, len(tests))
	switch k {
	case "s", "f5":
		return send(RefreshDevicesMsg{})
	case "enter", " ":
		if len(tests) == 0 {
			return nil
		}
		switch id := tests[clampIdx(s.devIdx, len(tests))].id; id {
		case "keys":
			s.test, s.keys, s.lastKey = "keys", map[string]bool{}, ""
		case "mouse":
			s.test, s.mouse = "mouse", mouseTest{}
			return tea.EnableMouseAllMotion
		case "colour":
			s.test, s.colour, s.caption = "colour", 0, true
		case "camera":
			return send(OpenCameraMsg{})
		default:
			return send(PlayToneMsg{Channel: id})
		}
	}
	return nil
}

// testInput handles input while a device test is open.
func (s *System) testInput(msg tea.Msg, ctx Context) tea.Cmd {
	if m, ok := msg.(tea.MouseMsg); ok {
		if s.test == "mouse" {
			s.mouse.add(m, ctx.Now)
		}
		return nil
	}
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return nil
	}
	k := key.String()
	switch s.test {
	case "keys":
		for _, id := range keyIDs(k) {
			s.keys[id] = true
		}
		s.lastKey = k
		if k == "esc" {
			s.test = ""
		}
	case "mouse":
		if k == "esc" || k == "q" {
			s.test = ""
			return tea.DisableMouse
		}
	case "colour":
		switch k {
		case "esc", "q":
			s.test = ""
		case " ", "enter", "right", "l", "down", "j":
			s.colour = (s.colour + 1) % len(testColours)
		case "left", "h", "up", "k", "backspace":
			s.colour = (s.colour + len(testColours) - 1) % len(testColours)
		case "c":
			s.caption = !s.caption
		}
	}
	return nil
}

var testColours = []struct{ name, hex string }{
	{"White", "#FFFFFF"}, {"Black", "#000000"}, {"Red", "#FF0000"}, {"Green", "#00FF00"}, {"Blue", "#0000FF"}, {"Grey", "#808080"},
}

// FullScreen fills the terminal with the test colour while the screen test
// is open.
func (s *System) FullScreen(width, height int) (string, bool) {
	if s.test != "colour" {
		return "", false
	}
	c := testColours[s.colour]
	bg := lipgloss.NewStyle().Background(lipgloss.Color(c.hex))
	fg := "#000000"
	if c.name == "Black" || c.name == "Blue" || c.name == "Grey" {
		fg = "#FFFFFF"
	}
	blank := bg.Render(strings.Repeat(" ", max(width, 1)))
	lines := make([]string, max(height, 1))
	for i := range lines {
		lines[i] = blank
	}
	if s.caption {
		cap := fmt.Sprintf(" %s (%d of %d) · space: next · c: hide this text · esc: finish ", c.name, s.colour+1, len(testColours))
		lines[0] = bg.Foreground(lipgloss.Color(fg)).Render(components.PadRight(components.Truncate(cap, width), width))
	}
	return strings.Join(lines, "\n"), true
}

// mouseTest counts what the mouse did.
type mouseTest struct {
	x, y                int
	left, middle, right int
	up, down            int
	clicks              []time.Time // recent left clicks, for clicks per second
	best                int
	last                string
	moved               bool
}

func (m *mouseTest) add(e tea.MouseMsg, now time.Time) {
	m.x, m.y = e.X, e.Y
	if e.Action == tea.MouseActionMotion {
		m.moved = true
		return
	}
	if e.Action != tea.MouseActionPress {
		return
	}
	switch e.Button {
	case tea.MouseButtonLeft:
		m.left++
		m.clicks = append(m.clicks, now)
		m.last = "left click"
	case tea.MouseButtonMiddle:
		m.middle++
		m.last = "middle click"
	case tea.MouseButtonRight:
		m.right++
		m.last = "right click"
	case tea.MouseButtonWheelUp:
		m.up++
		m.last = "scroll up"
	case tea.MouseButtonWheelDown:
		m.down++
		m.last = "scroll down"
	default:
		m.last = tea.MouseEvent(e).String()
	}
	m.best = max(m.best, m.cps(now))
}

// cps is left clicks in the last second.
func (m *mouseTest) cps(now time.Time) int {
	keep := m.clicks[:0]
	for _, c := range m.clicks {
		if now.Sub(c) < time.Second {
			keep = append(keep, c)
		}
	}
	m.clicks = keep
	return len(keep)
}

// keyboard rows for the keyboard test: each key is "label" or "label=id".
var keyboardRows = [][]string{
	{"Esc=esc", "F1=f1", "F2=f2", "F3=f3", "F4=f4", "F5=f5", "F6=f6", "F7=f7", "F8=f8", "F9=f9", "F10=f10", "F11=f11", "F12=f12"},
	{"`", "1", "2", "3", "4", "5", "6", "7", "8", "9", "0", "-", "=", "Backspace=backspace"},
	{"Tab=tab", "Q=q", "W=w", "E=e", "R=r", "T=t", "Y=y", "U=u", "I=i", "O=o", "P=p", "[", "]", `\`},
	{"A=a", "S=s", "D=d", "F=f", "G=g", "H=h", "J=j", "K=k", "L=l", ";", "'", "Enter=enter"},
	{"Shift=shift", "Z=z", "X=x", "C=c", "V=v", "B=b", "N=n", "M=m", ",", ".", "/"},
	{"Ctrl=ctrl", "Alt=alt", "Space=space", "←=left", "↑=up", "↓=down", "→=right"},
	{"Insert=insert", "Delete=delete", "Home=home", "End=end", "PgUp=pgup", "PgDn=pgdown"},
}

var shifted = map[string]string{
	"!": "1", "@": "2", "#": "3", "$": "4", "%": "5", "^": "6", "&": "7", "*": "8", "(": "9", ")": "0",
	"_": "-", "+": "=", "{": "[", "}": "]", "|": `\`, ":": ";", `"`: "'", "<": ",", ">": ".", "?": "/", "~": "`",
}

// keyIDs turns a key press into the keys it shows were pressed:
// "ctrl+shift+up" lights Ctrl, Shift and ↑; "A" lights Shift and A.
func keyIDs(k string) []string {
	var ids []string
	for {
		switch {
		case strings.HasPrefix(k, "ctrl+") && len(k) > 5:
			ids, k = append(ids, "ctrl"), k[5:]
			continue
		case strings.HasPrefix(k, "alt+") && len(k) > 4:
			ids, k = append(ids, "alt"), k[4:]
			continue
		case strings.HasPrefix(k, "shift+") && len(k) > 6:
			ids, k = append(ids, "shift"), k[6:]
			continue
		}
		break
	}
	switch {
	case k == " ":
		k = "space"
	case len(k) == 1 && k[0] >= 'A' && k[0] <= 'Z':
		ids, k = append(ids, "shift"), strings.ToLower(k)
	case shifted[k] != "":
		ids, k = append(ids, "shift"), shifted[k]
	}
	return append(ids, k)
}

func keyParts(def string) (label, id string) {
	if l, i, ok := strings.Cut(def, "="); ok && l != "" && i != "" {
		return l, i
	}
	return def, def
}

func (s *System) keyboardView(ctx Context, w, avail int) string {
	t := ctx.Theme
	total, seen := 0, 0
	var rows []string
	for _, row := range keyboardRows {
		var cells []string
		for _, def := range row {
			label, id := keyParts(def)
			total++
			if s.keys[id] {
				seen++
				cells = append(cells, t.Success.Bold(true).Render("["+label+"]"))
			} else {
				cells = append(cells, t.Subtle.Render(" "+label+" "))
			}
		}
		rows = append(rows, components.Truncate(strings.Join(cells, " "), w-4))
	}
	last := "Press any key."
	if s.lastKey != "" {
		last = "Last key: " + s.lastKey
	}
	body := strings.Join(rows, "\n") + "\n\n" + t.Body.Render(last) + "\n" +
		t.Muted.Render(fmt.Sprintf("%d of %d keys heard.", seen, total)) + "\n" +
		t.Subtle.Render(components.Wrap("Terminals don't report Shift, Ctrl, Alt or the Windows key pressed on their own, only with another key. Some keys (like F11 or Print Screen) may be taken by the terminal or the system. Esc finishes.", w-4))
	return components.Box(t, "Keyboard test", body, w, min(strings.Count(body, "\n")+3, max(avail, 3)))
}

func (s *System) mouseView(ctx Context, w, avail int) string {
	t := ctx.Theme
	m := &s.mouse
	lit := func(label string, n int) string {
		if n > 0 {
			return t.Success.Bold(true).Render(fmt.Sprintf("[%s ×%d]", label, n))
		}
		return t.Subtle.Render(" " + label + " ")
	}
	pos := "Move the mouse over this window."
	if m.moved || m.last != "" {
		pos = fmt.Sprintf("Pointer at column %d, row %d.", m.x+1, m.y+1)
	}
	last := ""
	if m.last != "" {
		last = "Last: " + m.last
	}
	body := strings.Join([]string{
		lit("Left", m.left) + "  " + lit("Middle", m.middle) + "  " + lit("Right", m.right),
		lit("Scroll up", m.up) + "  " + lit("Scroll down", m.down),
		"",
		t.Body.Render(pos),
		t.Body.Render(fmt.Sprintf("Clicks per second: %d now, best %d", m.cps(ctx.Now), m.best)),
		t.Muted.Render(last),
		"",
		t.Subtle.Render(components.Wrap("Click as fast as you can to measure clicks per second. If a single click counts twice, the button may be wearing out. Some terminals keep the right button for their own menu. Esc finishes.", w-4)),
	}, "\n")
	return components.Box(t, "Mouse test", body, w, min(strings.Count(body, "\n")+3, max(avail, 3)))
}

func (s *System) devicesView(ctx Context, w, avail int) string {
	t := ctx.Theme
	switch s.test {
	case "keys":
		return s.keyboardView(ctx, w, avail)
	case "mouse":
		return s.mouseView(ctx, w, avail)
	}
	d := ctx.Data
	tests := s.tests()
	s.devIdx = clampIdx(s.devIdx, len(tests))
	var lines []string
	titleW := 0
	for _, dt := range tests {
		titleW = max(titleW, lipgloss.Width(dt.title))
	}
	for i, dt := range tests {
		prefix, style := "  ", t.Body.Render
		if i == s.devIdx {
			prefix, style = t.Accent.Render("› "), t.Accent.Bold(true).Render
		}
		lines = append(lines, components.Truncate(prefix+style(components.PadRight(dt.title, titleW))+"  "+t.Muted.Render(dt.explain), w-4))
	}
	out := components.Box(t, "Tests", strings.Join(lines, "\n"), w, len(lines)+2)
	used := len(lines) + 2
	if s.only != nil && len(s.kinds) == 0 {
		return out
	}
	devs := s.devices(d.Devices)
	var dl []string
	switch {
	case !d.DevicesAvailable:
		dl = append(dl, t.Subtle.Render("Devices can't be listed here."))
	case d.DevicesErr != "":
		dl = append(dl, t.Warning.Render(components.Truncate("! Couldn't list the devices: "+d.DevicesErr, w-4)))
	case !d.DevicesLoaded:
		dl = append(dl, t.Muted.Render("Reading…"))
	case len(devs) == 0 && s.only != nil:
		dl = append(dl, t.Subtle.Render("None were reported."))
	case len(devs) == 0:
		dl = append(dl, t.Subtle.Render("No cameras, microphones, speakers or screens were reported."))
	}
	kindW := 0
	for _, dev := range devs {
		kindW = max(kindW, lipgloss.Width(dev.Kind))
	}
	for _, dev := range devs {
		mark := t.Success.Render("✓")
		if !dev.OK {
			mark = t.Warning.Render("!")
		}
		row := mark + " " + t.Muted.Render(components.PadRight(capitalise(dev.Kind), kindW)) + "  " + t.Body.Render(dev.Name)
		if !dev.OK {
			row += t.Warning.Render(" · " + dev.Status)
		}
		dl = append(dl, components.Truncate(row, w-4))
	}
	bh := min(len(dl)+2, avail-used)
	if bh >= 3 {
		out += "\n" + components.Box(t, "Devices", strings.Join(dl[:bh-2], "\n"), w, bh)
	}
	return out
}

// --- Schedule -----------------------------------------------------------------

var scheduleChoices = []struct{ every, label string }{
	{"daily", "Every day"}, {"weekly", "Every week"}, {"monthly", "Every month"}, {"", "Don't run it on its own"},
}

func (s *System) scheduleKey(k string, ctx Context) tea.Cmd {
	r := ctx.Data.Schedule
	n := 0
	if r != nil {
		n = len(r.Tasks)
	}
	moveIdx(&s.schedIdx, k, n)
	switch k {
	case "s", "f5":
		return send(RefreshScheduleMsg{})
	case "enter", " ":
		if r != nil && r.Supported && n > 0 {
			s.choosing = true
			cur := r.Tasks[clampIdx(s.schedIdx, n)].Every
			s.choice = 1 // weekly suits most people
			for i, c := range scheduleChoices {
				if c.every == cur && cur != "" {
					s.choice = i
				}
			}
		}
	}
	return nil
}

func (s *System) chooseKey(k string, ctx Context) tea.Cmd {
	switch k {
	case "esc", "q":
		s.choosing = false
	case "up", "k":
		s.choice = max(s.choice-1, 0)
	case "down", "j":
		s.choice = min(s.choice+1, len(scheduleChoices)-1)
	case "enter", " ":
		s.choosing = false
		r := ctx.Data.Schedule
		if r == nil || len(r.Tasks) == 0 {
			return nil
		}
		task := r.Tasks[clampIdx(s.schedIdx, len(r.Tasks))]
		every := scheduleChoices[s.choice].every
		if every == task.Every {
			return nil
		}
		return send(ShowActionPreviewMsg{Plan: SchedulePlan(ctx, task, every), Confirm: SetScheduleMsg{Job: task.Job, Every: every}})
	}
	return nil
}

func everyText(every string) string {
	for _, c := range scheduleChoices {
		if c.every == every && every != "" {
			return c.label
		}
	}
	if every == "custom" {
		return "Set up outside ATLAS"
	}
	return "Not scheduled"
}

func (s *System) scheduleView(ctx Context, w, avail int) string {
	t := ctx.Theme
	d := ctx.Data
	r := d.Schedule
	switch {
	case !d.ScheduleAvailable:
		return components.ErrorState{Title: "Scheduling is unavailable", Summary: "ATLAS couldn't find its own program file to schedule."}.Render(t, w)
	case d.ScheduleErr != "" && r == nil:
		return components.ErrorState{Title: "Couldn't read the schedule", Details: d.ScheduleErr, ShowDetails: ctx.Advanced(), Hint: "Press s to try again."}.Render(t, w)
	case r == nil:
		return t.Muted.Render("Reading…")
	case !r.Supported:
		return components.EmptyState{Title: "Can't schedule jobs here", Message: r.Note}.Render(t, w)
	}
	s.schedIdx = clampIdx(s.schedIdx, len(r.Tasks))
	var lines []string
	selStart, selEnd := 0, 0
	for i, task := range r.Tasks {
		prefix, style := "  ", t.Body.Render
		if i == s.schedIdx {
			prefix, style = t.Accent.Render("› "), t.Accent.Bold(true).Render
			selStart = len(lines)
		}
		state := t.Subtle.Render(everyText(task.Every))
		if task.Every != "" {
			state = t.Success.Render(everyText(task.Every))
		}
		lines = append(lines, components.Truncate(prefix+style(task.Title)+"  "+state, w-4))
		var when []string
		if task.NextRun != "" {
			when = append(when, "next "+task.NextRun)
		}
		if task.LastRun != "" {
			when = append(when, "last ran "+task.LastRun)
		}
		if len(when) > 0 {
			lines = append(lines, "    "+t.Muted.Render(components.Truncate(strings.Join(when, " · "), w-8)))
		}
		if i == s.schedIdx {
			if s.choosing {
				for j, c := range scheduleChoices {
					mark := "  ○ "
					st := t.Body.Render
					if j == s.choice {
						mark, st = t.Accent.Render("  ● "), t.Accent.Bold(true).Render
					}
					lines = append(lines, "    "+mark+st(c.label))
				}
			}
			if ctx.Advanced() && task.Where != "" {
				lines = append(lines, "    "+t.Subtle.Render(components.Truncate(task.Where, w-8)))
			}
			selEnd = len(lines)
		}
	}
	lines = append(lines, "", t.Subtle.Render(components.Wrap("Jobs only look and record: what they find waits here and in the Log tab. Nothing is installed, updated or removed without you.", w-4)))
	bh := min(strings.Count(strings.Join(lines, "\n"), "\n")+3, max(avail, 3))
	return components.Box(t, "Scheduled jobs", strings.Join(windowLines(lines, selStart, max(selEnd, selStart+1), bh-2), "\n"), w, bh)
}

// SchedulePlan previews scheduling a job or removing its schedule.
func SchedulePlan(ctx Context, task core.ScheduledTask, every string) core.ActionPlan {
	windows := strings.HasPrefix(ctx.Platform, "windows")
	p := core.ActionPlan{Available: true, Reversible: "Yes: choose \"Don't run it on its own\" here."}
	if every == "" {
		p.Title = "Stop running \"" + task.Title + "\" on its own"
		p.WhatHappens = "ATLAS removes its scheduled job from the system's scheduler."
		p.WhatChanges = []string{"The job won't run by itself any more"}
		p.Why = "You can still run it any time from ATLAS."
		p.Safety = "Safe. Only ATLAS's own job is removed."
		p.Reversible = "Yes: schedule it again here."
		return p
	}
	p.Title = "Run \"" + task.Title + "\" " + strings.ToLower(everyText(every))
	p.Why = "So the information in ATLAS stays current without you starting it."
	p.WhatChanges = []string{"A scheduled job runs ATLAS " + strings.ToLower(everyText(every)) + " in the background"}
	p.Safety = "Safe. The job only looks and records; it never installs, updates or removes anything. It runs as you, without administrator rights."
	if windows {
		p.WhatHappens = "ATLAS adds a task to Task Scheduler (in an ATLAS folder) that starts \"atlas -run " + string(task.Job) + "\" around 12:37, as you. If the computer was off then, it runs soon after it's back on. A window may flash briefly when it starts."
		p.Technical = []string{"schtasks /Create /TN ATLAS\\" + string(task.Job) + " /XML (a " + every + " trigger; powershell.exe runs atlas -run " + string(task.Job) + ")"}
	} else {
		p.WhatHappens = "ATLAS adds a systemd timer for your account that runs \"atlas -run " + string(task.Job) + "\". If the computer was off, it runs soon after it's back on."
		p.Technical = []string{"~/.config/systemd/user/atlas-" + string(task.Job) + ".timer (OnCalendar=" + every + ")"}
	}
	return p
}

// SysTabName is a System tab's name (for tests).
func SysTabName(i int) string { return sysTabs[i] }
