// Package remover is Program Remover's engine, ported from StellarHub's
// (engine/remover.py and engine/removal, GPL-3.0): the leftover scanner with
// its confidence scores and safety rules, the quarantine that keeps what is
// removed so it can be put back, watched installs and the history.
//
// Nothing here deletes anything unless asked to: the scanner only reads, and
// what it finds is removed into the quarantine after the user picked it.
package remover

import (
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

// Scan levels: the lowest confidence each one shows (StellarHub's LEVELS).
const (
	LevelSafe     = "safe"
	LevelModerate = "moderate"
	LevelAdvanced = "advanced"
	// Preselect is the confidence from which an item is ticked by default.
	Preselect = 85
)

// LevelOrder is from the shallowest search to the deepest.
var LevelOrder = []string{LevelSafe, LevelModerate, LevelAdvanced}

var levelMin = map[string]int{LevelSafe: 90, LevelModerate: 70, LevelAdvanced: 50}

// LevelMin is the lowest score a level shows.
func LevelMin(level string) int {
	if v, ok := levelMin[level]; ok {
		return v
	}
	return levelMin[LevelModerate]
}

func levelIndex(l string) int {
	for i, x := range LevelOrder {
		if x == l {
			return i
		}
	}
	return 1
}

// common are words too generic to identify a program on their own.
var common = toSet("notepad photos update updater player studio launcher service services driver client helper tools tool " +
	"manager browser editor plugin plugins audio video music games game media cloud sync agent apps data cache logs temp " +
	"config settings common shared runtime framework engine desktop portal center control panel system windows microsoft " +
	"google files program programs setup install installer uninstall support drivers help docs documents user users local " +
	"global default public backup backups downloads download assets resources bin lib presets preset sounds samples " +
	"projects library packages package store office security network mail chat phone camera photo image images converter " +
	"recorder viewer reader monitor assistant connect link hub home power light lighting remote mobile device devices " +
	"printer scanner edge dawn medal brave copilot terminal python node java steam " +
	// Linux folders every user has
	"config autostart applications share state icons fonts flatpak snap")

func toSet(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

var (
	versionRe = regexp.MustCompile(`(?i)(\s*[-–]\s*)?\s*(\bversion\b|\bversión\b|\bv)?\s*\d+(\.\d+)+[\w.\-]*|\s*\((x64|x86|64-bit|32-bit|64 bit|` +
		`32 bit|amd64|arm64|user|usuario|[a-z]{2}-[a-z]{2})[^)]*\)|\s+(x64|x86|64-bit|32-bit|amd64|arm64)\b|` +
		`\s+-\s+[a-z]{2}-[a-z]{2}$`)
	pubSuffixRe = regexp.MustCompile(`(?i)[,.]?\s*\b(inc|incorporated|ltd|llc|gmbh|corp|corporation|co|company|limited|s\.?a|ag|` +
		`bv|b\.v|pty|srl|s\.l|sl|oy|ab|as|kg|plc|software|technologies|technology|` +
		`semiconductor|computer)\b\.?`)
	trailingNumRe = regexp.MustCompile(`\s+\d+$`)
	notAlnum      = regexp.MustCompile(`[^a-z0-9]`)
	spaceComma    = regexp.MustCompile(`[\s,]+`)
)

var bundleExt = []string{".vst3", ".clap", ".aaxplugin", ".vst", ".bundle", ".component"}
var plainExt = []string{".lnk", ".url", ".exe", ".dll", ".ini", ".log", ".json", ".xml", ".dat", ".cfg", ".desktop", ".service", ".conf"}

// NormName is a name for comparing: lowercase letters and digits only.
func NormName(s string) string { return notAlnum.ReplaceAllString(strings.ToLower(s), "") }

var stripCache sync.Map

// StripVersion removes version numbers, architectures and languages from a
// program's name: "Serum 2 x64 (1.2.3)" → "Serum 2".
func StripVersion(name string) string {
	if v, ok := stripCache.Load(name); ok {
		return v.(string)
	}
	s, prev := name, ""
	for s != prev {
		prev = s
		s = strings.Trim(versionRe.ReplaceAllString(s, ""), " -–_,")
	}
	stripCache.Store(name, s)
	return s
}

// PublisherTokens are the forms of a publisher's name that identify its
// folders and keys ("Xfer Records" → "xferrecords", "xfer").
func PublisherTokens(pub string) map[string]bool {
	out := map[string]bool{}
	if pub == "" {
		return out
	}
	clean := strings.Trim(pubSuffixRe.ReplaceAllString(pub, ""), " ,.")
	first := ""
	if clean != "" {
		first = strings.Split(clean, " ")[0]
	}
	for _, c := range []string{pub, clean, first} {
		t := NormName(c)
		if len(t) >= 4 && !common[t] {
			out[t] = true
		}
	}
	return out
}

// token is a form of the program's name with its points and why it counts.
type token struct {
	pts int
	why string
}

// nameTokens are the name's forms: the full name, without its version,
// and without the vendor's name ("Xfer Records Serum 2" → "Serum 2").
func nameTokens(name, publisher string) map[string]token {
	toks := map[string]token{}
	add := func(t string, pts int, why string) {
		if len(t) >= 3 {
			if old, ok := toks[t]; !ok || old.pts < pts {
				toks[t] = token{pts, why}
			}
		}
	}
	stripped := StripVersion(name)
	add(NormName(name), 85, "full name")
	add(NormName(stripped), 82, "name without version")
	add(NormName(trailingNumRe.ReplaceAllString(stripped, "")), 72, "name without version number")
	var words []string
	for _, w := range spaceComma.Split(pubSuffixRe.ReplaceAllString(publisher, ""), -1) {
		if w != "" {
			words = append(words, w)
		}
	}
	for i := len(words); i > 0; i-- {
		prefix := strings.Join(words[:i], " ")
		if prefix != "" && strings.HasPrefix(strings.ToLower(stripped), strings.ToLower(prefix)+" ") {
			prod := strings.TrimSpace(stripped[len(prefix):])
			add(NormName(prod), 76, "product name")
			add(NormName(trailingNumRe.ReplaceAllString(prod, "")), 68, "product name without number")
			break
		}
	}
	return toks
}

// Identity is everything that identifies a program: its names, vendor,
// folders and executables (StellarHub's Identity).
type Identity struct {
	p      Program
	sys    System
	tokens map[string]token
	vendor map[string]bool
	// locations are the program's folders, normalized; locationPaths as
	// they are, for showing and removing.
	locations     []string
	locationPaths []string
	exes          map[string]bool
	shared        map[string]string
	sharedNote    map[string]string
	foreignLocs   []string
	// vendorLocation is set when the install folder is the vendor's folder
	// (Epic Games\ with games inside): it is narrowed to the product's.
	vendorLocation string
}

var exeSkip = regexp.MustCompile(`(?i)^(unins|uninst|setup|update|crash|helper|vc_?redist|dotnet)`)

func newIdentity(p Program, all []Program, sys System, protected map[string]bool) *Identity {
	id := &Identity{p: p, sys: sys, tokens: nameTokens(p.Name, p.Publisher), exes: map[string]bool{},
		shared: map[string]string{}, sharedNote: map[string]string{}}
	add := func(t string, pts int, why string) {
		if len(t) >= 3 {
			if old, ok := id.tokens[t]; !ok || old.pts < pts {
				id.tokens[t] = token{pts, why}
			}
		}
	}
	full := NormName(p.Name)
	id.vendor = PublisherTokens(p.Publisher)
	if p.Source == SourceStore {
		add(NormName(p.PackageName), 90, "Store package")
		if p.Family != "" {
			add(NormName(p.Family), 95, "package family")
		}
	}
	if p.PackageID != "" && p.Source == SourcePackage {
		add(NormName(p.PackageID), 88, "package name")
	}
	loc := p.Location
	if loc != "" && sys.IsAbs(loc) && !protected[sys.Norm(loc)] {
		id.locations = append(id.locations, sys.Norm(loc))
		id.locationPaths = append(id.locationPaths, sys.Clean(loc))
	}
	if loc != "" && sys.IsDir(loc) && sys.Windows() {
		for _, e := range sys.ReadDir(loc) {
			low := strings.ToLower(e.Name)
			if !e.Dir && strings.HasSuffix(low, ".exe") && !exeSkip.MatchString(e.Name) {
				t := NormName(e.Name[:len(e.Name)-4])
				if len(t) >= 4 {
					id.exes[low] = true
					add(t, 70, "executable name")
				}
			}
		}
	}
	// Names that identify another installed program too can't be used.
	mine := map[string]bool{}
	for t := range id.tokens {
		mine[t] = true
	}
	for _, o := range all {
		if o.ID == p.ID {
			continue
		}
		for t := range nameTokens(o.Name, o.Publisher) {
			if mine[t] {
				id.shared[t] = o.Name
			}
		}
		ol := sys.Norm(o.Location)
		if ol != "" && !protected[ol] {
			for _, l := range id.locations {
				if within(ol, l, sys) {
					id.foreignLocs = append(id.foreignLocs, ol)
					break
				}
			}
		}
	}
	if len(id.locations) > 0 && id.IsVendor(filepath.Base(id.locationPaths[0])) {
		id.vendorLocation = id.locationPaths[0]
		var narrowed []string
		for _, e := range sys.ReadDir(id.vendorLocation) {
			if m, ok := id.Match(e.Name, true); e.Dir && ok && m.Pts >= 70 {
				narrowed = append(narrowed, e.Path)
			}
		}
		id.locationPaths = narrowed
		id.locations = nil
		for _, x := range narrowed {
			id.locations = append(id.locations, sys.Norm(x))
		}
		id.exes = map[string]bool{}
	}
	for _, fl := range id.foreignLocs {
		if contains(id.locations, fl) {
			for exe := range id.exes {
				t := NormName(strings.TrimSuffix(exe, ".exe"))
				if id.tokens[t].why == "executable name" {
					delete(id.tokens, t)
				}
			}
			id.exes = map[string]bool{}
			break
		}
	}
	for t := range id.tokens {
		if other, ok := id.shared[t]; ok {
			if t != full {
				delete(id.tokens, t)
			} else {
				id.tokens[t] = token{60, id.tokens[t].why}
				id.sharedNote[t] = other
			}
		}
	}
	return id
}

// Hit is a name that matched: its points and why.
type Hit struct {
	Pts int
	Why string
}

// Match says whether a file, folder or key name is the program's.
// inVendor is true inside the vendor's own folder or key.
func (id *Identity) Match(entry string, inVendor bool) (Hit, bool) {
	stem := entry
	low := strings.ToLower(stem)
	for _, ext := range append(append([]string(nil), bundleExt...), plainExt...) {
		if strings.HasSuffix(low, ext) {
			stem = stem[:len(stem)-len(ext)]
			break
		}
	}
	n := NormName(stem)
	if n == "" {
		return Hit{}, false
	}
	tok, other := n, false
	hit, ok := id.tokens[n]
	if !ok {
		tok = NormName(StripVersion(stem))
		if h2, ok2 := id.tokens[tok]; ok2 {
			hit, ok, other = token{h2.pts - 4, h2.why}, true, true
		}
	}
	if !ok {
		return Hit{}, false
	}
	pts, why := hit.pts, hit.why
	if name, ok := id.sharedNote[tok]; ok {
		why += ", shared with “" + name + "”"
	}
	if other {
		why += " (another version)"
	}
	if (len(n) < 5 || common[n]) && !inVendor {
		pts -= 30
		why += ", short or generic name"
	}
	if inVendor {
		pts = min(pts+10, 95)
	}
	return Hit{pts, why}, true
}

// IsVendor is true for a folder or key named after the program's vendor.
func (id *Identity) IsVendor(entry string) bool {
	n := NormName(entry)
	if n == "" {
		return false
	}
	return id.vendor[n]
}

// RefsLocation is true when the text (a command, a path, a registry value)
// points into the program's folder, and not into another program's folder
// nested in it or named like it.
func (id *Identity) RefsLocation(text string) bool {
	if text == "" || len(id.locations) == 0 {
		return false
	}
	t := id.sys.ForCompare(text)
	for _, fl := range id.foreignLocs {
		for _, f := range id.sys.Forms(fl) {
			if containsPath(t, f, id.sys) {
				return false
			}
		}
	}
	for _, loc := range id.locations {
		for _, f := range id.sys.Forms(loc) {
			if containsPath(t, f, id.sys) {
				return true
			}
		}
	}
	return false
}

// containsPath: loc appears in t as a whole folder (followed by a separator,
// a quote, the end, or a space that doesn't continue a longer existing name).
func containsPath(t, loc string, sys System) bool {
	sep := sys.Sep()
	i := strings.Index(t, loc)
	for i != -1 {
		end := i + len(loc)
		if end == len(t) {
			return true
		}
		c := t[end]
		if c == sep || strings.ContainsRune(`"',;|`, rune(c)) {
			return true
		}
		if c == ' ' && !longerNameExists(t, i, end, sys) {
			return true
		}
		j := strings.Index(t[i+1:], loc)
		if j < 0 {
			break
		}
		i = i + 1 + j
	}
	return false
}

func longerNameExists(t string, i, end int, sys System) bool {
	stop := string(sys.Sep()) + `"',;|`
	k := end
	for k < len(t) && !strings.ContainsRune(stop, rune(t[k])) {
		k++
	}
	longer := strings.TrimRight(t[i:k], " ")
	return len(longer) > end-i && sys.Lexists(longer)
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// within: child is parent or inside it (both normalized).
func within(child, parent string, sys System) bool {
	if child == "" || parent == "" {
		return false
	}
	sep := string(sys.Sep())
	return child == parent || strings.HasPrefix(child, strings.TrimRight(parent, sep)+sep)
}
