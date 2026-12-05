package screens

import (
	"fmt"
	"math"
	"runtime"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/components"
	"github.com/deepakraj1207/atlas/internal/tui/theme"
)

// Benchmark Testing: StellarHub's eight tabs. The full benchmark scores
// the computer; each part has its own test and tab; the network and stress
// tests run only when asked; the history keeps every run.

const (
	BenchOverview = iota
	BenchProcessor
	BenchGraphics
	BenchMemory
	BenchDisks
	BenchNetwork
	BenchStress
	BenchHistory
)

var benchTabs = []string{"Overview", "Processor", "Graphics", "Memory", "Disks", "Network", "Stress test", "History"}

// BenchScale is the score that fills a bar: StellarHub's SCALE.
const BenchScale = 2400

// BenchSizes are the disk test's file sizes offered, and StressMinutes the
// stress test's lengths.
var (
	BenchSizes    = []int{256, 1024, 4096}
	StressMinutes = []int{1, 5, 15, 30}
)

// Bench is one of Benchmark Testing's tabs.
type Bench struct {
	tab int
	off int
	// drive, size and minutes are the disk and stress tests' choices.
	drive, size, minutes int
	// cursor is the History tab's selection; metric its chart's part.
	cursor, metric int
}

// NewBench creates one of the tabs (BenchOverview … BenchHistory).
func NewBench(tab int) *Bench { return &Bench{tab: tab, size: 1, minutes: 1} }

// Tab is which tab this is.
func (b *Bench) Tab() int { return b.tab }

// SelfScrolling: each tab fits itself to the height.
func (b *Bench) SelfScrolling() bool { return true }

// StressRunning reports whether a stress test runs: the root keeps
// reading the temperature then.
func StressRunning(d DataView) bool {
	return d.BenchRun != nil && d.BenchRun.Req.Kind == core.BenchStress
}

// kind is the test this tab runs.
func (b *Bench) kind() core.BenchKind {
	switch b.tab {
	case BenchProcessor:
		return core.BenchCPU
	case BenchMemory:
		return core.BenchMemory
	case BenchDisks:
		return core.BenchDisk
	case BenchNetwork:
		return core.BenchNetwork
	case BenchStress:
		return core.BenchStress
	case BenchOverview:
		return core.BenchFull
	}
	return ""
}

// KindName is how a test is called.
func KindName(k core.BenchKind) string {
	switch k {
	case core.BenchFull:
		return "Full benchmark"
	case core.BenchCPU:
		return "Processor"
	case core.BenchMemory:
		return "Memory"
	case core.BenchDisk:
		return "Disk"
	case core.BenchNetwork:
		return "Network"
	case core.BenchStress:
		return "Stress test"
	}
	return string(k)
}

func (b *Bench) Update(msg tea.Msg, ctx Context) (Screen, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return b, nil
	}
	d := ctx.Data
	if !d.BenchAvailable {
		return b, nil
	}
	k := key.String()
	run := d.BenchRun
	switch k {
	case "x":
		if run != nil && !run.Cancelling {
			return b, send(CancelBenchMsg{})
		}
		return b, nil
	case "pgdown":
		b.off += max(ctx.Height()-6, 3)
		return b, nil
	case "pgup":
		b.off -= max(ctx.Height()-6, 3)
		return b, nil
	}
	switch b.tab {
	case BenchDisks:
		n := len(d.BenchDrives)
		switch k {
		case "up", "k":
			b.drive = max(b.drive-1, 0)
			return b, nil
		case "down", "j":
			b.drive = min(b.drive+1, max(n-1, 0))
			return b, nil
		case "s":
			if run == nil {
				b.size = (b.size + 1) % len(BenchSizes)
			}
			return b, nil
		}
	case BenchStress:
		switch k {
		case "up", "k":
			if run == nil {
				b.minutes = max(b.minutes-1, 0)
			}
			return b, nil
		case "down", "j":
			if run == nil {
				b.minutes = min(b.minutes+1, len(StressMinutes)-1)
			}
			return b, nil
		}
	case BenchHistory:
		runs := d.BenchHistory
		switch k {
		case "up", "k":
			b.cursor = max(b.cursor-1, 0)
			return b, nil
		case "down", "j":
			b.cursor = min(b.cursor+1, max(len(runs)-1, 0))
			return b, nil
		case "v":
			b.metric = (b.metric + 1) % len(historyMetrics)
			return b, nil
		case "d":
			if b.cursor < len(runs) {
				r := runs[b.cursor]
				return b, send(ShowActionPreviewMsg{Plan: DeleteRunPlan(ctx, r), Confirm: DeleteBenchRunMsg{ID: r.ID}})
			}
			return b, nil
		case "c":
			if len(runs) > 0 {
				return b, send(ShowActionPreviewMsg{Plan: ClearBenchPlan(len(runs)), Confirm: ClearBenchMsg{}})
			}
			return b, nil
		}
		return b, nil
	default:
		switch k {
		case "up", "k":
			b.off--
			return b, nil
		case "down", "j":
			b.off++
			return b, nil
		}
	}
	if k != "enter" || b.kind() == "" {
		return b, nil
	}
	if run != nil {
		return b, send(StatusMsg{Status: components.Status{Text: "Another test is running. Wait for it to finish or cancel it.", Kind: components.StatusWarning}})
	}
	req := core.BenchRequest{Kind: b.kind()}
	switch b.tab {
	case BenchOverview:
		return b, send(ShowActionPreviewMsg{Plan: FullBenchPlan(), Confirm: StartBenchMsg{Req: req}})
	case BenchDisks:
		dr, ok := b.chosenDrive(d)
		if !ok {
			return b, nil
		}
		req.Drive, req.SizeMB = dr.Path, BenchSizes[b.size]
		return b, send(ShowActionPreviewMsg{Plan: DiskBenchPlan(dr, req.SizeMB), Confirm: StartBenchMsg{Req: req}})
	case BenchNetwork:
		return b, send(ShowActionPreviewMsg{Plan: NetworkBenchPlan(), Confirm: StartBenchMsg{Req: req}})
	case BenchStress:
		req.Duration = time.Duration(StressMinutes[b.minutes]) * time.Minute
		_, known := cpuTempNow(d)
		return b, send(ShowActionPreviewMsg{Plan: StressBenchPlan(StressMinutes[b.minutes], known), Confirm: StartBenchMsg{Req: req}})
	}
	// the processor and memory tests change nothing: they start at once
	return b, send(StartBenchMsg{Req: req})
}

func (b *Bench) chosenDrive(d DataView) (core.BenchDrive, bool) {
	if len(d.BenchDrives) == 0 {
		return core.BenchDrive{}, false
	}
	b.drive = min(max(b.drive, 0), len(d.BenchDrives)-1)
	return d.BenchDrives[b.drive], true
}

