package core

import (
	"context"
	"time"
)

// App Hangar (StellarHub's hangar): pick apps and install them all at
// once with winget.

// HangarApp is an app to install: from the catalog or a winget search.
type HangarApp struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Pub    string `json:"pub,omitempty"`
	Source string `json:"source,omitempty"` // winget or msstore
}

// HangarInstalled is what the last check found installed.
type HangarInstalled struct {
	Winget bool `json:"winget"`
	// Installed are the catalog's IDs that are installed.
	Installed []string `json:"installed"`
	// IDs are every installed package's winget ID, in lower case (search
	// results use them).
	IDs []string  `json:"ids"`
	At  time.Time `json:"at"`
}

// HangarFound is a winget search result.
type HangarFound struct {
	ID, Name, Version, Source string
	Installed                 bool
}

// HangarSearch is a winget search's answer: up to 40 results, More
// counts the rest.
type HangarSearch struct {
	Q      string
	Items  []HangarFound
	More   int
	Winget bool
}

// HangarOpts are the install options: Scope is "", "user" or "machine";
// Skip leaves what is installed alone.
type HangarOpts struct {
	Scope string `json:"scope"`
	Skip  bool   `json:"skip"`
}

// HangarResult is how one app's install ended: St is done, skip, fail or
// cancel.
type HangarResult struct {
	St     string
	Msg    string
	MB     float64
	Reboot bool
	Info   *UpdFailInfo
}

// HangarRunItem is one app in a batch of the history.
type HangarRunItem struct {
	ID     string    `json:"id"`
	Name   string    `json:"name"`
	Source string    `json:"source,omitempty"`
	St     string    `json:"st"`
	Msg    string    `json:"msg,omitempty"`
	At     time.Time `json:"at"`
}

// HangarRun is one batch of installs.
type HangarRun struct {
	Run   string          `json:"run"`
	At    time.Time       `json:"at"`
	End   time.Time       `json:"end"`
	Scope string          `json:"scope,omitempty"`
	Items []HangarRunItem `json:"items"`
}

// HangarKit is a kit the user saved.
type HangarKit struct {
	ID   string      `json:"id"`
	Name string      `json:"name"`
	At   time.Time   `json:"at"`
	Apps []HangarApp `json:"apps"`
}

// HangarPrefs are what App Hangar keeps between sessions: the selection,
// the options and the user's kits.
type HangarPrefs struct {
	Sel  []HangarApp `json:"sel"`
	Opts HangarOpts  `json:"opts"`
	Kits []HangarKit `json:"kits"`
}

// HangarStatus says whether winget is here and ATLAS runs as administrator.
type HangarStatus struct {
	Admin  bool
	Winget bool
}

// HangarService is App Hangar's engine.
type HangarService interface {
	Status(ctx context.Context) HangarStatus
	// Cached is the last check's result, or nil.
	Cached() *HangarInstalled
	ScanInstalled(ctx context.Context) (HangarInstalled, error)
	Search(ctx context.Context, q string) (HangarSearch, error)
	// Install installs one app; run groups a batch in the history.
	Install(ctx context.Context, a HangarApp, o HangarOpts, run string, interactive bool, report func(UpdProgress)) HangarResult
	History() []HangarRun
	ClearHistory() ([]HangarRun, error)
	RestoreHistory([]HangarRun) error
	Prefs() HangarPrefs
	SavePrefs(HangarPrefs) error
	// ExportKit writes a kit file and returns its path.
	ExportKit(k HangarKit) (string, error)
	// ImportKit reads a kit file.
	ImportKit(path string) (HangarKit, error)
}
