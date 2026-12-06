package drivers

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

// fake is a computer for the tests; nothing it does touches this one.
type fake struct {
	ds       []core.Driver
	probs    []core.DeviceProblem
	offers   []rawOffer
	devs     []pnpDevice
	isAdmin  bool
	steps    []installMsg
	raw      rawProblems
	hist     []rawHistory
	versions string
	xml      []byte
	docs     string
	exported []string
	deleted  []string
	recycled []string
	rp       core.RestorePointResult
}

func (f *fake) inventory(context.Context) ([]core.Driver, []core.DeviceProblem, []string, error) {
	return append([]core.Driver(nil), f.ds...), f.probs, nil, nil
}
func (f *fake) search(context.Context) ([]rawOffer, []pnpDevice, bool, error) {
	return f.offers, f.devs, f.devs != nil, nil
}
func (f *fake) install(_ context.Context, ids []string, step func(installMsg)) error {
	step(installMsg{Step: "search"})
	for _, m := range f.steps {
		step(m)
	}
	return nil
}
func (f *fake) problems(context.Context) (rawProblems, error)        { return f.raw, nil }
func (f *fake) setEnabled(context.Context, string, bool) error       { return nil }
func (f *fake) removeDevice(context.Context, string) error           { return nil }
func (f *fake) history(context.Context) ([]rawHistory, error)        { return f.hist, nil }
func (f *fake) thirdPartyCount() int                                 { return 2 }
func (f *fake) enumVersions(context.Context, string) (string, error) { return f.versions, nil }
func (f *fake) infPath(inf string) string                            { return filepath.Join(f.docs, inf) }
func (f *fake) storeXML(context.Context) []byte                      { return f.xml }
func (f *fake) packageFolder(string, string) string                  { return "" }
func (f *fake) restart(int) error                                    { return nil }
func (f *fake) cancelRestart() error                                 { return nil }
func (f *fake) openDeviceManager() error                             { return nil }
func (f *fake) openRestorePoints() error                             { return nil }
func (f *fake) openFolder(string) error                              { return nil }
func (f *fake) admin() bool                                          { return f.isAdmin }
func (f *fake) caps() core.DriverCaps                                { return core.DriverCaps{Source: "Windows Update"} }
func (f *fake) documents() string                                    { return f.docs }
func (f *fake) restorePoint(context.Context, string) core.RestorePointResult {
	return f.rp
}
func (f *fake) rollback(context.Context, string, string) (bool, error) { return true, nil }
func (f *fake) exportDrivers(_ context.Context, dest string, line func(string)) (string, error) {
	for _, inf := range f.exported {
		if err := os.WriteFile(filepath.Join(dest, inf), []byte("x"), 0o644); err != nil {
			return "", err
		}
		line("Exporting driver package:   " + inf)
	}
	return "Exported 2 driver packages.", nil
}
func (f *fake) addDrivers(context.Context, string, func(string)) (int, string, error) {
	return 3010, "Added 2 driver packages.", nil
}
func (f *fake) recycle(path string) error {
	f.recycled = append(f.recycled, path)
	return os.RemoveAll(path)
}
func (f *fake) deletePackage(_ context.Context, inf string) (int, string, error) {
	f.deleted = append(f.deleted, inf)
	return 0, "Driver package deleted successfully.", nil
}

type recorder struct{ acts []core.Activity }

func (r *recorder) AddActivity(_ context.Context, a core.Activity) (int64, error) {
	r.acts = append(r.acts, a)
	return int64(len(r.acts)), nil
}

func newTest(t *testing.T, f *fake) (*Service, *recorder) {
	t.Helper()
	if f.docs == "" {
		f.docs = t.TempDir()
	}
	rec := &recorder{}
	return newService(f, t.TempDir(), rec, nil), rec
}

