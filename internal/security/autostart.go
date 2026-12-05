package security

// The auto-starts audit: things that run by themselves outside the usual
// startup list, each with a risk hint and the reasons for it. It follows
// StellarHub's engine/privacy.py (persistence, assess, launch, ext_risk),
// adapted to Go and extended to Linux. It only reads; the one change it
// offers is turning a scheduled task (or a user's systemd unit) off and
// back on, which is previewed and recorded.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"

	"github.com/deepakraj1207/atlas/internal/core"
)

// rawStart is an auto-start as a platform found it, before it is assessed.
type rawStart struct {
	core.Autostart
	exe, args string
	// sig is the file's signature status as Windows reports it ("Valid",
	// "NotSigned", "HashMismatch"…); "" when not checked.
	sig, signer, company string
	missing              bool
	script               *scriptInfo
	// basePts and baseWhy come from where it is (a sign-in hook).
	basePts int
	baseWhy []string
	// hides is a task among Windows' own whose file isn't Microsoft's.
	hides bool
	// policy is a Run entry set through a policy.
	policy bool
	// normal is a Run entry Task Manager also lists: it is only shown when
	// something about it is odd.
	normal bool
}

// scriptInfo is what a launcher (PowerShell, cmd, a shell…) runs.
type scriptInfo struct {
	kind string // "file", "missing", "unknown", "remote", "inline"
	path string
	app  string
	sig  string // "valid", "unsigned", "invalid", ""
}