func (b *Bench) Hints(ctx Context) []components.KeyHint {
	d := ctx.Data
	if !d.BenchAvailable {
		return nil
	}
	var h []components.KeyHint
	if d.BenchRun != nil {
		h = append(h, components.KeyHint{Key: "x", Desc: "cancel"})
	}
	switch b.tab {
	case BenchOverview:
		if d.BenchRun == nil {
			h = append(h, components.KeyHint{Key: "enter", Desc: "run full benchmark…"})
		}
	case BenchProcessor, BenchMemory:
		if d.BenchRun == nil {
			h = append(h, components.KeyHint{Key: "enter", Desc: "run test"})
		}
	case BenchDisks:
		h = append(h, components.KeyHint{Key: "↑/↓", Desc: "drive"}, components.KeyHint{Key: "s", Desc: "file size"})
		if d.BenchRun == nil {
			h = append(h, components.KeyHint{Key: "enter", Desc: "run test…"})
		}
	case BenchNetwork:
		if d.BenchRun == nil {
			h = append(h, components.KeyHint{Key: "enter", Desc: "start the test…"})
		}
	case BenchStress:
		if d.BenchRun == nil {
			h = append(h, components.KeyHint{Key: "↑/↓", Desc: "duration"}, components.KeyHint{Key: "enter", Desc: "start…"})
		}
	case BenchHistory:
		if len(d.BenchHistory) > 0 {
			h = append(h, components.KeyHint{Key: "↑/↓", Desc: "choose"}, components.KeyHint{Key: "v", Desc: "chart"},
				components.KeyHint{Key: "d", Desc: "delete…"}, components.KeyHint{Key: "c", Desc: "clear all…"})
		}
	}
	return h
}

func (b *Bench) subtitle() string {
	switch b.tab {
	case BenchOverview:
		return "A score for this PC, and what it means"
	case BenchProcessor:
		return "Single-thread and multi-thread speed"
	case BenchGraphics:
		return "Two scenes rendered at 1920 × 1080"
	case BenchMemory:
		return "Bandwidth and latency"
	case BenchDisks:
		return "Sequential and random speed, like CrystalDiskMark"
	case BenchNetwork:
		return "Latency, download and upload"
	case BenchStress:
		return "Full load for a set time, watching heat and clocks"
	}
	return "Results are saved on this PC"
}

func (b *Bench) View(ctx Context) string {
	w := ctx.Width()
	t := ctx.Theme
	head := pageHead(ctx, benchTabs[b.tab], b.subtitle(), w) + "\n\n"
	avail := max(ctx.Height()-strings.Count(head, "\n"), 3)
	d := ctx.Data
	if !d.BenchAvailable {
		return head + components.ErrorState{Title: "Benchmarks are unavailable", Summary: "ATLAS has no data folder to keep results in."}.Render(t, w)
	}
	var lines []string
	switch b.tab {
	case BenchOverview:
		lines = b.overviewLines(ctx, w)
	case BenchProcessor:
		lines = b.cpuLines(ctx, w)
	case BenchGraphics:
		lines = graphicsLines(ctx, w)
	case BenchMemory:
		lines = b.memoryLines(ctx, w)
	case BenchDisks:
		lines = b.diskLines(ctx, w)
	case BenchNetwork:
		lines = b.networkLines(ctx, w)
	case BenchStress:
		lines = b.stressLines(ctx, w)
	case BenchHistory:
		lines = b.historyLines(ctx, w, avail)
	}
	return head + scrollLines(t, lines, avail, &b.off)
}

// --- shared pieces ---------------------------------------------------------------

func box(t theme.Theme, title string, lines []string, w int) []string {
	body := strings.Join(lines, "\n")
	return strings.Split(components.Box(t, title, body, w, strings.Count(body, "\n")+3), "\n")
}

func wrapLines(text string, w int) []string { return strings.Split(components.Wrap(text, w), "\n") }

// bullet wraps "• text" with the following lines indented under the text.
func bullet(text string, w int) []string {
	ls := wrapLines(text, max(w-2, 10))
	for i := range ls {
		if i == 0 {
			ls[i] = "• " + ls[i]
		} else {
			ls[i] = "  " + ls[i]
		}
	}
	return ls
}

func fmtV(v float64) string {
	switch {
	case v >= 100:
		return grouped(int64(v + .5))
	case v >= 10:
		return fmt.Sprintf("%.1f", v)
	}
	return fmt.Sprintf("%.2f", v)
}

func points(n int) string {
	if n <= 0 {
		return "—"
	}
	return grouped(int64(n))
}

func benchDate(t time.Time) string { return t.Local().Format("2 Jan 2006, 15:04") }

func lastRunLine(t theme.Theme, r core.BenchRun, w int) string {
	s := "Last run: " + benchDate(r.At)
	if r.Kind == core.BenchFull {
		s += " (part of a full benchmark)"
	}
	return t.Subtle.Render(components.Truncate(s, w))
}

// latestWith is the newest run that measured part ("cpu", "memory",
// "disk", "network", "stress").
func latestWith(runs []core.BenchRun, part string) (core.BenchRun, bool) {
	for _, r := range runs {
		switch {
		case part == "cpu" && r.CPU != nil, part == "memory" && r.Memory != nil, part == "disk" && r.Disk != nil,
			part == "network" && r.Network != nil, part == "stress" && r.Stress != nil:
			return r, true
		}
	}
	return core.BenchRun{}, false
}

// fullRuns are the full benchmarks, newest first.
func fullRuns(runs []core.BenchRun) []core.BenchRun {
	var out []core.BenchRun
	for _, r := range runs {
		if r.Kind == core.BenchFull && r.Score > 0 {
			out = append(out, r)
		}
	}
	return out
}

func scoreBar(t theme.Theme, score int, w int, warn bool) string {
	tone := theme.ToneOK
	if warn {
		tone = theme.ToneWarn
	}
	if score <= 0 {
		tone = theme.ToneNeutral
	}
	return meterBar(t, float64(score)/BenchScale*100, w, tone)
}

// runningLines show the running test, when it is this tab's.
func runningLines(ctx Context, w int, kind core.BenchKind) []string {
	t := ctx.Theme
	run := ctx.Data.BenchRun
	if run == nil {
		return nil
	}
	if run.Req.Kind != kind {
		return []string{t.Muted.Render(components.Truncate("Running: "+KindName(run.Req.Kind)+". Its tab shows the progress; x cancels it.", w)), ""}
	}
	p := run.Progress
	iw := w - 4
	title := p.Title
	if title == "" {
		title = "Starting…"
	}
	if run.Cancelling {
		title = "Cancelling…"
	}
	pct := min(max(p.Frac, 0), 1) * 100
	lines := []string{
		t.Strong.Render(components.Truncate(title, iw)),
		meterBar(t, pct, max(iw-6, 4), theme.ToneBusy) + t.Muted.Render(fmt.Sprintf(" %3.0f%%", pct)),
	}
	if p.Rate > 0 {
		lines = append(lines, t.Accent.Render(fmtV(p.Rate)+" "+p.Unit)+t.Subtle.Render("  "+spanSeconds(ctx.Now.Sub(run.Started))))
	} else {
		lines = append(lines, t.Subtle.Render(spanSeconds(ctx.Now.Sub(run.Started))))
	}
	if len(run.Rates) > 1 && kind != core.BenchStress {
		lines = append(lines, chartLines(t.Accent, run.Rates, iw, 3, autoTop(1, run.Rates))...)
	}
	return append(box(t, "Measuring…", lines, w), "")
}

func errLine(ctx Context, kind core.BenchKind, w int) []string {
	d := ctx.Data
	if d.BenchErr == "" || d.BenchErrKind != kind {
		return nil
	}
	return []string{ctx.Theme.Warning.Render(components.Truncate("! The test stopped: "+d.BenchErr, w)), ""}
}

// --- Overview -------------------------------------------------------------------

// TierSentence is StellarHub's reading of an overall score.
func TierSentence(score int) string {
	switch {
	case score >= 1700:
		return "A top-tier PC: it handles anything you throw at it."
	case score >= 1200:
		return "A high-end PC, great for gaming and creative work."
	case score >= 800:
		return "A solid PC for everyday use and most games."
	case score >= 450:
		return "A modest PC: fine for browsing, office work and light games."
	}
	return "An entry-level PC: heavy apps and games will feel slow."
}

