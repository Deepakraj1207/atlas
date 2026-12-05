package tui

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/deepakraj1207/atlas/internal/config"
	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/nav"
	"github.com/deepakraj1207/atlas/internal/tui/screens"
)

type fakeSecurity struct {
	tweaks  map[string]bool
	removed []string
	checks  int
}

func (f *fakeSecurity) tw(group string) []core.Tweak {
	var out []core.Tweak
	for _, t := range []core.Tweak{
		{ID: "adid", Group: "privacy", Title: "Turn off the advertising ID", Explain: "No ad ID.", CanChange: true, Where: `HKCU\X\Enabled`},
		{ID: "speech", Group: "privacy", Title: "Turn off online speech recognition", Explain: "Voice stays here.", Note: "Locked by your organisation."},
		{ID: "tips", Group: "ads", Title: "Turn off tips and tricks", Explain: "No tips.", CanChange: true},
	} {
		if t.Group == group {
			t.Applied = f.tweaks[t.ID]
			if t.ID != "speech" {
				t.CanChange = true
			}
			out = append(out, t)
		}
	}
	return out
}

func (f *fakeSecurity) Check(context.Context) (core.SecurityReport, error) {
	f.checks++
	return core.SecurityReport{At: time.Now(),
		Checks: []core.SecurityCheck{
			{ID: "antivirus", Title: "Antivirus", State: core.CheckGood, Summary: "Microsoft Defender is on"},
			{ID: "firewall", Title: "Firewall", State: core.CheckBad, Summary: "Off for Public networks", Fix: "Open Windows Security and turn it on."},
			{ID: "encryption", Title: "Drive encryption", State: core.CheckWarn, Summary: "The system drive isn't encrypted"},
		},
		Uses:      []core.CapabilityUse{{App: "Zoom", Capability: "camera", InUse: true}, {App: "Teams", Capability: "microphone", LastUsed: time.Now().Add(-48 * time.Hour)}},
		Listeners: []core.Listener{{Proto: "TCP", Address: "0.0.0.0", Port: 3389, PID: 900, Process: "svchost.exe", Public: true}, {Proto: "TCP", Address: "127.0.0.1", Port: 5939, Process: "local.exe"}},
		Tweaks:    f.tw("privacy"),
	}, nil
}

func (f *fakeSecurity) Debloat(context.Context) (core.DebloatReport, error) {
	r := core.DebloatReport{At: time.Now(), Supported: true, Tweaks: f.tw("ads")}
	for _, a := range []core.BloatApp{
		{Name: "Solitaire Collection", Package: "sol_1", Why: "Card games with ads.", CanRemove: true},
		{Name: "Cortana", Package: "cor_1", Why: "Old assistant.", Note: "Windows marks it as part of the system."},
	} {
		gone := false
		for _, p := range f.removed {
			gone = gone || p == a.Package
		}
		if !gone {
			r.Apps = append(r.Apps, a)
		}
	}
	return r, nil
}

func (f *fakeSecurity) SetTweak(_ context.Context, t core.Tweak, apply bool) (string, error) {
	f.tweaks[t.ID] = apply
	return t.Title + ": done.", nil
}

func (f *fakeSecurity) RemoveApp(_ context.Context, a core.BloatApp) (string, error) {
	f.removed = append(f.removed, a.Package)
	return "Removed " + a.Name + ".", nil
}

type fakeDrivers struct{ opened, devmgr int }

func (f *fakeDrivers) Drivers(context.Context) (core.DriverReport, error) {
	return core.DriverReport{At: time.Now(), Unplugged: 2,
		Drivers: []core.Driver{
			{Device: "Intel UHD Graphics", Class: "Display", Provider: "Intel", Version: "31.0.101", Date: "2024-05-01", Signed: true, File: "oem12.inf"},
			{Device: "Realtek Audio", Class: "Sound", Provider: "Realtek", Version: "6.0.9", Signed: true},
		},
		Problems: []core.DeviceProblem{{Device: "Fingerprint reader", Class: "Biometric", Code: 28, Problem: "Its driver isn't installed", Fix: "Look for an optional driver update."}},
	}, nil
}

