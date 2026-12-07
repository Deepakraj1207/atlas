package updater

import (
	"context"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

// Busy retries: Windows installs one MSI at a time, so an update refused
// for another installation waits for its turn.
var (
	busyTries = 6
	busyWait  = 15 * time.Second
)

var (
	successRE  = regexp.MustCompile(`(?i)Successfully installed|Instalado correctamente|se instaló correctamente`)
	installing = []string{"starting package install", "iniciando la instalación", "installing", "instalando", "запуск установки пакета"}
)

// Install installs one update and records how it went.
func (s *Service) Install(ctx context.Context, it core.UpdItem, interactive bool, report func(core.UpdProgress)) core.UpdResult {
	if report == nil {
		report = func(core.UpdProgress) {}
	}
	var r core.UpdResult
	switch it.Kind {
	case "winget":
		r = s.wingetUpgrade(ctx, it, interactive, report)
	case "wu":
		switch {
		case s.Win == nil:
			r = core.UpdResult{St: "fail", Msg: "Windows Update exists only on Windows."}
		case !s.Win.Admin():
			r = core.UpdResult{St: "admin", Msg: "Needs administrator rights"}
		default:
			r = s.Win.Install(ctx, it.UID, report)
		}
	case "defender":
		if s.Win == nil {
			r = core.UpdResult{St: "fail", Msg: "Defender exists only on Windows."}
		} else {
			report(core.UpdProgress{St: "down", P: .3})
			r = s.Win.Defender(ctx)
		}
	case "pip", "npm":
		r = s.pkgInstall(ctx, it, report)
	default:
		r = core.UpdResult{St: "fail", Msg: "ATLAS doesn't know how to install this."}
	}
	if ctx.Err() != nil && r.St != "done" {
		r = core.UpdResult{St: "cancel", Msg: "Cancelled"}
	}
	switch r.St {
	case "done":
		sum := ""
		switch {
		case it.Kind == "wu":
			sum = it.KB
		case it.To != "" && it.To != "latest":
			sum = "To version " + it.To + "."
		}
		if r.Reboot {
			sum = strings.TrimSpace(sum + " Restart the PC to finish.")
		}
		s.record(core.Activity{Kind: "updater.install", Title: DisplayName(it.Name) + " updated", Outcome: core.OutcomeSuccess, Summary: sum, X: core.Tally{K: "upd", N: 1}})
	case "fail":
		msg := r.Msg
		if r.Info != nil {
			msg = strings.TrimSpace(r.Info.Msg + " " + r.Info.Hint)
		}
		if msg == "" {
			msg = "Something went wrong."
		}
		var det []string
		if r.Info != nil {
			for _, kv := range [][2]string{{"winget code", r.Info.Code}, {"Installer code", r.Info.ICode}, {"Log", r.Info.Log}} {
				if kv[1] != "" {
					det = append(det, kv[0]+": "+kv[1])
				}
			}
		}
		s.record(core.Activity{Kind: "updater.install", Title: DisplayName(it.Name) + " could not be updated", Outcome: core.OutcomeFailed,
			Summary: msg, Details: strings.Join(det, "\n")})
	}
	return r
}

func (s *Service) wingetUpgrade(ctx context.Context, it core.UpdItem, interactive bool, report func(core.UpdProgress)) core.UpdResult {
	exe := s.has("winget")
	if exe == "" {
		return core.UpdResult{St: "fail", Msg: "winget isn't available on this PC."}
	}
	mode := "--silent"
	if interactive {
		mode = "--interactive" // the installer shows its own windows and questions
	}
	args := []string{"upgrade", "--id", it.WID, "--exact", mode, "--accept-package-agreements", "--accept-source-agreements", "--disable-interactivity"}
	if src := strings.ToLower(it.Source); src == "msstore" || src == "winget" {
		args = append(args, "--source", src)
	}
	code, out, err := s.StreamWinget(ctx, exe, args, it.MB, report)
	if ctx.Err() != nil {
		return core.UpdResult{St: "cancel", Msg: "Cancelled"}
	}
	if err != nil {
		return core.UpdResult{St: "fail", Msg: core.Sentence(err.Error())}
	}
	if Succeeded(code, out) {
		return core.UpdResult{St: "done"}
	}
	if RebootOK(code) {
		return core.UpdResult{St: "done", Msg: "Installed. Restart the PC to finish.", Reboot: true}
	}
	info, reboot := Describe(code, out, it.Name, !strings.EqualFold(it.Source, "msstore"))
	if reboot {
		return core.UpdResult{St: "done", Msg: info.Msg, Reboot: true}
	}
	return core.UpdResult{St: "fail", Msg: info.Msg, Info: &info}
}

// StreamWinget runs a winget install or upgrade, reporting the download
// and install phases read from its output. Windows installs one MSI at a
// time: refused for another installation, it waits its turn and tries
// again. mb is the download's size when known. On cancel it returns
// ctx's error.
func (s *Service) StreamWinget(ctx context.Context, exe string, args []string, mb float64, report func(core.UpdProgress)) (int, string, error) {
	phase := "down"
	onText := func(line string) {
		if got, tot, ok := DownloadSizes(line); ok {
			mb = tot
			p := 0.0
			if tot > 0 {
				p = got / tot
			}
			report(core.UpdProgress{St: "down", P: p, MB: tot})
			return
		}
		if m := pctRE.FindStringSubmatch(line); m != nil && phase == "down" {
			n, _ := strconv.Atoi(m[1])
			report(core.UpdProgress{St: "down", P: float64(n) / 100, MB: mb})
			return
		}
		low := strings.ToLower(line)
		for _, w := range installing {
			if strings.Contains(low, w) {
				phase = "inst"
				report(core.UpdProgress{St: "inst", P: 1, MB: mb})
				return
			}
		}
		report(core.UpdProgress{St: phase, P: -1, MB: mb, Line: strings.TrimSpace(line)})
	}
	var code int
	var out string
	for attempt := 0; attempt < busyTries; attempt++ {
		if attempt > 0 {
			report(core.UpdProgress{St: "down", MB: mb}) // its turn: no longer waiting
		}
		var err error
		code, out, err = s.Stream(ctx, onText, exe, args...)
		if ctx.Err() != nil {
			return code, out, ctx.Err()
		}
		if err != nil {
			return code, out, err
		}
		if !busyInstall(code, out) || attempt == busyTries-1 {
			break
		}
		phase = "down"
		report(core.UpdProgress{St: "down", MB: mb, Wait: true})
		select {
		case <-ctx.Done():
			return code, out, ctx.Err()
		case <-time.After(busyWait):
		}
	}
	return code, out, nil
}

// Succeeded says whether winget's answer means the install worked.
func Succeeded(code int, out string) bool { return code == 0 || successRE.MatchString(out) }

// RebootOK: installed, and the PC must restart to finish.
func RebootOK(code int) bool { return wingetRebootOK[HexCode(code)] }

// WingetPath is winget's path, or "" when it isn't on this PC.
func (s *Service) WingetPath() string { return s.has("winget") }

func (s *Service) pkgInstall(ctx context.Context, it core.UpdItem, report func(core.UpdProgress)) core.UpdResult {
	var exe string
	var args []string
	if it.Kind == "pip" {
		exe = s.python()
		args = append([]string{"-m", "pip", "install", "-U", "--disable-pip-version-check"}, it.Pkgs...)
	} else {
		exe = s.has("npm")
		args = []string{"install", "-g"}
		for _, p := range it.Pkgs {
			args = append(args, p+"@latest")
		}
	}
	if exe == "" {
		return core.UpdResult{St: "fail", Msg: it.Kind + " isn't installed."}
	}
	report(core.UpdProgress{St: "inst", P: .3})
	code, out, err := s.Stream(ctx, func(l string) { report(core.UpdProgress{St: "inst", P: -1, Line: strings.TrimSpace(l)}) }, exe, args...)
	if ctx.Err() != nil {
		return core.UpdResult{St: "cancel", Msg: "Cancelled"}
	}
	if err == nil && code == 0 {
		return core.UpdResult{St: "done"}
	}
	msg := lastLine(out, "Failed")
	if len(msg) > 160 {
		msg = msg[:160]
	}
	return core.UpdResult{St: "fail", Msg: msg}
}

// PkgCommand is the command a pip or npm item runs, for the preview.
func PkgCommand(kind string, pkgs []string) string {
	if kind == "pip" {
		return "python -m pip install -U " + strings.Join(pkgs, " ")
	}
	var l []string
	for _, p := range pkgs {
		l = append(l, p+"@latest")
	}
	return "npm install -g " + strings.Join(l, " ")
}

var (
	idName   = regexp.MustCompile(`^([A-Z][A-Za-z]+)\.(\d+(?:\.\d+)*)$`)
	camel    = regexp.MustCompile(`[a-z][A-Z]`)
	splitCam = regexp.MustCompile(`([a-z])([A-Z])`)
	verTail  = regexp.MustCompile(`\s+[-–]\s+v?\d+(?:\.\d+)+\S*\s*(\(.*)?$`)
)

// DisplayName is StellarHub's dn(): no version tacked on the end, and a
// readable name for package IDs.
func DisplayName(name string) string {
	n := strings.TrimSpace(name)
	if m := idName.FindStringSubmatch(n); m != nil && camel.MatchString(m[1]) {
		return splitCam.ReplaceAllString(m[1], "$1 $2") + " " + m[2]
	}
	if loc := verTail.FindStringSubmatchIndex(n); loc != nil {
		rest := ""
		if loc[2] >= 0 {
			rest = " " + n[loc[2]:loc[3]]
		}
		if out := strings.TrimSpace(n[:loc[0]] + rest); out != "" {
			return out
		}
	}
	return n
}

// CleanVersion drops the "> " winget writes when it can't be sure.
func CleanVersion(v string) string { return strings.TrimLeft(strings.TrimSpace(v), "<>~= ") }

func sortPkgs(l []core.DevPkg) {
	sort.Slice(l, func(i, j int) bool { return strings.ToLower(l[i].Name) < strings.ToLower(l[j].Name) })
}
