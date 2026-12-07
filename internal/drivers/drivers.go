// Package drivers is the Driver Updater: StellarHub's engine
// (engine/drivers.py, GPL-3.0). It lists every connected device's driver,
// asks Windows Update (fwupd on Linux) for newer signed drivers and
// installs the chosen ones after a restore point, explains devices with
// problems, removes devices that are no longer connected, backs drivers
// up with pnputil and puts them back, goes back to a version kept in the
// driver store and removes old copies there. Reading changes nothing;
// every change needs ATLAS to run as administrator (ATLAS never elevates
// itself), is previewed by the interface and is recorded.
package drivers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

// platform is one operating system's half of the Driver Updater.
type platform interface {
	// inventory lists the connected devices' drivers and the connected
	// devices with a problem.
	inventory(ctx context.Context) ([]core.Driver, []core.DeviceProblem, []string, error)
	// search asks for offers and every device the system knows (devsRead
	// is false when the devices couldn't be read).
	search(ctx context.Context) (offers []rawOffer, devs []pnpDevice, devsRead bool, err error)
	// install installs offers by id, reporting each step.
	install(ctx context.Context, ids []string, step func(installMsg)) error
	problems(ctx context.Context) (rawProblems, error)
	setEnabled(ctx context.Context, instance string, enable bool) error
	removeDevice(ctx context.Context, instance string) error
	history(ctx context.Context) ([]rawHistory, error)
	// exportDrivers copies every manufacturer driver into dest.
	exportDrivers(ctx context.Context, dest string, line func(string)) (string, error)
	thirdPartyCount() int
	addDrivers(ctx context.Context, path string, line func(string)) (code int, out string, err error)
	recycle(path string) error
	enumVersions(ctx context.Context, instance string) (string, error)
	infPath(inf string) string
	rollback(ctx context.Context, hw, infPath string) (reboot bool, err error)
	// storeXML is pnputil /enum-drivers /devices as XML (nil: not supported).
	storeXML(ctx context.Context) []byte
	packageFolder(oem, original string) string
	deletePackage(ctx context.Context, inf string) (code int, out string, err error)
	restorePoint(ctx context.Context, desc string) core.RestorePointResult
	restart(seconds int) error
	cancelRestart() error
	openDeviceManager() error
	openRestorePoints() error
	openFolder(path string) error
	admin() bool
	caps() core.DriverCaps
	documents() string
}

// rawOffer is one offer as Windows Update describes it.
type rawOffer struct {
	ID       string  `json:"id"`
	Title    string  `json:"title"`
	Class    string  `json:"cls"`
	Maker    string  `json:"maker"`
	Provider string  `json:"provider"`
	Model    string  `json:"model"`
	HW       string  `json:"hw"`
	Date     string  `json:"date"`
	MB       float64 `json:"mb"`
	Reboot   bool    `json:"reboot"`
	Browse   *bool   `json:"browse"`
}

// pnpDevice is a device Windows knows, connected or not.
type pnpDevice struct {
	Present bool     `json:"p"`
	Name    string   `json:"n"`
	Class   string   `json:"c"`
	HW      []string `json:"hw"`
	CID     []string `json:"cid"`
}

// installMsg is one line of the install script.
type installMsg struct {
	Step    string `json:"step"`
	ID      string `json:"id"`
	Code    int    `json:"code"`
	OK      bool   `json:"ok"`
	Reboot  bool   `json:"reboot"`
	HResult string `json:"hresult"`
	Msg     string `json:"msg"`
}

type rawProblems struct {
	Errors      []rawError `json:"errors"`
	Ghosts      []rawGhost `json:"ghosts"`
	Unsupported string     `json:"-"`
}

type rawError struct {
	Name  string `json:"name"`
	Class string `json:"cls"`
	ID    string `json:"id"`
	Code  int    `json:"code"`
	Maker string `json:"maker"`
}

type rawGhost struct {
	Name  string `json:"name"`
	Class string `json:"cls"`
	ID    string `json:"id"`
	Last  string `json:"last"`
}

type rawHistory struct {
	Date  string `json:"date"`
	Title string `json:"title"`
	Code  int    `json:"code"`
	HR    string `json:"hr"`
}

// Service implements core.DriverService.
type Service struct {
	p    platform
	data string
	rec  core.ActivityRecorder
	log  *slog.Logger
	now  func() time.Time

	mu       sync.Mutex
	cache    []core.Driver
	cacheAt  time.Time
	store    *core.DriverStore
	storeAt  time.Time
	searchMu sync.Mutex
}

// New creates the Driver Updater. dataDir is ATLAS's data folder.
func New(dataDir string, rec core.ActivityRecorder, log *slog.Logger) *Service {
	return newService(newPlatform(), dataDir, rec, log)
}

func newService(p platform, dataDir string, rec core.ActivityRecorder, log *slog.Logger) *Service {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	data := ""
	if dataDir != "" {
		data = filepath.Join(dataDir, "drivers")
	}
	return &Service{p: p, data: data, rec: rec, log: log, now: time.Now}
}

var _ core.DriverService = (*Service)(nil)

// Capabilities says what works on this system.
func (s *Service) Capabilities() core.DriverCaps {
	c := s.p.caps()
	c.Admin = s.p.admin()
	return c
}

// ---- inventory ---------------------------------------------------------------

