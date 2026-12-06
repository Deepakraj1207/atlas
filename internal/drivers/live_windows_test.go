//go:build windows

package drivers

import (
	"context"
	"testing"
	"time"
)

// Every read-only call on this computer. Nothing here changes anything:
// build machines run as administrator, so no change is ever tried.
func TestDriversReadThisComputer(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()
	s := New(t.TempDir(), nil, nil)
	start := time.Now()
	r, err := s.Drivers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("inventory in %v", time.Since(start))
	if len(r.Drivers) == 0 {
		t.Fatal("no drivers")
	}
	dated, inbox := 0, 0
	for i, d := range r.Drivers {
		if d.Date != "" {
			dated++
			if d.Date < "1990" || d.Date > time.Now().AddDate(1, 0, 0).Format("2006") {
				t.Errorf("impossible date %s for %s", d.Date, d.Name)
			}
		}
		if d.Inbox {
			inbox++
		}
		if d.Name == "" || d.Version == "" || d.Instance == "" || d.Status == "" {
			t.Errorf("incomplete driver %+v", d)
		}
		if i < 30 {
			t.Logf("%-18s %-45.45s %-22.22s %-16s %s inbox=%v inf=%s hw=%.40s", d.Class, d.Name, d.Provider, d.Version, d.Date, d.Inbox, d.Inf, d.HW)
		}
	}
	if dated == 0 {
		t.Error("no driver has a date")
	}
	if inbox == 0 {
		t.Error("no driver is marked as included with Windows")
	}
	t.Logf("%d drivers, %d problems", len(r.Drivers), len(r.Problems))

	p, err := s.Problems(ctx)
	t.Logf("problems: %d errors, %d disabled, %d disconnected, err %v", len(p.Errors), len(p.Disabled), len(p.Ghosts), err)
	for _, g := range p.Ghosts[:min(5, len(p.Ghosts))] {
		t.Logf("disconnected: %s (%s) last %v", g.Name, g.Class, g.Last)
	}

	for _, d := range r.Drivers {
		if oemOnlyRE.MatchString(d.Inf) {
			vs, err := s.Versions(ctx, d.Instance)
			t.Logf("versions of %s: %+v err %v", d.Name, vs, err)
			if err == nil && len(vs) == 0 {
				t.Errorf("no versions for %s (%s)", d.Name, d.Inf)
			}
			break
		}
	}

	st := s.Store(ctx, true)
	t.Logf("driver store: supported=%v packages=%d old=%d (%.1f MB) %s", st.Supported, st.Packages, len(st.Old), st.MB, st.Msg)
	t.Logf("backups: %d in %s; %d manufacturer drivers", len(s.Backups()), s.DefaultBackupDir(), s.p.thirdPartyCount())

	// Windows Update may be slow or turned off on build machines: report, don't fail.
	h, err := s.History(ctx)
	t.Logf("history: %d entries, err %v", len(h), err)
	sr, err := s.Search(ctx, nil)
	t.Logf("search: %d offers, err %v", len(sr.Updates), err)
	for _, o := range sr.Updates {
		t.Logf("offer: %s present=%s optional=%v older=%v kind=%v preselect=%v", o.Title, o.Present, o.Optional, o.Older, o.ClassChange, o.Preselect)
	}
	if err == nil && s.LastSearch().At.IsZero() {
		t.Error("the search wasn't saved")
	}
}
