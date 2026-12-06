package tui

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/deepakraj1207/atlas/internal/config"
	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/storage"
	"github.com/deepakraj1207/atlas/internal/tui/nav"
	"github.com/deepakraj1207/atlas/internal/tui/screens"
)

type fakeMonitor struct {
	samples int
	ended   []core.ProcessStats
}

func (f *fakeMonitor) Sample(context.Context) (core.SystemSnapshot, error) {
	f.samples++
	warm := f.samples > 1
	s := core.SystemSnapshot{
		At: time.Now(), Uptime: 50 * time.Hour, Warm: warm,
		CPU:     core.CPUStats{Name: "Test CPU 9000", Threads: 8, Percent: 42, PerCore: []float64{10, 90}},
		Mem:     core.MemStats{Total: 16 << 30, Used: 8 << 30},
		Disks:   []core.DiskStats{{Mount: "C:", Total: 500 << 30, Free: 120 << 30}},
		Net:     core.NetStats{RxRate: 2 << 20, TxRate: 512, RxTotal: 1},
		Battery: &core.BatteryStats{Percent: 64, Remaining: 3 * time.Hour},
		Temps:   []core.TempStats{{Label: "Processor", Celsius: 55}},
		Procs: []core.ProcessStats{
			{PID: 10, Name: "busy-app", CPU: 30, Mem: 100 << 20},
			{PID: 11, Name: "big-app", CPU: 1, Mem: 3 << 30},
			{PID: 12, Name: "idle-app", Mem: 10 << 20},
		},
	}
	if !warm {
		for i := range s.Procs {
			s.Procs[i].CPU = 0
		}
	}
	return s, nil
}

func (f *fakeMonitor) EndProcess(_ context.Context, p core.ProcessStats) (string, error) {
	f.ended = append(f.ended, p)
	return "Ended " + p.Name + ".", nil
}

type fakeStartup struct {
	items []core.StartupItem
	sets  []bool
	err   error
}

func (f *fakeStartup) ListStartup(context.Context) (core.StartupReport, error) {
	return core.StartupReport{Items: append([]core.StartupItem(nil), f.items...)}, nil
}

func (f *fakeStartup) SetStartupEnabled(_ context.Context, it core.StartupItem, on bool) (string, error) {
	if f.err != nil {
		return "", f.err
	}
	f.sets = append(f.sets, on)
	for i := range f.items {
		if f.items[i].ID == it.ID {
			f.items[i].Enabled = on
		}
	}
	return it.Name + " will no longer start when you sign in.", nil
}

func bootSystem(t *testing.T) (Model, *fakeMonitor, *fakeStartup, string) {
	t.Helper()
	root := t.TempDir()
	home := filepath.Join(root, "home")
	writeTestFile(t, filepath.Join(home, "Videos", "film.mp4"), strings.Repeat("x", 5000))
	writeTestFile(t, filepath.Join(home, "Videos", "Clips", "a.mp4"), strings.Repeat("x", 800))
	writeTestFile(t, filepath.Join(home, "Documents", "note.txt"), "hello")
	mon := &fakeMonitor{}
	st := &fakeStartup{items: []core.StartupItem{
		{ID: "2", Name: "Antivirus", Where: "Registry, for everyone", Enabled: true, AllUsers: true, Note: "It starts for everyone on this computer. Run ATLAS as administrator to change it."},
		{ID: "1", Name: "Chat", Command: `C:\Chat\chat.exe --tray`, Where: "Registry, for you", Enabled: true, CanToggle: true},
	}}
	writeTestFile(t, filepath.Join(home, "Downloads", "big.iso"), strings.Repeat("i", 2<<20))
	writeTestFile(t, filepath.Join(home, "Music", "song.wav"), strings.Repeat("s", 1<<20+300))
	writeTestFile(t, filepath.Join(home, "Downloads", "song (1).wav"), strings.Repeat("s", 1<<20+300))
	t.Setenv("XDG_DATA_HOME", filepath.Join(root, "share"))
	stor := homeOnly{storage.New(home, filepath.Join(root, "data"), nil, nil), home}
	m := New(Options{ConfigResult: config.Load(filepath.Join(root, "c.yaml")), Monitor: mon, Storage: stor, Startup: st})
	next, c := m.Update(tea.WindowSizeMsg{Width: 120, Height: 32})
	return drain(t, next.(Model), tea.Batch(c, m.Init())), mon, st, home
}