// Drivers lists the connected devices' drivers (cached for two minutes)
// and the connected devices with a problem.
func (s *Service) Drivers(ctx context.Context) (core.DriverReport, error) {
	ds, probs, notes, err := s.p.inventory(ctx)
	r := core.DriverReport{At: s.now(), Notes: notes}
	if err != nil {
		return r, err
	}
	for i := range ds {
		ds[i].ID = fmt.Sprintf("d%d", i)
		ds[i].Class = strings.ToUpper(ds[i].Class)
		if ds[i].Class == "" {
			ds[i].Class = "OTHER"
		}
		ds[i].Inbox = strings.EqualFold(ds[i].Provider, "microsoft") && strings.HasPrefix(ds[i].Date, "2006-06-2")
		switch {
		case ds[i].Code == 22:
			ds[i].Status = "off"
		case ds[i].Code != 0:
			ds[i].Status = "err"
		default:
			ds[i].Status = "ok"
		}
	}
	for i := range probs {
		if probs[i].Problem == "" {
			probs[i].Problem = Explain(probs[i].Code)
		}
		if strings.TrimSpace(probs[i].Device) == "" {
			probs[i].Device = "Unknown device"
		}
	}
	r.Drivers, r.Problems = ds, probs
	s.mu.Lock()
	s.cache, s.cacheAt = ds, s.now()
	s.mu.Unlock()
	return r, nil
}

// list is the inventory, from the cache when it's recent.
func (s *Service) list(ctx context.Context, maxAge time.Duration) []core.Driver {
	s.mu.Lock()
	if s.cache != nil && s.now().Sub(s.cacheAt) < maxAge {
		c := s.cache
		s.mu.Unlock()
		return c
	}
	s.mu.Unlock()
	r, err := s.Drivers(ctx)
	if err != nil {
		return nil
	}
	return r.Drivers
}

func (s *Service) dropCache() {
	s.mu.Lock()
	s.cache, s.store = nil, nil
	s.mu.Unlock()
}

// Codes are Device Manager's problem codes in plain words (StellarHub's sentences).
var Codes = map[int]string{
	1: "It is not configured correctly.", 3: "The driver is damaged or the system is low on memory.", 10: "The device cannot start.",
	12: "It cannot find enough free resources.", 14: "The PC needs a restart for it to work.", 18: "Its drivers need to be reinstalled.",
	19: "Its registry configuration is damaged.", 21: "Windows is removing it.", 22: "It is disabled.",
	24: "It is not present, not working properly or missing drivers.", 28: "It has no driver installed.", 29: "It is disabled in the firmware (BIOS).",
	31: "Windows cannot load its drivers.", 32: "Its driver service is disabled.", 37: "The driver failed to start.",
	39: "The driver is missing or damaged.", 41: "Windows loaded the driver but cannot find the device.",
	43: "Windows stopped it because it reported a problem.", 45: "It is not connected right now.", 48: "Windows blocked its driver because of known problems.",
	52: "Windows cannot verify the digital signature of its driver.",
}

// Explain is a problem code in plain words.
func Explain(code int) string {
	if t, ok := Codes[code]; ok {
		return t
	}
	return fmt.Sprintf("Windows reports code %d.", code)
}

// ---- search --------------------------------------------------------------------

var searchPhases = []string{"Requesting the driver catalog for your PC", "Waiting for Windows Update to respond", "Comparing with your installed drivers"}

// LastSearch is the saved result of the last search.
func (s *Service) LastSearch() core.DriverSearch {
	var r core.DriverSearch
	if s.data == "" {
		return r
	}
	raw, err := os.ReadFile(filepath.Join(s.data, "last_search.json"))
	if err != nil || json.Unmarshal(raw, &r) != nil {
		return core.DriverSearch{}
	}
	if r.Source == "" {
		r.Source = s.p.caps().Source
	}
	return r
}

func (s *Service) saveSearch(r core.DriverSearch) {
	if s.data == "" {
		return
	}
	if err := writeJSON(filepath.Join(s.data, "last_search.json"), r); err != nil {
		s.log.Error("save the driver search", "error", err)
	}
}

// Search asks Windows Update (or fwupd) which drivers are available.
func (s *Service) Search(ctx context.Context, progress func(core.DriverSearchProgress)) (core.DriverSearch, error) {
	s.searchMu.Lock()
	defer s.searchMu.Unlock()
	say := func(p core.DriverSearchProgress) {
		if progress != nil {
			progress(p)
		}
	}
	say(core.DriverSearchProgress{Frac: .05, Text: "Connecting to Windows Update"})
	var drivers []core.Driver
	inv := make(chan struct{})
	go func() {
		defer close(inv)
		drivers = s.list(ctx, 2*time.Minute)
	}()
	type result struct {
		offers []rawOffer
		devs   []pnpDevice
		read   bool
		err    error
	}
	done := make(chan result, 1)
	go func() {
		o, d, read, err := s.p.search(ctx)
		done <- result{o, d, read, err}
	}()
	start := time.Now()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	var res result
wait:
	for {
		select {
		case res = <-done:
			break wait
		case <-tick.C:
			el := time.Since(start).Seconds()
			ph := min(len(searchPhases)-1, int(el/6))
			text := searchPhases[ph]
			if el <= 1 {
				text = "Connecting to Windows Update"
			}
			say(core.DriverSearchProgress{Frac: min(.85, .1+el/90), Phase: ph + 1, Text: text})
		}
	}
	if res.err != nil {
		if ctx.Err() != nil {
			return core.DriverSearch{}, ctx.Err()
		}
		s.record(ctx, "drivers.search", "Looked for new drivers", "", res.err)
		return core.DriverSearch{}, res.err
	}
	<-inv
	say(core.DriverSearchProgress{Frac: .92, Phase: 3, Text: "Comparing with your installed drivers"})
	out := core.DriverSearch{At: s.now(), Source: s.p.caps().Source, Updates: buildOffers(res.offers, drivers, res.devs, res.read)}
	s.saveSearch(out)
	say(core.DriverSearchProgress{Frac: 1, Phase: 4, Text: "Done"})
	summary := "Drivers up to date."
	if n := len(out.Updates); n == 1 {
		summary = "1 driver update available."
	} else if n > 1 {
		summary = fmt.Sprintf("%d driver updates available.", n)
	}
	s.record(ctx, "drivers.search", "Looked for new drivers", summary, nil)
	return out, nil
}

