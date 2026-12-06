package remover

import (
	"bufio"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Posix is the System of Linux (and other Unix): XDG folders, .desktop
// files, systemd user units as files. There is no registry, so every
// registry read is empty.
type Posix struct {
	known map[string]string
	self  []string
}

// NewPosix reads the XDG folders of home (the user's home when "").
func NewPosix(home string, self []string) *Posix {
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	env := func(k, def string) string {
		if v := os.Getenv(k); v != "" && filepath.IsAbs(v) {
			return v
		}
		return def
	}
	k := map[string]string{
		"Home":   home,
		"Config": env("XDG_CONFIG_HOME", filepath.Join(home, ".config")),
		"Data":   env("XDG_DATA_HOME", filepath.Join(home, ".local", "share")),
		"Cache":  env("XDG_CACHE_HOME", filepath.Join(home, ".cache")),
		"State":  env("XDG_STATE_HOME", filepath.Join(home, ".local", "state")),
		"Opt":    "/opt",
	}
	k["Applications"] = filepath.Join(k["Data"], "applications")
	k["Autostart"] = filepath.Join(k["Config"], "autostart")
	k["SystemdUser"] = filepath.Join(k["Config"], "systemd", "user")
	for name, def := range map[string]string{"Desktop": "Desktop", "Documents": "Documents", "Downloads": "Downloads",
		"Music": "Music", "Pictures": "Pictures", "Videos": "Videos", "Public": "Public", "Templates": "Templates"} {
		k[name] = filepath.Join(home, def)
	}
	// ~/.config/user-dirs.dirs: XDG_DOCUMENTS_DIR="$HOME/Documents"
	if f, err := os.Open(filepath.Join(k["Config"], "user-dirs.dirs")); err == nil {
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			name, val, ok := strings.Cut(line, "=")
			if !ok || !strings.HasPrefix(name, "XDG_") || !strings.HasSuffix(name, "_DIR") {
				continue
			}
			val = strings.ReplaceAll(strings.Trim(val, `"`), "$HOME", home)
			key := strings.TrimSuffix(strings.TrimPrefix(name, "XDG_"), "_DIR")
			key = key[:1] + strings.ToLower(key[1:])
			if key == "Publicshare" {
				key = "Public"
			}
			if _, known := k[key]; known && filepath.IsAbs(val) && filepath.Clean(val) != home {
				k[key] = filepath.Clean(val)
			}
		}
		f.Close()
	}
	return &Posix{known: k, self: self}
}

func (p *Posix) Windows() bool       { return false }
func (p *Posix) Sep() byte           { return '/' }
func (p *Posix) IsAbs(s string) bool { return filepath.IsAbs(s) }
func (p *Posix) Clean(s string) string {
	if s == "" {
		return ""
	}
	return filepath.Clean(s)
}

func (p *Posix) Norm(s string) string {
	s = strings.TrimSpace(strings.Trim(s, `"`))
	if s == "" {
		return ""
	}
	if s == "~" || strings.HasPrefix(s, "~/") {
		s = p.known["Home"] + s[1:]
	}
	s = os.ExpandEnv(s)
	if !filepath.IsAbs(s) {
		return s
	}
	return filepath.Clean(s)
}

func (p *Posix) Forms(norm string) []string {
	if norm == "" {
		return nil
	}
	out := []string{norm}
	if real, err := filepath.EvalSymlinks(norm); err == nil && real != norm {
		out = append(out, real)
	} else if dir, err := filepath.EvalSymlinks(filepath.Dir(norm)); err == nil && dir != filepath.Dir(norm) {
		out = append(out, filepath.Join(dir, filepath.Base(norm)))
	}
	return out
}

func (p *Posix) ForCompare(text string) string { return os.ExpandEnv(text) }
func (p *Posix) Known() map[string]string      { return p.known }
func (p *Posix) Drives() []string              { return []string{"/"} }

