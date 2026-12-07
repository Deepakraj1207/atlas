package backups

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

func TestParseTime(t *testing.T) {
	want := time.Date(2026, 11, 18, 21, 30, 12, 123456000, time.UTC)
	for _, s := range []string{"20261118163012.123456-300", "/Date(1795037412123)/", "2026-11-18T21:30:12.123456Z", "2026-11-18T22:30:12.123456+01:00"} {
		got, ok := parseTime(s)
		if !ok || !got.Truncate(time.Millisecond).Equal(want.Truncate(time.Millisecond)) || (s[0] != '/' && !got.Equal(want)) {
			t.Errorf("parseTime(%q) = %v, %v; want %v", s, got, ok, want)
		}
	}
	if _, ok := parseTime("yesterday"); ok {
		t.Error("an unreadable date was read")
	}
}

func TestParsePointsNewestFirst(t *testing.T) {
	n := func(i int) *int { return &i }
	got := parsePoints([]rawPoint{{Seq: n(3), Desc: "a", Type: n(12), T: "20261118163012.000000+000"}, {Desc: "no seq"}, {Seq: n(7), Desc: "b"}})
	if len(got) != 2 || got[0].Seq != 7 || got[1].Seq != 3 || got[1].Type != 12 || got[0].Type != -1 {
		t.Fatalf("points: %+v", got)
	}
}

