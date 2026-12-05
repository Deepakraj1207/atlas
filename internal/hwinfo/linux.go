//go:build linux

package hwinfo

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

// roots can point at a fake tree in tests.
type roots struct{ sys, proc, etc string }

var root = roots{sys: "/sys", proc: "/proc", etc: "/etc"}

func readHardware(ctx context.Context) (core.Hardware, error) {
	h := core.Hardware{Disks: root.disks(), Battery: root.battery(), Adapters: root.adapters()}
	h.Problems = append(h.Problems, "Memory modules: Linux shows them only to administrators (dmidecode)")
	return h, nil
}

func read(p string) string {
	b, _ := os.ReadFile(p)
	return strings.TrimSpace(string(b))
}

func readUint(p string) uint64 {
	n, _ := strconv.ParseUint(read(p), 10, 64)
	return n
}

func (r roots) disks() []core.PhysicalDisk {
	ents, _ := os.ReadDir(filepath.Join(r.sys, "block"))
	var out []core.PhysicalDisk
	for _, e := range ents {
		n := e.Name()
		skip := false
		for _, p := range []string{"loop", "ram", "zram", "dm-", "md", "sr", "fd", "nbd"} {
			skip = skip || strings.HasPrefix(n, p)
		}
		dir := filepath.Join(r.sys, "block", n)
		size := readUint(filepath.Join(dir, "size")) * 512
		if skip || size == 0 {
			continue
		}
		vendor := read(filepath.Join(dir, "device", "vendor"))
		if strings.HasPrefix(vendor, "0x") { // a PCI vendor number (virtio), not a name
			vendor = ""
		}
		d := core.PhysicalDisk{Name: strings.Join(strings.Fields(vendor+" "+read(filepath.Join(dir, "device", "model"))), " "), Size: size}
		if d.Name == "" {
			d.Name = n
		}
		switch read(filepath.Join(dir, "queue", "rotational")) {
		case "0":
			d.Media = "SSD"
		case "1":
			d.Media = "HDD"
		}
		link, _ := os.Readlink(dir)
		switch {
		case strings.HasPrefix(n, "nvme"):
			d.Bus = "NVMe"
		case strings.Contains(link, "/usb"):
			d.Bus = "USB"
		case strings.HasPrefix(n, "mmcblk"):
			d.Bus = "SD"
		case strings.HasPrefix(n, "vd"):
			d.Bus = "Virtual"
		case strings.HasPrefix(n, "sd"):
			d.Bus = "SATA"
		}
		d.Removable = read(filepath.Join(dir, "removable")) == "1" || d.Bus == "USB" || d.Bus == "SD"
		out = append(out, d)
	}
	return out
}

func (r roots) battery() *core.BatteryDetails {
	bats, _ := filepath.Glob(filepath.Join(r.sys, "class", "power_supply", "BAT*"))
	for _, b := range bats {
		if read(filepath.Join(b, "type")) != "Battery" {
			continue
		}
		d := &core.BatteryDetails{Maker: read(filepath.Join(b, "manufacturer")), Model: read(filepath.Join(b, "model_name"))}
		if v := readUint(filepath.Join(b, "energy_full_design")); v > 0 { // µWh
			d.Design, d.Full = v/1000, readUint(filepath.Join(b, "energy_full"))/1000
		} else if v := readUint(filepath.Join(b, "charge_full_design")); v > 0 { // µAh × µV
			volts := readUint(filepath.Join(b, "voltage_min_design"))
			d.Design, d.Full = v*volts/1e9, readUint(filepath.Join(b, "charge_full"))*volts/1e9
		}
		if c, err := strconv.Atoi(read(filepath.Join(b, "cycle_count"))); err == nil && c > 0 {
			d.Cycles = c
		}
		if d.Design == 0 && d.Cycles == 0 {
			return nil
		}
		return d
	}
	return nil
}