var verRE = regexp.MustCompile(`\d+(?:\.\d+)+`)

// verFromTitle is the last version in an offer's title.
func verFromTitle(t string) string {
	m := verRE.FindAllString(t, -1)
	if len(m) == 0 {
		return ""
	}
	return m[len(m)-1]
}

// idPrefix is true when hardware id short is long or a less specific form
// of it, cut at a separator.
func idPrefix(short, long string) bool {
	return strings.HasPrefix(long, short) && (len(long) == len(short) || strings.ContainsRune(`&\_`, rune(long[len(short)])))
}

// match is the installed driver an offer replaces.
func match(o rawOffer, drivers []core.Driver) *core.Driver {
	hw, model := strings.ToLower(o.HW), strings.ToLower(o.Model)
	var best *core.Driver
	for i := range drivers {
		dh := strings.ToLower(drivers[i].HW)
		if hw != "" && dh != "" && (idPrefix(hw, dh) || idPrefix(dh, hw)) {
			if best == nil || len(dh) > len(best.HW) {
				best = &drivers[i]
			}
		}
	}
	if best == nil && model != "" {
		for i := range drivers {
			if strings.ToLower(drivers[i].Name) == model {
				return &drivers[i]
			}
		}
	}
	return best
}

// devicesFor are the devices that list hwid among their ids.
func devicesFor(hwid string, devs []pnpDevice) []pnpDevice {
	h := strings.ToLower(strings.TrimSpace(hwid))
	if h == "" {
		return nil
	}
	var out []pnpDevice
	for _, d := range devs {
		for _, x := range append(append([]string(nil), d.HW...), d.CID...) {
			if strings.ToLower(x) == h {
				out = append(out, d)
				break
			}
		}
	}
	return out
}

// classify applies StellarHub's (and Windows Settings') rules: only a
// driver Windows itself would install, for a connected device, not older
// and of the same kind, is ticked.
func classify(o *core.DriverOffer, raw rawOffer, devs []pnpDevice, read bool) {
	found := devicesFor(raw.HW, devs)
	var live []pnpDevice
	for _, d := range found {
		if d.Present {
			live = append(live, d)
		}
	}
	switch {
	case len(live) > 0:
		o.Present, o.Device = "yes", live[0].Name
	case len(found) > 0:
		o.Present, o.Device = "no", found[0].Name
	}
	o.Optional = raw.Browse == nil || *raw.Browse
	if o.Present == "no" {
		o.Current = nil // the driver it was paired with belongs to another, connected device
	} else if o.Present == "" && o.Current != nil {
		o.Present = "yes"
	}
	_ = read
	cur := o.Current
	o.Older = cur != nil && cur.Date != "" && o.Date != "" && o.Date < cur.Date
	o.ClassChange = cur != nil && cur.Class != "" && o.Class != "" && !strings.EqualFold(cur.Class, o.Class)
	o.Preselect = o.Present == "yes" && !o.Optional && !o.Older && !o.ClassChange
}

func buildOffers(raw []rawOffer, drivers []core.Driver, devs []pnpDevice, read bool) []core.DriverOffer {
	out := []core.DriverOffer{}
	for _, u := range raw {
		if u.ID == "" {
			continue
		}
		maker := u.Maker
		if maker == "" {
			maker = u.Provider
		}
		o := core.DriverOffer{ID: u.ID, Title: u.Title, Ver: verFromTitle(u.Title), Date: u.Date, MB: u.MB, Reboot: u.Reboot,
			Class: strings.ToUpper(u.Class), Maker: maker, Model: u.Model, HW: u.HW}
		if d := match(u, drivers); d != nil {
			o.Current = &core.DriverInUse{Name: d.Name, Version: d.Version, Date: d.Date, Class: d.Class, Provider: d.Provider,
				Instance: d.Instance, Inf: d.Inf, Service: d.Service}
		}
		classify(&o, u, devs, read)
		out = append(out, o)
	}
	return out
}

// ---- install --------------------------------------------------------------------

var updateIDRE = regexp.MustCompile(`^[0-9a-fA-F-]{36}$`)

