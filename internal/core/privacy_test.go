package core

import (
	"strings"
	"testing"
)

func TestPrivacyScoreAndFindings(t *testing.T) {
	r := &SecurityReport{
		Checks: []SecurityCheck{
			{ID: "antivirus", Title: "Antivirus", State: CheckGood, Summary: "Microsoft Defender is on"},
			{ID: "firewall", Title: "Firewall", State: CheckBad, Summary: "Off for Public networks", Fix: "Turn it on."},
			{ID: "tpm", Title: "Security chip (TPM)", State: CheckWarn, Summary: "Not found"},
			{ID: "uses", Title: "Camera, microphone and location", State: CheckInfo, Summary: "1 app used them before"},
		},
		Listeners: []Listener{
			{Proto: "TCP", Port: 445, Process: "System", Public: true},
			{Proto: "TCP", Port: 27036, Process: "steam.exe", Public: true},
		},
		Tweaks: []Tweak{
			{ID: "adid", Title: "Advertising ID", Tracking: true, Recommend: true, CanChange: true, Weight: 2},
			{ID: "diag", Title: "Optional diagnostic data", Tracking: true, Recommend: true, CanChange: false, Weight: 2},
			{ID: "launch", Title: "App launch tracking", Tracking: true, Recommend: true, CanChange: true, Weight: 1, Applied: true},
			{ID: "location", Title: "Location for apps", Tracking: true, CanChange: true},
		},
	}
	a := &AutostartReport{HooksOK: true, Items: []Autostart{
		{Name: "Bad", Risk: RiskHigh, Enabled: true},
		{Name: "Off", Risk: RiskHigh, Enabled: false},
		{Name: "Odd", Risk: RiskMedium, Enabled: true},
	}}
	fs, passed := PrivacyFindings(r, a)
	var ids []string
	for _, f := range fs {
		ids = append(ids, f.ID+"/"+f.Tab)
	}
	// Bad first (heaviest first), then warnings, then information.
	if got := strings.Join(ids, " "); got != "firewall/Protection persist-high/Auto-starts tpm/Protection listen/Network tracking/Tracking persist-med/Auto-starts" {
		t.Errorf("findings: %s", got)
	}
	// 100 - (8 high + 15 firewall + 2 steam + 2 tpm + 2 advertising ID + 1 medium)
	if s := PrivacyScore(fs); s != 70 {
		t.Errorf("score %d", s)
	}
	if v := PrivacyVerdict(70); v != "Some things need your attention" {
		t.Errorf("verdict %q", v)
	}
	for _, f := range fs {
		if f.ID == "tracking" && (len(f.Fix) != 1 || f.Fix[0].ID != "adid" || f.Title != "Windows shares more than it needs: 1 setting") {
			t.Errorf("tracking finding %+v", f)
		}
	}
	for _, want := range []string{"Antivirus: Microsoft Defender is on", "Nothing is using your camera or microphone right now", "Sign-in and program launch hooks at their defaults"} {
		found := false
		for _, p := range passed {
			found = found || p == want
		}
		if !found {
			t.Errorf("passed lacks %q: %q", want, passed)
		}
	}
	if PrivacyScore([]PrivacyFinding{{Weight: 300}}) != 5 {
		t.Error("the score never goes below 5")
	}
}
