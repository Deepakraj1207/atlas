package autopilot

import (
	"context"
	"os/exec"
	"strings"
	"time"

	"github.com/deepakraj1207/atlas/internal/routines"
)

// probe reads what triggers and conditions need from the system, and does
// the few things only the system can (notify, sleep…). Each platform has
// its own; tests use a fake. "ok" false means it couldn't tell.
type probe interface {
	idle() (time.Duration, bool)
	locked(ctx context.Context) (bool, bool)
	// fullscreen: 0 nothing, 2 an app, 3 a game, 4 a presentation; -1
	// when the system can't say.
	fullscreen() int
	wifi(ctx context.Context) (string, bool)
	metered(ctx context.Context) (bool, bool)
	inCall(ctx context.Context) (bool, bool)
	loginTime() (time.Time, bool)
	batterySaver() bool
	// procs are the running programs' names, lower case, without ".exe".
	procs() map[string]bool
	notify(ctx context.Context, title, body string, sound bool) error
	// notifications reads and sets whether the system shows notifications:
	// "1" on, "0" off, "" the system's default.
	notifications() (string, error)
	setNotifications(v string) error
	sleep() error
	// powerOff restarts or shuts down after secs seconds; cancel undoes a
	// pending one (Windows). Linux counts down in the engine.
	powerOff(ctx context.Context, restart bool, secs int, msg string) error
	open(path string) error
	shell(ctx context.Context, cmd string) *exec.Cmd
	downloads() string
	startup() (bool, error)
	setStartup(ctx context.Context, on bool, exe string) error
	// unavailable are the kinds this system can't do, with why.
	unavailable() map[string]string
}

// appRunning: Any game counts processes Steam and Epic start games from.
func appRunning(procs map[string]bool, app string) bool {
	names, ok := routines.AppProcesses[app]
	if !ok {
		if app == "Any game" {
			for p := range procs {
				if gameProcess(p) {
					return true
				}
			}
			return false
		}
		names = []string{strings.ToLower(strings.TrimSuffix(app, ".exe"))}
	}
	for _, n := range names {
		if procs[n] {
			return true
		}
	}
	return false
}

// gameProcess is a short list of well-known game launchers' game helpers:
// a game started from Steam runs next to steamwebhelper; full screen is
// the better test, which the "Nothing in full screen" condition uses.
func gameProcess(p string) bool {
	switch p {
	case "gameoverlayui", "gameoverlayui64", "eac_launcher", "easyanticheat", "beservice", "riotclientservices",
		"vgc", "battle.net", "upc", "eadesktop":
		return true
	}
	return false
}

func runOut(ctx context.Context, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	hide(cmd)
	out, err := cmd.Output()
	return string(out), err
}