// homeOnly offers only the home folder, so tests never scan a whole drive.
type homeOnly struct {
	*storage.Service
	home string
}

func (h homeOnly) Places(ctx context.Context) []core.StoragePlace {
	var out []core.StoragePlace
	for _, p := range h.Service.Places(ctx) {
		if !p.Drive {
			out = append(out, p)
		}
	}
	if len(out) == 0 { // Windows lists no home folder: offer it as the one place
		out = append(out, core.StoragePlace{Label: "Your home folder", Path: h.home})
	}
	return out
}

// sys is the open tab, which is one of the system tabs.
func sys(m Model) *screens.System { return m.leaf().(*screens.System) }

func TestSystemMonitor(t *testing.T) {
	m, mon, _, _ := bootSystem(t)
	if mon.samples != 1 {
		t.Fatalf("Home takes a live reading at start (%d)", mon.samples)
	}
	m = press(t, m, "2")
	if m.Section() != nav.LiveMonitor || mon.samples != 1 {
		t.Fatalf("2 should open Live Monitor and take a reading: %v, %d", m.Section(), mon.samples)
	}
	v := m.View()
	for _, want := range []string{"Live Monitor", "[Overview]", "Processor  Graphics  Memory  Disks  Network  Battery  Processes  Health",
		"Test CPU 9000 · 8 threads · on for 2 d 2 h", "Processor · Test CPU 9000", "Memory", "8.0 GB of 16.0 GB", "big-app", "Network", "Disk"} {
		if !strings.Contains(v, want) {
			t.Errorf("monitor missing %q:\n%s", want, v)
		}
	}
	if strings.Contains(v, "42%") {
		t.Error("the first reading has nothing to compare with, so no percentage yet")
	}
	m = drain(t, m, func() tea.Msg { return liveTickMsg{} })
	mustShow(t, m.View(), "42%", "16.8 Mb/s down", "55°C", "doesn't report disk activity")
	if len(m.Data().CPUHistory) != 1 || len(m.Data().Hist.Mem) != 1 || m.Data().Peak.CPU != 55 {
		t.Errorf("history = %v, %+v, peak %+v", m.Data().CPUHistory, m.Data().Hist, m.Data().Peak)
	}

	// Processor
	m = press(t, m, "right")
	mustShow(t, m.View(), "[Processor]", "Processor usage", "Busy threads", "1 of 2", "above 50%", "Using the most CPU", "busy-app", "55°C", "2 d 2 h")
	// Battery, and Disks' drive space
	m = open(t, m, nav.LiveMonitor, "Battery")
	mustShow(t, m.View(), "64%", "Running on battery.", "3 h 0 min", "Charge level · this session")
	m = open(t, m, nav.LiveMonitor, "Disks")
	mustShow(t, m.View(), "C:", "120 GB free", "This system doesn't report disk activity.")

	// Processes: the busiest first; sort by memory; search.
	m = open(t, m, nav.LiveMonitor, "Processes")
	if mon.samples < 2 {
		t.Fatal("the readings stopped on the component tabs")
	}
	mustShow(t, m.View(), "[Processes]", "› busy-app", "3 processes · sorted by processor")
	m = press(t, m, "o")
	if v := m.View(); !strings.Contains(v, "sorted by memory") || !strings.Contains(v, "› big-app") {
		t.Errorf("by memory:\n%s", v)
	}
	m = press(t, m, "/")
	m = typeText(t, m, "idle")
	m = press(t, m, "enter")
	if v := m.View(); !strings.Contains(v, "1 of 3") || !strings.Contains(v, "› idle-app") || strings.Contains(v, "big-app") {
		t.Errorf("search:\n%s", v)
	}
	m = press(t, m, "esc")
	mustShow(t, m.View(), "3 processes")
	if m.Section() != nav.LiveMonitor {
		t.Fatal("esc clearing the search left the module")
	}
	// End it: previewed, and Enter alone doesn't confirm.
	m = press(t, m, "e")
	if !m.PreviewOpen() || !strings.Contains(m.View(), "End big-app") || !strings.Contains(m.View(), "Unsaved work") {
		t.Fatalf("end should preview:\n%s", m.View())
	}
	m = press(t, m, "enter")
	if len(mon.ended) != 0 {
		t.Fatal("Enter must not end a program")
	}
	if !m.PreviewOpen() {
		m = press(t, m, "e")
	}
	m = press(t, m, "r")
	if len(mon.ended) != 1 || mon.ended[0].PID != 11 || !strings.Contains(m.Status().Text, "Ended big-app") {
		t.Errorf("ended %+v, status %+v", mon.ended, m.Status())
	}

	// Leaving stops the readings (Home reads them too).
	n := mon.samples
	m = press(t, m, "5")
	m = drain(t, m, func() tea.Msg { return liveTickMsg{} })
	if mon.samples != n {
		t.Errorf("readings continued after leaving: %d → %d", n, mon.samples)
	}
}

