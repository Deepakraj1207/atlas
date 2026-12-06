package pcinfo

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

func TestClassify(t *testing.T) {
	cases := []struct {
		name    string
		r       raw
		battery bool
		inches  int
		want    string
	}{
		{"ROG Ally reports Tablet", raw{Maker: "ASUSTeK COMPUTER INC.", Model: "ROG Ally RC71L_RC71L", Chassis: []int{30}}, true, 7, "handheld"},
		{"Legion Go by its code", raw{Maker: "LENOVO", Model: "83E1", Chassis: []int{3}}, true, 9, "handheld"},
		{"Steam Deck", raw{Maker: "Valve", Model: "Jupiter"}, true, 7, "handheld"},
		{"AYANEO mini PC", raw{Maker: "AYANEO", Model: "AM02"}, false, 0, "mini"},
		{"Ryzen Z1 with a battery", raw{CPU: rawCPU{Name: "AMD Ryzen Z1 Extreme"}, Chassis: []int{10}}, true, 0, "handheld"},
		{"Surface Pro", raw{Maker: "Microsoft Corporation", Model: "Surface Pro 9", Chassis: []int{32}}, true, 13, "tablet"},
		{"NUC", raw{Maker: "Intel Corporation", Model: "NUC13ANHi7", Chassis: []int{35}}, false, 0, "mini"},
		{"Mini PC code with a battery", raw{Chassis: []int{35}}, true, 0, "laptop"},
		{"all-in-one", raw{Maker: "HP", Model: "HP EliteOne 800 G6"}, false, 0, "aio"},
		{"laptop", raw{Maker: "LENOVO", Model: "82XV", Family: "IdeaPad 5", Chassis: []int{10}}, true, 15, "laptop"},
		{"small unknown handheld", raw{Maker: "Foo", Chassis: []int{3}}, true, 8, "handheld"},
		{"old Atom tablet isn't a handheld", raw{Chassis: []int{3}, CPU: rawCPU{Name: "Intel Atom x5-Z8350"}}, true, 8, "desktop"},
		{"tower", raw{Maker: "System manufacturer", Model: "System Product Name", Chassis: []int{3}}, false, 0, "desktop"},
		{"virtual", raw{Maker: "QEMU", Model: "Standard PC"}, false, 0, "virtual"},
		{"PCSystemType mobile", raw{PCType: 2}, true, 0, "laptop"},
	}
	for _, c := range cases {
		if got, _ := classify(c.r, c.battery, c.inches); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

func TestGPUKind(t *testing.T) {
	for name, want := range map[string]string{
		"NVIDIA GeForce RTX 4060 Laptop GPU": "discrete", "Intel(R) Arc(TM) A770 Graphics": "discrete",
		"Intel(R) Arc(TM) Graphics": "integrated", "Intel(R) UHD Graphics 770": "integrated",
		"AMD Radeon RX 7900 XTX": "discrete", "AMD Radeon(TM) 780M": "integrated",
		"Microsoft Basic Display Adapter": "virtual", "Parsec Virtual Display Adapter": "virtual", "": "virtual",
	} {
		if got := GPUKind(name); got != want {
			t.Errorf("%q: %s, want %s", name, got, want)
		}
	}
}

func windowsRaw() raw {
	return raw{
		Maker: "LENOVO", Model: "82XV", Family: "IdeaPad Pro 5 14APH8", Chassis: []int{10}, PCType: 2,
		OS: "Microsoft Windows 11 Home", OSVer: "24H2", Build: "26100", UBR: 2605, BIOS: "LPCN40WW", Board: "LNVNB161216",
		CPU:     rawCPU{Name: "AMD Ryzen 7 7840HS w/ Radeon 780M Graphics     ", Cores: 8, Threads: 16, MaxMHz: 3801, L3: 16384},
		GPUs:    []rawGPU{{Name: "AMD Radeon(TM) 780M", Driver: "31.0.24027.1012", VRAM: 512 << 20}, {Name: "NVIDIA GeForce RTX 4050 Laptop GPU", Driver: "32.0.15.6094", VRAM: 6 << 30}, {Name: "Parsec Virtual Display Adapter"}},
		RAM:     []rawRAM{{Cap: 8 << 30, Speed: 6400, Maker: "Samsung", Type: 35}, {Cap: 8 << 30, Speed: 6400, Maker: "Samsung", Type: 35}},
		Slots:   2,
		Disks:   []rawDisk{{ID: "0", Name: "SKHynix_HFS001TEJ4X112N", Media: "SSD", Bus: "NVMe", Size: 1024209543168}, {ID: "1", Name: "USB Stick", Media: "Unspecified", Bus: "USB", Size: 64e9}},
		SysDisk: "0", Audio: []string{"Realtek(R) Audio", "NVIDIA High Definition Audio", "AMD HD Audio"},
		Monitors: []rawMonitor{{Name: "", Maker: "CSO", Code: "1404", WCm: 30, HCm: 19, Tech: -2147483648}, {Name: "DELL U2720Q", Maker: "DEL", WCm: 60, HCm: 34, Tech: 10}},
		Nets:     []rawNet{{Name: "MediaTek Wi-Fi 6E MT7922", Speed: "1.2 Gbps", Media: "Native 802.11"}},
		Battery:  true, BatteryPct: 80, Plugged: true,
		DiskTotal: 1000 << 30, DiskFree: 400 << 30, Drive: "C:",
	}
}

func TestBuild(t *testing.T) {
	p := build(windowsRaw())
	if p.Model != "Lenovo IdeaPad Pro 5 14APH8" || p.Code != "82XV" || p.Type != "laptop" || p.OS != "Windows 11 Home 24H2" {
		t.Fatalf("got %q %q %q %q", p.Model, p.Code, p.Type, p.OS)
	}
	var ids []string
	for _, c := range p.Components {
		ids = append(ids, c.ID)
	}
	if got := fmtList(ids); got != "cpu gpu ram ssd display battery wifi audio sys" {
		t.Fatalf("components %s", got)
	}
	g, _ := p.Component("gpu")
	if g.Title != "NVIDIA GeForce RTX 4050 Laptop GPU" || g.VRAMGB != 6 || g.Row("Integrated") != "AMD Radeon 780M" || len(g.Others) != 0 {
		t.Fatalf("gpu %+v", g)
	}
	cpu, _ := p.Component("cpu")
	if cpu.Title != "AMD Ryzen 7 7840HS w/ Radeon 780M Graphics" || cpu.Row("Base clock") != "3.8 GHz" || cpu.Row("L3 cache") != "16 MB" {
		t.Fatalf("cpu %+v", cpu)
	}
	ram, _ := p.Component("ram")
	if ram.Title != "16 GB LPDDR5" || ram.Row("Modules") != "2 of 2 slots" || ram.Row("Speed") != "6400 MT/s" {
		t.Fatalf("ram %+v", ram)
	}
	ssd, _ := p.Component("ssd")
	if ssd.Title != "SKHynix_HFS001TEJ4X112N 1 TB" || ssd.Row("Free on C:") != "400 GB" || ssd.Row("Other drive") != "USB Stick 64 GB" || ssd.Bar != 0.6 {
		t.Fatalf("ssd %+v", ssd)
	}
	d, _ := p.Component("display")
	if d.Title != "2 displays" || !d.Monitors[0].Internal || d.Monitors[0].Inches != 14 || d.Monitors[0].Vendor != "CSOT" || d.Monitors[1].Internal {
		t.Fatalf("display %+v", d)
	}
	if b, _ := p.Component("battery"); b.Title != "80%, charging" {
		t.Fatalf("battery %+v", b)
	}
	if a, _ := p.Component("audio"); a.Row("Others") != "NVIDIA High Definition Audio, AMD HD Audio" {
		t.Fatalf("audio %+v", a)
	}
	if s, _ := p.Component("sys"); s.Row("Build") != "26100.2605" {
		t.Fatalf("sys %+v", s)
	}
	if p.Facts.FreeC == nil || *p.Facts.FreeC != 400 {
		t.Fatalf("facts %+v", p.Facts)
	}
}

func fmtList(ss []string) string {
	out := ""
	for i, s := range ss {
		if i > 0 {
			out += " "
		}
		out += s
	}
	return out
}

func TestBuildPlaceholdersUseTheBoard(t *testing.T) {
	p := build(raw{Maker: "System manufacturer", Model: "System Product Name", BoardMaker: "ASUSTeK COMPUTER INC.", Board: "ROG STRIX Z790-E GAMING WIFI", Chassis: []int{3}})
	if p.Model != "ASUS ROG STRIX Z790-E GAMING WIFI" || p.TypeName != "Desktop" || p.Code != "ROG STRIX Z790-E GAMING WIFI" {
		t.Fatalf("got %q %q %q", p.Model, p.TypeName, p.Code)
	}
	p = build(raw{Maker: "HP", Model: "HP Laptop 15s-fq5xxx"})
	if p.Model != "HP Laptop 15s-fq5xxx" || p.Code != "" {
		t.Fatalf("got %q %q", p.Model, p.Code)
	}
}

func TestReadSavesAndCounts(t *testing.T) {
	s := New(t.TempDir())
	s.query = func(context.Context) (raw, error) { return windowsRaw(), nil }
	s.Drivers = func(context.Context) (int, error) { return 412, nil }
	s.Programs = func(context.Context) (int, error) { return 0, errors.New("no") }
	if _, ok := s.Cached(); ok {
		t.Fatal("nothing saved yet")
	}
	p, err := s.Read(context.Background())
	if err != nil || p.Facts.Drivers == nil || *p.Facts.Drivers != 412 || p.Facts.Programs != nil {
		t.Fatalf("%+v %v", p.Facts, err)
	}
	c, ok := s.Cached()
	if !ok || c.Model != p.Model || *c.Facts.Drivers != 412 {
		t.Fatalf("cached %+v", c)
	}
	s.query = func(context.Context) (raw, error) { return raw{}, errors.New("PowerShell: denied") }
	if _, err := s.Read(context.Background()); err == nil {
		t.Fatal("a failed query is an error")
	}
}

func TestPending(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	if err := s.SetPending("apps", core.PendingEntry{N: 3, At: at}); err != nil {
		t.Fatal(err)
	}
	got := New(dir).Pending()
	if got["apps"].N != 3 || !got["apps"].At.Equal(at) || len(got) != 1 {
		t.Fatalf("%+v", got)
	}
}

func TestSizes(t *testing.T) {
	for in, want := range map[uint64]string{256e9: "256 GB", 1e12: "1 TB", 2048e9: "2 TB", 1500e9: "1.5 TB"} {
		if got := capText(in); got != want {
			t.Errorf("%d: %s", in, got)
		}
	}
	if linkSpeed(1201000000) != "1.2 Gbps" || linkSpeed(100000000) != "100 Mbps" {
		t.Error(linkSpeed(1201000000), linkSpeed(100000000))
	}
}
