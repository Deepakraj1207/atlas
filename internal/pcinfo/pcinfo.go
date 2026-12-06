// Package pcinfo reads what the PC is for Home: its model and type, its
// components, three figures (drivers, programs, free space) and its health.
// It is StellarHub's engine/system.py (pc_info, counts, health), GPL-3.0.
// It only reads.
package pcinfo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/platform"
)

// CacheVersion changes when the saved fields change, so an old copy isn't shown.
const CacheVersion = 1

// StaleAfter is when Home measures the PC again in the background.
const StaleAfter = 30 * time.Minute

// Service implements core.PCInfoService.
type Service struct {
	dir string
	// Drivers and Programs count what Driver Updater and Program Remover
	// list (nil: not known).
	Drivers  func(ctx context.Context) (int, error)
	Programs func(ctx context.Context) (int, error)
	Now      func() time.Time
	// query and health read this computer (replaced in tests).
	query  func(ctx context.Context) (raw, error)
	health func(ctx context.Context) (core.PCHealth, error)

	mu      sync.Mutex
	pending map[string]core.PendingEntry
}

var _ core.PCInfoService = (*Service)(nil)

// New keeps its files in dir.
func New(dir string) *Service {
	return &Service{dir: dir, Now: time.Now, query: query, health: readHealth}
}

func (s *Service) file(name string) string { return filepath.Join(s.dir, name) }

// Cached is the saved measurement, if it is of this version.
func (s *Service) Cached() (core.PCInfo, bool) {
	var p core.PCInfo
	b, err := os.ReadFile(s.file("pcinfo.json"))
	if err != nil || json.Unmarshal(b, &p) != nil || p.V != CacheVersion || len(p.Components) == 0 {
		return core.PCInfo{}, false
	}
	return p, true
}

// Read measures the PC and saves it. The driver count, the slowest part,
// runs alongside.
func (s *Service) Read(ctx context.Context) (core.PCInfo, error) {
	var drivers, programs *int
	var wg sync.WaitGroup
	count := func(f func(context.Context) (int, error), out **int) {
		defer wg.Done()
		if f == nil {
			return
		}
		if n, err := f(ctx); err == nil {
			*out = &n
		}
	}
	wg.Add(2)
	go count(s.Drivers, &drivers)
	go count(s.Programs, &programs)
	r, err := s.query(ctx)
	wg.Wait()
	if err != nil && r.Model == "" && r.CPU.Name == "" {
		return core.PCInfo{}, err
	}
	sys := platform.ReadSystemInfo()
	r.DiskTotal, r.DiskFree, r.Drive = sys.DiskTotal, sys.DiskFree, sys.DiskPath
	if r.OS == "" {
		r.OS = sys.OS
	}
	if r.MemTotal == 0 {
		r.MemTotal = sys.MemTotal
	}
	p := build(r)
	p.Facts.Drivers, p.Facts.Programs = drivers, programs
	p.At = s.Now()
	p.V = CacheVersion
	if err := s.save("pcinfo.json", p); err != nil {
		return p, nil // shown anyway; measured again next time
	}
	return p, nil
}

// Health reads the antivirus, the devices with errors and the newest
// restore point.
func (s *Service) Health(ctx context.Context) (core.PCHealth, error) { return s.health(ctx) }

// Pending are the saved "To review" figures.
func (s *Service) Pending() map[string]core.PendingEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending == nil {
		s.pending = map[string]core.PendingEntry{}
		if b, err := os.ReadFile(s.file("pending.json")); err == nil {
			_ = json.Unmarshal(b, &s.pending)
		}
	}
	out := make(map[string]core.PendingEntry, len(s.pending))
	for k, v := range s.pending {
		out[k] = v
	}
	return out
}

// SetPending saves one figure.
func (s *Service) SetPending(key string, e core.PendingEntry) error {
	s.Pending()
	s.mu.Lock()
	s.pending[key] = e
	cp := make(map[string]core.PendingEntry, len(s.pending))
	for k, v := range s.pending {
		cp[k] = v
	}
	s.mu.Unlock()
	return s.save("pending.json", cp)
}

func (s *Service) save(name string, v any) error {
	if s.dir == "" {
		return errors.New("no folder")
	}
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	tmp := s.file(name + ".tmp")
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.file(name))
}

