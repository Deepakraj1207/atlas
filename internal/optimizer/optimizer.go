// Package optimizer is Super Optimizer's Services, Repair and Performance,
// ported from StellarHub (GPL-3.0).
//
// Services: a short list of system services most people don't need, with
// StellarHub's Balanced and Maximum profiles. How every service starts is
// saved before anything changes, so each change can be put back exactly.
// Changes and repairs run in the user's terminal with the system's own
// tools (sc.exe, sfc, DISM, systemctl…), so their output and any password
// prompt reach the user directly. Performance settings are the system's
// own, read and changed where the system keeps them.
package optimizer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/handover"
)

// entry is one line of the services catalogue.
type entry struct {
	id, name, desc, warn string
	units                []string
	bal, max             core.ServiceStart
	// printers: needed to print; left alone when printers are installed.
	printers bool
}

// unit is one system service as read now.
type unit struct {
	Name    string            `json:"name"`
	Start   core.ServiceStart `json:"start"`
	Delayed bool              `json:"delayed,omitempty"`
	Running bool              `json:"running,omitempty"`
	// Raw is the system's own word (systemd's unit file state).
	Raw string `json:"raw,omitempty"`
}

// backup is how the services were before one change.
type backup struct {
	At    time.Time       `json:"at"`
	Units map[string]unit `json:"units"`
	// Names are the catalogue names, for the record.
	Names []string `json:"names"`
}

// repairDef is a repair and the commands that do it.
type repairDef struct {
	core.RepairTool
	commands func() ([]core.Command, error)
}

// platform reads and changes one operating system.
type platform interface {
	catalogue() []entry
	units(ctx context.Context, names []string) (map[string]unit, error)
	// printers lists installed printers; ok is false when unknown.
	printers(ctx context.Context) (names []string, ok bool)
	admin() bool
	// blocked says why services can't be changed from here.
	blocked() string
	elevation() core.Elevation
	set(u unit, to core.ServiceStart) []core.Command
	restore(u unit) []core.Command
	repairs() []repairDef
	perf(ctx context.Context) (core.PerfState, error)
	setPerf(ctx context.Context, key, value string) error
	restorePoint(ctx context.Context, name string) error
}

// Service implements core.OptimizerService.
type Service struct {
	p       platform
	dir     string
	rec     core.ActivityRecorder
	journal *handover.Journal
	log     *slog.Logger
	now     func() time.Time
	start   handover.ProcessStarter
	notify  func() (<-chan os.Signal, func())

	mu sync.Mutex
	// pending is the backup the last steps were made for or put back.
	pending string
}

// New returns the service for this computer. dataDir keeps the backups.
func New(dataDir string, rec core.ActivityRecorder, log *slog.Logger) *Service {
	return newService(newPlatform(dataDir), dataDir, rec, log)
}

func newService(p platform, dataDir string, rec core.ActivityRecorder, log *slog.Logger) *Service {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	s := &Service{p: p, rec: rec, log: log, now: time.Now}
	if dataDir != "" {
		s.dir = filepath.Join(dataDir, "optimizer", "services")
	}
	if js, ok := rec.(interface {
		AddActivity(ctx context.Context, a core.Activity) (int64, error)
		RemoveActivity(ctx context.Context, id int64) error
	}); ok && rec != nil {
		s.journal = handover.NewJournal(js, log)
	}
	return s
}

var _ core.OptimizerService = (*Service)(nil)

// Services reads the catalogue's services. Only those on this computer are
// listed. Printing is left alone when printers are installed.
func (s *Service) Services(ctx context.Context) (core.ServicesReport, error) {
	cat := s.p.catalogue()
	var names []string
	for _, e := range cat {
		names = append(names, e.units...)
	}
	st, err := s.p.units(ctx, names)
	if err != nil {
		return core.ServicesReport{}, err
	}
	printers, known := s.p.printers(ctx)
	rep := core.ServicesReport{At: s.now(), Admin: s.p.admin(), Blocked: s.p.blocked(), Undo: len(s.backups())}
	for _, e := range cat {
		var present []unit
		for _, n := range e.units {
			if u, ok := st[n]; ok {
				present = append(present, u)
			}
		}
		if len(present) == 0 {
			continue
		}
		it := core.OptService{ID: e.id, Name: e.name, Desc: e.desc, Warn: e.warn, Balanced: e.bal, Maximum: e.max}
		it.Start = core.StartDisabled
		for _, u := range present {
			it.Units = append(it.Units, u.Name)
			it.Running = it.Running || u.Running
			switch {
			case u.Start == core.StartAuto:
				it.Start = core.StartAuto
			case u.Start == core.StartManual && it.Start == core.StartDisabled:
				it.Start = core.StartManual
			}
		}
		if it.Start == core.StartAuto {
			for _, u := range present {
				it.Delayed = it.Delayed || u.Start == core.StartAuto && u.Delayed
			}
		}
		if e.printers {
			switch {
			case len(printers) > 0:
				it.Balanced = ""
				it.Warn = fmt.Sprintf("You have printers installed (%s): leave it as it is.", strings.Join(printers[:min(2, len(printers))], ", "))
			case known:
				it.Desc += " Your computer has no printers installed."
				it.Warn = "If you ever need to print, turn it back on."
			default:
				it.Balanced = "" // unknown: never switched off by a profile
				it.Warn = "ATLAS couldn't tell whether printers are installed, so the profiles leave it as it is."
			}
		}
		rep.Items = append(rep.Items, it)
	}
	return rep, nil
}

