package screens

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/components"
	"github.com/deepakraj1207/atlas/internal/tui/theme"
)

// System has seven tabs: a live monitor, a storage explorer, the programs
// that start when you sign in, drivers, benchmarks, device tests and
// scheduled jobs. Looking changes nothing; every change is previewed first.
type System struct {
	tab int // SysMonitor, SysStorage, SysStartup

	// Monitor: the highlighted process is followed by its ID, so it
	// doesn't jump as the order changes every second.
	procPID   int
	procIdx   int
	procByMem bool

	// Storage.
	place     int
	scan      *core.StorageScan // the scan cur belongs to
	cur       *core.StorageNode
	folderIdx map[*core.StorageNode]int
	files     bool
	fileIdx   int

	// Startup.
	startIdx int

	// Drivers, Devices and Schedule (system_more.go).
	drvIdx   int
	devIdx   int
	test     string // the device test running: "keys", "mouse", "colour"
	keys     map[string]bool
	lastKey  string
	mouse    mouseTest
	colour   int
	caption  bool
	schedIdx int
	choosing bool
	choice   int

	// only and kinds limit the Devices tab to some tests and devices.
	only  []string
	kinds []string
}

const (
	SysMonitor = iota
	SysStorage
	SysStartup
	SysDrivers
	SysBench
	SysDevices
	SysSchedule
)

var sysTabs = []string{"Monitor", "Storage", "Startup", "Drivers", "Benchmark", "Devices", "Schedule"}

// NewSystem creates one of the system tabs (SysMonitor … SysSchedule),
// which a module shows as one of its tabs.
func NewSystem(tab int) *System {
	return &System{tab: tab, folderIdx: map[*core.StorageNode]int{}}
}

// WithTests limits the Devices tab to these tests ("keys", "mouse",
// "colour", "left", "right", "both", "camera") and the devices of these
// kinds; no kinds hides the device list.
func (s *System) WithTests(tests []string, kinds ...string) *System {
	s.only, s.kinds = tests, kinds
	return s
}

// SelfScrolling: each tab fits itself to the height.
func (s *System) SelfScrolling() bool { return true }

// Tab is which tab this is: SysMonitor … SysSchedule.
func (s *System) Tab() int { return s.tab }

// MonitorOpen reports whether live readings are showing: the monitor, or
// the Benchmark tab while a stress test runs. The root keeps reading then.
func (s *System) MonitorOpen(stressing bool) bool {
	return s.tab == SysMonitor || (s.tab == SysBench && stressing)
}

// HandlesBack: Esc goes up a folder, or back to the list of places.
func (s *System) HandlesBack(ctx Context) bool {
	return s.tab == SysStorage && ctx.Data.StorageScan != nil && ctx.Data.StorageRun == nil
}

// Update handles keys.
func (s *System) Update(msg tea.Msg, ctx Context) (Screen, tea.Cmd) {
	if s.test != "" {
		return s, s.testInput(msg, ctx)
	}
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return s, nil
	}
	if s.choosing {
		return s, s.chooseKey(key.String(), ctx)
	}
	switch s.tab {
	case SysMonitor:
		return s, s.monitorKey(key.String(), ctx)
	case SysStorage:
		return s, s.storageKey(key.String(), ctx)
	case SysStartup:
		return s, s.startupKey(key.String(), ctx)
	case SysDrivers:
		return s, s.driversKey(key.String(), ctx)
	case SysBench:
		return s, s.benchKey(key.String(), ctx)
	case SysDevices:
		return s, s.devicesKey(key.String(), ctx)
	default:
		return s, s.scheduleKey(key.String(), ctx)
	}
}

// Hints lists the keys for the open tab.
func (s *System) Hints(ctx Context) []components.KeyHint {
	if h := s.moreHints(ctx); h != nil {
		return h
	}
	var h []components.KeyHint
	switch s.tab {
	case SysMonitor:
		h = append(h, components.KeyHint{Key: "↑/↓", Desc: "choose"}, components.KeyHint{Key: "o", Desc: map[bool]string{true: "by processor", false: "by memory"}[s.procByMem]})
		if _, ok := s.selectedProc(ctx); ok {
			h = append(h, components.KeyHint{Key: "e", Desc: "end…"})
		}
	case SysStorage:
		d := ctx.Data
		switch {
		case d.StorageRun != nil:
			h = append(h, components.KeyHint{Key: "x", Desc: "stop"})
		case d.StorageScan != nil:
			if s.files {
				h = append(h, components.KeyHint{Key: "↑/↓", Desc: "choose"}, components.KeyHint{Key: "f", Desc: "folders"})
			} else {
				h = append(h, components.KeyHint{Key: "↑/↓", Desc: "choose"}, components.KeyHint{Key: "enter", Desc: "open"}, components.KeyHint{Key: "backspace", Desc: "up"}, components.KeyHint{Key: "f", Desc: "largest files"})
			}
			h = append(h, components.KeyHint{Key: "o", Desc: "show in file manager"}, components.KeyHint{Key: "n", Desc: "new scan"})
		default:
			h = append(h, components.KeyHint{Key: "↑/↓", Desc: "choose"}, components.KeyHint{Key: "enter", Desc: "scan"})
		}
	default:
		h = append(h, components.KeyHint{Key: "↑/↓", Desc: "choose"})
		if it, ok := s.selectedStartup(ctx); ok && it.CanToggle {
			h = append(h, components.KeyHint{Key: "space", Desc: map[bool]string{true: "turn off", false: "turn on"}[it.Enabled]})
		}
		h = append(h, components.KeyHint{Key: "s", Desc: "read again"})
	}
	return h
}