// raw is what the system query returns: StellarHub's _query.
type raw struct {
	Maker, Model, Family, SKU string
	Chassis                   []int
	PCType, PCTypeEx          int
	OS, OSVer, Build          string
	UBR                       int
	BIOS, Board, BoardMaker   string
	CPU                       rawCPU
	GPUs                      []rawGPU
	RAM                       []rawRAM
	Slots                     int
	Disks                     []rawDisk
	SysDisk                   string
	Audio                     []string
	Monitors                  []rawMonitor
	Nets                      []rawNet
	Battery                   bool
	BatteryPct                int
	Plugged                   bool
	MemTotal                  uint64
	DiskTotal, DiskFree       uint64
	// Drive names the system drive ("C:", or "/" on Linux).
	Drive string
}

type rawCPU struct {
	Name           string
	Cores, Threads int
	MaxMHz         int
	L2, L3         int // KB
}

type rawGPU struct {
	Name, Driver string
	VRAM         uint64 // bytes, 0 unknown
}

type rawRAM struct {
	Cap   uint64
	Speed int
	Maker string
	Type  int
}

type rawDisk struct {
	ID, Name, Media, Bus string
	Size                 uint64
}

type rawMonitor struct {
	Name, Maker, Code string
	WCm, HCm          int
	Tech              int64
}

type rawNet struct {
	Name, Speed, Media string
}

var placeholders = map[string]bool{"": true, "system product name": true, "system manufacturer": true, "system version": true,
	"to be filled by o.e.m.": true, "to be filled by oem": true, "o.e.m.": true, "oem": true, "default string": true,
	"not applicable": true, "not specified": true, "none": true, "invalid": true, "all series": true,
	"base board product name": true, "base board manufacturer": true, "x.x": true, "unknown": true}

func placeholder(s string) bool { return placeholders[strings.ToLower(strings.TrimSpace(s))] }

func virtual(maker, model string) bool {
	s := strings.ToLower(maker + " " + model)
	for _, k := range []string{"virtualbox", "vmware", "virtual machine", "qemu", "kvm", "parallels", "hyper-v", "xen"} {
		if strings.Contains(s, k) {
			return true
		}
	}
	return false
}

// chassis are Win32_SystemEnclosure.ChassisTypes (Linux: chassis_type, the same SMBIOS codes).
var chassis = map[int][2]string{
	3: {"desktop", "Desktop"}, 4: {"desktop", "Desktop"}, 5: {"desktop", "Desktop"}, 6: {"desktop", "Mini tower"},
	7: {"desktop", "Tower"}, 8: {"laptop", "Laptop"}, 9: {"laptop", "Laptop"}, 10: {"laptop", "Laptop"},
	11: {"handheld", "Handheld"}, 13: {"aio", "All-in-one"}, 14: {"laptop", "Laptop"}, 15: {"desktop", "Compact PC"},
	16: {"mini", "Mini PC"}, 30: {"tablet", "Tablet"}, 31: {"laptop", "Convertible"}, 32: {"tablet", "Detachable"},
	34: {"desktop", "Embedded PC"}, 35: {"mini", "Mini PC"}, 36: {"mini", "Stick PC"},
}

var clamshell = map[int]bool{8: true, 9: true, 10: true, 14: true, 31: true}

type handheldRule struct{ maker, pat *regexp.Regexp }

func rx(s string) *regexp.Regexp { return regexp.MustCompile(s) }

// handhelds are the makers' own names, as StellarHub lists them.
var handhelds = []handheldRule{
	{rx(`asus`), rx(`\brog (xbox )?ally\b|(^|\| )rc7[1-4][a-z]*\b`)},
	{rx(`lenovo`), rx(`\blegion go\b|^(83e1|83n0|83n1|83l3|83n6|83q2|83q3)\b`)},
	{rx(`micro-star|\bmsi\b`), rx(`\bclaw\b|\bms-1t(41|42|52|8k|91)\b`)},
	{rx(`valve`), rx(`^(jupiter|galileo)\b`)},
	{rx(`zotac|pc partner`), rx(`\bgaming zone\b|\bg0a1w\b`)},
	{rx(`one-netbook|onexplayer`), rx(`x ?player|onexfly`)},
	{rx(`^gpd\b`), rx(`^(g16(17|18|19)-|win ?\d|win ?(max|mini))`)},
	{rx(`^aokzoe\b`), nil},
	{rx(`^ayn\b`), rx(`\bloki\b`)},
	{rx(`anbernic`), rx(`\bwin ?600\b`)},
	{rx(`orangepi`), rx(`^neo-01\b`)},
	{rx(`mysten`), rx(`\bsuiplay`)},
	{nil, rx(`\bsteam deck\b|\bnitro blaze\b`)},
}