// ServicesSteps saves how every service of the change starts now, then
// returns the steps that change them.
func (s *Service) ServicesSteps(ctx context.Context, changes map[string]core.ServiceStart) ([]core.UpdateStep, error) {
	if b := s.p.blocked(); b != "" {
		return nil, errors.New(b)
	}
	if s.dir == "" {
		return nil, errors.New("ATLAS has no data folder to keep a backup in, so nothing was changed")
	}
	cat := map[string]entry{}
	var names []string
	for _, e := range s.p.catalogue() {
		cat[e.id] = e
		if _, ok := changes[e.id]; ok {
			names = append(names, e.units...)
		}
	}
	st, err := s.p.units(ctx, names)
	if err != nil {
		return nil, fmt.Errorf("couldn't read how the services start now, so nothing was changed: %w", err)
	}
	b := backup{At: s.now(), Units: map[string]unit{}}
	var steps []core.UpdateStep
	ids := make([]string, 0, len(changes))
	for id := range changes {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		e, ok := cat[id]
		to := changes[id]
		if !ok || !slices.Contains([]core.ServiceStart{core.StartAuto, core.StartManual, core.StartDisabled}, to) {
			continue
		}
		var cmds []core.Command
		for _, n := range e.units {
			u, ok := st[n]
			if !ok {
				continue
			}
			b.Units[n] = u
			cmds = append(cmds, s.p.set(u, to)...)
		}
		if len(cmds) == 0 {
			continue
		}
		b.Names = append(b.Names, e.name)
		steps = append(steps, core.UpdateStep{
			Manager: "services", Label: e.name + ": " + startWord(to), Action: core.ActionServices,
			Updates: []core.Update{{Name: e.name, PackageID: e.id}}, Commands: cmds, Elevation: s.p.elevation(),
			Rollback: "Undo (u) in Super Optimizer › Services puts back how it started before.",
		})
	}
	if len(steps) == 0 {
		return nil, errors.New("none of these services are on this computer any more, so nothing was changed")
	}
	id, err := s.save(b)
	if err != nil {
		return nil, fmt.Errorf("the backup of the services couldn't be saved, so nothing was changed: %w", err)
	}
	s.mu.Lock()
	s.pending = id
	s.mu.Unlock()
	return steps, nil
}

// UndoSteps puts back a saved change: id, or the newest when id is "".
func (s *Service) UndoSteps(ctx context.Context, id string) ([]core.UpdateStep, error) {
	if b := s.p.blocked(); b != "" {
		return nil, errors.New(b)
	}
	ids := s.backups()
	if len(ids) == 0 {
		return nil, errors.New("there are no service changes to undo")
	}
	if id == "" {
		id = ids[0]
	} else if !slices.Contains(ids, id) {
		return nil, errors.New("that backup is gone")
	}
	b, err := s.load(id)
	if err != nil {
		return nil, fmt.Errorf("couldn't read the saved services: %w", err)
	}
	names := make([]string, 0, len(b.Units))
	for n := range b.Units {
		names = append(names, n)
	}
	sort.Strings(names)
	var steps []core.UpdateStep
	for _, n := range names {
		u := b.Units[n]
		cmds := s.p.restore(u)
		if len(cmds) == 0 {
			continue
		}
		steps = append(steps, core.UpdateStep{
			Manager: "services", Label: "Putting back " + n + ": " + startWord(u.Start), Action: core.ActionUndo,
			Updates: []core.Update{{Name: n, PackageID: n}}, Commands: cmds, Elevation: s.p.elevation(),
		})
	}
	s.mu.Lock()
	s.pending = id
	s.mu.Unlock()
	return steps, nil
}

// Repairs lists the repairs, each saying why it can't run when it can't.
func (s *Service) Repairs() []core.RepairTool {
	var out []core.RepairTool
	for _, r := range s.p.repairs() {
		out = append(out, r.RepairTool)
	}
	return out
}

