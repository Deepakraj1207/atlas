package screens

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/routines"
	"github.com/deepakraj1207/atlas/internal/tui/components"
	"github.com/deepakraj1207/atlas/internal/tui/nav"
	"github.com/deepakraj1207/atlas/internal/tui/theme"
)

// HomeView is what Home shows besides the live readings: StellarHub's
// SH.PC, the health card and the "To review" figures.
type HomeView struct {
	PC      *core.PCInfo
	PCErr   string
	Reading bool
	Health  *core.PCHealth
	// HealthErr is set when the health couldn't be read.
	HealthErr string
	Pending   map[string]core.PendingEntry
	// Done are activities that finished while you were elsewhere, newest
	// first, until you open their module.
	Done []HomeDone
}

// HomeDone is one finished activity, StellarHub's activity.doneAll.
type HomeDone struct {
	Section nav.Section
	Tab     string
	Key     string
	OK      bool
	Summary string
	At      time.Time
}

// HomeActivity is one thing a module is doing for you right now.
type HomeActivity struct {
	Section nav.Section
	Tab     string
	Key     string
	Text    string
	// Pct is 0-1, or -1 when it isn't known.
	Pct float64
}

// HomeReadMsg asks the root to measure the PC again (the facts are older
// than 30 minutes, or a component changed).
type HomeReadMsg struct{}

// HomeRunning lists what the modules are doing for you, StellarHub's
// activity.list() of user activities.
func HomeRunning(d DataView) []HomeActivity {
	var out []HomeActivity
	add := func(s nav.Section, tab, key, text string, pct float64) {
		out = append(out, HomeActivity{Section: s, Tab: tab, Key: key, Text: text, Pct: pct})
	}
	if u := d.Updater; u.QRunning {
		n, done := 0, 0
		for _, q := range u.Queue {
			n++
			if q.St == "done" || q.St == "fail" || q.St == "skip" || q.St == "cancel" {
				done++
			}
		}
		add(nav.ProgramUpdater, "Overview", "upd.queue", fmt.Sprintf("Updating, %d of %d finished", done, n), hfrac(done, n))
	} else if u.Checking {
		add(nav.ProgramUpdater, "Overview", "upd.check", "Checking for updates", -1)
	}
	if h := d.Hangar; h.QRunning {
		c := HgCounts(h.Queue)
		n := len(h.Queue)
		done := n - c["queued"] - c["run"]
		text := fmt.Sprintf("Installing, %d of %d finished", done, n)
		for _, q := range h.Queue {
			if q.St == "run" {
				text = "Installing " + q.A.Name
			}
		}
		add(nav.AppHangar, "Queue", "hg.queue", text, hfrac(done, n))
	}
	if r := d.DriverSearchRun; r != nil {
		add(nav.DriverUpdater, "Updates", "drv.search", firstText(r.Progress.Text, "Searching for new drivers"), r.Progress.Frac)
	}
	if r := d.DriverInstall; r != nil && !r.Done {
		add(nav.DriverUpdater, "Updates", "drv.install", "Installing drivers", -1)
	}
	if j := d.DriverJob; j != nil {
		p := -1.0
		if j.Progress.Total > 0 {
			p = hfrac(j.Progress.N, j.Progress.Total)
		}
		add(nav.DriverUpdater, "Backup", "drv.job", firstText(j.Progress.Text, j.Label), p)
	}
	if c := d.Cleaning; c != nil {
		p := -1.0
		if c.TotalBytes > 0 {
			p = float64(c.Freed) / float64(c.TotalBytes)
		}
		add(nav.SuperOptimizer, "Cleanup", "opt.clean", "Cleaning "+sizeText(uint64(max(c.Freed, 0)))+" so far", p)
	} else if d.JunkScanning != "" {
		add(nav.SuperOptimizer, "Cleanup", "opt.scan", "Looking for what can be cleaned", -1)
	}
	if o := d.OptRun; o != nil && !o.Done {
		n, done := len(o.Steps), 0
		for _, s := range o.Steps {
			if s.State == "done" || s.State == "skip" {
				done++
			}
		}
		add(nav.SuperOptimizer, "Overview", "opt.run", "Optimizing", hfrac(done, n))
	}
	if r := d.StorageRun; r != nil {
		p := r.Progress.Frac
		if p <= 0 {
			p = -1
		}
		add(nav.StorageChecker, "Map", "sto.scan", "Scanning "+r.Root, p)
	}
	if r := d.BenchRun; r != nil {
		add(nav.BenchmarkTesting, "Overview", "bench.run", firstText(r.Progress.Title, "Measuring"), r.Progress.Frac)
	}
	if f := d.Remover.Flow; f != nil && f.Running {
		text := f.Title
		if text == "" && f.One() != nil {
			text = "Uninstalling " + f.One().Name
		}
		add(nav.ProgramRemover, "Programs", "rem.flow", firstText(text, "Uninstalling"), -1)
	}
	ids := make([]string, 0, len(d.Autopilot.Running))
	for id := range d.Autopilot.Running {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		p := d.Autopilot.Running[id]
		pct := -1.0
		if p.Total > 0 {
			pct = hfrac(p.Step, p.Total)
		}
		add(nav.ScheduledTasks, "Log", "ap."+id, firstText(p.Text, "Running a routine"), pct)
	}
	return out
}

func hfrac(a, b int) float64 {
	if b <= 0 {
		return -1
	}
	return float64(a) / float64(b)
}

