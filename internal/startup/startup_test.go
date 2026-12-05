package startup

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

func TestApprovedValues(t *testing.T) {
	if !approvedEnabled(nil) || !approvedEnabled([]byte{2, 0, 0, 0}) || !approvedEnabled([]byte{6}) {
		t.Error("missing, 02 and 06 mean on")
	}
	if approvedEnabled([]byte{3}) || approvedEnabled([]byte{7}) {
		t.Error("03 and 07 mean off")
	}
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	off := approvedValue(false, now)
	if len(off) != 12 || approvedEnabled(off) {
		t.Fatalf("% x", off)
	}
	// 2026-12-04 12:00 UTC as a FILETIME.
	want := uint64(now.Unix())*10_000_000 + 116444736000000000
	var got uint64
	for i := 7; i >= 0; i-- {
		got = got<<8 | uint64(off[4+i])
	}
	if got != want {
		t.Errorf("time %d, want %d", got, want)
	}
	if on := approvedValue(true, now); !approvedEnabled(on) || len(on) != 12 {
		t.Errorf("% x", on)
	}
}

func TestDesktopFiles(t *testing.T) {
	d := parseDesktop([]byte("[Desktop Entry]\nName=Sync\nExec=/usr/bin/sync-app --tray %U\nX-GNOME-Autostart-enabled=false\n[Desktop Action x]\nName=Other\nHidden=true\n"))
	if d.name != "Sync" || d.exec != "/usr/bin/sync-app --tray" || d.hidden || !d.gnomeOff || d.enabled() {
		t.Errorf("%+v", d)
	}
	in := []byte("# comment\n[Desktop Entry]\nName=Sync\nExec=sync\n\n[Desktop Action x]\nName=Other\n")
	out := string(setDesktopKey(in, "Hidden", "true"))
	if out != "# comment\n[Desktop Entry]\nName=Sync\nExec=sync\nHidden=true\n\n[Desktop Action x]\nName=Other\n" {
		t.Errorf("insert:\n%s", out)
	}
	out = string(setDesktopKey([]byte(out), "Hidden", "false"))
	if !strings.Contains(out, "Hidden=false") || strings.Count(out, "Hidden") != 1 || !strings.Contains(out, "# comment") {
		t.Errorf("replace:\n%s", out)
	}
	if out := string(setDesktopKey([]byte("Name=x\n"), "Hidden", "true")); !strings.HasPrefix(out, "[Desktop Entry]\nHidden=true") {
		t.Errorf("no group:\n%s", out)
	}
}

type fakeSource struct {
	items []core.StartupItem
	err   error
	sets  int
}

func (f *fakeSource) list() ([]core.StartupItem, []string) { return f.items, []string{"x"} }
func (f *fakeSource) set(core.StartupItem, bool, time.Time) error {
	f.sets++
	return f.err
}

type recorder struct{ acts []core.Activity }

func (r *recorder) AddActivity(_ context.Context, a core.Activity) (int64, error) {
	r.acts = append(r.acts, a)
	return int64(len(r.acts)), nil
}

func TestServiceRecordsAndRefuses(t *testing.T) {
	src := &fakeSource{items: []core.StartupItem{{Name: "zoom"}, {Name: "Discord"}, {Name: "backup"}}}
	rec := &recorder{}
	s := newService(src, rec, nil)
	r, _ := s.ListStartup(context.Background())
	if r.Items[0].Name != "backup" || r.Items[1].Name != "Discord" || len(r.Problems) != 1 {
		t.Errorf("sorted ignoring case: %+v", r.Items)
	}
	msg, err := s.SetStartupEnabled(context.Background(), core.StartupItem{Name: "Discord", CanToggle: true}, false)
	if err != nil || msg != "Discord will no longer start when you sign in." || rec.acts[0].Kind != "startup.disable" || rec.acts[0].Outcome != core.OutcomeSuccess {
		t.Errorf("%q %v %+v", msg, err, rec.acts)
	}
	_, err = s.SetStartupEnabled(context.Background(), core.StartupItem{Name: "Antivirus", Note: "Run ATLAS as administrator to change it."}, false)
	if err == nil || src.sets != 1 || rec.acts[1].Outcome != core.OutcomeFailed || !strings.Contains(rec.acts[1].Summary, "administrator") {
		t.Errorf("%v %d %+v", err, src.sets, rec.acts)
	}
	src.err = errors.New("access is denied")
	if _, err := s.SetStartupEnabled(context.Background(), core.StartupItem{Name: "x", CanToggle: true}, true); err == nil || rec.acts[2].Kind != "startup.enable" {
		t.Errorf("%v", err)
	}
}
