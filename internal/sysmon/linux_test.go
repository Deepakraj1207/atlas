//go:build linux

package sysmon

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func write(t *testing.T, path, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestParseStat(t *testing.T) {
	all, cores := parseStat([]byte("cpu  10 0 10 70 10 0 0 0 5 0\ncpu0 5 0 5 35 5 0 0 0 0 0\ncpu1 5 0 5 35 5 0 0 0 0 0\nintr 1 2 3\n"))
	if all != (cpuTimes{busy: 20, total: 100}) || len(cores) != 2 || cores[0] != (cpuTimes{10, 50}) {
		t.Errorf("%+v %+v", all, cores)
	}
}

func TestParseMem(t *testing.T) {
	m := parseMem([]byte("MemTotal: 1000 kB\nMemFree: 100 kB\nMemAvailable: 400 kB\nSwapTotal: 200 kB\nSwapFree: 150 kB\n"))
	if m.Total != 1000*1024 || m.Used != 600*1024 || m.SwapTotal != 200*1024 || m.SwapUsed != 50*1024 {
		t.Errorf("%+v", m)
	}
}

func TestParseProcStat(t *testing.T) {
	line := "42 (Web Content (x)) S 1 42 42 0 -1 4194560 100 0 0 0 300 50 0 0 20 0 10 0 12345 1000000 250 18446744073709551615"
	p, ok := parseProcStat(42, []byte(line), 4096)
	if !ok || p.name != "Web Content (x)" || p.cpu != 350 || p.start != 12345 || p.mem != 250*4096 {
		t.Errorf("%+v %v", p, ok)
	}
	if _, ok := parseProcStat(2, []byte("2 (kthreadd) S 0 0 0 0 -1 0 0 0 0 0 0 0 0 0 20 0 1 0 5 0 0 0"), 4096); ok {
		t.Error("kernel threads have no memory and are left out")
	}
}

func TestReadFakeLinux(t *testing.T) {
	root := t.TempDir()
	proc, sys := filepath.Join(root, "proc"), filepath.Join(root, "sys")
	write(t, filepath.Join(proc, "stat"), "cpu  1 0 1 8 0 0 0 0 0 0\ncpu0 1 0 1 8 0 0 0 0 0 0\n")
	write(t, filepath.Join(proc, "cpuinfo"), "model name\t: Intel(R) Core(TM) i5-8250U CPU @ 1.60GHz\ncpu MHz\t\t: 1800.000\nmodel name\t: x\ncpu MHz\t\t: 2200.000\n")
	write(t, filepath.Join(proc, "meminfo"), "MemTotal: 1000 kB\nMemAvailable: 500 kB\n")
	write(t, filepath.Join(proc, "uptime"), "3600.5 100.0\n")
	write(t, filepath.Join(proc, "net", "dev"), "Inter-|   Receive\n face |bytes\n    lo: 999 1 0 0 0 0 0 0 999 1 0 0 0 0 0 0\n  eth0: 1000 10 0 0 0 0 0 0 2000 20 0 0 0 0 0 0\nveth1: 50 1 0 0 0 0 0 0 50 1 0 0 0 0 0 0\n wlan0: 3000 10 0 0 0 0 0 0 4000 20 0 0 0 0 0 0\n")
	write(t, filepath.Join(sys, "class", "net", "wlan0", "operstate"), "up\n")
	write(t, filepath.Join(sys, "class", "net", "eth0", "operstate"), "down\n")
	write(t, filepath.Join(sys, "class", "power_supply", "AC", "type"), "Mains\n")
	write(t, filepath.Join(sys, "class", "power_supply", "AC", "online"), "0\n")
	write(t, filepath.Join(sys, "class", "power_supply", "hid-mouse", "type"), "Battery\n")
	write(t, filepath.Join(sys, "class", "power_supply", "hid-mouse", "scope"), "Device\n")
	write(t, filepath.Join(sys, "class", "power_supply", "hid-mouse", "capacity"), "5\n")
	write(t, filepath.Join(sys, "class", "power_supply", "BAT0", "type"), "Battery\n")
	write(t, filepath.Join(sys, "class", "power_supply", "BAT0", "capacity"), "64\n")
	write(t, filepath.Join(sys, "class", "power_supply", "BAT0", "status"), "Discharging\n")
	write(t, filepath.Join(sys, "class", "power_supply", "BAT0", "energy_now"), "30000000\n")
	write(t, filepath.Join(sys, "class", "power_supply", "BAT0", "power_now"), "10000000\n")
	write(t, filepath.Join(sys, "class", "hwmon", "hwmon0", "name"), "coretemp\n")
	write(t, filepath.Join(sys, "class", "hwmon", "hwmon0", "temp1_input"), "51000\n")
	write(t, filepath.Join(sys, "class", "hwmon", "hwmon0", "temp1_label"), "Core 0\n")
	write(t, filepath.Join(sys, "class", "hwmon", "hwmon0", "temp2_input"), "55000\n")
	write(t, filepath.Join(sys, "class", "hwmon", "hwmon0", "temp2_label"), "Package id 0\n")
	write(t, filepath.Join(sys, "class", "hwmon", "hwmon1", "name"), "nvme\n")
	write(t, filepath.Join(sys, "class", "hwmon", "hwmon1", "temp1_input"), "38850\n")
	write(t, filepath.Join(proc, "123", "stat"), "123 (editor) S 1 1 1 0 -1 0 0 0 0 0 7 3 0 0 20 0 1 0 99 1000 10 0")
	write(t, filepath.Join(root, "mounts"), "/dev/sda1 / ext4 rw 0 0\nproc /proc proc rw 0 0\n/dev/sdb1 /media/My\\040Disk exfat rw 0 0\n/dev/sda1 /var/snap ext4 rw 0 0\n/dev/loop0 /snap/core/1 squashfs ro 0 0\n")

	l := &linuxReader{proc: proc, sys: sys, mounts: filepath.Join(root, "mounts"), statfs: func(p string) (uint64, uint64, bool) { return 100, 40, true }}
	r := l.read()
	if r.cpuName != "Intel Core i5-8250U @ 1.60GHz" || r.mhz != 2000 || len(r.cores) != 1 {
		t.Errorf("cpu %q %d %d", r.cpuName, r.mhz, len(r.cores))
	}
	if r.uptime != time.Duration(3600.5*float64(time.Second)) {
		t.Errorf("uptime %v", r.uptime)
	}
	if r.rx != 4000 || r.tx != 6000 || len(r.ifaces) != 1 || r.ifaces[0] != "wlan0" {
		t.Errorf("net %d %d %v", r.rx, r.tx, r.ifaces)
	}
	if r.battery == nil || r.battery.Percent != 64 || r.battery.Plugged || r.battery.Remaining != 3*time.Hour {
		t.Errorf("battery %+v", r.battery)
	}
	if len(r.temps) != 2 || r.temps[0].Label != "Processor" || r.temps[0].Celsius != 55 || r.temps[1].Label != "Drive" {
		t.Errorf("temps %+v", r.temps)
	}
	if len(r.disks) != 2 || r.disks[0].Mount != "/" || r.disks[1].Mount != "/media/My Disk" {
		t.Errorf("disks %+v", r.disks)
	}
	if len(r.procs) != 1 || r.procs[0].name != "editor" || r.procs[0].cpu != 10 {
		t.Errorf("procs %+v", r.procs)
	}
}

func TestDiskstatsCountWholeDisksOnly(t *testing.T) {
	dir := t.TempDir()
	for _, d := range []string{"sda", "nvme0n1"} {
		write(t, filepath.Join(dir, "block", d, "size"), "1")
	}
	l := &linuxReader{sys: dir}
	b := []byte(`   8       0 sda 100 0 2000 0 50 0 1000 0 0 0 0
   8       1 sda1 90 0 1800 0 40 0 900 0 0 0 0
 259       0 nvme0n1 10 0 200 0 5 0 100 0 0 0 0
   7       0 loop0 999 0 99999 0 0 0 0 0 0 0 0
 253       0 dm-0 999 0 99999 0 0 0 0 0 0 0 0
`)
	r, w, ok := parseDiskstats(b, l.wholeDisk)
	if !ok || r != 2200*512 || w != 1100*512 {
		t.Errorf("read %d written %d ok %v", r, w, ok)
	}
	if _, _, ok := parseDiskstats(nil, l.wholeDisk); ok {
		t.Error("no file must mean unknown")
	}
}

func TestGPUsFromSys(t *testing.T) {
	dir := t.TempDir()
	amd := filepath.Join(dir, "class", "drm", "card0", "device")
	write(t, filepath.Join(amd, "vendor"), "0x1002\n")
	write(t, filepath.Join(amd, "gpu_busy_percent"), "37\n")
	write(t, filepath.Join(amd, "mem_info_vram_used"), "1073741824\n")
	write(t, filepath.Join(amd, "mem_info_vram_total"), "8589934592\n")
	write(t, filepath.Join(amd, "hwmon", "hwmon3", "temp1_input"), "54000\n")
	write(t, filepath.Join(dir, "class", "drm", "card0-HDMI-A-1", "status"), "connected")
	intel := filepath.Join(dir, "class", "drm", "card1", "device")
	write(t, filepath.Join(intel, "vendor"), "0x8086\n")
	gs := (&linuxReader{sys: dir}).readGPUs()
	if len(gs) != 2 {
		t.Fatalf("%+v", gs)
	}
	a, i := gs[0], gs[1]
	if a.Name != "AMD graphics" || !a.BusyKnown || a.Busy != 37 || a.VRAMUsed != 1<<30 || a.VRAMTotal != 8<<30 || a.Celsius != 54 || a.Integrated {
		t.Errorf("AMD %+v", a)
	}
	if i.Name != "Intel graphics" || i.BusyKnown || !i.Integrated {
		t.Errorf("Intel %+v", i)
	}
}