// View renders the open tab.
func (s *System) View(ctx Context) string {
	w := ctx.Width()
	var sub string
	switch s.tab {
	case SysMonitor:
		sub = monitorSubtitle(ctx)
	case SysStorage:
		sub = "What takes up space. Looking changes nothing"
	case SysStartup:
		sub = startupSubtitle(ctx)
	default:
		sub = s.moreSubtitle(ctx)
	}
	head := pageHead(ctx, sysTabs[s.tab], sub, w) + "\n\n"
	avail := max(ctx.Height()-strings.Count(head, "\n"), 3)
	var body string
	switch s.tab {
	case SysMonitor:
		body = s.monitorView(ctx, w, avail)
	case SysStorage:
		body = s.storageView(ctx, w, avail)
	case SysStartup:
		body = s.startupView(ctx, w, avail)
	case SysDrivers:
		body = s.driversView(ctx, w, avail)
	case SysBench:
		body = s.benchView(ctx, w, avail)
	case SysDevices:
		body = s.devicesView(ctx, w, avail)
	default:
		body = s.scheduleView(ctx, w, avail)
	}
	return head + body
}

// --- formatting ---------------------------------------------------------------

// sizeText is "15.8 GB", "640 MB" or "12 KB", in the 1024-based units
// Windows uses.
func sizeText(b uint64) string {
	const k = 1024
	switch {
	case b >= k*k*k*k:
		return fmt.Sprintf("%.1f TB", float64(b)/(k*k*k*k))
	case b >= 100*k*k*k:
		return fmt.Sprintf("%.0f GB", float64(b)/(k*k*k))
	case b >= k*k*k:
		return fmt.Sprintf("%.1f GB", float64(b)/(k*k*k))
	case b >= 10*k*k:
		return fmt.Sprintf("%.0f MB", float64(b)/(k*k))
	case b >= k*k:
		return fmt.Sprintf("%.1f MB", float64(b)/(k*k))
	case b >= k:
		return fmt.Sprintf("%.0f KB", float64(b)/k)
	}
	return fmt.Sprintf("%d B", b)
}

// grouped is 266702 as "266,702".
func grouped(n int64) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0 && s[i-1] != '-'; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

func fileCount(n int64) string {
	if n == 1 {
		return "1 file"
	}
	return grouped(n) + " files"
}

func rateText(bps float64) string {
	if bps < 1024 {
		return fmt.Sprintf("%.0f B/s", bps)
	}
	return sizeText(uint64(bps)) + "/s"
}

// spanText is "2 d 4 h", "3 h 10 min" or "12 min".
func spanText(d time.Duration) string {
	d = d.Round(time.Minute)
	days, hours, mins := int(d.Hours())/24, int(d.Hours())%24, int(d.Minutes())%60
	switch {
	case days > 0:
		return fmt.Sprintf("%d d %d h", days, hours)
	case hours > 0:
		return fmt.Sprintf("%d h %d min", hours, mins)
	}
	return fmt.Sprintf("%d min", mins)
}

func loadTone(pct float64) theme.Tone {
	switch {
	case pct >= 95:
		return theme.ToneBad
	case pct >= 85:
		return theme.ToneWarn
	}
	return theme.ToneOK
}

// meterBar is a bar of width cells, filled to pct.
func meterBar(t theme.Theme, pct float64, width int, tone theme.Tone) string {
	width = max(width, 1)
	pct = min(max(pct, 0), 100)
	fill := int(pct/100*float64(width) + 0.5)
	if pct > 0 && fill == 0 {
		fill = 1
	}
	style := t.Accent
	if tone != theme.ToneOK {
		style = t.ToneStyle(tone)
	}
	return style.Render(strings.Repeat("█", fill)) + t.Divider.Render(strings.Repeat("░", width-fill))
}

var sparks = []rune("▁▂▃▄▅▆▇█")

// sparkline draws the last width values (0–100).
func sparkline(vals []float64, width int) string {
	if width <= 0 {
		return ""
	}
	if len(vals) > width {
		vals = vals[len(vals)-width:]
	}
	var b strings.Builder
	for _, v := range vals {
		i := int(min(max(v, 0), 100) / 100 * float64(len(sparks)-1))
		b.WriteRune(sparks[i])
	}
	return b.String()
}

// --- Monitor ------------------------------------------------------------------

func monitorSubtitle(ctx Context) string {
	l := ctx.Data.Live
	if l == nil {
		return "Live load, updated every second"
	}
	var parts []string
	if l.CPU.Name != "" {
		parts = append(parts, l.CPU.Name)
	}
	if l.CPU.Threads > 0 {
		parts = append(parts, components.Plural(l.CPU.Threads, "thread"))
	}
	if l.Uptime > 0 {
		parts = append(parts, "on for "+spanText(l.Uptime))
	}
	return strings.Join(parts, " · ")
}

func (s *System) sortedProcs(ctx Context) []core.ProcessStats {
	l := ctx.Data.Live
	if l == nil {
		return nil
	}
	ps := append([]core.ProcessStats(nil), l.Procs...)
	sort.SliceStable(ps, func(i, j int) bool {
		a, b := ps[i], ps[j]
		if s.procByMem {
			if a.Mem != b.Mem {
				return a.Mem > b.Mem
			}
			return a.CPU > b.CPU
		}
		if a.CPU != b.CPU {
			return a.CPU > b.CPU
		}
		return a.Mem > b.Mem
	})
	return ps
}