// RepairSteps returns the steps of one repair.
func (s *Service) RepairSteps(id string) ([]core.UpdateStep, error) {
	for _, r := range s.p.repairs() {
		if r.ID != id {
			continue
		}
		if r.Blocked != "" {
			return nil, errors.New(r.Blocked)
		}
		cmds, err := r.commands()
		if err != nil {
			return nil, err
		}
		st := core.UpdateStep{Manager: "repair", Label: r.Title, Action: core.ActionRepair,
			Updates: []core.Update{{Name: r.Title, PackageID: r.ID}}, Commands: cmds, Elevation: core.ElevationNone}
		if r.Admin {
			st.Elevation = s.p.elevation()
		}
		s.mu.Lock()
		s.pending = ""
		s.mu.Unlock()
		return []core.UpdateStep{st}, nil
	}
	return nil, fmt.Errorf("ATLAS doesn't know the repair %q", id)
}

// NewJob runs steps in the user's terminal.
func (s *Service) NewJob(steps []core.UpdateStep) core.TerminalJob {
	j := handover.New(steps, s.start, s.notify)
	if s.journal != nil {
		kind, doing := "optimizer.services", "changing services:"
		switch {
		case len(steps) > 0 && steps[0].Action == core.ActionRepair:
			kind, doing = "optimizer.repair", "the repair"
		case len(steps) > 0 && steps[0].Action == core.ActionUndo:
			kind, doing = "optimizer.undo", "putting back services:"
		}
		j.OnStart(func() {
			s.journal.StartedWith(kind, doing,
				"ATLAS handed the terminal to the system's own tools, and was closed before the result came back. "+
					"It doesn't know whether this finished. Super Optimizer shows how things are now.", steps)
		})
	}
	return j
}

// Record writes what happened to the log. An undo that fully worked drops
// its backup; a change that didn't run at all drops the backup made for it.
func (s *Service) Record(ctx context.Context, results []core.StepResult) (string, error) {
	if s.journal != nil {
		s.journal.Finished(ctx)
	}
	s.mu.Lock()
	id := s.pending
	s.pending = ""
	s.mu.Unlock()
	done, failed, other := 0, []string{}, 0
	var lines []string
	action := ""
	for _, r := range results {
		action = r.Step.Action
		lines = append(lines, r.Step.Label+": "+string(r.Status))
		switch r.Status {
		case core.StepDone:
			done++
		case core.StepFailed:
			failed = append(failed, r.Step.Label)
		default:
			other++
		}
	}
	var title, summary string
	outcome := core.OutcomeSuccess
	switch action {
	case core.ActionRepair:
		name := ""
		if len(results) > 0 {
			name = results[0].Step.Label
		}
		title = name
		switch {
		case done == len(results) && len(results) > 0 && results[0].Restart:
			summary = "Done. Restart the computer to finish."
		case done == len(results) && len(results) > 0:
			summary = "Done."
		case len(failed) > 0:
			outcome, summary = core.OutcomeFailed, "It didn't finish. Its own messages in the terminal say why."
		default:
			outcome, summary = core.OutcomeCancelled, "Stopped before it finished."
		}
	case core.ActionUndo:
		title = "Put services back"
		summary = fmt.Sprintf("%d of %d services put back.", done, len(results))
		if done == len(results) && id != "" {
			_ = os.Remove(s.path(id))
		} else {
			outcome = core.OutcomePartial
			summary += " The saved values are kept, so you can try again."
		}
	default:
		title = "Changed how services start"
		summary = fmt.Sprintf("%d of %d changed.", done, len(results))
		switch {
		case done == 0 && id != "":
			_ = os.Remove(s.path(id)) // nothing changed: nothing to undo
			outcome = core.OutcomeFailed
		case done < len(results):
			outcome = core.OutcomePartial
		}
		if done > 0 {
			summary += " Undo (u) puts back how they started before."
		}
	}
	if len(failed) > 0 && action != core.ActionRepair {
		summary += " Didn't work: " + strings.Join(failed, ", ") + "."
	}
	if outcome == core.OutcomeSuccess && done == 0 {
		outcome = core.OutcomeCancelled
	}
	a := core.Activity{Kind: "optimizer." + action, Title: title, Outcome: outcome, Summary: summary, Details: strings.Join(lines, "\n")}
	if action == core.ActionRepair && done > 0 {
		a.X = core.Tally{K: "fixed", N: done} // StellarHub: each repair that worked
	}
	s.recordActivity(ctx, a)
	if action == core.ActionRepair {
		return title + ": " + strings.ToLower(summary[:1]) + summary[1:], nil
	}
	return summary, nil
}

