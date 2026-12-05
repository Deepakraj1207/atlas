//go:build linux

package sysmon

import (
	"bufio"
	"bytes"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

// linuxReader reads /proc and /sys. The roots can point at a fake tree in
// tests.
type linuxReader struct {
	proc, sys string
	mounts    string // file listing mounts
	statfs    func(path string) (total, free uint64, ok bool)
}

func newReader() reader {
	return &linuxReader{proc: "/proc", sys: "/sys", mounts: "/proc/self/mounts", statfs: statfs}
}

func endedSummary(name string) string {
	return "Asked " + name + " to close. It may take a moment to finish."
}

func (l *linuxReader) end(pid int) error {
	return syscall.Kill(pid, syscall.SIGTERM)
}

func statfs(path string) (uint64, uint64, bool) {
	var st syscall.Statfs_t
	if syscall.Statfs(path, &st) != nil || st.Blocks == 0 {
		return 0, 0, false
	}
	bs := uint64(st.Bsize)
	return st.Blocks * bs, st.Bavail * bs, true
}

func (l *linuxReader) read() raw {
	r := raw{at: time.Now(), procUnits: 100} // USER_HZ is 100 on every Linux ABI
	r.cpu, r.cores = parseStat(readFile(filepath.Join(l.proc, "stat")))
	r.cpuName, r.mhz = parseCPUInfo(readFile(filepath.Join(l.proc, "cpuinfo")))
	r.mem = parseMem(readFile(filepath.Join(l.proc, "meminfo")))
	r.disks = l.readDisks()
	r.rx, r.tx, r.ifaces = l.readNet()
	r.battery = l.readBattery()
	r.temps = l.readTemps()
	if f := strings.Fields(string(readFile(filepath.Join(l.proc, "uptime")))); len(f) > 0 {
		if s, err := strconv.ParseFloat(f[0], 64); err == nil {
			r.uptime = time.Duration(s * float64(time.Second))
		}
	}
	r.procs, r.procsErr = l.readProcs()
	r.diskRead, r.diskWrite, r.diskKnown = parseDiskstats(readFile(filepath.Join(l.proc, "diskstats")), l.wholeDisk)
	r.gpus = l.readGPUs()
	return r
}

// wholeDisk is true for a physical disk (not a partition, loop device,
// RAM disk, or a device-mapper or RAID volume built on other disks).
func (l *linuxReader) wholeDisk(name string) bool {
	for _, p := range []string{"loop", "ram", "zram", "dm-", "md", "sr", "fd", "nbd"} {
		if strings.HasPrefix(name, p) {
			return false
		}
	}
	_, err := os.Stat(filepath.Join(l.sys, "block", name))
	return err == nil
}

// parseDiskstats adds up the bytes read and written by whole disks.
func parseDiskstats(b []byte, whole func(string) bool) (read, written uint64, ok bool) {
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 10 || !whole(f[2]) {
			continue
		}
		r, err1 := strconv.ParseUint(f[5], 10, 64)
		w, err2 := strconv.ParseUint(f[9], 10, 64)
		if err1 != nil || err2 != nil {
			continue
		}
		read += r * 512 // sectors are always 512 bytes here
		written += w * 512
		ok = true
	}
	return read, written, ok
}

var gpuVendors = map[string]string{"0x1002": "AMD", "0x10de": "NVIDIA", "0x8086": "Intel", "0x1af4": "Virtual", "0x15ad": "VMware", "0x1234": "Virtual"}

