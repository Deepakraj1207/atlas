package core

import (
	"context"
	"errors"
)

// RegEntry is one broken registry entry the registry cleaner found.
type RegEntry struct {
	// ID names the entry exactly (hive, path, view and value) for Fix.
	ID string
	// Key is the entry as people read it, e.g.
	// HKLM\SOFTWARE\WOW6432Node\…\Uninstall\Foo.
	Key string
	// Why says what is broken, in plain words.
	Why string
}

// RegGroup is one kind of broken entry, in StellarHub's order.
type RegGroup struct {
	Name  string
	Items []RegEntry
}

// RegFixResult is what a registry fix did.
type RegFixResult struct {
	Fixed int
	// Failed holds one line for each entry that was left as it was.
	Failed []string
	// Backup names the backup that undoes the fix; empty when nothing
	// was changed.
	Backup string
	// Folder is where the backup is.
	Folder string
}

// RegUndoResult is what putting a backup back did.
type RegUndoResult struct {
	OK       bool
	Restored int
	Total    int
}

// ErrRegNeedsAdmin is returned when entries of the whole computer (HKLM)
// would be changed without administrator rights.
var ErrRegNeedsAdmin = errors.New("fixing entries that belong to the whole computer needs administrator rights. Start ATLAS as administrator")

// RegistryCleaner is StellarHub's opt-in registry cleaner: it only finds
// entries that point to files that no longer exist, backs each one up
// before deleting it, and can put the backup back.
type RegistryCleaner interface {
	// Admin reports whether ATLAS has administrator rights.
	Admin() bool
	// Scan finds broken entries. It changes nothing.
	Scan(ctx context.Context, progress func(step string)) ([]RegGroup, error)
	// NeedsAdmin reports whether fixing this entry needs administrator
	// rights.
	NeedsAdmin(id string) bool
	// Fix backs up and deletes the entries, each checked again first.
	Fix(ctx context.Context, ids []string, progress func(done, total int, key string)) (RegFixResult, error)
	// Undo puts a backup back.
	Undo(ctx context.Context, backup string, progress func(done, total int)) (RegUndoResult, error)
}
