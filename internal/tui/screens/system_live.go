package screens

import (
	"fmt"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/components"
	"github.com/deepakraj1207/atlas/internal/tui/theme"
)

// This file holds Live Monitor's per-component tabs, ported from
// StellarHub: Processor, Graphics, Memory, Disks, Network, Battery,
// Processes and Health. They read; ending a process is previewed first.

const (
	SysCPU = SysSchedule + 1 + iota
	SysGPU
	SysMemory
	SysDisks
	SysNetwork
	SysBattery
	SysProcesses
	SysHealth
)

// liveTab: one of Live Monitor's component tabs.
func (s *System) liveTab() bool { return s.tab >= SysCPU }

// NeedsDetails: the tab shows the hardware details (modules, disks,
// adapters, battery wear), read once.
func (s *System) NeedsDetails() bool {
	switch s.tab {
	case SysMemory, SysDisks, SysNetwork, SysBattery:
		return true
	}
	return false
}

// NeedsHealth: the Health tab shows the system's recent errors and the
// devices that aren't working.
func (s *System) NeedsHealth() bool { return s.tab == SysHealth }

// CPUTemp picks the processor's temperature from the sensors.
func CPUTemp(ts []core.TempStats) (float64, bool) {
	for _, t := range ts {
		l := strings.ToLower(t.Label)
		for _, k := range []string{"processor", "cpu", "package", "tctl", "tdie", "core"} {
			if strings.Contains(l, k) && t.Celsius > 0 {
				return t.Celsius, true
			}
		}
	}
	return 0, false
}

// --- numbers -------------------------------------------------------------------

// mbits is a byte rate in megabits a second, as StellarHub shows the network.
func mbits(bps float64) string { return fmt.Sprintf("%.1f Mb/s", bps*8/1e6) }

// mbytes is a byte rate in megabytes a second, as StellarHub shows disks.
func mbytes(bps float64) string {
	if v := bps / 1e6; v < 10 {
		return fmt.Sprintf("%.1f MB/s", v)
	}
	return fmt.Sprintf("%.0f MB/s", bps/1e6)
}

func gbText(b uint64) string { return fmt.Sprintf("%.1f GB", float64(b)/(1<<30)) }

func linkText(bps uint64) string {
	switch {
	case bps == 0:
		return "—"
	case bps >= 1e9:
		return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(bps)/1e9), ".0") + " Gbps"
	}
	return fmt.Sprintf("%.0f Mbps", float64(bps)/1e6)
}

// shortName drops the maker and trademarks, as StellarHub's headers do.
func shortName(s string) string {
	for _, p := range []string{"NVIDIA ", "Intel ", "AMD ", "GeForce "} {
		s = strings.TrimPrefix(s, p)
	}
	for _, p := range []string{"(R)", "(TM)", "(tm)"} {
		s = strings.ReplaceAll(s, p, "")
	}
	return strings.TrimSpace(strings.TrimSuffix(s, " GPU"))
}

// maskMAC hides the middle of a hardware address: 3C:A6:F6:••:••:7E.
func maskMAC(m string) string {
	parts := strings.FieldsFunc(m, func(r rune) bool { return r == ':' || r == '-' })
	if len(parts) != 6 {
		return m
	}
	return strings.Join([]string{parts[0], parts[1], parts[2], "••", "••", parts[5]}, ":")
}

// --- drawing -------------------------------------------------------------------

// chartLines draws the last w values (newest on the right) as a filled
// chart h rows high, scaled so top is the full height.
func chartLines(style lipgloss.Style, vals []float64, w, h int, top float64) []string {
	w, h = max(w, 1), max(h, 1)
	if len(vals) > w {
		vals = vals[len(vals)-w:]
	}
	pad := w - len(vals)
	rows := make([][]rune, h)
	for r := range rows {
		rows[r] = []rune(strings.Repeat(" ", w))
	}
	for col := pad; col < w; col++ {
		v := vals[col-pad]
		units := 0
		if top > 0 {
			units = int(min(max(v/top, 0), 1)*float64(h*8) + 0.5)
		}
		if v > 0 && units == 0 {
			units = 1
		}
		for r := 0; r < h; r++ {
			n := units - (h-1-r)*8
			switch {
			case n >= 8:
				rows[r][col] = '█'
			case n > 0:
				rows[r][col] = sparks[n-1]
			}
		}
	}
	out := make([]string, h)
	for r := range rows {
		out[r] = style.Render(string(rows[r]))
	}
	return out
}

// autoTop is a chart's scale: the largest value, at least floor.
func autoTop(floor float64, series ...[]float64) float64 {
	top := floor
	for _, s := range series {
		for _, v := range s {
			top = max(top, v)
		}
	}
	return top
}

// axisLine is "2 min ago ……… now" under a chart w wide.
func axisLine(t theme.Theme, w int) string {
	left := "1 min ago"
	switch n := min(w, 120); {
	case n >= 120:
		left = "2 min ago"
	case n < 60:
		left = fmt.Sprintf("%d s ago", n)
	}
	gap := max(w-len(left)-3, 1)
	return t.Subtle.Render(left + strings.Repeat(" ", gap) + "now")
}

// statRow is "Label        value  note".
func statRow(t theme.Theme, w int, label, value, note string) string {
	lw := 17
	if w < 46 {
		lw = 13
	}
	row := t.Muted.Render(components.PadRight(components.Truncate(label, lw), lw)) + " " + t.Strong.Render(value)
	if note != "" {
		row += "  " + t.Subtle.Render(note)
	}
	return components.Truncate(row, w)
}

type livePanel struct {
	title string
	lines []string
	wide  bool
}

// layoutPanels lays the panels out: wide ones across the page, the others
// in pairs side by side when there is room.
func layoutPanels(t theme.Theme, w int, ps []livePanel) []string {
	var out []string
	add := func(s string) { out = append(out, strings.Split(s, "\n")...) }
	// A line may hold several (wrapped text), so they are counted joined.
	body := func(p livePanel) (string, int) {
		b := strings.Join(p.lines, "\n")
		return b, strings.Count(b, "\n") + 1
	}
	for i := 0; i < len(ps); i++ {
		p := ps[i]
		pb, ph := body(p)
		if w < 80 || p.wide || i+1 >= len(ps) || ps[i+1].wide {
			add(components.Box(t, p.title, pb, w, ph+2))
			continue
		}
		q := ps[i+1]
		i++
		qb, qh := body(q)
		lw := (w - 1) / 2
		h := max(ph, qh) + 2
		add(lipgloss.JoinHorizontal(lipgloss.Top, components.Box(t, p.title, pb, lw, h), " ", components.Box(t, q.title, qb, w-lw-1, h)))
	}
	return out
}

