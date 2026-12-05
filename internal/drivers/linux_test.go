//go:build !windows

package drivers

import "testing"

func TestParseLspci(t *testing.T) {
	out := `00:02.0 VGA compatible controller: Intel Corporation UHD Graphics 620 (rev 07)
	Subsystem: Lenovo UHD Graphics 620
	Kernel driver in use: i915
	Kernel modules: i915
00:14.3 Network controller: Intel Corporation Cannon Point-LP CNVi [Wireless-AC] (rev 30)
	Subsystem: Intel Corporation Device 0034
	Kernel modules: iwlwifi
00:1f.0 ISA bridge: Intel Corporation Device 9d84 (rev 30)
	Subsystem: Lenovo Device 2292
00:1f.3 Audio device: Intel Corporation Cannon Point-LP High Definition Audio Controller (rev 30)
	Kernel driver in use: snd_hda_intel
`
	ds, probs := parseLspci(out)
	if len(ds) != 2 || ds[0].Device != "Intel Corporation UHD Graphics 620" || ds[0].Class != "Display" || ds[0].File != "i915" {
		t.Fatalf("drivers %+v", ds)
	}
	if ds[1].Class != "Sound" {
		t.Errorf("audio %+v", ds[1])
	}
	if len(probs) != 1 || probs[0].Class != "Network" || probs[0].Text == "" {
		t.Errorf("problems %+v", probs)
	}
}

func TestParseFwupd(t *testing.T) {
	us, err := parseFwupd(`{"Devices":[{"Name":"UEFI dbx","Vendor":"Linux Foundation","Releases":[{"Version":"371","Created":1700000000,"Size":14000}]},{"Name":"Nothing","Releases":[]}]}`)
	if err != nil || len(us) != 1 || us[0].Title != "UEFI dbx firmware 371" || us[0].Date != "2023-11-14" {
		t.Errorf("%+v %v", us, err)
	}
}