func firstText(ss ...string) string {
	for _, s := range ss {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

// homeAgo is Home's ago(): "just now", "5 min ago", "yesterday".
func homeAgo(at, now time.Time) string {
	s := now.Sub(at).Seconds()
	switch {
	case s < 90:
		return "just now"
	case s < 3600:
		return fmt.Sprintf("%.0f min ago", s/60)
	case s < 86400:
		return fmt.Sprintf("%.0f h ago", s/3600)
	}
	d := int(math.Round(s / 86400))
	if d == 1 {
		return "yesterday"
	}
	return fmt.Sprintf("%d days ago", d)
}

// Home is StellarHub's Home: a header with the PC and three figures, then
// three columns: live status ("Right now"), the components, and what to
// review with the health card and what's coming up.
type Home struct {
	col    int    // 0 Right now, 1 Components, 2 the right column
	idx    [3]int // focus in each column
	recent bool   // "Recently" instead of "Coming up"
	sheet  string // the component whose card is open
	act    int    // the card's highlighted action
	off    int
}

// NewHome creates Home.
func NewHome() *Home { return &Home{} }

// SelfScrolling: Home keeps the focused item in view itself.
func (h *Home) SelfScrolling() bool { return true }

// HandlesBack closes a component's card.
func (h *Home) HandlesBack(ctx Context) bool { return h.sheet != "" }

// Focus is the highlighted item's place in its column, for tests.
func (h *Home) Focus() int { return h.idx[h.col] }

// Sheet is the open component card ("" when none), for tests.
func (h *Home) Sheet() string { return h.sheet }

// homeItem is one thing Enter can open.
type homeItem struct {
	key     string
	section nav.Section
	tab     string
	comp    string // opens a component's card
	weekly  bool   // "Weekly report ready": opens the report
}

// vital is one "Right now" row: StellarHub's VITALS.
type vital struct {
	id, name, comp string
	val, unit      string
	frac           float64
	hot, known     bool
}

func vitals(ctx Context) []vital {
	d := ctx.Data
	l := d.Live
	var pc core.PCInfo
	if d.Home.PC != nil {
		pc = *d.Home.PC
	}
	_, hasGPU := pc.Component("gpu")
	_, hasBat := pc.Component("battery")
	if l != nil {
		hasGPU = hasGPU || len(l.GPUs) > 0
		hasBat = hasBat || l.Battery != nil
	}
	warm := l != nil && l.Warm
	pct := func(v float64) string { return fmt.Sprintf("%.0f", v) }
	out := []vital{{id: "cpu", name: "Processor", comp: "cpu", unit: "%"}}
	if warm {
		out[0].val, out[0].frac, out[0].known = pct(l.CPU.Percent), l.CPU.Percent/100, true
		if c, ok := CPUTemp(l.Temps); ok && c > 90 {
			out[0].hot = true
		}
	}
	if hasGPU {
		g := vital{id: "gpu", name: "Graphics", comp: "gpu", unit: "%"}
		gt := vital{id: "gtemp", name: "GPU temperature", comp: "gpu", unit: "°C"}
		vr := vital{id: "vram", name: "Video memory", comp: "gpu"}
		if l != nil && len(l.GPUs) > 0 {
			x := l.GPUs[0]
			if warm && x.BusyKnown {
				g.val, g.frac, g.known = pct(x.Busy), x.Busy/100, true
			}
			if x.Celsius > 0 {
				gt.val, gt.frac, gt.known = pct(x.Celsius), (x.Celsius-25)/75, true
				g.hot, gt.hot = x.Celsius > 85, x.Celsius > 85
			}
			if x.VRAMTotal > 0 {
				vr.val = fmt.Sprintf("%.1f", float64(x.VRAMUsed)/(1<<30))
				vr.unit = fmt.Sprintf("of %.0f GB", float64(x.VRAMTotal)/(1<<30))
				vr.frac, vr.known = float64(x.VRAMUsed)/float64(x.VRAMTotal), true
			}
		}
		out = append(out, g, gt, vr)
	}
	m := vital{id: "ram", name: "Memory", comp: "ram"}
	if l != nil && l.Mem.Total > 0 {
		m.val = fmt.Sprintf("%.1f", float64(l.Mem.Used)/(1<<30))
		m.unit = fmt.Sprintf("of %.0f GB", float64(l.Mem.Total)/(1<<30))
		m.frac, m.known = float64(l.Mem.Used)/float64(l.Mem.Total), true
		m.hot = m.frac > .92
	}
	out = append(out, m)
	drive := "C:"
	if ctx.System != nil && ctx.System.DiskPath != "" {
		drive = ctx.System.DiskPath
	}
	dk := vital{id: "disk", name: "Drive " + drive, comp: "ssd"}
	if ds, ok := sysDisk(ctx); ok && ds.Total > 0 {
		dk.val = fmt.Sprintf("%.0f", float64(ds.Used())/(1<<30))
		dk.unit = fmt.Sprintf("of %.0f GB", float64(ds.Total)/(1<<30))
		dk.frac, dk.known = float64(ds.Used())/float64(ds.Total), true
		dk.hot = dk.frac > .92
	}
	out = append(out, dk)
	n := vital{id: "net", name: "Network", comp: "wifi", unit: "Mb/s down"}
	if warm {
		mb := l.Net.RxRate * 8 / 1e6
		n.val, n.frac, n.known = fmt.Sprintf("%.1f", mb), math.Min(1, mb/200), true
	}
	out = append(out, n)
	if hasBat {
		b := vital{id: "bat", name: "Battery", comp: "battery", unit: "%"}
		if l != nil && l.Battery != nil {
			b.val, b.frac, b.known = fmt.Sprint(l.Battery.Percent), float64(l.Battery.Percent)/100, true
			if l.Battery.Charging {
				b.unit = "% charging"
			}
			b.hot = l.Battery.Percent < 15 && !l.Battery.Charging
		}
		out = append(out, b)
	}
	return out
}

// sysDisk is the live reading of the system drive.
func sysDisk(ctx Context) (core.DiskStats, bool) {
	l := ctx.Data.Live
	if l == nil {
		return core.DiskStats{}, false
	}
	want := "/"
	if ctx.System != nil && ctx.System.DiskPath != "" {
		want = ctx.System.DiskPath
	}
	for _, d := range l.Disks {
		m := strings.TrimRight(d.Mount, `\`)
		if strings.EqualFold(m, strings.TrimRight(want, `\`)) || (want == "/" && d.Mount == "/") {
			return d, true
		}
	}
	if len(l.Disks) > 0 {
		return l.Disks[0], true
	}
	return core.DiskStats{}, false
}

// pend is one "To review" row: StellarHub's PEND.
type pend struct {
	key, one, many, none, unk, unit string
	section                         nav.Section
	tab                             string
}

var pends = []pend{
	{key: "drivers", section: nav.DriverUpdater, tab: "Updates", one: "driver update available", many: "driver updates available", none: "Drivers up to date", unk: "Check for new drivers"},
	{key: "apps", section: nav.ProgramUpdater, tab: "Overview", one: "program to update", many: "programs to update", none: "Programs up to date", unk: "Check for updates"},
	{key: "junk", section: nav.SuperOptimizer, tab: "Cleanup", unit: "GB", one: "that can be freed", many: "that can be freed", none: "Nothing important to clean", unk: "Scan what can be cleaned"},
}

// actMax is how many running or finished activities Home lists.
const actMax = 3

type actRow struct {
	run  *HomeActivity
	done *HomeDone
}

func actRows(d DataView) []actRow {
	var out []actRow
	running := map[nav.Section]bool{}
	for _, a := range HomeRunning(d) {
		a := a
		out = append(out, actRow{run: &a})
		running[a.Section] = true
	}
	for i := range d.Home.Done {
		if !running[d.Home.Done[i].Section] {
			out = append(out, actRow{done: &d.Home.Done[i]})
		}
	}
	if len(out) > actMax {
		out = out[:actMax]
	}
	return out
}

// upcoming are the routines that are on, the next run first: StellarHub's
// autopilotUpcoming.
func upcoming(rs []core.Routine, now time.Time, n int) []core.Routine {
	type r struct {
		c  core.Routine
		at time.Time
		ok bool
	}
	var on []r
	for _, x := range rs {
		if x.On {
			at, ok := routines.Next(x, now)
			on = append(on, r{x, at, ok})
		}
	}
	sort.SliceStable(on, func(i, j int) bool {
		if on[i].ok != on[j].ok {
			return on[i].ok
		}
		return on[i].at.Before(on[j].at)
	})
	var out []core.Routine
	for i := 0; i < len(on) && i < n; i++ {
		out = append(out, on[i].c)
	}
	return out
}

// columns are the items Enter can open, per column.
func (h *Home) columns(ctx Context) [3][]homeItem {
	d := ctx.Data
	var cols [3][]homeItem
	for _, v := range vitals(ctx) {
		cols[0] = append(cols[0], homeItem{key: "vit." + v.id, comp: v.comp})
	}
	if d.Home.PC != nil {
		for _, c := range tiles(*d.Home.PC) {
			cols[1] = append(cols[1], homeItem{key: "comp." + c.ID, comp: c.ID})
		}
	}
	for _, a := range actRows(d) {
		if a.run != nil {
			cols[2] = append(cols[2], homeItem{key: "act." + a.run.Key, section: a.run.Section, tab: a.run.Tab})
		} else {
			cols[2] = append(cols[2], homeItem{key: "done." + a.done.Key, section: a.done.Section, tab: a.done.Tab})
		}
	}
	for _, p := range pends {
		cols[2] = append(cols[2], homeItem{key: "pend." + p.key, section: p.section, tab: p.tab})
	}
	cols[2] = append(cols[2], homeItem{key: "health", section: nav.LiveMonitor, tab: "Health"})
	if h.recent {
		for i, a := range recentActs(d) {
			cols[2] = append(cols[2], homeItem{key: fmt.Sprintf("recent.%d", i), section: nav.Home, weekly: a.Kind == "weekly.report"})
		}
	} else {
		next := upcoming(d.Autopilot.Routines, ctx.Now, 3)
		for _, r := range next {
			cols[2] = append(cols[2], homeItem{key: "next." + r.ID, section: nav.ScheduledTasks, tab: "Calendar"})
		}
		if len(next) == 0 {
			cols[2] = append(cols[2], homeItem{key: "next.none", section: nav.ScheduledTasks, tab: "Routines"})
		}
	}
	return cols
}

func recentActs(d DataView) []core.Activity {
	if len(d.Activity) > 3 {
		return d.Activity[:3]
	}
	return d.Activity
}

// tiles are the Mosaic's tiles in StellarHub's order: only what the PC has.
func tiles(p core.PCInfo) []core.PCComponent {
	var out []core.PCComponent
	for _, id := range []string{"gpu", "cpu", "ram", "ssd", "display", "battery", "wifi", "audio", "sys"} {
		if c, ok := p.Component(id); ok {
			out = append(out, c)
		}
	}
	return out
}

// Update moves the focus, opens what it is on, and runs a component card.
func (h *Home) Update(msg tea.Msg, ctx Context) (Screen, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return h, nil
	}
	if h.sheet != "" {
		return h, h.sheetKey(key.String(), ctx)
	}
	cols := h.columns(ctx)
	h.clamp(cols)
	cur := cols[h.col]
	switch key.String() {
	case "up", "k":
		if h.idx[h.col] > 0 {
			h.idx[h.col]--
		}
	case "down", "j":
		if h.idx[h.col] < len(cur)-1 {
			h.idx[h.col]++
		}
	case "left", "h":
		for c := h.col - 1; c >= 0; c-- {
			if len(cols[c]) > 0 {
				h.col = c
				break
			}
		}
	case "right", "l":
		for c := h.col + 1; c < 3; c++ {
			if len(cols[c]) > 0 {
				h.col = c
				break
			}
		}
	case "home", "g":
		h.idx[h.col] = 0
	case "end", "G":
		h.idx[h.col] = max(len(cur)-1, 0)
	case "v":
		h.recent = !h.recent
		cols = h.columns(ctx)
		h.col = 2
		h.idx[2] = len(cols[2]) - 1
		for i, it := range cols[2] {
			if strings.HasPrefix(it.key, "next.") || strings.HasPrefix(it.key, "recent.") {
				h.idx[2] = i
				break
			}
		}
	case "enter", " ":
		if len(cur) == 0 {
			return h, nil
		}
		it := cur[h.idx[h.col]]
		switch {
		case it.weekly:
			return h, send(OpenWeeklyMsg{}) // the report's sheet, not a module
		case it.comp != "":
			h.sheet, h.act = it.comp, 0
		case it.section != nav.Home:
			return h, send(NavigateMsg{Section: it.section, Tab: it.tab})
		}
	case "esc":
		h.sheet = ""
	}
	return h, nil
}

func (h *Home) clamp(cols [3][]homeItem) {
	if len(cols[h.col]) == 0 {
		for c := range cols {
			if len(cols[c]) > 0 {
				h.col = c
				break
			}
		}
	}
	for c := range cols {
		h.idx[c] = min(max(h.idx[c], 0), max(len(cols[c])-1, 0))
	}
}

func (h *Home) focusKey(ctx Context) string {
	cols := h.columns(ctx)
	h.clamp(cols)
	if len(cols[h.col]) == 0 {
		return ""
	}
	return cols[h.col][h.idx[h.col]].key
}

// Hints lists Home's keys.
func (h *Home) Hints(ctx Context) []components.KeyHint {
	if h.sheet != "" {
		return updHint("↑↓", "choose", "enter", "open", "esc", "close")
	}
	other := "recently"
	if h.recent {
		other = "coming up"
	}
	return updHint("↑↓←→", "move", "enter", "open", "v", other)
}

// --- the component card (component-sheet.js) ----------------------------------

type sheetAction struct {
	label   string
	section nav.Section
	tab     string
}

var sheetActions = map[string][]sheetAction{
	"cpu":     {{"View in Live Monitor", nav.LiveMonitor, "Processor"}, {"What is using it", nav.LiveMonitor, "Processes"}},
	"gpu":     {{"Check for a new driver", nav.DriverUpdater, "Updates"}, {"View in Live Monitor", nav.LiveMonitor, "Graphics"}},
	"ram":     {{"What is using the memory", nav.LiveMonitor, "Processes"}, {"View in Live Monitor", nav.LiveMonitor, "Memory"}},
	"ssd":     {{"See what takes up space", nav.StorageChecker, "Map"}, {"Free up space", nav.SuperOptimizer, "Cleanup"}},
	"display": {{"Test the screen", nav.DeviceTester, "Screen"}, {"View graphics", nav.LiveMonitor, "Graphics"}},
	"battery": {{"View the battery", nav.LiveMonitor, "Battery"}},
	"wifi":    {{"View the network", nav.LiveMonitor, "Network"}},
	"audio":   {{"Test the speakers", nav.DeviceTester, "Speakers"}, {"Test the microphone", nav.DeviceTester, "Microphone"}},
	"sys":     {{"Check for updates", nav.ProgramUpdater, "Windows"}, {"Repair Windows", nav.SuperOptimizer, "Repair"}},
}

func (h *Home) sheetKey(k string, ctx Context) tea.Cmd {
	acts := sheetActions[h.sheet]
	switch k {
	case "esc", "backspace":
		h.sheet = ""
	case "up", "k":
		h.act = max(h.act-1, 0)
	case "down", "j":
		h.act = min(h.act+1, len(acts)-1)
	case "enter", " ":
		if len(acts) > 0 {
			a := acts[min(h.act, len(acts)-1)]
			h.sheet = ""
			tab := a.tab
			if a.tab == "Windows" && !ctx.Data.Updater.Available {
				tab = ""
			}
			return send(NavigateMsg{Section: a.section, Tab: tab})
		}
	}
	return nil
}

func (h *Home) sheetView(ctx Context, w, avail int) string {
	t := ctx.Theme
	d := ctx.Data
	var c core.PCComponent
	if d.Home.PC != nil {
		c, _ = d.Home.PC.Component(h.sheet)
	}
	l := d.Live
	warm := l != nil && l.Warm
	dash := "—"
	var big, bigUnit string
	var stats [][2]string
	switch h.sheet {
	case "cpu":
		big, bigUnit = dash, "% usage"
		if warm {
			big = fmt.Sprintf("%.0f", l.CPU.Percent)
		}
		freq, temp, busy := dash, "not reported", dash
		if l != nil {
			if l.CPU.MHz > 0 {
				freq = fmt.Sprintf("%.1f GHz", float64(l.CPU.MHz)/1000)
			}
			if x, ok := CPUTemp(l.Temps); ok {
				temp = fmt.Sprintf("%.0f °C", x)
			}
			n := 0
			for _, p := range l.CPU.PerCore {
				if p > 50 {
					n++
				}
			}
			if len(l.CPU.PerCore) > 0 {
				busy = fmt.Sprintf("%d of %d", n, len(l.CPU.PerCore))
			}
		}
		stats = [][2]string{{"Frequency", freq}, {"Temperature", temp}, {"Busy threads", busy}}
	case "gpu":
		big, bigUnit = dash, "% usage"
		temp, vram := dash, dash
		if l != nil && len(l.GPUs) > 0 {
			g := l.GPUs[0]
			if warm && g.BusyKnown {
				big = fmt.Sprintf("%.0f", g.Busy)
			}
			if g.Celsius > 0 {
				temp = fmt.Sprintf("%.0f °C", g.Celsius)
			}
			if g.VRAMTotal > 0 {
				vram = fmt.Sprintf("%.1f of %.0f GB", float64(g.VRAMUsed)/(1<<30), float64(g.VRAMTotal)/(1<<30))
			}
		}
		stats = [][2]string{{"Temperature", temp}, {"Video memory", vram}}
	case "ram":
		big, bigUnit = dash, "in use"
		inUse, commit, cache := dash, dash, dash
		if l != nil && l.Mem.Total > 0 {
			big = fmt.Sprintf("%.1f", float64(l.Mem.Used)/(1<<30))
			bigUnit = fmt.Sprintf("of %.0f GB in use", float64(l.Mem.Total)/(1<<30))
			inUse = fmt.Sprintf("%.0f%%", float64(l.Mem.Used)/float64(l.Mem.Total)*100)
			if l.Mem.Committed > 0 {
				commit = gbText(l.Mem.Committed)
			}
			if l.Mem.Cached > 0 {
				cache = gbText(l.Mem.Cached)
			}
		}
		slots := dash
		if c.Slots > 0 && c.Modules > 0 {
			slots = fmt.Sprintf("%d of %d used", c.Modules, c.Slots)
		}
		stats = [][2]string{{"In use", inUse}, {"Committed", commit}, {"Cached", cache}, {"Slots", slots}}
	case "ssd":
		big, bigUnit = dash, "GB free"
		used, rd, wr := dash, dash, dash
		if ds, ok := sysDisk(ctx); ok && ds.Total > 0 {
			big = fmt.Sprintf("%.0f", float64(ds.Free)/(1<<30))
			bigUnit = fmt.Sprintf("GB free of %.0f on %s", float64(ds.Total)/(1<<30), firstText(ds.Mount, "C:"))
			used = fmt.Sprintf("%.0f%%", float64(ds.Used())/float64(ds.Total)*100)
		}
		if l != nil && l.DiskIO.Known {
			rd, wr = mbytes(l.DiskIO.ReadRate), mbytes(l.DiskIO.WriteRate)
		}
		stats = [][2]string{{"Used", used}, {"Read", rd}, {"Write", wr}}
	case "battery":
		big, bigUnit = dash, "% charge"
		status := dash
		if l != nil && l.Battery != nil {
			big = fmt.Sprint(l.Battery.Percent)
			status = "On battery"
			if l.Battery.Charging || l.Battery.Plugged {
				bigUnit, status = "% and charging", "Plugged in"
			}
		}
		left := dash
		if l != nil && l.Battery != nil && l.Battery.Remaining > 0 {
			left = spanText(l.Battery.Remaining)
		}
		stats = [][2]string{{"Time left", left}, {"Status", status}}
	case "wifi":
		big, bigUnit = dash, "Mb/s down"
		up := dash
		if warm {
			big = fmt.Sprintf("%.1f", l.Net.RxRate*8/1e6)
			up = mbits(l.Net.TxRate)
		}
		stats = [][2]string{{"Upload", up}, {"Link", firstText(c.Row("Link"), dash)}}
	case "audio":
		n := 1
		for _, x := range strings.Split(c.Row("Others"), ",") {
			if s := strings.TrimSpace(x); s != "" && s != "–" {
				n++
			}
		}
		big, bigUnit = fmt.Sprint(n), "audio devices"
	case "sys":
		pc := core.PCInfo{}
		if d.Home.PC != nil {
			pc = *d.Home.PC
		}
		big, bigUnit = pc.OS, ""
		up := dash
		if l != nil && l.Uptime > 0 {
			up = spanText(l.Uptime)
		}
		stats = [][2]string{{"Build", firstText(c.Row("Build"), dash)}, {"BIOS", firstText(pc.BIOS, dash)}, {"Uptime", up}, {"Type", firstText(pc.TypeName, dash)}}
	}
	title := c.Title
	if h.sheet == "battery" && l != nil && l.Battery != nil {
		title = fmt.Sprintf("%d%%", l.Battery.Percent)
		if l.Battery.Charging {
			title += ", charging"
		}
	}
	var lines []string
	lines = append(lines, t.Muted.Render(c.Name), t.Title.Render(components.Truncate(title, w)), "")
	if big != "" {
		lines = append(lines, t.Accent.Bold(true).Render(big)+" "+t.Muted.Render(bigUnit), "")
	}
	for _, s := range stats {
		lines = append(lines, statRow(t, w, s[0], s[1], ""))
	}
	if len(c.Rows) > 0 {
		lines = append(lines, "")
		for _, r := range c.Rows {
			if h.sheet == "battery" {
				continue
			}
			lines = append(lines, statRow(t, w, r[0], r[1], ""))
		}
	}
	if acts := sheetActions[h.sheet]; len(acts) > 0 {
		lines = append(lines, "")
		for i, a := range acts {
			mark := "  "
			st := t.Body
			if i == h.act {
				mark, st = t.Accent.Render("› "), t.Accent.Bold(true)
			}
			lines = append(lines, mark+st.Render(a.label))
		}
	}
	return strings.Join(windowLines(lines, 0, 1, avail), "\n")
}

// --- the page ---------------------------------------------------------------

// View renders Home.
func (h *Home) View(ctx Context) string {
	w := ctx.Width()
	avail := max(ctx.Layout.ContentHeight, 8)
	if h.sheet != "" {
		return h.sheetView(ctx, w, avail)
	}
	focus := h.focusKey(ctx)
	head := h.header(ctx, w)
	var body []string
	sel := [2]int{0, 1}
	mark := func(lines []string, start int) {
		for i, l := range lines {
			if strings.Contains(l, "\x00") {
				sel = [2]int{start + i, start + i + 1}
			}
		}
	}
	strip := func(lines []string) []string {
		for i := range lines {
			lines[i] = strings.ReplaceAll(lines[i], "\x00", "")
		}
		return lines
	}
	left := h.vitalsPanel(ctx, focus, 0)
	if w < 110 {
		left = h.vitalsPanel(ctx, focus, w)
	}
	rwide := 36
	switch {
	case w < 110:
		rwide = w
	case w >= 130:
		rwide = 42
	}
	right := h.rightPanel(ctx, focus, rwide)
	if w >= 110 {
		lw, rw := 30, rwide
		cw := w - lw - rw - 4
		center := h.componentsPanel(ctx, focus, cw)
		cols := [][]string{homeBox(ctx, "Right now · live", left, lw), homeBox(ctx, "Components", center, cw), right2(ctx, right, rw)}
		n := 0
		for _, c := range cols {
			n = max(n, len(c))
		}
		for i := 0; i < n; i++ {
			row := ""
			for j, c := range cols {
				cell := ""
				if i < len(c) {
					cell = c[i]
				}
				pw := []int{lw, cw, rw}[j]
				row += components.PadRight(cell, pw)
				if j < 2 {
					row += "  "
				}
			}
			body = append(body, row)
		}
		mark(body, 0)
		body = strip(body)
	} else {
		center := h.componentsPanel(ctx, focus, w-4)
		for _, part := range [][]string{homeBox(ctx, "Right now · live", left, w), right2(ctx, right, w), homeBox(ctx, "Components", center, w)} {
			body = append(body, part...)
			body = append(body, "")
		}
		mark(body, 0)
		body = strip(body)
	}
	headLines := strings.Split(head, "\n")
	room := max(avail-len(headLines)-1, 4)
	return head + "\n\n" + strings.Join(windowLines(body, sel[0], sel[1], room), "\n")
}

// box frames lines in a panel of width w, as lines.
func homeBox(ctx Context, title string, lines []string, w int) []string {
	return strings.Split(components.Box(ctx.Theme, title, strings.Join(lines, "\n"), w, 0), "\n")
}

// right2 frames the right column's three panels.
func right2(ctx Context, parts [3]rightPart, w int) []string {
	var out []string
	for i, p := range parts {
		if i > 0 {
			out = append(out, "")
		}
		out = append(out, homeBox(ctx, p.title, p.lines, w)...)
	}
	return out
}

type rightPart struct {
	title string
	lines []string
}

func (h *Home) header(ctx Context, w int) string {
	t := ctx.Theme
	d := ctx.Data
	if d.Home.PC == nil {
		name := "This PC"
		sub := "Reading what this PC is…"
		switch {
		case d.Home.PCErr != "":
			sub = "Couldn't read this PC's details: " + d.Home.PCErr
		case !d.Home.Reading && ctx.System != nil && ctx.System.OS != "":
			sub = ctx.System.OS + "."
		}
		return t.Title.Render(name) + "\n" + t.Muted.Render(components.Truncate(sub, w))
	}
	pc := d.Home.PC
	sub := pc.TypeName + ". " + pc.OS + "."
	if pc.Code != "" {
		sub = fmt.Sprintf("%s, model %s. %s.", pc.TypeName, pc.Code, pc.OS)
	}
	fact := func(v *int, label string) string {
		n := t.Subtle.Render("—")
		if v != nil {
			n = t.Strong.Render(fmt.Sprint(*v))
		}
		return n + " " + t.Muted.Render(label)
	}
	drive := "C:"
	if ctx.System != nil && ctx.System.DiskPath != "" {
		drive = ctx.System.DiskPath
	}
	facts := fact(pc.Facts.Drivers, "drivers") + "   " + fact(pc.Facts.Programs, "programs") + "   " + fact(pc.Facts.FreeC, "GB free on "+drive)
	name := t.Title.Render(pc.Model)
	if lipgloss.Width(name)+lipgloss.Width(facts)+4 <= w {
		gap := w - lipgloss.Width(name) - lipgloss.Width(facts)
		return name + strings.Repeat(" ", gap) + facts + "\n" + t.Muted.Render(components.Truncate(sub, w))
	}
	return name + "\n" + t.Muted.Render(components.Truncate(sub, w)) + "\n" + facts
}

func (h *Home) vitalsPanel(ctx Context, focus string, w int) []string {
	t := ctx.Theme
	l := ctx.Data.Live
	_ = l
	var lines []string
	iw := 26
	for _, v := range vitals(ctx) {
		val := t.Subtle.Render("—")
		if v.known && v.val != "" {
			st := t.Strong
			if v.hot {
				st = t.ToneStyle(theme.ToneBad).Bold(true)
			}
			sep := " "
			if strings.HasPrefix(v.unit, "%") || strings.HasPrefix(v.unit, "°") {
				sep = ""
			}
			val = st.Render(v.val) + sep + t.Muted.Render(v.unit)
		}
		mark, name := "  ", t.Body.Render(v.name)
		if focus == "vit."+v.id {
			mark, name = t.Accent.Render("› ")+"\x00", t.Accent.Bold(true).Render(v.name)
		}
		tone := theme.ToneOK
		if v.hot {
			tone = theme.ToneBad
		}
		bar := meterBar(t, math.Max(0, math.Min(1, v.frac))*100, iw-2, tone)
		if w > 0 {
			// One line each where the panel is the page's width.
			bw := max(min(w-4-2-18-18-2, 40), 6)
			lines = append(lines, mark+components.PadRight(name, 18)+components.PadRight(val, 18)+" "+meterBar(t, math.Max(0, math.Min(1, v.frac))*100, bw, tone))
			continue
		}
		lines = append(lines, mark+name, "  "+components.PadRight(val, iw-2), "  "+bar)
	}
	return lines
}

// tileLive is a tile's live line: StellarHub's liveHTML.
func tileLive(ctx Context, c core.PCComponent) string {
	l := ctx.Data.Live
	dash := "–"
	switch c.ID {
	case "gpu":
		use, temp, vram := dash, dash, ""
		if l != nil && len(l.GPUs) > 0 {
			g := l.GPUs[0]
			if l.Warm && g.BusyKnown {
				use = fmt.Sprintf("%.0f", g.Busy)
			}
			if g.Celsius > 0 {
				temp = fmt.Sprintf("%.0f", g.Celsius)
			}
			if g.VRAMTotal > 0 {
				vram = fmt.Sprintf(" · video memory %.1f of %.0f GB", float64(g.VRAMUsed)/(1<<30), float64(g.VRAMTotal)/(1<<30))
			}
		}
		return use + "% usage · " + temp + " °C" + vram
	case "cpu":
		use, ghz, temp := dash, dash, dash
		if l != nil {
			if l.Warm {
				use = fmt.Sprintf("%.0f", l.CPU.Percent)
			}
			if l.CPU.MHz > 0 {
				ghz = fmt.Sprintf("%.1f", float64(l.CPU.MHz)/1000)
			}
			if x, ok := CPUTemp(l.Temps); ok {
				temp = fmt.Sprintf("%.0f", x)
			}
		}
		return use + "% usage · " + ghz + " GHz · " + temp + " °C"
	case "ram":
		if l != nil && l.Mem.Total > 0 {
			return fmt.Sprintf("%.1f of %.0f GB", float64(l.Mem.Used)/(1<<30), float64(l.Mem.Total)/(1<<30))
		}
		return dash + " of " + dash + " GB"
	case "ssd":
		if ds, ok := sysDisk(ctx); ok {
			return fmt.Sprintf("%.0f GB free", float64(ds.Free)/(1<<30))
		}
		return dash + " GB free"
	case "display":
		var rs []string
		for _, r := range c.Rows {
			rs = append(rs, r[1])
		}
		if len(rs) == 0 {
			return "—"
		}
		if len(rs) == 1 {
			return rs[0]
		}
		return strings.Join(rs[:len(rs)-1], ", ") + " and " + rs[len(rs)-1]
	case "battery":
		if hw := ctx.Data.Hardware; hw != nil && hw.Battery != nil && hw.Battery.Design > 0 && hw.Battery.Full > 0 {
			return fmt.Sprintf("Health %.0f%%", min(float64(hw.Battery.Full)/float64(hw.Battery.Design)*100, 100))
		}
		if l != nil && l.Battery != nil {
			if l.Battery.Charging || l.Battery.Plugged {
				return "Plugged in"
			}
			return "On battery"
		}
		return c.Row("Status")
	case "wifi":
		if l != nil && l.Warm {
			return fmt.Sprintf("%.1f Mb/s", l.Net.RxRate*8/1e6)
		}
		return dash + " Mb/s"
	case "audio":
		n := 1
		for _, x := range strings.Split(c.Row("Others"), ",") {
			if s := strings.TrimSpace(x); s != "" && s != "–" {
				n++
			}
		}
		return HgPlural(n, "1 device", "%d devices")
	case "sys":
		if l != nil && l.Uptime > 0 {
			return "Up " + spanText(l.Uptime)
		}
		return "Up " + dash
	}
	return ""
}

// shortTitle is the tile's short title: StellarHub's shortTitle.
func shortTitle(c core.PCComponent, pc core.PCInfo) string {
	title := c.Title
	switch c.ID {
	case "ssd":
		var words []string
		for _, w := range strings.Fields(title) {
			if strings.ContainsAny(w, "-_") || w == "TB" || w == "GB" || strings.ToUpper(w) == "PC" || isNumber(w) {
				continue
			}
			words = append(words, w)
		}
		if len(words) > 2 {
			words = words[:2]
		}
		cap := ""
		if f := strings.Fields(title); len(f) >= 2 && (f[len(f)-1] == "TB" || f[len(f)-1] == "GB") {
			cap = f[len(f)-2] + " " + f[len(f)-1]
		}
		return strings.Join(nonEmpty(strings.Join(words, " "), cap), ", ")
	case "display":
		if len(c.Monitors) > 1 {
			return fmt.Sprintf("%d displays", len(c.Monitors))
		}
		if len(c.Monitors) == 0 {
			return title
		}
		m := c.Monitors[0]
		where := "external"
		if m.Internal {
			where = "built-in screen"
			if pc.Type == "laptop" {
				where = "laptop screen"
			}
		}
		if m.Inches > 0 {
			return fmt.Sprintf("%d\" %s", m.Inches, where)
		}
		return where
	case "wifi":
		lt := strings.ToLower(title)
		switch {
		case strings.Contains(lt, "6e"):
			return "Wi-Fi 6E"
		case strings.Contains(lt, "wi-fi 7") || strings.Contains(lt, "wifi 7"):
			return "Wi-Fi 7"
		case strings.Contains(lt, "wi-fi 6") || strings.Contains(lt, "wifi 6") || strings.Contains(lt, " ax"):
			return "Wi-Fi 6"
		case strings.Contains(lt, "wi-fi") || strings.Contains(lt, "wireless") || strings.Contains(lt, "802.11"):
			return "Wi-Fi"
		case strings.Contains(lt, "ethernet") || strings.Contains(lt, "gbe") || strings.Contains(lt, "lan"):
			return "Ethernet"
		}
		f := strings.Fields(title)
		if len(f) > 2 {
			f = f[:2]
		}
		return strings.Join(f, " ")
	case "audio":
		s := strings.NewReplacer("(R)", "", "(TM)", "", "High Definition Audio", "HD Audio", "USB Audio Device", "Audio").Replace(title)
		return strings.TrimSpace(s)
	case "sys":
		s := firstText(pc.OS, title)
		if f := strings.Fields(s); len(f) > 0 && len(f[len(f)-1]) == 4 && strings.ContainsAny(f[len(f)-1], "H") {
			s = strings.Join(f[:len(f)-1], " ")
		}
		return s
	case "gpu":
		s := strings.TrimSuffix(title, " GPU")
		s = strings.Replace(s, "NVIDIA GeForce ", "GeForce ", 1)
		return s
	}
	return title
}

func isNumber(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if (r < '0' || r > '9') && r != '.' && r != ',' {
			return false
		}
	}
	return true
}

func (h *Home) componentsPanel(ctx Context, focus string, w int) []string {
	t := ctx.Theme
	d := ctx.Data
	iw := w - 4
	if d.Home.PC == nil {
		if d.Home.PCErr != "" {
			return []string{t.Muted.Render(components.Wrap("Couldn't read the components: "+d.Home.PCErr, iw))}
		}
		if d.Home.Reading {
			return []string{t.Subtle.Render("Reading this PC…")}
		}
		return []string{t.Subtle.Render("The components aren't known yet.")}
	}
	pc := *d.Home.PC
	ts := tiles(pc)
	lines := []string{t.Subtle.Render(fmt.Sprintf("%d components", len(ts)))}
	for _, c := range ts {
		mark, name := "  ", t.Muted.Render(c.Name)
		short := shortTitle(c, pc)
		if l := d.Live; c.ID == "battery" && l != nil && l.Battery != nil {
			short = fmt.Sprintf("%d%%", l.Battery.Percent)
			if l.Battery.Charging {
				short += ", charging"
			}
		}
		ttl := t.Strong.Render(components.Truncate(short, iw-2))
		if focus == "comp."+c.ID {
			mark = t.Accent.Render("› ") + "\x00"
			ttl = t.Accent.Bold(true).Render(components.Truncate(short, iw-2))
		}
		lines = append(lines, "", mark+name, "  "+ttl, "  "+t.Body.Render(components.Truncate(tileLive(ctx, c), iw-2)))
		if c.ID == "ssd" && c.Bar > 0 {
			bar := c.Bar
			if ds, ok := sysDisk(ctx); ok && ds.Total > 0 {
				bar = float64(ds.Used()) / float64(ds.Total)
			}
			lines = append(lines, "  "+meterBar(t, bar*100, min(iw-2, 30), theme.ToneOK))
		}
	}
	return lines
}

func (h *Home) rightPanel(ctx Context, focus string, rw int) [3]rightPart {
	t := ctx.Theme
	d := ctx.Data
	now := ctx.Now
	sel := func(key, text string) string {
		if focus == key {
			return t.Accent.Render("› ") + "\x00" + t.Accent.Bold(true).Render(text)
		}
		return "  " + text
	}
	// To review
	var review []string
	for _, a := range actRows(d) {
		if a.run != nil {
			r := a.run
			p := "…"
			if r.Pct >= 0 {
				p = fmt.Sprintf("%.0f%%", r.Pct*100)
			}
			review = append(review, sel("act."+r.Key, t.Strong.Render(r.Section.Title())), "  "+t.Muted.Render(components.Truncate(r.Text, 26))+"  "+t.Accent.Render(p))
			continue
		}
		x := a.done
		name := x.Section.Title()
		head := name + " finished"
		sub := firstText(x.Summary, "Finished")
		st := t.ToneStyle(theme.ToneOK)
		icon := "✓ "
		if !x.OK {
			head, sub, st, icon = name+" did not finish", firstText(x.Summary, "Needs a look"), t.ToneStyle(theme.ToneBad), "! "
		}
		review = append(review, sel("done."+x.Key, st.Render(icon)+t.Strong.Render(head)), "  "+t.Muted.Render(components.Truncate(sub, 22))+"  "+t.Subtle.Render(homeAgo(x.At, now)))
	}
	pending := d.Home.Pending
	for _, p := range pends {
		e, ok := pending[p.key]
		var a, b string
		switch {
		case !ok:
			a, b = t.Subtle.Render("? ")+t.Body.Render(p.unk), t.Subtle.Render("not checked yet")
		case e.N == 0:
			a, b = t.ToneStyle(theme.ToneOK).Render("✓ ")+t.Body.Render(p.none), t.Subtle.Render(homeAgo(e.At, now))
		default:
			num := fmt.Sprintf("%.0f", e.N)
			if p.unit != "" {
				if math.Mod(math.Round(e.N*10), 10) != 0 {
					num = fmt.Sprintf("%.1f", e.N)
				}
				num += " " + p.unit
			}
			label := p.many
			if e.N == 1 {
				label = p.one
			}
			a, b = t.ToneStyle(theme.ToneBusy).Bold(true).Render(num)+" "+t.Body.Render(label), t.Subtle.Render("checked "+homeAgo(e.At, now))
		}
		review = append(review, sel("pend."+p.key, a), "  "+b)
	}

	// Health
	var health []string
	htitle, hsub := "Checking the system…", "One moment"
	hstyle := t.Strong
	if hr := d.Home.Health; hr != nil || d.Home.HealthErr != "" {
		if hr == nil || !hr.Known {
			htitle, hsub = "System health", "Only checked on Windows"
			if d.Home.HealthErr != "" {
				hsub = "Couldn't check it: " + d.Home.HealthErr
			}
		} else {
			av := ""
			for _, a := range hr.Antivirus {
				if !strings.Contains(strings.ToLower(a), "defender") {
					av = a
					break
				}
			}
			if av == "" && hr.Defender != nil && *hr.Defender {
				av = "Defender on"
			}
			if av == "" && len(hr.Antivirus) > 0 {
				av = hr.Antivirus[0]
			}
			good := hr.DeviceErrors == 0 && av != ""
			switch {
			case good:
				htitle, hstyle = "System health: good", t.ToneStyle(theme.ToneOK).Bold(true)
			case hr.DeviceErrors > 0:
				htitle, hstyle = "System health: needs a look", t.ToneStyle(theme.ToneWarn).Bold(true)
			default:
				htitle, hstyle = "System health: no antivirus", t.ToneStyle(theme.ToneWarn).Bold(true)
			}
			hsub = "No device errors"
			if hr.DeviceErrors > 0 {
				hsub = HgPlural(hr.DeviceErrors, "1 device with errors", "%d devices with errors")
			}
		}
	}
	health = append(health, sel("health", hstyle.Render(htitle)), "  "+t.Muted.Render(hsub))
	temps, up, av, rp := "—", "—", "—", "—"
	if l := d.Live; l != nil {
		var ts []string
		hot := false
		if c, ok := CPUTemp(l.Temps); ok {
			ts = append(ts, fmt.Sprintf("CPU %.0f °C", c))
			hot = c > 90
		}
		if len(l.GPUs) > 0 && l.GPUs[0].Celsius > 0 {
			ts = append(ts, fmt.Sprintf("GPU %.0f °C", l.GPUs[0].Celsius))
			hot = hot || l.GPUs[0].Celsius > 85
		}
		if len(ts) > 0 {
			temps = "normal, " + ts[0]
			if hot {
				temps = "high, " + ts[0]
			}
		}
		if l.Uptime > 0 {
			up = spanText(l.Uptime)
		}
	}
	if hr := d.Home.Health; hr != nil && hr.Known {
		av = "None active"
		for _, a := range hr.Antivirus {
			if !strings.Contains(strings.ToLower(a), "defender") {
				av = a
				break
			}
		}
		if av == "None active" && hr.Defender != nil && *hr.Defender {
			av = "Defender on"
		} else if av == "None active" && len(hr.Antivirus) > 0 {
			av = hr.Antivirus[0]
		}
		switch {
		case hr.Restore != nil:
			rp = homeAgo(*hr.Restore, now)
		case hr.RestoreAccess:
			rp = "none"
		default:
			rp = "needs administrator"
		}
	}
	for _, kv := range [][2]string{{"Temperatures", temps}, {"Uptime", up}, {"Antivirus", av}, {"Restore point", rp}} {
		health = append(health, "  "+t.Muted.Render(components.PadRight(kv[0], 14))+t.Body.Render(components.Truncate(kv[1], max(rw-20, 8))))
	}

	// Coming up / Recently
	tabs := t.Accent.Bold(true).Render("Coming up") + t.Subtle.Render("  ·  Recently")
	if h.recent {
		tabs = t.Subtle.Render("Coming up  ·  ") + t.Accent.Bold(true).Render("Recently")
	}
	next := []string{tabs}
	if h.recent {
		acts := recentActs(d)
		for i, a := range acts {
			next = append(next, sel(fmt.Sprintf("recent.%d", i), t.Strong.Render(components.Truncate(a.Title, 22)))+"  "+t.Subtle.Render(homeAgo(a.At, now)))
			if a.Summary != "" {
				next = append(next, "  "+t.Muted.Render(components.Truncate(a.Summary, 30)))
			}
		}
		if len(acts) == 0 {
			next = append(next, "  "+t.Muted.Render(components.Wrap("What you do with ATLAS will show up here.", 30)))
		}
	} else {
		rs := upcoming(d.Autopilot.Routines, now, 3)
		for _, r := range rs {
			next = append(next, sel("next."+r.ID, t.Strong.Render(components.Truncate(firstText(r.Name, "Routine"), 30))), "  "+t.Muted.Render(components.Truncate(firstText(routines.NextText(r, now), "Scheduled task"), 30)))
		}
		if len(rs) == 0 {
			text, btn := "No routines yet.", "Create one"
			if len(d.Autopilot.Routines) > 0 {
				text, btn = "None of your routines is on.", "Scheduled Tasks"
			}
			next = append(next, "  "+t.Muted.Render(text), sel("next.none", t.Body.Render(btn)))
		}
	}
	return [3]rightPart{{"To review", review}, {"Health", health}, {"Next", next}}
}

var _ Screen = (*Home)(nil)

// FailedSources names the sources a scan couldn't read, e.g. "winget and
// Scoop", or "some sources" when none is named.
func FailedSources(src []core.SourceResult) string {
	var names []string
	for _, r := range src {
		if r.Status == core.SourceFailed {
			n := r.Label
			if n == "" {
				n = r.Source
			}
			if m := strings.TrimSuffix(r.Message, "."); m != "" && !strings.EqualFold(m, "couldn't be read") {
				n += " (" + m + ")"
			}
			names = append(names, n)
		}
	}
	if len(names) == 0 {
		return "some sources"
	}
	if len(names) == 1 {
		return names[0]
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
