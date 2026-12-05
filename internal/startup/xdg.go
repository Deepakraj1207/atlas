//go:build !windows

package startup

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

// xdgSource reads the freedesktop autostart folders. A file in the user's
// folder replaces the system file of the same name, which is how a system
// item is turned off for one person.
type xdgSource struct {
	user   string
	system []string
}

func newSource() source {
	home, _ := os.UserHomeDir()
	cfg := os.Getenv("XDG_CONFIG_HOME")
	if cfg == "" && home != "" {
		cfg = filepath.Join(home, ".config")
	}
	dirs := os.Getenv("XDG_CONFIG_DIRS")
	if dirs == "" {
		dirs = "/etc/xdg"
	}
	s := &xdgSource{}
	if cfg != "" {
		s.user = filepath.Join(cfg, "autostart")
	}
	for _, d := range filepath.SplitList(dirs) {
		if d != "" {
			s.system = append(s.system, filepath.Join(d, "autostart"))
		}
	}
	return s
}

func desktopFiles(dir string) ([]string, error) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range ents {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".desktop") {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out, nil
}

func (x *xdgSource) list() ([]core.StartupItem, []string) {
	var problems []string
	userFiles := map[string]bool{}
	var items []core.StartupItem
	if x.user != "" {
		names, err := desktopFiles(x.user)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			problems = append(problems, "Couldn't read "+x.user+": "+err.Error())
		}
		for _, n := range names {
			userFiles[n] = true
		}
	}
	seen := map[string]bool{}
	add := func(dir, file string, system bool) {
		if seen[file] {
			return
		}
		seen[file] = true
		path := filepath.Join(dir, file)
		b, err := os.ReadFile(path)
		if err != nil {
			problems = append(problems, "Couldn't read "+path+": "+err.Error())
			return
		}
		d := parseDesktop(b)
		name := d.name
		if name == "" {
			name = strings.TrimSuffix(file, ".desktop")
		}
		it := core.StartupItem{
			ID: "autostart:" + file, Name: name, Command: d.exec, Path: path,
			Enabled: d.enabled(), CanToggle: x.user != "", Kind: "autostart", Key: file,
			Where: "Your autostart folder",
		}
		if system {
			it.Where = "Set up for everyone; changes here apply to you only"
		}
		if it.Command == "" {
			it.Command = d.comment
		}
		if x.user == "" {
			it.Note = "ATLAS couldn't find your settings folder."
		}
		items = append(items, it)
	}
	// The user's own files first, so they win over system files of the same name.
	for file := range userFiles {
		add(x.user, file, false)
	}
	for _, dir := range x.system {
		names, err := desktopFiles(dir)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			problems = append(problems, "Couldn't read "+dir+": "+err.Error())
		}
		for _, n := range names {
			add(dir, n, true)
		}
	}
	// An override of a system file still says where it came from.
	for i := range items {
		if strings.HasPrefix(items[i].Path, x.user+string(filepath.Separator)) {
			for _, dir := range x.system {
				if _, err := os.Stat(filepath.Join(dir, items[i].Key)); err == nil {
					items[i].Where = "Set up for everyone; changes here apply to you only"
				}
			}
		}
	}
	return items, problems
}

func (x *xdgSource) set(it core.StartupItem, on bool, _ time.Time) error {
	if x.user == "" || it.Kind != "autostart" || it.Key == "" || strings.ContainsAny(it.Key, `/\`) {
		return errors.New("don't know where this item is set up")
	}
	target := filepath.Join(x.user, it.Key)
	b, err := os.ReadFile(target)
	if errors.Is(err, os.ErrNotExist) {
		// A system item: copy it into the user's folder and change the copy.
		b, err = os.ReadFile(it.Path)
	}
	if err != nil {
		return err
	}
	b = setDesktopKey(b, "Hidden", map[bool]string{true: "false", false: "true"}[on])
	if on && parseDesktop(b).gnomeOff {
		b = setDesktopKey(b, "X-GNOME-Autostart-enabled", "true")
	}
	if err := writeAtomic(target, b); err != nil {
		return err
	}
	if again, err := os.ReadFile(target); err != nil || parseDesktop(again).enabled() != on {
		return errors.New("the change didn't stick; check " + target)
	}
	return nil
}
