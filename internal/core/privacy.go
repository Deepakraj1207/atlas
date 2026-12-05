package core

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// This file is the Privacy & Security overview: every area's problems as
// findings, each with a weight, and a score out of 100. It follows
// StellarHub's engine/privacy.py (score, findings and their weights),
// adapted to what ATLAS checks.

// PrivacyFinding is one problem the overview lists.
type PrivacyFinding struct {
	ID string
	// Area is "protection", "permissions", "network", "tracking" or
	// "autostarts"; Tab is the tab that shows it.
	Area, Tab string
	Severity  CheckState // CheckBad, CheckWarn or CheckInfo
	Weight    float64
	Title     string
	Desc      string
	// Fix lists the settings "Fix what is safe" turns off. Only tracking
	// settings are fixed from the overview: they need no restart, break
	// nothing and can be turned back on.
	Fix []Tweak
}

// PrivacyTabs names each area's tab, in StellarHub's words.
var PrivacyTabs = map[string]string{
	"protection": "Protection", "permissions": "App permissions", "network": "Network",
	"tracking": "Tracking", "autostarts": "Auto-starts",
}

// checkWeights is what a check takes off the score in each state
// (StellarHub's protection and network weights).
var checkWeights = map[string]map[CheckState]float64{
	"antivirus":   {CheckBad: 30, CheckWarn: 8},
	"firewall":    {CheckBad: 15, CheckWarn: 5},
	"patches":     {CheckBad: 15, CheckWarn: 6},
	"autoupdates": {CheckBad: 15, CheckWarn: 6},
	"reboot":      {CheckWarn: 4},
	"encryption":  {CheckBad: 6, CheckWarn: 6},
	"secureboot":  {CheckBad: 6, CheckWarn: 6},
	"tpm":         {CheckWarn: 2},
	"uac":         {CheckBad: 20, CheckWarn: 12},
	"autologon":   {CheckBad: 8},
	"rdp":         {CheckWarn: 6},
	"smb1":        {CheckBad: 6},
	"ssh":         {CheckBad: 10, CheckWarn: 5},
	"ports":       {CheckWarn: 6},
}

// CheckArea is the area (and tab) a security check belongs to.
func CheckArea(id string) string {
	switch id {
	case "rdp", "smb1", "ssh", "ports":
		return "network"
	case "uses":
		return "permissions"
	}
	return "protection"
}

// systemListeners are Windows' own programs; StellarHub doesn't count them
// as "apps that accept connections".
var systemListeners = map[string]bool{
	"system": true, "svchost.exe": true, "lsass.exe": true, "wininit.exe": true, "services.exe": true,
	"spoolsv.exe": true, "searchindexer.exe": true, "systemd": true, "systemd-resolved": true, "cupsd": true,
	"avahi-daemon": true, "sshd": true, "rpcbind": true, "chronyd": true, "dnsmasq": true,
}

// PrivacyFindings turns the checks, the tracking settings and the
// auto-starts into findings, most serious first, and lists what passed.
// Either report may be nil (not checked yet).
func PrivacyFindings(r *SecurityReport, a *AutostartReport) (found []PrivacyFinding, passed []string) {
	if r != nil {
		for _, c := range r.Checks {
			area := CheckArea(c.ID)
			if c.ID == "uses" {
				if c.State == CheckWarn {
					found = append(found, PrivacyFinding{ID: "inuse", Area: area, Severity: CheckInfo, Title: c.Title, Desc: c.Summary + "."})
				} else {
					passed = append(passed, "Nothing is using your camera or microphone right now")
				}
				continue
			}
			switch c.State {
			case CheckGood:
				passed = append(passed, c.Title+": "+c.Summary)
			case CheckBad, CheckWarn:
				w := checkWeights[c.ID][c.State]
				if c.ID == "encryption" && strings.Contains(c.Summary, "paused") {
					w = 4
				}
				if w == 0 {
					w = map[CheckState]float64{CheckBad: 15, CheckWarn: 5}[c.State]
				}
				sev := c.State
				if c.ID == "tpm" {
					sev = CheckInfo
				}
				desc := c.Summary + "."
				if c.Fix != "" {
					desc += " " + c.Fix
				}
				found = append(found, PrivacyFinding{ID: c.ID, Area: area, Severity: sev, Weight: w, Title: c.Title, Desc: desc})
			}
		}
		var apps []string
		seen := map[string]bool{}
		for _, l := range r.Listeners {
			n := strings.ToLower(l.Process)
			if !l.Public || l.Proto != "TCP" && l.Proto != "tcp" && l.Proto != "" || n == "" || systemListeners[n] || seen[n] {
				continue
			}
			seen[n] = true
			apps = append(apps, l.Process)
		}
		if len(apps) > 0 {
			found = append(found, PrivacyFinding{ID: "listen", Area: "network", Severity: CheckInfo, Weight: math.Min(6, float64(2*len(apps))),
				Title: plural(len(apps), "app accepts", "apps accept") + " connections from other devices",
				Desc:  NameList(apps, 3) + ". Normal for games, sync and remote-access apps; check you know them."})
		} else {
			passed = append(passed, "No apps of your own are open to the network")
		}
		f, ok := trackingFinding(r.Tweaks)
		if f != nil {
			found = append(found, *f)
		}
		passed = append(passed, ok...)
	}
	if a != nil {
		f, ok := AutostartFindings(a.Items, a.HooksOK)
		found = append(found, f...)
		passed = append(passed, ok...)
	}
	for i := range found {
		found[i].Tab = PrivacyTabs[found[i].Area]
	}
	sort.SliceStable(found, func(i, j int) bool {
		if si, sj := sevOrder(found[i].Severity), sevOrder(found[j].Severity); si != sj {
			return si < sj
		}
		return found[i].Weight > found[j].Weight
	})
	return found, passed
}

