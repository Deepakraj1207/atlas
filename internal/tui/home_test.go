package tui

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/deepakraj1207/atlas/internal/config"
	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/nav"
	"github.com/deepakraj1207/atlas/internal/tui/screens"
)

type fakePC struct {
	mu      sync.Mutex
	cached  *core.PCInfo
	pc      core.PCInfo
	reads   int
	health  core.PCHealth
	pending map[string]core.PendingEntry
	saved   map[string]core.PendingEntry
}

func newFakePC() *fakePC {
	n412, n156, n400 := 412, 156, 400
	no := true
	at := time.Now().Add(-3 * 24 * time.Hour)
	return &fakePC{
		pc: core.PCInfo{Model: "Lenovo IdeaPad Pro 5", Code: "82XV", Type: "laptop", TypeName: "Laptop", OS: "Windows 11 Home 24H2", BIOS: "LPCN40WW",
			Components: []core.PCComponent{
				{ID: "cpu", Name: "Processor", Title: "AMD Ryzen 7 7840HS", Rows: [][2]string{{"Cores", "8"}, {"Threads", "16"}}},
				{ID: "gpu", Name: "Graphics", Title: "NVIDIA GeForce RTX 4050 Laptop GPU", Rows: [][2]string{{"Memory", "6 GB"}}},
				{ID: "ram", Name: "Memory", Title: "16 GB LPDDR5", Slots: 2, Modules: 2},
				{ID: "ssd", Name: "Storage", Title: "SKHynix HFS001TEJ4X112N 1 TB", Bar: .6},
				{ID: "display", Name: "Displays", Title: "1 display", Rows: [][2]string{{"Internal", "CSOT 14\""}}, Monitors: []core.PCMonitor{{Vendor: "CSOT", Inches: 14, Internal: true}}},
				{ID: "battery", Name: "Battery", Title: "80%"},
				{ID: "wifi", Name: "Network", Title: "MediaTek Wi-Fi 6E MT7922", Rows: [][2]string{{"Link", "1.2 Gbps"}}},
				{ID: "audio", Name: "Audio", Title: "Realtek(R) Audio", Rows: [][2]string{{"Others", "NVIDIA High Definition Audio"}}},
				{ID: "sys", Name: "System", Title: "Windows 11 Home 24H2", Rows: [][2]string{{"Build", "26100.2605"}}},
			},
			Facts: core.PCFacts{Drivers: &n412, Programs: &n156, FreeC: &n400}, At: time.Now()},
		health:  core.PCHealth{Known: true, Defender: &no, Antivirus: []string{"Windows Defender"}, RestoreAccess: false},
		pending: map[string]core.PendingEntry{"drivers": {N: 2, At: at}},
		saved:   map[string]core.PendingEntry{},
	}
}

func (f *fakePC) Cached() (core.PCInfo, bool) {
	if f.cached == nil {
		return core.PCInfo{}, false
	}
	return *f.cached, true
}
func (f *fakePC) Read(context.Context) (core.PCInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads++
	return f.pc, nil
}
func (f *fakePC) Health(context.Context) (core.PCHealth, error) { return f.health, nil }
func (f *fakePC) Pending() map[string]core.PendingEntry {
	out := map[string]core.PendingEntry{}
	for k, v := range f.pending {
		out[k] = v
	}
	return out
}
func (f *fakePC) SetPending(k string, e core.PendingEntry) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.saved[k] = e
	return nil
}

func bootHome(t *testing.T, f *fakePC, w, h int) Model {
	t.Helper()
	homeRefreshAfter, homeStaleEvery = 0, 0
	m := New(Options{ConfigResult: config.Load(filepath.Join(t.TempDir(), "c.yaml")), Monitor: &fakeMonitor{}, PCInfo: f})
	next, c := m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	m = drain(t, next.(Model), tea.Batch(c, m.Init()))
	return drain(t, m, func() tea.Msg { return liveTickMsg{} }) // a second, warm reading
}

func homeView(m Model) string {
	ctx := m.ctx()
	ctx.Layout.ContentHeight = 10000
	return m.screens[nav.Home].View(ctx)
}

func TestHomeShowsThePC(t *testing.T) {
	f := newFakePC()
	m := bootHome(t, f, 160, 48)
	if f.reads != 1 {
		t.Fatalf("with nothing saved, the PC is measured once at start (reads=%d)", f.reads)
	}
	v := homeView(m)
	mustShow(t, v, "Lenovo IdeaPad Pro 5", "Laptop, model 82XV. Windows 11 Home 24H2.", "412 drivers", "156 programs", "400 GB free",
		"Right now", "Processor", "42%", "8.0 of 16 GB", "16.8 Mb/s down", "Battery", "64%",
		"Components", "9 components", "GeForce RTX 4050 Laptop", "SKHynix HFS001TEJ4X112N, 1 TB", "14\" laptop screen", "Wi-Fi 6E", "Realtek Audio", "Up 2 d 2 h",
		"To review", "2 driver updates available", "checked 3 days ago", "Check for updates", "Scan what can be cleaned", "not checked yet",
		"System health: good", "No device errors", "Defender on", "needs administrator", "normal, CPU 55",
		"Coming up", "No routines yet.", "Create one")
	// The whole page fits the terminal, line by line.
	for _, size := range [][2]int{{80, 24}, {100, 30}, {120, 36}, {160, 48}, {60, 20}} {
		next, _ := m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		for i, line := range strings.Split(next.(Model).View(), "\n") {
			if w := lipgloss.Width(line); w > size[0] {
				t.Errorf("%dx%d line %d is %d wide: %q", size[0], size[1], i, w, line)
			}
		}
	}
}