// procIndex finds the followed process in the list.
func (s *System) procIndex(ps []core.ProcessStats) int {
	for i, p := range ps {
		if p.PID == s.procPID {
			return i
		}
	}
	return min(max(s.procIdx, 0), max(len(ps)-1, 0))
}

func (s *System) selectedProc(ctx Context) (core.ProcessStats, bool) {
	ps := s.sortedProcs(ctx)
	if len(ps) == 0 {
		return core.ProcessStats{}, false
	}
	return ps[s.procIndex(ps)], true
}

func (s *System) monitorKey(k string, ctx Context) tea.Cmd {
	ps := s.sortedProcs(ctx)
	i := s.procIndex(ps)
	move := func(to int) {
		if len(ps) == 0 {
			return
		}
		to = min(max(to, 0), len(ps)-1)
		s.procIdx, s.procPID = to, ps[to].PID
	}
	switch k {
	case "up", "k":
		move(i - 1)
	case "down", "j":
		move(i + 1)
	case "home", "g":
		move(0)
	case "end", "G":
		move(len(ps) - 1)
	case "o":
		s.procByMem = !s.procByMem
		s.procPID, s.procIdx = 0, 0
	case "e", "delete":
		if p, ok := s.selectedProc(ctx); ok {
			return send(ShowActionPreviewMsg{Plan: EndProcessPlan(ctx, p), Confirm: EndProcessMsg{Proc: p}})
		}
	}
	return nil
}

// meterRow is "Label      42%  ████░░░░  detail".
func meterRow(t theme.Theme, w int, label string, pct float64, known bool, tone theme.Tone, detail string) string {
	const labelW = 10
	barW := min(max(w-labelW-6-2-24, 6), 24)
	p := t.Subtle.Render(" …  ")
	bar := t.Divider.Render(strings.Repeat("░", barW))
	if known {
		p = t.ToneStyle(tone).Render(fmt.Sprintf("%3.0f%%", pct)) + " "
		if tone == theme.ToneOK {
			p = t.Strong.Render(fmt.Sprintf("%3.0f%%", pct)) + " "
		}
		bar = meterBar(t, pct, barW, tone)
	}
	row := t.Muted.Render(components.PadRight(components.Truncate(label, labelW), labelW)) + " " + p + " " + bar
	if detail != "" {
		row += "  " + detail
	}
	return components.Truncate(row, w)
}

// textRow is a meter-less row: "Label      text".
func textRow(t theme.Theme, w int, label, text string) string {
	return components.Truncate(t.Muted.Render(components.PadRight(label, 10))+" "+text, w)
}

func (s *System) gauges(ctx Context, w int) []string {
	t := ctx.Theme
	l := ctx.Data.Live
	var rows []string
	warm := l.Warm
	spark := ""
	if sw := w - 10 - 6 - 2 - min(max(w-10-6-2-24, 6), 24) - 2; sw >= 8 {
		spark = t.Accent.Render(sparkline(ctx.Data.CPUHistory, min(sw, 40)))
	}
	rows = append(rows, meterRow(t, w, "Processor", l.CPU.Percent, warm, loadTone(l.CPU.Percent), spark))
	if ctx.Advanced() && len(l.CPU.PerCore) > 0 {
		rows = append(rows, textRow(t, w, "Each core", t.Accent.Render(sparkline(l.CPU.PerCore, w-11))))
	}
	if l.Mem.Total > 0 {
		pct := float64(l.Mem.Used) / float64(l.Mem.Total) * 100
		rows = append(rows, meterRow(t, w, "Memory", pct, true, loadTone(pct), t.Muted.Render(sizeText(l.Mem.Used)+" of "+sizeText(l.Mem.Total))))
	}
	if l.Mem.SwapTotal > 0 && (ctx.Advanced() || l.Mem.SwapUsed > l.Mem.SwapTotal/4) {
		pct := float64(l.Mem.SwapUsed) / float64(l.Mem.SwapTotal) * 100
		name := "Swap"
		if strings.HasPrefix(ctx.Platform, "windows") {
			name = "Page file"
		}
		rows = append(rows, meterRow(t, w, name, pct, true, loadTone(pct), t.Muted.Render(sizeText(l.Mem.SwapUsed)+" of "+sizeText(l.Mem.SwapTotal))))
	}
	for i, d := range l.Disks {
		if i == 4 && !ctx.Advanced() {
			break
		}
		if d.Total == 0 {
			continue
		}
		pct := float64(d.Used()) / float64(d.Total) * 100
		rows = append(rows, meterRow(t, w, d.Mount, pct, true, loadTone(pct), t.Muted.Render(sizeText(d.Free)+" free")))
	}
	if warm || l.Net.RxTotal > 0 {
		net := t.Muted.Render("…")
		if warm {
			net = t.Body.Render("↓ "+rateText(l.Net.RxRate)) + "  " + t.Body.Render("↑ "+rateText(l.Net.TxRate))
		}
		if ctx.Advanced() && len(l.Net.Interfaces) > 0 {
			net += t.Subtle.Render("  " + strings.Join(l.Net.Interfaces, ", "))
		}
		rows = append(rows, textRow(t, w, "Network", net))
	}
	if b := l.Battery; b != nil {
		detail := "on battery"
		switch {
		case b.Charging:
			detail = "charging"
		case b.Plugged:
			detail = "plugged in"
		case b.Remaining > 0:
			detail = spanText(b.Remaining) + " left"
		}
		// A full battery is good, so it isn't coloured as a load.
		if !b.Plugged && b.Percent <= 15 {
			rows = append(rows, meterRow(t, w, "Battery", float64(b.Percent), true, theme.ToneBad, t.Danger.Render(detail+" · low")))
		} else {
			rows = append(rows, meterRow(t, w, "Battery", float64(b.Percent), true, theme.ToneOK, t.Muted.Render(detail)))
		}
	}
	if len(l.Temps) > 0 {
		var parts []string
		for _, tm := range l.Temps {
			style := t.Body
			switch {
			case tm.Celsius >= 90:
				style = t.Danger
			case tm.Celsius >= 80:
				style = t.Warning
			}
			parts = append(parts, t.Muted.Render(tm.Label+" ")+style.Render(fmt.Sprintf("%.0f°C", tm.Celsius)))
		}
		rows = append(rows, textRow(t, w, "Heat", strings.Join(parts, t.Subtle.Render(" · "))))
	}
	return rows
}

