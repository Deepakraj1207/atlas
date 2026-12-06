package hangar

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/updater"
)

// winget answers that matter here.
const (
	noApplicable = "0x8A150010" // no installer fits (also: the scope asked for isn't offered)
	already      = "0x8A150061" // --no-upgrade and the package is installed
)

var upToDate = map[string]bool{"0x8A15002B": true, "0x8A15004F": true}

// MaxRuns is how many batches the history keeps.
const MaxRuns = 60

// Service is App Hangar's engine.
type Service struct {
	dir string
	// W runs winget (Program Updater's plumbing).
	W *updater.Service
	// Admin says whether ATLAS runs as administrator.
	Admin func() bool
	Rec   core.ActivityRecorder
	// ExportDir is where kit files are saved; empty means Downloads.
	ExportDir string
	Now       func() time.Time

	mu sync.Mutex
}

// New returns the engine keeping its data in dir.
func New(dir string, w *updater.Service) *Service {
	return &Service{dir: dir, W: w, Now: time.Now}
}

func (s *Service) read(name string, v any) bool {
	b, err := os.ReadFile(filepath.Join(s.dir, name))
	return err == nil && json.Unmarshal(b, v) == nil
}

func (s *Service) write(name string, v any) error {
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(s.dir, name+".tmp")
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(s.dir, name))
}

// Status says whether winget is here and ATLAS runs as administrator.
func (s *Service) Status(context.Context) core.HangarStatus {
	return core.HangarStatus{Admin: s.Admin != nil && s.Admin(), Winget: s.W.WingetPath() != ""}
}

// Cached is the last check, or nil.
func (s *Service) Cached() *core.HangarInstalled {
	s.mu.Lock()
	defer s.mu.Unlock()
	var r core.HangarInstalled
	if !s.read("installed.json", &r) {
		return nil
	}
	return &r
}

// ScanInstalled reads `winget list` (read-only) and matches it against the
// catalog.
func (s *Service) ScanInstalled(ctx context.Context) (core.HangarInstalled, error) {
	if s.W.WingetPath() == "" {
		return core.HangarInstalled{Winget: false, At: s.Now()}, nil
	}
	code, out, err := s.W.Winget(ctx, "list")
	if err != nil {
		return core.HangarInstalled{}, err
	}
	rows := updater.Rows(out)
	if len(rows) == 0 && updater.CheckFailed(code, out, 0) {
		return core.HangarInstalled{}, errors.New("winget couldn't read what's installed: try again")
	}
	pairs := make([][2]string, 0, len(rows))
	set := map[string]bool{}
	var ids []string
	for _, r := range rows {
		pairs = append(pairs, [2]string{r.Name, r.ID})
		if l := strings.ToLower(r.ID); r.ID != "" && !set[l] {
			set[l] = true
			ids = append(ids, l)
		}
	}
	res := core.HangarInstalled{Winget: true, Installed: MatchInstalled(Catalog, pairs), IDs: ids, At: s.Now()}
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = s.write("installed.json", res)
	return res, nil
}

// markInstalled adds what was just installed to the kept result.
func (s *Service) markInstalled(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var r core.HangarInstalled
	if !s.read("installed.json", &r) {
		return
	}
	has := func(l []string, v string) bool {
		for _, x := range l {
			if x == v {
				return true
			}
		}
		return false
	}
	if _, ok := Find(id); ok && !has(r.Installed, id) {
		r.Installed = append(r.Installed, id)
	}
	if l := strings.ToLower(id); !has(r.IDs, l) {
		r.IDs = append(r.IDs, l)
	}
	_ = s.write("installed.json", r)
}

var spaces = regexp.MustCompile(`\s+`)

// SearchLimit is how many results a search shows.
const SearchLimit = 40