// Install installs the chosen offers one by one, after a restore point.
func (s *Service) Install(ctx context.Context, ids []string, progress func(core.DriverStep)) (core.DriverInstallResult, error) {
	say := func(st core.DriverStep) {
		if progress != nil {
			progress(st)
		}
	}
	var res core.DriverInstallResult
	if !s.p.admin() {
		return res, core.ErrNeedsAdmin
	}
	var todo []string
	for _, id := range ids {
		if updateIDRE.MatchString(id) || (s.p.caps().Source == "fwupd" && id != "") {
			todo = append(todo, id)
		}
	}
	if len(todo) == 0 {
		return res, nil
	}
	say(core.DriverStep{ID: "rp", Phase: "run", Text: "Creating a restore point"})
	res.RestorePoint = s.p.restorePoint(ctx, "ATLAS: before installing drivers")
	rp := res.RestorePoint
	phase := "done"
	if !rp.OK {
		phase = "skip"
	}
	say(core.DriverStep{ID: "rp", Phase: phase, RP: &rp})
	results := map[string]*core.DriverInstalled{}
	var order []string
	err := s.p.install(ctx, todo, func(m installMsg) {
		switch m.Step {
		case "search":
			say(core.DriverStep{ID: "search", Phase: "search", Text: "Asking Windows Update for the selected drivers"})
		case "download", "install":
			if results[m.ID] == nil {
				results[m.ID] = &core.DriverInstalled{ID: m.ID}
				order = append(order, m.ID)
			}
			say(core.DriverStep{ID: m.ID, Phase: m.Step})
		case "done", "error":
			r := results[m.ID]
			if r == nil {
				r = &core.DriverInstalled{ID: m.ID}
				results[m.ID] = r
				order = append(order, m.ID)
			}
			r.OK, r.Reboot, r.Msg, r.HResult = m.OK, m.Reboot, m.Msg, m.HResult
			if !r.OK && r.Msg == "" {
				if r.HResult != "" {
					r.Msg = "Code 0x" + r.HResult
				} else {
					r.Msg = "Windows Update could not install it."
				}
			}
			res.Reboot = res.Reboot || r.Reboot
			ph := "done"
			if !r.OK {
				ph = "error"
			}
			say(core.DriverStep{ID: m.ID, Phase: ph, OK: r.OK, Reboot: r.Reboot, Msg: r.Msg})
		case "none":
			say(core.DriverStep{ID: "search", Phase: "none", Text: "Those drivers are no longer available"})
		}
	})
	for _, id := range order {
		res.Results = append(res.Results, *results[id])
	}
	// What was installed is no longer pending, even after a cancel or a failure.
	last := s.LastSearch()
	var keep []core.DriverOffer
	for _, u := range last.Updates {
		if r := results[u.ID]; r == nil || !r.OK {
			keep = append(keep, u)
		}
	}
	last.Updates = keep
	if !last.At.IsZero() {
		s.saveSearch(last)
	}
	res.Pending = len(keep)
	s.dropCache()
	ok := 0
	for _, r := range res.Results {
		if r.OK {
			ok++
		}
	}
	title := fmt.Sprintf("%d drivers installed", ok)
	if ok == 1 {
		title = "1 driver installed"
	}
	summary := fmt.Sprintf("%d of %d installed.", ok, len(todo))
	if res.Reboot {
		summary += " Restart the PC to finish."
	}
	if !rp.OK {
		summary += " No restore point was created."
	}
	var rerr error
	switch {
	case err != nil:
		rerr = err
	case ok == 0:
		rerr = errors.New("no driver was installed")
	}
	var x core.Tally
	if ok > 0 {
		x = core.Tally{K: "drv", N: ok}
	}
	s.recordX(ctx, "drivers.install", title, summary, rerr, x)
	return res, err
}

// ---- problems ------------------------------------------------------------------

// Problems reads devices with errors, disabled devices and devices that are
// no longer connected.
func (s *Service) Problems(ctx context.Context) (core.DriverProblems, error) {
	r, err := s.p.problems(ctx)
	out := core.DriverProblems{At: s.now(), Unsupported: r.Unsupported}
	if err != nil {
		return out, err
	}
	for _, e := range r.Errors {
		if e.Code == 45 {
			continue
		}
		p := core.DeviceProblem{Device: e.Name, Class: e.Class, ID: e.ID, Code: e.Code, Maker: e.Maker, Problem: Explain(e.Code)}
		if p.Device == "" {
			p.Device = "Unknown device"
		}
		if e.Code == 22 {
			out.Disabled = append(out.Disabled, p)
		} else {
			out.Errors = append(out.Errors, p)
		}
	}
	for _, g := range r.Ghosts {
		d := core.GhostDevice{Name: g.Name, Class: g.Class, ID: g.ID}
		if t, err := time.Parse(time.RFC3339Nano, g.Last); err == nil {
			d.Last = t
		}
		out.Ghosts = append(out.Ghosts, d)
	}
	sort.SliceStable(out.Ghosts, func(i, j int) bool { return out.Ghosts[i].Last.After(out.Ghosts[j].Last) })
	return out, nil
}

// SetEnabled turns a device on or off.
func (s *Service) SetEnabled(ctx context.Context, instance, name string, enable bool) (core.DriverResult, error) {
	if !s.p.admin() {
		return core.DriverResult{}, core.ErrNeedsAdmin
	}
	err := s.p.setEnabled(ctx, instance, enable)
	s.dropCache()
	title := name + " disabled"
	if enable {
		title = name + " enabled"
	}
	s.record(ctx, "drivers.device", title, "Changed in Device Manager.", err)
	if err != nil {
		return core.DriverResult{Msg: err.Error()}, nil
	}
	return core.DriverResult{OK: true}, nil
}

