package optimizer

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

type fakeRec struct{ acts []core.Activity }

func (f *fakeRec) AddActivity(_ context.Context, a core.Activity) (int64, error) {
	f.acts = append(f.acts, a)
	return int64(len(f.acts)), nil
}

type fakePlatform struct {
	st       map[string]unit
	prn      []string
	prnOK    bool
	block    string
	perfErr  error
	setKey   string
	restored []string
}

func (f *fakePlatform) catalogue() []entry { return windowsServices }
func (f *fakePlatform) units(_ context.Context, names []string) (map[string]unit, error) {
	out := map[string]unit{}
	for _, n := range names {
		if u, ok := f.st[n]; ok {
			out[n] = u
		}
	}
	return out, nil
}
func (f *fakePlatform) printers(context.Context) ([]string, bool) { return f.prn, f.prnOK }
func (f *fakePlatform) admin() bool                               { return f.block == "" }
func (f *fakePlatform) blocked() string                           { return f.block }
func (f *fakePlatform) elevation() core.Elevation                 { return core.ElevationAdmin }
func (f *fakePlatform) set(u unit, to core.ServiceStart) []core.Command {
	return scSet(u, to)
}
func (f *fakePlatform) restore(u unit) []core.Command {
	f.restored = append(f.restored, u.Name)
	return scRestore(u)
}
func (f *fakePlatform) repairs() []repairDef {
	return windowsRepairs(f.block == "", "D:", "/data/network")
}
func (f *fakePlatform) perf(context.Context) (core.PerfState, error) {
	return core.PerfState{AC: "balanced"}, nil
}
func (f *fakePlatform) setPerf(_ context.Context, key, _ string) error {
	f.setKey = key
	return f.perfErr
}
func (f *fakePlatform) restorePoint(context.Context, string) error { return nil }

func newFake(t *testing.T) (*Service, *fakePlatform, *fakeRec) {
	t.Helper()
	p := &fakePlatform{prnOK: true, st: map[string]unit{
		"DiagTrack":      {Name: "DiagTrack", Start: auto, Running: true},
		"Fax":            {Name: "Fax", Start: manual},
		"Spooler":        {Name: "Spooler", Start: auto, Running: true},
		"WSearch":        {Name: "WSearch", Start: auto, Delayed: true, Running: true},
		"XblAuthManager": {Name: "XblAuthManager", Start: manual},
		"XboxGipSvc":     {Name: "XboxGipSvc", Start: auto, Running: true},
		"MapsBroker":     {Name: "MapsBroker", Start: manual},
	}}
	rec := &fakeRec{}
	s := newService(p, t.TempDir(), rec, nil)
	s.now = func() time.Time { return time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC) }
	return s, p, rec
}

func find(r core.ServicesReport, id string) (core.OptService, bool) {
	for _, s := range r.Items {
		if s.ID == id {
			return s, true
		}
	}
	return core.OptService{}, false
}

func TestServicesFollowStellarHub(t *testing.T) {
	s, p, _ := newFake(t)
	r, err := s.Services(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Items) != 6 {
		t.Fatalf("only the services on this computer are listed: %d", len(r.Items))
	}
	x, _ := find(r, "Xbox")
	if x.Start != auto || !x.Running || len(x.Units) != 2 {
		t.Errorf("Xbox: the most started of its services counts: %+v", x)
	}
	if w, _ := find(r, "WSearch"); !w.Delayed {
		t.Error("delayed start not seen")
	}
	sp, _ := find(r, "Spooler")
	if sp.Balanced != manual || !strings.Contains(sp.Desc, "no printers") {
		t.Errorf("no printers: Balanced sets printing to manual: %+v", sp)
	}
	var ids []string
	for _, x := range r.Pending("bal") {
		ids = append(ids, x.ID)
	}
	if !slices.Equal(ids, []string{"DiagTrack", "Fax", "Spooler"}) {
		t.Errorf("balanced pending: %v", ids)
	}
	p.prn = []string{"HP LaserJet"}
	r, _ = s.Services(context.Background())
	if sp, _ := find(r, "Spooler"); sp.Balanced != "" || !strings.Contains(sp.Warn, "HP LaserJet") {
		t.Errorf("printers installed: leave it: %+v", sp)
	}
	p.prn, p.prnOK = nil, false
	r, _ = s.Services(context.Background())
	if sp, _ := find(r, "Spooler"); sp.Balanced != "" {
		t.Errorf("printers unknown: never switched off by a profile: %+v", sp)
	}
}