// panelInner is the text width inside a panel of a page w wide.
func panelInner(w int, wide bool) int {
	if w < 80 || wide {
		return w - 4
	}
	return (w-1)/2 - 4
}

// scrolled shows avail lines from the tab's scroll position.
func (s *System) scrolled(t theme.Theme, lines []string, avail int) string {
	return scrollLines(t, lines, avail, &s.liveOff)
}

// scrollLines shows avail lines from *off, which it keeps in range.
func scrollLines(t theme.Theme, lines []string, avail int, off *int) string {
	if len(lines) <= avail {
		*off = 0
		return strings.Join(lines, "\n")
	}
	room := max(avail-1, 1)
	*off = min(max(*off, 0), len(lines)-room)
	shown := lines[*off : *off+room]
	more := fmt.Sprintf("↓ %d more lines below · ↓ scrolls", len(lines)-room-*off)
	if *off+room >= len(lines) {
		more = "↑ the top is above · ↑ scrolls"
	}
	return strings.Join(shown, "\n") + "\n" + t.Subtle.Render(more)
}

// --- keys ----------------------------------------------------------------------

func (s *System) liveKey(msg tea.KeyMsg, ctx Context) tea.Cmd {
	k := msg.String()
	if s.tab == SysProcesses {
		return s.processesKey(msg, ctx)
	}
	switch k {
	case "up", "k":
		s.liveOff--
	case "down", "j":
		s.liveOff++
	case "pgup":
		s.liveOff -= 10
	case "pgdown":
		s.liveOff += 10
	case "home", "g":
		s.liveOff = 0
	case "end", "G":
		s.liveOff = 1 << 20
	case "s", "f5":
		if s.tab == SysHealth {
			return send(ReadHealthMsg{})
		}
		if s.NeedsDetails() {
			return send(ReadHardwareMsg{})
		}
	}
	s.liveOff = max(s.liveOff, 0)
	return nil
}

func (s *System) processesKey(msg tea.KeyMsg, ctx Context) tea.Cmd {
	k := msg.String()
	if s.searching {
		switch k {
		case "enter":
			s.searching = false
		case "esc":
			s.searching, s.query = false, ""
		case "backspace":
			if r := []rune(s.query); len(r) > 0 {
				s.query = string(r[:len(r)-1])
			}
		default:
			if msg.Type == tea.KeyRunes || msg.Type == tea.KeySpace {
				s.query += string(msg.Runes)
				if msg.Type == tea.KeySpace {
					s.query += " "
				}
			}
		}
		s.procPID, s.procIdx = 0, 0
		return nil
	}
	switch k {
	case "/":
		s.searching = true
		return nil
	case "esc":
		s.query = ""
		return nil
	}
	return s.monitorKey(k, ctx)
}

// HandlesBackLive: Esc clears the process search first.
func (s *System) handlesBackLive() bool { return s.tab == SysProcesses && s.query != "" }

func (s *System) liveHints(ctx Context) []components.KeyHint {
	if s.tab == SysProcesses {
		if s.searching {
			return []components.KeyHint{{Key: "type", Desc: "search"}, {Key: "enter", Desc: "done"}, {Key: "esc", Desc: "clear"}}
		}
		h := []components.KeyHint{{Key: "↑/↓", Desc: "choose"}, {Key: "/", Desc: "search"}, {Key: "o", Desc: "sort by " + sortNames[(s.procSort+1)%3]}}
		if _, ok := s.selectedProc(ctx); ok {
			h = append(h, components.KeyHint{Key: "e", Desc: "end…"})
		}
		if s.query != "" {
			h = append(h, components.KeyHint{Key: "esc", Desc: "clear search"})
		}
		return h
	}
	h := []components.KeyHint{{Key: "↑/↓", Desc: "scroll"}}
	if s.tab == SysHealth || s.NeedsDetails() {
		h = append(h, components.KeyHint{Key: "s", Desc: "read again"})
	}
	return h
}

var sortNames = []string{"processor", "memory", "name"}

// --- views ---------------------------------------------------------------------

func (s *System) liveSubtitle(ctx Context) string {
	l := ctx.Data.Live
	switch s.tab {
	case SysCPU:
		if l != nil && l.CPU.Name != "" {
			return l.CPU.Name
		}
		return "The processor's load, live"
	case SysGPU:
		if l != nil && len(l.GPUs) > 0 {
			return shortName(l.GPUs[0].Name)
		}
		return "The graphics adapters, live"
	case SysMemory:
		if l != nil && l.Mem.Total > 0 {
			return gbText(l.Mem.Total) + " usable"
		}
		return "Memory, live"
	case SysDisks:
		return "Activity, health and space"
	case SysNetwork:
		return "Traffic and your connection"
	case SysBattery:
		return "Charge and wear"
	case SysProcesses:
		if l != nil {
			return procCount(len(l.Procs)) + " running"
		}
		return "Every running process"
	default:
		return fmt.Sprintf("Devices, drivers and system errors from the last %d days", healthDays(ctx))
	}
}

func healthDays(ctx Context) int {
	if h := ctx.Data.HealthReport; h != nil && h.Days > 0 {
		return h.Days
	}
	return 7
}

func (s *System) liveView(ctx Context, w, avail int) string {
	t := ctx.Theme
	d := ctx.Data
	switch {
	case !d.MonitorAvailable:
		return components.ErrorState{Title: "Live readings are unavailable", Summary: "ATLAS couldn't set up reading this computer's load."}.Render(t, w)
	case d.Live == nil:
		return t.Muted.Render("Reading…")
	}
	var ps []livePanel
	switch s.tab {
	case SysCPU:
		ps = s.cpuPanels(ctx, w)
	case SysGPU:
		ps = gpuPanels(ctx, w)
	case SysMemory:
		ps = memoryPanels(ctx, w)
	case SysDisks:
		ps = diskPanels(ctx, w)
	case SysNetwork:
		ps = networkPanels(ctx, w)
	case SysBattery:
		if d.Live.Battery == nil {
			return components.EmptyState{Title: "This PC has no battery", Message: "It is a desktop PC or the battery is not connected."}.Render(t, w)
		}
		ps = batteryPanels(ctx, w)
	case SysProcesses:
		return s.processesView(ctx, w, avail)
	default:
		ps = healthPanels(ctx, w)
	}
	return s.scrolled(t, layoutPanels(t, w, ps), avail)
}