func trackingFinding(ts []Tweak) (*PrivacyFinding, []string) {
	var sharing []Tweak
	w := 0.0
	any := false
	for _, t := range ts {
		if !t.Tracking {
			continue
		}
		any = true
		if !t.Applied && t.Recommend && t.CanChange {
			sharing = append(sharing, t)
			w += t.Weight
		}
	}
	if !any {
		return nil, nil
	}
	if len(sharing) == 0 {
		return nil, []string{"Windows shares only what it needs"}
	}
	w = math.Min(12, math.Round(w*10)/10)
	sev := CheckInfo
	if w >= 4 {
		sev = CheckWarn
	}
	names := make([]string, len(sharing))
	for i, t := range sharing {
		names[i] = t.Title
	}
	title := fmt.Sprintf("Windows shares more than it needs: %d settings", len(sharing))
	if len(sharing) == 1 {
		title = "Windows shares more than it needs: 1 setting"
	}
	return &PrivacyFinding{ID: "tracking", Area: "tracking", Severity: sev, Weight: w, Title: title,
		Desc: NameList(names, 3) + ". Turning them off doesn't break anything and can be undone.", Fix: sharing}, nil
}

// AutostartFindings is StellarHub's persist_findings: suspicious things
// that start by themselves.
func AutostartFindings(items []Autostart, hooksOK bool) (found []PrivacyFinding, passed []string) {
	var hi, med []string
	for _, e := range items {
		if !e.Enabled {
			continue
		}
		switch e.Risk {
		case RiskHigh:
			hi = append(hi, e.Name)
		case RiskMedium:
			med = append(med, e.Name)
		}
	}
	if len(hi) > 0 {
		title := fmt.Sprintf("%d things start by themselves and look suspicious", len(hi))
		if len(hi) == 1 {
			title = "1 thing starts by itself and looks suspicious"
		}
		found = append(found, PrivacyFinding{ID: "persist-high", Area: "autostarts", Severity: CheckBad, Weight: math.Min(20, float64(8*len(hi))),
			Title: title, Desc: NameList(hi, 3) + ". Check what they are; you can turn scheduled tasks off and back on."})
	}
	if len(med) > 0 {
		title := fmt.Sprintf("%d auto-starts worth a look", len(med))
		if len(med) == 1 {
			title = "1 auto-start worth a look"
		}
		found = append(found, PrivacyFinding{ID: "persist-med", Area: "autostarts", Severity: CheckInfo, Weight: math.Min(6, float64(len(med))),
			Title: title, Desc: NameList(med, 3) + ". Usually harmless, but they're unsigned, run scripts or have broad access."})
	}
	if len(hi) == 0 {
		passed = append(passed, "Nothing suspicious starts by itself")
	}
	if hooksOK {
		passed = append(passed, "Sign-in and program launch hooks at their defaults")
	}
	return found, passed
}

// PrivacyScore is 100 minus every finding's weight, never below 5.
func PrivacyScore(fs []PrivacyFinding) int {
	lost := 0.0
	for _, f := range fs {
		lost += math.Max(0, f.Weight)
	}
	return int(math.Max(5, math.Min(100, math.Round(100-lost))))
}

// PrivacyVerdict is the overview's headline for a score.
func PrivacyVerdict(score int) string {
	switch {
	case score >= 90:
		return "Well protected"
	case score >= 75:
		return "Good, with a few things to look at"
	case score >= 55:
		return "Some things need your attention"
	}
	return "Your PC needs attention"
}

// NameList is "A, B, C" or "A, B, C and 4 more".
func NameList(names []string, k int) string {
	if len(names) <= k {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(names[:k], ", "), len(names)-k)
}

func sevOrder(s CheckState) int {
	switch s {
	case CheckBad:
		return 0
	case CheckWarn:
		return 1
	case CheckInfo:
		return 2
	}
	return 3
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// --- Auto-starts --------------------------------------------------------------

// Risk is how suspicious an auto-start looks.
type Risk string

const (
	RiskLow    Risk = "low"
	RiskMedium Risk = "medium"
	RiskHigh   Risk = "high"
)

// Autostart is something that runs by itself outside the usual startup
// list: a scheduled task, a service, a Run entry that is unusual, a sign-in
// hook, or a browser extension (StellarHub's Auto-starts tab).
type Autostart struct {
	ID string
	// Kind is "task", "service", "run", "hook", "ext" (Windows) or
	// "unit", "cron", "autostart", "preload" (Linux).
	Kind    string
	Name    string
	Command string
	// Where is the task path, service name, registry key or browser.
	Where     string
	Publisher string
	// Trigger says when it runs ("At sign-in", "At startup"…).
	Trigger string
	User    string
	// Signature is "valid", "unsigned", "invalid" or "" (not checked).
	Signature string
	Missing   bool
	Risk      Risk
	Why       []string
	Enabled   bool
	// CanToggle is true when ATLAS can turn it off and back on here; Note
	// says where to change it otherwise.
	CanToggle bool
	Note      string
}

// AutostartReport is the result of the auto-starts audit.
type AutostartReport struct {
	At    time.Time
	Items []Autostart
	// HooksOK is true when no sign-in or launch hook differs from the
	// system's default.
	HooksOK  bool
	Problems []string
}
