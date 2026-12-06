package updater

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/deepakraj1207/atlas/internal/core"
)

// What a failed winget install means (StellarHub's wingetfail.py), from
// winget's return codes and the installer's own exit code.

const (
	failDownload    = "The download failed. Check the internet connection and try again."
	failDamaged     = "The downloaded installer is damaged or incomplete. Try again so it downloads again."
	failPolicy      = "Your organization's policies block this installation."
	failCancelled   = "The installation was cancelled."
	failUnsupported = "This app doesn't support this version of Windows or this processor."
	failReinstall   = "This installer can't update the version you have. Uninstall it first, then install it again."
	failComponent   = "A component it needs couldn't be installed."
	failSecurity    = "Windows' security check blocked the installer."
	failCatalog     = "winget couldn't open its catalog. Check the internet connection and try again."
	failAdmin       = "This needs administrator rights. Open ATLAS as administrator and try again."
	failBusy        = "Another installation is running. Try again when it finishes."
)

// wingetRebootOK: installed, a restart finishes it.
var wingetRebootOK = map[string]bool{"0x8A150109": true, "0x8A15010B": true}

// installerFailed: the installer's own failure.
var installerFailed = map[string]bool{"0x8A150006": true, "0x8A150049": true, "0x8A150052": true, "0x8A150108": true, "0x8A150115": true}

// WingetCodes are winget's return codes, from its official table.
var WingetCodes = map[string]string{
	"0x8A150005": failCancelled,
	"0x8A150008": failDownload,
	"0x8A150010": "No installer fits this PC (architecture or Windows version).",
	"0x8A150011": "The downloaded installer didn't match its expected hash, so it wasn't run.",
	"0x8A150014": "winget can't find this package anymore.",
	"0x8A150017": "winget can't find this package anymore.",
	"0x8A150019": failAdmin,
	"0x8A15001B": failPolicy,
	"0x8A15001C": failPolicy,
	"0x8A15002B": "There's no newer version to install anymore.",
	"0x8A15002D": failSecurity,
	"0x8A15002E": failDownload,
	"0x8A15003A": failPolicy,
	"0x8A150045": failCatalog,
	"0x8A15004B": failCatalog,
	"0x8A15004F": "The available version isn't newer than the installed one.",
	"0x8A150056": "This installer refuses to run as administrator. Open ATLAS in normal mode to update it.",
	"0x8A15005B": failDamaged,
	"0x8A15005C": failDamaged,
	"0x8A150060": failSecurity,
	"0x8A150061": "This version is already installed.",
	"0x8A150068": "This app is pinned to its current version in winget.",
	"0x8A15006A": failCancelled,
	"0x8A15006B": failComponent,
	"0x8A15006D": "A service it needs is busy. Try again in a few minutes.",
	"0x8A150077": "The sign-in was cancelled.",
	"0x8A150086": failDownload,
	"0x8A15008E": failReinstall,
	"0x8A150101": "The program is open: close it and try again.",
	"0x8A150102": failBusy,
	"0x8A150103": "Some of its files are in use: close the program and try again.",
	"0x8A150104": "It needs a component that's missing on this PC.",
	"0x8A150105": "There isn't enough free disk space.",
	"0x8A150106": "There isn't enough free memory: close some apps and try again.",
	"0x8A150107": "It needs an internet connection.",
	"0x8A150108": "The installer failed. The publisher's support may help.",
	"0x8A15010A": "Restart the PC, then try again.",
	"0x8A15010C": failCancelled,
	"0x8A15010D": "Another version of this app is already installed.",
	"0x8A15010E": "A newer version is already installed.",
	"0x8A15010F": failPolicy,
	"0x8A150110": failComponent,
	"0x8A150111": "Another app is using it: close that app and try again.",
	"0x8A150113": failUnsupported,
	"0x8A150114": failReinstall,
	"0x80073D02": "The app is open: close it and try again.",
}

// interactiveOK: codes where opening the installer itself is worth a try.
var interactiveOK = map[string]bool{"0x8A150006": true, "0x8A150049": true, "0x8A150052": true, "0x8A150108": true,
	"0x8A150115": true, "0x8A150101": true, "0x8A150103": true}

// installerCodes are the installer's own (MSI) exit codes.
var installerCodes = map[int]string{
	1601: "Windows Installer isn't responding. Restart the PC and try again.",
	1602: failCancelled,
	1612: "Windows couldn't remove the version that's installed now: its original installer is missing.",
	1618: failBusy,
	1619: failDamaged,
	1620: failDamaged,
	1625: failPolicy,
	1633: failUnsupported,
	1638: "Another version of this app is already installed.",
}