// overviewView is StellarHub's Overview: a panel for each part, live.
func (s *System) overviewView(ctx Context, w, avail int) string {
	t := ctx.Theme
	d := ctx.Data
	l := d.Live
	warm := l.Warm
	pw := panelInner(w, false)
	pct := func(v float64) string {
		if !warm {
			return "…"
		}
		return fmt.Sprintf("%.0f%%", v)
	}

	// Processor
	cpu := []string{}
	facts := []string{components.Plural(l.CPU.Threads, "thread")}
	if l.CPU.MHz > 0 {
		facts = append([]string{fmt.Sprintf("%.1f GHz", float64(l.CPU.MHz)/1000)}, facts...)
	}
	if c, ok := CPUTemp(l.Temps); ok {
		facts = append(facts, fmt.Sprintf("%.0f°C", c))
	}
	cpu = append(cpu, t.Accent.Bold(true).Render(pct(l.CPU.Percent))+"  "+t.Muted.Render(strings.Join(facts, " · ")))
	cpu = append(cpu, chartLines(t.Accent, d.CPUHistory, pw, 3, 100)...)
	if warm && len(l.CPU.PerCore) > 0 {
		cpu = append(cpu, t.Muted.Render("threads ")+t.Accent.Render(sparkline(l.CPU.PerCore, pw-8)))
	}

	// Graphics
	gpu := []string{}
	gtitle := "Graphics"
	if len(l.GPUs) == 0 {
		gpu = append(gpu, t.Muted.Render("No graphics adapter was reported."))
	} else {
		g := l.GPUs[0]
		gtitle += " · " + shortName(g.Name)
		gpu = append(gpu, meterRow(t, pw, "Usage", g.Busy, warm && g.BusyKnown, loadTone(g.Busy), ""))
		if g.Celsius > 0 {
			gpu = append(gpu, textRow(t, pw, "Temperature", fmt.Sprintf("%.0f°C", g.Celsius)))
		}
		if g.VRAMTotal > 0 {
			p := float64(g.VRAMUsed) / float64(g.VRAMTotal) * 100
			gpu = append(gpu, meterRow(t, pw, "Video mem.", p, true, loadTone(p), t.Muted.Render(gbText(g.VRAMUsed)+" of "+gbText(g.VRAMTotal))))
		}
		gpu = append(gpu, chartLines(t.Accent, d.Hist.GPU, pw, 2, 100)...)
	}

	// Memory
	mem := []string{}
	if l.Mem.Total > 0 {
		p := float64(l.Mem.Used) / float64(l.Mem.Total) * 100
		mem = append(mem, t.Accent.Bold(true).Render(gbText(l.Mem.Used))+t.Muted.Render(" of "+gbText(l.Mem.Total)),
			meterBar(t, p, pw, loadTone(p)))
	}
	for _, p := range topProcs(l.Procs, true, 3) {
		mem = append(mem, procLine(t, pw, p.Name, sizeText(p.Mem)))
	}

	// Network and disk
	net := []string{t.Body.Render("↓ "+mbits(l.Net.RxRate)+" down") + "   " + t.Body.Render("↑ "+mbits(l.Net.TxRate)+" up")}
	if !warm {
		net[0] = t.Muted.Render("…")
	}
	net = append(net, chartLines(t.Accent, d.Hist.Rx, pw, 2, autoTop(20e6/8, d.Hist.Rx, d.Hist.Tx))...)
	disk := []string{t.Muted.Render("This system doesn't report disk activity.")}
	if l.DiskIO.Known {
		disk = []string{t.Body.Render(mbytes(l.DiskIO.ReadRate)+" read") + "   " + t.Body.Render(mbytes(l.DiskIO.WriteRate)+" write")}
		disk = append(disk, chartLines(t.Accent, d.Hist.Read, pw, 2, autoTop(100e6, d.Hist.Read, d.Hist.Write))...)
	}

	cpuTitle := "Processor"
	if l.CPU.Name != "" {
		cpuTitle += " · " + shortName(l.CPU.Name)
	}
	ps := []livePanel{{title: cpuTitle, lines: cpu}, {title: gtitle, lines: gpu}, {title: "Memory", lines: mem}, {title: "Network", lines: net}, {title: "Disk", lines: disk}}
	return s.scrolled(t, layoutPanels(t, w, ps), avail)
}

func procLine(t theme.Theme, w int, name, value string) string {
	vw := lipgloss.Width(value)
	return t.Body.Render(components.PadRight(components.Truncate(name, max(w-vw-2, 4)), max(w-vw-2, 4))) + "  " + t.Muted.Render(value)
}

// topProcs is the n processes using the most memory (or processor).
func topProcs(ps []core.ProcessStats, byMem bool, n int) []core.ProcessStats {
	ps = append([]core.ProcessStats(nil), ps...)
	sort.SliceStable(ps, func(i, j int) bool {
		if byMem {
			return ps[i].Mem > ps[j].Mem
		}
		return ps[i].CPU > ps[j].CPU
	})
	return ps[:min(n, len(ps))]
}