// readGPUs reads each graphics card's usage, memory and temperature where
// its driver reports them in /sys (AMD's does; Intel and NVIDIA report
// less).
func (l *linuxReader) readGPUs() []core.GPUStats {
	cards, _ := filepath.Glob(filepath.Join(l.sys, "class", "drm", "card[0-9]*"))
	var out []core.GPUStats
	for _, c := range cards {
		if strings.Contains(filepath.Base(c), "-") { // a connector (card0-HDMI-A-1)
			continue
		}
		dev := filepath.Join(c, "device")
		vendor := strings.TrimSpace(string(readFile(filepath.Join(dev, "vendor"))))
		if vendor == "" {
			continue
		}
		g := core.GPUStats{Name: gpuVendors[vendor]}
		if g.Name == "" {
			g.Name = "Graphics"
		}
		if drv, err := os.Readlink(filepath.Join(dev, "driver")); err == nil {
			g.Driver = filepath.Base(drv)
		}
		if p := strings.TrimSpace(string(readFile(filepath.Join(dev, "product_name")))); p != "" {
			g.Name = p
		} else {
			g.Name += " graphics"
		}
		if v, err := strconv.ParseFloat(strings.TrimSpace(string(readFile(filepath.Join(dev, "gpu_busy_percent")))), 64); err == nil {
			g.Busy, g.BusyKnown = v, true
		}
		g.VRAMUsed, _ = strconv.ParseUint(strings.TrimSpace(string(readFile(filepath.Join(dev, "mem_info_vram_used")))), 10, 64)
		g.VRAMTotal, _ = strconv.ParseUint(strings.TrimSpace(string(readFile(filepath.Join(dev, "mem_info_vram_total")))), 10, 64)
		if hw, _ := filepath.Glob(filepath.Join(dev, "hwmon", "hwmon*", "temp1_input")); len(hw) > 0 {
			if v, err := strconv.ParseFloat(strings.TrimSpace(string(readFile(hw[0]))), 64); err == nil && v > 0 {
				g.Celsius = v / 1000
			}
		}
		// AMD APUs report a small carve-out as their own memory.
		g.Integrated = vendor == "0x8086" || (vendor == "0x1002" && g.VRAMTotal > 0 && g.VRAMTotal <= 1<<30)
		out = append(out, g)
	}
	return out
}

func readFile(p string) []byte {
	b, _ := os.ReadFile(p)
	return b
}

// parseStat reads the "cpu" lines of /proc/stat.
func parseStat(b []byte) (cpuTimes, []cpuTimes) {
	var all cpuTimes
	var cores []cpuTimes
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 5 || !strings.HasPrefix(f[0], "cpu") {
			continue
		}
		var t cpuTimes
		for i, v := range f[1:] {
			n, _ := strconv.ParseUint(v, 10, 64)
			if i >= 8 { // guest time is already counted in user time
				break
			}
			t.total += n
			if i != 3 && i != 4 { // idle and iowait
				t.busy += n
			}
		}
		if f[0] == "cpu" {
			all = t
		} else {
			cores = append(cores, t)
		}
	}
	return all, cores
}

func parseCPUInfo(b []byte) (string, int) {
	name := ""
	var mhz float64
	n := 0
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		k, v, ok := strings.Cut(sc.Text(), ":")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		switch k {
		case "model name", "Model", "Hardware":
			if name == "" {
				name = v
			}
		case "cpu MHz":
			if f, err := strconv.ParseFloat(v, 64); err == nil {
				mhz += f
				n++
			}
		}
	}
	if n > 0 {
		return cleanCPUName(name), int(mhz / float64(n))
	}
	return cleanCPUName(name), 0
}

func parseMem(b []byte) core.MemStats {
	v := map[string]uint64{}
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) >= 2 {
			n, _ := strconv.ParseUint(f[1], 10, 64)
			v[strings.TrimSuffix(f[0], ":")] = n * 1024
		}
	}
	m := core.MemStats{Total: v["MemTotal"], SwapTotal: v["SwapTotal"],
		Cached: v["Cached"] + v["Buffers"] + v["SReclaimable"], Committed: v["Committed_AS"], CommitLimit: v["CommitLimit"]}
	avail, ok := v["MemAvailable"]
	if !ok {
		avail = v["MemFree"] + v["Buffers"] + v["Cached"]
	}
	if avail <= m.Total {
		m.Used = m.Total - avail
	}
	if v["SwapFree"] <= m.SwapTotal {
		m.SwapUsed = m.SwapTotal - v["SwapFree"]
	}
	return m
}