// RemoveDevice makes Windows forget a device. Its driver stays.
func (s *Service) RemoveDevice(ctx context.Context, instance, name string) (core.DriverResult, error) {
	if !s.p.admin() {
		return core.DriverResult{}, core.ErrNeedsAdmin
	}
	err := s.p.removeDevice(ctx, instance)
	s.record(ctx, "drivers.device", name+" removed", "Windows will install it again if it is connected.", err)
	if err != nil {
		return core.DriverResult{Msg: err.Error()}, nil
	}
	return core.DriverResult{OK: true}, nil
}

// ---- history -------------------------------------------------------------------

// History is what Windows Update installed, newest first.
func (s *Service) History(ctx context.Context) ([]core.DriverHistoryEntry, error) {
	raw, err := s.p.history(ctx)
	if err != nil {
		return nil, err
	}
	out := []core.DriverHistoryEntry{}
	for _, e := range raw {
		h := core.DriverHistoryEntry{Title: e.Title, Name: e.Title, Ver: verFromTitle(e.Title), OK: e.Code == 2 || e.Code == 3}
		if parts := strings.Split(e.Title, " - "); len(parts) >= 3 {
			h.Name, h.Class = strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
		}
		if t, err := time.Parse(time.RFC3339Nano, e.Date); err == nil {
			h.Date = t
		}
		if !h.OK {
			h.Err = "Windows Update returned 0x" + e.HR
		}
		out = append(out, h)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Date.After(out[j].Date) })
	return out, nil
}

// ---- backups -------------------------------------------------------------------

const partial = ".partial" // inside a backup folder while it is still being written

// DefaultBackupDir is Documents\ATLAS\Driver backups.
func (s *Service) DefaultBackupDir() string {
	return filepath.Join(s.p.documents(), "ATLAS", "Driver backups")
}

func (s *Service) knownBackups() []string {
	var out []string
	if s.data == "" {
		return nil
	}
	raw, err := os.ReadFile(filepath.Join(s.data, "backups.json"))
	if err == nil {
		_ = json.Unmarshal(raw, &out)
	}
	return out
}

// dirStats counts the INF files and the bytes in a folder.
func dirStats(path string) (n int, size int64) {
	_ = filepath.WalkDir(path, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			size += info.Size()
		}
		if strings.HasSuffix(strings.ToLower(d.Name()), ".inf") {
			n++
		}
		return nil
	})
	return n, size
}

// Backups lists the saved backups, newest first.
func (s *Service) Backups() []core.DriverBackup {
	cands := map[string]bool{}
	for _, p := range s.knownBackups() {
		cands[p] = true
	}
	if entries, err := os.ReadDir(s.DefaultBackupDir()); err == nil {
		for _, e := range entries {
			cands[filepath.Join(s.DefaultBackupDir(), e.Name())] = true
		}
	}
	out := []core.DriverBackup{}
	for p := range cands {
		info, err := os.Stat(p)
		if err != nil || !info.IsDir() {
			continue
		}
		if _, err := os.Stat(filepath.Join(p, partial)); err == nil {
			continue // a backup that was cancelled or interrupted is never listed
		}
		n, size := dirStats(p)
		if n == 0 {
			continue
		}
		out = append(out, core.DriverBackup{Path: p, Count: n, Bytes: size, Date: info.ModTime()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Date.After(out[j].Date) })
	return out
}

var oemRE = regexp.MustCompile(`(?i)oem\d+\.inf`)

// Export copies every manufacturer driver into a new dated folder.
func (s *Service) Export(ctx context.Context, folder string, progress func(core.DriverProgress)) (core.DriverResult, error) {
	if !s.p.admin() {
		return core.DriverResult{}, core.ErrNeedsAdmin
	}
	base := strings.TrimSpace(folder)
	if base == "" {
		base = s.DefaultBackupDir()
	}
	// A folder of its own: a second backup in the same minute never writes
	// into (or, when cancelled, removes) the first one.
	stem := filepath.Join(base, s.now().Format("2006-01-02 1504"))
	dest := stem
	for k := 2; ; k++ {
		if _, err := os.Stat(dest); errors.Is(err, os.ErrNotExist) {
			break
		}
		dest = fmt.Sprintf("%s (%d)", stem, k)
	}
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return core.DriverResult{Msg: err.Error()}, nil
	}
	marker := filepath.Join(dest, partial)
	_ = os.WriteFile(marker, nil, 0o644)
	total := max(1, s.p.thirdPartyCount())
	seen := map[string]bool{}
	say := func(p core.DriverProgress) {
		if progress != nil {
			progress(p)
		}
	}
	say(core.DriverProgress{Total: total, Text: "Preparing the backup"})
	out, err := s.p.exportDrivers(ctx, dest, func(line string) {
		for _, inf := range oemRE.FindAllString(line, -1) {
			if k := strings.ToLower(inf); !seen[k] {
				seen[k] = true
				say(core.DriverProgress{N: len(seen), Total: total, Text: strings.TrimSpace(line)})
			}
		}
	})
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		_ = os.RemoveAll(dest) // cancelled or failed: no half backup left behind
		s.record(ctx, "drivers.backup", "Driver backup", "", err)
		return core.DriverResult{Msg: err.Error()}, nil
	}
	_ = os.Remove(marker)
	n, size := dirStats(dest)
	if filepath.Dir(dest) != s.DefaultBackupDir() {
		known := s.knownBackups()
		known = append(known, dest)
		sort.Strings(known)
		if s.data != "" {
			_ = writeJSON(filepath.Join(s.data, "backups.json"), known)
		}
	}
	if n == 0 {
		_ = os.Remove(dest)
		msg := lastLine(out)
		if msg == "" {
			msg = "pnputil did not export anything."
		}
		s.record(ctx, "drivers.backup", "Driver backup", "", errors.New(msg))
		return core.DriverResult{Msg: msg}, nil
	}
	s.record(ctx, "drivers.backup", "Driver backup", fmt.Sprintf("%d drivers saved.", n), nil)
	return core.DriverResult{OK: true, Path: dest, Count: n, Bytes: size}, nil
}

