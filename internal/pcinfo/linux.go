//go:build linux

package pcinfo

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/deepakraj1207/atlas/internal/core"
)

// root is where /sys and /proc are read from (tests replace it).
var root = "/"

func read(p string) string {
	b, err := os.ReadFile(filepath.Join(root, p))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// query reads the same facts as the Windows script from the firmware's
// tables (/sys/class/dmi/id), /proc and /sys. It only reads.
func query(ctx context.Context) (raw, error) {
	var r raw
	dmi := "sys/class/dmi/id/"
	r.Maker, r.Model, r.Family, r.SKU = read(dmi+"sys_vendor"), read(dmi+"product_name"), read(dmi+"product_family"), read(dmi+"product_sku")
	r.Board, r.BoardMaker, r.BIOS = read(dmi+"board_name"), read(dmi+"board_vendor"), read(dmi+"bios_version")
	if n, err := strconv.Atoi(read(dmi + "chassis_type")); err == nil {
		r.Chassis = []int{n}
	}
	r.CPU = cpuInfo(read("proc/cpuinfo"))
	r.Build = read("proc/sys/kernel/osrelease")
	r.GPUs = gpus(ctx)
	r.Disks = disks()
	r.Audio = audio(read("proc/asound/cards"))
	r.Nets = nets()
	for _, b := range batteries() {
		r.Battery = true
		r.BatteryPct, _ = strconv.Atoi(read(filepath.Join(b, "capacity")))
		st := read(filepath.Join(b, "status"))
		r.Plugged = st == "Charging" || st == "Full" || st == "Not charging"
		break
	}
	if r.CPU.Name == "" && r.Model == "" {
		return r, errors.New("couldn't read this computer's details")
	}
	return r, nil
}

func cpuInfo(s string) rawCPU {
	var c rawCPU
	cores := map[string]bool{}
	phys, core := "", ""
	for _, l := range strings.Split(s, "\n") {
		k, v, ok := strings.Cut(l, ":")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		switch k {
		case "model name", "Model":
			if c.Name == "" {
				c.Name = v
			}
		case "processor":
			c.Threads++
		case "physical id":
			phys = v
		case "core id":
			core = v
			cores[phys+"/"+core] = true
		case "cache size":
			if f := strings.Fields(v); len(f) > 0 {
				c.L3, _ = strconv.Atoi(f[0])
			}
		}
	}
	c.Cores = len(cores)
	if c.Cores == 0 {
		c.Cores = c.Threads
	}
	if b := read("sys/devices/system/cpu/cpu0/cpufreq/cpuinfo_max_freq"); b != "" {
		if khz, err := strconv.Atoi(b); err == nil {
			c.MaxMHz = khz / 1000
		}
	}
	return c
}

var lspciVGA = regexp.MustCompile(`(?i)"(VGA compatible controller|3D controller|Display controller)" "([^"]*)" "([^"]*)"`)

// gpus are the display controllers lspci names.
func gpus(ctx context.Context) []rawGPU {
	path, err := exec.LookPath("lspci")
	if err != nil {
		return nil
	}
	out, err := exec.CommandContext(ctx, path, "-mm").Output()
	if err != nil {
		return nil
	}
	var gs []rawGPU
	for _, m := range lspciVGA.FindAllStringSubmatch(string(out), -1) {
		vendor := m[2]
		for _, x := range []string{" Corporation", " Corp.", ", Inc.", " Inc."} {
			vendor = strings.TrimSuffix(vendor, x)
		}
		if strings.Contains(vendor, "[AMD/ATI]") {
			vendor = "AMD"
		}
		name := m[3]
		if i := strings.Index(name, "["); i >= 0 && strings.HasSuffix(name, "]") {
			name = name[i+1 : len(name)-1]
		}
		gs = append(gs, rawGPU{Name: strings.TrimSpace(vendor + " " + name)})
	}
	return gs
}

func disks() []rawDisk {
	var ds []rawDisk
	ents, _ := os.ReadDir(filepath.Join(root, "sys/block"))
	for i, e := range ents {
		n := e.Name()
		if strings.HasPrefix(n, "loop") || strings.HasPrefix(n, "ram") || strings.HasPrefix(n, "zram") || strings.HasPrefix(n, "dm-") || strings.HasPrefix(n, "sr") {
			continue
		}
		sectors, _ := strconv.ParseUint(read("sys/block/"+n+"/size"), 10, 64)
		if sectors == 0 {
			continue
		}
		d := rawDisk{ID: strconv.Itoa(i), Name: read("sys/block/" + n + "/device/model"), Size: sectors * 512}
		if read("sys/block/"+n+"/queue/rotational") == "1" {
			d.Media = "HDD"
		} else {
			d.Media = "SSD"
		}
		if strings.HasPrefix(n, "nvme") {
			d.Bus = "NVMe"
		}
		ds = append(ds, d)
	}
	return ds
}

var asoundCard = regexp.MustCompile(`(?m)^\s*\d+\s+\[[^\]]*\]:\s*[^-]*-\s*(.+)$`)

func audio(s string) []string {
	var out []string
	for _, m := range asoundCard.FindAllStringSubmatch(s, -1) {
		out = append(out, strings.TrimSpace(m[1]))
	}
	return out
}

func nets() []rawNet {
	var out []rawNet
	ents, _ := os.ReadDir(filepath.Join(root, "sys/class/net"))
	for _, e := range ents {
		n := e.Name()
		base := "sys/class/net/" + n
		if _, err := os.Stat(filepath.Join(root, base, "device")); err != nil {
			continue // virtual
		}
		if read(base+"/operstate") != "up" {
			continue
		}
		r := rawNet{Name: n, Media: "802.3"}
		if _, err := os.Stat(filepath.Join(root, base, "wireless")); err == nil {
			r.Name, r.Media = "Wi-Fi ("+n+")", "Native 802.11"
		} else {
			r.Name = "Ethernet (" + n + ")"
		}
		if mbps, err := strconv.ParseUint(read(base+"/speed"), 10, 64); err == nil && mbps > 0 && mbps < 1<<20 {
			r.Speed = linkSpeed(mbps * 1e6)
		}
		out = append(out, r)
	}
	return out
}

func batteries() []string {
	var out []string
	ents, _ := os.ReadDir(filepath.Join(root, "sys/class/power_supply"))
	for _, e := range ents {
		p := "sys/class/power_supply/" + e.Name()
		if read(p+"/type") == "Battery" && read(p+"/scope") != "Device" {
			out = append(out, p)
		}
	}
	return out
}

// readHealth: StellarHub's health card reads Windows' Security Center and
// device problems; Linux has neither.
func readHealth(ctx context.Context) (core.PCHealth, error) { return core.PCHealth{}, nil }