var (
	ayaneo      = rx(`^aya ?neo\b|^ayadevice\b|^aya\b`)
	ayaneoMini  = rx(`\bam\d\d\b|mini ?pc|\bag01\b`)
	handheldCPU = rx(`\bryzen(\(tm\))? z\d\b|\bcustom apu 0(405|932)\b`)
	tabletRe    = rx(`\bsurface (pro|go)\b|\bflow z13\b|\bgz30\d|\btablet\b|\bmiix\b|\bduet\b|\bdetachable\b|\bgalaxy book ?10\.6|(^|\| )hppac\b`)
	aioRe       = rx(`\baio\b|all[- ]in[- ]one|\bimac\d|\bimac\b|\beliteone\b|\bproone\b|\bsurface studio\b|\bthinkcentre (m\d+a|neo \d+a)\b|\baspire c\d\d\b`)
	miniRe      = rx(`\bnuc(\d|\b)|\bmac ?mini|\bmacmini\d|\bthinkcentre (m\d+q|neo \d+q)\b|\btiny\b|\boptiplex\b.*\bmicro\b|\b(elitedesk|prodesk)\b.*\bmini\b|\bmini ?pc\b|\bzbox\b|\bbrix\b|\bexpertcenter pn\d|\bdeskmini\b|\blarkbox\b`)
	miniMakers  = rx(`^(beelink|azw|gmktec|geekom|trigkey|acemagic|ace magician|peladn|firebat|bmax|t-bao|meegopad|micro computer \(hk\))`)
	tabletCPU   = rx(`\batom\b|\bceleron\b.* n\d{4}|\bpentium\b.* n\d{4}`)
)

// smallScreen is a built-in screen this small (inches) with a battery: a handheld's.
const smallScreen = 9

// classify is what kind of PC it is: StellarHub's classify. The makers'
// own names come first, then the processor, then the chassis and screen.
func classify(r raw, battery bool, inches int) (string, string) {
	low := func(s string) string { return strings.ToLower(strings.TrimSpace(s)) }
	var makers []string
	for _, m := range []string{low(r.Maker), low(r.BoardMaker)} {
		if m != "" && !placeholder(m) {
			makers = append(makers, m)
		}
	}
	var parts []string
	for _, x := range []string{low(r.Model), low(r.Family), low(r.SKU), low(r.Board)} {
		if x != "" && !placeholder(x) {
			parts = append(parts, x)
		}
	}
	hay := strings.Join(parts, " | ")
	has := func(p *regexp.Regexp) bool { return p.MatchString(hay) }
	madeBy := func(p *regexp.Regexp) bool {
		for _, m := range makers {
			if p.MatchString(m) {
				return true
			}
		}
		return false
	}
	if virtual(r.Maker, r.Model) {
		return "virtual", "Virtual machine"
	}
	if madeBy(ayaneo) {
		if has(ayaneoMini) {
			return "mini", "Mini PC"
		}
		return "handheld", "Handheld"
	}
	if madeBy(rx(`valve`)) && has(rx(`^fremont\b`)) {
		return "mini", "Mini PC"
	}
	for _, h := range handhelds {
		if (h.maker == nil || madeBy(h.maker)) && (h.pat == nil || has(h.pat)) {
			return "handheld", "Handheld"
		}
	}
	ch := 0
	if len(r.Chassis) > 0 {
		ch = r.Chassis[0]
	}
	cpu := strings.ToLower(r.CPU.Name)
	if battery && handheldCPU.MatchString(cpu) {
		return "handheld", "Handheld"
	}
	if battery && has(tabletRe) {
		if ch == 32 {
			return "tablet", "Detachable"
		}
		return "tablet", "Tablet"
	}
	if !battery && has(aioRe) {
		return "aio", "All-in-one"
	}
	if !battery && (has(miniRe) || madeBy(miniMakers)) {
		if ch == 36 {
			return "mini", "Stick PC"
		}
		return "mini", "Mini PC"
	}
	if ch == 11 {
		return "handheld", "Handheld"
	}
	if battery && inches > 0 && inches <= smallScreen && !clamshell[ch] && !tabletCPU.MatchString(cpu) {
		return "handheld", "Handheld"
	}
	if t, ok := chassis[ch]; ok {
		if t[0] == "mini" && battery {
			return "laptop", "Laptop"
		}
		return t[0], t[1]
	}
	if r.PCTypeEx == 8 && battery {
		return "tablet", "Tablet"
	}
	if r.PCType == 2 {
		return "laptop", "Laptop"
	}
	return "desktop", "Desktop"
}