// Search asks winget (read-only). Two searches run at once, the winget
// source alone and every source; the answer is every source's, or the
// winget source's when that one fails.
func (s *Service) Search(ctx context.Context, query string) (core.HangarSearch, error) {
	q := cut(strings.TrimSpace(spaces.ReplaceAllString(query, " ")), 60)
	if len([]rune(q)) < 2 {
		return core.HangarSearch{Q: q, Winget: true}, nil
	}
	if s.W.WingetPath() == "" {
		return core.HangarSearch{Q: q, Winget: false}, nil
	}
	type ans struct {
		code int
		out  string
		err  error
	}
	var all, win ans
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		all.code, all.out, all.err = s.W.Winget(ctx, "search", "--query", q)
	}()
	go func() {
		defer wg.Done()
		win.code, win.out, win.err = s.W.Winget(ctx, "search", "--query", q, "--source", "winget")
	}()
	wg.Wait()
	if ctx.Err() != nil {
		return core.HangarSearch{}, ctx.Err()
	}
	failed := func(a ans) bool { return a.err != nil || updater.CheckFailed(a.code, a.out, len(updater.Rows(a.out))) }
	use := all
	if failed(all) {
		if failed(win) || len(updater.Rows(win.out)) == 0 {
			if all.err != nil {
				return core.HangarSearch{}, all.err
			}
			return core.HangarSearch{}, errors.New("winget couldn't reach its sources. Check the internet connection and try again")
		}
		use = win
	}
	inst := map[string]bool{}
	if c := s.Cached(); c != nil {
		for _, id := range c.IDs {
			inst[id] = true
		}
	}
	return SearchItems(q, use.out, inst), nil
}

// SearchItems reads a winget search table: Name, Id, Version, [Match],
// [Source], taken by position (the headers follow the Windows language).
func SearchItems(q, out string, installed map[string]bool) core.HangarSearch {
	res := core.HangarSearch{Q: q, Winget: true}
	seen := map[string]bool{}
	for _, r := range updater.Rows(out) {
		if !IDRE.MatchString(r.ID) || seen[strings.ToLower(r.ID)] {
			continue
		}
		seen[strings.ToLower(r.ID)] = true
		src := strings.ToLower(r.Source)
		if src != "winget" && src != "msstore" {
			src = SourceOf(r.ID)
		}
		ver := r.Version
		if l := strings.ToLower(ver); l == "unknown" || l == "desconocido" {
			ver = ""
		}
		f := core.HangarFound{ID: r.ID, Name: strings.TrimSpace(strings.ReplaceAll(r.Name, "…", "")), Version: ver, Source: src,
			Installed: installed[strings.ToLower(r.ID)]}
		if len(res.Items) < SearchLimit {
			res.Items = append(res.Items, f)
		} else {
			res.More++
		}
	}
	return res
}

// InstallArgs is winget's command line for one app. scope false leaves
// the scope to the package.
func InstallArgs(a core.HangarApp, o core.HangarOpts, interactive, scope bool) []string {
	src := a.Source
	if src != "winget" && src != "msstore" {
		src = SourceOf(a.ID)
	}
	mode := "--silent"
	if interactive {
		mode = "--interactive" // the installer shows its own windows and questions
	}
	args := []string{"install", "--id", a.ID, "--exact", "--source", src, mode,
		"--accept-package-agreements", "--accept-source-agreements", "--disable-interactivity"}
	if o.Skip {
		args = append(args, "--no-upgrade")
	}
	if scope && (o.Scope == "user" || o.Scope == "machine") && src == "winget" { // Store apps are always per user
		args = append(args, "--scope", o.Scope)
	}
	return args
}

// Install installs one app and adds the result to the batch run in the
// history (a cancelled one isn't added).
func (s *Service) Install(ctx context.Context, a core.HangarApp, o core.HangarOpts, run string, interactive bool, report func(core.UpdProgress)) core.HangarResult {
	if report == nil {
		report = func(core.UpdProgress) {}
	}
	a = AppOf(a)
	r := s.install(ctx, a, o, interactive, report)
	if ctx.Err() != nil && r.St != "done" {
		r = core.HangarResult{St: "cancel", Msg: "Cancelled"}
	}
	if r.St == "cancel" {
		return r
	}
	now := s.Now()
	s.historyAdd(run, core.HangarRunItem{ID: a.ID, Name: cut(a.Name, 80), Source: a.Source, St: r.St, Msg: r.Msg, At: now}, o.Scope)
	switch r.St {
	case "done", "skip":
		s.markInstalled(a.ID)
	}
	if s.Rec != nil {
		switch r.St {
		case "done":
			sum := r.Msg
			if sum == "" {
				sum = "From " + a.Source + " (" + a.ID + ")."
			}
			_, _ = s.Rec.AddActivity(context.Background(), core.Activity{Kind: "hangar.install", Title: a.Name + " installed", Outcome: core.OutcomeSuccess, Summary: sum})
		case "fail":
			var det []string
			if r.Info != nil {
				for _, kv := range [][2]string{{"winget code", r.Info.Code}, {"Installer code", r.Info.ICode}, {"Log", r.Info.Log}} {
					if kv[1] != "" {
						det = append(det, kv[0]+": "+kv[1])
					}
				}
			}
			_, _ = s.Rec.AddActivity(context.Background(), core.Activity{Kind: "hangar.install", Title: a.Name + " could not be installed", Outcome: core.OutcomeFailed,
				Summary: r.Msg, Details: strings.Join(det, "\n")})
		}
	}
	return r
}