func (f *fakeDrivers) CheckUpdates(context.Context) (core.DriverUpdates, error) {
	return core.DriverUpdates{Source: "Windows Update", HowToInstall: "Install them from Optional updates.",
		Updates: []core.DriverUpdate{{Title: "Intel - Display - 31.0.200", Date: "2025-01-01"}}}, nil
}
func (f *fakeDrivers) OpenInstaller() error     { f.opened++; return nil }
func (f *fakeDrivers) OpenDeviceManager() error { f.devmgr++; return nil }

type fakeBench struct {
	runs    []core.BenchRun
	stressd []time.Duration
}

func (f *fakeBench) Run(_ context.Context, progress func(core.BenchProgress)) (core.BenchRun, error) {
	progress(core.BenchProgress{Step: 1, Steps: 2, Title: "Processor, one thread"})
	r := core.BenchRun{At: time.Now(), Score: 1234, Threads: 8, Results: []core.BenchResult{
		{Kind: core.BenchCPUSingle, Title: "Processor, one thread", Value: 1800, Unit: "MB/s", Score: 1200},
		{Kind: core.BenchDisk, Title: "Drive, large files", Err: "skipped: the drive is nearly full"},
	}}
	f.runs = append([]core.BenchRun{r}, f.runs...)
	return r, nil
}
func (f *fakeBench) History(context.Context) ([]core.BenchRun, error) { return f.runs, nil }
func (f *fakeBench) Stress(_ context.Context, d time.Duration) error {
	f.stressd = append(f.stressd, d)
	return nil
}

type fakeDevices struct{ tones []string }

func (f *fakeDevices) Devices(context.Context) ([]core.Device, error) {
	return []core.Device{{Kind: "screen", Name: "Built-in screen", Status: "Working", OK: true}, {Kind: "camera", Name: "Integrated Camera", Status: "Not working"}}, nil
}
func (f *fakeDevices) PlayTone(_ context.Context, ch string) error {
	f.tones = append(f.tones, ch)
	return nil
}
func (f *fakeDevices) OpenCamera() error { return nil }

type fakeSchedule struct{ every map[core.ScheduleJob]string }

func (f *fakeSchedule) List(context.Context) (core.ScheduleReport, error) {
	r := core.ScheduleReport{Supported: true}
	for _, j := range []core.ScheduleJob{core.JobScan, core.JobUpdates, core.JobTidy} {
		t := core.ScheduledTask{Job: j, Title: map[core.ScheduleJob]string{core.JobScan: "Look for installed software", core.JobUpdates: "Check for updates", core.JobTidy: "Look for things to tidy"}[j], Every: f.every[j]}
		if t.Every != "" {
			t.NextRun = "2026-12-06 12:37"
		}
		r.Tasks = append(r.Tasks, t)
	}
	return r, nil
}

func (f *fakeSchedule) Set(_ context.Context, j core.ScheduleJob, every string) (string, error) {
	f.every[j] = every
	return "Scheduled.", nil
}

type fakes struct {
	sec   *fakeSecurity
	drv   *fakeDrivers
	bench *fakeBench
	devs  *fakeDevices
	sched *fakeSchedule
}

func bootMore(t *testing.T) (Model, fakes) {
	t.Helper()
	f := fakes{&fakeSecurity{tweaks: map[string]bool{}}, &fakeDrivers{}, &fakeBench{}, &fakeDevices{}, &fakeSchedule{every: map[core.ScheduleJob]string{}}}
	m := New(Options{ConfigResult: config.Load(filepath.Join(t.TempDir(), "c.yaml")), Monitor: &fakeMonitor{},
		Security: f.sec, Drivers: f.drv, Bench: f.bench, Devices: f.devs, Schedule: f.sched})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	return drain(t, next.(Model), m.Init()), f
}