func (s *System) cpuPanels(ctx Context, w int) []livePanel {
	t := ctx.Theme
	d := ctx.Data
	l := d.Live
	ww, pw := panelInner(w, true), panelInner(w, false)
	usage := []string{t.Accent.Bold(true).Render(fmt.Sprintf("%.0f%%", l.CPU.Percent)) + t.Muted.Render("  usage")}
	if !l.Warm {
		usage[0] = t.Muted.Render("…")
	}
	usage = append(usage, chartLines(t.Accent, d.CPUHistory, ww, 6, 100)...)
	usage = append(usage, axisLine(t, ww))

	freq, freqNote := "—", "not reported"
	if l.CPU.MHz > 0 {
		freq, freqNote = fmt.Sprintf("%.1f GHz", float64(l.CPU.MHz)/1000), "now"
		if strings.HasPrefix(ctx.Platform, "windows") {
			freqNote = "rated"
		}
	}
	temp, tempNote := "—", "the system doesn't report it"
	if c, ok := CPUTemp(l.Temps); ok {
		temp, tempNote = fmt.Sprintf("%.0f°C", c), ""
	}
	busy := 0
	for _, v := range l.CPU.PerCore {
		if v > 50 {
			busy++
		}
	}
	status := []string{
		statRow(t, pw, "Frequency", freq, freqNote),
		statRow(t, pw, "Temperature", temp, tempNote),
		statRow(t, pw, "Processes", fmt.Sprint(len(l.Procs)), ""),
		statRow(t, pw, "Busy threads", fmt.Sprintf("%d of %d", busy, len(l.CPU.PerCore)), "above 50%"),
		statRow(t, pw, "Uptime", spanText(l.Uptime), "since the last startup"),
	}
	if temp == "—" {
		status = append(status, "", t.Subtle.Render(components.Wrap("Reading the processor's own temperature sensors needs a kernel driver, which ATLAS doesn't install.", pw)))
	}

	cores := []string{t.Muted.Render("…")}
	if l.Warm && len(l.CPU.PerCore) > 0 {
		rows := min((len(l.CPU.PerCore)+3)/4, 8)
		cores = strings.Split(coreGrid(t, l.CPU.PerCore, ww, rows), "\n")
	}

	var top []string
	for _, p := range topProcs(l.Procs, false, 6) {
		top = append(top, procLine(t, pw, p.Name, fmt.Sprintf("%.1f%%", p.CPU)))
	}
	if len(top) == 0 {
		top = []string{t.Muted.Render("No processes to show.")}
	}
	spec := []string{statRow(t, pw, "Model", map[bool]string{true: l.CPU.Name, false: "—"}[l.CPU.Name != ""], ""),
		statRow(t, pw, "Logical processors", fmt.Sprint(l.CPU.Threads), "")}
	if l.CPU.MHz > 0 {
		spec = append(spec, statRow(t, pw, "Clock", fmt.Sprintf("%d MHz", l.CPU.MHz), freqNote))
	}
	return []livePanel{
		{title: "Processor usage · last minutes", lines: usage, wide: true},
		{title: "Status · live", lines: status}, {title: "Using the most CPU", lines: top},
		{title: "Cores · " + components.Plural(len(l.CPU.PerCore), "thread"), lines: cores, wide: true},
		{title: "Specifications", lines: spec, wide: true},
	}
}

func gpuPanels(ctx Context, w int) []livePanel {
	t := ctx.Theme
	d := ctx.Data
	l := d.Live
	if len(l.GPUs) == 0 {
		return []livePanel{{title: "Graphics", lines: []string{t.Muted.Render("No graphics adapter was reported."), "",
			t.Subtle.Render(components.Wrap("ATLAS reads graphics adapters through the system's own interfaces; this computer reported none.", w-4))}, wide: true}}
	}
	var ps []livePanel
	hasIntegrated, hasDedicated := false, false
	for _, g := range l.GPUs {
		hasIntegrated = hasIntegrated || g.Integrated
		hasDedicated = hasDedicated || !g.Integrated
	}
	for i, g := range l.GPUs {
		wide := i == 0
		pw := panelInner(w, wide)
		kind := "Dedicated"
		if g.Integrated {
			kind = "Integrated"
		}
		lines := []string{meterRow(t, pw, "Usage", g.Busy, l.Warm && g.BusyKnown, loadTone(g.Busy), "")}
		if !g.BusyKnown {
			lines[0] = textRow(t, pw, "Usage", t.Muted.Render("the system doesn't report it"))
		}
		temp := t.Muted.Render("the system doesn't report it")
		if g.Celsius > 0 {
			temp = t.Strong.Render(fmt.Sprintf("%.0f°C", g.Celsius))
		}
		lines = append(lines, textRow(t, pw, "Temperature", temp))
		if g.VRAMTotal > 0 {
			p := float64(g.VRAMUsed) / float64(g.VRAMTotal) * 100
			lines = append(lines, meterRow(t, pw, "Video mem.", p, true, loadTone(p), t.Muted.Render(gbText(g.VRAMUsed)+" of "+gbText(g.VRAMTotal))))
		}
		if g.Driver != "" {
			lines = append(lines, textRow(t, pw, "Driver", g.Driver))
		}
		if i == 0 && len(d.Hist.GPU) > 0 {
			lines = append(lines, "")
			lines = append(lines, chartLines(t.Accent, d.Hist.GPU, pw, 5, 100)...)
			lines = append(lines, axisLine(t, pw))
		}
		note := ""
		switch {
		case g.Integrated && !hasDedicated:
			note = "The graphics built into the processor are the only ones in this PC, so the chart above is theirs."
		case g.Integrated:
			note = "Built into the processor. It drives the laptop screen (or a screen plugged into the motherboard) and saves power; the dedicated GPU does the heavy work."
		case i == 0 && !hasIntegrated:
			note = "This PC has no active integrated graphics."
		}
		if note != "" {
			lines = append(lines, "", t.Subtle.Render(components.Wrap(note, pw)))
		}
		ps = append(ps, livePanel{title: shortName(g.Name) + " · " + kind, lines: lines, wide: wide})
	}
	return ps
}

func hardwareState(ctx Context, w int) []string {
	t := ctx.Theme
	d := ctx.Data
	switch {
	case !d.DetailsAvailable:
		return []string{t.Muted.Render(components.Wrap("Hardware details can't be read on this system.", w))}
	case d.HardwareErr != "":
		return []string{t.Danger.Render(components.Wrap("Couldn't read the hardware details: "+d.HardwareErr, w)), t.Subtle.Render("Press s to try again.")}
	case d.Hardware == nil:
		return []string{t.Muted.Render("Reading…")}
	}
	return nil
}

