// Package updater is Program Updater (StellarHub's engine/updater.py):
// everything on this PC that can be updated. Apps, the Store, components
// and developer tools come from winget; Windows Update from its own COM
// interface; pip and npm packages from the user's Python and Node.js.
// Searching only reads; installing happens one item at a time from the
// interface's queue.
package updater

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

// Windows is what only Windows has: Windows Update, Defender, the pause
// and the Store's own setting. Nil elsewhere.
type Windows interface {
	Admin() bool
	Scan(ctx context.Context) (core.WinScan, error)
	Install(ctx context.Context, uid string, report func(core.UpdProgress)) core.UpdResult
	Defender(ctx context.Context) core.UpdResult
	SetPause(ctx context.Context, weeks int) (time.Time, error)
	StoreAuto(ctx context.Context) (core.StoreAuto, error)
	SetStoreAuto(ctx context.Context, on bool) (core.StoreAuto, error)
	WebView2() string
}

// ErrNeedsAdmin: the change needs administrator rights, which ATLAS never
// asks for itself.
var ErrNeedsAdmin = errors.New("this needs administrator rights: open ATLAS as administrator and try again")

// ErrWindowsOnly: Windows Update, the Store and Defender exist only there.
var ErrWindowsOnly = errors.New("only on Windows")

// Service is Program Updater's engine.
type Service struct {
	dir    string
	Run    Command
	Stream Streamer
	Look   func(string) (string, error)
	Win    Windows
	// Programs lists the installed programs for the publisher and website
	// winget doesn't give.
	Programs func(ctx context.Context) []Installed
	Rec      core.ActivityRecorder
	// OnSchedule is told when the Schedule tab changes (Scheduled Tasks
	// keeps the routine that runs it).
	OnSchedule func(core.UpdSchedule) error

	mu       sync.Mutex
	cache    core.UpdaterCache
	ignored  map[string]string
	schedule core.UpdSchedule
	loaded   bool
}

// New returns the engine keeping its data in dir.
func New(dir string, win Windows) *Service {
	return &Service{dir: dir, Run: execCommand, Stream: execStream, Look: exec.LookPath, Win: win}
}

type saved struct {
	Cache    core.UpdaterCache `json:"cache"`
	Ignored  map[string]string `json:"ignored"`
	Schedule *core.UpdSchedule `json:"schedule"`
}

func (s *Service) load() {
	if s.loaded {
		return
	}
	s.loaded = true
	s.ignored, s.schedule = map[string]string{}, core.DefaultUpdSchedule()
	b, err := os.ReadFile(filepath.Join(s.dir, "updater.json"))
	if err != nil {
		return
	}
	var v saved
	if json.Unmarshal(b, &v) != nil {
		return
	}
	s.cache = v.Cache
	if v.Ignored != nil {
		s.ignored = v.Ignored
	}
	if v.Schedule != nil {
		sc := *v.Schedule
		def := core.DefaultUpdSchedule()
		for k, on := range def.Inc {
			if _, ok := sc.Inc[k]; !ok {
				if sc.Inc == nil {
					sc.Inc = map[string]bool{}
				}
				sc.Inc[k] = on
			}
		}
		s.schedule = sc
	}
}

func (s *Service) save() error {
	sc := s.schedule
	b, err := json.MarshalIndent(saved{Cache: s.cache, Ignored: s.ignored, Schedule: &sc}, "", " ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	tmp := filepath.Join(s.dir, "updater.json.tmp")
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(s.dir, "updater.json"))
}

func (s *Service) has(name string) string {
	for _, n := range []string{name, name + ".exe", name + ".cmd"} {
		if p, err := s.Look(n); err == nil {
			return p
		}
	}
	return ""
}

// Status says what this PC can do.
func (s *Service) Status(context.Context) core.UpdaterStatus {
	st := core.UpdaterStatus{Winget: s.has("winget") != "", Windows: s.Win != nil}
	if s.Win != nil {
		st.Admin = s.Win.Admin()
	}
	return st
}

// Cached is the last results kept from an earlier check.
func (s *Service) Cached() core.UpdaterCache {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	return s.cache
}

func (s *Service) keep(f func(c *core.UpdaterCache)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	f(&s.cache)
	_ = s.save()
}

