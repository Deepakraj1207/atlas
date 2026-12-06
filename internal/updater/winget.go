package updater

import (
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/inventory"
)

// Categories as StellarHub's updater.py sorts winget's packages.
var (
	runtimeRE = regexp.MustCompile(`(?i)^(Microsoft\.(DotNet|VCRedist|EdgeWebView2Runtime|DirectX|WindowsAppRuntime|UI\.Xaml|VCLibs)|` +
		`EclipseAdoptium\.|Oracle\.JavaRuntime|Oracle\.JDK|Microsoft\.OpenJDK|Azul\.|Amazon\.Corretto)`)
	devRE = regexp.MustCompile(`(?i)^(Python\.Python|OpenJS\.NodeJS|Git\.Git|GitHub\.(cli|GitHubDesktop)|Microsoft\.PowerShell|astral-sh\.|` +
		`Microsoft\.WSL|Kitware\.CMake|Rustlang\.|GoLang\.|CoreyButler\.NVMforWindows|Yarn\.|pnpm\.|Docker\.)`)
	storeIDs = map[string]bool{"microsoft.appinstaller": true, "microsoft.windowsterminal": true}
	// Store framework packages nobody recognizes.
	rtNoise = regexp.MustCompile(`(?i)UWP|Native Runtime Package|^Microsoft\.(UI\.Xaml|VCLibs|WindowsAppRuntime)`)
)