// Perf reads the performance settings.
func (s *Service) Perf(ctx context.Context) (core.PerfState, error) { return s.p.perf(ctx) }

// SetPerf changes one performance setting, reads it back and records it.
func (s *Service) SetPerf(ctx context.Context, key, value string) (string, error) {
	err := s.p.setPerf(ctx, key, value)
	title := perfTitle(key, value)
	a := core.Activity{Kind: "optimizer.performance", Title: title, Outcome: core.OutcomeSuccess, Summary: "Changed in the system's own settings."}
	if err != nil {
		a.Outcome, a.Summary = core.OutcomeFailed, "Not changed: "+err.Error()
	}
	s.recordActivity(ctx, a)
	if err != nil {
		return "", err
	}
	return title + ".", nil
}

// RestorePoint creates a restore point and records it.
func (s *Service) RestorePoint(ctx context.Context, name string) error {
	err := s.p.restorePoint(ctx, name)
	a := core.Activity{Kind: "optimizer.restorepoint", Title: "Restore point “" + name + "”", Outcome: core.OutcomeSuccess, Summary: "Created."}
	if err != nil {
		a.Outcome, a.Summary = core.OutcomeFailed, "Not created: "+err.Error()
	}
	s.recordActivity(ctx, a)
	return err
}

// OpenSettings opens a system settings page.
func (s *Service) OpenSettings(page string) error { return openPage(page) }

func (s *Service) recordActivity(ctx context.Context, a core.Activity) {
	a.At = s.now()
	if a.Outcome == core.OutcomeFailed {
		s.log.Error(a.Kind, "title", a.Title, "summary", a.Summary)
	} else {
		s.log.Info(a.Kind, "title", a.Title)
	}
	if s.rec != nil {
		if _, err := s.rec.AddActivity(context.WithoutCancel(ctx), a); err != nil {
			s.log.Error("record activity", "error", err)
		}
	}
}

// ---- backups ----

func (s *Service) path(id string) string { return filepath.Join(s.dir, id+".json") }

func (s *Service) save(b backup) (string, error) {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return "", err
	}
	id := b.At.UTC().Format("20060102T150405.000000000")
	for i := 0; ; i++ {
		cand := id
		if i > 0 {
			cand = fmt.Sprintf("%s-%d", id, i)
		}
		if _, err := os.Stat(s.path(cand)); errors.Is(err, os.ErrNotExist) {
			id = cand
			break
		}
	}
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return "", err
	}
	tmp := s.path(id) + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, s.path(id)); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	return id, nil
}

func (s *Service) load(id string) (backup, error) {
	var b backup
	data, err := os.ReadFile(s.path(id))
	if err != nil {
		return b, err
	}
	err = json.Unmarshal(data, &b)
	return b, err
}

// backups lists saved changes, newest first.
func (s *Service) backups() []string {
	if s.dir == "" {
		return nil
	}
	files, _ := filepath.Glob(filepath.Join(s.dir, "*.json"))
	var ids []string
	for _, f := range files {
		ids = append(ids, strings.TrimSuffix(filepath.Base(f), ".json"))
	}
	sort.Sort(sort.Reverse(sort.StringSlice(ids)))
	return ids
}

// ---- words ----

func startWord(s core.ServiceStart) string {
	switch s {
	case core.StartAuto:
		return "automatic"
	case core.StartManual:
		return "manual"
	case core.StartDisabled:
		return "disabled"
	}
	return string(s)
}

// PowerWords are StellarHub's names for the power modes.
var PowerWords = map[string]string{"efficiency": "best power efficiency", "balanced": "balanced", "best": "best performance"}

// VisualWords are StellarHub's names for the visual effects settings.
var VisualWords = map[string]string{"auto": "let Windows choose", "appearance": "best appearance", "performance": "best performance", "custom": "your own choice of effects"}

// BackgroundWords are StellarHub's names for background permissions.
var BackgroundWords = map[string]string{"always": "always", "opt": "power optimized", "never": "never"}

func perfTitle(key, value string) string {
	on := map[string]string{"true": "on", "false": "off"}[value]
	switch {
	case key == "ac":
		return "Power mode when plugged in: " + PowerWords[value]
	case key == "dc":
		return "Power mode on battery: " + PowerWords[value]
	case key == "visual":
		return "Visual effects: " + VisualWords[value]
	case key == "gameMode":
		return "Game Mode " + on
	case key == "hags":
		return "Hardware-accelerated GPU scheduling " + on
	case key == "plan":
		return "Power plan changed"
	case strings.HasPrefix(key, "bg:"):
		return "Background permission: " + BackgroundWords[value]
	}
	return "Changed " + key
}