func (s *System) procRows(ctx Context, w, avail int) []string {
	t := ctx.Theme
	l := ctx.Data.Live
	if l.ProcsErr != "" && len(l.Procs) == 0 {
		return []string{t.Muted.Render(components.Truncate("Running programs can't be read: "+l.ProcsErr, w))}
	}
	ps := s.sortedProcs(ctx)
	if len(ps) == 0 {
		return []string{t.Muted.Render("No programs to show.")}
	}
	sel := s.procIndex(ps)
	pidW := 0
	if ctx.Advanced() {
		pidW = 8
	}
	nameW := max(w-2-pidW-7-9-2, 8)
	var lines []string
	for i, p := range ps {
		cpu := t.Subtle.Render("   …  ")
		if l.Warm {
			cpu = fmt.Sprintf("%5.1f%%", p.CPU)
			if p.CPU >= 50 {
				cpu = t.Warning.Render(cpu)
			}
		}
		mem := fmt.Sprintf("%8s", sizeText(p.Mem))
		name := components.PadRight(components.Truncate(p.Name, nameW), nameW)
		pid := ""
		if pidW > 0 {
			pid = t.Subtle.Render(fmt.Sprintf("%7d ", p.PID))
		}
		var row string
		if i == sel {
			row = t.Accent.Render("› ") + pid + t.Accent.Bold(true).Render(name) + " " + cpu + " " + mem
		} else {
			row = "  " + pid + t.Body.Render(name) + " " + cpu + " " + t.Muted.Render(mem)
		}
		lines = append(lines, components.Truncate(row, w))
	}
	return windowLines(lines, sel, sel+1, avail)
}

func (s *System) monitorView(ctx Context, w, avail int) string {
	t := ctx.Theme
	d := ctx.Data
	switch {
	case !d.MonitorAvailable:
		return components.ErrorState{Title: "Live readings are unavailable", Summary: "ATLAS couldn't set up reading this computer's load."}.Render(t, w)
	case d.Live == nil:
		return t.Muted.Render("Reading…")
	}
	by := "processor"
	if s.procByMem {
		by = "memory"
	}
	procTitle := "Busiest programs · by " + by
	if w >= 100 {
		leftW := w * 54 / 100
		rightW := w - leftW - 1
		g := s.gauges(ctx, leftW-4)
		// Both boxes take the height; the programs list fills it.
		h := max(min(avail-1, max(len(g)+2, 30)), min(len(g)+2, avail))
		left := components.Box(t, "Right now", strings.Join(g, "\n"), leftW, len(g)+2)
		// Under it, each processor core fills the rest of the column.
		if ch := h - len(g) - 3; ch >= 3 && len(d.Live.CPU.PerCore) > 0 && d.Live.Warm {
			rows := min(ch-2, len(d.Live.CPU.PerCore))
			left += "\n" + components.Box(t, "Each core", coreGrid(t, d.Live.CPU.PerCore, leftW-4, rows), leftW, rows+2)
		} else {
			left = components.Box(t, "Right now", strings.Join(g, "\n"), leftW, h)
		}
		right := components.Box(t, procTitle, strings.Join(s.procRows(ctx, rightW-4, h-2), "\n"), rightW, h)
		out := lipgloss.JoinHorizontal(lipgloss.Top, left, " ", right)
		if rest := avail - h; rest >= 2 {
			if p, ok := s.selectedProc(ctx); ok {
				out += "\n" + t.Subtle.Render(components.Truncate("  e ends "+p.Name+" after a preview · o sorts by "+map[bool]string{true: "processor", false: "memory"}[s.procByMem], w))
			}
		}
		return out
	}
	g := s.gauges(ctx, w-4)
	gh := min(len(g)+2, max(avail-4, 3))
	out := components.Box(t, "Right now", strings.Join(g, "\n"), w, gh)
	if ph := avail - gh; ph >= 3 {
		out += "\n" + components.Box(t, procTitle, strings.Join(s.procRows(ctx, w-4, ph-2), "\n"), w, ph)
	}
	return out
}

