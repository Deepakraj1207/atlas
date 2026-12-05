package security

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

type recorder struct{ acts []core.Activity }

func (r *recorder) AddActivity(_ context.Context, a core.Activity) (int64, error) {
	r.acts = append(r.acts, a)
	return int64(len(r.acts)), nil
}

// fakePlatform keeps settings in a map.
type fakePlatform struct {
	f       facts
	values  map[string]string // where → value; missing means not set
	locked  map[string]bool
	apps    []core.BloatApp
	removed []string
	ls      []core.Listener
	us      []core.CapabilityUse
	starts  []rawStart
	hooked  bool
	toggled []string
}

var testTweaks = []tweakDef{
	{ID: "a", Group: "privacy", Title: "Turn off the thing", Reg: []regValue{{`K`, "A", 0}, {`K`, "B", 1}}},
	{ID: "b", Group: "ads", Title: "Hide the ads", Reg: []regValue{{`K`, "C", 0}}},
}

func (p *fakePlatform) facts(context.Context) (facts, []string)             { return p.f, nil }
func (p *fakePlatform) uses(context.Context) []core.CapabilityUse           { return p.us }
func (p *fakePlatform) listeners(context.Context) ([]core.Listener, string) { return p.ls, "" }
func (p *fakePlatform) tweakDefs() []tweakDef                               { return testTweaks }

