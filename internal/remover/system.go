package remover

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/deepakraj1207/atlas/internal/core"
)

// Program is a program the remover works on.
type Program = core.RemoverProgram

// Sources of a program.
const (
	SourceWin32   = "win32"
	SourceStore   = "store"
	SourcePackage = "package"
)

// Registry views (KEY_WOW64_64KEY, KEY_WOW64_32KEY), as StellarHub keeps them.
const (
	V64 = 0x0100
	V32 = 0x0200
)

// RegRef names a registry key, or one value of it.
type RegRef struct {
	Hive  string // HKLM, HKCU, HKU, HKCR
	Path  string
	View  int
	Value *string
}

// Val is a RegRef to one value.
func Val(hive, path string, view int, name string) RegRef {
	return RegRef{Hive: hive, Path: path, View: view, Value: &name}
}

// Display is how the key is written for people.
func (r RegRef) Display() string {
	p := r.Hive + `\` + r.Path
	if r.View == V32 && r.Hive == "HKLM" && strings.HasPrefix(strings.ToLower(r.Path), `software\`) {
		p = `HKLM\SOFTWARE\WOW6432Node\` + r.Path[9:]
	}
	if r.Value != nil {
		p += "  →  " + *r.Value
	}
	return p
}

// String is StellarHub's "hive|path|view|value|has value".
func (r RegRef) String() string {
	v, has := "", 0
	if r.Value != nil {
		v, has = *r.Value, 1
	}
	return fmt.Sprintf("%s|%s|%d|%s|%d", r.Hive, r.Path, r.View, v, has)
}

// ParseRegRef reads String's form. A value or key name may hold "|": the
// view is the first field that is a view, the flag the last field.
func ParseRegRef(s string) (RegRef, error) {
	parts := strings.Split(s, "|")
	if len(parts) < 5 || (parts[len(parts)-1] != "0" && parts[len(parts)-1] != "1") {
		return RegRef{}, fmt.Errorf("not a registry reference: %q", s)
	}
	i := -1
	for j := 2; j < len(parts)-1; j++ {
		if parts[j] == "0" || parts[j] == strconv.Itoa(V64) || parts[j] == strconv.Itoa(V32) {
			i = j
			break
		}
	}
	if i < 0 {
		return RegRef{}, fmt.Errorf("not a registry reference: %q", s)
	}
	view, _ := strconv.Atoi(parts[i])
	r := RegRef{Hive: parts[0], Path: strings.Join(parts[1:i], "|"), View: view}
	value := strings.Join(parts[i+1:len(parts)-1], "|")
	if parts[len(parts)-1] == "1" {
		r.Value = &value
	} else if value != "" {
		return RegRef{}, fmt.Errorf("not a registry reference: %q", s)
	}
	return r, nil
}

// Entry is one name in a folder.
type Entry struct {
	Name string
	Path string
	Dir  bool
}

// Shortcut is a .lnk, .url or .desktop file and where it points.
type Shortcut struct {
	Path    string
	Target  string
	WorkDir string
}

// Service is a Windows service (or, on Linux, a user unit).
type Service struct {
	Name    string
	Display string
	Image   string
	Exe     string
	Start   int
	Type    int
	HasInfo bool
}

// Task is a scheduled task and the commands it runs.
type Task struct {
	Path     string
	Name     string
	Commands [][2]string
}

// RunValue is a value in a Run or RunOnce key.
type RunValue struct {
	Hive, Base string
	View       int
	Name, Data string
}

// Approved is a StartupApproved value.
type Approved struct {
	Hive, Base, Name string
}

// AppPath is an App Paths key.
type AppPath struct {
	Hive          string
	View          int
	Path, Sub     string
	Default, Extr string
}

// UninstallEntry is an Uninstall key with its values.
type UninstallEntry struct {
	Hive    string
	View    int
	KeyName string
	Path    string
	Vals    map[string]string
}

// SharedDLL is a SharedDLLs counter.
type SharedDLL struct {
	View  int
	Base  string
	Name  string
	Count int
}

// FwRule is a firewall rule.
type FwRule struct{ Name, Data string }

// EnvPath is a PATH entry ("user" or "machine").
type EnvPath struct{ Scope, Entry string }

// Classes are the file types, COM servers and "Open with" lists.
type Classes struct {
	ProgIDs  []ProgID
	CLSIDs   []CLSID
	OpenWith []OpenWith
	Apps     map[[2]string]bool // hive, exe (lowercase)
}

// ProgID is a registered file type with its command and icon.
type ProgID struct{ Hive, Base, Sub, Cmd, Icon string }

// CLSID is a COM component and the file that serves it.
type CLSID struct{ Hive, Path, Server string }

// OpenWith is a file extension's OpenWithProgids value.
type OpenWith struct{ Hive, Base, Ext, Name string }

// System is everything the remover reads from and changes on the PC. The
// Windows implementation uses the registry and the file system; the Linux
// one the XDG folders, .desktop files and systemd user units. Tests fake it.
type System interface {
	// paths
	Windows() bool
	Sep() byte
	IsAbs(p string) bool
	Clean(p string) string
	// Norm is the path for comparing (lowercase on Windows, variables
	// expanded, no trailing separator).
	Norm(p string) string
	// Forms are every spelling of a normalized path that must be checked:
	// itself, where it really is (links), its short name.
	Forms(norm string) []string
	// ForCompare prepares a command line or value for path comparisons.
	ForCompare(text string) string
	Known() map[string]string
	Drives() []string
	ReadDir(dir string) []Entry
	Lexists(p string) bool
	IsDir(p string) bool
	IsLink(p string) bool
	Size(p string) int64

	// index (empty on Linux where there is no such thing)
	Shortcuts() []Shortcut
	Services() []Service
	ServiceInfo(name string) Service
	Tasks() []Task
	RunValues() []RunValue
	StartupApproved() map[string][]Approved
	AppPaths() []AppPath
	UninstallEntries() []UninstallEntry
	SharedDLLs() []SharedDLL
	FirewallRules() []FwRule
	EnvPaths() []EnvPath
	Classes() Classes
	Subkeys(r RegRef) []string
	HasValues(r RegRef) bool
	// ValueNames are a key's value names.
	ValueNames(r RegRef) []string
	// Value is a value's data as text.
	Value(r RegRef) string
	KeyExists(r RegRef) bool
	ValueExists(r RegRef) bool
	MSIInstalled(code string) bool
	// SelfPaths are ATLAS's own folders: never touched.
	SelfPaths() []string
	// Invalidate forgets the cached index after a change.
	Invalidate()
}