func TestInventoryMarksInboxAndStatus(t *testing.T) {
	s, _ := newTest(t, &fake{ds: []core.Driver{
		{Name: "WAN Miniport", Class: "net", Provider: "Microsoft", Version: "10.0", Date: "2006-06-21"},
		{Name: "GPU", Class: "Display", Provider: "NVIDIA", Version: "32.0", Date: "2026-10-14"},
		{Name: "Camera", Provider: "Azurewave", Version: "3.4", Code: 22},
		{Name: "Card", Provider: "Realtek", Version: "1.0", Code: 10},
	}, probs: []core.DeviceProblem{{Code: 28}}})
	r, err := s.Drivers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	d := r.Drivers
	if !d[0].Inbox || d[0].Class != "NET" || d[1].Inbox || d[1].Class != "DISPLAY" || d[2].Class != "OTHER" {
		t.Errorf("classes and inbox %+v", d)
	}
	if d[0].Status != "ok" || d[2].Status != "off" || d[3].Status != "err" || d[0].ID != "d0" {
		t.Errorf("status %+v", d)
	}
	if r.Problems[0].Device != "Unknown device" || r.Problems[0].Problem != "It has no driver installed." {
		t.Errorf("problem %+v", r.Problems)
	}
	if core.DriverClassName("DISPLAY") != "Display adapters" || core.DriverClassName("WEIRD") != "Weird" {
		t.Error("class names")
	}
	if a := d[1].Age(time.Date(2028, 10, 14, 0, 0, 0, 0, time.UTC)); a < 1.99 || a > 2.01 || d[0].Age(time.Now()) != -1 {
		t.Errorf("age %v", a)
	}
}

func TestIDPrefixAndVersions(t *testing.T) {
	if !idPrefix(`pci\ven_10de&dev_2d04`, `pci\ven_10de&dev_2d04&subsys_1`) || idPrefix(`acpi\int340`, `acpi\int3400`) || !idPrefix("a", "a") {
		t.Error("idPrefix")
	}
	if verFromTitle("Realtek Semiconductor Corp. - MEDIA - 6.0.9786.1") != "6.0.9786.1" || verFromTitle("Intel - HDC - Intel(R) 600 Series Chipset") != "" {
		t.Error("verFromTitle")
	}
}

// StellarHub's rules: only what Windows would install by itself, for a
// connected device, not older and of the same kind, is ticked.
func TestClassifyOffers(t *testing.T) {
	no, yes := false, true
	drivers := []core.Driver{
		{Name: "Realtek Audio", HW: `INTELAUDIO\FUNC_01&VEN_10EC&DEV_0256&SUBSYS_1`, Version: "6.0.9733.1", Date: "2025-11-20", Class: "MEDIA", Provider: "Realtek"},
		{Name: "RST VMD", HW: `PCI\VEN_8086&DEV_467F&SUBSYS_2`, Version: "19.5", Date: "2025-01-01", Class: "SCSIADAPTER"},
		{Name: "Bluetooth", HW: `USB\VID_0BDA&PID_5852&REV_1`, Version: "1.10", Date: "2026-09-01", Class: "BLUETOOTH"},
	}
	devs := []pnpDevice{
		{Present: true, Name: "Realtek Audio", HW: []string{`INTELAUDIO\FUNC_01&VEN_10EC&DEV_0256`}},
		{Present: true, Name: "RST VMD", HW: []string{`PCI\VEN_8086&DEV_467F`}},
		{Present: false, Name: "NVIDIA GeForce GT 730", HW: []string{`PCI\VEN_10DE&DEV_1287`}},
		{Present: true, Name: "Bluetooth", HW: []string{`USB\VID_0BDA&PID_5852`}},
	}
	offers := buildOffers([]rawOffer{
		{ID: "1", Title: "Realtek - MEDIA - 6.0.9786.1", HW: `INTELAUDIO\FUNC_01&VEN_10EC&DEV_0256`, Date: "2026-10-07", Class: "MEDIA", Browse: &no},
		{ID: "2", Title: "Intel - HDC - AHCI", HW: `PCI\VEN_8086&DEV_467F`, Date: "2026-04-14", Class: "HDC", Browse: &yes},
		{ID: "3", Title: "NVIDIA - Display - 23.21.13.9135", HW: `PCI\VEN_10DE&DEV_1287`, Date: "2018-03-23", Class: "Display", Browse: &no},
		{ID: "4", Title: "Realtek - Bluetooth - 1.9", HW: `USB\VID_0BDA&PID_5852`, Date: "2025-01-01", Class: "Bluetooth", Browse: &no},
		{ID: "5", Title: "Something - 1.0", HW: `ACPI\NOPE`, Class: "System"},
		{Title: "no id"},
	}, drivers, devs, true)
	if len(offers) != 5 {
		t.Fatalf("offers %+v", offers)
	}
	o := offers[0]
	if o.Present != "yes" || o.Optional || o.Older || o.ClassChange || !o.Preselect || o.Current == nil || o.Current.Version != "6.0.9733.1" || o.Ver != "6.0.9786.1" {
		t.Errorf("a plain update %+v", o)
	}
	if o := offers[1]; !o.ClassChange || !o.Optional || o.Preselect || !o.Risky() {
		t.Errorf("another kind %+v", o)
	}
	if o := offers[2]; o.Present != "no" || o.Current != nil || o.Device != "NVIDIA GeForce GT 730" || o.Preselect || !o.Risky() {
		t.Errorf("a disconnected device %+v", o)
	}
	if o := offers[3]; !o.Older || o.Preselect {
		t.Errorf("an older driver %+v", o)
	}
	if o := offers[4]; o.Present != "" || o.Current != nil || !o.Optional || o.Preselect {
		t.Errorf("no device %+v", o)
	}
}