func (s *Service) winget(ctx context.Context, args ...string) (int, string, error) {
	exe := s.has("winget")
	if exe == "" {
		return 0, "", errNoWinget
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Minute)
	defer cancel()
	code, out, err := s.Run(ctx, exe, append(args, "--accept-source-agreements", "--disable-interactivity")...)
	if err != nil && ctx.Err() == context.DeadlineExceeded {
		return code, out, errors.New("windows took too long to answer: try again")
	}
	return code, out, err
}

var errNoWinget = errors.New("winget isn't available on this PC")

// wingetOne asks about one package: a winget ID is looked up in the winget
// source only, which is faster; not found there, in every source.
func (s *Service) wingetOne(ctx context.Context, wid string, args ...string) (string, error) {
	if strings.Contains(wid, ".") {
		code, out, err := s.winget(ctx, append(args, "--source", "winget")...)
		if err != nil || uint32(code) != 0x8A150014 {
			return out, err
		}
	}
	_, out, err := s.winget(ctx, args...)
	return out, err
}

// ScanApps asks winget what it can update and what is installed outside it.
func (s *Service) ScanApps(ctx context.Context, progress func(float64, string)) (core.AppsScan, error) {
	if s.has("winget") == "" {
		return core.AppsScan{Winget: false}, nil
	}
	progress(.05, "Asking winget what’s new…")
	var (
		wg            sync.WaitGroup
		upCode        int
		up, list, pin string
		upErr         error
		progs         []Installed
	)
	wg.Add(3)
	go func() {
		defer wg.Done()
		// With the pinned packages: an app kept on its version must stay
		// visible so it can be unpinned. An old winget without the flag is
		// asked again without it.
		upCode, up, upErr = s.winget(ctx, "upgrade", "--include-unknown", "--include-pinned")
		if upErr == nil && uint32(upCode) == 0x8A150002 {
			upCode, up, upErr = s.winget(ctx, "upgrade", "--include-unknown")
		}
	}()
	go func() { defer wg.Done(); _, list, _ = s.winget(ctx, "list") }()
	go func() { defer wg.Done(); _, pin, _ = s.winget(ctx, "pin", "list") }()
	if s.Programs != nil {
		progs = s.Programs(ctx)
	}
	wg.Wait()
	if ctx.Err() != nil {
		return core.AppsScan{}, ctx.Err()
	}
	if upErr != nil {
		return core.AppsScan{}, upErr
	}
	if CheckFailed(upCode, up, len(Rows(up))) {
		// No internet or a broken source: never "everything is up to date".
		return core.AppsScan{Winget: true, Failed: "offline", At: time.Now()}, nil
	}
	progress(.45, "Reading what’s installed…")
	wv := ""
	if s.Win != nil {
		wv = s.Win.WebView2()
	}
	r := BuildApps(up, list, pin, progs, wv)
	r.At = time.Now()
	s.keep(func(c *core.UpdaterCache) { c.Apps = &r })
	return r, nil
}

// ScanWindows searches Windows Update (20-60 seconds).
func (s *Service) ScanWindows(ctx context.Context, progress func(float64, string)) (core.WinScan, error) {
	if s.Win == nil {
		return core.WinScan{}, ErrWindowsOnly
	}
	progress(.1, "Searching Windows Update…")
	// The search reports no progress: creep forward so it looks alive.
	stop := make(chan struct{})
	go func() {
		p := .1
		t := time.NewTicker(time.Second)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				p = min(.9, p+(.9-p)*.06)
				progress(p, "Searching Windows Update…")
			}
		}
	}()
	r, err := s.Win.Scan(ctx)
	close(stop)
	if err != nil {
		return r, err
	}
	r.At = time.Now()
	s.keep(func(c *core.UpdaterCache) { c.Win = &r })
	return r, nil
}

func (s *Service) python() string {
	if runtime.GOOS == "windows" {
		if p := s.has("py"); p != "" {
			return p
		}
		return s.has("python")
	}
	if p := s.has("python3"); p != "" {
		return p
	}
	return s.has("python")
}

var pyVersion = regexp.MustCompile(`^Python \d`)