func (p *Posix) ReadDir(dir string) []Entry {
	if dir == "" {
		return nil
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	out := make([]Entry, 0, len(ents))
	for _, e := range ents {
		// A link to a folder is listed as a file: only the link is removed.
		out = append(out, Entry{Name: e.Name(), Path: filepath.Join(dir, e.Name()), Dir: e.IsDir()})
	}
	return out
}

func (p *Posix) Lexists(s string) bool {
	_, err := os.Lstat(s)
	return s != "" && err == nil
}

func (p *Posix) IsDir(s string) bool {
	fi, err := os.Lstat(s)
	return s != "" && err == nil && fi.IsDir()
}

func (p *Posix) IsLink(s string) bool {
	fi, err := os.Lstat(s)
	return err == nil && fi.Mode()&fs.ModeSymlink != 0
}

func (p *Posix) Size(s string) int64 {
	fi, err := os.Lstat(s)
	if err != nil {
		return 0
	}
	if !fi.IsDir() {
		return fi.Size()
	}
	var total int64
	_ = filepath.WalkDir(s, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total
}

// Shortcuts are the .desktop files of the menu, autostart and desktop.
func (p *Posix) Shortcuts() []Shortcut {
	var out []Shortcut
	for _, dir := range []string{p.known["Applications"], p.known["Autostart"], p.known["Desktop"]} {
		for _, e := range p.ReadDir(dir) {
			if e.Dir || !strings.HasSuffix(e.Name, ".desktop") {
				continue
			}
			exec, work := readDesktop(e.Path)
			out = append(out, Shortcut{Path: e.Path, Target: exec, WorkDir: work})
		}
	}
	return out
}

// readDesktop is a .desktop file's program (Exec's first word) and Path.
func readDesktop(path string) (string, string) {
	f, err := os.Open(path)
	if err != nil {
		return "", ""
	}
	defer f.Close()
	var exec, work string
	inEntry := false
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "[") {
			inEntry = line == "[Desktop Entry]"
			continue
		}
		if !inEntry {
			continue
		}
		if v, ok := strings.CutPrefix(line, "Exec="); ok && exec == "" {
			exec = firstWord(v)
		} else if v, ok := strings.CutPrefix(line, "Path="); ok && work == "" {
			work = v
		}
	}
	return exec, work
}

func firstWord(cmd string) string {
	cmd = strings.TrimSpace(cmd)
	if strings.HasPrefix(cmd, `"`) {
		if end := strings.Index(cmd[1:], `"`); end >= 0 {
			return cmd[1 : end+1]
		}
	}
	if w, _, ok := strings.Cut(cmd, " "); ok {
		return w
	}
	return cmd
}

func (p *Posix) Services() []Service                    { return nil }
func (p *Posix) ServiceInfo(string) Service             { return Service{} }
func (p *Posix) Tasks() []Task                          { return nil }
func (p *Posix) RunValues() []RunValue                  { return nil }
func (p *Posix) StartupApproved() map[string][]Approved { return nil }
func (p *Posix) AppPaths() []AppPath                    { return nil }
func (p *Posix) UninstallEntries() []UninstallEntry     { return nil }
func (p *Posix) SharedDLLs() []SharedDLL                { return nil }
func (p *Posix) FirewallRules() []FwRule                { return nil }
func (p *Posix) EnvPaths() []EnvPath                    { return nil }
func (p *Posix) Classes() Classes                       { return Classes{} }
func (p *Posix) Subkeys(RegRef) []string                { return nil }
func (p *Posix) HasValues(RegRef) bool                  { return false }
func (p *Posix) ValueNames(RegRef) []string             { return nil }
func (p *Posix) Value(RegRef) string                    { return "" }
func (p *Posix) KeyExists(RegRef) bool                  { return false }
func (p *Posix) ValueExists(RegRef) bool                { return false }
func (p *Posix) MSIInstalled(string) bool               { return false }
func (p *Posix) SelfPaths() []string                    { return p.self }
func (p *Posix) Invalidate()                            {}