func (p *fakePlatform) readTweak(d tweakDef) (bool, bool, string) {
	for _, r := range d.Reg {
		if p.values[r.Key+`\`+r.Name] != string(rune('0'+r.Applied)) {
			return false, !p.locked[d.ID], ""
		}
	}
	return true, !p.locked[d.ID], ""
}

func (p *fakePlatform) saveTweak(d tweakDef) ([]savedValue, error) {
	var out []savedValue
	for _, r := range d.Reg {
		v, ok := p.values[r.Key+`\`+r.Name]
		out = append(out, savedValue{Where: r.Key + `\` + r.Name, Existed: ok, Value: v})
	}
	return out, nil
}

func (p *fakePlatform) setTweak(d tweakDef, apply bool, saved []savedValue, had bool) error {
	old := map[string]savedValue{}
	for _, s := range saved {
		old[s.Where] = s
	}
	for _, r := range d.Reg {
		w := r.Key + `\` + r.Name
		switch sv, ok := old[w]; {
		case apply:
			p.values[w] = string(rune('0' + r.Applied))
		case ok && sv.Existed:
			p.values[w] = sv.Value
		default:
			delete(p.values, w)
		}
	}
	return nil
}

func (p *fakePlatform) autostarts(context.Context) ([]rawStart, bool, []string) {
	return p.starts, !p.hooked, nil
}

func (p *fakePlatform) setAutostart(_ context.Context, a core.Autostart, on bool) error {
	p.toggled = append(p.toggled, fmt.Sprintf("%s=%t", a.ID, on))
	return nil
}

func (p *fakePlatform) bloat(context.Context) ([]core.BloatApp, error) { return p.apps, nil }
func (p *fakePlatform) removeApp(_ context.Context, a core.BloatApp) error {
	p.removed = append(p.removed, a.Package)
	return nil
}

func TestTweakUndoRestoresExactly(t *testing.T) {
	dir := t.TempDir()
	p := &fakePlatform{values: map[string]string{`K\A`: "1"}, locked: map[string]bool{}}
	rec := &recorder{}
	s := newService(p, dir, rec, nil)

	r, err := s.Check(context.Background())
	if err != nil || len(r.Tweaks) != 1 || r.Tweaks[0].Applied {
		t.Fatalf("tweaks = %+v, %v", r.Tweaks, err)
	}
	tw := r.Tweaks[0]
	if _, err := s.SetTweak(context.Background(), tw, true); err != nil {
		t.Fatal(err)
	}
	if p.values[`K\A`] != "0" || p.values[`K\B`] != "1" {
		t.Fatalf("after apply: %v", p.values)
	}
	// Applying twice must keep the first saved values, not the applied ones.
	if _, err := s.SetTweak(context.Background(), tw, true); err != nil {
		t.Fatal(err)
	}
	// A new service (ATLAS restarted) still knows the old values.
	s2 := newService(p, dir, rec, nil)
	if _, err := s2.SetTweak(context.Background(), tw, false); err != nil {
		t.Fatal(err)
	}
	if p.values[`K\A`] != "1" {
		t.Errorf("A = %q, want the original 1", p.values[`K\A`])
	}
	if _, ok := p.values[`K\B`]; ok {
		t.Errorf("B should be removed again, it didn't exist before")
	}
	if len(s2.loadBackups()) != 0 {
		t.Errorf("backup should be cleared after undo")
	}
	if len(rec.acts) != 3 || rec.acts[2].Kind != "settings.undo" || !strings.HasPrefix(rec.acts[2].Title, "Undid") {
		t.Errorf("activity = %+v", rec.acts)
	}
}

func TestTweakRefusedWhenLocked(t *testing.T) {
	p := &fakePlatform{values: map[string]string{}, locked: map[string]bool{"a": true}}
	rec := &recorder{}
	s := newService(p, t.TempDir(), rec, nil)
	_, err := s.SetTweak(context.Background(), core.Tweak{ID: "a", Title: "Turn off the thing"}, true)
	if err == nil || len(p.values) != 0 {
		t.Fatalf("err = %v, values = %v", err, p.values)
	}
	if rec.acts[0].Outcome != core.OutcomeFailed {
		t.Errorf("failure not recorded: %+v", rec.acts)
	}
}

func TestTweakNeedsDataFolder(t *testing.T) {
	p := &fakePlatform{values: map[string]string{}, locked: map[string]bool{}}
	s := newService(p, "", nil, nil)
	if _, err := s.SetTweak(context.Background(), core.Tweak{ID: "a", Title: "X"}, true); err == nil || len(p.values) != 0 {
		t.Fatalf("changed a setting without being able to keep the old value: %v %v", err, p.values)
	}
}

func TestRemoveApp(t *testing.T) {
	p := &fakePlatform{values: map[string]string{}, apps: []core.BloatApp{
		{Name: "Weather", Package: "w_1", CanRemove: true},
		{Name: "Cortana", Package: "c_1", CanRemove: false, Note: "System"},
	}}
	rec := &recorder{}
	s := newService(p, "", rec, nil)
	r, _ := s.Debloat(context.Background())
	if !r.Supported || r.Apps[0].Name != "Cortana" {
		t.Fatalf("debloat = %+v", r)
	}
	if _, err := s.RemoveApp(context.Background(), r.Apps[0]); err == nil {
		t.Error("removed a non-removable app")
	}
	if _, err := s.RemoveApp(context.Background(), r.Apps[1]); err != nil {
		t.Fatal(err)
	}
	if len(p.removed) != 1 || p.removed[0] != "w_1" || len(rec.acts) != 2 {
		t.Errorf("removed %v, acts %+v", p.removed, rec.acts)
	}
}

func check(cs []core.SecurityCheck, id string) core.SecurityCheck {
	for _, c := range cs {
		if c.ID == id {
			return c
		}
	}
	return core.SecurityCheck{State: "missing"}
}

func TestWindowsChecks(t *testing.T) {
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	f := facts{windows: true, bitlocker: 2,
		av:        []avProduct{{"Windows Defender", 0x061100}, {"Old AV", 0x060100}},
		firewall:  map[string]bool{"Domain": true, "Private": true, "Public": false},
		lastPatch: now.AddDate(0, 0, -100),
		uefi:      ptr(true), secureBoot: ptr(true), tpm: ptr(true), uac: ptr(false), rdp: ptr(false), smb1: ptr(false),
	}
	cs := checksFrom(f, now)
	want := map[string]core.CheckState{
		"antivirus": core.CheckGood, "firewall": core.CheckBad, "patches": core.CheckBad,
		"encryption": core.CheckWarn, "secureboot": core.CheckGood, "tpm": core.CheckGood,
		"uac": core.CheckBad, "rdp": core.CheckGood, "smb1": core.CheckGood,
	}
	for id, st := range want {
		if c := check(cs, id); c.State != st {
			t.Errorf("%s = %s (%s), want %s", id, c.State, c.Summary, st)
		}
	}
	if c := check(cs, "antivirus"); c.Summary != "Windows Defender is on" {
		t.Errorf("antivirus summary %q", c.Summary)
	}
	if c := check(cs, "firewall"); !strings.Contains(c.Summary, "Public") || c.Fix == "" {
		t.Errorf("firewall = %+v", c)
	}
	if check(cs, "autologon").State != "missing" {
		t.Error("autologon shown when off")
	}

	// Defender out of date; nothing known about the rest.
	cs = checksFrom(facts{windows: true, bitlocker: bitlockerUnknown, defender: &defenderStatus{On: true, RealTime: true, SigAge: 20}, autoLogon: true}, now)
	if c := check(cs, "antivirus"); c.State != core.CheckWarn || !strings.Contains(c.Summary, "20 days") {
		t.Errorf("defender = %+v", c)
	}
	for _, id := range []string{"firewall", "patches", "encryption", "secureboot", "tpm"} {
		if c := check(cs, id); c.State != core.CheckUnknown {
			t.Errorf("%s = %s, want unknown", id, c.State)
		}
	}
	if check(cs, "autologon").State != core.CheckBad {
		t.Error("autologon not flagged")
	}
	// Every antivirus off.
	cs = checksFrom(facts{windows: true, av: []avProduct{{"X", 0x060100}}}, now)
	if c := check(cs, "antivirus"); c.State != core.CheckBad {
		t.Errorf("all off = %+v", c)
	}
}

func TestAVState(t *testing.T) {
	cases := []struct {
		state       int
		on, current bool
	}{{0x061100, true, true}, {0x060100, false, true}, {0x061110, true, false}, {0x041000, true, true}, {0x051000, true, true}}
	for _, c := range cases {
		if avEnabled(c.state) != c.on || avCurrent(c.state) != c.current {
			t.Errorf("%#x: on %v current %v", c.state, avEnabled(c.state), avCurrent(c.state))
		}
	}
}

func TestLinuxChecks(t *testing.T) {
	cs := linuxChecks(facts{firewallName: "ufw", firewallOn: ptr(false), rootEncrypted: ptr(true), uefi: ptr(true), secureBoot: ptr(false),
		autoUpdates: ptr(true), autoHow: "unattended-upgrades", rebootNeeded: true, sshRunning: true, sshPassword: true, sshRoot: true})
	want := map[string]core.CheckState{"firewall": core.CheckWarn, "encryption": core.CheckGood, "secureboot": core.CheckInfo,
		"autoupdates": core.CheckGood, "reboot": core.CheckWarn, "ssh": core.CheckBad}
	for id, st := range want {
		if c := check(cs, id); c.State != st {
			t.Errorf("%s = %s (%s), want %s", id, c.State, c.Summary, st)
		}
	}
}

func TestPortAndUseChecks(t *testing.T) {
	ls := []core.Listener{{Port: 3389, Public: true}, {Port: 3389, Public: true, Address: "::"}, {Port: 631}, {Port: 8080, Public: true}}
	c := portCheck(ls, true)
	if c.State != core.CheckWarn || !strings.Contains(c.Summary, "Remote Desktop (3389)") || c.Detail != "Ports: 3389, 8080" {
		t.Errorf("ports = %+v", c)
	}
	if c := portCheck([]core.Listener{{Port: 631}}, true); c.State != core.CheckGood {
		t.Errorf("local only = %+v", c)
	}
	if c := portCheck(nil, false); c.State != core.CheckUnknown {
		t.Errorf("unknown = %+v", c)
	}
	if c := usesCheck([]core.CapabilityUse{{App: "Zoom", Capability: "camera", InUse: true}, {App: "Teams"}}); c.State != core.CheckWarn || !strings.Contains(c.Summary, "Zoom (camera)") {
		t.Errorf("uses = %+v", c)
	}
}

func TestCheckSortsAndCombines(t *testing.T) {
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	p := &fakePlatform{values: map[string]string{}, f: facts{windows: true},
		ls: []core.Listener{{Port: 80}, {Port: 443, Public: true}, {Port: 22, Public: true, Address: "0.0.0.0", Process: "sshd.exe"}, {Port: 22, Public: true, Address: "::", Process: "sshd.exe"}},
		us: []core.CapabilityUse{{App: "Old", LastUsed: at}, {App: "Newer", LastUsed: at.Add(time.Hour)}, {App: "Now", InUse: true}},
	}
	r, _ := newService(p, "", nil, nil).Check(context.Background())
	if len(r.Listeners) != 3 || r.Listeners[0].Port != 22 || r.Listeners[2].Port != 80 {
		t.Errorf("listeners order %+v", r.Listeners)
	}
	if r.Uses[0].App != "Now" || r.Uses[1].App != "Newer" {
		t.Errorf("uses order %+v", r.Uses)
	}
	if check(r.Checks, "ports").State == "missing" || check(r.Checks, "uses").State == "missing" {
		t.Error("ports or uses check missing")
	}
}

func TestMatchBloat(t *testing.T) {
	apps := matchBloat([]appxPackage{
		{Name: "Microsoft.BingWeather", FullName: "Microsoft.BingWeather_4.1_x64__8wekyb3d8bbwe", Family: "Microsoft.BingWeather_8wekyb3d8bbwe"},
		{Name: "Microsoft.BingWeather", FullName: "Microsoft.BingWeather_4.1_neutral__8wekyb3d8bbwe", Family: "Microsoft.BingWeather_8wekyb3d8bbwe"},
		{Name: "king.com.CandyCrushSaga", FullName: "king_1", Family: "king.com.CandyCrushSaga_kgqvnymyfvs32"},
		{Name: "Microsoft.WindowsCalculator", FullName: "calc", Family: "calc_f"},
		{Name: "Microsoft.549981C3F5F10", FullName: "cortana", Family: "cortana_f", NonRemovable: true},
	})
	if len(apps) != 3 {
		t.Fatalf("apps = %+v", apps)
	}
	if apps[0].Name != "Weather" || !apps[0].CanRemove || apps[0].StoreURL != "ms-windows-store://pdp/?PFN=Microsoft.BingWeather_8wekyb3d8bbwe" {
		t.Errorf("weather = %+v", apps[0])
	}
	if apps[1].Name != "Candy Crush Saga" {
		t.Errorf("candy = %q", apps[1].Name)
	}
	if apps[2].CanRemove || apps[2].Note == "" {
		t.Errorf("cortana = %+v", apps[2])
	}
}

func TestConsentApp(t *testing.T) {
	for in, want := range map[string]string{
		"Microsoft.WindowsCamera_8wekyb3d8bbwe":                        "Windows Camera",
		`C:#Program Files#Zoom#bin#Zoom.exe`:                           "Zoom",
		"MicrosoftTeams_8wekyb3d8bbwe":                                 "Microsoft Teams",
		`C:#Windows#System32#svchost.exe`:                              "Windows (service host)",
		"Microsoft.Windows.Photos_8wekyb3d8bbwe":                       "Photos",
		"windows.immersivecontrolpanel_cw5n1h2txyewy":                  "Settings",
		"MicrosoftWindows.Client.WebExperience_cw5n1h2txyewy":          "Widgets",
		`C:#Program Files (x86)#Microsoft#Edge#Application#msedge.exe`: "Microsoft Edge",
		`C:#Program Files#Acme#cef_server.exe`:                         "Acme Helper",
		`C:#Program Files#Other#tool.exe`:                              "tool",
	} {
		describe := func(path string) string {
			if path == `C:\Program Files\Acme\cef_server.exe` {
				return "Acme Helper"
			}
			return ""
		}
		if got := consentApp(in, describe); got != want {
			t.Errorf("consentApp(%q) = %q, want %q", in, got, want)
		}
	}
	if got := consentApp(`C:#x#cef_server.exe`, nil); got != "cef_server" {
		t.Errorf("without describe: %q", got)
	}
}

func TestParseNetstat(t *testing.T) {
	out := `
Aktive Verbindungen

  Proto  Lokale Adresse         Remoteadresse          Status           PID
  TCP    0.0.0.0:135            0.0.0.0:0              ABHÖREN          1104
  TCP    127.0.0.1:5939         0.0.0.0:0              ABHÖREN          4321
  TCP    192.168.1.5:139        0.0.0.0:0              ABHÖREN          4
  TCP    192.168.1.5:50123      52.1.1.1:443           HERGESTELLT      999
  TCP    [::]:445               [::]:0                 ABHÖREN          4
  TCP    [::1]:42050            [::]:0                 ABHÖREN          77
  TCP    0.0.0.0:135            0.0.0.0:0              ABHÖREN          1104
  UDP    0.0.0.0:500            *:*                                     3300
`
	ls := parseNetstat(out)
	if len(ls) != 5 {
		t.Fatalf("got %d: %+v", len(ls), ls)
	}
	if ls[0].Port != 135 || ls[0].PID != 1104 || !ls[0].Public {
		t.Errorf("first = %+v", ls[0])
	}
	if ls[1].Public || ls[4].Public {
		t.Error("loopback counted as public")
	}
	if ls[3].Address != "::" || ls[3].Port != 445 || !ls[3].Public {
		t.Errorf("v6 = %+v", ls[3])
	}
}

func TestPortName(t *testing.T) {
	if core.PortName(3389) != "Remote Desktop" || core.PortName(22) != "SSH" || core.PortName(12345) != "" {
		t.Error("port names")
	}
}

func TestAgo(t *testing.T) {
	for d, want := range map[int]string{0: "today", 1: "yesterday", 10: "10 days ago", 95: "3 months ago"} {
		if got := ago(d); got != want {
			t.Errorf("ago(%d) = %q", d, got)
		}
	}
}