// confirm presses Enter on a read-only preview if one opened.
func confirm(t *testing.T, m Model) Model {
	t.Helper()
	if m.PreviewOpen() {
		return press(t, m, "enter")
	}
	return m
}

func mustShow(t *testing.T, v string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(v, w) {
			t.Errorf("missing %q:\n%s", w, v)
		}
	}
}

func TestSecuritySection(t *testing.T) {
	m, f := bootMore(t)
	if f.sec.checks != 0 {
		t.Fatal("checks ran before the section was opened")
	}
	m = press(t, m, "=")
	if m.Section() != nav.Security || f.sec.checks != 1 {
		t.Fatalf("= should open Security and check once: %v %d", m.Section(), f.sec.checks)
	}
	mustShow(t, m.View(), "[Security]", "1 fine · 1 to look at · 1 problem", "✓ Antivirus", "Microsoft Defender is on", "✗ Firewall",
		"Camera, microphone and location", "Zoom", "in use now", "Teams", "Open to other computers", "port 3389 (Remote Desktop)", "svchost.exe")
	if strings.Contains(m.View(), "local.exe") {
		t.Error("Simple mode shows only what other computers can reach")
	}
	m = press(t, m, "down")
	mustShow(t, m.View(), "Open Windows Security and turn it on.")

	// Privacy: apply a setting, then undo it.
	m = press(t, m, "right")
	mustShow(t, m.View(), "[Privacy]", "Privacy settings (0 of 2 done)", "› ○ Turn off the advertising ID", "Space turns it on")
	m = press(t, m, " ")
	if !m.PreviewOpen() {
		t.Fatal("no preview for a privacy setting")
	}
	m = press(t, m, "enter")
	if !f.sec.tweaks["adid"] {
		t.Fatal("setting not applied")
	}
	mustShow(t, m.View(), "(1 of 2 done)", "● Turn off the advertising ID", "Space puts it back")
	m = press(t, m, " ")
	m = press(t, m, "enter")
	if f.sec.tweaks["adid"] {
		t.Error("undo didn't reach the service")
	}
	// A locked setting explains itself instead of opening a preview.
	m = press(t, m, "down")
	m = press(t, m, " ")
	if m.PreviewOpen() || !strings.Contains(m.Status().Text, "Locked by your organisation") {
		t.Errorf("locked setting: preview %v status %q", m.PreviewOpen(), m.Status().Text)
	}

	// Debloat: removing an app needs r, not Enter.
	m = press(t, m, "right")
	mustShow(t, m.View(), "[Debloat]", "Adverts and suggestions", "Turn off tips and tricks", "Preinstalled apps (2 found)", "Solitaire Collection", "Card games with ads.")
	m = press(t, m, "down")
	m = press(t, m, "enter")
	if !m.PreviewOpen() {
		t.Fatal("no removal preview")
	}
	m = press(t, m, "enter")
	if len(f.sec.removed) != 0 || !m.PreviewOpen() {
		t.Fatal("Enter confirmed a removal")
	}
	m = press(t, m, "r")
	if len(f.sec.removed) != 1 || f.sec.removed[0] != "sol_1" {
		t.Fatalf("removed %v", f.sec.removed)
	}
	if d := m.Data().Debloat; len(d.Apps) != 1 || !strings.Contains(m.View(), "Preinstalled apps (1 found)") {
		t.Errorf("list not refreshed:\n%s", m.View())
	}
	// Cortana can't be removed: no preview.
	m = press(t, m, "enter")
	if m.PreviewOpen() {
		t.Error("preview for an app that can't be removed")
	}
}

func sysTab(t *testing.T, m Model, tab int) Model {
	t.Helper()
	m = press(t, m, "-")
	for sys(m).Tab() != tab {
		m = press(t, m, "right")
	}
	return m
}

