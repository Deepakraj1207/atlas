//go:build windows

package security

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/winps"
)

// tasksScript lists scheduled tasks and automatic services. It only reads.
const tasksScript = `$o=@{t=@();s=@()}
try{$o.t=@(Get-ScheduledTask -ErrorAction Stop|%{$a=@($_.Actions|?{$_.Execute})|select -First 1;if($a){
$tc=@($_.Triggers|%{$_.CimClass.CimClassName});[pscustomobject]@{p=$_.TaskPath+$_.TaskName;n=$_.TaskName;e=[string]$a.Execute;a=[string]$a.Arguments;
on=([string]$_.State -ne 'Disabled');l=($tc -contains 'MSFT_TaskLogonTrigger');b=($tc -contains 'MSFT_TaskBootTrigger')}}})}catch{$o.te=$_.Exception.Message}
try{$o.s=@(Get-CimInstance Win32_Service -Filter "StartMode='Auto'" -ErrorAction Stop|%{[pscustomobject]@{n=$_.Name;d=$_.DisplayName;p=[string]$_.PathName}})}catch{$o.se=$_.Exception.Message}
$o|ConvertTo-Json -Depth 4 -Compress`

// sigScript reads, for each file listed in the file it is given, its
// signature and publisher. Files marked "c|" only get the publisher
// (Windows' own services: checking every signature would be slow).
const sigScript = `$r=@{};foreach($l in Get-Content -LiteralPath $args[0] -Encoding UTF8){$c=$l.StartsWith('c|');$f=$l.Substring(2)
$x=@{c=''};try{$x.c=[string](Get-Item -LiteralPath $f -ErrorAction Stop).VersionInfo.CompanyName}catch{}
if(-not $c){try{$s=Get-AuthenticodeSignature -LiteralPath $f -ErrorAction Stop;$x.s=[string]$s.Status;if($s.SignerCertificate){$x.n=$s.SignerCertificate.GetNameInfo(0,$false)}}catch{}}
$r[$f]=$x};$r|ConvertTo-Json -Depth 3 -Compress`

type psTask struct {
	Path  string `json:"p"`
	Name  string `json:"n"`
	Exe   string `json:"e"`
	Args  string `json:"a"`
	On    bool   `json:"on"`
	Logon bool   `json:"l"`
	Boot  bool   `json:"b"`
}

type psService struct {
	Name    string `json:"n"`
	Display string `json:"d"`
	Path    string `json:"p"`
}

type psSig struct {
	Company string `json:"c"`
	Status  string `json:"s"`
	Signer  string `json:"n"`
}

func winDir() string {
	if d := os.Getenv("SystemRoot"); d != "" {
		return d
	}
	return `C:\Windows`
}