func memoryPanels(ctx Context, w int) []livePanel {
	t := ctx.Theme
	d := ctx.Data
	l := d.Live
	m := l.Mem
	ww, pw := panelInner(w, true), panelInner(w, false)
	free := uint64(0)
	if m.Total > m.Used+m.Cached {
		free = m.Total - m.Used - m.Cached
	}
	cached := "—"
	if m.Cached > 0 {
		cached = gbText(m.Cached)
	}
	use := []string{t.Accent.Bold(true).Render(gbText(m.Used)) + "   " +
		t.Muted.Render("in use ") + t.Strong.Render(gbText(m.Used)) + t.Muted.Render(" · cached ") + t.Strong.Render(cached) +
		t.Muted.Render(" · free ") + t.Strong.Render(gbText(free))}
	if m.Total > 0 {
		used := int(float64(m.Used) / float64(m.Total) * float64(ww))
		cache := min(int(float64(m.Cached)/float64(m.Total)*float64(ww)), ww-used)
		use = append(use, t.Accent.Render(strings.Repeat("█", used))+t.Muted.Render(strings.Repeat("▓", max(cache, 0)))+t.Divider.Render(strings.Repeat("░", max(ww-used-max(cache, 0), 0))))
	}
	use = append(use, "")
	use = append(use, chartLines(t.Accent, d.Hist.Mem, ww, 5, 100)...)
	use = append(use, axisLine(t, ww))

	mods := hardwareState(ctx, pw)
	modTitle := "Modules"
	if mods == nil {
		hw := d.Hardware
		slots := max(hw.MemorySlots, len(hw.Memory))
		for i := 0; i < slots; i++ {
			if i < len(hw.Memory) {
				mm := hw.Memory[i]
				name := mm.Slot
				if name == "" {
					name = fmt.Sprintf("Slot %d", i+1)
				}
				detail := strings.TrimSpace(strings.Join(nonEmpty(mm.Maker, mhzText(mm.MHz)), ", "))
				mods = append(mods, components.Truncate(t.Strong.Render(components.PadRight(components.Truncate(name, 14), 14))+" "+t.Body.Render(sizeText(mm.Size))+"  "+t.Muted.Render(detail), pw))
			} else {
				mods = append(mods, t.Strong.Render(components.PadRight(fmt.Sprintf("Slot %d", i+1), 14))+" "+t.Subtle.Render("Empty"))
			}
		}
		if len(hw.Memory) == 0 {
			why := "The system doesn't list the memory modules."
			for _, p := range hw.Problems {
				if strings.Contains(strings.ToLower(p), "memory") {
					why = p
				}
			}
			mods = append(mods, t.Muted.Render(components.Wrap(why, pw)))
		}
		if len(hw.Memory) == 1 && hw.MemorySlots > 1 {
			mods = append(mods, "", t.Subtle.Render(components.Wrap("With a single module, memory runs in single-channel mode. A second identical module would double the bandwidth.", pw)))
		}
		if hw.MemorySlots > 0 {
			modTitle = fmt.Sprintf("Modules · %d of %d slots", len(hw.Memory), hw.MemorySlots)
		}
	}

	windows := strings.HasPrefix(ctx.Platform, "windows")
	var det []string
	if m.Committed > 0 {
		note := "includes the swap"
		if windows {
			note = "includes the page file"
		}
		det = append(det, statRow(t, pw, "Committed", gbText(m.Committed)+" of "+gbText(m.CommitLimit), note))
	}
	if m.Cached > 0 {
		det = append(det, statRow(t, pw, "Cached", gbText(m.Cached), ""))
	}
	if m.Paged > 0 {
		det = append(det, statRow(t, pw, "Paged pool", fmt.Sprintf("%.0f MB", float64(m.Paged)/(1<<20)), ""))
	}
	if m.NonPaged > 0 {
		det = append(det, statRow(t, pw, "Non-paged pool", fmt.Sprintf("%.0f MB", float64(m.NonPaged)/(1<<20)), ""))
	}
	if d.Hardware != nil {
		for _, mm := range d.Hardware.Memory {
			if mm.MHz > 0 {
				det = append(det, statRow(t, pw, "Speed", mhzText(mm.MHz), ""))
				break
			}
		}
	}
	if m.SwapTotal > 0 {
		name := "Swap"
		if windows {
			name = "Page file"
		}
		det = append(det, statRow(t, pw, name, gbText(m.SwapUsed)+" of "+gbText(m.SwapTotal), ""))
	}
	if len(det) == 0 {
		det = []string{t.Muted.Render("The system reports no more detail.")}
	}
	var top []string
	for _, p := range topProcs(l.Procs, true, 6) {
		top = append(top, procLine(t, ww, p.Name, sizeText(p.Mem)))
	}
	if len(top) == 0 {
		top = []string{t.Muted.Render("No processes to show.")}
	}
	return []livePanel{
		{title: "Memory in use · " + gbText(m.Total) + " usable", lines: use, wide: true},
		{title: modTitle, lines: mods}, {title: "Details", lines: det},
		{title: "Using the most memory", lines: top, wide: true},
	}
}

func mhzText(n int) string {
	if n <= 0 {
		return ""
	}
	return fmt.Sprintf("%d MHz", n)
}

func nonEmpty(ss ...string) []string {
	var out []string
	for _, s := range ss {
		if strings.TrimSpace(s) != "" {
			out = append(out, s)
		}
	}
	return out
}

