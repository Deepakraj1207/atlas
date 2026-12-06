package core

import (
	"context"
	"time"
)

// PCMonitor is one display connected to the PC.
type PCMonitor struct {
	Vendor   string `json:"vendor"`
	Name     string `json:"name"`
	Code     string `json:"code"`
	Inches   int    `json:"inches"`
	Internal bool   `json:"internal"`
}

// PCOtherGPU is a graphics card besides the main one.
type PCOtherGPU struct {
	Name   string  `json:"name"`
	Kind   string  `json:"kind"`
	VRAMGB float64 `json:"vram"`
	Driver string  `json:"driver"`
}

// PCComponent is one of Home's component tiles: StellarHub's pc_info
// components (cpu, gpu, ram, ssd, display, battery, wifi, audio, sys).
type PCComponent struct {
	ID    string      `json:"id"`
	Name  string      `json:"name"`
	Title string      `json:"title"`
	Rows  [][2]string `json:"rows"`
	// VRAMGB is the main card's video memory (gpu).
	VRAMGB float64      `json:"vram,omitempty"`
	Others []PCOtherGPU `json:"others,omitempty"`
	// Slots and Modules are the memory slots and modules in them (ram).
	Slots    int         `json:"slots,omitempty"`
	Modules  int         `json:"modules,omitempty"`
	Monitors []PCMonitor `json:"monitors,omitempty"`
	// Bar is how full the system drive is, 0-1 (ssd).
	Bar float64 `json:"bar,omitempty"`
}

// Row is the value of the row labelled label, or "".
func (c PCComponent) Row(label string) string {
	for _, r := range c.Rows {
		if r[0] == label {
			return r[1]
		}
	}
	return ""
}

// PCFacts are Home's three figures; nil is not known yet.
type PCFacts struct {
	Drivers  *int `json:"drivers"`
	Programs *int `json:"programs"`
	FreeC    *int `json:"freeC"`
}

// PCInfo is what the PC is: StellarHub's pc_info.
type PCInfo struct {
	Model      string        `json:"model"`
	Code       string        `json:"code"`
	Type       string        `json:"type"`
	TypeName   string        `json:"typeName"`
	Maker      string        `json:"maker"`
	OS         string        `json:"os"`
	Build      string        `json:"build"`
	BIOS       string        `json:"bios"`
	Components []PCComponent `json:"components"`
	Facts      PCFacts       `json:"facts"`
	At         time.Time     `json:"at"`
	V          int           `json:"v"`
}

// Component is the component with id, if the PC has it.
func (p PCInfo) Component(id string) (PCComponent, bool) {
	for _, c := range p.Components {
		if c.ID == id {
			return c, true
		}
	}
	return PCComponent{}, false
}

// PCHealth is Home's health card: StellarHub's system health.
type PCHealth struct {
	// Defender is whether Defender's real-time protection is on (nil:
	// Defender doesn't answer, another antivirus may replace it).
	Defender  *bool    `json:"defender"`
	Antivirus []string `json:"antivirus"`
	// DeviceErrors counts devices with a problem (code 22, disabled, isn't one).
	DeviceErrors int      `json:"deviceErrors"`
	ErrorNames   []string `json:"errorNames"`
	// Restore is the newest restore point (nil: none, or no access).
	Restore       *time.Time `json:"restore"`
	RestoreAccess bool       `json:"restoreAccess"`
	// Known is false where the health can't be read (StellarHub: "Only
	// checked inside the app").
	Known bool `json:"known"`
}

// PendingEntry is one of Home's "To review" figures, saved when a module
// checks: StellarHub's settings.pending.
type PendingEntry struct {
	N  float64   `json:"n"`
	At time.Time `json:"at"`
}

// PCInfoService reads what the PC is and its health for Home. It only reads.
type PCInfoService interface {
	// Cached is the last measurement saved (instantly), if any.
	Cached() (PCInfo, bool)
	// Read measures again and saves it.
	Read(ctx context.Context) (PCInfo, error)
	Health(ctx context.Context) (PCHealth, error)
	// Pending are the saved "To review" figures by key (drivers, apps, junk).
	Pending() map[string]PendingEntry
	SetPending(key string, e PendingEntry) error
}