// singleModule reports one memory module with a free slot.
func singleModule(d DataView) bool {
	hw := d.Hardware
	return hw != nil && len(hw.Memory) == 1 && hw.MemorySlots > 1
}

// Reading is StellarHub's plain-language reading of a full run: the tier,
// the bottleneck, and the change since prev (nil for none).
func Reading(r core.BenchRun, prev *core.BenchRun, oneModule bool) []string {
	out := []string{TierSentence(r.Score)}
	s := r.Scores
	if len(s) >= 3 {
		low := ""
		for _, k := range []string{"cpu", "disk", "memory"} { // StellarHub's order of weights
			if v, ok := s[k]; ok && (low == "" || v <= s[low]) {
				low = k
			}
		}
		if float64(s[low]) < float64(r.Score)*.72 {
			switch low {
			case "memory":
				if oneModule {
					out = append(out, "Memory is the bottleneck: a single module works in single channel. A second, identical module would roughly double its speed.")
				} else {
					out = append(out, "Memory is the bottleneck: it is slower than the rest of the PC.")
				}
			case "disk":
				out = append(out, "The disk is the bottleneck: apps and games load slower than the rest of the PC allows.")
			default:
				out = append(out, "The processor is the bottleneck: heavy apps and games are limited by it.")
			}
		} else {
			out = append(out, "Well balanced: no component holds the others back.")
		}
	}
	if prev != nil && prev.Score > 0 {
		d := int(math.Round(float64(r.Score-prev.Score) / float64(prev.Score) * 100))
		when := prev.At.Local().Format("2 Jan")
		switch {
		case d > -3 && d < 3:
			out = append(out, fmt.Sprintf("Same result as the previous run (%s), within normal variation.", when))
		case d > 0:
			out = append(out, fmt.Sprintf("%d%% faster than the previous run (%s).", d, when))
		default:
			out = append(out, fmt.Sprintf("%d%% slower than the previous run (%s). Heat, background apps or the power mode can explain it.", -d, when))
		}
	}
	return out
}

func (b *Bench) overviewLines(ctx Context, w int) []string {
	t, d := ctx.Theme, ctx.Data
	var lines []string
	lines = append(lines, runningLines(ctx, w, core.BenchFull)...)
	lines = append(lines, errLine(ctx, core.BenchFull, w)...)
	full := fullRuns(d.BenchHistory)
	var score []string
	iw := w - 4
	if len(full) > 0 {
		r := full[0]
		score = append(score, t.Strong.Render(grouped(int64(r.Score))+" points")+"  "+t.Accent.Render(core.BenchTier(r.Score)),
			scoreBar(t, r.Score, iw, false),
			t.Subtle.Render(components.Truncate("points, 1,000 = a mid-range PC · "+benchDate(r.At), iw)))
	} else if d.BenchLoaded {
		score = append(score, t.Strong.Render("—")+"  "+t.Muted.Render("Not measured yet"),
			t.Subtle.Render("Get a score for your PC in about a minute."))
	} else {
		score = append(score, t.Muted.Render("Reading the results…"))
	}
	lines = append(lines, box(t, "This PC", score, w)...)
	// the parts, each from its newest result
	var comps []string
	ref := 0
	if len(full) > 0 {
		ref = full[0].Score
	}
	for _, c := range []struct{ id, name string }{{"cpu", "Processor"}, {"gpu", "Graphics"}, {"memory", "Memory"}, {"disk", "Disk"}} {
		v, sub := 0, componentName(ctx, c.id)
		if r, ok := latestWith(d.BenchHistory, c.id); ok {
			switch c.id {
			case "cpu":
				v = r.CPU.Score
			case "memory":
				v = r.Memory.Score
			case "disk":
				v = r.Disk.Score
				if sub == "" {
					sub = "Drive " + r.Disk.Drive
				}
			}
		}
		if c.id == "gpu" {
			sub = "Not measured in a terminal"
		} else if sub == "" {
			sub = "Not measured yet"
		}
		lw := 11
		bw := max(min(iw-lw-20, 30), 6)
		val := t.Subtle.Render("—")
		if v > 0 {
			val = t.Strong.Render(points(v)) + " " + t.Muted.Render(core.BenchTier(v))
		}
		comps = append(comps, components.Truncate(t.Muted.Render(components.PadRight(c.name, lw))+scoreBar(t, v, bw, ref > 0 && float64(v) < float64(ref)*.72)+" "+val, iw))
		comps = append(comps, t.Subtle.Render(components.Truncate(strings.Repeat(" ", lw)+sub, iw)))
	}
	lines = append(lines, box(t, "Components", comps, w)...)
	var read []string
	if len(full) > 0 {
		var prev *core.BenchRun
		if len(full) > 1 {
			prev = &full[1]
		}
		for _, s := range Reading(full[0], prev, singleModule(d)) {
			read = append(read, bullet(s, iw)...)
		}
	} else {
		read = append(read, wrapLines("The full benchmark measures the processor, memory and disk one after another, then gives your PC a score and explains it in plain words.", iw)...)
		read = append(read, wrapLines("Nothing changes on your PC. The disk test writes a temporary file and deletes it.", iw)...)
	}
	read = append(read, t.Subtle.Render(components.Truncate("The graphics card can't be measured in a terminal, so the score leaves it out.", iw)))
	lines = append(lines, box(t, "What it means", read, w)...)
	if d.BenchRun == nil {
		lines = append(lines, t.Muted.Render(components.Truncate("Press Enter to run the full benchmark. About a minute. Close heavy apps first.", w)))
	}
	return lines
}

// componentName is the part's name from the live readings, if known.
func componentName(ctx Context, id string) string {
	d := ctx.Data
	s := d.Live
	switch id {
	case "cpu":
		if s != nil && s.CPU.Name != "" {
			return s.CPU.Name
		}
	case "memory":
		if s != nil && s.Mem.Total > 0 {
			name := gbText(s.Mem.Total)
			if hw := d.Hardware; hw != nil && len(hw.Memory) > 0 {
				name += fmt.Sprintf(" · %d of %d slots", len(hw.Memory), hw.MemorySlots)
			}
			return name
		}
	case "disk":
		if hw := d.Hardware; hw != nil && len(hw.Disks) > 0 {
			return hw.Disks[0].Name
		}
	}
	return ""
}

// --- Processor ------------------------------------------------------------------

// coreLabels are StellarHub's: P1… and E1… on hybrid processors, 1… otherwise.
func coreLabels(pc []core.CPUCore) []string {
	top := 0
	for _, c := range pc {
		top = max(top, c.Eff)
	}
	hybrid := false
	for _, c := range pc {
		if c.Eff != top {
			hybrid = true
		}
	}
	out := make([]string, len(pc))
	p, e := 0, 0
	for i, c := range pc {
		switch {
		case !hybrid:
			p++
			out[i] = fmt.Sprint(p)
		case c.Eff == top:
			p++
			out[i] = fmt.Sprintf("P%d", p)
		default:
			e++
			out[i] = fmt.Sprintf("E%d", e)
		}
	}
	return out
}

func idleLines(t theme.Theme, title, text, dur string, w int) []string {
	lines := []string{t.Strong.Render(title)}
	lines = append(lines, wrapLines(text, w-4)...)
	lines = append(lines, t.Subtle.Render(dur))
	return box(t, "How it is measured", lines, w)
}

