package autopilot

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/routines"
)

// Files in ATLAS's data folder. Both ATLAS (while it is open) and its
// background process read and write them; lock() keeps two writers apart.
const (
	routinesFile  = "routines.json"
	notifyFile    = "notify.json"
	logFile       = "routines-log.json"
	stateFile     = "routines-state.json"
	decisionsFile = "routines-decisions.json"
	muteFile      = "routines-mute.json"
	engineFile    = "routines-engine.json"
	lockFile      = "routines.lock"
)

// LogSize is how many runs the log keeps (StellarHub keeps 100).
const LogSize = 100

// evState is one trigger's memory between checks (StellarHub's st["ev"]).
type evState struct {
	Sig   string           `json:"sig"`
	V     *bool            `json:"v,omitempty"`
	Boot  int64            `json:"boot,omitempty"`
	Login int64            `json:"login,omitempty"`
	Armed *bool            `json:"armed,omitempty"`
	Since int64            `json:"since,omitempty"`
	Done  bool             `json:"done,omitempty"`
	Files map[string]int64 `json:"files,omitempty"`
	Pend  map[string]int64 `json:"pend,omitempty"`
	Ready bool             `json:"ready,omitempty"`
	At    int64            `json:"at,omitempty"`
}

// state is what the engine remembers between checks.
type state struct {
	Last     map[string]int64    `json:"last"`     // routine → last run (Unix s)
	Fired    map[string]int64    `json:"fired"`    // trigger → last time it fired
	Ev       map[string]*evState `json:"ev"`       // trigger → its memory
	Retry    map[string]int64    `json:"retry"`    // routine → when to try again
	Deferred map[string]string   `json:"deferred"` // routine → why it was due (held back by full screen)
	Junk     *junkMeasure        `json:"junk,omitempty"`
}

type junkMeasure struct {
	At    int64 `json:"at"`
	Bytes int64 `json:"bytes"`
}

func newState() *state {
	return &state{Last: map[string]int64{}, Fired: map[string]int64{}, Ev: map[string]*evState{},
		Retry: map[string]int64{}, Deferred: map[string]string{}}
}

func (s *Service) path(name string) string { return filepath.Join(s.d.DataDir, name) }

func readJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// writeJSON writes atomically: a half-written file is never read.
func writeJSON(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(b)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}

// lock keeps ATLAS and its background process from writing the same file
// at once. A lock older than 10 s was left by a process that ended.
func (s *Service) lock() func() {
	p := s.path(lockFile)
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	deadline := time.Now().Add(5 * time.Second)
	for {
		f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			f.WriteString(strconv.Itoa(os.Getpid()))
			f.Close()
			return func() { os.Remove(p) }
		}
		if st, serr := os.Stat(p); serr == nil && time.Since(st.ModTime()) > 10*time.Second {
			os.Remove(p)
			continue
		}
		if time.Now().After(deadline) || !errors.Is(err, os.ErrExist) {
			return func() {} // better to write than to hang
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (s *Service) loadRoutines() ([]core.Routine, error) {
	var rs []core.Routine
	err := readJSON(s.path(routinesFile), &rs)
	if errors.Is(err, os.ErrNotExist) {
		return []core.Routine{}, nil
	}
	if err != nil {
		return nil, errors.New("the routines file couldn't be read (" + err.Error() + ")")
	}
	for i := range rs {
		fix(&rs[i])
	}
	return rs, nil
}

// fix fills what an older or hand-edited file leaves out.
func fix(r *core.Routine) {
	if r.ID == "" {
		r.ID = routines.NewID()
	}
	if r.Name == "" {
		r.Name = "Routine"
	}
	if r.CondMode != "any" {
		r.CondMode = "all"
	}
	if r.Priority == "" {
		r.Priority = "normal"
	}
	if r.After.OnFail == "" {
		r.After = routines.DefaultAfter()
	}
	if r.Notify.When == "" {
		r.Notify = routines.DefaultNotify()
	}
	for _, l := range []*[]core.RoutineItem{&r.Triggers, &r.Conds, &r.Acts} {
		if *l == nil {
			*l = []core.RoutineItem{}
		}
		for i := range *l {
			if (*l)[i].P == nil {
				(*l)[i].P = map[string]any{}
			}
		}
	}
}

func (s *Service) loadState() *state {
	st := newState()
	if err := readJSON(s.path(stateFile), st); err != nil {
		return newState()
	}
	if st.Last == nil {
		st.Last = map[string]int64{}
	}
	if st.Fired == nil {
		st.Fired = map[string]int64{}
	}
	if st.Ev == nil {
		st.Ev = map[string]*evState{}
	}
	if st.Retry == nil {
		st.Retry = map[string]int64{}
	}
	if st.Deferred == nil {
		st.Deferred = map[string]string{}
	}
	return st
}

func (s *Service) saveState(st *state) {
	if err := writeJSON(s.path(stateFile), st); err != nil {
		s.log.Error("save routines state", "error", err)
	}
}

func (s *Service) loadLog() []core.RunEntry {
	var l []core.RunEntry
	_ = readJSON(s.path(logFile), &l)
	return l
}

func (s *Service) appendLog(e core.RunEntry) {
	defer s.lock()()
	l := append([]core.RunEntry{e}, s.loadLog()...)
	if len(l) > LogSize {
		l = l[:LogSize]
	}
	if err := writeJSON(s.path(logFile), l); err != nil {
		s.log.Error("save routines log", "error", err)
	}
}

func (s *Service) loadDecisions() []core.Decision {
	var d []core.Decision
	_ = readJSON(s.path(decisionsFile), &d)
	return d
}

func (s *Service) saveDecisions(d []core.Decision) error {
	if d == nil {
		d = []core.Decision{}
	}
	return writeJSON(s.path(decisionsFile), d)
}

func logID() string {
	return strings.TrimPrefix(routines.NewID(), "r") + strconv.FormatInt(time.Now().UnixNano()%1000, 10)
}