func TestSystemStartup(t *testing.T) {
	m, _, st, _ := bootSystem(t)
	m = open(t, m, nav.SuperOptimizer, "Startup")
	if sys(m).Tab() != screens.SysStartup {
		t.Fatalf("tab = %d", sys(m).Tab())
	}
	v := m.View()
	for _, want := range []string{"Super Optimizer", "[Startup]", "2 programs start when you sign in", "› ● Antivirus", "Run ATLAS as administrator"} {
		if !strings.Contains(v, want) {
			t.Errorf("startup missing %q:\n%s", want, v)
		}
	}
	// The everyone-wide item can't be changed without admin: no preview.
	m = press(t, m, " ")
	if m.PreviewOpen() {
		t.Error("an item ATLAS can't change offers no preview")
	}
	m = press(t, m, "down")
	v = m.View()
	for _, want := range []string{"› ● Chat", `C:\Chat\chat.exe --tray`, "space] turn off"} {
		if !strings.Contains(v, want) {
			t.Errorf("startup missing %q:\n%s", want, v)
		}
	}
	m = press(t, m, " ")
	if !m.PreviewOpen() || !strings.Contains(m.View(), "Stop Chat starting when you sign in") {
		t.Fatalf("toggle should preview:\n%s", m.View())
	}
	m = press(t, m, "enter")
	if len(st.sets) != 1 || st.sets[0] {
		t.Fatalf("sets = %v", st.sets)
	}
	if v := m.View(); !strings.Contains(v, "1 program starts when you sign in · 1 turned off") || !strings.Contains(v, "· off") || !strings.Contains(m.Status().Text, "Chat will no longer start") {
		t.Errorf("after:\n%s\n%+v", v, m.Status())
	}
	st.err = errors.New("access is denied")
	m = press(t, m, " ")
	m = press(t, m, "enter")
	if !strings.Contains(m.Status().Text, "Nothing was changed: access is denied") {
		t.Errorf("status = %+v", m.Status())
	}
}

func TestSystemFitsEverySize(t *testing.T) {
	m, _, _, _ := bootSystem(t)
	m = press(t, m, "2")
	m = drain(t, m, func() tea.Msg { return liveTickMsg{} })
	for tab := range 3 {
		switch tab {
		case 1:
			m = open(t, m, nav.StorageChecker, "Map")
			m = press(t, m, "enter") // scan, so the map is measured
		case 2:
			m = open(t, m, nav.SuperOptimizer, "Startup")
		}
		for _, sz := range [][2]int{{60, 20}, {80, 24}, {100, 30}, {120, 32}, {160, 45}} {
			next, _ := m.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
			v := next.(Model).View()
			lines := strings.Split(v, "\n")
			if len(lines) > sz[1] {
				t.Errorf("tab %d at %dx%d: %d lines", tab, sz[0], sz[1], len(lines))
			}
			for i, l := range lines {
				if w := lipgloss.Width(l); w > sz[0] {
					t.Errorf("tab %d at %dx%d line %d is %d wide: %q", tab, sz[0], sz[1], i, w, l)
				}
			}
		}
	}
}

func TestSystemWithoutServices(t *testing.T) {
	m := New(Options{ConfigResult: config.Load(filepath.Join(t.TempDir(), "c.yaml"))})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = drain(t, next.(Model), m.Init())
	m = press(t, m, "2")
	if v := m.View(); !strings.Contains(v, "Live readings are unavailable") {
		t.Errorf("%s", v)
	}
}