func (b *Bench) cpuLines(ctx Context, w int) []string {
	t, d := ctx.Theme, ctx.Data
	iw := w - 4
	lines := runningLines(ctx, w, core.BenchCPU)
	if run := d.BenchRun; run != nil && run.Req.Kind == core.BenchCPU {
		lines = append(lines, kernelSteps(t, run.Progress.Done, iw, w)...)
		if pt := run.Progress.PerThread; len(pt) > 0 {
			lines = append(lines, box(t, "All threads", threadBars(t, pt, iw), w)...)
		} else {
			lines = append(lines, t.Subtle.Render("Each thread shows up here once all of them run at once."))
		}
		return lines
	}
	lines = append(lines, errLine(ctx, core.BenchCPU, w)...)
	r, ok := latestWith(d.BenchHistory, "cpu")
	if !ok {
		return append(lines, idleLines(t, "Single-thread and multi-thread speed",
			"Hashing (SHA-256, BLAKE2b) and compression (zlib) run first on one thread, then on every thread at once, each pinned to its own core. You also see how much each core delivers.",
			"About 15 seconds", w)...)
	}
	c := r.CPU
	res := []string{
		t.Strong.Render(points(c.Score)+" points") + "  " + t.Accent.Render(core.BenchTier(c.Score)),
		statRow(t, iw, "Single-thread", points(c.ScoreSingle), "points"),
		statRow(t, iw, "Multi-thread", points(c.ScoreMulti), "points"),
		statRow(t, iw, "Scaling", fmt.Sprintf("%.1f×", c.Scaling), fmt.Sprintf("%d threads vs one", c.Threads)),
		"",
		t.Muted.Render(components.PadRight("Test", 22) + components.PadRight("One thread", 14) + "All threads"),
	}
	for _, k := range core.BenchKernels {
		res = append(res, components.Truncate(components.PadRight(core.BenchKernelName(k), 22)+
			t.Strong.Render(components.PadRight(fmtV(c.Single[k])+" MB/s", 14))+t.Strong.Render(fmtV(c.Multi[k])+" MB/s"), iw))
	}
	res = append(res, "", lastRunLine(t, r, iw))
	lines = append(lines, box(t, "Your results", res, w)...)
	lines = append(lines, box(t, "What each core delivered", coreBars(t, c.PerCore, iw), w)...)
	return lines
}

// kernelSteps shows each kernel's figure as the test goes.
func kernelSteps(t theme.Theme, done map[string]float64, iw, w int) []string {
	var rows []string
	for _, ph := range []struct{ key, name string }{{"single", "One thread"}, {"multi", "All threads"}} {
		row := t.Muted.Render(components.PadRight(ph.name, 12))
		for _, k := range core.BenchKernels {
			v, ok := done[ph.key+" "+k]
			val := "—"
			if ok {
				val = fmtV(v)
			}
			row += components.PadRight(shortKernel(k)+" "+val, 16)
		}
		rows = append(rows, components.Truncate(row, iw))
	}
	return box(t, "Steps", rows, w)
}

func shortKernel(k string) string {
	switch k {
	case "zlib_c":
		return "zlib c"
	case "zlib_d":
		return "zlib d"
	}
	return core.BenchKernelName(k)
}

// threadBars are the live per-thread rates.
func threadBars(t theme.Theme, per []float64, iw int) []string {
	return strings.Split(coreGrid(t, scaled(per), iw, max(1, min(4, (len(per)+15)/16))), "\n")
}

func scaled(v []float64) []float64 {
	top := 0.0
	for _, x := range v {
		top = max(top, x)
	}
	out := make([]float64, len(v))
	for i, x := range v {
		if top > 0 {
			out[i] = x / top * 100
		}
	}
	return out
}

// coreBars is "P1 ████████ 1.0×" for each core.
func coreBars(t theme.Theme, pc []core.CPUCore, iw int) []string {
	if len(pc) == 0 {
		return []string{t.Subtle.Render("Not measured.")}
	}
	labels := coreLabels(pc)
	top := 0.0
	for _, c := range pc {
		top = max(top, c.Rel)
	}
	cols := 1
	if iw >= 70 {
		cols = 2
	}
	cw := (iw - (cols - 1)) / cols
	bw := max(cw-14, 4)
	var cells []string
	for i, c := range pc {
		tone := theme.ToneOK
		if strings.HasPrefix(labels[i], "E") {
			tone = theme.ToneNeutral
		}
		cells = append(cells, components.PadRight(t.Muted.Render(components.PadRight(labels[i], 4))+meterBar(t, c.Rel/max(top, 1e-9)*100, bw, tone)+" "+t.Strong.Render(fmt.Sprintf("%.1f×", c.Rel)), cw))
	}
	var out []string
	for i := 0; i < len(cells); i += cols {
		out = append(out, strings.Join(cells[i:min(i+cols, len(cells))], " "))
	}
	return append(out, t.Subtle.Render(components.Truncate("Each core against one thread running alone.", iw)))
}

// --- Graphics -------------------------------------------------------------------

func graphicsLines(ctx Context, w int) []string {
	t := ctx.Theme
	iw := w - 4
	var lines []string
	if s := ctx.Data.Live; s != nil && len(s.GPUs) > 0 {
		var gs []string
		for _, g := range s.GPUs {
			gs = append(gs, components.Truncate(t.Strong.Render(g.Name)+t.Subtle.Render("  "+gbText(g.VRAMTotal)+" of video memory"), iw))
		}
		lines = append(lines, box(t, "Graphics card", gs, w)...)
	}
	text := []string{t.Strong.Render("Not measured in a terminal")}
	text = append(text, wrapLines("StellarHub renders two scenes at 1920 × 1080 with the graphics card: a raymarched nebula stresses shaders and fill rate; an asteroid field with millions of triangles stresses geometry. The score comes from the sustained frame rate.", iw)...)
	text = append(text, "")
	text = append(text, wrapLines("A terminal can't draw 3D scenes, so ATLAS can't run this test. The full benchmark's score leaves the graphics card out and shares its weight among the other parts. Live Monitor's Graphics tab shows how busy the card is.", iw)...)
	return append(lines, box(t, "How it is measured", text, w)...)
}

// --- Memory ---------------------------------------------------------------------

func (b *Bench) memoryLines(ctx Context, w int) []string {
	t, d := ctx.Theme, ctx.Data
	iw := w - 4
	lines := runningLines(ctx, w, core.BenchMemory)
	if run := d.BenchRun; run != nil && run.Req.Kind == core.BenchMemory {
		var row []string
		for _, k := range []string{"copy", "read", "write", "latency"} {
			v, ok := run.Progress.Done[k]
			val := "—"
			if ok {
				unit := " GB/s"
				if k == "latency" {
					unit = " ns"
				}
				val = fmtV(v) + unit
			}
			row = append(row, statRow(t, iw, memName(k), val, ""))
		}
		return append(lines, box(t, "Steps", row, w)...)
	}
	lines = append(lines, errLine(ctx, core.BenchMemory, w)...)
	r, ok := latestWith(d.BenchHistory, "memory")
	if !ok {
		return append(lines, idleLines(t, "Bandwidth and latency",
			"Copy, read and write use buffers far larger than the processor caches, on several threads. Latency follows a random chain of addresses, so every step waits for the memory.",
			"A few seconds", w)...)
	}
	m := r.Memory
	res := []string{
		t.Strong.Render(points(m.Score)+" points") + "  " + t.Accent.Render(core.BenchTier(m.Score)),
		statRow(t, iw, "Read", fmtV(m.Read)+" GB/s", ""),
		statRow(t, iw, "Write", fmtV(m.Write)+" GB/s", ""),
		statRow(t, iw, "Copy", fmtV(m.Copy)+" GB/s", ""),
		statRow(t, iw, "Latency", fmtV(m.Latency)+" ns", "lower is better"),
		"", lastRunLine(t, r, iw),
	}
	lines = append(lines, box(t, "Your results", res, w)...)
	// the mark in the middle of each bar is a mid-range PC
	ref := map[string]float64{"copy": 24, "read": 52, "write": 31}
	var bars []string
	bw := max(min(iw-24, 40), 8)
	for _, k := range []string{"copy", "read", "write"} {
		v := map[string]float64{"copy": m.Copy, "read": m.Read, "write": m.Write}[k]
		bars = append(bars, components.Truncate(t.Muted.Render(components.PadRight(memName(k), 8))+markedBar(t, v/(ref[k]*2), bw)+" "+t.Strong.Render(fmtV(v)+" GB/s"), iw))
	}
	bars = append(bars, t.Subtle.Render(components.Truncate("│ marks a mid-range PC", iw)))
	lines = append(lines, box(t, "Compared with a mid-range PC", bars, w)...)
	if singleModule(d) {
		lines = append(lines, wrapLines("Your PC has one memory module and a free slot. A second, identical module enables dual channel and roughly doubles the bandwidth.", w)...)
	}
	return lines
}