// Category is the Overview group of a winget package.
func Category(id, source string) string {
	switch {
	case strings.EqualFold(source, "msstore") || storeIDs[strings.ToLower(id)] || strings.HasPrefix(id, `MSIX\`):
		return "store"
	case runtimeRE.MatchString(id):
		return "runtimes"
	case devRE.MatchString(id):
		return "dev"
	}
	return "apps"
}

var digit = regexp.MustCompile(`\d`)

// UnknownVersion: winget can't read the installed version ("Unknown" in
// the system language, or "< x"), so updating reinstalls the latest one.
func UnknownVersion(v string) bool {
	v = strings.TrimSpace(v)
	return !digit.MatchString(v) || strings.HasPrefix(v, "<")
}

// winget exit codes that mean "nothing to show", not "it failed".
var wingetEmptyOK = map[uint32]bool{0: true, 0x8A150014: true, 0x8A15002B: true, 0x8A15004F: true}

var wingetFailText = regexp.MustCompile(`(?i)0x8a15\w{4}|0x8007\w{4}|0x8000\w{4}|0x800c\w{4}|failed when|failed to|unable to|internet|connection|conexi[oó]n`)

var dashRule = regexp.MustCompile(`(?m)^-{10,}\s*$`)

// CheckFailed: a winget table read that didn't really work (no internet,
// a broken source). A table with no rows still means winget answered.
func CheckFailed(code int, text string, rows int) bool {
	if rows > 0 || dashRule.MatchString(text) {
		return false
	}
	return !wingetEmptyOK[uint32(code)] || wingetFailText.MatchString(text)
}

// Rows reads every winget table in text.
func Rows(text string) []inventory.WingetRow {
	tables, _ := inventory.ParseWingetTables(text)
	var out []inventory.WingetRow
	for _, t := range tables {
		out = append(out, t...)
	}
	return out
}

var idLike = regexp.MustCompile(`(?i)^(ARP\\|MSIX\\|[0-9A-Z]{12}$|\S+\.\S+)`)

// Installed is an entry of the installed-programs list, used for the
// publisher and website winget doesn't give.
type Installed struct {
	Name, Publisher, URL, KeyName string
}

var normRE = []*regexp.Regexp{regexp.MustCompile(`\(.*?\)|v?\d+(\.\d+)+|x64|x86|64-bit|32-bit`), regexp.MustCompile(`[^a-z0-9áéíóúñü]+`)}

func norm(s string) string {
	s = strings.ReplaceAll(strings.ToLower(s), "…", "")
	s = normRE[0].ReplaceAllString(s, " ")
	return normRE[1].ReplaceAllString(s, "")
}

type progIndex struct {
	byKey  map[string]Installed
	byName map[string]Installed
	names  []string
}

func newIndex(progs []Installed) progIndex {
	ix := progIndex{byKey: map[string]Installed{}, byName: map[string]Installed{}}
	for _, p := range progs {
		if p.KeyName != "" {
			ix.byKey[strings.ToLower(p.KeyName)] = p
		}
		n := norm(p.Name)
		if _, ok := ix.byName[n]; !ok {
			ix.byName[n] = p
			ix.names = append(ix.names, n)
		}
	}
	sort.Strings(ix.names)
	return ix
}

func (ix progIndex) match(id, name string) (Installed, bool) {
	if strings.HasPrefix(id, `ARP\`) || strings.HasPrefix(id, `MSIX\`) {
		parts := strings.Split(id, `\`)
		if p, ok := ix.byKey[strings.ToLower(parts[len(parts)-1])]; ok {
			return p, true
		}
	}
	n := norm(name)
	if n == "" {
		return Installed{}, false
	}
	if p, ok := ix.byName[n]; ok {
		return p, true
	}
	trunc := strings.HasSuffix(name, "…")
	for _, k := range ix.names {
		if k == "" {
			continue
		}
		hit := strings.HasPrefix(k, n)
		if !trunc {
			hit = (hit || strings.HasPrefix(n, k)) && min(len(k), len(n)) >= 4
		}
		if hit {
			return ix.byName[k], true
		}
	}
	return Installed{}, false
}

const unknownNote = "winget can't read the installed version, so updating reinstalls the latest one. That's why it isn't included in Update all."

// BuildApps turns winget's upgrade, list and pin tables into the Apps,
// Store and Components lists (StellarHub's scan_apps).
func BuildApps(upgrade, list, pins string, progs []Installed, webview2 string) core.AppsScan {
	ix := newIndex(progs)
	out := core.AppsScan{Winget: true, Pins: map[string]string{}}
	for _, r := range Rows(pins) {
		out.Pins[r.ID] = r.Version
	}
	upIDs := map[string]bool{}
	for _, u := range Rows(upgrade) {
		if !validID(u.ID) {
			continue
		}
		upIDs[u.ID] = true
		if u.Available == "" {
			continue
		}
		p, _ := ix.match(u.ID, u.Name)
		pub := p.Publisher
		if pub == "" && strings.EqualFold(u.Source, "msstore") {
			pub = "Microsoft Store"
		}
		unk := UnknownVersion(u.Version)
		from := u.Version
		var notes []string
		if unk {
			from, notes = "unknown", []string{unknownNote}
		}
		_, pinned := out.Pins[u.ID]
		out.Items = append(out.Items, core.UpdItem{ID: u.ID, WID: u.ID, Kind: "winget", Name: strings.TrimSpace(strings.ReplaceAll(u.Name, "…", "")),
			Pub: pub, From: from, UnknownVersion: unk, Optional: unk, To: u.Available, Source: u.Source,
			Cat: Category(u.ID, u.Source), MB: -1, Notes: notes, Pinned: pinned})
	}
	for _, r := range Rows(list) {
		if upIDs[r.ID] || !validID(r.ID) {
			continue
		}
		name := strings.TrimSpace(strings.ReplaceAll(r.Name, "…", ""))
		switch {
		case strings.HasPrefix(r.ID, `ARP\`) && r.Source == "":
			p, _ := ix.match(r.ID, r.Name)
			out.Unknown = append(out.Unknown, core.UpdOther{Name: name, Ver: r.Version, Pub: p.Publisher, URL: p.URL})
		case strings.HasPrefix(r.ID, `MSIX\`) || strings.EqualFold(r.Source, "msstore"):
			out.StoreOK = append(out.StoreOK, core.UpdOther{Name: r.Name, Ver: r.Version})
		default:
			switch Category(r.ID, r.Source) {
			case "runtimes":
				out.RuntimesOK = append(out.RuntimesOK, core.UpdOther{Name: r.Name, Ver: r.Version, ID: r.ID})
			case "dev":
				out.DevOK = append(out.DevOK, core.UpdOther{Name: r.Name, Ver: r.Version, ID: r.ID})
			}
		}
	}
	// Components: no duplicates and no framework packages.
	seen := map[[2]string]bool{}
	rt := out.RuntimesOK[:0]
	for _, x := range out.RuntimesOK {
		k := [2]string{x.Name, x.Ver}
		if rtNoise.MatchString(x.Name) || seen[k] {
			continue
		}
		seen[k] = true
		rt = append(rt, x)
	}
	out.RuntimesOK = rt
	// WebView2 doesn't always show up in winget.
	if webview2 != "" {
		has := false
		for _, x := range out.RuntimesOK {
			has = has || strings.Contains(strings.ToLower(x.Name), "webview2")
		}
		for _, x := range out.Items {
			has = has || (x.Cat == "runtimes" && strings.Contains(strings.ToLower(x.Name), "webview2"))
		}
		if !has {
			out.RuntimesOK = append(out.RuntimesOK, core.UpdOther{Name: "WebView2 Runtime", Ver: webview2, Pub: "Microsoft", ID: "Microsoft.EdgeWebView2Runtime"})
		}
	}
	byName := func(l []core.UpdOther) {
		sort.SliceStable(l, func(i, j int) bool { return strings.ToLower(l[i].Name) < strings.ToLower(l[j].Name) })
	}
	byName(out.Unknown)
	byName(out.StoreOK)
	return out
}

// validID: a package row, not a summary line or anything else.
func validID(id string) bool {
	if id == "" || (strings.Contains(id, " ") && !strings.HasPrefix(id, `ARP\`) && !strings.HasPrefix(id, `MSIX\`)) {
		return false
	}
	return idLike.MatchString(id)
}

var (
	notesField = regexp.MustCompile(`(?i)^\s*(Release Notes|Notas de la versión|Заметки о выпуске)\s*:`)
	notesURL   = regexp.MustCompile(`(?i)^\s*(Release Notes Url|Dirección URL de las notas de la versión|URL-адрес заметок о выпуске)\s*:\s*(\S+)`)
	fieldLine  = regexp.MustCompile(`^\S.*:\s*`)
	bullet     = regexp.MustCompile(`^[-*•]\s*`)
)

// ParseNotes reads the release notes from "winget show".
func ParseNotes(out string) core.UpdNotes {
	var lines []string
	take, url := false, ""
	for _, ln := range strings.Split(strings.ReplaceAll(out, "\r", ""), "\n") {
		if notesField.MatchString(ln) {
			take = true
			if rest := strings.TrimSpace(strings.SplitN(ln, ":", 2)[1]); rest != "" {
				lines = append(lines, rest)
			}
			continue
		}
		if m := notesURL.FindStringSubmatch(ln); m != nil {
			url, take = m[2], false
			continue
		}
		if take {
			if fieldLine.MatchString(ln) && !strings.HasPrefix(ln, " ") {
				take = false
				continue
			}
			if s := strings.TrimSpace(ln); s != "" {
				lines = append(lines, s)
			}
		}
	}
	var clean []string
	for _, x := range lines {
		if strings.HasPrefix(x, "#") {
			continue
		}
		clean = append(clean, bullet.ReplaceAllString(x, ""))
		if len(clean) == 8 {
			break
		}
	}
	return core.UpdNotes{Notes: clean, URL: url}
}

var (
	sizesRE = regexp.MustCompile(`([\d.,]+)\s*(KB|MB|GB)\s*/\s*([\d.,]+)\s*(KB|MB|GB)`)
	pctRE   = regexp.MustCompile(`(\d{1,3})\s*%`)
	unitMB  = map[string]float64{"KB": 1.0 / 1024, "MB": 1, "GB": 1024}
)

// number reads "1.50", "1,5", "1,234.5" or "1.234,5".
func number(t string) (float64, bool) {
	if strings.Contains(t, ",") && strings.Contains(t, ".") {
		if strings.LastIndex(t, ".") > strings.LastIndex(t, ",") {
			t = strings.ReplaceAll(t, ",", "")
		} else {
			t = strings.ReplaceAll(strings.ReplaceAll(t, ".", ""), ",", ".")
		}
	}
	f, err := strconv.ParseFloat(strings.ReplaceAll(t, ",", "."), 64)
	return f, err == nil
}

// DownloadSizes reads "12.5 MB / 80.0 MB" from a winget progress line.
func DownloadSizes(line string) (got, total float64, ok bool) {
	m := sizesRE.FindStringSubmatch(line)
	if m == nil {
		return 0, 0, false
	}
	g, ok1 := number(m[1])
	t, ok2 := number(m[3])
	if !ok1 || !ok2 {
		return 0, 0, false
	}
	return g * unitMB[m[2]], t * unitMB[m[4]], true
}
