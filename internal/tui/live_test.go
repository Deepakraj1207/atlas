package tui

import (
	"context"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/deepakraj1207/atlas/internal/config"
	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/nav"
)

type fakeDetails struct{ hw, health int }

func (f *fakeDetails) Hardware(context.Context) (core.Hardware, error) {
	f.hw++
	return core.Hardware{
		Disks:       []core.PhysicalDisk{{Name: "Samsung SSD 980 PRO 1TB", Media: "SSD", Bus: "NVMe", Size: 1000 << 30, Health: "Healthy"}},
		Memory:      []core.MemoryModule{{Slot: "DIMM A1", Maker: "Kingston", Size: 16 << 30, MHz: 3200}},
		MemorySlots: 2,
		Battery:     &core.BatteryDetails{Maker: "LGC", Model: "L20M4PC1", Design: 57000, Full: 51300, Cycles: 112},
		Adapters: []core.NetAdapter{
			{Name: "Wi-Fi", Kind: "Wi-Fi", Up: true, MAC: "3C-A6-F6-12-34-7E", IPs: []string{"fe80::1", "192.168.1.37"}, Gateways: []string{"192.168.1.1"}, DNS: []string{"192.168.1.1"}, LinkBps: 1_200_000_000},
			{Name: "Ethernet", Kind: "Wired"},
		},
	}, nil
}

func (f *fakeDetails) Health(context.Context) (core.HealthReport, error) {
	f.health++
	return core.HealthReport{Days: 7, FastStartup: true, Events: []core.HealthEvent{
		{Source: "Microsoft-Windows-WindowsUpdateClient", ID: 20, Level: 2, Message: "Installation Failure", Count: 7, Last: time.Date(2026, 12, 4, 9, 30, 0, 0, time.Local)},
	}}, nil
}

type gpuMonitor struct{ fakeMonitor }

func (g *gpuMonitor) Sample(ctx context.Context) (core.SystemSnapshot, error) {
	s, err := g.fakeMonitor.Sample(ctx)
	s.Mem.Cached, s.Mem.Committed, s.Mem.CommitLimit = 3<<30, 10<<30, 20<<30
	s.DiskIO = core.DiskIO{Known: true, ReadRate: 12e6, WriteRate: 3e6}
	s.GPUs = []core.GPUStats{
		{Name: "NVIDIA GeForce RTX 4060 Laptop GPU", Busy: 37, BusyKnown: true, VRAMUsed: 2 << 30, VRAMTotal: 8 << 30, Celsius: 61},
		{Name: "Intel(R) UHD Graphics", Integrated: true, Busy: 5, BusyKnown: true},
	}
	return s, err
}

func TestLiveMonitorComponentTabs(t *testing.T) {
	det := &fakeDetails{}
	mon := &gpuMonitor{}
	m := New(Options{ConfigResult: config.Load(filepath.Join(t.TempDir(), "c.yaml")), Monitor: mon, Details: det, Drivers: &fakeDrivers{}})
	next, c := m.Update(tea.WindowSizeMsg{Width: 130, Height: 60})
	m = drain(t, next.(Model), tea.Batch(c, m.Init())) // Home samples too
	m = press(t, m, "2")
	m = drain(t, m, func() tea.Msg { return liveTickMsg{} })
	if det.hw != 0 || det.health != 0 {
		t.Fatal("the Overview read the hardware details")
	}
	mustShow(t, m.View(), "Graphics · RTX 4060 Laptop", "37%", "2.0 GB of 8.0 GB", "12 MB/s read", "3.0 MB/s write")

	m = open(t, m, nav.LiveMonitor, "Graphics")
	mustShow(t, m.View(), "RTX 4060 Laptop · Dedicated", "61°C", "UHD Graphics · Integrated", "Built into the processor")
	if det.hw != 0 {
		t.Fatal("Graphics read the hardware details")
	}

	m = open(t, m, nav.LiveMonitor, "Memory")
	mustShow(t, m.View(), "Memory in use · 16.0 GB usable", "cached", "3.0 GB", "Modules · 1 of 2 slots", "DIMM A1", "Kingston", "Slot 2", "Empty",
		"single-", "Committed", "10.0 GB of 20.0 GB", "Speed", "3200 MHz", "Using the most memory")
	m = open(t, m, nav.LiveMonitor, "Disks")
	mustShow(t, m.View(), "Samsung SSD 980 PRO 1TB", "✓ Good", "SSD, NVMe", "Disks in this PC", "12 MB/s read")
	m = open(t, m, nav.LiveMonitor, "Network")
	mustShow(t, m.View(), "Traffic · Wi-Fi", "1.2 Gbps", "192.168.1.37", "192.168.1.1", "3C:A6:F6:••:••:7E", "Ethernet", "off")
	m = open(t, m, nav.LiveMonitor, "Battery")
	mustShow(t, m.View(), "Health · L20M4PC1", "90% of the original capacity", "57.0 Wh", "51.3 Wh", "112", "LGC")
	if det.hw != 1 {
		t.Fatalf("the hardware details were read %d times", det.hw)
	}

	m = open(t, m, nav.LiveMonitor, "Health")
	mustShow(t, m.View(), "! 1 device with errors", "Fingerprint reader: Its driver isn't installed.",
		"Devices · 4 in total", "Biometric devices", "1 with warnings", "Peak temperatures this session", "61°C",
		"last 7 days", "Installation Failure", "WindowsUpdateClient 20, 7 times this week")
	if runtime.GOOS == "windows" {
		mustShow(t, m.View(), "Windows warnings", "fast startup on")
	} else {
		mustShow(t, m.View(), "System errors")
	}
	m = press(t, m, "s")
	if det.health != 2 {
		t.Fatalf("s read the log %d times", det.health)
	}
}