func memName(k string) string {
	switch k {
	case "copy":
		return "Copy"
	case "read":
		return "Read"
	case "write":
		return "Write"
	}
	return "Latency"
}

// markedBar is a bar w wide filled to frac, with a mark in the middle.
func markedBar(t theme.Theme, frac float64, w int) string {
	frac = min(max(frac, 0), 1)
	fill := int(frac*float64(w) + .5)
	mid := w / 2
	var sb strings.Builder
	for i := range w {
		switch {
		case i == mid:
			sb.WriteString(t.Strong.Render("│"))
		case i < fill:
			sb.WriteString(t.Success.Render("█"))
		default:
			sb.WriteString(t.Subtle.Render("░"))
		}
	}
	return sb.String()
}

// --- Disks ----------------------------------------------------------------------

// DiskTestNames are StellarHub's: a code and what it means.
var DiskTestNames = map[string][2]string{
	"seq_q8":  {"SEQ1M Q8T1", "Sequential, 8 requests in flight"},
	"seq_q1":  {"SEQ1M Q1T1", "Sequential, one at a time"},
	"rnd_q32": {"RND4K Q32T1", "Random 4 KB, 32 in flight"},
	"rnd_q1":  {"RND4K Q1T1", "Random 4 KB, one at a time"},
}

func sizeName(mb int) string {
	if mb >= 1024 {
		return fmt.Sprintf("%d GB", mb/1024)
	}
	return fmt.Sprintf("%d MB", mb)
}

func driveText(dr core.BenchDrive) string {
	s := dr.Path
	switch {
	case strings.HasPrefix(dr.Path, "/") && dr.Label != "":
		s = dr.Label + " (" + dr.Path + ")" // a folder on Linux
	case dr.Label != "":
		s += " " + dr.Label
	}
	return s + ", " + sizeText(dr.Free) + " free"
}

func (b *Bench) diskLines(ctx Context, w int) []string {
	t, d := ctx.Theme, ctx.Data
	iw := w - 4
	var lines []string
	// the choices
	var opts []string
	if d.BenchDrives == nil {
		opts = append(opts, t.Muted.Render("Reading the drives…"))
	} else if len(d.BenchDrives) == 0 {
		opts = append(opts, t.Warning.Render("No drive the test can write on was found."))
	}
	b.chosenDrive(d)
	for i, dr := range d.BenchDrives {
		mark, st := "  ", t.Body
		if i == b.drive {
			mark, st = "› ", t.Selected
		}
		opts = append(opts, st.Render(components.Truncate(mark+driveText(dr), iw)))
	}
	var sz []string
	for i, s := range BenchSizes {
		if i == b.size {
			sz = append(sz, t.ButtonOn.Render(sizeName(s)))
		} else {
			sz = append(sz, t.Button.Render(sizeName(s)))
		}
	}
	opts = append(opts, "", t.Muted.Render("Test file ")+strings.Join(sz, " "))
	lines = append(lines, box(t, "Drive", opts, w)...)
	lines = append(lines, runningLines(ctx, w, core.BenchDisk)...)
	lines = append(lines, errLine(ctx, core.BenchDisk, w)...)
	if run := d.BenchRun; run != nil && run.Req.Kind == core.BenchDisk {
		return append(lines, diskGrid(t, nil, run.Progress.Done, iw, w)...)
	}
	r, ok := latestWith(d.BenchHistory, "disk")
	if !ok {
		lines = append(lines, diskGrid(t, nil, nil, iw, w)...)
		lines = append(lines, wrapLines("Pick a drive and a file size, then run the test. Bigger files are less flattered by the drive cache.", w)...)
	} else {
		dk := r.Disk
		q1 := dk.Tests["rnd_q1"]
		res := []string{
			t.Strong.Render(points(dk.Score)+" points") + "  " + t.Accent.Render(core.BenchTier(dk.Score)),
			statRow(t, iw, "Drive", dk.Drive, sizeName(dk.SizeMB)+" test file"),
			statRow(t, iw, "Access time", fmtV(q1.ReadLat)+" µs", "one random read, lower is better"),
		}
		lines = append(lines, box(t, "Your results", res, w)...)
		lines = append(lines, diskGrid(t, dk.Tests, nil, iw, w)...)
		lines = append(lines, lastRunLine(t, r, w))
	}
	lines = append(lines, "")
	return append(lines, box(t, "How it is measured", wrapLines(diskHow(), iw), w)...)
}

func diskHow() string {
	cache := "the system's cache"
	if runtime.GOOS == "windows" {
		cache = "the Windows cache"
	}
	return "Like CrystalDiskMark: a temporary file on the chosen drive, read and written without " + cache + ". It is deleted when the test ends, also if you cancel."
}

// diskGrid is StellarHub's table: each pattern's read and write, with IOPS
// for random tests and the time of one request for one at a time.
func diskGrid(t theme.Theme, tests map[string]core.DiskTest, live map[string]float64, iw, w int) []string {
	nw := 13
	cw := max((iw-nw)/2, 14)
	bw := max(min(cw-24, 16), 3)
	rows := []string{t.Muted.Render(components.PadRight("", nw) + components.PadRight("Read", cw) + "Write")}
	for _, dt := range core.BenchDiskTests {
		name := DiskTestNames[dt.Key]
		cell := func(write bool) string {
			kind := "read"
			if write {
				kind = "write"
			}
			var v float64
			var ok bool
			extra := ""
			if tests != nil {
				r, have := tests[dt.Key]
				ok = have
				v = r.Read
				iops, lat := r.ReadIOPS, r.ReadLat
				if write {
					v, iops, lat = r.Write, r.WriteIOPS, r.WriteLat
				}
				switch { // StellarHub's: operations a second first
				case iops > 0:
					extra = grouped(int64(iops)) + " IOPS"
				case lat > 0:
					extra = fmtV(lat) + " µs"
				}
			} else if live != nil {
				v, ok = live[dt.Key+" "+kind]
			}
			val := "—"
			frac := 0.0
			if ok {
				val = fmtV(v) + " MB/s"
				frac = math.Log10(1+v) / math.Log10(7001)
			}
			c := meterBar(t, frac*100, bw, theme.ToneOK) + " " + t.Strong.Render(val)
			if extra != "" {
				c += " " + t.Subtle.Render(extra)
			}
			return components.PadRight(c, cw)
		}
		rows = append(rows, components.Truncate(t.Strong.Render(components.PadRight(name[0], nw))+cell(false)+cell(true), iw))
		rows = append(rows, t.Subtle.Render(components.Truncate(name[1], iw)))
	}
	return box(t, "Speed", rows, w)
}