func TestParseSPPClients(t *testing.T) {
	got := parseSPPClients([]string{`\\?\Volume{56580811-AAAA-4bbb-8ccc-0123456789AB}\:(C%3A)`, `\\?\Volume{11111111-2222-3333-4444-555555555555}\`, "junk"})
	if got["56580811-aaaa-4bbb-8ccc-0123456789ab"] != "C:" || len(got) != 2 {
		t.Fatalf("clients: %v", got)
	}
	if d, ok := got["11111111-2222-3333-4444-555555555555"]; !ok || d != "" {
		t.Fatalf("a volume without a letter: %q %v", d, ok)
	}
}

func TestParseSize(t *testing.T) {
	cases := map[string]int64{
		"4.66 GB (5%)": 5003636900, "4,66 GB": 5003636900, "0 bytes": 0, "512 KB": 524288, "1,5 Go": 1610612736,
		"1.024,5 MB": 1074266112, "1,024.5 MB": 1074266112, "UNBOUNDED": -1, "37 octets": 37,
	}
	for in, want := range cases {
		if got := parseSize(in); got != want {
			t.Errorf("parseSize(%q) = %d, want %d", in, got, want)
		}
	}
	if parsePct("4.66 GB (5%)") != 5 || parsePct("1 GB (2,5 %)") != 2.5 || parsePct("UNBOUNDED") != -1 {
		t.Error("parsePct")
	}
}

const shadowText = `vssadmin 1.1 - Volume Shadow Copy Service administrative command-line tool
(C) Copyright 2001-2013 Microsoft Corp.

Shadow Copy Storage association
   For volume: (C:)\\?\Volume{56580811-aaaa-4bbb-8ccc-0123456789ab}\
   Shadow Copy Storage volume: (C:)\\?\Volume{56580811-aaaa-4bbb-8ccc-0123456789ab}\
   Used Shadow Copy Storage space: 3,40 GB (0%)
   Allocated Shadow Copy Storage space: 3,62 GB (0%)
   Maximum Shadow Copy Storage space: 47,6 GB (5%)

Association de stockage pour cliché instantané
   Pour le volume : (D:)\\?\Volume{11111111-2222-3333-4444-555555555555}\
   Volume de stockage : (D:)\\?\Volume{11111111-2222-3333-4444-555555555555}\
   Espace utilisé : 0 octets (0%)
   Espace alloué : 0 octets (0%)
   Espace maximal : UNBOUNDED
`

func TestParseShadowStorage(t *testing.T) {
	got := parseShadowStorage(shadowText)
	if len(got) != 2 {
		t.Fatalf("associations: %+v", got)
	}
	c := got[0]
	if c.Drive != "C:" || c.On != "C:" || c.Vol != "56580811-aaaa-4bbb-8ccc-0123456789ab" || c.MaxPct != 5 || c.Max != 51110110822 || c.Used != 3650722202 {
		t.Errorf("C: %+v", c)
	}
	if d := got[1]; d.Drive != "D:" || d.Used != 0 || d.Max != 0 {
		t.Errorf("D: (unbounded is no limit) %+v", d)
	}
}

func TestStorageFromCIM(t *testing.T) {
	u := func(v uint64) *uint64 { return &v }
	got := storageFromCIM([]cimStorage{{Vol: `\\?\Volume{56580811-AAAA-4bbb-8ccc-0123456789ab}\`, Used: u(10), Alloc: u(20), Max: u(unbounded)}, {Vol: "nope"}})
	if len(got) != 1 || got[0].Max != 0 || got[0].Used != 10 || got[0].Vol != "56580811-aaaa-4bbb-8ccc-0123456789ab" {
		t.Fatalf("%+v", got)
	}
}

const sysVol = "56580811-aaaa-4bbb-8ccc-0123456789ab"

func TestMatchShadowsOnlyWhenUnambiguous(t *testing.T) {
	at := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	pts := []core.RestorePoint{{Seq: 3, At: at}, {Seq: 2, At: at.Add(-48 * time.Hour)}, {Seq: 1, At: at.Add(-48*time.Hour + time.Minute)}}
	vol := `\\?\Volume{` + sysVol + `}\`
	sh := []rawShadow{
		{ID: "{AAAAAAAA-0000-0000-0000-000000000001}", Vol: vol, T: at.Add(30 * time.Second).Format(time.RFC3339)},
		{ID: "{AAAAAAAA-0000-0000-0000-000000000002}", Vol: vol, T: at.Add(-48*time.Hour + 30*time.Second).Format(time.RFC3339)},
		{ID: "{AAAAAAAA-0000-0000-0000-000000000003}", Vol: `\\?\Volume{11111111-2222-3333-4444-555555555555}\`, T: at.Format(time.RFC3339)},
	}
	got := matchShadows(pts, sh, sysVol, 2*time.Minute)
	if got[3] != "aaaaaaaa-0000-0000-0000-000000000001" {
		t.Errorf("point 3: %q", got[3])
	}
	if _, ok := got[2]; ok {
		t.Error("two points within the tolerance of one shadow: must stay unpaired")
	}
	if _, ok := got[1]; ok {
		t.Error("ambiguous point 1 was paired")
	}
}

// ---- the service, over a fake Windows ----

type fakeWin struct {
	adm, pol  bool
	svc       map[string]string
	prot      map[string]string
	points    []core.RestorePoint
	perr      string
	stor      []storage
	shadows   []rawShadow
	created   []string
	createRes core.RestorePointResult
	enabled   []string
	resized   []int
	removed   []string
	sr        []int
	opened    []string
}

func (f *fakeWin) supported() bool              { return true }
func (f *fakeWin) admin() bool                  { return f.adm }
func (f *fakeWin) systemDrive() string          { return "C:" }
func (f *fakeWin) services() map[string]string  { return f.svc }
func (f *fakeWin) policy() bool                 { return f.pol }
func (f *fakeWin) protected() map[string]string { return f.prot }
func (f *fakeWin) fixedDrives() []string        { return []string{"D:", "C:"} }
func (f *fakeWin) total(d string) int64         { return 1000 << 30 }
func (f *fakeWin) open(p string) error          { f.opened = append(f.opened, p); return nil }
func (f *fakeWin) volumeGUID(d string) string {
	if d == "C:" {
		return sysVol
	}
	return "11111111-2222-3333-4444-555555555555"
}

func (f *fakeWin) query(context.Context) ([]core.RestorePoint, string, []storage, []rawShadow) {
	if f.perr != "" {
		return nil, f.perr, f.stor, nil
	}
	return append([]core.RestorePoint{}, f.points...), "", f.stor, f.shadows
}

func (f *fakeWin) create(_ context.Context, d string) core.RestorePointResult {
	f.created = append(f.created, d)
	return f.createRes
}

func (f *fakeWin) enable(_ context.Context, d string) string {
	f.enabled = append(f.enabled, d)
	f.prot[f.volumeGUID(d)] = d
	return ""
}

func (f *fakeWin) resize(_ context.Context, _ string, pct int) (bool, string) {
	f.resized = append(f.resized, pct)
	return true, ""
}

func (f *fakeWin) removeShadow(_ context.Context, id string) (bool, string) {
	f.removed = append(f.removed, id)
	f.drop(id)
	return true, ""
}

func (f *fakeWin) srRemove(seq int) error {
	f.sr = append(f.sr, seq)
	var keep []core.RestorePoint
	for _, p := range f.points {
		if p.Seq != seq {
			keep = append(keep, p)
		}
	}
	f.points = keep
	return nil
}

func (f *fakeWin) drop(id string) {
	for _, s := range f.shadows {
		if strings.Contains(strings.ToLower(s.ID), id) {
			t, _ := parseTime(s.T)
			var keep []core.RestorePoint
			for _, p := range f.points {
				if d := p.At.Sub(t); d > 2*time.Minute || d < -2*time.Minute {
					keep = append(keep, p)
				}
			}
			f.points = keep
		}
	}
}

type recs struct{ got []core.Activity }

func (r *recs) AddActivity(_ context.Context, a core.Activity) (int64, error) {
	r.got = append(r.got, a)
	return int64(len(r.got)), nil
}

func newFake() *fakeWin {
	return &fakeWin{adm: true, svc: map[string]string{"VSS": "manual", "swprv": "manual"}, prot: map[string]string{sysVol: "C:"},
		createRes: core.RestorePointResult{OK: true, Tried: true, Reason: "created"}}
}

func TestStatusNormalModeHidesPoints(t *testing.T) {
	f := newFake()
	f.adm = false
	st := newService(f, Deps{}).Status(context.Background(), nil)
	if st.Admin || st.Points != nil || len(st.Drives) != 2 || st.Drives[0].Drive != "C:" || st.Drives[0].Enabled != nil {
		t.Fatalf("normal mode: %+v", st)
	}
}

func TestStatusAdmin(t *testing.T) {
	f := newFake()
	at := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	f.points = []core.RestorePoint{{Seq: 5, Desc: "ATLAS: before installing drivers", At: at}}
	f.shadows = []rawShadow{{ID: "{AAAAAAAA-0000-0000-0000-000000000001}", Vol: `\\?\Volume{` + sysVol + `}\`, T: at.Format(time.RFC3339)}}
	f.stor = []storage{{Vol: sysVol, Used: 3 << 30, Max: 50 << 30, MaxPct: -1}}
	st := newService(f, Deps{}).Status(context.Background(), nil)
	c := st.SystemDriveRow()
	if c == nil || c.Enabled == nil || !*c.Enabled || c.Max != 50<<30 || c.MaxPct != 5 {
		t.Fatalf("C: %+v", c)
	}
	if d := st.Drives[1]; d.Enabled == nil || *d.Enabled || d.Max != -1 {
		t.Fatalf("D: %+v", d)
	}
	if len(st.Points) != 1 || st.Points[0].Shadow != "aaaaaaaa-0000-0000-0000-000000000001" {
		t.Fatalf("points: %+v", st.Points)
	}
	f.perr = "Access is denied"
	if st := newService(f, Deps{}).Status(context.Background(), nil); st.Error != "Access is denied" || st.Points == nil || len(st.Points) != 0 {
		t.Fatalf("error: %+v", st)
	}
}

func TestCreatePointPrechecksAndRecords(t *testing.T) {
	cases := []struct {
		name   string
		change func(*fakeWin)
		reason string
	}{
		{"normal mode", func(f *fakeWin) { f.adm = false }, "needs_admin"},
		{"policy", func(f *fakeWin) { f.pol = true }, "policy"},
		{"VSS off", func(f *fakeWin) { f.svc["VSS"] = "disabled" }, "service_disabled"},
		{"protection off", func(f *fakeWin) { f.prot = map[string]string{} }, "protection_off"},
	}
	for _, c := range cases {
		f := newFake()
		c.change(f)
		r := &recs{}
		res := newService(f, Deps{Rec: r}).CreatePoint(context.Background(), "x", nil)
		if res.OK || res.Reason != c.reason || len(f.created) != 0 {
			t.Errorf("%s: %+v, created %v", c.name, res, f.created)
		}
		if len(r.got) != 1 || r.got[0].Outcome != core.OutcomeFailed {
			t.Errorf("%s: not recorded as failed: %+v", c.name, r.got)
		}
	}
	f := newFake()
	r := &recs{}
	res := newService(f, Deps{Rec: r}).CreatePoint(context.Background(), "  Before   a game  ", nil)
	if !res.OK || len(f.created) != 1 || f.created[0] != "Before a game" {
		t.Fatalf("create: %+v %v", res, f.created)
	}
	newService(f, Deps{}).CreatePoint(context.Background(), "", nil)
	if f.created[1] != ManualName {
		t.Fatalf("unnamed: %q", f.created[1])
	}
	if r.got[0].Title != "Restore point created" || r.got[0].Summary != "Before a game" {
		t.Fatalf("record: %+v", r.got[0])
	}
}

func TestProtect(t *testing.T) {
	f := newFake()
	f.prot = map[string]string{}
	r := &recs{}
	s := newService(f, Deps{Rec: r})
	res := s.Protect(context.Background(), "c", 99, nil)
	if !res.OK || len(f.enabled) != 1 || f.resized[0] != 50 || res.Msg != "System Protection is on for C:." {
		t.Fatalf("protect: %+v %v %v", res, f.enabled, f.resized)
	}
	res = s.Protect(context.Background(), "C:", 8, nil)
	if !res.OK || len(f.enabled) != 1 || f.resized[1] != 8 || r.got[1].Title != "Space for restore points changed" {
		t.Fatalf("resize only: %+v %v", res, r.got)
	}
	if res := s.Protect(context.Background(), "Z:", 8, nil); res.OK || res.Msg != "That drive is not available." {
		t.Fatalf("unknown drive: %+v", res)
	}
	f.adm = false
	if res := s.Protect(context.Background(), "C:", 8, nil); res.Reason != "needs_admin" {
		t.Fatalf("normal mode: %+v", res)
	}
}

func TestDeletePointOnlyThatOne(t *testing.T) {
	at := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	f := newFake()
	f.points = []core.RestorePoint{{Seq: 9, Desc: "nine", At: at}, {Seq: 8, Desc: "eight", At: at.Add(-72 * time.Hour)}}
	f.shadows = []rawShadow{{ID: "{AAAAAAAA-0000-0000-0000-000000000009}", Vol: `\\?\Volume{` + sysVol + `}\`, T: at.Format(time.RFC3339)}}
	s := newService(f, Deps{})
	if res := s.DeletePoint(context.Background(), 9, "{BBBBBBBB-0000-0000-0000-000000000000}", nil); res.OK || !strings.Contains(res.Msg, "list changed") {
		t.Fatalf("a changed list must stop it: %+v", res)
	}
	res := s.DeletePoint(context.Background(), 9, "aaaaaaaa-0000-0000-0000-000000000009", nil)
	if !res.OK || len(f.removed) != 1 || len(f.sr) != 0 || len(f.points) != 1 || f.points[0].Seq != 8 {
		t.Fatalf("by its shadow: %+v removed %v points %v", res, f.removed, f.points)
	}
	res = s.DeletePoint(context.Background(), 8, "", nil)
	if !res.OK || len(f.sr) != 1 || f.sr[0] != 8 || len(f.points) != 0 {
		t.Fatalf("without a shadow: %+v %v", res, f.sr)
	}
	if res := s.DeletePoint(context.Background(), 8, "", nil); res.OK || res.Msg != "That restore point no longer exists." {
		t.Fatalf("gone: %+v", res)
	}
}

// ---- ATLAS's own backups ----

type fakeDrivers struct {
	core.DriverService
	list    []core.DriverBackup
	deleted []string
	dir     string
}

func (f *fakeDrivers) Backups() []core.DriverBackup { return f.list }
func (f *fakeDrivers) DefaultBackupDir() string     { return f.dir }
func (f *fakeDrivers) DeleteBackup(_ context.Context, p string) (core.DriverResult, error) {
	f.deleted = append(f.deleted, p)
	return core.DriverResult{OK: true}, nil
}

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestOwnBackups(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "optimizer", "registry", "20261101T120000", "manifest.json"), `[{"k":"HKCU\\A"},{"k":"HKCU\\B"},{"k":"HKCU\\C"},{"k":"HKCU\\D"}]`)
	write(t, filepath.Join(dir, "optimizer", "services", "20261105T080000.000000000.json"), `{"at":"2026-11-05T08:00:00Z","units":{"WerSvc":{},"DiagTrack":{}},"names":[]}`)
	write(t, filepath.Join(dir, "optimizer", "cleanup.json"), `{}`)
	drv := &fakeDrivers{list: []core.DriverBackup{{Path: filepath.Join(dir, "drv", "2026-11-03"), Count: 80, Bytes: 2 << 30, Date: time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC)}}}
	q := func() []core.QuarantineSession {
		return []core.QuarantineSession{{ID: "s1", Program: "Reader", Mode: "quarantine", Count: 3, Size: 400}, {ID: "s2", Program: "Gone", Mode: "delete"}}
	}
	o := newService(newFake(), Deps{DataDir: dir, Drivers: drv, Quarantine: q, QuarantineDir: filepath.Join(dir, "remover", "quarantine")}).Own()
	if len(o.Optimizer) != 2 || o.Optimizer[0].Kind != core.OwnOptServices || o.Optimizer[1].Kind != core.OwnOptRegistry {
		t.Fatalf("optimizer (newest first, no cleanup.json): %+v", o.Optimizer)
	}
	if s := o.Optimizer[0]; s.Count != 2 || strings.Join(s.Sample, ",") != "DiagTrack,WerSvc" {
		t.Errorf("services: %+v", s)
	}
	if r := o.Optimizer[1]; r.Count != 4 || len(r.Sample) != 3 || !r.At.Equal(time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)) {
		t.Errorf("registry: %+v", r)
	}
	if len(o.Drivers) != 1 || o.Drivers[0].Size != 2<<30 || len(o.Quarantine) != 1 || o.Quarantine[0].Program != "Reader" {
		t.Fatalf("drivers/quarantine: %+v %+v", o.Drivers, o.Quarantine)
	}
}

func TestDeleteOwnOnlyListedAndNeverQuarantine(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "optimizer", "services", "20261105T080000.json"), `{"units":{}}`)
	drv := &fakeDrivers{list: []core.DriverBackup{{Path: filepath.Join(dir, "drv", "a")}}}
	var binned []string
	r := &recs{}
	s := newService(newFake(), Deps{DataDir: dir, Drivers: drv, Rec: r, Recycle: func(p string) error {
		binned = append(binned, p)
		if strings.Contains(p, "fail") {
			return errors.New("no")
		}
		return nil
	}})
	done, failed := s.DeleteOwn(context.Background(), []string{"opt-services|20261105T080000", "driver|" + drv.list[0].Path, "quarantine|s1", "opt-registry|../../etc"}, nil)
	if len(done) != 2 || len(failed) != 2 || len(binned) != 1 || len(drv.deleted) != 1 {
		t.Fatalf("done %v failed %v binned %v drivers %v", done, failed, binned, drv.deleted)
	}
	if len(r.got) != 1 || r.got[0].Outcome != core.OutcomePartial {
		t.Fatalf("record: %+v", r.got)
	}
}

func TestOpenPathOnlyInsideBackups(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "optimizer", "services", "x.json"), "{}")
	f := newFake()
	s := newService(f, Deps{DataDir: dir})
	if err := s.OpenPath(filepath.Join(dir, "optimizer", "services", "x.json")); err != nil || len(f.opened) != 1 {
		t.Fatalf("inside: %v", err)
	}
	if err := s.OpenPath(filepath.Join(dir, "elsewhere")); err == nil {
		t.Fatal("outside was opened")
	}
	if err := s.OpenPath(filepath.Join(dir, "optimizer", "..", "x")); err == nil {
		t.Fatal("a .. path was opened")
	}
}