func TestSearchIsSavedAndInstallPrunesIt(t *testing.T) {
	no := false
	id1, id2 := "11111111-1111-1111-1111-111111111111", "22222222-2222-2222-2222-222222222222"
	f := &fake{offers: []rawOffer{{ID: id1, Title: "A - 1.0", Browse: &no}, {ID: id2, Title: "B - 2.0", Browse: &no}}}
	s, rec := newTest(t, f)
	if !s.LastSearch().At.IsZero() {
		t.Fatal("searched before")
	}
	var last core.DriverSearchProgress
	r, err := s.Search(context.Background(), func(p core.DriverSearchProgress) { last = p })
	if err != nil || len(r.Updates) != 2 || last.Frac != 1 {
		t.Fatalf("search %+v %v %+v", r, err, last)
	}
	if got := s.LastSearch(); len(got.Updates) != 2 || got.At.IsZero() || got.Source != "Windows Update" {
		t.Errorf("saved %+v", got)
	}
	if _, err := s.Install(context.Background(), []string{id1}, nil); !errors.Is(err, core.ErrNeedsAdmin) {
		t.Fatalf("install without admin: %v", err)
	}
	f.isAdmin = true
	f.rp = core.RestorePointResult{OK: true, Tried: true, Reason: "created"}
	f.steps = []installMsg{{Step: "download", ID: id1}, {Step: "install", ID: id1}, {Step: "done", ID: id1, OK: true, Reboot: true},
		{Step: "download", ID: id2}, {Step: "error", ID: id2, Msg: "The download failed"}}
	var steps []string
	res, err := s.Install(context.Background(), []string{id1, id2, "not an id"}, func(st core.DriverStep) { steps = append(steps, st.ID+":"+st.Phase) })
	if err != nil {
		t.Fatal(err)
	}
	if !res.Reboot || !res.RestorePoint.OK || len(res.Results) != 2 || !res.Results[0].OK || res.Results[1].OK || res.Pending != 1 {
		t.Errorf("result %+v", res)
	}
	want := "rp:run rp:done search:search " + id1 + ":download " + id1 + ":install " + id1 + ":done " + id2 + ":download " + id2 + ":error"
	if strings.Join(steps, " ") != want {
		t.Errorf("steps\n%s\nwant\n%s", strings.Join(steps, " "), want)
	}
	if got := s.LastSearch(); len(got.Updates) != 1 || got.Updates[0].ID != id2 {
		t.Errorf("not pruned %+v", got)
	}
	if a := rec.acts[len(rec.acts)-1]; a.Kind != "drivers.install" || a.Title != "1 driver installed" || !strings.Contains(a.Summary, "Restart") {
		t.Errorf("activity %+v", a)
	}
}

func TestProblemsSplitAndExplain(t *testing.T) {
	f := &fake{raw: rawProblems{
		Errors: []rawError{{Name: "Fingerprint", Code: 28}, {Name: "Webcam", Code: 22}, {Name: "Phone", Code: 45}},
		Ghosts: []rawGhost{{Name: "Old", Last: "2026-01-01T00:00:00Z"}, {Name: "New", Last: "2026-11-01T00:00:00.0000000Z"}},
	}}
	s, _ := newTest(t, f)
	p, err := s.Problems(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Errors) != 1 || p.Errors[0].Problem != "It has no driver installed." || len(p.Disabled) != 1 || len(p.Ghosts) != 2 || p.Ghosts[0].Name != "New" {
		t.Errorf("%+v", p)
	}
	if Explain(999) != "Windows reports code 999." {
		t.Error("unknown code")
	}
}

func TestHistory(t *testing.T) {
	s, _ := newTest(t, &fake{hist: []rawHistory{
		{Date: "2026-10-02T10:00:00Z", Title: "Intel - System - 2441.6.1.0", Code: 2},
		{Date: "2026-11-09T10:00:00Z", Title: "NVIDIA - Display - 32.0.16.1742", Code: 4, HR: "80070103"},
	}})
	h, err := s.History(context.Background())
	if err != nil || len(h) != 2 {
		t.Fatal(h, err)
	}
	if h[0].Name != "NVIDIA" || h[0].Class != "Display" || h[0].Ver != "32.0.16.1742" || h[0].OK || h[0].Err != "Windows Update returned 0x80070103" {
		t.Errorf("%+v", h[0])
	}
	if !h[1].OK {
		t.Errorf("%+v", h[1])
	}
}