// RestoreBackup installs every driver in a backup.
func (s *Service) RestoreBackup(ctx context.Context, path string, progress func(core.DriverProgress)) (core.DriverResult, error) {
	if !s.p.admin() {
		return core.DriverResult{}, core.ErrNeedsAdmin
	}
	if info, err := os.Stat(path); err != nil || !info.IsDir() {
		return core.DriverResult{Msg: "The backup folder no longer exists."}, nil
	}
	total, _ := dirStats(path)
	total = max(1, total)
	done := 0
	code, out, err := s.p.addDrivers(ctx, path, func(line string) {
		if strings.Contains(strings.ToLower(line), ".inf") {
			done++
			if progress != nil {
				progress(core.DriverProgress{N: min(done, total), Total: total, Text: strings.TrimSpace(line)})
			}
		}
	})
	s.dropCache()
	r := core.DriverResult{OK: err == nil && (code == 0 || code == 3010), Reboot: code == 3010, Msg: lastLine(out)}
	if err != nil {
		r.Msg = err.Error()
	}
	var rerr error
	if !r.OK {
		rerr = errors.New(r.Msg)
	}
	s.record(ctx, "drivers.restore", "Drivers reinstalled from a backup", filepath.Base(path)+".", rerr)
	return r, nil
}

// DeleteBackup sends a backup to the Recycle Bin.
func (s *Service) DeleteBackup(ctx context.Context, path string) (core.DriverResult, error) {
	ok := false
	for _, b := range s.Backups() {
		if b.Path == path {
			ok = true
		}
	}
	if !ok {
		return core.DriverResult{Msg: "That folder is not an ATLAS backup."}, nil
	}
	err := s.p.recycle(path)
	s.record(ctx, "drivers.backup", "Driver backup sent to the "+core.RecycleBinName(), filepath.Base(path)+".", err)
	if err != nil {
		return core.DriverResult{Msg: err.Error()}, nil
	}
	return core.DriverResult{OK: true}, nil
}

// ---- stored versions and rollback ----------------------------------------------

var (
	pkgLineRE  = regexp.MustCompile(`(?i):\s*((?:oem\d+|[\w.-]+)\.inf)\s*$`)
	verDateRE  = regexp.MustCompile(`(\d{1,2})/(\d{1,2})/(\d{4})\s+(\d+(?:\.\d+)+)`)
	installRE  = regexp.MustCompile(`(?i)instalad|installed|installé|installato|installiert|已安装|已安裝|インストール済み`)
	statusRE   = regexp.MustCompile(`(?i)estado|status|état|stato|statut|状态|狀態|状態`)
	oemOnlyRE  = regexp.MustCompile(`(?i)^oem\d+\.inf$`)
	digitsRE   = regexp.MustCompile(`\d+`)
	pnpDriveRE = regexp.MustCompile(`^\s*(\d{1,2})/(\d{1,2})/(\d{4})\s+(\S+)`)
)

// Versions lists the driver store's packages that fit a device.
func (s *Service) Versions(ctx context.Context, instance string) ([]core.DriverVersion, error) {
	out, err := s.p.enumVersions(ctx, instance)
	if err != nil {
		return nil, err
	}
	return parseVersions(out), nil
}

// parseVersions reads pnputil /enum-devices /instanceid … /drivers.
func parseVersions(out string) []core.DriverVersion {
	var res []core.DriverVersion
	cur := -1
	for _, line := range strings.Split(strings.ReplaceAll(out, "\r", ""), "\n") {
		if m := pkgLineRE.FindStringSubmatch(line); m != nil && (strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t")) {
			if cur >= 0 && res[cur].Version == "" {
				res[cur].Original = m[1] // the same package's original name
			} else {
				res = append(res, core.DriverVersion{Inf: m[1]})
				cur = len(res) - 1
			}
			continue
		}
		if cur < 0 {
			continue
		}
		if v := verDateRE.FindStringSubmatch(line); v != nil {
			res[cur].Date = fmt.Sprintf("%s-%02d-%02d", v[3], atoi(v[1]), atoi(v[2]))
			res[cur].Version = v[4]
		}
		if installRE.MatchString(line) && statusRE.MatchString(line) {
			res[cur].Installed = true
		}
	}
	var inst *core.DriverVersion
	for i := range res {
		if res[i].Installed {
			inst = &res[i]
			break
		}
	}
	for i := range res {
		res[i].Older = inst != nil && !res[i].Installed && oemOnlyRE.MatchString(res[i].Inf) && cmpInts(verKey(res[i].Version), verKey(inst.Version)) < 0
	}
	return res
}

func verKey(s string) []int {
	var out []int
	for _, d := range digitsRE.FindAllString(s, -1) {
		out = append(out, atoi(d))
	}
	return out
}

func cmpInts(a, b []int) int {
	for i := 0; i < len(a) && i < len(b); i++ {
		if a[i] != b[i] {
			if a[i] < b[i] {
				return -1
			}
			return 1
		}
	}
	return len(a) - len(b)
}