var virtualGPU = []string{"remote display", "virtual", "parsec", "indirect", "basic display", "basic render", "citrix", "vmware",
	"virtualbox", "hyper-v", "spacedesk", "displaylink", "idd "}

var (
	intelArc    = rx(`arc(\(tm\))?\s+(pro\s+)?[ab]\d{3}`)
	amdDiscrete = rx(`radeon(\(tm\))?\s*(rx|pro|vii|r[579]\b|hd\s*\d{4})|firepro|instinct`)
)

// GPUKind is "discrete", "integrated" or "virtual" from an adapter's name.
func GPUKind(name string) string {
	n := strings.ToLower(name)
	if n == "" {
		return "virtual"
	}
	for _, k := range virtualGPU {
		if strings.Contains(n, k) {
			return "virtual"
		}
	}
	switch {
	case strings.Contains(n, "nvidia"):
		return "discrete"
	case strings.Contains(n, "intel"):
		if intelArc.MatchString(n) {
			return "discrete"
		}
		return "integrated"
	case strings.Contains(n, "radeon") || strings.Contains(n, "amd"):
		if amdDiscrete.MatchString(n) {
			return "discrete"
		}
		return "integrated"
	}
	return "discrete"
}

func gpuRank(name string) int {
	n := strings.ToLower(name)
	switch {
	case strings.Contains(n, "nvidia"):
		return 0
	case strings.Contains(n, "radeon") || strings.Contains(n, "amd"):
		return 1
	case strings.Contains(n, "intel"):
		return 2
	}
	return 3
}

var pnpVendors = map[string]string{
	"AUO": "AU Optronics", "BOE": "BOE", "CMN": "Chimei Innolux", "SDC": "Samsung Display", "LGD": "LG Display",
	"SHP": "Sharp", "IVO": "InfoVision", "CSO": "CSOT", "MNG": "CSOT", "NCP": "Nanjing CEC", "AOC": "AOC", "DEL": "Dell",
	"SAM": "Samsung", "SEC": "Samsung", "GSM": "LG", "ACR": "Acer", "ACI": "ASUS", "AUS": "ASUS", "BNQ": "BenQ",
	"HWP": "HP", "HPN": "HP", "LEN": "Lenovo", "MSI": "MSI", "VSC": "ViewSonic", "PHL": "Philips", "GBT": "Gigabyte",
	"AOU": "AOC", "HKC": "HKC", "CSW": "CSOT", "KOS": "KOORUI", "XMI": "Xiaomi", "HSD": "HannStar", "ENC": "Eizo", "NEC": "NEC",
}

var brands = map[string]string{"asustek": "ASUS", "asus": "ASUS", "asrock": "ASRock", "biostar": "Biostar", "evga": "EVGA",
	"nzxt": "NZXT", "intel": "Intel", "medion": "Medion", "fujitsu": "Fujitsu", "alienware": "Alienware", "framework": "Framework",
	"gigabyte technology": "Gigabyte", "hewlett-packard": "HP", "hp": "HP", "lenovo": "Lenovo", "dell": "Dell", "acer": "Acer",
	"micro-star": "MSI", "msi": "MSI", "gigabyte": "Gigabyte", "samsung": "Samsung", "microsoft": "Microsoft",
	"apple": "Apple", "razer": "Razer", "huawei": "Huawei", "xiaomi": "Xiaomi", "lg": "LG", "toshiba": "Toshiba"}