// --- Network --------------------------------------------------------------------

// NetVerdicts are StellarHub's readings of a speed test.
func NetVerdicts(n core.NetBench) []string {
	v := "Slow: streaming and downloads will struggle."
	switch {
	case n.Down >= 500:
		v = "Very fast: 4K streaming, big downloads and video calls at once."
	case n.Down >= 100:
		v = "Fast: comfortable for streaming, gaming and video calls."
	case n.Down >= 25:
		v = "Enough for HD streaming and video calls, slower with big downloads."
	}
	lv := "High latency: online games and calls may feel delayed."
	switch {
	case n.Latency < 20:
		lv = "Low latency: great for online gaming and calls."
	case n.Latency < 50:
		lv = "Normal latency: fine for online gaming."
	}
	where := n.Host
	if n.Server != "" {
		where = "Cloudflare server in " + n.Server
	}
	return []string{v, lv, fmt.Sprintf("%s. Data used: %s MB.", where, grouped(int64(n.DownMB+n.UpMB)))}
}

func (b *Bench) networkLines(ctx Context, w int) []string {
	t, d := ctx.Theme, ctx.Data
	iw := w - 4
	lines := runningLines(ctx, w, core.BenchNetwork)
	tiles := func(n *core.NetBench, live map[string]float64) []string {
		val := func(k string, v float64, unit string) string {
			if n == nil {
				x, ok := live[k]
				if !ok {
					return "—"
				}
				v = x
			}
			return fmtV(v) + " " + unit
		}
		var nb core.NetBench
		if n != nil {
			nb = *n
		}
		rows := []string{
			statRow(t, iw, "Latency", val("latency", nb.Latency, "ms"), ""),
			statRow(t, iw, "Jitter", val("jitter", nb.Jitter, "ms"), ""),
			statRow(t, iw, "Download", val("down", nb.Down, "Mbps"), ""),
			statRow(t, iw, "Upload", val("up", nb.Up, "Mbps"), ""),
		}
		// StellarHub's logarithmic scale up to 2,000 Mbps
		pos := func(v float64) float64 { return min(max(math.Log10(max(1, v))/math.Log10(2000), 0), 1) * 100 }
		bw := max(min(iw-26, 50), 8)
		for _, k := range []struct{ key, name string }{{"down", "Download"}, {"up", "Upload"}} {
			v := live[k.key]
			if n != nil {
				v = map[string]float64{"down": nb.Down, "up": nb.Up}[k.key]
			}
			rows = append(rows, components.Truncate(t.Muted.Render(components.PadRight(k.name, 10))+meterBar(t, pos(v), bw, theme.ToneOK), iw))
		}
		rows = append(rows, t.Subtle.Render(components.Truncate(strings.Repeat(" ", 10)+"1 · 10 · 100 · 1,000 Mbps, logarithmic scale", iw)))
		return rows
	}
	if run := d.BenchRun; run != nil && run.Req.Kind == core.BenchNetwork {
		return append(lines, box(t, "Speed", tiles(nil, run.Progress.Done), w)...)
	}
	lines = append(lines, errLine(ctx, core.BenchNetwork, w)...)
	if r, ok := latestWith(d.BenchHistory, "network"); ok {
		res := tiles(r.Network, nil)
		res = append(res, "")
		for _, v := range NetVerdicts(*r.Network) {
			res = append(res, bullet(v, iw)...)
		}
		res = append(res, lastRunLine(t, r, iw))
		lines = append(lines, box(t, "Your results", res, w)...)
	} else {
		lines = append(lines, box(t, "Latency, download and upload", append(wrapLines("Nothing runs until you press Enter. It measures your connection to the nearest Cloudflare server.", iw), t.Subtle.Render("About 20 seconds")), w)...)
	}
	return append(lines, box(t, "Who measures it", wrapLines("The test uses speed.cloudflare.com, Cloudflare's public speed test. It only starts when you press the button, and uses up to about 600 MB of data on very fast connections.", iw), w)...)
}

// --- Stress test ----------------------------------------------------------------

func cpuTempNow(d DataView) (float64, bool) {
	if d.Live == nil {
		return 0, false
	}
	return CPUTemp(d.Live.Temps)
}

// StressVerdict is StellarHub's reading of a stress test, and its tone.
func StressVerdict(s core.StressBench) (string, theme.Tone) {
	switch {
	case s.HotStop > 0:
		return fmt.Sprintf("Stopped for safety: the processor reached %.0f °C.", s.HotStop), theme.ToneBad
	case s.Errors > 0:
		return fmt.Sprintf("Unstable: %s calculation errors. Check overclocking, undervolting or cooling.", grouped(int64(s.Errors))), theme.ToneBad
	case s.Throttle > 0 && s.ThrottleWhy == "thermal":
		return fmt.Sprintf("The processor throttled from heat: its clock dropped %d%%.", s.Throttle), theme.ToneWarn
	case s.Throttle > 0:
		return fmt.Sprintf("The processor lowered its clock by %d%% under load.", s.Throttle), theme.ToneWarn
	case s.Stopped:
		return "No problems while it ran, but it was stopped early.", theme.ToneOK
	}
	return "Stable: no errors and no throttling.", theme.ToneOK
}

// StressChip is the history's one-word result.
func StressChip(s core.StressBench) (string, theme.Tone) {
	switch {
	case s.HotStop > 0:
		return "Stopped", theme.ToneBad
	case s.Errors > 0:
		return "Unstable", theme.ToneBad
	case s.Throttle > 0:
		return "Throttled", theme.ToneWarn
	}
	return "Stable", theme.ToneOK
}

func durText(secs float64) string {
	d := time.Duration(secs) * time.Second
	return fmt.Sprintf("%d:%02d", int(d.Minutes()), int(d.Seconds())%60)
}

func ghz(mhz int) string { return fmt.Sprintf("%.1f GHz", float64(mhz)/1000) }