// diskFS are the file systems worth showing; the rest (proc, tmpfs, snaps…)
// aren't drives.
var diskFS = map[string]bool{
	"ext2": true, "ext3": true, "ext4": true, "xfs": true, "btrfs": true, "zfs": true, "f2fs": true,
	"vfat": true, "exfat": true, "ntfs": true, "ntfs3": true, "fuseblk": true, "jfs": true,
	"reiserfs": true, "hfsplus": true, "bcachefs": true, "9p": true, "drvfs": true,
}

func (l *linuxReader) readDisks() []core.DiskStats {
	var out []core.DiskStats
	seen := map[string]bool{}
	sc := bufio.NewScanner(bytes.NewReader(readFile(l.mounts)))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 3 {
			continue
		}
		dev, mount, fs := f[0], unescapeMount(f[1]), f[2]
		if !diskFS[fs] && mount != "/" {
			continue
		}
		if seen[dev] || strings.HasPrefix(mount, "/snap/") || strings.HasPrefix(mount, "/boot/efi") {
			continue
		}
		total, free, ok := l.statfs(mount)
		if !ok {
			continue
		}
		seen[dev] = true
		out = append(out, core.DiskStats{Mount: mount, FS: fs, Total: total, Free: free})
	}
	sort.SliceStable(out, func(i, j int) bool { return len(out[i].Mount) < len(out[j].Mount) })
	return out
}

