package updater

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

// WUScript searches Windows Update and reads its history, pause, restart,
// antivirus and version (StellarHub's _WU_SCAN). It only reads.
const WUScript = `$s=New-Object -ComObject Microsoft.Update.Session; $se=$s.CreateUpdateSearcher(); $err=$null; $r=$null
try { $r=$se.Search("IsInstalled=0 and Type='Software' and IsHidden=0") } catch { $err=$_.Exception.HResult }
$ups=@(foreach($u in $r.Updates){ [pscustomobject]@{ id=$u.Identity.UpdateID; title=$u.Title; kb=@($u.KBArticleIDs);
  cats=@($u.Categories | ForEach-Object { $_.Name }); mb=[math]::Round($u.MaxDownloadSize/1MB,1);
  reboot=[bool]($u.InstallationBehavior.RebootBehavior -ne 0); browse=[bool]$u.BrowseOnly; sev=$u.MsrcSeverity; desc=$u.Description } })
$n=$se.GetTotalHistoryCount(); $h=@(if($n){ $se.QueryHistory(0,[math]::Min($n,40)) | ForEach-Object { [pscustomobject]@{ t=$_.Title; d=$_.Date.ToString('o'); rc=[int]$_.ResultCode; hr=$_.HResult } } })
$ux=Get-ItemProperty 'HKLM:\SOFTWARE\Microsoft\WindowsUpdate\UX\Settings' -ErrorAction SilentlyContinue
$mp=Get-MpComputerStatus -ErrorAction SilentlyContinue
$av=@(Get-CimInstance -Namespace root\SecurityCenter2 AntiVirusProduct -ErrorAction SilentlyContinue | ForEach-Object { [pscustomobject]@{ n=$_.displayName } })
$cv=Get-ItemProperty 'HKLM:\SOFTWARE\Microsoft\Windows NT\CurrentVersion'
$cs=Get-CimInstance Win32_ComputerSystem -ErrorAction SilentlyContinue; $bi=Get-CimInstance Win32_BIOS -ErrorAction SilentlyContinue
[pscustomobject]@{ err=$err; updates=$ups; hist=$h; reboot=(New-Object -ComObject Microsoft.Update.SystemInfo).RebootRequired;
  pause=$ux.PauseUpdatesExpiryTime; mpMode="$($mp.AMRunningMode)"; sig=$mp.AntivirusSignatureVersion;
  sigDate=$(if($mp.AntivirusSignatureLastUpdated){$mp.AntivirusSignatureLastUpdated.ToString('o')}else{$null}); av=$av;
  build="$($cv.CurrentBuild).$($cv.UBR)"; ver=$cv.DisplayVersion; prod=$cv.ProductName; maker="$($cs.Manufacturer)".Trim(); bios="$($bi.SMBIOSBIOSVersion)".Trim() } | ConvertTo-Json -Depth 5 -Compress`

// WUInstallScript downloads and installs the updates with these IDs
// (StellarHub's _WU_INSTALL). It prints PHASE| and RESULT| lines.
const WUInstallScript = `$ids = @(%s)
$s=New-Object -ComObject Microsoft.Update.Session; $se=$s.CreateUpdateSearcher()
$r=$se.Search("IsInstalled=0 and Type='Software'")
$col=New-Object -ComObject Microsoft.Update.UpdateColl
foreach($u in $r.Updates){ if($ids -contains $u.Identity.UpdateID){ if(-not $u.EulaAccepted){$u.AcceptEula()}; [void]$col.Add($u) } }
if($col.Count -eq 0){ Write-Output 'RESULT|none'; exit }
$dl=$s.CreateUpdateDownloader(); $dl.Updates=$col; Write-Output 'PHASE|down'; [void]$dl.Download()
Write-Output 'PHASE|inst'; $in=$s.CreateUpdateInstaller(); $in.Updates=$col; $res=$in.Install()
Write-Output ("RESULT|{0}|{1}" -f $res.ResultCode, [int]$res.RebootRequired)`

type wuRaw struct {
	Err     *int64 `json:"err"`
	Updates oneOrMany[struct {
		ID     string            `json:"id"`
		Title  string            `json:"title"`
		KB     oneOrMany[any]    `json:"kb"`
		Cats   oneOrMany[string] `json:"cats"`
		MB     float64           `json:"mb"`
		Reboot bool              `json:"reboot"`
		Browse bool              `json:"browse"`
		Sev    string            `json:"sev"`
		Desc   string            `json:"desc"`
	}] `json:"updates"`
	Hist oneOrMany[struct {
		T  string `json:"t"`
		D  string `json:"d"`
		RC int    `json:"rc"`
		HR int64  `json:"hr"`
	}] `json:"hist"`
	Reboot  bool   `json:"reboot"`
	Pause   string `json:"pause"`
	MpMode  string `json:"mpMode"`
	Sig     string `json:"sig"`
	SigDate string `json:"sigDate"`
	AV      oneOrMany[struct {
		N string `json:"n"`
	}] `json:"av"`
	Build string `json:"build"`
	Ver   string `json:"ver"`
	Prod  string `json:"prod"`
	Maker string `json:"maker"`
	BIOS  string `json:"bios"`
}

// oneOrMany reads a JSON value PowerShell may write as one object or a list.
type oneOrMany[T any] []T