func (b *Bench) stressLines(ctx Context, w int) []string {
	t, d := ctx.Theme, ctx.Data
	iw := w - 4
	var lines []string
	run := d.BenchRun
	running := run != nil && run.Req.Kind == core.BenchStress
	if running {
		p := run.Progress
		total := run.Req.Duration.Seconds()
		el := ctx.Now.Sub(run.Started).Seconds()
		status := "running"
		if run.Cancelling {
			status = "stopping…"
		}
		thr := "none so far"
		var peak float64
		for _, s := range run.Series {
			peak = max(peak, s.Temp)
		}
		var rs core.StressBench
		for i := range run.Series {
			throttleSim(&rs, run.Series[:i+1])
		}
		if rs.Throttle > 0 {
			thr = fmt.Sprintf("Processor −%d%%", rs.Throttle)
		}
		temp := "not reported"
		if p.Sample != nil && p.Sample.Temp > 0 {
			temp = fmt.Sprintf("%.0f °C", p.Sample.Temp) + t.Subtle.Render(fmt.Sprintf("  peak %.0f °C", peak))
		}
		clock := "not reported"
		if p.Sample != nil && p.Sample.Clock > 0 {
			clock = ghz(p.Sample.Clock)
		}
		st := []string{
			statRow(t, iw, "Status", status, durText(el)+" of "+durText(total)+", "+durText(max(total-el, 0))+" left"),
			meterBar(t, min(max(p.Frac, 0), 1)*100, iw, theme.ToneBusy),
			statRow(t, iw, "Processor temperature", temp, ""),
			statRow(t, iw, "Clock", clock, ""),
			statRow(t, iw, "Load", fmtV(p.Rate)+" MB/s", "hashing and compression, checked"),
			statRow(t, iw, "Throttling", thr, ""),
			statRow(t, iw, "Calculation errors", grouped(int64(p.Errors)), ""),
			statRow(t, iw, "Safety limit", fmt.Sprintf("Processor %d °C", core.StressLimit), ""),
		}
		lines = append(lines, box(t, "Stress test", st, w)...)
		var temps, clocks []float64
		for _, s := range run.Series {
			temps = append(temps, s.Temp)
			clocks = append(clocks, float64(s.Clock))
		}
		if peak > 0 {
			lines = append(lines, box(t, "Processor temperature", chartLines(t.Warning, temps, iw, 4, autoTop(100, temps)), w)...)
		}
		if autoTop(0, clocks) > 0 {
			lines = append(lines, box(t, "Clock", chartLines(t.Accent, clocks, iw, 4, autoTop(1, clocks)), w)...)
		}
		return lines
	}
	// the choices
	var opts []string
	for i, m := range StressMinutes {
		mark, st := "  ", t.Body
		if i == b.minutes {
			mark, st = "› ", t.Selected
		}
		opts = append(opts, st.Render(fmt.Sprintf("%s%d min", mark, m)))
	}
	opts = append(opts, "", statRow(t, iw, "Stops at", fmt.Sprintf("Processor %d °C", core.StressLimit), "the safety limit"))
	if _, ok := cpuTempNow(d); !ok {
		opts = append(opts, "")
		opts = append(opts, wrapLines("This system doesn't report the processor's temperature, so its limit can't be watched. Keep an eye on it and stop the test if the PC gets too hot.", iw)...)
	}
	lines = append(lines, box(t, "Duration", opts, w)...)
	lines = append(lines, errLine(ctx, core.BenchStress, w)...)
	if r, ok := latestWith(d.BenchHistory, "stress"); ok {
		s := r.Stress
		verdict, tone := StressVerdict(*s)
		res := []string{t.ToneStyle(tone).Render(components.Truncate(verdict, iw))}
		res = append(res, statRow(t, iw, "Duration", durText(s.Elapsed), ""))
		peak := "not reported"
		if s.CPUTempMax > 0 {
			peak = fmt.Sprintf("%.0f °C", s.CPUTempMax)
		}
		res = append(res, statRow(t, iw, "Processor temperature", peak, "peak"))
		clk := "—"
		if s.ClockStart > 0 {
			clk = fmt.Sprintf("%.1f → %s", float64(s.ClockStart)/1000, ghz(s.ClockEnd))
		}
		res = append(res, statRow(t, iw, "Processor clock, start to end", clk, ""))
		perf := "—"
		if s.RateStart > 0 {
			perf = fmt.Sprintf("%+.0f%%", (s.RateEnd-s.RateStart)/s.RateStart*100)
		}
		res = append(res, statRow(t, iw, "Processor performance change", perf, ""))
		res = append(res, statRow(t, iw, "Calculation errors", grouped(int64(s.Errors)), ""))
		res = append(res, "", lastRunLine(t, r, iw))
		lines = append(lines, box(t, "Last stress test", res, w)...)
	} else {
		lines = append(lines, box(t, "Stress test", wrapLines("Runs the processor at full load and draws its temperature and clock live. It checks every calculation, detects throttling and stops by itself at a safe limit.", iw), w)...)
	}
	return append(lines, wrapLines("Plug in the charger and keep the vents clear. You can stop it at any moment.", w)...)
}

// throttleSim is StellarHub's live throttling check, for the running view.
func throttleSim(r *core.StressBench, series []core.StressSample) {
	var clocks []int
	for _, q := range series {
		if q.Clock > 0 {
			clocks = append(clocks, q.Clock)
		}
	}
	if len(clocks) < 16 {
		return
	}
	nb := max(8, min(40, len(clocks)/4))
	base := append([]int(nil), clocks[:nb]...)
	sortInts(base)
	b0 := float64(base[int(float64(len(base))*.75)])
	tail := append([]int(nil), clocks[len(clocks)-8:]...)
	sortInts(tail)
	if drop := (b0 - float64(tail[len(tail)/2])) / b0 * 100; drop >= 10 {
		r.Throttle = max(r.Throttle, int(drop+.5))
	}
}

func sortInts(a []int) {
	for i := 1; i < len(a); i++ {
		for j := i; j > 0 && a[j] < a[j-1]; j-- {
			a[j], a[j-1] = a[j-1], a[j]
		}
	}
}

// --- History --------------------------------------------------------------------

var historyMetrics = []struct{ key, name string }{{"score", "Score"}, {"cpu", "Processor"}, {"memory", "Memory"}, {"disk", "Disk"}}

// RunSummary is the history's line about a run.
func RunSummary(r core.BenchRun) string {
	switch {
	case r.Kind == core.BenchFull:
		return fmt.Sprintf("Processor %s, Memory %s, Disk %s", points(r.Scores["cpu"]), points(r.Scores["memory"]), points(r.Scores["disk"]))
	case r.CPU != nil:
		return fmt.Sprintf("%s single, %s multi", points(r.CPU.ScoreSingle), points(r.CPU.ScoreMulti))
	case r.Memory != nil:
		return fmt.Sprintf("%s GB/s read, %s ns", fmtV(r.Memory.Read), fmtV(r.Memory.Latency))
	case r.Disk != nil:
		return fmt.Sprintf("%s drive, %s MB/s read", r.Disk.Drive, fmtV(r.Disk.Tests["seq_q8"].Read))
	case r.Network != nil:
		return fmt.Sprintf("%s ms latency, %s Mbps up", fmtV(r.Network.Latency), fmtV(r.Network.Up))
	case r.Stress != nil:
		s := "Processor, " + durText(r.Stress.Elapsed)
		switch {
		case r.Stress.HotStop > 0:
			s += ", stopped for safety"
		case r.Stress.Throttle > 0:
			s += ", throttled"
		case r.Stress.Errors > 0:
			s += ", errors"
		}
		return s
	}
	return ""
}

func metricValue(r core.BenchRun, key string) (int, bool) {
	switch key {
	case "score":
		return r.Score, r.Kind == core.BenchFull && r.Score > 0
	case "cpu":
		if r.CPU != nil {
			return r.CPU.Score, true
		}
	case "memory":
		if r.Memory != nil {
			return r.Memory.Score, true
		}
	case "disk":
		if r.Disk != nil {
			return r.Disk.Score, true
		}
	}
	return 0, false
}