func within(path, dir string) bool {
	p, d := strings.ToLower(filepath.Clean(path)), strings.ToLower(filepath.Clean(dir))
	return strings.HasPrefix(p, d+`\`)
}

// resolveExe expands and places a program named in a task or service.
func resolveExe(exe string) string {
	e := strings.TrimSpace(expand(strings.Trim(strings.TrimSpace(exe), `"`)))
	if e == "" || absPath(e) {
		return e
	}
	if s := here(e); s.kind == "file" {
		return s.path
	}
	if p, err := exec.LookPath(e); err == nil {
		return p
	}
	return e
}

func (winPlatform) autostarts(ctx context.Context) ([]rawStart, bool, []string) {
	var problems []string
	var ps struct {
		Tasks    []psTask    `json:"t"`
		Services []psService `json:"s"`
		TaskErr  string      `json:"te"`
		SvcErr   string      `json:"se"`
	}
	if err := winps.JSON(ctx, tasksScript, &ps); err != nil {
		problems = append(problems, "Couldn't list scheduled tasks and services: "+err.Error())
	}
	if ps.TaskErr != "" {
		problems = append(problems, "Scheduled tasks: "+ps.TaskErr)
	}
	if ps.SvcErr != "" {
		problems = append(problems, "Services: "+ps.SvcErr)
	}
	var items []rawStart
	win := winDir()

	for _, t := range ps.Tasks {
		exe := resolveExe(t.Exe)
		inMS := strings.HasPrefix(strings.ToLower(t.Path), `\microsoft\`)
		if inMS && (exe == "" || within(exe, win)) {
			// Windows' own tasks run Windows' own files; one that has a
			// launcher run a file from elsewhere is not Windows' own.
			s := launch(exe, t.Args)
			if s == nil || (s.kind != "file" && s.kind != "missing") || within(s.path, win) {
				continue
			}
		}
		trig := "On a schedule or event"
		switch {
		case t.Logon:
			trig = "At sign-in"
		case t.Boot:
			trig = "At startup"
		}
		items = append(items, rawStart{Autostart: core.Autostart{
			ID: "task|" + t.Path, Kind: "task", Name: t.Name, Where: t.Path, Trigger: trig, Enabled: t.On, CanToggle: true,
		}, exe: exe, args: t.Args, hides: inMS})
	}

	for _, s := range ps.Services {
		exe, args := splitCommand(s.Path)
		exe = resolveExe(exe)
		if strings.EqualFold(baseName(exe), "svchost.exe") {
			dll := regString(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Services\`+s.Name+`\Parameters`, "ServiceDll")
			if dll == "" {
				continue
			}
			exe, args = expand(dll), ""
		}
		if launcherApp(exe) == "" {
			args = ""
		}
		name := s.Display
		if name == "" || strings.HasPrefix(name, "@") {
			name = s.Name
		}
		items = append(items, rawStart{Autostart: core.Autostart{
			ID: "service|" + s.Name, Kind: "service", Name: name, Where: s.Name, Trigger: "At startup", Enabled: true,
			Note: "Change it in Super Optimizer › Services, or in Windows' Services app.",
		}, exe: exe, args: args})
	}

	me := currentSID()
	for _, r := range runEntries(me) {
		exe, args := splitCommand(r.cmd)
		it := rawStart{Autostart: core.Autostart{
			ID: "run|" + r.where + "|" + r.name, Kind: "run", Name: r.name, Where: r.where, User: r.user, Enabled: true,
			Trigger: "At sign-in", Command: r.cmd,
		}, exe: resolveExe(exe), args: args, normal: r.normal, policy: r.kind == "policy"}
		if r.kind == "runonce" {
			it.Trigger = "Once, at the next sign-in"
		}
		if r.normal {
			it.Note = "Turn it off in Super Optimizer › Startup."
		} else {
			it.Note = "Remove it with the program that added it, or in the registry at " + r.where + "."
		}
		items = append(items, it)
	}

	hooks := winHooks()
	for _, h := range hooks {
		exe, args := splitCommand(h.cmd)
		items = append(items, rawStart{Autostart: core.Autostart{
			ID: "hook|" + h.where + "|" + h.name, Kind: "hook", Name: h.name, Where: h.where, Trigger: h.why, Enabled: true,
			Command: h.cmd, Note: "Put it back to Windows' default in the registry at " + h.where + ", or ask an expert.",
		}, exe: resolveExe(exe), args: args, basePts: h.pts, baseWhy: []string{h.why}})
	}

	// What each launcher really runs, and every file's signature.
	files := map[string]bool{} // path → only the publisher is needed
	for i := range items {
		it := &items[i]
		it.missing = absPath(it.exe) && !isFile(it.exe)
		it.script = launch(it.exe, it.args)
		if absPath(it.exe) && !it.missing {
			co := it.Kind == "service" && within(it.exe, win)
			if prev, ok := files[it.exe]; ok {
				co = co && prev
			}
			files[it.exe] = co
		}
		if it.script != nil && it.script.kind == "file" {
			files[it.script.path] = false
		}
	}
	sigs, err := signatures(ctx, files)
	if err != nil {
		problems = append(problems, "Couldn't check digital signatures: "+err.Error())
	}
	var out []rawStart
	for _, it := range items {
		sg := sigs[strings.ToLower(it.exe)]
		it.sig, it.signer, it.company = sg.Status, sg.Signer, sg.Company
		if it.script != nil && it.script.kind == "file" {
			switch ss := sigs[strings.ToLower(it.script.path)].Status; {
			case strings.EqualFold(ss, "Valid"):
				it.script.sig = "valid"
			case strings.EqualFold(ss, "NotSigned"):
				it.script.sig = "unsigned"
			case ss != "":
				it.script.sig = "invalid"
			}
		}
		switch it.Kind {
		case "service":
			// Windows' own services, run from its folder, aren't listed.
			if within(it.exe, win) && strings.Contains(strings.ToLower(it.company), "microsoft") && it.script == nil {
				continue
			}
		case "task":
			if it.hides {
				probe := it.exe
				if it.script != nil && it.script.kind == "file" {
					probe = it.script.path
				}
				ps := sigs[strings.ToLower(probe)]
				// A Microsoft-signed file in Microsoft's folder is Windows' own.
				it.hides = !(strings.EqualFold(ps.Status, "Valid") && strings.Contains(strings.ToLower(ps.Signer), "microsoft"))
			}
		}
		out = append(out, it)
	}
	out = append(out, extensions()...)
	return out, len(hooks) == 0, problems
}

// signatures checks files in one PowerShell run.
func signatures(ctx context.Context, files map[string]bool) (map[string]psSig, error) {
	out := map[string]psSig{}
	if len(files) == 0 {
		return out, nil
	}
	tmp, err := os.CreateTemp("", "atlas-sig-*.txt")
	if err != nil {
		return out, err
	}
	defer os.Remove(tmp.Name())
	for f, companyOnly := range files {
		mark := "s|"
		if companyOnly {
			mark = "c|"
		}
		fmt.Fprintln(tmp, mark+f)
	}
	tmp.Close()
	var raw map[string]psSig
	err = winps.JSON(ctx, "& {"+sigScript+"} "+winps.Quote(tmp.Name()), &raw)
	for k, v := range raw {
		out[strings.ToLower(k)] = v
	}
	return out, err
}

func regString(root registry.Key, path, name string) string {
	k, err := registry.OpenKey(root, path, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	s, _, err := k.GetStringValue(name)
	if err != nil {
		return ""
	}
	return s
}

func regDword(root registry.Key, path, name string, access uint32) (uint64, bool) {
	k, err := registry.OpenKey(root, path, registry.QUERY_VALUE|access)
	if err != nil {
		return 0, false
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue(name)
	return v, err == nil
}

func currentSID() string {
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return ""
	}
	return u.User.Sid.String()
}

type runEntry struct {
	where, name, cmd, kind, user string
	normal                       bool
}

// runEntries reads the Run, RunOnce and policy Run keys for the computer
// and for every signed-in user.
func runEntries(me string) []runEntry {
	keys := []struct{ path, kind string }{
		{`Software\Microsoft\Windows\CurrentVersion\Run`, "run"},
		{`Software\Microsoft\Windows\CurrentVersion\RunOnce`, "runonce"},
		{`Software\Microsoft\Windows\CurrentVersion\Policies\Explorer\Run`, "policy"},
	}
	var out []runEntry
	read := func(root registry.Key, path string, access uint32, where, kind, user string, normal bool) {
		k, err := registry.OpenKey(root, path, registry.QUERY_VALUE|access)
		if err != nil {
			return
		}
		defer k.Close()
		names, _ := k.ReadValueNames(-1)
		for _, n := range names {
			v, _, err := k.GetStringValue(n)
			if err != nil || n == "" {
				continue
			}
			out = append(out, runEntry{where: where, name: n, cmd: v, kind: kind, user: user, normal: normal && kind == "run"})
		}
	}
	for _, k := range keys {
		read(registry.LOCAL_MACHINE, k.path, registry.WOW64_64KEY, `HKLM\`+k.path, k.kind, "All users", true)
		read(registry.LOCAL_MACHINE, k.path, registry.WOW64_32KEY, `HKLM\`+strings.Replace(k.path, `Software\`, `Software\WOW6432Node\`, 1), k.kind, "All users", true)
	}
	uk, err := registry.OpenKey(registry.USERS, "", registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return out
	}
	sids, _ := uk.ReadSubKeyNames(-1)
	uk.Close()
	for _, sid := range sids {
		if strings.HasSuffix(sid, "_Classes") || sid == ".DEFAULT" {
			continue
		}
		hive, user := `HKU\`+sid, sidLabel(sid)
		if sid == me {
			hive, user = "HKCU", "You"
		}
		for _, k := range keys {
			read(registry.USERS, sid+`\`+k.path, 0, hive+`\`+k.path, k.kind, user, sid == me)
		}
	}
	return out
}

func sidLabel(sid string) string {
	switch sid {
	case "S-1-5-18":
		return "System"
	case "S-1-5-19":
		return "Local service"
	case "S-1-5-20":
		return "Network service"
	}
	s, err := windows.StringToSid(sid)
	if err != nil {
		return sid
	}
	acct, dom, _, err := s.LookupAccount("")
	if err != nil {
		return sid
	}
	if dom != "" {
		return dom + `\` + acct
	}
	return acct
}

type winHook struct {
	name, cmd, where, why string
	pts                   int
}

const (
	winlogon = `SOFTWARE\Microsoft\Windows NT\CurrentVersion\Winlogon`
	ifeo     = `SOFTWARE\Microsoft\Windows NT\CurrentVersion\Image File Execution Options`
	spe      = `SOFTWARE\Microsoft\Windows NT\CurrentVersion\SilentProcessExit`
	appinit  = `SOFTWARE\Microsoft\Windows NT\CurrentVersion\Windows`
)

// winHooks is StellarHub's _hooks: Winlogon, AppInit and debugger hijacks,
// only where they differ from Windows' defaults.
func winHooks() []winHook {
	var out []winHook
	str := func(root registry.Key, path, name string, access uint32) string {
		k, err := registry.OpenKey(root, path, registry.QUERY_VALUE|access)
		if err != nil {
			return ""
		}
		defer k.Close()
		s, _, _ := k.GetStringValue(name)
		return strings.TrimSpace(s)
	}
	if sh := str(registry.LOCAL_MACHINE, winlogon, "Shell", registry.WOW64_64KEY); sh != "" && !strings.EqualFold(sh, "explorer.exe") && !strings.EqualFold(sh, `c:\windows\explorer.exe`) {
		out = append(out, winHook{"Winlogon Shell", sh, `HKLM\` + winlogon, "Windows starts this instead of the normal desktop", 4})
	}
	ui := strings.ToLower(strings.TrimRight(str(registry.LOCAL_MACHINE, winlogon, "Userinit", registry.WOW64_64KEY), ","))
	switch ui {
	case "", `c:\windows\system32\userinit.exe`, "userinit.exe", `%systemroot%\system32\userinit.exe`:
	default:
		out = append(out, winHook{"Winlogon Userinit", ui, `HKLM\` + winlogon, "Runs extra programs every time someone signs in", 4})
	}
	if cu := str(registry.CURRENT_USER, strings.Replace(winlogon, "SOFTWARE", "Software", 1), "Shell", 0); cu != "" {
		out = append(out, winHook{"Winlogon Shell", cu, `HKCU\` + winlogon, "Windows starts this instead of the normal desktop", 4})
	}
	for _, view := range []uint32{registry.WOW64_64KEY, registry.WOW64_32KEY} {
		if dlls := str(registry.LOCAL_MACHINE, appinit, "AppInit_DLLs", view); dlls != "" {
			if v, ok := regDword(registry.LOCAL_MACHINE, appinit, "LoadAppInit_DLLs", view); ok && v == 1 {
				out = append(out, winHook{"AppInit_DLLs", dlls, `HKLM\` + appinit, "Loads into every program that starts", 3})
			}
		}
		for _, x := range []struct{ base, value, name, why string }{
			{ifeo, "Debugger", "Debugger for %s", "Runs instead of %s whenever it is opened"},
			{spe, "MonitorProcess", "Exit monitor for %s", "Runs every time %s closes"},
		} {
			k, err := registry.OpenKey(registry.LOCAL_MACHINE, x.base, registry.ENUMERATE_SUB_KEYS|view)
			if err != nil {
				continue
			}
			subs, _ := k.ReadSubKeyNames(-1)
			k.Close()
			for _, sub := range subs {
				if v := str(registry.LOCAL_MACHINE, x.base+`\`+sub, x.value, view); v != "" {
					out = append(out, winHook{fmt.Sprintf(x.name, sub), v, `HKLM\` + x.base + `\` + sub, fmt.Sprintf(x.why, sub), 3})
				}
			}
		}
	}
	seen := map[string]bool{}
	uniq := out[:0]
	for _, h := range out {
		k := h.name + "|" + strings.ToLower(h.cmd)
		if !seen[k] {
			seen[k] = true
			uniq = append(uniq, h)
		}
	}
	return uniq
}

func (winPlatform) setAutostart(ctx context.Context, a core.Autostart, on bool) error {
	if a.Kind != "task" {
		return errors.New("ATLAS only turns scheduled tasks on and off here")
	}
	flag := map[bool]string{true: "/ENABLE", false: "/DISABLE"}[on]
	cmd := exec.CommandContext(ctx, "schtasks.exe", "/Change", "/TN", a.Where, flag)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if strings.Contains(strings.ToLower(msg), "access is denied") {
			return errors.New("it needs administrator rights: start ATLAS as administrator")
		}
		if msg == "" {
			msg = err.Error()
		}
		return errors.New(msg)
	}
	return nil
}