// ScanDev reads outdated pip and npm packages and the tools' versions.
func (s *Service) ScanDev(ctx context.Context, progress func(float64, string)) (core.DevScan, error) {
	out := core.DevScan{}
	progress(.1, "Asking pip…")
	var wg sync.WaitGroup
	var mu sync.Mutex
	wg.Add(3)
	go func() {
		defer wg.Done()
		py := s.python()
		if py == "" {
			return
		}
		c, v, err := s.Run(ctx, py, "--version")
		v = strings.TrimSpace(v)
		// Windows' Store alias answers "Python was not found…": not a version.
		if err != nil || c != 0 || !pyVersion.MatchString(v) {
			return
		}
		mu.Lock()
		out.Python = strings.TrimPrefix(v, "Python ")
		mu.Unlock()
		c, j, err := s.Run(ctx, py, "-m", "pip", "list", "--outdated", "--format=json", "--disable-pip-version-check")
		mu.Lock()
		defer mu.Unlock()
		start := strings.Index(j, "[")
		if err != nil || c != 0 || start < 0 {
			out.PipError = lastLine(j, "pip didn't answer")
			return
		}
		var pk []struct {
			Name    string `json:"name"`
			Version string `json:"version"`
			Latest  string `json:"latest_version"`
		}
		if json.Unmarshal([]byte(j[start:strings.LastIndex(j, "]")+1]), &pk) != nil {
			out.PipError = "pip's answer couldn't be read"
			return
		}
		for _, p := range pk {
			out.Pip = append(out.Pip, core.DevPkg{Name: p.Name, From: p.Version, To: p.Latest})
		}
	}()
	go func() {
		defer wg.Done()
		node := s.has("node")
		if node == "" {
			return
		}
		_, v, _ := s.Run(ctx, node, "--version")
		mu.Lock()
		out.Node = strings.TrimPrefix(strings.TrimSpace(v), "v")
		mu.Unlock()
		npm := s.has("npm")
		if npm == "" {
			return
		}
		_, j, err := s.Run(ctx, npm, "outdated", "-g", "--json")
		mu.Lock()
		defer mu.Unlock()
		var data map[string]json.RawMessage
		if err != nil || json.Unmarshal([]byte(strings.TrimSpace(j+" ")), &data) != nil {
			if strings.TrimSpace(j) == "" && err == nil {
				return // nothing outdated
			}
			out.NpmError = lastLine(j, "npm didn't answer")
			return
		}
		if e, ok := data["error"]; ok {
			var er struct{ Summary, Code string }
			_ = json.Unmarshal(e, &er)
			out.NpmError = firstNonEmpty(er.Summary, er.Code, "npm")
			return
		}
		for name, raw := range data {
			var d struct{ Current, Latest string }
			if json.Unmarshal(raw, &d) == nil {
				out.Npm = append(out.Npm, core.DevPkg{Name: name, From: d.Current, To: d.Latest})
			}
		}
		sortPkgs(out.Npm)
	}()
	go func() {
		defer wg.Done()
		for _, t := range devTools {
			exe := s.has(t.cmd)
			if exe == "" {
				continue
			}
			_, txt, err := s.Run(ctx, exe, t.arg)
			if err != nil {
				continue
			}
			m := t.rx.FindStringSubmatch(strings.ReplaceAll(txt, "\x00", ""))
			if m == nil {
				continue
			}
			mu.Lock()
			if t.name == "Git" {
				out.Git = m[1]
			} else {
				out.Tools = append(out.Tools, [2]string{t.name, m[1]})
			}
			mu.Unlock()
		}
	}()
	progress(.4, "Asking npm…")
	wg.Wait()
	if ctx.Err() != nil {
		return out, ctx.Err()
	}
	out.At = time.Now()
	s.keep(func(c *core.UpdaterCache) { c.Dev = &out })
	return out, nil
}

var devTools = []struct {
	name, cmd, arg string
	rx             *regexp.Regexp
}{
	{"Git", "git", "--version", regexp.MustCompile(`(\d+\.\d+\.\d+(?:\.windows\.\d+)?)`)},
	{"PowerShell 7", "pwsh", "--version", regexp.MustCompile(`(\d+\.\d+\.\d+)`)},
	{"WSL", "wsl", "--version", regexp.MustCompile(`(\d+\.\d+\.\d+(?:\.\d+)?)`)},
	{"uv", "uv", "--version", regexp.MustCompile(`(\d+\.\d+\.\d+)`)},
}

func lastLine(s, def string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if l := strings.TrimSpace(lines[len(lines)-1]); l != "" {
		if len(l) > 200 {
			l = l[:200]
		}
		return l
	}
	return def
}

func firstNonEmpty(v ...string) string {
	for _, x := range v {
		if x != "" {
			return x
		}
	}
	return ""
}