func (b *Bench) historyLines(ctx Context, w, avail int) []string {
	t, d := ctx.Theme, ctx.Data
	iw := w - 4
	runs := d.BenchHistory
	if !d.BenchLoaded {
		return []string{t.Muted.Render("Reading the results…")}
	}
	if len(runs) == 0 {
		return strings.Split(components.EmptyState{Title: "No results yet", Message: "Every test you run is saved here, so you can see how your PC changes over time."}.Render(t, w), "\n")
	}
	b.cursor = min(max(b.cursor, 0), len(runs)-1)
	// over time: oldest on the left
	mt := historyMetrics[b.metric]
	var vals []float64
	var lastAt time.Time
	for i := len(runs) - 1; i >= 0; i-- {
		if v, ok := metricValue(runs[i], mt.key); ok {
			vals = append(vals, float64(v))
			lastAt = runs[i].At
		}
	}
	var chart []string
	var tabs []string
	for i, m := range historyMetrics {
		if i == b.metric {
			tabs = append(tabs, t.ButtonOn.Render(m.name))
		} else {
			tabs = append(tabs, t.Button.Render(m.name))
		}
	}
	chart = append(chart, strings.Join(tabs, " "))
	switch len(vals) {
	case 0:
		chart = append(chart, t.Subtle.Render("No results for this yet."))
	case 1:
		chart = append(chart, t.Strong.Render(points(int(vals[0]))+" points")+t.Subtle.Render("  "+benchDate(lastAt)))
		chart = append(chart, wrapLines("This is your only result so far. Run the test again to see how it changes over time.", iw)...)
	default:
		// each run a few columns wide, so a short history still reads as a line
		per := max(1, min(iw/len(vals), 6))
		var cols []float64
		for _, v := range vals {
			for range per {
				cols = append(cols, v)
			}
		}
		chart = append(chart, chartLines(t.Accent, cols, iw, 4, autoTop(1, vals))...)
		chart = append(chart, t.Subtle.Render(components.Truncate(fmt.Sprintf("%d results, oldest on the left · top %s points", len(vals), points(int(autoTop(1, vals)))), iw)))
	}
	lines := box(t, "Over time", chart, w)
	n := "All runs · 1 run"
	if len(runs) != 1 {
		n = fmt.Sprintf("All runs · %d runs", len(runs))
	}
	var list []string
	vw := 12
	for i, r := range runs {
		var val string
		switch {
		case r.Network != nil && r.Kind == core.BenchNetwork:
			val = t.Strong.Render(fmtV(r.Network.Down) + " Mbps")
		case r.Stress != nil:
			chip, tone := StressChip(*r.Stress)
			val = t.ToneStyle(tone).Render(chip)
		default:
			val = t.Strong.Render(points(r.Score))
		}
		mark := "  "
		if i == b.cursor {
			mark = "› "
		}
		row := components.PadRight(components.Truncate(mark+components.PadRight(KindName(r.Kind), 16)+components.PadRight(r.At.Local().Format("2 Jan 15:04"), 14)+RunSummary(r), iw-vw-1), iw-vw)
		if i == b.cursor {
			row = t.Selected.Render(row)
		}
		list = append(list, row+val)
	}
	// keep the selection on screen
	room := avail - len(lines) - 3
	if room > 0 && len(list) > room {
		start := min(max(b.cursor-room/2, 0), len(list)-room)
		list = list[start : start+room]
		b.off = 0
	}
	return append(lines, box(t, n, list, w)...)
}

// --- previews -------------------------------------------------------------------

// FullBenchPlan previews the full benchmark.
func FullBenchPlan() core.ActionPlan {
	return core.ActionPlan{
		Title:       "Run the full benchmark",
		Available:   true,
		WhatHappens: "ATLAS measures the processor, memory and disk one after another, then gives this PC a score and explains it in plain words. It takes about a minute: close heavy apps first and keep the PC idle until it finishes.",
		Why:         "To see how fast this PC is, what holds it back, and how it changes over time.",
		WhatChanges: []string{"A temporary 256 MB test file is written on the system drive and deleted when the test ends, also if you cancel"},
		Safety:      "Nothing else changes on your PC. The disk part needs 1.25 GB free on that drive.",
		Reversible:  "Nothing to undo. The result is saved in the History tab; x cancels the run and saves nothing.",
	}
}

// DiskBenchPlan previews the disk test.
func DiskBenchPlan(dr core.BenchDrive, sizeMB int) core.ActionPlan {
	return core.ActionPlan{
		Title:       "Test the speed of " + dr.Path,
		Available:   true,
		WhatHappens: fmt.Sprintf("ATLAS writes a %s test file on %s, then reads and writes it sequentially and at random, without the system's cache, for about 30 seconds.", sizeName(sizeMB), dr.Path),
		Why:         "To see how fast the drive is for large files and for the small reads programs make.",
		WhatChanges: []string{fmt.Sprintf("A temporary %s file is written on %s and deleted when the test ends, also if you cancel", sizeName(sizeMB), dr.Path)},
		Safety:      fmt.Sprintf("Nothing else is written. The test needs %s free on that drive.", sizeText(uint64(sizeMB+1024)<<20)),
		Reversible:  "Nothing to undo. The result is saved in the History tab.",
	}
}

// NetworkBenchPlan previews the internet speed test.
func NetworkBenchPlan() core.ActionPlan {
	return core.ActionPlan{
		Title:       "Test the internet speed",
		Available:   true,
		WhatHappens: "ATLAS measures latency, download and upload speed with speed.cloudflare.com, Cloudflare's public speed test. It takes about 20 seconds.",
		Why:         "To see what your connection is good for: streaming, gaming, video calls.",
		WhatChanges: []string{"Up to about 600 MB of data is downloaded and uploaded on very fast connections, which counts on a metered plan"},
		Safety:      "Only test data is sent, nothing about this PC. Cloudflare sees your IP address, as any website does.",
		Reversible:  "Nothing to undo. The result is saved in the History tab.",
	}
}

// StressBenchPlan previews a stress test.
func StressBenchPlan(minutes int, tempKnown bool) core.ActionPlan {
	safety := fmt.Sprintf("It stops by itself if the processor reaches %d °C. Plug in the charger and keep the vents clear.", core.StressLimit)
	if !tempKnown {
		safety = "This system doesn't report the processor's temperature, so ATLAS can't stop at a safe limit: keep an eye on it and press x if the PC gets too hot."
	}
	return core.ActionPlan{
		Title:       fmt.Sprintf("Run a %d-minute stress test", minutes),
		Available:   true,
		WhatHappens: fmt.Sprintf("ATLAS runs every processor thread at full load for %d minutes, checks every calculation, and draws the temperature and clock live, watching for throttling.", minutes),
		Why:         "To check that the cooling and the processor hold up under a long, heavy load.",
		WhatChanges: []string{"The PC will get warm and its fans loud", "Other programs will be slow while it runs", "On battery, it uses charge quickly"},
		Safety:      safety,
		Reversible:  "It stops when the time is up, when you press x, or when you quit ATLAS. The summary is saved in the History tab.",
	}
}

// DeleteRunPlan previews removing one result from the history.
func DeleteRunPlan(ctx Context, r core.BenchRun) core.ActionPlan {
	return core.ActionPlan{
		Title:       "Delete this result",
		Available:   true,
		Destructive: true,
		WhatHappens: fmt.Sprintf("ATLAS removes the %s result from %s from the benchmark history.", strings.ToLower(KindName(r.Kind)), benchDate(r.At)),
		Why:         "To keep only the results you want to compare.",
		WhatChanges: []string{"One result is removed from the history file in ATLAS's data folder"},
		Safety:      "Only ATLAS's own record changes.",
		Reversible:  "It can't be brought back; the removal is recorded in the activity log.",
	}
}

// ClearBenchPlan previews emptying the history.
func ClearBenchPlan(n int) core.ActionPlan {
	return core.ActionPlan{
		Title:       "Clear the benchmark history",
		Available:   true,
		Destructive: true,
		WhatHappens: fmt.Sprintf("ATLAS removes all %s from the benchmark history.", components.Plural(n, "result")),
		Why:         "To start comparing from scratch, for example after new hardware.",
		WhatChanges: []string{"The history file in ATLAS's data folder is emptied"},
		Safety:      "Only ATLAS's own records change.",
		Reversible:  "They can't be brought back; clearing is recorded in the activity log.",
	}
}
