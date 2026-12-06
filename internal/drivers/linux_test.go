//go:build !windows

package drivers

import "testing"

func TestParseLspci(t *testing.T) {
	out := `00:02.0 VGA compatible controller [0300]: Intel Corporation UHD Graphics 620 [8086:5917] (rev 07)
	Subsystem: Lenovo UHD Graphics 620 [17aa:2258]
	Kernel driver in use: i915
	Kernel modules: i915
00:14.3 Network controller [0280]: Intel Corporation Cannon Point-LP CNVi [Wireless-AC] [8086:9df0] (rev 30)
	Subsystem: Intel Corporation Device 0034
	Kernel modules: iwlwifi
00:1f.0 ISA bridge [0601]: Intel Corporation Device 9d84 [8086:9d84] (rev 30)
	Subsystem: Lenovo Device 2292
00:1f.3 Audio device [0403]: Intel Corporation Cannon Point-LP High Definition Audio Controller [8086:9dc8] (rev 30)
	Kernel driver in use: snd_hda_intel
`
	ds, probs := parseLspci(out)
	if len(ds) != 2 || ds[0].Name != "Intel Corporation UHD Graphics 620" || ds[0].Class != "DISPLAY" || ds[0].Service != "i915" ||
		ds[0].HW != `PCI\VEN_8086&DEV_5917` || ds[0].Instance != "pci:00:02.0" || ds[0].Version == "" {
		t.Fatalf("drivers %+v", ds)
	}
	if ds[1].Class != "MEDIA" {
		t.Errorf("audio %+v", ds[1])
	}
	if len(probs) != 1 || probs[0].Class != "NET" || probs[0].Code != 28 {
		t.Errorf("problems %+v", probs)
	}
}

func TestParseFwupd(t *testing.T) {
	us, err := parseFwupd(`{"Devices":[{"Name":"UEFI dbx","Vendor":"Linux Foundation","DeviceId":"abc","Flags":["needs-reboot"],"Releases":[{"Version":"371","Created":1700000000,"Size":14000}]},{"Name":"Nothing","Releases":[]}]}`)
	if err != nil || len(us) != 1 || us[0].ID != "abc" || us[0].Date != "2023-11-14" || !us[0].Reboot || verFromTitle(us[0].Title) != "" && us[0].Title == "" {
		t.Errorf("%+v %v", us, err)
	}
}