func TestServicesBackupFirstThenUndo(t *testing.T) {
	s, p, rec := newFake(t)
	ctx := context.Background()
	steps, err := s.ServicesSteps(ctx, map[string]core.ServiceStart{"DiagTrack": disabled, "Xbox": manual, "Nope": disabled})
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) != 2 || steps[0].Label != "Windows telemetry: disabled" || steps[0].Action != core.ActionServices {
		t.Fatalf("steps: %+v", steps)
	}
	if got := steps[0].Commands; len(got) != 2 || got[0].String() != "sc.exe config DiagTrack start= disabled" || got[1].String() != "sc.exe stop DiagTrack" {
		t.Errorf("disable and stop a running service: %v", got)
	}
	if ids := s.backups(); len(ids) != 1 {
		t.Fatalf("backup saved before anything runs: %v", ids)
	}
	b, _ := s.load(s.backups()[0])
	if len(b.Units) != 3 || b.Units["XboxGipSvc"].Start != auto {
		t.Errorf("backup: %+v", b)
	}
	res := []core.StepResult{{Step: steps[0], Status: core.StepDone}, {Step: steps[1], Status: core.StepDone}}
	if sum, _ := s.Record(ctx, res); !strings.Contains(sum, "2 of 2 changed") {
		t.Errorf("summary: %s", sum)
	}
	if r, _ := s.Services(ctx); r.Undo != 1 {
		t.Errorf("one change can be undone: %d", r.Undo)
	}
	undo, err := s.UndoSteps(ctx, "")
	if err != nil || len(undo) != 3 || undo[0].Action != core.ActionUndo {
		t.Fatalf("undo: %v %+v", err, undo)
	}
	if !slices.Contains(p.restored, "XboxGipSvc") {
		t.Errorf("restored: %v", p.restored)
	}
	var ur []core.StepResult
	for _, st := range undo {
		ur = append(ur, core.StepResult{Step: st, Status: core.StepDone})
	}
	_, _ = s.Record(ctx, ur)
	if len(s.backups()) != 0 {
		t.Error("an undo that worked drops its backup")
	}
	if len(rec.acts) != 2 || rec.acts[0].Kind != "optimizer.services" || rec.acts[1].Kind != "optimizer.undo" {
		t.Errorf("recorded: %+v", rec.acts)
	}
}

func TestNothingChangedDropsTheBackup(t *testing.T) {
	s, _, rec := newFake(t)
	ctx := context.Background()
	steps, _ := s.ServicesSteps(ctx, map[string]core.ServiceStart{"Fax": disabled})
	_, _ = s.Record(ctx, []core.StepResult{{Step: steps[0], Status: core.StepStopped}})
	if len(s.backups()) != 0 || rec.acts[0].Outcome != core.OutcomeFailed {
		t.Errorf("backups %v, outcome %s", s.backups(), rec.acts[0].Outcome)
	}
	steps, _ = s.ServicesSteps(ctx, map[string]core.ServiceStart{"Fax": disabled})
	_, _ = s.Record(ctx, []core.StepResult{{Step: steps[0], Status: core.StepDone}})
	if _, err := s.UndoSteps(ctx, "20000101T000000.000000000"); err == nil {
		t.Error("a backup that isn't there was undone")
	}
	undo, err := s.UndoSteps(ctx, s.backups()[0])
	if err != nil || len(undo) != 1 {
		t.Fatalf("undo by id: %v %+v", err, undo)
	}
	_, _ = s.Record(ctx, []core.StepResult{{Step: undo[0], Status: core.StepFailed}})
	if len(s.backups()) != 1 {
		t.Error("an undo that didn't work keeps the saved values")
	}
}

func TestBlockedChangesNothing(t *testing.T) {
	s, p, _ := newFake(t)
	p.block = "Start ATLAS as administrator."
	if _, err := s.ServicesSteps(context.Background(), map[string]core.ServiceStart{"Fax": disabled}); err == nil {
		t.Fatal("not blocked")
	}
	if len(s.backups()) != 0 {
		t.Error("a backup was made for a blocked change")
	}
	if _, err := s.RepairSteps("sfc"); err == nil || !strings.Contains(err.Error(), "administrator") {
		t.Errorf("sfc without administrator: %v", err)
	}
	if st, err := s.RepairSteps("explorer"); err != nil || len(st) != 1 {
		t.Errorf("explorer needs nothing special: %v", err)
	}
}

