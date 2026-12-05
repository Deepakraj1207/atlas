package core

import (
	"context"
	"time"
)

// PhysicalDisk is one disk in the computer.
type PhysicalDisk struct {
	Name string
	// Media is "SSD", "HDD" or "" when unknown; Bus is NVMe, SATA, USB…
	Media, Bus string
	Size       uint64
	// Health is the system's own verdict ("Healthy", "Warning",
	// "Unhealthy"); empty when it gives none.
	Health string
	// Removable is a USB drive or memory card.
	Removable bool
}

// MemoryModule is one memory stick.
type MemoryModule struct {
	Slot, Maker, Part string
	Size              uint64
	MHz               int
}

// BatteryDetails is the battery's wear, read once.
type BatteryDetails struct {
	Maker, Model string
	// Design and Full are its original and current full capacity, in
	// milliwatt-hours; 0 when not reported.
	Design, Full uint64
	Cycles       int
}

// NetAdapter is one network connection.
type NetAdapter struct {
	Name string
	// Kind is "Wi-Fi", "Wired" or "Other".
	Kind     string
	Up       bool
	MAC      string
	IPs      []string
	Gateways []string
	DNS      []string
	// LinkBps is the link speed in bits per second; 0 if unknown.
	LinkBps uint64
}

// Hardware is what the Live Monitor shows besides the live load. It is read
// once, when a tab first needs it.
type Hardware struct {
	Disks       []PhysicalDisk
	Memory      []MemoryModule
	MemorySlots int
	Battery     *BatteryDetails
	Adapters    []NetAdapter
	// Problems lists what couldn't be read.
	Problems []string
}

// HealthEvent is one kind of error or critical warning the system logged.
type HealthEvent struct {
	Source string
	ID     int
	// Level is 1 for critical, 2 for error.
	Level   int
	Message string
	Count   int
	Last    time.Time
}

// HealthReport is the system's errors of the last days.
type HealthReport struct {
	Events []HealthEvent
	// EventsErr says why the log couldn't be read.
	EventsErr string
	// FastStartup is Windows' fast startup (a hybrid shutdown).
	FastStartup bool
	Days        int
}

// DetailsService reads the computer's hardware details and recent errors.
// It only reads.
type DetailsService interface {
	Hardware(ctx context.Context) (Hardware, error)
	Health(ctx context.Context) (HealthReport, error)
}