func (s *Service) install(ctx context.Context, a core.HangarApp, o core.HangarOpts, interactive bool, report func(core.UpdProgress)) core.HangarResult {
	exe := s.W.WingetPath()
	if exe == "" {
		return core.HangarResult{St: "fail", Msg: "winget isn't available on this PC. Install or update App Installer from the Microsoft Store."}
	}
	mb := 0.0
	rep := func(p core.UpdProgress) {
		if p.MB > 0 {
			mb = p.MB
		}
		report(p)
	}
	args := InstallArgs(a, o, interactive, true)
	code, out, err := s.W.StreamWinget(ctx, exe, args, 0, rep)
	note := ""
	if err == nil && ctx.Err() == nil && hasScope(args) && updater.HexCode(code) == noApplicable {
		// No installer for that scope: install it the only way the package offers.
		report(core.UpdProgress{St: "down", MB: mb})
		note = "This app only installs for your account."
		if o.Scope == "user" {
			note = "This app only installs for all users."
		}
		code, out, err = s.W.StreamWinget(ctx, exe, InstallArgs(a, o, interactive, false), 0, rep)
	}
	if ctx.Err() != nil {
		return core.HangarResult{St: "cancel", Msg: "Cancelled"}
	}
	if err != nil {
		return core.HangarResult{St: "fail", Msg: core.Sentence(err.Error()), MB: mb}
	}
	hex := updater.HexCode(code)
	switch {
	case updater.Succeeded(code, out):
		return core.HangarResult{St: "done", Msg: note, MB: mb}
	case updater.RebootOK(code):
		return core.HangarResult{St: "done", Msg: "Installed. Restart the PC to finish.", MB: mb, Reboot: true}
	case hex == already:
		return core.HangarResult{St: "skip", Msg: "Already installed", MB: mb}
	case upToDate[hex]:
		return core.HangarResult{St: "skip", Msg: "Already installed and up to date", MB: mb}
	}
	info, reboot := updater.Describe(code, out, a.Name, a.Source != "msstore")
	if reboot {
		return core.HangarResult{St: "done", Msg: info.Msg, MB: mb, Reboot: true}
	}
	return core.HangarResult{St: "fail", Msg: strings.TrimSpace(info.Msg + " " + info.Hint), MB: mb, Info: &info}
}

func hasScope(args []string) bool {
	for _, a := range args {
		if a == "--scope" {
			return true
		}
	}
	return false
}

// ---- history ----------------------------------------------------------------------

func (s *Service) historyAdd(run string, it core.HangarRunItem, scope string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var runs []core.HangarRun
	s.read("history.json", &runs)
	idx := -1
	for i := range runs {
		if runs[i].Run == run {
			idx = i
			break
		}
	}
	if idx < 0 {
		runs = append([]core.HangarRun{{Run: run, At: it.At, Scope: scope}}, runs...)
		idx = 0
	}
	r := &runs[idx]
	items := r.Items[:0:0]
	for _, x := range r.Items {
		if x.ID != it.ID {
			items = append(items, x)
		}
	}
	r.Items = append(items, it)
	r.End = it.At
	if len(runs) > MaxRuns {
		runs = runs[:MaxRuns]
	}
	_ = s.write("history.json", runs)
}

// History is every batch, newest first.
func (s *Service) History() []core.HangarRun {
	s.mu.Lock()
	defer s.mu.Unlock()
	var runs []core.HangarRun
	s.read("history.json", &runs)
	return runs
}

