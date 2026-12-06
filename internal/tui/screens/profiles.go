package screens

import (
	"fmt"
	"strings"

	"github.com/deepakraj1207/atlas/internal/config"
	"github.com/deepakraj1207/atlas/internal/core"
)

// Profiles are StellarHub's Normal, Gaming and Quiet (ui/js/profiles.js,
// GPL-3.0): the chooser (Ctrl+P), Settings › Profiles and the palette's
// three actions. Every switch is previewed first.

// ProfileView is what the screens know about profiles.
type ProfileView struct {
	// Supported is false off Windows: there is nothing to switch.
	Supported bool
	State     core.ProfileState
	// Busy is the profile being switched to; Step what it is doing.
	Busy, Step string
	// Cands are the apps you may add (Settings › Profiles › Add an app).
	Cands        []core.ProfileCandidate
	CandsLoading bool
}

// Messages about profiles.
type (
	// ProfileChooseMsg asks to switch to a profile: a preview comes first.
	ProfileChooseMsg struct{ Name string }
	// ProfileApplyMsg switches, after the preview.
	ProfileApplyMsg struct{ Name string }
	// OpenProfileChooserMsg opens the chooser (Ctrl+P).
	OpenProfileChooserMsg struct{}
	// LoadProfileCandidatesMsg lists the apps you may add.
	LoadProfileCandidatesMsg struct{}
)

// ProfileNames are the three profiles in the chooser's order.
var ProfileNames = []string{config.ProfileNormal, config.ProfileGaming, config.ProfileQuiet}

// ProfileLabel is a profile's name.
func ProfileLabel(name string) string {
	switch name {
	case config.ProfileGaming:
		return "Gaming"
	case config.ProfileQuiet:
		return "Quiet"
	}
	return "Normal"
}

// ProfileDesc is a profile's line in the chooser.
func ProfileDesc(name string) string {
	switch name {
	case config.ProfileGaming:
		return "Best performance, fewer interruptions."
	case config.ProfileQuiet:
		return "Saves battery and keeps the fans down."
	}
	return "Everything as you set it."
}

// ProfileStepText is what a switch is doing, shown on its row.
func ProfileStepText(step string) string {
	switch step {
	case "restore":
		return "Putting everything back…"
	case "power":
		return "Setting the power mode…"
	case "apps":
		return "Asking the apps to close…"
	}
	return ""
}

// ProfilePlan is the preview before a switch. closes are the running apps
// it would close now; active is the profile that is on.
func ProfilePlan(name, active string, cfg config.ProfilesConfig, closes []string) core.ActionPlan {
	if name == config.ProfileNormal {
		was, _ := cfg.Of(active)
		changes := []string{"The power mode, Windows notifications and Game Mode go back to how they were, unless you changed them meanwhile"}
		if was.Reopen && len(was.Apps) > 0 {
			changes = append(changes, "The apps it closed open again")
		}
		return core.ActionPlan{
			Title:       "Back to the Normal profile",
			WhatHappens: fmt.Sprintf("ATLAS puts back what the %s profile changed: each value only if it is still what the profile set.", ProfileLabel(active)),
			Why:         ProfileDesc(config.ProfileNormal),
			WhatChanges: changes,
			Safety:      "Safe. A change you made yourself while the profile was on is kept.",
			Reversible:  fmt.Sprintf("Yes. Switch to %s again with Ctrl+P.", ProfileLabel(active)),
			Technical:   []string{"Power: PowerSetActiveOverlayScheme", `Notifications: HKCU\Software\Microsoft\Windows\CurrentVersion\PushNotifications ToastEnabled`, `Game Mode: HKCU\Software\Microsoft\GameBar AutoGameModeEnabled`},
			Available:   true,
		}
	}
	p, _ := cfg.Of(name)
	var changes []string
	switch {
	case p.Power == "best":
		changes = append(changes, "Power mode: Best performance, for the power source the PC runs on (and the other one when you plug in or unplug)")
	case p.Power == "efficiency":
		changes = append(changes, "Power mode: Best power efficiency, for the power source the PC runs on (and the other one when you plug in or unplug)")
	}
	if p.Mute {
		changes = append(changes, "Windows notifications: off")
	}
	if p.GameMode {
		changes = append(changes, "Game Mode: on, if it was off")
	}
	if len(closes) > 0 {
		n := "1 app will close: "
		if len(closes) > 1 {
			n = fmt.Sprintf("%d apps will close: ", len(closes))
		}
		changes = append(changes, n+strings.Join(closes, ", "))
	}
	what := ProfileDesc(name)
	if active != config.ProfileNormal {
		what = fmt.Sprintf("The %s profile is undone first. ", ProfileLabel(active)) + what
	}
	var notes []string
	if len(closes) > 0 {
		notes = append(notes, "ATLAS asks them to close, as if you closed them yourself. Save your work in them first; an app that asks to save is left open.")
		if p.Reopen {
			notes = append(notes, "They open again when you go back to Normal.")
		}
	}
	if p.Calm {
		notes = append(notes, "Scheduled tasks wait while it is on.")
	}
	if p.Lite {
		notes = append(notes, "Live figures every 2 seconds and no animations.")
	}
	notes = append(notes, "It stays on while ATLAS is open: quitting ATLAS goes back to Normal.")
	return core.ActionPlan{
		Title:       "Switch to the " + ProfileLabel(name) + " profile",
		WhatHappens: what,
		Why:         strings.Join(notes, " "),
		WhatChanges: changes,
		Safety:      "Only your own apps are closed, never Windows', your antivirus, ATLAS or the app in full screen. Nothing is deleted.",
		Reversible:  "Yes. Back to Normal (Ctrl+P) puts each value back if you haven't changed it.",
		Technical:   []string{"Power: PowerSetActiveOverlayScheme", `Notifications: HKCU\...\PushNotifications ToastEnabled = 0, with a RunOnce entry "atlas -restore-profile" in case ATLAS doesn't close normally`, `Game Mode: HKCU\Software\Microsoft\GameBar AutoGameModeEnabled = 1`, "Apps: WM_CLOSE to their windows; a windowless app is asked to end"},
		Available:   true,
	}
}