// coreGrid shows each core's load as "  3 ████░░  42%", in as many columns
// as it takes to fit height rows.
func coreGrid(t theme.Theme, per []float64, w, height int) string {
	height = max(height, 1)
	cols := (len(per) + height - 1) / height
	colW := w / max(cols, 1)
	if colW < 16 {
		cols = max(w/16, 1)
		colW = w / cols
	}
	rows := (len(per) + cols - 1) / cols
	numW := len(fmt.Sprint(len(per)))
	barW := min(max(colW-numW-1-1-5-2, 3), 24)
	lines := make([]string, min(rows, height))
	for i, pct := range per {
		r, c := i%rows, i/rows
		if r >= len(lines) {
			continue
		}
		cell := t.Subtle.Render(fmt.Sprintf("%*d ", numW, i+1)) + meterBar(t, pct, barW, loadTone(pct)) + t.Muted.Render(fmt.Sprintf(" %3.0f%%", pct))
		if c > 0 {
			lines[r] += "  "
		}
		lines[r] += cell
	}
	return strings.Join(lines, "\n")
}

// EndProcessPlan previews ending a program.
func EndProcessPlan(ctx Context, p core.ProcessStats) core.ActionPlan {
	windows := strings.HasPrefix(ctx.Platform, "windows")
	plan := core.ActionPlan{
		Title:       "End " + p.Name,
		Destructive: true,
		Available:   true,
		Why:         "A program that is stuck, or using a lot of processor time or memory, slows everything else down.",
		WhatChanges: []string{p.Name + " stops running", "Anything not saved in it may be lost"},
		Safety:      "Unsaved work in it may be lost. ATLAS won't end itself, and the system refuses to end its own core parts.",
		Reversible:  "Partly: you can start the program again, but unsaved work can't be brought back.",
		Technical:   []string{fmt.Sprintf("Process ID: %d", p.PID)},
	}
	if windows {
		plan.WhatHappens = fmt.Sprintf("ATLAS will end %s (process %d) straight away, like Task Manager's End task.", p.Name, p.PID)
	} else {
		plan.WhatHappens = fmt.Sprintf("ATLAS will ask %s (process %d) to close, the same signal a normal shutdown sends.", p.Name, p.PID)
		plan.Technical = append(plan.Technical, "Signal: SIGTERM")
	}
	return plan
}

// --- Storage ------------------------------------------------------------------

func (s *System) syncScan(ctx Context) {
	sc := ctx.Data.StorageScan
	if sc != s.scan {
		s.scan, s.files, s.fileIdx = sc, false, 0
		s.folderIdx = map[*core.StorageNode]int{}
		s.cur = nil
		if sc != nil {
			s.cur = sc.Root
		}
	}
}

// entries are the rows of the current folder: its subfolders, then the
// files directly in it as one row (nil node).
func (s *System) entries() []*core.StorageNode {
	if s.cur == nil {
		return nil
	}
	out := append([]*core.StorageNode(nil), s.cur.Children...)
	if s.cur.Own > 0 {
		out = append(out, nil)
	}
	return out
}

func (s *System) storageKey(k string, ctx Context) tea.Cmd {
	d := ctx.Data
	s.syncScan(ctx)
	if d.StorageRun != nil {
		if k == "x" || k == "esc" {
			return send(CancelStorageScanMsg{})
		}
		return nil
	}
	if s.scan == nil {
		places := d.StoragePlaces
		switch k {
		case "up", "k":
			s.place = max(s.place-1, 0)
		case "down", "j":
			s.place = min(s.place+1, max(len(places)-1, 0))
		case "enter", " ":
			if s.place < len(places) {
				return send(StartStorageScanMsg{Path: places[s.place].Path})
			}
		}
		return nil
	}
	if s.files {
		n := len(s.scan.Largest)
		switch k {
		case "up", "k":
			s.fileIdx = max(s.fileIdx-1, 0)
		case "down", "j":
			s.fileIdx = min(s.fileIdx+1, max(n-1, 0))
		case "f", "esc", "backspace":
			s.files = false
		case "o":
			if s.fileIdx < n {
				return send(RevealPathMsg{Path: s.scan.Largest[s.fileIdx].Path})
			}
		case "n":
			return send(ClearStorageScanMsg{})
		}
		return nil
	}
	ents := s.entries()
	i := min(s.folderIdx[s.cur], max(len(ents)-1, 0))
	switch k {
	case "up", "k":
		s.folderIdx[s.cur] = max(i-1, 0)
	case "down", "j":
		s.folderIdx[s.cur] = min(i+1, max(len(ents)-1, 0))
	case "home", "g":
		s.folderIdx[s.cur] = 0
	case "end", "G":
		s.folderIdx[s.cur] = max(len(ents)-1, 0)
	case "enter":
		if i < len(ents) && ents[i] != nil && len(ents[i].Children)+int(min(ents[i].Own, 1)) > 0 {
			s.cur = ents[i]
		}
	case "backspace", "esc":
		if s.cur.Parent != nil {
			s.cur = s.cur.Parent
		} else if k == "esc" {
			return send(ClearStorageScanMsg{})
		}
	case "f":
		s.files = true
	case "o":
		path := s.cur.Path
		if i < len(ents) && ents[i] != nil {
			path = ents[i].Path
		}
		return send(RevealPathMsg{Path: path})
	case "n":
		return send(ClearStorageScanMsg{})
	case "s", "f5":
		return send(StartStorageScanMsg{Path: s.scan.Root.Path})
	}
	return nil
}