// ClearHistory empties the history and returns what it had (for undo).
func (s *Service) ClearHistory() ([]core.HangarRun, error) {
	old := s.History()
	s.mu.Lock()
	defer s.mu.Unlock()
	return old, s.write("history.json", []core.HangarRun{})
}

// RestoreHistory puts back what ClearHistory returned.
func (s *Service) RestoreHistory(runs []core.HangarRun) error {
	if len(runs) > MaxRuns {
		runs = runs[:MaxRuns]
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.write("history.json", runs)
}

// ---- what is kept -----------------------------------------------------------------

type savedPrefs struct {
	Sel  []core.HangarApp `json:"sel"`
	Opts *core.HangarOpts `json:"opts"`
	Kits []core.HangarKit `json:"kits"`
}

// Prefs are the selection, the options (skip what is installed, by
// default) and the user's kits.
func (s *Service) Prefs() core.HangarPrefs {
	s.mu.Lock()
	defer s.mu.Unlock()
	var p savedPrefs
	s.read("prefs.json", &p)
	out := core.HangarPrefs{Opts: core.HangarOpts{Skip: true}, Kits: p.Kits}
	if p.Opts != nil {
		out.Opts = *p.Opts
	}
	for _, a := range p.Sel {
		if IDRE.MatchString(a.ID) {
			out.Sel = append(out.Sel, AppOf(a))
		}
	}
	return out
}

// SavePrefs keeps them.
func (s *Service) SavePrefs(p core.HangarPrefs) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	o := p.Opts
	return s.write("prefs.json", savedPrefs{Sel: p.Sel, Opts: &o, Kits: p.Kits})
}

// ---- kits as files ----------------------------------------------------------------

var unsafeName = regexp.MustCompile(`[<>:"/\\|?*\x00-\x1f]+`)

func (s *Service) exportDir() string {
	if s.ExportDir != "" {
		return s.ExportDir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "."
	}
	if d := filepath.Join(home, "Downloads"); isDir(d) {
		return d
	}
	return home
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

// ExportKit saves a kit as a file in Downloads, never over another file.
func (s *Service) ExportKit(k core.HangarKit) (string, error) {
	b, _ := json.Marshal(map[string]any{"name": k.Name, "apps": k.Apps})
	name, apps, ok := CleanKit(b)
	if !ok {
		return "", errors.New("the kit is empty")
	}
	base := strings.TrimSpace(unsafeName.ReplaceAllString(name, ""))
	if base == "" {
		base = "App Hangar kit"
	}
	dir := s.exportDir()
	path := filepath.Join(dir, base+".json")
	for i := 2; ; i++ {
		if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			break
		}
		path = filepath.Join(dir, fmt.Sprintf("%s (%d).json", base, i))
	}
	out, err := marshalIndent(map[string]any{"format": KitFormat, "version": 1, "name": name,
		"created": s.Now().Format("2006-01-02"), "apps": apps})
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(path, out, 0o644); err != nil {
		return "", err
	}
	return path, nil
}

func marshalIndent(v any) ([]byte, error) {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	e.SetIndent("", "  ")
	if err := e.Encode(v); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// ErrNotAKit: the file isn't an App Hangar kit.
var ErrNotAKit = errors.New("that file isn't an App Hangar kit")

// ImportKit reads a kit file (up to 1 MB).
func (s *Service) ImportKit(path string) (core.HangarKit, error) {
	path = strings.Trim(strings.TrimSpace(path), `"'`)
	if strings.HasPrefix(path, "~") {
		if home, err := os.UserHomeDir(); err == nil {
			path = filepath.Join(home, strings.TrimPrefix(path[1:], string(filepath.Separator)))
		}
	}
	st, err := os.Stat(path)
	if err != nil {
		return core.HangarKit{}, errors.New("there's no file at that path")
	}
	if st.IsDir() || st.Size() > 1<<20 {
		return core.HangarKit{}, ErrNotAKit
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return core.HangarKit{}, err
	}
	name, apps, ok := CleanKit(b)
	if !ok {
		return core.HangarKit{}, ErrNotAKit
	}
	return core.HangarKit{Name: name, Apps: apps}, nil
}