func TestHomeUsesTheSavedPCAndKnowsWhatIsUnknown(t *testing.T) {
	f := newFakePC()
	saved := f.pc
	saved.Model = "Saved PC"
	saved.Facts = core.PCFacts{}
	f.cached = &saved
	f.health = core.PCHealth{}
	m := bootHome(t, f, 160, 48)
	if f.reads != 0 {
		t.Errorf("a saved copy is shown at once and measured again later (reads=%d)", f.reads)
	}
	v := homeView(m)
	mustShow(t, v, "Saved PC", "— drivers", "— programs", "System health", "Only checked on Windows")
	m = drain(t, m, func() tea.Msg { return homeRefreshMsg{} })
	if f.reads != 0 {
		t.Error("a fresh saved copy isn't measured again")
	}
	saved.At = time.Now().Add(-time.Hour)
	f.cached = &saved
	m.data.Home.PC = &saved
	m = drain(t, m, func() tea.Msg { return homeRefreshMsg{} })
	if f.reads != 1 || !strings.Contains(homeView(m), "Lenovo IdeaPad Pro 5") {
		t.Errorf("an hour-old copy is measured again (reads=%d)", f.reads)
	}
}

func TestHomeOpensComponentsAndModules(t *testing.T) {
	f := newFakePC()
	m := bootHome(t, f, 160, 48)
	m = press(t, m, "down")
	m = press(t, m, "enter")
	home := m.Screen(nav.Home).(*screens.Home)
	if home.Sheet() != "gpu" {
		t.Fatalf("Enter on the Graphics row opens its card, got %q", home.Sheet())
	}
	mustShow(t, m.View(), "NVIDIA GeForce RTX 4050 Laptop GPU", "Memory", "6 GB", "Check for a new driver", "View in Live Monitor")
	m = press(t, m, "esc")
	if home.Sheet() != "" || m.Section() != nav.Home {
		t.Fatal("esc closes the card and stays on Home")
	}
	m = press(t, m, "right") // Components
	m = press(t, m, "down")  // Processor
	m = press(t, m, "enter")
	mustShow(t, m.View(), "AMD Ryzen 7 7840HS", "42", "% usage", "Busy threads", "1 of 2", "What is using it")
	m = press(t, m, "down")
	m = press(t, m, "enter")
	if m.Section() != nav.LiveMonitor || !strings.Contains(m.View(), "[Processes]") {
		t.Fatalf("the card's second action opens Live Monitor › Processes:\n%s", m.View())
	}
	m = press(t, m, "1")
	m = press(t, m, "right") // the right column
	m = press(t, m, "enter")
	if m.Section() != nav.DriverUpdater || !strings.Contains(m.View(), "[Updates]") {
		t.Fatalf("the drivers row opens Driver Updater › Updates:\n%s", m.View())
	}
	m = press(t, m, "1")
	for range 3 {
		m = press(t, m, "down")
	}
	m = press(t, m, "enter")
	if m.Section() != nav.LiveMonitor || !strings.Contains(m.View(), "[Health]") {
		t.Fatalf("the health card opens Live Monitor › Health:\n%s", m.View())
	}
}

func TestHomeKeepsTheFiguresWhenModulesCheck(t *testing.T) {
	f := newFakePC()
	m := bootHome(t, f, 160, 48)
	at := time.Now()
	m.data.Junk = &core.JunkScan{At: at, Items: []core.JunkCategory{{ID: "temp", Size: 1_200_000_000, Default: true}, {ID: "logs", Size: 900_000_000}, {ID: "cache", Size: 300_000_000, Default: true}}}
	m.data.DriverSearch = &core.DriverSearch{At: at}
	m = press(t, m, "g")
	if f.saved["junk"].N != 1.5 || f.saved["drivers"].N != 0 {
		t.Fatalf("saved %+v", f.saved)
	}
	mustShow(t, homeView(m), "1.5 GB that can be freed", "Drivers up to date", "just now")
	delete(f.saved, "junk")
	m = press(t, m, "g")
	if _, again := f.saved["junk"]; again {
		t.Error("the same result isn't saved twice")
	}
}

func TestHomeListsRunningAndFinishedWork(t *testing.T) {
	f := newFakePC()
	m := bootHome(t, f, 160, 48)
	m.data.Hangar.QRunning = true
	m.data.Hangar.Queue = []screens.HgQueueRow{{St: "done"}, {St: "run"}}
	m.data.Hangar.Queue[1].A.Name = "Firefox"
	m = press(t, m, "g")
	mustShow(t, homeView(m), "App Hangar", "Installing Firefox", "50%")
	m.data.Hangar.QRunning = false
	m.status.Text = "2 apps installed."
	m = press(t, m, "g")
	mustShow(t, homeView(m), "App Hangar finished", "2 apps installed.")
	m = press(t, m, "6")
	m = press(t, m, "1")
	if strings.Contains(homeView(m), "App Hangar finished") {
		t.Error("a finished activity is cleared once its module is opened")
	}
}

func TestHomeComingUpAndRecently(t *testing.T) {
	f := newFakePC()
	m := bootHome(t, f, 160, 48)
	m.data.Activity = []core.Activity{{Title: "Installed Firefox", Summary: "With App Hangar", At: time.Now().Add(-10 * time.Minute)}}
	m = press(t, m, "v")
	mustShow(t, homeView(m), "Recently", "Installed Firefox", "10 min ago", "With App Hangar")
	m = press(t, m, "v")
	mustShow(t, homeView(m), "No routines yet.")
	m = press(t, m, "enter")
	if m.Section() != nav.ScheduledTasks {
		t.Errorf("Create one opens Scheduled Tasks, got %v", m.Section())
	}
}