func TestNoDataFolderNoChange(t *testing.T) {
	p := &fakePlatform{st: map[string]unit{"Fax": {Name: "Fax", Start: manual}}}
	s := newService(p, "", nil, nil)
	if _, err := s.ServicesSteps(context.Background(), map[string]core.ServiceStart{"Fax": disabled}); err == nil {
		t.Error("changed without a backup")
	}
}

func TestWindowsCommands(t *testing.T) {
	cases := []struct {
		u    unit
		to   core.ServiceStart
		want string
	}{
		{unit{Name: "Fax", Start: manual}, disabled, "sc.exe config Fax start= disabled"},
		{unit{Name: "WSearch", Start: auto, Running: true}, manual, "sc.exe config WSearch start= demand"},
		{unit{Name: "SysMain", Start: manual}, auto, "sc.exe config SysMain start= auto | sc.exe start SysMain"},
	}
	for _, c := range cases {
		var got []string
		for _, cmd := range scSet(c.u, c.to) {
			got = append(got, cmd.String())
		}
		if strings.Join(got, " | ") != c.want {
			t.Errorf("%s → %s: %v", c.u.Name, c.to, got)
		}
	}
	var got []string
	for _, cmd := range scRestore(unit{Name: "WSearch", Start: auto, Delayed: true, Running: true}) {
		got = append(got, cmd.String())
	}
	if strings.Join(got, " | ") != "sc.exe config WSearch start= delayed-auto | sc.exe start WSearch" {
		t.Errorf("restore keeps the delayed start: %v", got)
	}
	got = nil
	for _, cmd := range scRestore(unit{Name: "Fax", Start: manual}) {
		got = append(got, cmd.String())
	}
	if strings.Join(got, " | ") != "sc.exe config Fax start= demand" {
		t.Errorf("a stopped manual service stays stopped: %v", got)
	}
	if ok, _ := scSet(unit{Name: "X", Running: true}, disabled)[1].Interpret(1062); !ok {
		t.Error("a service that had already stopped is fine")
	}
}

func TestRepairsFollowStellarHub(t *testing.T) {
	rs := windowsRepairs(true, "D:", "/data/network")
	var ids []string
	for _, r := range rs {
		ids = append(ids, r.ID)
		if r.Title == "" || r.Desc == "" || r.When == "" || r.Duration == "" || r.Command == "" {
			t.Errorf("%s: missing text", r.ID)
		}
	}
	if !slices.Equal(ids, []string{"sfc", "dism", "chkdsk", "wu", "net", "icons", "explorer"}) {
		t.Errorf("order: %v", ids)
	}
	cmds, _ := rs[2].commands()
	if cmds[0].String() != "chkdsk D: /scan" {
		t.Errorf("chkdsk checks the system drive: %v", cmds)
	}
	net := rs[4]
	if !net.Reboot || net.Warn == "" {
		t.Error("network reset warns and needs a restart")
	}
	cmds, _ = net.commands()
	if len(cmds) != 4 || !strings.Contains(cmds[0].Args[len(cmds[0].Args)-1], "/data/network") || cmds[3].String() != "netsh int ip reset" {
		t.Errorf("network settings are saved first: %v", cmds)
	}
	if _, err := windowsRepairs(true, "", "")[4].commands(); err == nil {
		t.Error("no place to save the network settings: the reset doesn't start")
	}
}

func TestSetPerfIsRecorded(t *testing.T) {
	s, p, rec := newFake(t)
	if sum, err := s.SetPerf(context.Background(), "ac", "best"); err != nil || sum != "Power mode when plugged in: best performance." {
		t.Errorf("%q %v", sum, err)
	}
	p.perfErr = errors.New("needs administrator rights")
	if _, err := s.SetPerf(context.Background(), "hags", "true"); err == nil {
		t.Error("error lost")
	}
	if len(rec.acts) != 2 || rec.acts[1].Outcome != core.OutcomeFailed || p.setKey != "hags" {
		t.Errorf("recorded: %+v", rec.acts)
	}
}

func TestBackupsAreNewestFirst(t *testing.T) {
	s, _, _ := newFake(t)
	for i := range 3 {
		at := time.Date(2026, 12, 5, 10, i, 0, 0, time.UTC)
		if _, err := s.save(backup{At: at}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.save(backup{At: time.Date(2026, 12, 5, 10, 2, 0, 0, time.UTC)}); err != nil {
		t.Fatal(err)
	}
	ids := s.backups()
	if len(ids) != 4 || !strings.HasPrefix(ids[0], "20261205T100200") {
		t.Errorf("ids: %v", ids)
	}
	if _, err := os.Stat(filepath.Join(s.dir, ids[0]+".json")); err != nil {
		t.Error(err)
	}
}