// Clean drops (R) and (TM) from a name.
func Clean(s string) string {
	for _, x := range []string{"(R)", "(TM)", "(tm)", "(r)"} {
		s = strings.ReplaceAll(s, x, "")
	}
	return strings.Join(strings.Fields(s), " ")
}

const gb = 1 << 30

// capText is a drive's size as people say it: "256 GB", "1 TB".
func capText(size uint64) string {
	if float64(size) >= 0.95e12 {
		return trimFloat(math.Round(float64(size)/1e11)/10) + " TB"
	}
	return fmt.Sprintf("%d GB", int(math.Round(float64(size)/1e9)))
}

func trimFloat(f float64) string {
	s := fmt.Sprintf("%.1f", f)
	return strings.TrimSuffix(s, ".0")
}

func linkSpeed(bps uint64) string {
	for _, u := range []struct {
		n    uint64
		name string
	}{{1e9, "Gbps"}, {1e6, "Mbps"}, {1e3, "Kbps"}} {
		if bps >= u.n {
			return trimFloat(math.Round(float64(bps)/float64(u.n)*10)/10) + " " + u.name
		}
	}
	return fmt.Sprintf("%d bps", bps)
}

// build turns the query into Home's PC: StellarHub's _build.
func build(r raw) core.PCInfo {
	maker, model := strings.TrimSpace(r.Maker), strings.TrimSpace(r.Model)
	family := strings.TrimSpace(r.Family)
	board, boardMaker := strings.TrimSpace(r.Board), strings.TrimSpace(r.BoardMaker)
	if placeholder(maker) && !placeholder(boardMaker) {
		maker = boardMaker
	}
	if placeholder(model) {
		model = ""
		if !placeholder(board) {
			model = board
		}
	}
	if placeholder(family) {
		family = ""
	}
	nice := family
	if nice == "" {
		nice = model
	}
	brand := ""
	if f := strings.Fields(maker); len(f) > 0 {
		first := strings.Trim(strings.ToLower(f[0]), ",.")
		if b, ok := brands[first]; ok {
			brand = b
		} else {
			brand = strings.ToUpper(f[0][:1]) + strings.ToLower(f[0][1:])
		}
	}
	if brand != "" && nice != "" && !strings.HasPrefix(strings.ToLower(nice), strings.ToLower(brand)) {
		nice = brand + " " + nice
	}
	code := ""
	if i := strings.LastIndex(model, "_"); i >= 0 {
		code = model[i+1:]
	} else if model != nice {
		code = model
	}
	osname := strings.TrimSpace(strings.TrimPrefix(r.OS, "Microsoft "))
	if osname == "" {
		osname = "Windows"
	}
	osFull := strings.TrimSpace(osname + " " + r.OSVer)

	var comps []core.PCComponent
	cpu := r.CPU
	comps = append(comps, core.PCComponent{ID: "cpu", Name: "Processor", Title: Clean(cpu.Name), Rows: [][2]string{
		{"Cores", dashInt(cpu.Cores)}, {"Threads", dashInt(cpu.Threads)},
		{"Base clock", ghz(cpu.MaxMHz)}, {"L3 cache", mb(cpu.L3)}}})

	var real []rawGPU
	for _, g := range r.GPUs {
		if g.Name != "" && GPUKind(g.Name) != "virtual" {
			real = append(real, g)
		}
	}
	if len(real) == 0 {
		for _, g := range r.GPUs {
			if g.Name != "" {
				real = append(real, g)
			}
		}
	}
	main := -1
	for i, g := range real {
		if GPUKind(g.Name) != "discrete" {
			continue
		}
		if main < 0 || gpuRank(g.Name) < gpuRank(real[main].Name) || (gpuRank(g.Name) == gpuRank(real[main].Name) && g.VRAM > real[main].VRAM) {
			main = i
		}
	}
	if main < 0 && len(real) > 0 {
		main = 0
	}
	if main >= 0 {
		d := real[main]
		igpu := -1
		for i, g := range real {
			if i != main && GPUKind(g.Name) == "integrated" {
				igpu = i
				break
			}
		}
		c := core.PCComponent{ID: "gpu", Name: "Graphics", Title: Clean(d.Name)}
		if d.VRAM > 0 {
			c.VRAMGB = math.Round(float64(d.VRAM) / gb)
			c.Rows = append(c.Rows, [2]string{"Memory", fmt.Sprintf("%g GB", c.VRAMGB)})
		}
		if igpu >= 0 {
			c.Rows = append(c.Rows, [2]string{"Integrated", Clean(real[igpu].Name)})
		}
		for i, g := range real {
			if i == main || i == igpu {
				continue
			}
			o := core.PCOtherGPU{Name: Clean(g.Name), Kind: GPUKind(g.Name), Driver: g.Driver}
			if o.Kind == "discrete" && g.VRAM > 0 {
				o.VRAMGB = math.Round(float64(g.VRAM) / gb)
			}
			c.Others = append(c.Others, o)
			v := o.Name
			if o.VRAMGB > 0 {
				v += fmt.Sprintf(" · %g GB", o.VRAMGB)
			}
			c.Rows = append(c.Rows, [2]string{"Other graphics", v})
		}
		c.Rows = append(c.Rows, [2]string{"Driver", orDash(d.Driver)})
		comps = append(comps, c)
	}

	var total uint64
	speed := 0
	for _, m := range r.RAM {
		total += m.Cap
		speed = max(speed, m.Speed)
	}
	if total == 0 {
		total = r.MemTotal
	}
	ramType := ""
	if len(r.RAM) > 0 {
		ramType = map[int]string{34: "DDR5", 26: "DDR4", 24: "DDR3", 35: "LPDDR5", 30: "LPDDR4"}[r.RAM[0].Type]
	}
	slots := r.Slots
	if slots == 0 {
		slots = max(len(r.RAM), 1)
	}
	ram := core.PCComponent{ID: "ram", Name: "Memory", Title: strings.TrimSpace(fmt.Sprintf("%d GB %s", int(math.Round(float64(total)/gb)), ramType)),
		Slots: slots, Modules: len(r.RAM)}
	sp, mk := "–", "–"
	if speed > 0 {
		sp = fmt.Sprintf("%d MT/s", speed)
	}
	if len(r.RAM) > 0 && strings.TrimSpace(r.RAM[0].Maker) != "" {
		mk = strings.TrimSpace(r.RAM[0].Maker)
	}
	mods := fmt.Sprintf("%d of %d slots", len(r.RAM), slots)
	if slots > len(r.RAM) {
		mods += ", free slots available"
	}
	if len(r.RAM) == 0 {
		mods = "–"
	}
	ram.Rows = [][2]string{{"Speed", sp}, {"Manufacturer", mk}, {"Modules", mods}}
	comps = append(comps, ram)

	var sysd rawDisk
	for _, d := range r.Disks {
		if d.ID == r.SysDisk {
			sysd = d
		}
	}
	if sysd.Name == "" && sysd.Size == 0 && len(r.Disks) > 0 {
		sysd = r.Disks[0]
	}
	size := sysd.Size
	if size == 0 {
		size = r.DiskTotal
	}
	used := uint64(0)
	if r.DiskTotal >= r.DiskFree {
		used = r.DiskTotal - r.DiskFree
	}
	ssd := core.PCComponent{ID: "ssd", Name: "Storage", Title: "Disk " + capText(size)}
	if sysd.Name != "" {
		ssd.Title = strings.TrimSpace(sysd.Name) + " " + capText(size)
	}
	drive := firstNonEmpty(r.Drive, "C:")
	ssd.Rows = [][2]string{{"Type", orDash(strings.TrimSpace(sysd.Media + " " + sysd.Bus))},
		{"Used on " + drive, fmt.Sprintf("%d GB", int(math.Round(float64(used)/gb)))},
		{"Free on " + drive, fmt.Sprintf("%d GB", int(math.Round(float64(r.DiskFree)/gb)))},
		{"Disks", fmt.Sprint(max(len(r.Disks), 1))}}
	for _, d := range r.Disks {
		if d != sysd && d.Name != "" {
			ssd.Rows = append(ssd.Rows, [2]string{"Other drive", strings.TrimSpace(d.Name + " " + capText(d.Size))})
		}
	}
	if r.DiskTotal > 0 {
		ssd.Bar = math.Round(float64(used)/float64(r.DiskTotal)*1000) / 1000
	}
	comps = append(comps, ssd)

	var mons []core.PCMonitor
	inside := 0
	for _, m := range r.Monitors {
		pm := core.PCMonitor{Vendor: m.Maker, Name: strings.TrimSpace(m.Name), Code: m.Code}
		if v, ok := pnpVendors[strings.ToUpper(m.Maker)]; ok {
			pm.Vendor = v
		}
		if m.WCm > 0 {
			pm.Inches = int(math.Round(math.Hypot(float64(m.WCm), float64(m.HCm)) / 2.54))
		}
		switch m.Tech {
		case 6, 11, 13, 0x80000000, -2147483648:
			pm.Internal = true
		}
		if pm.Internal && pm.Inches > 0 && (inside == 0 || pm.Inches < inside) {
			inside = pm.Inches
		}
		mons = append(mons, pm)
	}
	ptype, pname := classify(r, r.Battery, inside)
	if len(mons) > 0 {
		c := core.PCComponent{ID: "display", Name: "Displays", Title: "1 display", Monitors: mons}
		if len(mons) > 1 {
			c.Title = fmt.Sprintf("%d displays", len(mons))
		}
		for _, m := range mons {
			label := "External"
			if m.Internal {
				label = "Internal"
			}
			var bits []string
			if m.Vendor != "" {
				bits = append(bits, m.Vendor)
			}
			if n := firstNonEmpty(m.Name, m.Code); n != "" {
				bits = append(bits, n)
			}
			if m.Inches > 0 {
				bits = append(bits, fmt.Sprintf("%d\"", m.Inches))
			}
			c.Rows = append(c.Rows, [2]string{label, strings.Join(bits, " ")})
		}
		comps = append(comps, c)
	}
	if r.Battery {
		t := fmt.Sprintf("%d%%", r.BatteryPct)
		st := "On battery"
		if r.Plugged {
			t = fmt.Sprintf("%d%%, charging", r.BatteryPct)
			st = "Plugged in"
		}
		comps = append(comps, core.PCComponent{ID: "battery", Name: "Battery", Title: t, Rows: [][2]string{{"Status", st}}})
	}
	if len(r.Nets) > 0 {
		n := r.Nets[0]
		comps = append(comps, core.PCComponent{ID: "wifi", Name: "Network", Title: firstNonEmpty(n.Name, "Network"),
			Rows: [][2]string{{"Link", orDash(n.Speed)}, {"Type", orDash(n.Media)}}})
	}
	if len(r.Audio) > 0 {
		others := r.Audio[1:]
		if len(others) > 2 {
			others = others[:2]
		}
		comps = append(comps, core.PCComponent{ID: "audio", Name: "Audio", Title: r.Audio[0],
			Rows: [][2]string{{"Others", orDash(strings.Join(others, ", "))}}})
	}
	buildNo := strings.Trim(r.Build+"."+fmt.Sprint(r.UBR), ".")
	if r.UBR == 0 {
		buildNo = r.Build
	}
	comps = append(comps, core.PCComponent{ID: "sys", Name: "System", Title: osFull, Rows: [][2]string{
		{"Build", orDash(buildNo)}, {"BIOS", orDash(r.BIOS)}, {"Motherboard", orDash(r.Board)}}})

	p := core.PCInfo{Model: firstNonEmpty(nice, model, "This PC"), Code: code, Type: ptype, TypeName: pname, Maker: maker,
		OS: osFull, Build: r.Build, BIOS: r.BIOS, Components: comps}
	if r.DiskTotal > 0 {
		free := int(math.Round(float64(r.DiskFree) / gb))
		p.Facts.FreeC = &free
	}
	return p
}

func ghz(mhz int) string {
	if mhz <= 0 {
		return "–"
	}
	return fmt.Sprintf("%.1f GHz", float64(mhz)/1000)
}

func mb(kb int) string {
	if kb <= 0 {
		return "–"
	}
	return fmt.Sprintf("%d MB", int(math.Round(float64(kb)/1024)))
}

func dashInt(n int) string {
	if n <= 0 {
		return "–"
	}
	return fmt.Sprint(n)
}

func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "–"
	}
	return s
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

// sortDisks orders disks by their number, as StellarHub does.
func sortDisks(ds []rawDisk) {
	sort.SliceStable(ds, func(i, j int) bool {
		var a, b int
		fmt.Sscan(ds[i].ID, &a)
		fmt.Sscan(ds[j].ID, &b)
		return a < b
	})
}