func (s *System) storageView(ctx Context, w, avail int) string {
	t := ctx.Theme
	d := ctx.Data
	s.syncScan(ctx)
	switch {
	case !d.StorageAvailable:
		return components.ErrorState{Title: "The storage explorer is unavailable", Summary: "ATLAS couldn't set it up."}.Render(t, w)
	case d.StorageRun != nil:
		r := d.StorageRun
		p := r.Progress
		lines := []string{
			t.Strong.Render(grouped(p.Files)) + t.Muted.Render(" files · ") + t.Strong.Render(sizeText(uint64(p.Bytes))) + t.Muted.Render(" so far · "+spanSeconds(ctx.Now.Sub(r.Started))),
			t.Subtle.Render(components.Truncate(p.Current, w-4)),
			"",
			t.Muted.Render("x stops and shows what was found so far"),
		}
		if r.Cancelling {
			lines[3] = t.Warning.Render("Stopping…")
		}
		return components.Box(t, "Looking through "+r.Root, strings.Join(lines, "\n"), w, 0)
	case s.scan == nil:
		return s.placesView(ctx, w, avail)
	case s.files:
		return s.filesView(ctx, w, avail)
	}
	return s.folderView(ctx, w, avail)
}

// breadcrumb is "C:\ › Users › me", shortened from the left to fit, so the
// folder you are in always shows.
func breadcrumb(t theme.Theme, crumbs []string, width int) string {
	const sep = " › "
	fits := func(c []string) bool { return lipgloss.Width(strings.Join(c, sep)) <= width }
	dropped := false
	for len(crumbs) > 1 && !fits(crumbs) {
		crumbs, dropped = crumbs[1:], true
	}
	if dropped {
		crumbs = append([]string{"…"}, crumbs...)
		for len(crumbs) > 2 && !fits(crumbs) {
			crumbs = append([]string{"…"}, crumbs[2:]...)
		}
	}
	last := crumbs[len(crumbs)-1]
	if !fits(crumbs) {
		// Keep the end of a long name: that's the part that tells folders apart.
		room := max(width-lipgloss.Width(strings.Join(crumbs[:len(crumbs)-1], sep))-len(sep)*min(len(crumbs)-1, 1)-1, 4)
		r := []rune(last)
		if len(r) > room {
			last = "…" + string(r[len(r)-room:])
		}
		crumbs[len(crumbs)-1] = last
	}
	parts := make([]string, len(crumbs))
	for i, c := range crumbs {
		parts[i] = t.Heading.Render(c)
	}
	return strings.Join(parts, t.Subtle.Render(sep))
}

func spanSeconds(d time.Duration) string {
	if d < time.Second {
		return "under a second"
	}
	if d < time.Minute {
		return fmt.Sprintf("%.0f s", max(d.Seconds(), 0))
	}
	return spanText(d)
}

func (s *System) placesView(ctx Context, w, avail int) string {
	t := ctx.Theme
	d := ctx.Data
	places := d.StoragePlaces
	var lines []string
	if d.StorageErr != "" {
		lines = append(lines, t.Danger.Render(components.Truncate("Couldn't scan: "+d.StorageErr, w-4)), "")
	}
	if len(places) == 0 {
		lines = append(lines, t.Muted.Render("No drives found."))
	}
	s.place = min(s.place, max(len(places)-1, 0))
	labelW := 0
	for _, p := range places {
		labelW = max(labelW, lipgloss.Width(p.Label))
	}
	labelW = min(labelW, max((w-4)/2, 10))
	for i, p := range places {
		space := ""
		if p.Total > 0 {
			space = sizeText(p.Free) + " free of " + sizeText(p.Total)
		}
		label := components.PadRight(components.Truncate(p.Label, labelW), labelW)
		if i == s.place {
			lines = append(lines, components.Truncate(t.Accent.Render("› ")+t.Accent.Bold(true).Render(label)+"  "+t.Muted.Render(space), w-4))
			if p.Label != p.Path && !strings.HasPrefix(p.Label, strings.TrimRight(p.Path, `\/`)) {
				lines = append(lines, "  "+t.Subtle.Render(components.Truncate(p.Path, w-6)))
			}
		} else {
			lines = append(lines, components.Truncate("  "+t.Body.Render(label)+"  "+t.Subtle.Render(space), w-4))
		}
	}
	lines = append(lines, "", t.Muted.Render(components.Truncate("Enter looks through it and adds up every folder.", w-4)))
	return components.Box(t, "Where to look", strings.Join(lines, "\n"), w, min(len(lines)+2, avail))
}

