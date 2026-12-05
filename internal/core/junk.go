package core

import (
	"context"
	"time"
)

// JunkRow is one first-level entry of a temporary folder: whether it will be
// emptied, or why it is kept.
type JunkRow struct {
	Name, Path string
	// Kind is "dir", "files" (the loose files directly in the folder) or "link".
	Kind  string
	Size  int64
	Files int64
	// Status is "clean" (will be emptied), "recent", "in_use", "excluded",
	// "link" or "other" (it belongs to another user).
	Status, Reason string
	// Root is the temporary folder it is in.
	Root string
}

// Key identifies a row for "skip this time" and "always skip".
func (r JunkRow) Key() string {
	if r.Kind == "files" {
		return JunkLoose + r.Root
	}
	return r.Path
}

// JunkLoose starts the key of a temporary folder's loose files.
const JunkLoose = "loose:"

// JunkCategory is one kind of junk files, measured.
type JunkCategory struct {
	ID, Label, Group, Desc string
	// Paths are some of the folders it empties, for the details.
	Paths []string
	Size  int64
	Files int64
	// Default: selected by "Select recommended".
	Default bool
	// Admin: needs administrator rights; NeedsAdmin: and ATLAS doesn't have them.
	Admin, NeedsAdmin bool
	// Busy names the program that is open; its cache is skipped while it runs.
	Busy string
	// Refused says why a temporary folder is not touched at all.
	Refused string
	// Temp categories are decided per first-level entry (Rows).
	Temp      bool
	Rows      []JunkRow
	KeptSize  int64
	KeptCount int
}

// JunkScan is every category, measured. Nothing is deleted.
type JunkScan struct {
	At    time.Time
	Items []JunkCategory
	Admin bool
	// Days are how recent a temporary folder may be and still be kept.
	Days int
}

// Bytes is what the categories hold.
func (s JunkScan) Bytes() int64 {
	var n int64
	for _, c := range s.Items {
		n += c.Size
	}
	return n
}

// JunkOptions are the user's cleanup choices, kept between runs.
type JunkOptions struct {
	// Days: temp files changed in the last 1, 7 or 30 days are kept.
	Days int `json:"days"`
	// Exclude: folders always kept (paths, names, or JunkLoose+folder).
	Exclude []string `json:"exclude,omitempty"`
}

// CleanProgress is how a cleanup is going.
type CleanProgress struct {
	Deleted, Total, Skipped int64
	Freed, TotalBytes       int64
	// Current is the folder or category being emptied.
	Current string
	// Rate is files per second; Left the estimated time left (0 when unknown).
	Rate int64
	Left time.Duration
}

// CleanResult is what a cleanup did.
type CleanResult struct {
	Freed, Deleted, Skipped int64
	Cancelled               bool
	Per                     map[string]int64
	// SkippedAdmin needed administrator rights; Busy were open.
	SkippedAdmin, Busy []string
}

// JunkService measures and deletes junk files: a closed list of places, and
// only their contents. Temporary folders keep anything recent or in use.
type JunkService interface {
	Options() JunkOptions
	SetOptions(o JunkOptions) error
	Scan(ctx context.Context, progress func(text string)) (JunkScan, error)
	// Clean empties the categories. skip are row keys kept this time only.
	Clean(ctx context.Context, ids []string, skip []string, progress func(CleanProgress)) (CleanResult, error)
}