func (r roots) adapters() []core.NetAdapter {
	ifs, _ := net.Interfaces()
	gw := r.gateways()
	dns := r.nameservers()
	var out []core.NetAdapter
	for _, i := range ifs {
		if i.Flags&net.FlagLoopback != 0 {
			continue
		}
		dir := filepath.Join(r.sys, "class", "net", i.Name)
		a := core.NetAdapter{Name: i.Name, Up: i.Flags&net.FlagUp != 0 && read(filepath.Join(dir, "operstate")) != "down", Kind: "Other", MAC: i.HardwareAddr.String()}
		if _, err := os.Stat(filepath.Join(dir, "wireless")); err == nil {
			a.Kind = "Wi-Fi"
		} else if _, err := os.Stat(filepath.Join(dir, "device")); err == nil {
			a.Kind = "Wired"
		}
		addrs, _ := i.Addrs()
		for _, ad := range addrs {
			if ipn, ok := ad.(*net.IPNet); ok && !ipn.IP.IsLinkLocalUnicast() {
				a.IPs = append(a.IPs, ipn.IP.String())
			}
		}
		a.Gateways = gw[i.Name]
		if len(a.Gateways) > 0 {
			a.DNS = dns
		}
		if mbps, err := strconv.ParseInt(read(filepath.Join(dir, "speed")), 10, 64); err == nil && mbps > 0 && a.Up {
			a.LinkBps = uint64(mbps) * 1_000_000
		}
		if a.Kind == "Other" && len(a.IPs) == 0 {
			continue
		}
		out = append(out, a)
	}
	return out
}

// gateways reads the default routes of /proc/net/route.
func (r roots) gateways() map[string][]string {
	out := map[string][]string{}
	b, _ := os.ReadFile(filepath.Join(r.proc, "net", "route"))
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 3 || f[1] != "00000000" || f[2] == "00000000" {
			continue
		}
		raw, err := hex.DecodeString(f[2])
		if err != nil || len(raw) != 4 {
			continue
		}
		ip := make(net.IP, 4)
		binary.BigEndian.PutUint32(ip, binary.LittleEndian.Uint32(raw))
		out[f[0]] = append(out[f[0]], ip.String())
	}
	return out
}

func (r roots) nameservers() []string {
	var out []string
	b, _ := os.ReadFile(filepath.Join(r.etc, "resolv.conf"))
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) >= 2 && f[0] == "nameserver" {
			out = append(out, f[1])
		}
	}
	return out
}

func fastStartup() bool { return false }

// readEvents reads the journal's critical and error messages since then.
// An ordinary user sees the system's messages only when in the
// systemd-journal or adm group.
func readEvents(ctx context.Context, since time.Time) ([]core.HealthEvent, error) {
	path, err := exec.LookPath("journalctl")
	if err != nil {
		return nil, errors.New("this system has no systemd journal to read")
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "--no-pager", "-q", "-o", "json", "-p", "0..3", "-n", "2000",
		"--since", since.Format("2006-01-02 15:04:05")).Output()
	if err != nil {
		return nil, errors.New("the system journal couldn't be read")
	}
	return parseJournal(out), nil
}

func parseJournal(b []byte) []core.HealthEvent {
	var out []core.HealthEvent
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		var e map[string]any
		if json.Unmarshal(sc.Bytes(), &e) != nil {
			continue
		}
		str := func(k string) string {
			switch v := e[k].(type) {
			case string:
				return v
			case []any: // a message that isn't valid text comes as bytes
				var bs []byte
				for _, x := range v {
					if f, ok := x.(float64); ok {
						bs = append(bs, byte(f))
					}
				}
				return strings.ToValidUTF8(string(bs), "�")
			}
			return ""
		}
		src := str("SYSLOG_IDENTIFIER")
		if src == "" {
			src = str("_COMM")
		}
		if src == "" {
			src = "kernel"
		}
		lvl := 2
		if p, _ := strconv.Atoi(str("PRIORITY")); p <= 2 {
			lvl = 1
		}
		us, _ := strconv.ParseInt(str("__REALTIME_TIMESTAMP"), 10, 64)
		out = append(out, core.HealthEvent{Source: src, Level: lvl, Message: str("MESSAGE"), Last: time.UnixMicro(us)})
	}
	return out
}