func (s *System) folderView(ctx Context, w, avail int) string {
	t := ctx.Theme
	sc := s.scan
	cur := s.cur
	// Breadcrumb: the path from the scanned folder down.
	var crumbs []string
	for n := cur; n != nil; n = n.Parent {
		name := n.Name
		if n.Parent == nil {
			name = n.Path
		}
		crumbs = append([]string{name}, crumbs...)
	}
	figs := t.Strong.Render(sizeText(uint64(cur.Size))) + t.Muted.Render(" · "+fileCount(cur.Files))
	head := breadcrumb(t, crumbs, max(w-lipgloss.Width(figs)-2, 12)) + "  " + figs

	var notes []string
	if sc.Cancelled {
		notes = append(notes, t.Warning.Render("Stopped early, so sizes are too small"))
	}
	info := "Looked through in " + spanSeconds(sc.Took)
	if sc.Skipped > 0 {
		info += " · " + components.Plural(sc.Skipped, "folder") + " couldn't be read"
	}
	if sc.DiskTotal > 0 {
		info += " · drive: " + sizeText(sc.DiskFree) + " free of " + sizeText(sc.DiskTotal)
	}
	notes = append(notes, t.Subtle.Render(info))
	foot := components.Truncate(strings.Join(notes, t.Subtle.Render(" · ")), w)

	ents := s.entries()
	sel := min(s.folderIdx[cur], max(len(ents)-1, 0))
	nameW := min(max(w/3, 12), 36)
	barW := min(max(w-4-nameW-2-10-6, 4), 30)
	var lines []string
	for i, n := range ents {
		name, size, faint := "", int64(0), false
		switch {
		case n == nil:
			name, size, faint = "(files here)", cur.Own, true
		default:
			name, size = n.Name+string(filepath.Separator), n.Size
		}
		pct := 0.0
		if cur.Size > 0 {
			pct = float64(size) / float64(cur.Size) * 100
		}
		label := components.PadRight(components.Truncate(name, nameW), nameW)
		bar := meterBar(t, pct, barW, theme.ToneOK)
		figs := fmt.Sprintf("%9s %4.0f%%", sizeText(uint64(size)), pct)
		var row string
		switch {
		case i == sel:
			row = t.Accent.Render("› ") + t.Accent.Bold(true).Render(label) + "  " + bar + "  " + t.Strong.Render(figs)
		case faint:
			row = "  " + t.Muted.Render(label) + "  " + bar + "  " + t.Muted.Render(figs)
		default:
			row = "  " + t.Body.Render(label) + "  " + bar + "  " + t.Muted.Render(figs)
		}
		if n != nil && n.Denied {
			row += t.Warning.Render("  couldn't be read")
		}
		lines = append(lines, components.Truncate(row, w-4))
	}
	if len(ents) == 0 {
		lines = append(lines, t.Muted.Render("This folder is empty."))
	}
	bh := min(len(lines)+2, max(avail-3, 3))
	body := strings.Join(windowLines(lines, sel, sel+1, bh-2), "\n")
	return head + "\n" + components.Box(t, "Biggest first", body, w, bh) + "\n" + foot
}

func (s *System) filesView(ctx Context, w, avail int) string {
	t := ctx.Theme
	files := s.scan.Largest
	s.fileIdx = min(s.fileIdx, max(len(files)-1, 0))
	var lines []string
	for i, f := range files {
		name := filepath.Base(f.Path)
		dir := filepath.Dir(f.Path)
		if rel, err := filepath.Rel(s.scan.Root.Path, dir); err == nil {
			dir = rel
		}
		size := fmt.Sprintf("%9s", sizeText(uint64(f.Size)))
		var row string
		if i == s.fileIdx {
			row = t.Accent.Render("› ") + t.Strong.Render(size) + "  " + t.Accent.Bold(true).Render(name) + t.Subtle.Render("  in "+dir)
		} else {
			row = "  " + t.Muted.Render(size) + "  " + t.Body.Render(name) + t.Subtle.Render("  in "+dir)
		}
		lines = append(lines, components.Truncate(row, w-4))
	}
	if len(files) == 0 {
		lines = append(lines, t.Muted.Render("No files found."))
	}
	bh := min(len(lines)+2, max(avail-1, 3))
	box := components.Box(t, fmt.Sprintf("Largest files (%d)", len(files)), strings.Join(windowLines(lines, s.fileIdx, s.fileIdx+1, bh-2), "\n"), w, bh)
	tip := t.Subtle.Render(components.Truncate("o shows the selected file in the file manager. To remove files, use your file manager.", w))
	return box + "\n" + tip
}

// --- Startup ------------------------------------------------------------------

func startupSubtitle(ctx Context) string {
	r := ctx.Data.Startup
	if r == nil || len(r.Items) == 0 {
		return "Programs that start when you sign in"
	}
	off := 0
	for _, it := range r.Items {
		if !it.Enabled {
			off++
		}
	}
	sub := components.Plural(len(r.Items)-off, "program") + " start when you sign in"
	if len(r.Items)-off == 1 {
		sub = "1 program starts when you sign in"
	}
	if off > 0 {
		sub += fmt.Sprintf(" · %d turned off", off)
	}
	return sub
}

func (s *System) selectedStartup(ctx Context) (core.StartupItem, bool) {
	r := ctx.Data.Startup
	if r == nil || len(r.Items) == 0 {
		return core.StartupItem{}, false
	}
	s.startIdx = min(max(s.startIdx, 0), len(r.Items)-1)
	return r.Items[s.startIdx], true
}

func (s *System) startupKey(k string, ctx Context) tea.Cmd {
	n := 0
	if r := ctx.Data.Startup; r != nil {
		n = len(r.Items)
	}
	switch k {
	case "up", "k":
		s.startIdx = max(s.startIdx-1, 0)
	case "down", "j":
		s.startIdx = min(s.startIdx+1, max(n-1, 0))
	case "home", "g":
		s.startIdx = 0
	case "end", "G":
		s.startIdx = max(n-1, 0)
	case "s", "f5":
		return send(RefreshStartupMsg{})
	case " ", "enter":
		if it, ok := s.selectedStartup(ctx); ok && it.CanToggle {
			return send(ShowActionPreviewMsg{Plan: StartupPlan(ctx, it, !it.Enabled), Confirm: ChangeStartupMsg{Item: it, On: !it.Enabled}})
		}
	}
	return nil
}