func TestSystemDrivers(t *testing.T) {
	m, f := bootMore(t)
	m = sysTab(t, m, 3)
	mustShow(t, m.View(), "[Drivers]", "2 drivers · 1 device needs attention", "Needs attention", "Fingerprint reader", "Its driver isn't installed",
		"2 devices remembered from before", "Display", "› Intel UHD Graphics", "Made by Intel · dated 2024-05-01")
	m = press(t, m, "u")
	m = confirm(t, m)
	mustShow(t, m.View(), "Newer drivers from Windows Update (1)", "Intel - Display - 31.0.200")
	m = press(t, m, "i")
	if f.drv.opened != 1 {
		t.Error("i didn't open the installer")
	}
}

func TestSystemBenchmark(t *testing.T) {
	m, f := bootMore(t)
	m = sysTab(t, m, 4)
	mustShow(t, m.View(), "[Benchmark]", "512 MB", "Press Enter to run it")
	m = press(t, m, "enter")
	m = confirm(t, m)
	mustShow(t, m.View(), "Latest result", "Processor, one thread", "1200", "1,800 MB/s", "skipped: the drive is nearly full", "Overall score: 1234")
	if !strings.Contains(m.Status().Text, "score 1234") {
		t.Errorf("status %q", m.Status().Text)
	}
	m = press(t, m, "p")
	if !m.PreviewOpen() {
		t.Fatal("the stress test needs a preview: it makes the computer hot")
	}
	m = press(t, m, "enter")
	if len(f.bench.stressd) != 1 || f.bench.stressd[0] != screens.StressLength {
		t.Fatalf("stress %v", f.bench.stressd)
	}
	if m.Data().Stress != nil || !strings.Contains(m.Status().Text, "Stress test finished") {
		t.Errorf("stress state %v, status %q", m.Data().Stress, m.Status().Text)
	}
}

func TestStressBoxWhileRunning(t *testing.T) {
	m, _ := bootMore(t)
	m = sysTab(t, m, 4)
	m.data.Stress = &screens.StressView{Started: time.Now().Add(-90 * time.Second), Duration: screens.StressLength}
	stopped := false
	m.more.stressCancel = func() { stopped = true }
	m = drain(t, m, func() tea.Msg { return liveTickMsg{} })
	mustShow(t, m.View(), "Stress test", "Running for 2 min", "Processor", "Heat", "55 °C, the hottest sensor")
	m = press(t, m, "x")
	if !m.Data().Stress.Stopping || !stopped {
		t.Error("x should stop the stress test")
	}
}

func TestSystemDevices(t *testing.T) {
	m, f := bootMore(t)
	m = sysTab(t, m, 5)
	mustShow(t, m.View(), "[Devices]", "Keyboard", "Screen colours", "Built-in screen", "Integrated Camera", "Not working")

	// Keyboard test: every key goes to the test, even section shortcuts.
	m = press(t, m, "enter")
	for _, k := range []string{"a", "Q", "1", "!", "-"} {
		m = press(t, m, k)
	}
	if m.Section() != nav.System || sys(m).TestRunning() != "keys" {
		t.Fatal("keys leaked out of the keyboard test")
	}
	mustShow(t, m.View(), "Keyboard test", "[A]", "[Q]", "[Shift]", "[1]", "[-]", "Last key: -", "5 of 77 keys heard")
	m = press(t, m, "esc")
	if sys(m).TestRunning() != "" {
		t.Fatal("esc didn't finish the test")
	}

	// Mouse test.
	m = press(t, m, "down")
	m = press(t, m, "enter")
	for range 3 {
		next, _ := m.Update(tea.MouseMsg{X: 5, Y: 7, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
		m = next.(Model)
	}
	next, _ := m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonWheelDown})
	m = next.(Model)
	mustShow(t, m.View(), "Mouse test", "[Left ×3]", "[Scroll down ×1]", "Clicks per second: 3 now, best 3")
	m = press(t, m, "esc")

	// Screen colours fill the whole terminal.
	m = press(t, m, "down")
	m = press(t, m, "enter")
	lines := strings.Split(m.View(), "\n")
	if len(lines) != 40 || !strings.Contains(lines[0], "White (1 of 6)") {
		t.Fatalf("colour test: %d lines, first %q", len(lines), lines[0])
	}
	m = press(t, m, " ")
	if !strings.Contains(m.View(), "Black (2 of 6)") {
		t.Error("space didn't move to the next colour")
	}
	m = press(t, m, "c")
	if strings.Contains(m.View(), "Black") {
		t.Error("c didn't hide the caption")
	}
	m = press(t, m, "esc")
	if strings.Count(m.View(), "\n") >= 39 && !strings.Contains(m.View(), "[Devices]") {
		t.Error("esc didn't leave the colour test")
	}

	// Sound.
	m = press(t, m, "down")
	m = press(t, m, "enter")
	if len(f.devs.tones) != 1 || f.devs.tones[0] != "left" || !strings.Contains(m.Status().Text, "Played the tone") {
		t.Errorf("tones %v status %q", f.devs.tones, m.Status().Text)
	}
}

