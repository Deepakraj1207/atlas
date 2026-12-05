// Package startup lists the programs that start when you sign in and turns
// them on or off the same way the system's own settings do (Task Manager's
// Startup apps on Windows, the autostart folder on Linux), so a change can
// be undone there as well as here. Nothing is deleted.
package startup

import (
	"context"
	"encoding/binary"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

// source reads and changes one platform's startup settings.
type source interface {
	list() (items []core.StartupItem, problems []string)
	set(item core.StartupItem, on bool, now time.Time) error
}

// Service implements core.StartupService.
type Service struct {
	src source
	rec core.ActivityRecorder // may be nil
	log *slog.Logger
	now func() time.Time
}

// New creates the service for this computer. rec may be nil.
func New(rec core.ActivityRecorder, log *slog.Logger) *Service {
	return newService(newSource(), rec, log)
}

func newService(src source, rec core.ActivityRecorder, log *slog.Logger) *Service {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Service{src: src, rec: rec, log: log, now: time.Now}
}

// ListStartup reads every startup item. It only reads.
func (s *Service) ListStartup(ctx context.Context) (core.StartupReport, error) {
	items, problems := s.src.list()
	sort.SliceStable(items, func(i, j int) bool {
		return strings.ToLower(items[i].Name) < strings.ToLower(items[j].Name)
	})
	return core.StartupReport{At: s.now(), Items: items, Problems: problems}, ctx.Err()
}

// SetStartupEnabled turns an item on or off.
func (s *Service) SetStartupEnabled(ctx context.Context, item core.StartupItem, on bool) (string, error) {
	verb := map[bool]string{true: "on", false: "off"}[on]
	var err error
	if !item.CanToggle {
		err = fmt.Errorf("ATLAS can't change %s. %s", item.Name, item.Note)
	} else {
		err = s.src.set(item, on, s.now())
	}
	summary := fmt.Sprintf("%s will %sstart when you sign in.", item.Name, map[bool]string{true: "", false: "no longer "}[on])
	a := core.Activity{
		At: s.now(), Kind: "startup." + map[bool]string{true: "enable", false: "disable"}[on],
		Title:   fmt.Sprintf("Turned %s %s at startup", item.Name, verb),
		Outcome: core.OutcomeSuccess, Summary: summary,
		Details: "Where: " + item.Where + "\nSet in: " + item.Path + "\nCommand: " + item.Command,
	}
	if err != nil {
		a.Outcome, a.Summary = core.OutcomeFailed, "Not changed: "+err.Error()
		s.log.Error(a.Kind, "name", item.Name, "error", err)
	} else {
		s.log.Info(a.Kind, "name", item.Name, "where", item.Path)
	}
	if s.rec != nil {
		if _, rerr := s.rec.AddActivity(context.WithoutCancel(ctx), a); rerr != nil {
			s.log.Error("record activity", "error", rerr)
		}
	}
	if err != nil {
		return "", err
	}
	return summary, nil
}

// --- Windows "StartupApproved" values -------------------------------------
//
// Task Manager keeps each startup item's on/off state as a 12-byte value:
// the first byte is even when on and odd when off, and bytes 4–11 hold when
// it was turned off. A missing value means on.

func approvedEnabled(b []byte) bool { return len(b) == 0 || b[0]&1 == 0 }

func approvedValue(on bool, now time.Time) []byte {
	b := make([]byte, 12)
	if on {
		b[0] = 0x02
		return b
	}
	b[0] = 0x03
	// FILETIME: 100-nanosecond intervals since 1601-01-01.
	ft := uint64(now.UnixNano()/100) + 116444736000000000
	binary.LittleEndian.PutUint64(b[4:], ft)
	return b
}

// --- Linux .desktop files ---------------------------------------------------

// desktopEntry is what ATLAS reads from an autostart .desktop file.
type desktopEntry struct {
	name, exec, comment string
	hidden              bool
	gnomeOff            bool // X-GNOME-Autostart-enabled=false
}

func parseDesktop(b []byte) desktopEntry {
	var d desktopEntry
	in := false
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			in = line == "[Desktop Entry]"
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !in || !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		switch k {
		case "Name":
			d.name = v
		case "Exec":
			d.exec = cleanExec(v)
		case "Comment":
			d.comment = v
		case "Hidden":
			d.hidden = strings.EqualFold(v, "true")
		case "X-GNOME-Autostart-enabled":
			d.gnomeOff = strings.EqualFold(v, "false")
		}
	}
	return d
}

func (d desktopEntry) enabled() bool { return !d.hidden && !d.gnomeOff }

// cleanExec drops the %f/%U placeholders from an Exec line.
func cleanExec(s string) string {
	var out []string
	for _, f := range strings.Fields(s) {
		if len(f) == 2 && f[0] == '%' {
			continue
		}
		out = append(out, f)
	}
	return strings.Join(out, " ")
}

// setDesktopKey sets key=value in the [Desktop Entry] group, keeping every
// other line as it is. It adds the key when missing.
func setDesktopKey(b []byte, key, value string) []byte {
	lines := strings.Split(string(b), "\n")
	in, insertAt := false, -1
	for i, line := range lines {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "[") {
			if in {
				break
			}
			in = t == "[Desktop Entry]"
			if in {
				insertAt = i + 1
			}
			continue
		}
		if !in {
			continue
		}
		if k, _, ok := strings.Cut(t, "="); ok && strings.TrimSpace(k) == key {
			lines[i] = key + "=" + value
			return []byte(strings.Join(lines, "\n"))
		}
		if t != "" {
			insertAt = i + 1
		}
	}
	if insertAt < 0 {
		lines = append([]string{"[Desktop Entry]", key + "=" + value}, lines...)
	} else {
		lines = append(lines[:insertAt], append([]string{key + "=" + value}, lines[insertAt:]...)...)
	}
	return []byte(strings.Join(lines, "\n"))
}

// writeAtomic replaces path in one step.
func writeAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".atlas-tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

var _ core.StartupService = (*Service)(nil)
