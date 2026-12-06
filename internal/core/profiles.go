package core

import (
	"context"
	"time"
)

// Profiles are StellarHub's Normal, Gaming and Quiet (engine/profiles.py,
// GPL-3.0): one switch gets the PC ready for a game or saves battery, and
// going back to Normal puts each value back only if it is still what the
// profile set.

// ProfileState is the profile that is on.
type ProfileState struct {
	// Active is "normal", "gaming" or "quiet".
	Active string
	Since  time.Time
	// Calm: scheduled tasks wait while it is on. Lite: lighter effects.
	Calm, Lite bool
	// Src is the power source: "ac" or "dc".
	Src string
	// Leftover: a profile left on when ATLAS last closed was undone at
	// this start (said once).
	Leftover bool
}

// ProfileStep is one part of a switch: K is power, gameMode, mute, apps,
// restore or busy; St is ok, keep, skip, warn or bad.
type ProfileStep struct {
	K, St, Why string
	N          int
	Refused    []string
	Opened     int
}

// ProfileResult is what a switch did.
type ProfileResult struct {
	OK      bool
	Active  string
	Steps   []ProfileStep
	Closed  int
	Refused []string
	// Again: it was already on, nothing changed.
	Again bool
}

// ProfileCandidate is an app that may be added to a profile's list.
type ProfileCandidate struct {
	Exe, Name string
	Mem       uint64
	Running   bool
	Chosen    bool
}

// ProfileService switches profiles. Apply and Restore change Windows; the
// rest only read.
type ProfileService interface {
	State() ProfileState
	// Closes is which running apps switching to name would close now.
	Closes(name string) []string
	// Apply switches to "gaming", "quiet" or "normal". progress hears
	// "restore", "power", "apps" and "done".
	Apply(ctx context.Context, name string, progress func(step string)) ProfileResult
	// Restore goes back to Normal; reopen opens the apps it closed again.
	Restore(ctx context.Context, reopen bool) ProfileResult
	// Tick is called every 10 s while ATLAS runs: the power source changed,
	// or a power mode waits to be put back.
	Tick()
	Candidates(ctx context.Context) []ProfileCandidate
	// Denied is true for an app a profile never closes.
	Denied(exe string) bool
}