func TestSystemSchedule(t *testing.T) {
	m, f := bootMore(t)
	m = sysTab(t, m, 6)
	mustShow(t, m.View(), "[Schedule]", "Look for installed software", "Not scheduled", "removed without you")
	m = press(t, m, "down")
	m = press(t, m, "enter")
	mustShow(t, m.View(), "● Every week", "Every month")
	// The chooser takes the keys: "-" doesn't leave the section.
	m = press(t, m, "-")
	if m.Section() != nav.System {
		t.Fatal("chooser let a shortcut through")
	}
	m = press(t, m, "enter")
	if !m.PreviewOpen() {
		t.Fatal("no preview for scheduling")
	}
	m = press(t, m, "enter")
	if f.sched.every[core.JobUpdates] != "weekly" {
		t.Fatalf("schedule %v", f.sched.every)
	}
	mustShow(t, m.View(), "Every week", "next 2026-12-06 12:37")
}

func TestMoreFitsEverySize(t *testing.T) {
	m, _ := bootMore(t)
	check := func(name string, m Model) {
		for _, sz := range [][2]int{{60, 20}, {80, 24}, {100, 30}, {160, 45}} {
			next, _ := m.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
			v := next.(Model).View()
			lines := strings.Split(v, "\n")
			if len(lines) > sz[1] {
				t.Errorf("%s at %dx%d: %d lines", name, sz[0], sz[1], len(lines))
			}
			for i, l := range lines {
				if w := lipgloss.Width(l); w > sz[0] {
					t.Errorf("%s at %dx%d line %d is %d wide: %q", name, sz[0], sz[1], i, w, l)
				}
			}
		}
	}
	m = sysTab(t, m, 3)
	m = press(t, m, "u")
	m = confirm(t, m)
	for tab := 3; tab <= 6; tab++ {
		check(screens.SysTabName(tab), m)
		if tab == 4 {
			m = press(t, m, "enter")
			m = confirm(t, m)
			check("Benchmark result", m)
		}
		if tab == 5 {
			m = press(t, m, "enter")
			check("Keyboard test", m)
			m = press(t, m, "esc")
		}
		m = press(t, m, "right")
	}
	m = press(t, m, "=")
	for tab := range 3 {
		check("Security tab "+string(rune('0'+tab)), m)
		m = press(t, m, "right")
	}
	m = press(t, m, "m") // Advanced mode shows more
	for tab := range 3 {
		check("Advanced security tab "+string(rune('0'+tab)), m)
		m = press(t, m, "right")
	}
}

func TestMoreWithoutServices(t *testing.T) {
	m := New(Options{ConfigResult: config.Load(filepath.Join(t.TempDir(), "c.yaml"))})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = drain(t, next.(Model), m.Init())
	m = press(t, m, "=")
	mustShow(t, m.View(), "Security checks are unavailable")
	m = sysTab(t, m, 3)
	mustShow(t, m.View(), "Drivers are unavailable")
	m = press(t, m, "right")
	mustShow(t, m.View(), "Benchmarks are unavailable")
	m = press(t, m, "right")
	mustShow(t, m.View(), "Devices can't be listed here")
	m = press(t, m, "right")
	mustShow(t, m.View(), "Scheduling is unavailable")
}