func atoi(s string) int {
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			break
		}
		n = n*10 + int(c-'0')
	}
	return n
}

// Rollback goes back to an older version kept in the driver store.
func (s *Service) Rollback(ctx context.Context, d core.Driver, inf string, progress func(string)) (core.DriverResult, error) {
	if !s.p.admin() {
		return core.DriverResult{}, core.ErrNeedsAdmin
	}
	if !oemOnlyRE.MatchString(inf) {
		return core.DriverResult{Msg: "You can only go back to manufacturer drivers stored on this PC."}, nil
	}
	path := s.p.infPath(inf)
	if _, err := os.Stat(path); err != nil {
		return core.DriverResult{Msg: "That driver is no longer on this PC."}, nil
	}
	say := func(t string) {
		if progress != nil {
			progress(t)
		}
	}
	say("Creating a restore point")
	rp := s.p.restorePoint(ctx, "ATLAS: before rolling back a driver")
	say("Installing the previous version")
	reboot, err := s.p.rollback(ctx, d.HW, path)
	s.dropCache()
	r := core.DriverResult{OK: err == nil, Reboot: reboot, RP: &rp}
	if err != nil {
		r.Msg = err.Error()
	}
	s.record(ctx, "drivers.rollback", "Driver rolled back", d.Name+" → "+inf+".", err)
	return r, nil
}

// ---- driver store: old copies of the same driver -------------------------------

type storeDoc struct {
	Drivers []struct {
		DriverName string `xml:"DriverName,attr"`
		Original   string `xml:"OriginalName"`
		Provider   string `xml:"ProviderName"`
		Class      string `xml:"ClassName"`
		Version    string `xml:"DriverVersion"`
		Devices    []struct {
			Desc   string `xml:"DeviceDescription"`
			Status string `xml:"Status"`
		} `xml:"Devices>Device"`
	} `xml:"Driver"`
}

type storeItem struct {
	inf, name, provider, class, raw, version, date string
	devices                                        int
}

func drvVerKey(raw string) ([]int, [3]int) {
	m := pnpDriveRE.FindStringSubmatch(raw)
	if m == nil {
		return nil, [3]int{}
	}
	var ver []int
	for _, x := range strings.Split(m[4], ".") {
		ver = append(ver, atoi(x))
	}
	return ver, [3]int{atoi(m[3]), atoi(m[1]), atoi(m[2])}
}

func cmpDrv(a, b string) int {
	va, da := drvVerKey(a)
	vb, db := drvVerKey(b)
	if c := cmpInts(va, vb); c != 0 {
		return c
	}
	return cmpInts(da[:], db[:])
}

// Store lists old copies in the driver store: a package counts as old only
// when a newer version of the same INF from the same provider and class is
// there, and no device (connected or not) uses it.
func (s *Service) Store(ctx context.Context, fresh bool) core.DriverStore {
	s.mu.Lock()
	if !fresh && s.store != nil && s.now().Sub(s.storeAt) < time.Minute {
		st := *s.store
		s.mu.Unlock()
		return st
	}
	s.mu.Unlock()
	raw := s.p.storeXML(ctx)
	if raw == nil {
		return core.DriverStore{Supported: false}
	}
	var doc storeDoc
	if err := xmlUnmarshal(raw, &doc); err != nil {
		return core.DriverStore{Supported: false}
	}
	maxAge := 2 * time.Minute
	if fresh {
		maxAge = 0
	}
	current := map[string]bool{}
	for _, d := range s.list(ctx, maxAge) {
		current[strings.ToLower(d.Inf)] = true
	}
	if len(current) == 0 {
		return core.DriverStore{Supported: true, Packages: len(doc.Drivers), Msg: "The driver inventory could not be read."}
	}
	st := buildStore(doc, current, s.p.packageFolder)
	s.mu.Lock()
	s.store, s.storeAt = &st, s.now()
	s.mu.Unlock()
	return st
}

func buildStore(doc storeDoc, current map[string]bool, folderOf func(oem, original string) string) core.DriverStore {
	groups := map[string][]storeItem{}
	var keys []string
	total := 0
	for _, d := range doc.Drivers {
		inf := strings.ToLower(d.DriverName)
		if !oemOnlyRE.MatchString(inf) {
			continue
		}
		it := storeItem{inf: inf, name: d.Original, provider: d.Provider, class: d.Class, raw: d.Version, devices: len(d.Devices), version: d.Version}
		if m := pnpDriveRE.FindStringSubmatch(d.Version); m != nil {
			it.date = fmt.Sprintf("%s-%02d-%02d", m[3], atoi(m[1]), atoi(m[2]))
			it.version = m[4]
		}
		k := strings.ToLower(it.name) + "|" + strings.ToLower(it.provider) + "|" + strings.ToLower(it.class)
		if _, ok := groups[k]; !ok {
			keys = append(keys, k)
		}
		groups[k] = append(groups[k], it)
		total++
	}
	st := core.DriverStore{Supported: true, Packages: total, Old: []core.OldDriverPackage{}}
	for _, k := range keys {
		items := groups[k]
		if len(items) < 2 {
			continue
		}
		sort.SliceStable(items, func(i, j int) bool { return cmpDrv(items[i].raw, items[j].raw) > 0 })
		newest := items[0]
		for _, it := range items[1:] {
			if it.devices > 0 || current[it.inf] || cmpDrv(it.raw, newest.raw) == 0 {
				continue // in use, or not actually older
			}
			folder := ""
			if folderOf != nil {
				folder = folderOf(it.inf, it.name)
			}
			var size int64
			if folder != "" {
				_, size = dirStats(folder)
			}
			st.Old = append(st.Old, core.OldDriverPackage{Inf: it.inf, Name: it.name, Provider: it.provider, Class: strings.ToUpper(it.class),
				Version: it.version, Date: it.date, Newer: newest.version, NewerDate: newest.date, MB: round1(float64(size) / (1 << 20)), Folder: folder})
		}
	}
	sort.SliceStable(st.Old, func(i, j int) bool { return st.Old[i].MB > st.Old[j].MB })
	for _, o := range st.Old {
		st.MB += o.MB
	}
	st.MB = round1(st.MB)
	return st
}