func diskPanels(ctx Context, w int) []livePanel {
	t := ctx.Theme
	d := ctx.Data
	l := d.Live
	ww, pw := panelInner(w, true), panelInner(w, false)
	act := []string{t.Muted.Render("This system doesn't report disk activity.")}
	if l.DiskIO.Known {
		top := autoTop(100e6, d.Hist.Read, d.Hist.Write)
		act = []string{t.Body.Render(mbytes(l.DiskIO.ReadRate)+" read") + "   " + t.Body.Render(mbytes(l.DiskIO.WriteRate)+" write") +
			t.Subtle.Render(fmt.Sprintf("   scale %s", mbytes(top)))}
		act = append(act, t.Muted.Render("Read"))
		act = append(act, chartLines(t.Accent, d.Hist.Read, ww, 3, top)...)
		act = append(act, t.Muted.Render("Write"))
		act = append(act, chartLines(t.Accent, d.Hist.Write, ww, 3, top)...)
		act = append(act, axisLine(t, ww))
	}

	health := hardwareState(ctx, pw)
	var spec []string
	if health == nil {
		hw := d.Hardware
		for i, x := range hw.Disks {
			if i > 0 {
				health = append(health, "")
			}
			verdict := t.Success.Render("✓ Good")
			switch strings.ToLower(x.Health) {
			case "healthy":
			case "":
				verdict = t.Muted.Render("Health not reported")
			default:
				verdict = t.Warning.Render("! " + x.Health)
			}
			health = append(health, components.Truncate(t.Strong.Render(shortName(x.Name)), pw), verdict)
			kind := strings.Join(nonEmpty(sizeText(x.Size), x.Media, x.Bus), ", ")
			health = append(health, t.Subtle.Render(components.Truncate(kind, pw)))
			if x.Health != "" {
				note := "According to the system."
				if x.Removable {
					note += " USB drives and memory cards keep no wear data, which is normal."
				}
				health = append(health, t.Subtle.Render(components.Wrap(note, pw)))
			}
		}
		if len(hw.Disks) == 0 {
			health = append(health, t.Muted.Render("No disks were listed."))
		} else {
			p := hw.Disks[0]
			spec = append(spec, statRow(t, ww, "Model", p.Name, ""), statRow(t, ww, "Capacity", sizeText(p.Size), ""))
			if kind := strings.Join(nonEmpty(p.Media, p.Bus), ", "); kind != "" {
				spec = append(spec, statRow(t, ww, "Type", kind, ""))
			}
			spec = append(spec, statRow(t, ww, "Disks in this PC", fmt.Sprint(len(hw.Disks)), ""))
		}
	}

	var space []string
	for _, x := range l.Disks {
		if x.Total == 0 {
			continue
		}
		p := float64(x.Used()) / float64(x.Total) * 100
		space = append(space, meterRow(t, pw, x.Mount, p, true, loadTone(p), t.Muted.Render(sizeText(x.Free)+" free")))
	}
	if len(space) == 0 {
		space = []string{t.Muted.Render("No drives to show.")}
	}
	space = append(space, "", t.Subtle.Render("Storage Checker (7) shows what fills them."))
	ps := []livePanel{{title: "Activity", lines: act, wide: true}, {title: "Health", lines: health}, {title: "Space", lines: space}}
	if len(spec) > 0 {
		ps = append(ps, livePanel{title: "Specifications", lines: spec, wide: true})
	}
	return ps
}

// mainAdapter is the connection in use: up, with an address, real first.
func mainAdapter(as []core.NetAdapter) (core.NetAdapter, bool) {
	best, found := core.NetAdapter{}, false
	score := func(a core.NetAdapter) int {
		n := 0
		if a.Up {
			n += 4
		}
		if len(a.Gateways) > 0 {
			n += 2
		}
		if a.Kind != "Other" {
			n++
		}
		return n
	}
	for _, a := range as {
		if !found || score(a) > score(best) {
			best, found = a, true
		}
	}
	return best, found
}

func ipv4(ips []string) string {
	for _, ip := range ips {
		if strings.Count(ip, ".") == 3 {
			return ip
		}
	}
	if len(ips) > 0 {
		return ips[0]
	}
	return "—"
}

func first(ss []string) string {
	if len(ss) > 0 {
		return ss[0]
	}
	return "—"
}

func networkPanels(ctx Context, w int) []livePanel {
	t := ctx.Theme
	d := ctx.Data
	l := d.Live
	ww, pw := panelInner(w, true), panelInner(w, false)
	top := autoTop(20e6/8, d.Hist.Rx, d.Hist.Tx)
	traffic := []string{t.Body.Render("↓ "+mbits(l.Net.RxRate)+" down") + "   " + t.Body.Render("↑ "+mbits(l.Net.TxRate)+" up") +
		t.Subtle.Render("   scale "+mbits(top))}
	if !l.Warm {
		traffic[0] = t.Muted.Render("…")
	}
	traffic = append(traffic, t.Muted.Render("Download"))
	traffic = append(traffic, chartLines(t.Accent, d.Hist.Rx, ww, 3, top)...)
	traffic = append(traffic, t.Muted.Render("Upload"))
	traffic = append(traffic, chartLines(t.Accent, d.Hist.Tx, ww, 3, top)...)
	traffic = append(traffic, axisLine(t, ww))
	traffic = append(traffic, t.Subtle.Render(fmt.Sprintf("Since startup: %s down, %s up", sizeText(l.Net.RxTotal), sizeText(l.Net.TxTotal))))

	conn := hardwareState(ctx, pw)
	var others []string
	title := "Traffic"
	if conn == nil {
		a, ok := mainAdapter(d.Hardware.Adapters)
		switch {
		case !ok || !a.Up:
			conn = []string{t.Muted.Render("No network connection.")}
		default:
			title += " · " + a.Name
			kind := "Wired connection"
			if a.Kind == "Wi-Fi" {
				kind = "Wi-Fi"
			} else if a.Kind == "Other" {
				kind = "Connection"
			}
			conn = []string{t.Strong.Render(a.Name) + "  " + t.Muted.Render(kind),
				statRow(t, pw, "Link speed", linkText(a.LinkBps), ""),
				statRow(t, pw, "Local IP", ipv4(a.IPs), ""),
				statRow(t, pw, "Gateway", first(a.Gateways), ""),
				statRow(t, pw, "DNS", strings.Join(a.DNS, ", "), ""),
				statRow(t, pw, "MAC", maskMAC(a.MAC), "")}
			if len(a.DNS) == 0 {
				conn[4] = statRow(t, pw, "DNS", "—", "")
			}
			for _, o := range d.Hardware.Adapters {
				if o.Name == a.Name {
					continue
				}
				state := t.Subtle.Render("off")
				if o.Up {
					state = t.Muted.Render(ipv4(o.IPs))
				}
				others = append(others, components.Truncate(t.Body.Render(components.PadRight(components.Truncate(o.Name, 24), 24))+" "+state, pw))
			}
		}
	}
	if len(others) == 0 {
		others = []string{t.Muted.Render("No other adapters.")}
	}
	return []livePanel{{title: title, lines: traffic, wide: true}, {title: "Connection", lines: conn}, {title: "Other adapters", lines: others}}
}