func TestParseVersions(t *testing.T) {
	out := `Instance ID:                PCI\VEN_10EC&DEV_C852\4&1
Device Description:         Realtek 8852CE WiFi 6E PCI-E NIC
Matching Drivers:
    Driver Name:            oem22.inf
    Original Name:          netrtwlane.inf
    Provider Name:          Realtek Semiconductor Corp.
    Class Name:             Net
    Driver Version:         09/12/2025 6001.16.159.0
    Signer Name:            Microsoft Windows Hardware Compatibility Publisher
    Driver Status:          Best Ranked / Installed
    Driver Name:            oem3.inf
    Original Name:          netrtwlane.inf
    Driver Version:         07/31/2025 6001.16.142.0
    Driver Status:          Outranked
    Driver Name:            netrtwlane601.inf
    Driver Version:         06/21/2006 10.0.26100.1
    Driver Status:          Outranked
`
	vs := parseVersions(out)
	if len(vs) != 3 {
		t.Fatalf("%+v", vs)
	}
	if vs[0].Inf != "oem22.inf" || vs[0].Original != "netrtwlane.inf" || !vs[0].Installed || vs[0].Date != "2025-09-12" || vs[0].Version != "6001.16.159.0" {
		t.Errorf("installed %+v", vs[0])
	}
	if !vs[1].Older || vs[1].Installed || vs[2].Older {
		t.Errorf("older %+v / %+v", vs[1], vs[2])
	}
}

func TestStoreKeepsWhatIsInUse(t *testing.T) {
	x := []byte(`<?xml version="1.0" encoding="utf-8"?><PnpUtil>
<Driver DriverName="oem4.inf"><OriginalName>asussci2.inf</OriginalName><ProviderName>ASUSTeK</ProviderName><ClassName>System</ClassName><DriverVersion>08/19/2026 3.1.70.0</DriverVersion></Driver>
<Driver DriverName="oem5.inf"><OriginalName>asussci2.inf</OriginalName><ProviderName>ASUSTeK</ProviderName><ClassName>System</ClassName><DriverVersion>09/14/2026 3.1.72.0</DriverVersion><Devices><Device><DeviceDescription>ASUS</DeviceDescription><Status>Started</Status></Device></Devices></Driver>
<Driver DriverName="oem6.inf"><OriginalName>asussci2.inf</OriginalName><ProviderName>ASUSTeK</ProviderName><ClassName>System</ClassName><DriverVersion>01/01/2026 3.1.60.0</DriverVersion><Devices><Device><DeviceDescription>Old one plugged</DeviceDescription></Device></Devices></Driver>
<Driver DriverName="oem7.inf"><OriginalName>cui.inf</OriginalName><ProviderName>Intel</ProviderName><ClassName>Display</ClassName><DriverVersion>01/01/2025 1.0</DriverVersion></Driver>
<Driver DriverName="oem8.inf"><OriginalName>cui.inf</OriginalName><ProviderName>Intel</ProviderName><ClassName>Display</ClassName><DriverVersion>01/01/2024 0.9</DriverVersion></Driver>
<Driver DriverName="machine.inf"><OriginalName>machine.inf</OriginalName></Driver>
</PnpUtil>`)
	f := &fake{xml: x, ds: []core.Driver{{Name: "GPU", Version: "1", Inf: "oem8.inf"}}}
	s, _ := newTest(t, f)
	st := s.Store(context.Background(), true)
	if !st.Supported || st.Packages != 5 || len(st.Old) != 1 || st.Old[0].Inf != "oem4.inf" || st.Old[0].Newer != "3.1.72.0" || st.Old[0].Date != "2026-08-19" || st.Old[0].Class != "SYSTEM" {
		t.Fatalf("%+v", st)
	}
	if _, err := s.DeletePackages(context.Background(), []string{"oem4.inf"}, nil); !errors.Is(err, core.ErrNeedsAdmin) {
		t.Fatal(err)
	}
	f.isAdmin = true
	r, err := s.DeletePackages(context.Background(), []string{"oem4.inf", "oem8.inf", "oem5.inf", "..\\x.inf"}, nil)
	if err != nil || !r.OK || r.Count != 1 || strings.Join(f.deleted, ",") != "oem4.inf" {
		t.Errorf("deleted %v %+v %v", f.deleted, r, err)
	}
	// UTF-16 with a byte order mark, as some pnputil versions write it.
	u := []byte{0xff, 0xfe}
	for _, c := range string(x) {
		u = append(u, byte(c), byte(c>>8))
	}
	f.xml = u
	if st := s.Store(context.Background(), true); st.Packages != 5 {
		t.Errorf("utf-16 %+v", st)
	}
	f.xml = nil
	if st := s.Store(context.Background(), true); st.Supported {
		t.Error("an old pnputil has no xml")
	}
}