const (
	msiFailed     = "%s's own installer failed and undid the changes."
	exeFailed     = "%s's own installer stopped with an error."
	hintClose     = "Close %s if it's open and try again. Restarting the PC can also help."
	hintOpen      = "Try again, or open the installer to see what it says."
	hintUninstall = "Uninstall it with Program Remover, then install it again."
)

// HexCode is winget's exit code as 0x8A15XXXX.
func HexCode(code int) string { return fmt.Sprintf("0x%08X", uint32(code)) }

var (
	exitWords = regexp.MustCompile(`(?i)exit code|c[oó]digo|code de sortie|codice|exit-code|exitcode|退出代码|終了コード|代码|コード|код`)
	exitNum   = regexp.MustCompile(`[:：]\s*(-?\d{1,10}|0x[0-9A-Fa-f]{1,8})\s*\.?\s*$`)
	logPath   = regexp.MustCompile(`(?i)([A-Za-z]:\\[^\r\n<>"|?*]*?\.(?:log|txt))\s*\.?\s*$`)
)

// ParseOutput finds the installer's log and the exit code winget saw it
// return; ok is false when winget printed none.
func ParseOutput(text string) (log string, icode int, ok bool) {
	for _, ln := range strings.Split(text, "\n") {
		s := strings.TrimSpace(ln)
		if s == "" {
			continue
		}
		if m := logPath.FindStringSubmatch(s); m != nil {
			log = m[1]
			continue
		}
		if exitWords.MatchString(s) {
			if m := exitNum.FindStringSubmatch(s); m != nil {
				v := m[1]
				var n int64
				var err error
				if strings.HasPrefix(strings.ToLower(v), "0x") {
					n, err = strconv.ParseInt(v[2:], 16, 64)
				} else {
					n, err = strconv.ParseInt(v, 10, 64)
				}
				if err != nil {
					continue
				}
				if n >= 1<<31 {
					n -= 1 << 32
				}
				icode, ok = int(n), true
			}
		}
	}
	return log, icode, ok
}

func capFirst(s string) string {
	if s == "" || strings.HasPrefix(s, "winget") {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// Describe says why a winget install failed, in plain words. reboot is
// true when it really installed and a restart finishes it.
func Describe(code int, out, name string, interactive bool) (info core.UpdFailInfo, reboot bool) {
	hex := HexCode(code)
	log, icode, hasI := ParseOutput(out)
	info = core.UpdFailInfo{Code: hex, Log: log}
	if hasI {
		info.ICode = strconv.Itoa(icode)
	}
	if hasI && (icode == 3010 || icode == 1641) && WingetCodes[hex] == "" {
		info.Msg = "Installed. Restart the PC to finish."
		return info, true
	}
	app := strings.TrimSpace(name)
	if app == "" {
		app = "the app"
	}
	isMSI := hex == "0x8A150049" || (hasI && icode >= 1600 && icode <= 1699)
	var msg, hint string
	switch {
	case WingetCodes[hex] != "" && !installerFailed[hex]:
		msg = WingetCodes[hex]
	case hasI && icode == 1612:
		msg, hint = installerCodes[1612], hintUninstall
	case hasI && installerCodes[icode] != "":
		msg = installerCodes[icode]
	case isMSI:
		msg = fmt.Sprintf(msiFailed, app)
	case hex == "0x8A150108":
		msg = WingetCodes[hex]
	default:
		msg = fmt.Sprintf(exeFailed, app)
	}
	retry := interactiveOK[hex] || WingetCodes[hex] == ""
	ownFault := (installerFailed[hex] || WingetCodes[hex] == "") && !(hasI && installerCodes[icode] != "")
	if hint == "" {
		switch {
		case ownFault && isMSI:
			hint = fmt.Sprintf(hintClose, app)
		case ownFault && interactive:
			hint = hintOpen
		}
	}
	info.Interactive = interactive && retry && !(hasI && (icode == 1602 || icode == 1618 || icode == 1625 || icode == 1633))
	info.Msg, info.Hint = capFirst(msg), capFirst(hint)
	return info, false
}

// busyInstall: Windows was busy with another installation.
func busyInstall(code int, out string) bool {
	if code == 0 {
		return false
	}
	if HexCode(code) == "0x8A150102" {
		return true
	}
	_, ic, ok := ParseOutput(out)
	return ok && ic == 1618
}