func batteryPanels(ctx Context, w int) []livePanel {
	t := ctx.Theme
	d := ctx.Data
	b := d.Live.Battery
	ww, pw := panelInner(w, true), panelInner(w, false)
	state := "Running on battery."
	switch {
	case b.Plugged && b.Percent >= 99:
		state = "Plugged in, fully charged."
	case b.Charging || b.Plugged:
		state = "Plugged in and charging."
	}
	tone := theme.ToneOK
	if !b.Plugged && b.Percent <= 15 {
		tone = theme.ToneBad
	}
	left, leftNote := "—", "calculating"
	switch {
	case b.Plugged || b.Charging:
		leftNote = "plugged in"
	case b.Remaining > 0:
		left, leftNote = spanText(b.Remaining), "at this rate"
	}
	charge := []string{t.Accent.Bold(true).Render(fmt.Sprintf("%d%%", b.Percent)) + "  " + t.Muted.Render(state),
		meterBar(t, float64(b.Percent), pw, tone), "",
		statRow(t, pw, "Time left", left, leftNote)}

	health := hardwareState(ctx, pw)
	htitle := "Health"
	if health == nil {
		bd := d.Hardware.Battery
		if bd == nil {
			health = []string{t.Muted.Render("The battery doesn't report its wear.")}
		} else {
			if bd.Model != "" {
				htitle += " · " + bd.Model
			}
			if bd.Design > 0 && bd.Full > 0 {
				p := float64(bd.Full) / float64(bd.Design) * 100
				health = append(health, t.Accent.Bold(true).Render(fmt.Sprintf("%.0f%%", min(p, 100)))+t.Muted.Render(" of the original capacity"))
				health = append(health, statRow(t, pw, "Original capacity", fmt.Sprintf("%.1f Wh", float64(bd.Design)/1000), ""),
					statRow(t, pw, "Current capacity", fmt.Sprintf("%.1f Wh", float64(bd.Full)/1000), ""))
			}
			cycles := "the system doesn't report them"
			if bd.Cycles > 0 {
				cycles = fmt.Sprint(bd.Cycles)
			}
			health = append(health, statRow(t, pw, "Charge cycles", cycles, ""))
			if bd.Maker != "" {
				health = append(health, statRow(t, pw, "Manufacturer", bd.Maker, ""))
			}
		}
		health = append(health, "", t.Subtle.Render(components.Wrap("If the laptop stays plugged in most of the day, limiting the charge to 80% in the manufacturer's app extends battery life.", pw)))
	}
	level := chartLines(t.Accent, d.Hist.Battery, ww, 5, 100)
	level = append(level, axisLine(t, ww))
	return []livePanel{{title: "Charge", lines: charge}, {title: htitle, lines: health}, {title: "Charge level · this session", lines: level, wide: true}}
}