func TestBackupRestoreAndDelete(t *testing.T) {
	f := &fake{exported: []string{"oem1.inf", "oem2.inf"}}
	s, rec := newTest(t, f)
	if _, err := s.Export(context.Background(), "", nil); !errors.Is(err, core.ErrNeedsAdmin) {
		t.Fatal(err)
	}
	f.isAdmin = true
	var last core.DriverProgress
	r, err := s.Export(context.Background(), "", func(p core.DriverProgress) { last = p })
	if err != nil || !r.OK || r.Count != 2 || last.N != 2 || last.Total != 2 {
		t.Fatalf("export %+v %v %+v", r, err, last)
	}
	if filepath.Dir(r.Path) != s.DefaultBackupDir() || !strings.HasSuffix(s.DefaultBackupDir(), filepath.Join("ATLAS", "Driver backups")) {
		t.Errorf("path %s", r.Path)
	}
	if _, err := os.Stat(filepath.Join(r.Path, partial)); err == nil {
		t.Error("the marker is left")
	}
	r2, _ := s.Export(context.Background(), "", nil)
	if r2.Path == r.Path || !strings.HasSuffix(r2.Path, "(2)") {
		t.Errorf("same minute: %s / %s", r.Path, r2.Path)
	}
	// An interrupted backup is never listed.
	broken := filepath.Join(s.DefaultBackupDir(), "broken")
	_ = os.MkdirAll(broken, 0o755)
	_ = os.WriteFile(filepath.Join(broken, "oem9.inf"), []byte("x"), 0o644)
	_ = os.WriteFile(filepath.Join(broken, partial), nil, 0o644)
	other := t.TempDir()
	r3, _ := s.Export(context.Background(), other, nil)
	bs := s.Backups()
	if len(bs) != 3 {
		t.Fatalf("backups %+v", bs)
	}
	found := false
	for _, b := range bs {
		found = found || b.Path == r3.Path
	}
	if !found {
		t.Error("a backup elsewhere is remembered")
	}
	rr, _ := s.RestoreBackup(context.Background(), r.Path, nil)
	if !rr.OK || !rr.Reboot {
		t.Errorf("restore %+v", rr)
	}
	if rr, _ := s.RestoreBackup(context.Background(), filepath.Join(other, "gone"), nil); rr.OK {
		t.Error("a missing folder")
	}
	if d, _ := s.DeleteBackup(context.Background(), other); d.OK {
		t.Error("only a backup can be deleted")
	}
	if d, _ := s.DeleteBackup(context.Background(), r.Path); !d.OK || len(f.recycled) != 1 {
		t.Errorf("delete %+v", d)
	}
	if len(s.Backups()) != 2 {
		t.Error("the deleted backup is still listed")
	}
	kinds := map[string]int{}
	for _, a := range rec.acts {
		kinds[a.Kind]++
	}
	if kinds["drivers.backup"] < 4 || kinds["drivers.restore"] != 1 {
		t.Errorf("activities %v", kinds)
	}
}

func TestRollbackOnlyToManufacturerPackages(t *testing.T) {
	f := &fake{isAdmin: true}
	s, _ := newTest(t, f)
	if r, _ := s.Rollback(context.Background(), core.Driver{Name: "x"}, "machine.inf", nil); r.OK {
		t.Error("a Windows package")
	}
	if r, _ := s.Rollback(context.Background(), core.Driver{Name: "x"}, "oem3.inf", nil); r.OK || r.Msg != "That driver is no longer on this PC." {
		t.Errorf("%+v", r)
	}
	_ = os.WriteFile(filepath.Join(f.docs, "oem3.inf"), []byte("x"), 0o644)
	if r, _ := s.Rollback(context.Background(), core.Driver{Name: "x"}, "oem3.inf", nil); !r.OK || !r.Reboot || r.RP == nil {
		t.Errorf("%+v", r)
	}
}
