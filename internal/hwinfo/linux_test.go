//go:build linux

package hwinfo

import (
	"os"
	"path/filepath"
	"testing"
)

func put(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLinuxDisksBatteryAndRoutes(t *testing.T) {
	dir := t.TempDir()
	r := roots{sys: filepath.Join(dir, "sys"), proc: filepath.Join(dir, "proc"), etc: filepath.Join(dir, "etc")}
	put(t, filepath.Join(r.sys, "block", "nvme0n1", "size"), "1953525168\n")
	put(t, filepath.Join(r.sys, "block", "nvme0n1", "device", "model"), "Samsung SSD 980 PRO 1TB\n")
	put(t, filepath.Join(r.sys, "block", "nvme0n1", "queue", "rotational"), "0\n")
	put(t, filepath.Join(r.sys, "block", "loop0", "size"), "100\n")
	put(t, filepath.Join(r.sys, "block", "sda", "size"), "0\n") // an empty card reader
	ds := r.disks()
	if len(ds) != 1 || ds[0].Name != "Samsung SSD 980 PRO 1TB" || ds[0].Media != "SSD" || ds[0].Bus != "NVMe" || ds[0].Size != 1953525168*512 {
		t.Fatalf("%+v", ds)
	}

	b := filepath.Join(r.sys, "class", "power_supply", "BAT0")
	put(t, filepath.Join(b, "type"), "Battery\n")
	put(t, filepath.Join(b, "energy_full_design"), "57000000\n")
	put(t, filepath.Join(b, "energy_full"), "48450000\n")
	put(t, filepath.Join(b, "cycle_count"), "312\n")
	put(t, filepath.Join(b, "manufacturer"), "SMP\n")
	bat := r.battery()
	if bat == nil || bat.Design != 57000 || bat.Full != 48450 || bat.Cycles != 312 || bat.Maker != "SMP" {
		t.Fatalf("%+v", bat)
	}
	put(t, filepath.Join(b, "energy_full_design"), "")
	put(t, filepath.Join(b, "charge_full_design"), "5000000\n") // µAh
	put(t, filepath.Join(b, "charge_full"), "4000000\n")
	put(t, filepath.Join(b, "voltage_min_design"), "11400000\n") // µV
	if bat := r.battery(); bat == nil || bat.Design != 57000 || bat.Full != 45600 {
		t.Fatalf("charge-based %+v", bat)
	}

	put(t, filepath.Join(r.proc, "net", "route"), "Iface\tDestination\tGateway \tFlags\nwlp2s0\t00000000\t0101A8C0\t0003\nwlp2s0\t0001A8C0\t00000000\t0001\n")
	if g := r.gateways(); len(g["wlp2s0"]) != 1 || g["wlp2s0"][0] != "192.168.1.1" {
		t.Fatalf("%v", g)
	}
	put(t, filepath.Join(r.etc, "resolv.conf"), "# comment\nnameserver 1.1.1.1\nnameserver 9.9.9.9\nsearch lan\n")
	if n := r.nameservers(); len(n) != 2 || n[1] != "9.9.9.9" {
		t.Fatalf("%v", n)
	}
}

func TestJournalLines(t *testing.T) {
	b := []byte(`{"PRIORITY":"3","SYSLOG_IDENTIFIER":"systemd","MESSAGE":"Failed to start foo.service.","__REALTIME_TIMESTAMP":"1764900000000000"}
{"PRIORITY":"2","_COMM":"kernel","MESSAGE":[104,105],"__REALTIME_TIMESTAMP":"1764900001000000"}
not json
`)
	evs := parseJournal(b)
	if len(evs) != 2 || evs[0].Source != "systemd" || evs[0].Level != 2 || evs[1].Message != "hi" || evs[1].Level != 1 || evs[1].Last.Unix() != 1764900001 {
		t.Fatalf("%+v", evs)
	}
}
