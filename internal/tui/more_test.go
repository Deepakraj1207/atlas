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
	audits  int
	off     map[string]bool
}

func (f *fakeSecurity) tw(group string) []core.Tweak {
	var out []core.Tweak
	for _, t := range []core.Tweak{
		{ID: "adid", Group: "privacy", Section: "Ads and promotions", Title: "Advertising ID", Explain: "Apps get an ID for ads.", CanChange: true, Where: `HKCU\X\Enabled`,
			Tracking: true, Recommend: true, Weight: 2},
		{ID: "speech", Group: "privacy", Section: "Speech, inking and typing", Title: "Online speech recognition", Explain: "Your voice is sent away.",
			Note: "Your organization manages this setting.", Tracking: true, Recommend: true, Weight: 1},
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

func (f *fakeSecurity) Autostarts(context.Context) (core.AutostartReport, error) {
	f.audits++
	return core.AutostartReport{At: time.Now(), HooksOK: true, Items: []core.Autostart{
		{ID: "task|\\Updater", Kind: "task", Name: "Updater", Where: `\Updater`, Trigger: "At sign-in", Risk: core.RiskHigh, Enabled: !f.off["task|\\Updater"],
			Why: []string{"Not digitally signed", "Runs from a temporary folder"}, Command: `C:\Temp\up.exe`, CanToggle: true},
		{ID: "ext|x", Kind: "ext", Name: "Coupon Helper", Where: "Google Chrome", Trigger: "When Google Chrome is open", Risk: core.RiskMedium, Enabled: true,
			Note: "Remove or turn it off in Google Chrome's extensions page."},
		{ID: "svc|y", Kind: "service", Name: "Printer helper", Trigger: "At startup", Risk: core.RiskLow, Enabled: true, Publisher: "HP"},
	}}, nil
}

func (f *fakeSecurity) SetAutostart(_ context.Context, a core.Autostart, on bool) (string, error) {
	f.off[a.ID] = !on
	return "done", nil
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
	f := fakes{&fakeSecurity{tweaks: map[string]bool{}, off: map[string]bool{}}, &fakeDrivers{}, &fakeBench{}, &fakeDevices{}, &fakeSchedule{every: map[core.ScheduleJob]string{}}}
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
	if f.sec.checks != 0 || f.sec.audits != 0 {
		t.Fatal("checks ran before the section was opened")
	}
	m = press(t, m, "9")
	if m.Section() != nav.PrivacySecurity || f.sec.checks != 1 || f.sec.audits != 1 {
		t.Fatalf("9 should open Privacy & Security's overview and check once: %v %d %d", m.Section(), f.sec.checks, f.sec.audits)
	}
	// Overview: the score (100 - 15 firewall - 8 suspicious - 6 encryption
	// - 2 advertising ID - 1 extension), most serious first.
	mustShow(t, m.View(), "Privacy & Security", "[Overview]", " 68  Some things need your attention", "Protection level, out of 100",
		"1 fix can be applied safely", "What ATLAS found", "› ✗ Firewall", "Protection", "1 thing starts by itself and looks suspicious",
		"Auto-starts", "Windows shares more than it needs: 1 setting", "checks passed  (p shows them)")
	m = press(t, m, "p")
	mustShow(t, m.View(), "✓ Antivirus: Microsoft Defender is on")
	// Enter opens the finding's tab.
	m = press(t, m, "enter")
	mustShow(t, m.View(), "[Protection]", "1 fine · 1 to look at · 1 problem", "✓ Antivirus", "Microsoft Defender is on", "✗ Firewall")
	m = press(t, m, "down")
	mustShow(t, m.View(), "Open Windows Security and turn it on.")
	m = press(t, m, "left")
	mustShow(t, m.View(), "[App permissions]", "Camera, microphone and location", "Zoom", "in use now", "Teams")
	m = press(t, m, "right")
	m = press(t, m, "right")
	mustShow(t, m.View(), "[Network]", "Open to other computers", "port 3389 (Remote Desktop)", "svchost.exe")
	if strings.Contains(m.View(), "local.exe") {
		t.Error("Simple mode shows only what other computers can reach")
	}
	if f.sec.checks != 1 {
		t.Errorf("the tabs share one check, ran %d", f.sec.checks)
	}

	// Tracking: turn a Windows feature off, then back on.
	m = press(t, m, "right")
	mustShow(t, m.View(), "[Tracking]", "sharing more than needed", "Ads and promotions", "› Advertising ID", "On  · recommended off",
		"Apps get an ID for ads.", "Space turns it off", "Speech, inking and typing", "managed by your organization")
	m = press(t, m, " ")
	if !m.PreviewOpen() || !strings.Contains(m.View(), "Turn off: Advertising ID") {
		t.Fatalf("no preview for a privacy setting:\n%s", m.View())
	}
	m = press(t, m, "enter")
	if !f.sec.tweaks["adid"] {
		t.Fatal("setting not applied")
	}
	mustShow(t, m.View(), "Windows shares only what it needs", "Off", "Space turns it back on")
	m = press(t, m, " ")
	m = press(t, m, "enter")
	if f.sec.tweaks["adid"] {
		t.Error("turning it back on didn't reach the service")
	}
	// A managed setting explains itself instead of opening a preview.
	m = press(t, m, "down")
	m = press(t, m, " ")
	if m.PreviewOpen() || !strings.Contains(m.Status().Text, "Your organization manages this setting") {
		t.Errorf("locked setting: preview %v status %q", m.PreviewOpen(), m.Status().Text)
	}

	// Auto-starts: risk, reasons, and turning a task off and on.
	m = press(t, m, "right")
	mustShow(t, m.View(), "[Auto-starts]", "3 items", "1 suspicious", "1 worth a look", "› ✗ Updater", "Scheduled task",
		"Not digitally signed. Runs from a temporary folder.", "Space turns it off", "! Coupon Helper", "✓ Printer helper")
	m = press(t, m, " ")
	if !m.PreviewOpen() || !strings.Contains(m.View(), "Turn off: Updater") {
		t.Fatalf("no preview:\n%s", m.View())
	}
	m = press(t, m, "enter")
	if !f.sec.off["task|\\Updater"] || f.sec.audits != 2 {
		t.Fatalf("task not turned off or list not refreshed: %v %d", f.sec.off, f.sec.audits)
	}
	mustShow(t, m.View(), "· off", "Space turns it back on")
	m = press(t, m, "v")
	if strings.Contains(m.View(), "Printer helper") {
		t.Error("v should hide what has nothing odd about it")
	}
	m = press(t, m, "down")
	m = press(t, m, " ")
	if m.PreviewOpen() || !strings.Contains(m.Status().Text, "extensions page") {
		t.Errorf("an extension can't be changed here: preview %v status %q", m.PreviewOpen(), m.Status().Text)
	}

	// Fix what is safe, from the overview: a preview, then every setting.
	m = open(t, m, nav.PrivacySecurity, "Overview")
	m = press(t, m, "f")
	if !m.PreviewOpen() || !strings.Contains(m.View(), "Fix what is safe (1)") || !strings.Contains(m.View(), "Turn off: Advertising ID") {
		t.Fatalf("no fix preview:\n%s", m.View())
	}
	m = press(t, m, "enter")
	if !f.sec.tweaks["adid"] || !strings.Contains(m.Status().Text, "Turned off 1 settings") {
		t.Errorf("fix didn't apply: %v %q", f.sec.tweaks, m.Status().Text)
	}

	// Debloat, in Super Optimizer: removing an app needs r, not Enter.
	m = open(t, m, nav.SuperOptimizer, "Debloat")
	mustShow(t, m.View(), "Super Optimizer", "[Debloat]", "Adverts and suggestions", "Turn off tips and tricks", "Preinstalled apps (2 found)", "Solitaire Collection", "Card games with ads.")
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

func TestSystemDrivers(t *testing.T) {
	m, f := bootMore(t)
	m = open(t, m, nav.DriverUpdater, "All drivers")
	mustShow(t, m.View(), "Driver Updater", "[All drivers]", "2 drivers · 1 device needs attention", "Needs attention", "Fingerprint reader", "Its driver isn't installed",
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
	m = open(t, m, nav.BenchmarkTesting, "Overview")
	mustShow(t, m.View(), "Benchmark Testing", "[Overview]", "512 MB", "Press Enter to run it")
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
	m = open(t, m, nav.BenchmarkTesting, "Overview")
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
	m = open(t, m, nav.DeviceTester, "Keyboard")
	mustShow(t, m.View(), "Device Tester", "[Keyboard]", "Screen", "Speakers", "Camera", "Mouse", "Press every key")

	// Keyboard test: every key goes to the test, even module shortcuts and
	// the arrows that switch tabs.
	m = press(t, m, "enter")
	for _, k := range []string{"a", "Q", "1", "!", "-"} {
		m = press(t, m, k)
	}
	mustShow(t, m.View(), "Keyboard test", "[A]", "[Q]", "[Shift]", "[1]", "[-]", "Last key: -", "5 of 77 keys heard")
	m = press(t, m, "right")
	if m.Section() != nav.DeviceTester || sys(m).TestRunning() != "keys" || m.Screen(nav.DeviceTester).(*screens.Module).TabName() != "Keyboard" {
		t.Fatal("keys leaked out of the keyboard test")
	}
	m = press(t, m, "esc")
	if sys(m).TestRunning() != "" {
		t.Fatal("esc didn't finish the test")
	}

	// Screen colours fill the whole terminal.
	m = press(t, m, "right")
	mustShow(t, m.View(), "[Screen]", "Screen colours", "Built-in screen")
	if strings.Contains(m.View(), "Integrated Camera") {
		t.Error("the Screen tab lists only screens")
	}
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
	if !strings.Contains(m.View(), "[Screen]") {
		t.Error("esc didn't leave the colour test")
	}

	// Sound.
	m = press(t, m, "right")
	mustShow(t, m.View(), "[Speakers]", "Sound: left speaker", "Sound: both speakers")
	m = press(t, m, "enter")
	if len(f.devs.tones) != 1 || f.devs.tones[0] != "left" || !strings.Contains(m.Status().Text, "Played the tone") {
		t.Errorf("tones %v status %q", f.devs.tones, m.Status().Text)
	}

	m = press(t, m, "right")
	mustShow(t, m.View(), "[Camera]", "Integrated Camera", "Not working")

	// Mouse test.
	m = press(t, m, "right")
	mustShow(t, m.View(), "[Mouse]")
	m = press(t, m, "enter")
	for range 3 {
		next, _ := m.Update(tea.MouseMsg{X: 5, Y: 7, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
		m = next.(Model)
	}
	next, _ := m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonWheelDown})
	m = next.(Model)
	mustShow(t, m.View(), "Mouse test", "[Left ×3]", "[Scroll down ×1]", "Clicks per second: 3 now, best 3")
	m = press(t, m, "esc")
	if sys(m).TestRunning() != "" {
		t.Error("esc didn't finish the mouse test")
	}
}

func TestSystemSchedule(t *testing.T) {
	m, f := bootMore(t)
	m = open(t, m, nav.ScheduledTasks, "Routines")
	mustShow(t, m.View(), "Scheduled Tasks", "[Routines]", "Look for installed software", "Not scheduled", "removed without you")
	m = press(t, m, "down")
	m = press(t, m, "enter")
	mustShow(t, m.View(), "● Every week", "Every month")
	// The chooser takes the keys: "-" doesn't leave the module.
	m = press(t, m, "-")
	if m.Section() != nav.ScheduledTasks {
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
	m = open(t, m, nav.DriverUpdater, "All drivers")
	m = press(t, m, "u")
	m = confirm(t, m)
	check("Drivers", m)
	m = open(t, m, nav.BenchmarkTesting, "Overview")
	check("Benchmark", m)
	m = press(t, m, "enter")
	m = confirm(t, m)
	check("Benchmark result", m)
	m = open(t, m, nav.DeviceTester, "Keyboard")
	for _, tab := range m.Screen(nav.DeviceTester).(*screens.Module).Tabs() {
		m = open(t, m, nav.DeviceTester, tab)
		check("Device Tester "+tab, m)
	}
	m = open(t, m, nav.DeviceTester, "Keyboard")
	m = press(t, m, "enter")
	check("Keyboard test", m)
	m = press(t, m, "esc")
	m = open(t, m, nav.ScheduledTasks, "Routines")
	check("Routines", m)
	for _, mode := range []string{"Simple", "Advanced"} {
		for _, tab := range m.Screen(nav.PrivacySecurity).(*screens.Module).Tabs() {
			m = open(t, m, nav.PrivacySecurity, tab)
			check(mode+" "+tab, m)
		}
		m = open(t, m, nav.SuperOptimizer, "Debloat")
		check(mode+" Debloat", m)
		m = press(t, m, "m") // Advanced mode shows more
	}
}

func TestMoreWithoutServices(t *testing.T) {
	m := New(Options{ConfigResult: config.Load(filepath.Join(t.TempDir(), "c.yaml"))})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = drain(t, next.(Model), m.Init())
	m = press(t, m, "9")
	mustShow(t, m.View(), "Security checks are unavailable")
	m = open(t, m, nav.DriverUpdater, "All drivers")
	mustShow(t, m.View(), "Drivers are unavailable")
	m = open(t, m, nav.BenchmarkTesting, "Overview")
	mustShow(t, m.View(), "Benchmarks are unavailable")
	m = open(t, m, nav.DeviceTester, "Camera")
	mustShow(t, m.View(), "Devices can't be listed here")
	m = open(t, m, nav.ScheduledTasks, "Routines")
	mustShow(t, m.View(), "Scheduling is unavailable")
}