func (s *System) startupView(ctx Context, w, avail int) string {
	t := ctx.Theme
	d := ctx.Data
	r := d.Startup
	switch {
	case !d.StartupAvailable:
		return components.ErrorState{Title: "Startup programs are unavailable", Summary: "ATLAS couldn't set up reading them."}.Render(t, w)
	case d.StartupErr != "":
		return components.ErrorState{Title: "Couldn't read the startup programs", Details: d.StartupErr, ShowDetails: ctx.Advanced(), Hint: "Press s to try again."}.Render(t, w)
	case r == nil:
		return t.Muted.Render("Reading…")
	case len(r.Items) == 0:
		return components.EmptyState{
			Title:   "Nothing starts when you sign in",
			Message: "ATLAS looked where programs set themselves to start and found none.",
			Hint:    "Press s to look again.",
		}.Render(t, w)
	}
	s.selectedStartup(ctx)
	nameW := 0
	for _, it := range r.Items {
		nameW = max(nameW, lipgloss.Width(it.Name))
	}
	nameW = min(nameW, max(w/3, 12))
	var lines []string
	selStart, selEnd := 0, 0
	body := func(text string, style func(...string) string) {
		for _, l := range strings.Split(components.Wrap(text, max(w-8, 10)), "\n") {
			lines = append(lines, "    "+style(l))
		}
	}
	for i, it := range r.Items {
		dot := t.Success.Render("●")
		if !it.Enabled {
			dot = t.Subtle.Render("○")
		}
		name := components.PadRight(components.Truncate(it.Name, nameW), nameW)
		prefix, style := "  ", t.Body.Render
		if i == s.startIdx {
			prefix, style = t.Accent.Render("› "), t.Accent.Bold(true).Render
			selStart = len(lines)
		}
		row := prefix + dot + " " + style(name) + "  " + t.Subtle.Render(it.Where)
		if !it.Enabled {
			row += t.Subtle.Render(" · off")
		}
		lines = append(lines, components.Truncate(row, w-4))
		if i != s.startIdx {
			continue
		}
		if it.Command != "" {
			body(it.Command, t.Muted.Render)
		}
		switch {
		case it.CanToggle:
			body("Space turns it "+map[bool]string{true: "off", false: "on"}[it.Enabled]+". Nothing changes until you confirm", t.Accent.Render)
		case it.Note != "":
			body(it.Note, t.Subtle.Render)
		}
		if ctx.Advanced() {
			body("Set in: "+it.Path, t.Subtle.Render)
		}
		selEnd = len(lines)
	}
	var tail string
	if len(r.Problems) > 0 {
		var bad []string
		for _, p := range r.Problems {
			if ctx.Advanced() {
				bad = append(bad, t.Warning.Render(components.Truncate("! "+p, w)))
			}
		}
		if len(bad) == 0 {
			bad = append(bad, t.Warning.Render(components.Truncate(fmt.Sprintf("! %s couldn't be read (Advanced mode shows which)", components.Plural(len(r.Problems), "place")), w)))
		}
		tail = "\n" + strings.Join(bad, "\n")
	}
	bh := min(len(lines)+2, max(avail-strings.Count(tail, "\n"), 3))
	return components.Box(t, "Starts when you sign in", strings.Join(windowLines(lines, selStart, max(selEnd, selStart+1), bh-2), "\n"), w, bh) + tail
}

// StartupPlan previews turning a startup program on or off.
func StartupPlan(ctx Context, it core.StartupItem, on bool) core.ActionPlan {
	windows := strings.HasPrefix(ctx.Platform, "windows")
	p := core.ActionPlan{
		Available: it.CanToggle,
		Technical: []string{"Set in: " + it.Path, "Command: " + it.Command},
	}
	if !it.CanToggle {
		p.Unavailability = it.Note
	}
	if on {
		p.Title = "Start " + it.Name + " when you sign in"
		p.WhatChanges = []string{it.Name + " starts the next time you sign in"}
		p.Why = "It was turned off; turning it on puts it back as it was."
	} else {
		p.Title = "Stop " + it.Name + " starting when you sign in"
		p.WhatChanges = []string{it.Name + " won't start the next time you sign in", "It isn't uninstalled, and if it's open now it keeps running"}
		p.Why = "Fewer programs starting means signing in is quicker and more memory is free."
	}
	verb := map[bool]string{true: "on", false: "off"}[on]
	if windows {
		p.WhatHappens = fmt.Sprintf("ATLAS will mark %s as %s in the same place Task Manager's Startup apps list uses.", it.Name, verb)
		p.Reversible = "Yes: turn it " + map[bool]string{true: "off", false: "on"}[on] + " again here, or in Task Manager › Startup apps."
	} else {
		p.WhatHappens = fmt.Sprintf("ATLAS will mark %s as %s in your autostart folder, as your desktop's startup settings do.", it.Name, verb)
		if strings.HasPrefix(it.Where, "Set up for everyone") {
			p.WhatHappens += " The system's own file isn't changed; your copy takes its place for you."
		}
		p.Reversible = "Yes: turn it " + map[bool]string{true: "off", false: "on"}[on] + " again here, or in your desktop's startup settings."
	}
	p.Safety = "Safe. Nothing is deleted, and the program itself isn't changed."
	return p
}

var (
	_ Screen        = (*System)(nil)
	_ SelfScrolling = (*System)(nil)
	_ BackHandler   = (*System)(nil)
	_ InputCapturer = (*System)(nil)
	_ FullScreener  = (*System)(nil)
)