func (o *oneOrMany[T]) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "null" {
		return nil
	}
	if strings.HasPrefix(s, "[") {
		var l []T
		err := json.Unmarshal(b, &l)
		*o = l
		return err
	}
	var one T
	if err := json.Unmarshal(b, &one); err != nil {
		return err
	}
	*o = []T{one}
	return nil
}

var (
	defenderOff = regexp.MustCompile(`(?i)pass?i[vf]|\bnot?\b|\bnon\b|\bpas\b|nicht|未|停止|無効|关闭|пассив|\bне\b|отключ|останов`)
	storeTitle  = regexp.MustCompile(`^9[A-Z0-9]{11}-`)
)

// DefenderRunning: Defender's running mode says it protects the PC, in
// any language, unless it is passive or not running.
func DefenderRunning(mode string) bool {
	low := strings.ToLower(strings.TrimSpace(mode))
	return low != "" && !defenderOff.MatchString(low)
}

// WUCategory sorts a Windows update into security, windows or optional,
// from its categories and title in English, Spanish and Russian.
func WUCategory(title string, cats []string, browse bool, sev string) string {
	c := strings.ToLower(strings.Join(cats, " "))
	t := strings.ToLower(title)
	has := func(s string, w ...string) bool {
		for _, x := range w {
			if strings.Contains(s, x) {
				return true
			}
		}
		return false
	}
	if browse || has(t, "preview", "vista previa", "предварительн") {
		return "optional"
	}
	if has(c, "security", "seguridad", "critical", "crítica", "definition", "definici", "безопасност", "критическ", "определени") ||
		has(t, "malicious", "malintencionado", "вредоносн") || sev != "" {
		return "security"
	}
	return "windows"
}

// ParseWU reads WUScript's answer.
func ParseWU(out string) (core.WinScan, error) {
	i := strings.Index(out, "{")
	if i < 0 {
		return core.WinScan{}, fmt.Errorf("windows Update did not respond")
	}
	var r wuRaw
	if err := json.Unmarshal([]byte(out[i:]), &r); err != nil {
		return core.WinScan{}, fmt.Errorf("windows Update did not respond")
	}
	// A failed search is an error, never "no updates".
	if r.Err != nil {
		return core.WinScan{}, fmt.Errorf("windows Update returned 0x%08X", uint32(*r.Err))
	}
	var w core.WinScan
	for _, u := range r.Updates {
		cat := WUCategory(u.Title, u.Cats, u.Browse, u.Sev)
		kb := ""
		if len(u.KB) > 0 && u.KB[0] != nil {
			kb = "KB" + fmt.Sprint(u.KB[0])
		}
		it := core.UpdItem{ID: "wu:" + u.ID, UID: u.ID, Kind: "wu", Name: storeTitle.ReplaceAllString(u.Title, ""), Pub: "Windows Update",
			To: kb, KB: kb, Cat: cat, Optional: cat == "optional", MB: u.MB, Admin: true, Reboot: u.Reboot}
		if cat == "optional" {
			it.Cat = "windows"
		}
		if u.Desc != "" {
			it.Notes = []string{u.Desc}
		}
		w.Updates = append(w.Updates, it)
	}
	seen := map[string]bool{}
	for _, h := range r.Hist {
		k := h.T + "|" + firstN(h.D, 16)
		if seen[k] {
			continue
		}
		seen[k] = true
		d, _ := time.Parse(time.RFC3339, h.D)
		w.History = append(w.History, core.WUHistory{Title: storeTitle.ReplaceAllString(h.T, ""), Date: d, OK: h.RC == 2 || h.RC == 3,
			Code: fmt.Sprintf("0x%08X", uint32(h.HR))})
	}
	var others []string
	for _, a := range r.AV {
		if a.N != "" && !strings.Contains(strings.ToLower(a.N), "defender") {
			others = append(others, a.N)
		}
	}
	sd, _ := time.Parse(time.RFC3339, r.SigDate)
	w.Defender = core.DefenderState{On: DefenderRunning(r.MpMode), Mode: strings.TrimSpace(r.MpMode), Sig: r.Sig, SigDate: sd, Others: others}
	w.Reboot = r.Reboot
	if p, err := time.Parse(time.RFC3339, r.Pause); err == nil {
		w.Pause = p
	}
	w.Build, w.Version, w.Product, w.Maker, w.BIOS = r.Build, r.Ver, r.Prod, r.Maker, r.BIOS
	if w.Product == "" {
		w.Product = "Windows"
	}
	// The registry still says "Windows 10" on Windows 11.
	if b, err := strconv.Atoi(strings.SplitN(w.Build, ".", 2)[0]); err == nil && b >= 22000 {
		w.Product = strings.Replace(w.Product, "Windows 10", "Windows 11", 1)
	}
	return w, nil
}

func firstN(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// ParseWUInstall reads WUInstallScript's RESULT line.
func ParseWUInstall(line string, r *core.UpdResult) {
	parts := strings.Split(strings.TrimSpace(line), "|")
	if len(parts) < 2 || parts[0] != "RESULT" {
		return
	}
	if parts[1] == "none" {
		*r = core.UpdResult{St: "fail", Msg: "It's no longer available."}
		return
	}
	if parts[1] == "2" || parts[1] == "3" {
		*r = core.UpdResult{St: "done", Reboot: len(parts) > 2 && parts[2] == "1"}
		return
	}
	*r = core.UpdResult{St: "fail", Msg: "Windows Update returned code " + parts[1] + "."}
}