func round1(f float64) float64 { return float64(int64(f*10+.5)) / 10 }

// DeletePackages removes old packages. The list is checked again: only
// packages that are old and unused right now are removed, and pnputil
// runs without /force, so Windows refuses anything in use.
func (s *Service) DeletePackages(ctx context.Context, infs []string, progress func(core.DriverProgress)) (core.DriverResult, error) {
	if !s.p.admin() {
		return core.DriverResult{}, core.ErrNeedsAdmin
	}
	say := func(p core.DriverProgress) {
		if progress != nil {
			progress(p)
		}
	}
	say(core.DriverProgress{Text: "Checking which packages are still unused"})
	st := s.Store(ctx, true)
	allowed := map[string]core.OldDriverPackage{}
	for _, o := range st.Old {
		allowed[o.Inf] = o
	}
	var todo []string
	for _, i := range infs {
		i = strings.ToLower(i)
		if _, ok := allowed[i]; ok && oemOnlyRE.MatchString(i) {
			todo = append(todo, i)
		}
	}
	r := core.DriverResult{}
	okN := 0
	for k, inf := range todo {
		if ctx.Err() != nil {
			break
		}
		o := allowed[inf]
		say(core.DriverProgress{N: k, Total: len(todo), Text: "Removing " + o.Name + " " + o.Version})
		code, out, err := s.p.deletePackage(ctx, inf)
		if err == nil && code == 0 {
			okN++
			r.FreedMB += o.MB
			continue
		}
		msg := lastLine(out)
		if err != nil {
			msg = err.Error()
		} else if msg == "" {
			msg = fmt.Sprintf("pnputil exit code %d", code)
		}
		r.Failed = append(r.Failed, inf+": "+msg)
	}
	say(core.DriverProgress{N: len(todo), Total: len(todo), Text: "Done"})
	s.mu.Lock()
	s.store = nil
	s.mu.Unlock()
	r.OK, r.Count, r.FreedMB = okN > 0 || len(todo) == 0, okN, round1(r.FreedMB)
	if okN > 0 {
		title := fmt.Sprintf("%d old driver copies removed", okN)
		if okN == 1 {
			title = "1 old driver copy removed"
		}
		s.record(ctx, "drivers.store", title, fmt.Sprintf("%.1f MB freed.", r.FreedMB), nil)
	} else if len(r.Failed) > 0 {
		s.record(ctx, "drivers.store", "Old driver copies", "", errors.New(r.Failed[0]))
	}
	return r, nil
}

// ---- the rest -------------------------------------------------------------------

// Restart restarts the computer after seconds.
func (s *Service) Restart(seconds int) error {
	err := s.p.restart(seconds)
	s.record(context.Background(), "drivers.restart", "Restart to finish installing drivers", fmt.Sprintf("In %d seconds.", seconds), err)
	return err
}

// CancelRestart stops a restart that is counting down.
func (s *Service) CancelRestart() error {
	err := s.p.cancelRestart()
	s.record(context.Background(), "drivers.restart", "Restart cancelled", "", err)
	return err
}

// OpenDeviceManager opens Device Manager.
func (s *Service) OpenDeviceManager() error { return s.p.openDeviceManager() }

// OpenRestorePoints opens System Restore.
func (s *Service) OpenRestorePoints() error { return s.p.openRestorePoints() }

// OpenFolder opens a folder in the file manager.
func (s *Service) OpenFolder(path string) error {
	if info, err := os.Stat(path); err != nil || !info.IsDir() {
		return errors.New("that folder no longer exists")
	}
	return s.p.openFolder(path)
}

func (s *Service) record(ctx context.Context, kind, title, summary string, err error) {
	s.recordX(ctx, kind, title, summary, err, core.Tally{})
}

// recordX records an activity with what it counts for the weekly report.
func (s *Service) recordX(ctx context.Context, kind, title, summary string, err error, x core.Tally) {
	a := core.Activity{At: s.now(), Kind: kind, Title: title, Outcome: core.OutcomeSuccess, Summary: summary, X: x}
	if err != nil {
		a.Outcome = core.OutcomeFailed
		a.Summary = strings.TrimSpace(summary + " " + err.Error())
		s.log.Error(kind, "title", title, "error", err)
	} else {
		s.log.Info(kind, "title", title)
	}
	if s.rec != nil {
		if _, err := s.rec.AddActivity(context.WithoutCancel(ctx), a); err != nil {
			s.log.Error("record activity", "error", err)
		}
	}
}

func writeJSON(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(strings.ReplaceAll(s, "\r", "")), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}
