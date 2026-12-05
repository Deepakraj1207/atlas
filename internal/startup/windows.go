//go:build windows

package startup

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows/registry"

	"github.com/deepakraj1207/atlas/internal/core"
)

const (
	runKey      = `SOFTWARE\Microsoft\Windows\CurrentVersion\Run`
	run32Key    = `SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Run`
	approvedKey = `SOFTWARE\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\`
)

// winPlace is one place Windows starts programs from, and where Task
// Manager keeps their on/off state.
type winPlace struct {
	kind     string // "run" or "folder"
	root     registry.Key
	key      string // Run key, for "run"
	folder   string // Startup folder, for "folder"
	approved string // StartupApproved subkey: Run, Run32 or StartupFolder
	where    string
	allUsers bool
}

type winSource struct{ places []winPlace }

func newSource() source {
	ps := []winPlace{
		{kind: "run", root: registry.CURRENT_USER, key: runKey, approved: "Run", where: "Registry, for you"},
		{kind: "run", root: registry.LOCAL_MACHINE, key: runKey, approved: "Run", where: "Registry, for everyone", allUsers: true},
		{kind: "run", root: registry.LOCAL_MACHINE, key: run32Key, approved: "Run32", where: "Registry (32-bit), for everyone", allUsers: true},
	}
	if d := os.Getenv("APPDATA"); d != "" {
		ps = append(ps, winPlace{kind: "folder", root: registry.CURRENT_USER, folder: filepath.Join(d, `Microsoft\Windows\Start Menu\Programs\Startup`), approved: "StartupFolder", where: "Your Startup folder"})
	}
	if d := os.Getenv("ProgramData"); d != "" {
		ps = append(ps, winPlace{kind: "folder", root: registry.LOCAL_MACHINE, folder: filepath.Join(d, `Microsoft\Windows\Start Menu\Programs\StartUp`), approved: "StartupFolder", where: "Startup folder for everyone", allUsers: true})
	}
	return &winSource{places: ps}
}

func rootName(k registry.Key) string {
	if k == registry.LOCAL_MACHINE {
		return `HKLM\`
	}
	return `HKCU\`
}

// canWrite reports whether the StartupApproved key can be changed: for
// "everyone" items that needs administrator rights.
// It only opens the key: listing never creates anything.
func canWrite(p winPlace) bool {
	k, err := registry.OpenKey(p.root, approvedKey+p.approved, registry.SET_VALUE)
	if err != nil {
		// Your own key can be created when needed; the shared one can't
		// without administrator rights.
		return errors.Is(err, registry.ErrNotExist) && !p.allUsers
	}
	k.Close()
	return true
}

func approvedState(p winPlace, name string) bool {
	k, err := registry.OpenKey(p.root, approvedKey+p.approved, registry.QUERY_VALUE)
	if err != nil {
		return true
	}
	defer k.Close()
	b, _, err := k.GetBinaryValue(name)
	if err != nil {
		return true
	}
	return approvedEnabled(b)
}

func (w *winSource) list() ([]core.StartupItem, []string) {
	var items []core.StartupItem
	var problems []string
	for i, p := range w.places {
		writable := canWrite(p)
		add := func(name, command, path string) {
			it := core.StartupItem{
				ID: p.kind + ":" + rootName(p.root) + p.approved + ":" + name, Name: name, Command: command,
				Where: p.where, Path: path, AllUsers: p.allUsers, Enabled: approvedState(p, name),
				CanToggle: writable, Kind: p.kind, Key: string(rune('0'+i)) + "|" + name,
			}
			if !writable {
				it.Note = "It starts for everyone on this computer. Run ATLAS as administrator to change it."
			}
			items = append(items, it)
		}
		switch p.kind {
		case "run":
			k, err := registry.OpenKey(p.root, p.key, registry.QUERY_VALUE)
			if err != nil {
				if !errors.Is(err, registry.ErrNotExist) {
					problems = append(problems, "Couldn't read "+rootName(p.root)+p.key+": "+err.Error())
				}
				continue
			}
			names, _ := k.ReadValueNames(-1)
			for _, n := range names {
				cmd, _, err := k.GetStringValue(n)
				if err != nil || n == "" {
					continue
				}
				add(n, cmd, rootName(p.root)+p.key)
			}
			k.Close()
		case "folder":
			ents, err := os.ReadDir(p.folder)
			if err != nil {
				if !errors.Is(err, os.ErrNotExist) {
					problems = append(problems, "Couldn't read "+p.folder+": "+err.Error())
				}
				continue
			}
			for _, e := range ents {
				if e.IsDir() || strings.EqualFold(e.Name(), "desktop.ini") {
					continue
				}
				add(e.Name(), filepath.Join(p.folder, e.Name()), p.folder)
			}
		}
	}
	// Show shortcuts without ".lnk".
	for i := range items {
		if items[i].Kind == "folder" {
			items[i].Name = strings.TrimSuffix(items[i].Name, filepath.Ext(items[i].Name))
		}
	}
	return items, problems
}

func (w *winSource) set(it core.StartupItem, on bool, now time.Time) error {
	idx, name, ok := strings.Cut(it.Key, "|")
	if !ok || len(idx) != 1 || int(idx[0]-'0') >= len(w.places) {
		return errors.New("don't know where this item is set up")
	}
	p := w.places[idx[0]-'0']
	k, _, err := registry.CreateKey(p.root, approvedKey+p.approved, registry.SET_VALUE|registry.QUERY_VALUE)
	if err != nil {
		if p.allUsers {
			return errors.New("it starts for everyone, so changing it needs administrator rights")
		}
		return err
	}
	defer k.Close()
	if err := k.SetBinaryValue(name, approvedValue(on, now)); err != nil {
		return err
	}
	if b, _, err := k.GetBinaryValue(name); err != nil || approvedEnabled(b) != on {
		return errors.New("the change didn't stick")
	}
	return nil
}