// Notes are the release notes the publisher puts on winget.
func (s *Service) Notes(ctx context.Context, wid string) (core.UpdNotes, error) {
	out, err := s.wingetOne(ctx, wid, "show", "--id", wid, "--exact")
	if err != nil {
		return core.UpdNotes{}, err
	}
	return ParseNotes(out), nil
}

// Pin keeps a package on its current version (winget pin).
func (s *Service) Pin(ctx context.Context, wid string) error {
	_, err := s.wingetOne(ctx, wid, "pin", "add", "--id", wid, "--exact")
	return err
}

// Unpin lets a package update again.
func (s *Service) Unpin(ctx context.Context, wid string) error {
	_, err := s.wingetOne(ctx, wid, "pin", "remove", "--id", wid, "--exact")
	return err
}

// Ignored are the versions the user ignores, by update.
func (s *Service) Ignored() map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	out := map[string]string{}
	for k, v := range s.ignored {
		out[k] = v
	}
	return out
}

// Ignore hides one version of an update.
func (s *Service) Ignore(id, version string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	s.ignored[id] = version
	return s.save()
}

// Unignore shows an update again.
func (s *Service) Unignore(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	delete(s.ignored, id)
	return s.save()
}

// SetPause pauses Windows Update for weeks (0 resumes).
func (s *Service) SetPause(ctx context.Context, weeks int) (time.Time, error) {
	if s.Win == nil {
		return time.Time{}, ErrWindowsOnly
	}
	if !s.Win.Admin() {
		return time.Time{}, ErrNeedsAdmin
	}
	t, err := s.Win.SetPause(ctx, weeks)
	if err == nil {
		s.keep(func(c *core.UpdaterCache) {
			if c.Win != nil {
				c.Win.Pause = t
			}
		})
		s.record(core.Activity{Kind: "updater.pause", Title: pauseTitle(weeks), Outcome: core.OutcomeSuccess})
	}
	return t, err
}

func pauseTitle(weeks int) string {
	switch weeks {
	case 0:
		return "Windows updates resumed"
	case 1:
		return "Windows updates paused for 1 week"
	}
	return fmt.Sprintf("Windows updates paused for %d weeks", weeks)
}

// StoreAuto says whether the Store updates apps on its own.
func (s *Service) StoreAuto(ctx context.Context) (core.StoreAuto, error) {
	if s.Win == nil {
		return core.StoreAuto{}, ErrWindowsOnly
	}
	return s.Win.StoreAuto(ctx)
}

// SetStoreAuto turns the Store's own updates on or off.
func (s *Service) SetStoreAuto(ctx context.Context, on bool) (core.StoreAuto, error) {
	if s.Win == nil {
		return core.StoreAuto{}, ErrWindowsOnly
	}
	if !s.Win.Admin() {
		return core.StoreAuto{}, ErrNeedsAdmin
	}
	r, err := s.Win.SetStoreAuto(ctx, on)
	if err == nil {
		t := "The Store updates apps on its own again"
		if !on {
			t = "The Store no longer updates apps on its own"
		}
		s.record(core.Activity{Kind: "updater.store", Title: t, Outcome: core.OutcomeSuccess})
	}
	return r, err
}

// Schedule is the Schedule tab's settings.
func (s *Service) Schedule() core.UpdSchedule {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	sc := s.schedule
	sc.Inc = map[string]bool{}
	for k, v := range s.schedule.Inc {
		sc.Inc[k] = v
	}
	sc.Exclude = append([]string(nil), s.schedule.Exclude...)
	return sc
}

// SaveSchedule keeps the Schedule tab's settings and tells Scheduled Tasks.
func (s *Service) SaveSchedule(sc core.UpdSchedule) error {
	s.mu.Lock()
	s.load()
	s.schedule = sc
	err := s.save()
	s.mu.Unlock()
	if err == nil && s.OnSchedule != nil {
		err = s.OnSchedule(sc)
	}
	return err
}

func (s *Service) record(a core.Activity) {
	if s.Rec != nil {
		_, _ = s.Rec.AddActivity(context.Background(), a)
	}
}

// Winget runs winget with the source agreements accepted and no prompts
// (App Hangar's list and search use it too).
func (s *Service) Winget(ctx context.Context, args ...string) (int, string, error) {
	return s.winget(ctx, args...)
}