func healthPanels(ctx Context, w int) []livePanel {
	t := ctx.Theme
	d := ctx.Data
	l := d.Live
	ww, pw := panelInner(w, true), panelInner(w, false)
	windows := strings.HasPrefix(ctx.Platform, "windows")

	// Top: the verdict and the startup.
	var top []string
	var problems []core.DeviceProblem
	total := 0
	listed := map[string]bool{}
	if r := d.Drivers; r != nil {
		problems, total = r.Problems, len(r.Drivers)
		for _, dr := range r.Drivers {
			listed[dr.Name] = true
		}
		for _, p := range problems {
			if !listed[p.Device] {
				total++ // a device without a working driver isn't in the list
			}
		}
	}
	switch {
	case !d.DriversAvailable:
		top = append(top, t.Muted.Render("Devices and drivers can't be read on this system."))
	case d.Drivers == nil && d.DriversErr == "":
		top = append(top, t.Muted.Render("Checking the system…"))
	case d.Drivers == nil:
		top = append(top, t.Warning.Render("! Couldn't read the devices"), t.Muted.Render(components.Truncate(d.DriversErr, ww)))
	case len(problems) == 0:
		evs := 0
		if d.HealthReport != nil {
			evs = len(d.HealthReport.Events)
		}
		text := "No devices with errors. No system errors this week."
		if evs > 0 {
			text = fmt.Sprintf("No devices with errors. Below are %d kinds of system errors from this week.", evs)
		}
		top = append(top, t.Success.Render("✓ All good"), t.Muted.Render(components.Wrap(text, ww)))
	default:
		head := fmt.Sprintf("! %d devices with errors", len(problems))
		if len(problems) == 1 {
			head = "! 1 device with errors"
		}
		top = append(top, t.Warning.Render(head), t.Muted.Render(components.Truncate(problems[0].Device+": "+strings.TrimSuffix(problems[0].Problem, ".")+".", ww)))
	}
	top = append(top, "")
	boot := l.At.Add(-l.Uptime)
	bootNote := ""
	if windows && d.HealthReport != nil {
		bootNote = "normal startup"
		if d.HealthReport.FastStartup {
			bootNote = "fast startup on"
		}
	}
	top = append(top, statRow(t, ww, "Uptime", spanText(l.Uptime), "since the last startup"),
		statRow(t, ww, "Last startup", boot.Format("2 Jan 15:04"), bootNote))
	if d.Drivers != nil {
		note := "all working"
		if len(problems) > 0 {
			note = fmt.Sprintf("%d with errors", len(problems))
		}
		top = append(top, statRow(t, ww, "Devices", fmt.Sprint(total), note))
	}

	// Devices by kind.
	var devs []string
	if d.Drivers != nil {
		type cls struct {
			name   string
			n, bad int
		}
		by := map[string]*cls{}
		for _, dr := range d.Drivers.Drivers {
			c := core.DriverClassName(dr.Class)
			if by[c] == nil {
				by[c] = &cls{name: c}
			}
			by[c].n++
		}
		for _, p := range problems {
			c := core.DriverClassName(p.Class)
			if by[c] == nil {
				by[c] = &cls{name: c}
			}
			by[c].bad++
			if !listed[p.Device] {
				by[c].n++
			}
		}
		list := make([]*cls, 0, len(by))
		for _, c := range by {
			list = append(list, c)
		}
		sort.Slice(list, func(i, j int) bool {
			if list[i].bad != list[j].bad {
				return list[i].bad > list[j].bad
			}
			if list[i].n != list[j].n {
				return list[i].n > list[j].n
			}
			return list[i].name < list[j].name
		})
		nw := min(24, max(pw-24, 8))
		for _, c := range list[:min(len(list), 10)] {
			chip := t.Success.Render("OK")
			if c.bad > 0 {
				chip = t.Warning.Render(fmt.Sprintf("%d with warnings", c.bad))
			}
			devs = append(devs, components.Truncate(t.Body.Render(components.PadRight(components.Truncate(c.name, nw), nw))+" "+t.Muted.Render(fmt.Sprintf("%4d", c.n))+"  "+chip, pw))
		}
	}
	if len(devs) == 0 {
		devs = []string{t.Muted.Render("…")}
		if !d.DriversAvailable || d.DriversErr != "" {
			devs = []string{t.Muted.Render("Not available.")}
		}
	}

	// With errors, and the session's peak temperatures.
	var errs []string
	for _, p := range problems {
		errs = append(errs, components.Truncate(t.Warning.Render("! ")+t.Strong.Render(p.Device), pw))
		why := strings.TrimSuffix(p.Problem, ".")
		if p.Code == 43 && strings.Contains(strings.ToLower(p.Device), "usb") {
			why += ". It is usually a faulty cable or USB port: unplug it and plug it into another port"
		}
		for _, line := range strings.Split(components.Wrap(why+".", pw-2), "\n") {
			errs = append(errs, "  "+t.Muted.Render(line))
		}
	}
	if d.Drivers != nil && len(problems) == 0 {
		errs = append(errs, t.Success.Render("✓ No devices with errors"), t.Muted.Render("All drivers load correctly."))
	}
	if len(errs) > 0 {
		errs = append(errs, t.Subtle.Render("Driver Updater (3) lists every driver."))
	} else if d.DriversAvailable && d.DriversErr == "" {
		errs = []string{t.Muted.Render("…")}
	}
	peak := func(label string, c float64, at time.Time, never string) string {
		if c <= 0 {
			return statRow(t, pw, label, "—", never)
		}
		return statRow(t, pw, label, fmt.Sprintf("%.0f°C", c), "at "+at.Format("15:04"))
	}
	errs = append(errs, "", t.Title.Render("Peak temperatures this session"),
		peak("Processor", d.Peak.CPU, d.Peak.CPUAt, "not available"),
		peak("Graphics", d.Peak.GPU, d.Peak.GPUAt, "not available"))

	// The week's system errors.
	evTitle := "System errors"
	if windows {
		evTitle = "Windows warnings"
	}
	var evs []string
	switch h := d.HealthReport; {
	case d.HealthErr != "":
		evs = []string{t.Danger.Render(components.Truncate("Couldn't read the system's log: "+d.HealthErr, ww)), t.Subtle.Render("Press s to try again.")}
	case !d.DetailsAvailable:
		evs = []string{t.Muted.Render("The system's log can't be read here.")}
	case h == nil:
		evs = []string{t.Muted.Render("Reading the system's log…")}
	case h.EventsErr != "":
		evs = []string{t.Muted.Render(components.Wrap("Couldn't read the system's log: "+h.EventsErr, ww))}
	case len(h.Events) == 0:
		evs = []string{t.Muted.Render(fmt.Sprintf("No errors or critical warnings in the last %d days.", healthDays(ctx)))}
	default:
		for i, e := range h.Events {
			if i > 0 {
				evs = append(evs, "")
			}
			dot := t.Warning.Render("●")
			if e.Level == 1 {
				dot = t.Danger.Render("●")
			}
			when := e.Last.Format("2 Jan 15:04")
			msg := e.Message
			if msg == "" {
				msg = "System error"
			}
			evs = append(evs, dot+" "+components.Truncate(t.Strong.Render(msg), ww-2-len(when)-2)+"  "+t.Subtle.Render(when))
			src := strings.ReplaceAll(strings.TrimPrefix(e.Source, "Microsoft-Windows-"), "-", " ")
			if e.ID > 0 {
				src += fmt.Sprintf(" %d", e.ID)
			}
			if e.Count > 1 {
				src += fmt.Sprintf(", %d times this week", e.Count)
			}
			evs = append(evs, "  "+t.Muted.Render(components.Truncate(src, ww-2)))
		}
	}
	devTitle := "Devices"
	if d.Drivers != nil {
		devTitle = fmt.Sprintf("Devices · %d in total", total)
	}
	return []livePanel{
		{title: "Health", lines: top, wide: true},
		{title: devTitle, lines: devs}, {title: "With errors", lines: errs},
		{title: fmt.Sprintf("%s · last %d days", evTitle, healthDays(ctx)), lines: evs, wide: true},
	}
}

func (s *System) processesView(ctx Context, w, avail int) string {
	t := ctx.Theme
	l := ctx.Data.Live
	search := t.Muted.Render("/ search for a process")
	if s.searching || s.query != "" {
		cursor := ""
		if s.searching {
			cursor = t.Accent.Render("▏")
		}
		search = t.Accent.Render("/ ") + t.Strong.Render(s.query) + cursor
	}
	ps := s.sortedProcs(ctx)
	count := procCount(len(ps))
	if s.query != "" {
		count = fmt.Sprintf("%d of %d", len(ps), len(l.Procs))
	}
	head := components.Truncate(search+"   "+t.Subtle.Render(count+" · sorted by "+sortNames[s.procSort]), w)
	if s.query != "" && len(ps) == 0 {
		return head + "\n\n" + components.EmptyState{Title: fmt.Sprintf("Nothing matches %q", s.query), Message: "Try the program name or its file name."}.Render(t, w)
	}
	bh := max(avail-2, 3)
	// The same columns as procRows draws, inside the box.
	pid := ""
	nameW := max((w-4)-2-7-9-2, 8)
	if ctx.Advanced() {
		pid, nameW = components.PadRight("PID", 8), max(nameW-8, 8)
	}
	cols := t.Subtle.Render("  " + pid + components.PadRight("Name", nameW) + fmt.Sprintf(" %6s %8s", "CPU", "Memory"))
	body := cols + "\n" + strings.Join(s.procRows(ctx, w-4, bh-3), "\n")
	return head + "\n" + components.Box(t, "Processes", body, w, bh)
}

func procCount(n int) string {
	if n == 1 {
		return "1 process"
	}
	return fmt.Sprintf("%d processes", n)
}