// unescapeMount undoes /proc/mounts' octal escapes ("\040" is a space).
func unescapeMount(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// virtualNet are interfaces whose traffic is counted again on a real one.
func virtualNet(name string) bool {
	if name == "lo" {
		return true
	}
	for _, p := range []string{"veth", "docker", "br-", "virbr", "vnet", "cni", "flannel", "lxc"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

func (l *linuxReader) readNet() (rx, tx uint64, up []string) {
	sc := bufio.NewScanner(bytes.NewReader(readFile(filepath.Join(l.proc, "net", "dev"))))
	for sc.Scan() {
		name, rest, ok := strings.Cut(sc.Text(), ":")
		if !ok {
			continue
		}
		name = strings.TrimSpace(name)
		f := strings.Fields(rest)
		if len(f) < 9 || virtualNet(name) {
			continue
		}
		r, _ := strconv.ParseUint(f[0], 10, 64)
		t, _ := strconv.ParseUint(f[8], 10, 64)
		rx += r
		tx += t
		if strings.TrimSpace(string(readFile(filepath.Join(l.sys, "class", "net", name, "operstate")))) == "up" {
			up = append(up, name)
		}
	}
	return rx, tx, up
}

func (l *linuxReader) readBattery() *core.BatteryStats {
	dirs, _ := filepath.Glob(filepath.Join(l.sys, "class", "power_supply", "*"))
	var bat *core.BatteryStats
	plugged := false
	for _, d := range dirs {
		val := func(name string) string { return strings.TrimSpace(string(readFile(filepath.Join(d, name)))) }
		switch val("type") {
		case "Mains", "USB":
			if val("online") == "1" {
				plugged = true
			}
		case "Battery":
			if bat != nil || val("scope") == "Device" { // a mouse or headset
				continue
			}
			pct, err := strconv.Atoi(val("capacity"))
			if err != nil {
				continue
			}
			status := val("status")
			bat = &core.BatteryStats{Percent: pct, Charging: status == "Charging", Plugged: status != "Discharging"}
			if status == "Discharging" {
				now, _ := strconv.ParseFloat(val("energy_now"), 64)
				rate, _ := strconv.ParseFloat(val("power_now"), 64)
				if now == 0 || rate == 0 {
					now, _ = strconv.ParseFloat(val("charge_now"), 64)
					rate, _ = strconv.ParseFloat(val("current_now"), 64)
				}
				if now > 0 && rate > 0 {
					bat.Remaining = time.Duration(now / rate * float64(time.Hour)).Round(time.Minute)
				}
			}
		}
	}
	if bat != nil && plugged {
		bat.Plugged = true
	}
	return bat
}

// readTemps takes one reading per sensor chip: the processor package, the
// SSD, the graphics card…
func (l *linuxReader) readTemps() []core.TempStats {
	chips, _ := filepath.Glob(filepath.Join(l.sys, "class", "hwmon", "hwmon*"))
	sort.Strings(chips)
	var out []core.TempStats
	seen := map[string]int{}
	for _, c := range chips {
		name := strings.TrimSpace(string(readFile(filepath.Join(c, "name"))))
		inputs, _ := filepath.Glob(filepath.Join(c, "temp*_input"))
		sort.Strings(inputs)
		best, bestLabel := -1.0, ""
		for _, in := range inputs {
			v, err := strconv.ParseFloat(strings.TrimSpace(string(readFile(in))), 64)
			if err != nil || v <= 0 {
				continue
			}
			label := strings.TrimSpace(string(readFile(strings.TrimSuffix(in, "_input") + "_label")))
			preferred := strings.HasPrefix(label, "Package") || label == "Tctl" || label == "Tdie" || label == "Composite" || label == "edge"
			if best < 0 || preferred {
				best, bestLabel = v/1000, label
				if preferred {
					break
				}
			}
		}
		if best < 0 {
			continue
		}
		label := sensorLabel(name, bestLabel)
		if seen[label]++; seen[label] > 1 {
			label += " " + strconv.Itoa(seen[label])
		}
		out = append(out, core.TempStats{Label: label, Celsius: best})
		if len(out) == 5 {
			break
		}
	}
	return out
}

func sensorLabel(chip, label string) string {
	switch chip {
	case "coretemp", "k10temp", "zenpower", "cpu_thermal", "cpu-thermal":
		return "Processor"
	case "nvme", "drivetemp":
		return "Drive"
	case "amdgpu", "nouveau", "radeon", "i915", "xe":
		return "Graphics"
	case "acpitz", "thinkpad", "dell_smm", "asus", "pch_cannonlake", "pch_skylake":
		return "Board"
	case "iwlwifi_1", "iwlwifi":
		return "Wi-Fi"
	}
	if label != "" {
		return label
	}
	return chip
}

func (l *linuxReader) readProcs() ([]rawProc, string) {
	ents, err := os.ReadDir(l.proc)
	if err != nil {
		return nil, err.Error()
	}
	page := uint64(os.Getpagesize())
	out := make([]rawProc, 0, len(ents))
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		b := readFile(filepath.Join(l.proc, e.Name(), "stat"))
		if p, ok := parseProcStat(pid, b, page); ok {
			out = append(out, p)
		}
	}
	return out, ""
}

// parseProcStat reads /proc/<pid>/stat. The name is in brackets and may
// contain spaces or brackets itself, so fields are counted from the last ")".
func parseProcStat(pid int, b []byte, page uint64) (rawProc, bool) {
	s := string(b)
	open, close := strings.IndexByte(s, '('), strings.LastIndexByte(s, ')')
	if open < 0 || close < open {
		return rawProc{}, false
	}
	f := strings.Fields(s[close+1:])
	if len(f) < 22 {
		return rawProc{}, false
	}
	num := func(i int) uint64 { n, _ := strconv.ParseUint(f[i], 10, 64); return n }
	if num(21) == 0 { // kernel threads and zombies hold no memory
		return rawProc{}, false
	}
	return rawProc{pid: pid, name: s[open+1 : close], cpu: num(11) + num(12), start: num(19), mem: num(21) * page}, true
}

func readDrivesNow() []core.DiskStats { return newReader().(*linuxReader).readDisks() }