// Autostarts audits what starts by itself. It only reads.
func (s *Service) Autostarts(ctx context.Context) (core.AutostartReport, error) {
	raws, hooksOK, problems := s.p.autostarts(ctx)
	r := core.AutostartReport{At: s.now(), HooksOK: hooksOK, Problems: problems}
	for _, x := range raws {
		a := settle(x)
		if x.normal && a.Risk == core.RiskLow {
			continue // already in the Startup list and nothing odd about it
		}
		r.Items = append(r.Items, a)
	}
	rank := map[core.Risk]int{core.RiskHigh: 0, core.RiskMedium: 1, core.RiskLow: 2}
	sort.SliceStable(r.Items, func(i, j int) bool {
		a, b := r.Items[i], r.Items[j]
		if rank[a.Risk] != rank[b.Risk] {
			return rank[a.Risk] < rank[b.Risk]
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
	return r, ctx.Err()
}

// SetAutostart turns an auto-start off or back on, when ATLAS can.
func (s *Service) SetAutostart(ctx context.Context, a core.Autostart, on bool) (string, error) {
	var err error
	if !a.CanToggle {
		err = fmt.Errorf("ATLAS can't change it here. %s", a.Note)
	} else {
		err = s.p.setAutostart(ctx, a, on)
	}
	verb := map[bool]string{true: "Turned on: ", false: "Turned off: "}[on]
	summary := ""
	if err == nil {
		summary = verb + a.Name + ". You can change it back here."
	}
	s.record(ctx, "autostart."+map[bool]string{true: "enable", false: "disable"}[on], verb+a.Name, summary, a.Kind+": "+a.Where, err)
	return summary, err
}

// settle assesses one auto-start.
func settle(x rawStart) core.Autostart {
	a := x.Autostart
	risk, why := assess(x.exe, x.args, x.sig, x.signer, x.company, x.missing, x.script)
	if x.basePts > 0 {
		why = append(append([]string{}, x.baseWhy...), why...)
		if x.basePts >= 4 || risk != core.RiskLow {
			risk = core.RiskHigh
		} else {
			risk = core.RiskMedium
		}
	}
	if x.hides {
		why = append([]string{"Hides among Windows' own tasks"}, why...)
		if risk != core.RiskLow {
			risk = core.RiskHigh
		} else {
			risk = core.RiskMedium
		}
	}
	if x.policy {
		why = append([]string{"Set through a policy, which hides it from the usual places"}, why...)
		if risk == core.RiskLow {
			risk = core.RiskMedium
		}
	}
	if a.Kind == "ext" {
		return a // assessed by extRisk when it was read
	}
	a.Risk, a.Why = risk, why
	if a.Publisher == "" {
		a.Publisher = x.signer
		if a.Publisher == "" {
			a.Publisher = x.company
		}
	}
	switch {
	case x.missing:
		a.Missing = true
	case strings.EqualFold(x.sig, "Valid"):
		a.Signature = "valid"
	case strings.EqualFold(x.sig, "NotSigned"):
		a.Signature = "unsigned"
	case x.sig != "":
		a.Signature = "invalid"
	}
	if a.Command == "" {
		a.Command = strings.TrimSpace(quoteIfSpace(x.exe) + " " + x.args)
	}
	return a
}

func quoteIfSpace(s string) string {
	if strings.ContainsAny(s, " \t") {
		return `"` + s + `"`
	}
	return s
}

// lolbins are programs that run other things (StellarHub's _LOLBINS, plus
// the Linux shells and interpreters).
var lolbins = map[string]bool{
	"powershell.exe": true, "pwsh.exe": true, "wscript.exe": true, "cscript.exe": true, "mshta.exe": true,
	"rundll32.exe": true, "regsvr32.exe": true, "cmd.exe": true, "certutil.exe": true, "bitsadmin.exe": true,
	"conhost.exe": true, "msbuild.exe": true, "installutil.exe": true, "forfiles.exe": true,
}

// suspArgs is StellarHub's _SUSP_ARGS (Windows command lines); suspUnix
// is the same idea for Linux ones, where "-e" is an ordinary option.
var (
	suspArgs = regexp.MustCompile(`(?i)(?:^|\s)-(?:e|en|enc|encodedcommand)\s|frombase64string|downloadstring|downloadfile|invoke-expression|` +
		`\biex\b|-w(?:indowstyle)?\s+h(?:idden)?|https?://|\.vbs\b|\.hta\b|javascript:`)
	suspUnix = regexp.MustCompile(`(?i)https?://|base64\s+(?:-d|--decode)|/dev/tcp/|\bnc\s+(?:-\w*e|-c)\b|\|\s*(?:ba)?sh\b|\beval\b`)
)

// windowsCommand is a command line for Windows.
func windowsCommand(exe string) bool {
	l := strings.ToLower(exe)
	return strings.Contains(l, `\`) || strings.HasSuffix(l, ".exe") || len(l) > 1 && l[1] == ':'
}

var winWritable = []string{`\appdata\`, `\users\public\`, `\programdata\`, `\downloads\`}

// tempPlace and writablePlace say whether a lower-case path is in a
// temporary folder, or one any program can write to.
func tempPlace(p string) bool {
	if strings.Contains(p, `\temp\`) || strings.Contains(p, `\tmp\`) {
		return true
	}
	for _, d := range []string{"/tmp/", "/var/tmp/", "/dev/shm/"} {
		if strings.HasPrefix(p, d) {
			return true
		}
	}
	return false
}

func writablePlace(p string) bool {
	for _, w := range winWritable {
		if strings.Contains(p, w) && !strings.Contains(p, `\programdata\microsoft\`) {
			return true
		}
	}
	return strings.HasPrefix(p, "/home/") || strings.HasPrefix(p, "/root/") || strings.Contains(p, "/downloads/")
}

// assess is StellarHub's assess: the risk hint of something that starts by
// itself and the reasons. sig is Windows' signature status ("" on Linux,
// where programs aren't signed). It reads nothing.
func assess(exe, args, sig, signer, company string, missing bool, script *scriptInfo) (core.Risk, []string) {
	var why []string
	pts := 0
	lo := strings.ToLower(exe)
	base := strings.ToLower(baseName(exe))
	lol := lolbins[base] || script != nil
	sk, spath := "", ""
	if script != nil {
		sk, spath = script.kind, script.path
	}
	if missing || sk == "missing" {
		pts += 2
		why = append(why, "Points to a file that no longer exists")
	}
	if lol {
		pts += 2
		app := ""
		if script != nil {
			app = script.app
		}
		switch {
		case (sk == "file" || sk == "missing" || sk == "unknown") && spath != "":
			nm := baseName(spath)
			if isScript(nm) {
				why = append(why, fmt.Sprintf("Runs the script %s through %s", nm, app))
			} else {
				why = append(why, fmt.Sprintf("Runs %s through %s", nm, app))
			}
		case sk == "remote":
			pts += 2
			why = append(why, "Runs something from the internet through "+app)
		case sk == "inline":
			why = append(why, "Runs a command through "+app+", with no script file")
		default:
			why = append(why, "Runs a script or system tool, not a program of its own")
		}
	}
	susp := suspUnix
	if windowsCommand(exe) {
		susp = suspArgs
	}
	if args != "" && susp.MatchString(args) {
		if lol {
			pts += 2
		} else {
			pts++
		}
		why = append(why, "Hidden, encoded or downloaded command")
	}
	places := []string{lo}
	if spath != "" {
		places = append(places, strings.ToLower(spath))
	}
	tmp, wr := false, false
	for _, p := range places {
		tmp = tmp || tempPlace(p)
		wr = wr || writablePlace(p)
	}
	switch {
	case tmp:
		pts += 2
		why = append(why, "Runs from a temporary folder")
	case wr:
		pts++
		why = append(why, "Runs from a folder any program can write to")
	}
	s := strings.ToLower(sig)
	switch s {
	case "notsigned":
		pts += 2
		why = append(why, "Not digitally signed")
	case "hashmismatch", "nottrusted", "incompatible", "unknownerror":
		pts += 3
		why = append(why, "Its digital signature is not valid")
	}
	level := func() core.Risk {
		switch {
		case pts >= 4:
			return core.RiskHigh
		case pts >= 2:
			return core.RiskMedium
		}
		return core.RiskLow
	}
	if script != nil {
		switch {
		case sk == "file" && script.sig == "unsigned":
			pts++
			why = append(why, "The script is not digitally signed")
		case sk == "file" && script.sig == "invalid":
			pts += 3
			why = append(why, "The script's digital signature is not valid")
		case sk == "file" && script.sig == "valid":
			pts = max(0, pts-2)
		}
		return level(), why
	}
	if sig != "" && !missing && signer == "" && company == "" && s != "valid" {
		pts++
		why = append(why, "Unknown publisher")
	}
	if s == "valid" && !lol {
		pts = max(0, pts-2)
	}
	return level(), why
}

var scriptExt = []string{".ps1", ".psm1", ".bat", ".cmd", ".vbs", ".vbe", ".js", ".jse", ".mjs", ".cjs", ".wsf", ".wsh", ".hta",
	".py", ".pyw", ".jar", ".sct", ".sh", ".pl", ".rb"}

func isScript(name string) bool {
	n := strings.ToLower(name)
	for _, e := range scriptExt {
		if strings.HasSuffix(n, e) {
			return true
		}
	}
	return false
}

// baseName is the last part of a Windows or Unix path.
func baseName(p string) string {
	p = strings.Trim(strings.TrimSpace(p), `"'`)
	if i := strings.LastIndexAny(p, `\/`); i >= 0 {
		return p[i+1:]
	}
	return p
}

// --- what a launcher runs ------------------------------------------------------

var launchApps = map[string]string{
	"powershell.exe": "PowerShell", "pwsh.exe": "PowerShell", "cmd.exe": "cmd", "wscript.exe": "Windows Script Host",
	"cscript.exe": "Windows Script Host", "mshta.exe": "mshta", "rundll32.exe": "rundll32", "regsvr32.exe": "regsvr32",
	"py.exe": "Python", "pyw.exe": "Python", "node.exe": "Node.js", "java.exe": "Java", "javaw.exe": "Java",
	"conhost.exe": "conhost", "msbuild.exe": "MSBuild", "installutil.exe": "InstallUtil",
	"sh": "sh", "bash": "bash", "dash": "sh", "zsh": "zsh", "perl": "Perl", "ruby": "Ruby", "node": "Node.js", "java": "Java",
}

var pyExe = regexp.MustCompile(`^pythonw?(\d+(\.\d+)*)?(\.exe)?$`)

// launcherApp names the launcher a program is, or "".
func launcherApp(exe string) string {
	b := strings.ToLower(baseName(exe))
	if b == "" {
		return ""
	}
	if runtime.GOOS == "windows" && !strings.Contains(b, ".") {
		b += ".exe"
	}
	if a, ok := launchApps[b]; ok {
		return a
	}
	if pyExe.MatchString(b) {
		return "Python"
	}
	return ""
}

var remoteRe = regexp.MustCompile(`(?i)^(?:https?|ftps?)://`)

// splitArgs splits a command line the way Windows programs and shells
// read it: spaces separate, double quotes group, a backslash before a quote
// keeps the quote.
func splitArgs(s string) []string {
	var out []string
	var cur strings.Builder
	in, has := false, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '\\' && i+1 < len(s) && s[i+1] == '"':
			cur.WriteByte('"')
			i++
			has = true
		case c == '"':
			in = !in
			has = true
		case (c == ' ' || c == '\t') && !in:
			if has {
				out = append(out, cur.String())
				cur.Reset()
				has = false
			}
		default:
			cur.WriteByte(c)
			has = true
		}
	}
	if has {
		out = append(out, cur.String())
	}
	return out
}

var winVar = regexp.MustCompile(`%([A-Za-z0-9_()]+)%`)

// expand replaces %VAR% and $VAR with their values.
func expand(s string) string {
	s = winVar.ReplaceAllStringFunc(s, func(m string) string {
		if v := os.Getenv(m[1 : len(m)-1]); v != "" {
			return v
		}
		return m
	})
	if strings.Contains(s, "$") && runtime.GOOS != "windows" {
		s = os.ExpandEnv(s)
	}
	return s
}

// systemDirs are where a bare program name is looked for.
func systemDirs() []string {
	if runtime.GOOS == "windows" {
		win := os.Getenv("SystemRoot")
		if win == "" {
			win = `C:\Windows`
		}
		return []string{filepath.Join(win, "System32"), win, filepath.Join(win, `System32\WindowsPowerShell\v1.0`)}
	}
	return []string{"/usr/local/bin", "/usr/bin", "/bin", "/usr/sbin", "/sbin"}
}

func absPath(p string) bool {
	return filepath.IsAbs(p) || strings.HasPrefix(p, `\\`) || len(p) > 2 && p[1] == ':' && (p[2] == '\\' || p[2] == '/')
}

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// here is what a file named on a command line is.
func here(tok string) scriptInfo {
	t := strings.TrimSpace(expand(strings.Trim(strings.TrimSpace(tok), `"'`)))
	switch {
	case t == "":
		return scriptInfo{kind: "inline"}
	case remoteRe.MatchString(t):
		return scriptInfo{kind: "remote", path: t}
	case strings.HasPrefix(strings.ToLower(t), "javascript:") || strings.HasPrefix(strings.ToLower(t), "vbscript:"):
		return scriptInfo{kind: "inline", path: t}
	case absPath(t):
		if isFile(t) {
			return scriptInfo{kind: "file", path: t}
		}
		return scriptInfo{kind: "missing", path: t}
	case strings.ContainsAny(t, `\/`):
		return scriptInfo{kind: "unknown", path: t}
	}
	for _, d := range systemDirs() {
		for _, c := range []string{t, t + ".exe"} {
			if p := filepath.Join(d, c); isFile(p) {
				return scriptInfo{kind: "file", path: p}
			}
		}
	}
	if filepath.Ext(t) != "" {
		return scriptInfo{kind: "unknown", path: t}
	}
	return scriptInfo{kind: "inline", path: t}
}

// launch is what a launcher really runs: its script, a DLL, a command
// written into the entry, or something from the internet. It returns nil
// for a program that isn't a launcher.
func launch(exe, args string) *scriptInfo {
	return launchDepth(exe, args, 0)
}

func launchDepth(exe, args string, depth int) *scriptInfo {
	app := launcherApp(exe)
	if app == "" || depth > 4 {
		return nil
	}
	toks := splitArgs(args)
	low := func(i int) string { return strings.ToLower(toks[i]) }
	set := func(s scriptInfo) *scriptInfo { s.app = app; return &s }
	// next classifies a command line given to cmd /c, a shell's -c, or
	// conhost: another launcher is followed.
	next := func(rest []string) *scriptInfo {
		for len(rest) > 0 {
			w := strings.ToLower(strings.TrimLeft(rest[0], "@"))
			// start's options (/b, /min…), not a path
			opt := strings.HasPrefix(w, "/") && !strings.ContainsAny(w[1:], `/\`)
			if w == "call" || w == "" || w == "start" || opt && len(rest) > 1 {
				rest = rest[1:]
				continue
			}
			break
		}
		if len(rest) == 0 {
			return set(scriptInfo{kind: "inline"})
		}
		if launcherApp(rest[0]) != "" {
			if s := launchDepth(rest[0], strings.Join(quoteAll(rest[1:]), " "), depth+1); s != nil {
				return s
			}
		}
		if remoteRe.MatchString(strings.Join(rest, " ")) && !absPath(rest[0]) {
			return set(scriptInfo{kind: "remote", path: rest[0]})
		}
		return set(here(rest[0]))
	}
	switch app {
	case "PowerShell":
		for i := 0; i < len(toks); i++ {
			w := strings.TrimLeft(low(i), "-/")
			switch {
			case w == "e" || w == "ec" || w == "en" || strings.HasPrefix("encodedcommand", w) && len(w) >= 3:
				return set(scriptInfo{kind: "inline"})
			case w == "c" || strings.HasPrefix("command", w) && len(w) >= 3:
				rest := strings.Join(toks[i+1:], " ")
				if remoteRe.MatchString(rest) || strings.Contains(strings.ToLower(rest), "http") {
					return set(scriptInfo{kind: "remote", path: rest})
				}
				if len(toks) > i+1 && (isScript(toks[i+1]) || absPath(toks[i+1])) {
					return set(here(toks[i+1]))
				}
				return set(scriptInfo{kind: "inline", path: rest})
			case w == "f" || strings.HasPrefix("file", w) && len(w) >= 2 && i+1 < len(toks):
				if i+1 < len(toks) {
					return set(here(toks[i+1]))
				}
			case strings.HasPrefix(toks[i], "-"):
				// a switch; those that take a value skip it
				if strings.HasPrefix("executionpolicy", w) || strings.HasPrefix("windowstyle", w) || w == "ep" || w == "ex" || w == "w" ||
					strings.HasPrefix("workingdirectory", w) || w == "wd" || strings.HasPrefix("version", w) || w == "v" {
					i++
				}
			default:
				return set(here(toks[i]))
			}
		}
		return set(scriptInfo{kind: "inline"})
	case "cmd":
		for i := range toks {
			if w := low(i); w == "/c" || w == "/k" || w == "/r" {
				return next(toks[i+1:])
			}
		}
		return set(scriptInfo{kind: "inline"})
	case "conhost":
		var rest []string
		for i := 0; i < len(toks); i++ {
			if strings.HasPrefix(toks[i], "--") {
				if low(i) == "--width" || low(i) == "--height" || low(i) == "--signal" || low(i) == "--server" {
					i++
				}
				continue
			}
			rest = toks[i:]
			break
		}
		return next(rest)
	case "rundll32":
		if len(toks) == 0 {
			return set(scriptInfo{kind: "inline"})
		}
		dll, _, _ := strings.Cut(strings.Join(toks, " "), ",")
		return set(here(strings.TrimSpace(dll)))
	case "regsvr32":
		var last string
		for _, t := range toks {
			lt := strings.ToLower(t)
			if strings.HasPrefix(lt, "/i:") && remoteRe.MatchString(t[3:]) {
				return set(scriptInfo{kind: "remote", path: t[3:]})
			}
			if !strings.HasPrefix(t, "/") && !strings.HasPrefix(t, "-") {
				last = t
			}
		}
		return set(here(last))
	case "sh", "bash", "zsh":
		for i := range toks {
			if low(i) == "-c" && i+1 < len(toks) {
				return next(splitArgs(toks[i+1]))
			}
			if !strings.HasPrefix(toks[i], "-") {
				return set(here(toks[i]))
			}
		}
		return set(scriptInfo{kind: "inline"})
	case "Java":
		for i := range toks {
			if low(i) == "-jar" && i+1 < len(toks) {
				return set(here(toks[i+1]))
			}
		}
	}
	// Python, Node.js, Perl, Ruby, Windows Script Host, mshta and the rest:
	// -c / -e is a command written into the entry, else the first file.
	for i := range toks {
		w := low(i)
		if w == "-c" || w == "-e" || w == "--eval" {
			return set(scriptInfo{kind: "inline"})
		}
		if strings.HasPrefix(toks[i], "-") || strings.HasPrefix(toks[i], "//") || strings.HasPrefix(toks[i], "/") && !absPath(toks[i]) {
			continue
		}
		return set(here(toks[i]))
	}
	return set(scriptInfo{kind: "inline"})
}

// splitCommand is a command line's program and the rest.
// An unquoted program path with spaces ("C:\Program Files\App\app.exe
// --tray") is read the way Windows' CreateProcess reads it: the shortest
// run of words that names an existing file is the program; when none does,
// everything up to ".exe".
func splitCommand(s string) (string, string) {
	s = strings.TrimSpace(s)
	toks := splitArgs(s)
	if len(toks) == 0 {
		return "", ""
	}
	if !strings.HasPrefix(s, `"`) && strings.Contains(s, " ") {
		words := strings.Split(s, " ")
		for i := 1; i <= len(words); i++ {
			cand := strings.Join(words[:i], " ")
			if !absPath(cand) {
				break
			}
			for _, c := range []string{cand, cand + ".exe"} {
				if isFile(c) {
					return c, strings.TrimSpace(strings.Join(words[i:], " "))
				}
			}
		}
		if i := strings.Index(strings.ToLower(s), ".exe"); i > 0 && absPath(s) && strings.Contains(s[:i], " ") {
			return s[:i+4], strings.TrimSpace(s[i+4:])
		}
	}
	return toks[0], strings.Join(quoteAll(toks[1:]), " ")
}

func quoteAll(ts []string) []string {
	out := make([]string, len(ts))
	for i, t := range ts {
		out[i] = quoteIfSpace(t)
	}
	return out
}

// --- browser extensions ---------------------------------------------------------

var broadPerm = regexp.MustCompile(`^(<all_urls>|(\*|https?|wss?)://\*/.*|file:///\*)$`)

var sensitivePerms = map[string]bool{
	"cookies": true, "history": true, "webRequest": true, "webRequestBlocking": true, "debugger": true, "proxy": true,
	"nativeMessaging": true, "management": true, "clipboardRead": true, "privacy": true, "webNavigation": true,
	"downloads": true, "tabCapture": true, "desktopCapture": true,
}

// extRisk is StellarHub's ext_risk: a browser extension's risk from its
// permissions and where it came from.
func extRisk(perms []string, fromStore, enabled, overrides bool) (core.Risk, []string) {
	var why []string
	pts := 0
	if overrides {
		pts += 2
		why = append(why, "Changes your search engine, home page or new tab")
	}
	for _, p := range perms {
		if broadPerm.MatchString(p) {
			pts += 2
			why = append(why, "Can read and change everything on every website")
			break
		}
	}
	var sens []string
	for _, p := range perms {
		if sensitivePerms[p] {
			sens = append(sens, p)
		}
	}
	if len(sens) > 0 {
		pts += min(2, len(sens))
		why = append(why, "Sensitive permissions: "+strings.Join(sens[:min(4, len(sens))], ", "))
	}
	if !fromStore {
		pts += 2
		why = append(why, "Not installed from the browser's store")
	}
	if !enabled {
		pts = max(0, pts-2)
	}
	switch {
	case pts >= 5:
		return core.RiskHigh, why
	case pts >= 2:
		return core.RiskMedium, why
	}
	return core.RiskLow, why
}

// browserRoot is a Chromium browser's user-data folder.
type browserRoot struct{ name, dir string }

func chromiumRoots() []browserRoot {
	if runtime.GOOS == "windows" {
		la, ad := os.Getenv("LOCALAPPDATA"), os.Getenv("APPDATA")
		return []browserRoot{
			{"Google Chrome", filepath.Join(la, `Google\Chrome\User Data`)}, {"Microsoft Edge", filepath.Join(la, `Microsoft\Edge\User Data`)},
			{"Brave", filepath.Join(la, `BraveSoftware\Brave-Browser\User Data`)}, {"Vivaldi", filepath.Join(la, `Vivaldi\User Data`)},
			{"Opera", filepath.Join(ad, `Opera Software\Opera Stable`)}, {"Opera GX", filepath.Join(ad, `Opera Software\Opera GX Stable`)},
		}
	}
	cfg, err := os.UserConfigDir()
	if err != nil {
		return nil
	}
	return []browserRoot{
		{"Google Chrome", filepath.Join(cfg, "google-chrome")}, {"Chromium", filepath.Join(cfg, "chromium")},
		{"Microsoft Edge", filepath.Join(cfg, "microsoft-edge")}, {"Brave", filepath.Join(cfg, "BraveSoftware", "Brave-Browser")},
		{"Vivaldi", filepath.Join(cfg, "vivaldi")}, {"Opera", filepath.Join(cfg, "opera")},
	}
}

func readJSON(path string, v any) bool {
	b, err := os.ReadFile(path)
	return err == nil && json.Unmarshal(b, v) == nil
}

// extensions lists the browser extensions in every profile.
func extensions() []rawStart {
	var out []rawStart
	for _, br := range chromiumRoots() {
		out = append(out, chromiumExtensions(br)...)
	}
	return append(out, firefoxExtensions()...)
}

func chromiumExtensions(br browserRoot) []rawStart {
	if st, err := os.Stat(br.dir); err != nil || !st.IsDir() {
		return nil
	}
	type profile struct{ dir, name string }
	var profiles []profile
	if st, err := os.Stat(filepath.Join(br.dir, "Extensions")); err == nil && st.IsDir() {
		profiles = append(profiles, profile{br.dir, ""}) // Opera keeps one profile in the root
	} else {
		var ls struct {
			Profile struct {
				InfoCache map[string]struct {
					Name string `json:"name"`
				} `json:"info_cache"`
			} `json:"profile"`
		}
		readJSON(filepath.Join(br.dir, "Local State"), &ls)
		ents, _ := os.ReadDir(br.dir)
		for _, e := range ents {
			full := filepath.Join(br.dir, e.Name())
			if e.IsDir() && isFile(filepath.Join(full, "Preferences")) {
				if st, err := os.Stat(filepath.Join(full, "Extensions")); err == nil && st.IsDir() {
					n := ls.Profile.InfoCache[e.Name()].Name
					if n == "" {
						n = e.Name()
					}
					profiles = append(profiles, profile{full, n})
				}
			}
		}
	}
	type extSetting struct {
		Location       int  `json:"location"`
		ByDefault      bool `json:"was_installed_by_default"`
		ByOEM          bool `json:"was_installed_by_oem"`
		FromWebstore   bool `json:"from_webstore"`
		State          *int `json:"state"`
		DisableReasons any  `json:"disable_reasons"`
	}
	var out []rawStart
	for _, p := range profiles {
		settings := map[string]extSetting{}
		for _, fn := range []string{"Preferences", "Secure Preferences"} {
			var pref struct {
				Extensions struct {
					Settings map[string]json.RawMessage `json:"settings"`
				} `json:"extensions"`
			}
			if !readJSON(filepath.Join(p.dir, fn), &pref) {
				continue
			}
			for k, raw := range pref.Extensions.Settings {
				st := settings[k]
				_ = json.Unmarshal(raw, &st)
				settings[k] = st
			}
		}
		extDir := filepath.Join(p.dir, "Extensions")
		ids, _ := os.ReadDir(extDir)
		for _, id := range ids {
			if !id.IsDir() || id.Name() == "Temp" {
				continue
			}
			st := settings[id.Name()]
			if st.Location == 5 || st.Location == 10 || st.ByDefault || st.ByOEM {
				continue
			}
			vers, _ := os.ReadDir(filepath.Join(extDir, id.Name()))
			vd := ""
			for i := len(vers) - 1; i >= 0; i-- {
				if d := filepath.Join(extDir, id.Name(), vers[i].Name()); isFile(filepath.Join(d, "manifest.json")) {
					vd = d
					break
				}
			}
			if vd == "" {
				continue
			}
			var man struct {
				Name            string            `json:"name"`
				Version         string            `json:"version"`
				DefaultLocale   string            `json:"default_locale"`
				Theme           any               `json:"theme"`
				Permissions     []any             `json:"permissions"`
				HostPermissions []any             `json:"host_permissions"`
				UpdateURL       string            `json:"update_url"`
				SettingsOver    any               `json:"chrome_settings_overrides"`
				URLOver         map[string]string `json:"chrome_url_overrides"`
				ContentScripts  []struct {
					Matches []any `json:"matches"`
				} `json:"content_scripts"`
			}
			if !readJSON(filepath.Join(vd, "manifest.json"), &man) || man.Theme != nil {
				continue
			}
			var perms []string
			seen := map[string]bool{}
			addPerm := func(xs []any) {
				for _, x := range xs {
					if s, ok := x.(string); ok && !seen[s] {
						seen[s] = true
						perms = append(perms, s)
					}
				}
			}
			addPerm(man.Permissions)
			addPerm(man.HostPermissions)
			for _, cs := range man.ContentScripts {
				addPerm(cs.Matches)
			}
			enabled := (st.DisableReasons == nil || st.DisableReasons == float64(0)) && (st.State == nil || *st.State != 0)
			if dr, ok := st.DisableReasons.([]any); ok {
				enabled = len(dr) == 0 && (st.State == nil || *st.State != 0)
			}
			upd := strings.ToLower(man.UpdateURL)
			store := st.FromWebstore
			for _, d := range []string{"google.com", "microsoft.com", "opera.com", "brave.com"} {
				store = store || strings.Contains(upd, d)
			}
			if st.Location == 4 {
				store = false
			}
			over := man.SettingsOver != nil || man.URLOver["newtab"] != ""
			name := extMessage(vd, man.DefaultLocale, man.Name)
			if name == "" {
				name = id.Name()
			}
			where := br.name
			if p.name != "" {
				where += " · " + p.name
			}
			risk, why := extRisk(perms, store, enabled, over)
			out = append(out, rawStart{Autostart: core.Autostart{
				ID: "ext|" + br.name + "|" + p.name + "|" + id.Name(), Kind: "ext", Name: name, Command: id.Name(), Where: where,
				Trigger: "When " + br.name + " is open", Risk: risk, Why: why, Enabled: enabled,
				Note: "Remove or turn it off in " + br.name + "'s extensions page.",
			}})
		}
	}
	return out
}

// extMessage resolves a "__MSG_name__" extension name from its locales.
func extMessage(dir, locale, s string) string {
	if !strings.HasPrefix(s, "__MSG_") || !strings.HasSuffix(s, "__") {
		return s
	}
	key := strings.ToLower(s[6 : len(s)-2])
	for _, loc := range []string{locale, "en", "en_US"} {
		if loc == "" {
			continue
		}
		var m map[string]struct {
			Message string `json:"message"`
		}
		if !readJSON(filepath.Join(dir, "_locales", loc, "messages.json"), &m) {
			continue
		}
		for k, v := range m {
			if strings.ToLower(k) == key && v.Message != "" {
				return v.Message
			}
		}
	}
	return s
}

func firefoxExtensions() []rawStart {
	var root string
	if runtime.GOOS == "windows" {
		root = filepath.Join(os.Getenv("APPDATA"), `Mozilla\Firefox\Profiles`)
	} else if h, err := os.UserHomeDir(); err == nil {
		root = filepath.Join(h, ".mozilla", "firefox")
	}
	if root == "" {
		return nil
	}
	profs, _ := os.ReadDir(root)
	var out []rawStart
	for _, p := range profs {
		var data struct {
			Addons []struct {
				ID       string `json:"id"`
				Type     string `json:"type"`
				Location string `json:"location"`
				IsSystem bool   `json:"isSystem"`
				Active   bool   `json:"active"`
				Source   string `json:"sourceURI"`
				Signed   int    `json:"signedState"`
				Locale   struct {
					Name string `json:"name"`
				} `json:"defaultLocale"`
				Perms struct {
					Permissions []string `json:"permissions"`
					Origins     []string `json:"origins"`
				} `json:"userPermissions"`
			} `json:"addons"`
		}
		if !readJSON(filepath.Join(root, p.Name(), "extensions.json"), &data) {
			continue
		}
		prof := p.Name()
		if _, after, ok := strings.Cut(prof, "."); ok {
			prof = after
		}
		for _, a := range data.Addons {
			if a.Type != "extension" || strings.HasPrefix(a.Location, "app-") || a.IsSystem {
				continue
			}
			perms := append(append([]string{}, a.Perms.Permissions...), a.Perms.Origins...)
			store := strings.Contains(strings.ToLower(a.Source), "addons.mozilla.org") || a.Signed >= 2
			risk, why := extRisk(perms, store, a.Active, false)
			name := a.Locale.Name
			if name == "" {
				name = a.ID
			}
			out = append(out, rawStart{Autostart: core.Autostart{
				ID: "ext|Firefox|" + prof + "|" + a.ID, Kind: "ext", Name: name, Command: a.ID, Where: "Firefox · " + prof,
				Trigger: "When Firefox is open", Risk: risk, Why: why, Enabled: a.Active,
				Note: "Remove or turn it off in Firefox's Add-ons and themes page.",
			}})
		}
	}
	return out
}
