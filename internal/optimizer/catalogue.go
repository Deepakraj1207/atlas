package optimizer

import (
	"fmt"
	"slices"
	"strings"

	"github.com/deepakraj1207/atlas/internal/core"
)

const (
	auto     = core.StartAuto
	manual   = core.StartManual
	disabled = core.StartDisabled
)

// windowsServices is StellarHub's services catalogue, in its order.
var windowsServices = []entry{
	{id: "DiagTrack", units: []string{"DiagTrack"}, name: "Windows telemetry", desc: "Sends usage and diagnostic data to Microsoft.", bal: disabled, max: disabled},
	{id: "dmwappushservice", units: []string{"dmwappushservice"}, name: "Telemetry messages (WAP Push)", desc: "Helps telemetry receive messages.", bal: disabled, max: disabled},
	{id: "Fax", units: []string{"Fax"}, name: "Fax", desc: "Send and receive faxes.", bal: disabled, max: disabled},
	{id: "RetailDemo", units: []string{"RetailDemo"}, name: "Retail demo mode", desc: "Only used by display PCs in stores.", bal: disabled, max: disabled},
	{id: "MapsBroker", units: []string{"MapsBroker"}, name: "Downloaded maps", desc: "Updates offline maps for the Maps app.", bal: manual, max: disabled},
	{id: "RemoteRegistry", units: []string{"RemoteRegistry"}, name: "Remote registry", desc: "Lets another computer change this PC's registry.", bal: disabled, max: disabled},
	{id: "WerSvc", units: []string{"WerSvc"}, name: "Error reporting", desc: "Sends reports to Microsoft when something fails.", max: disabled},
	{id: "Spooler", units: []string{"Spooler"}, name: "Print spooler", desc: "Needed to print.", bal: manual, max: disabled, printers: true},
	{id: "SysMain", units: []string{"SysMain"}, name: "SysMain (app preloading)", desc: "Loads the apps you use most into memory. On a fast SSD it's barely noticeable.", max: manual},
	{id: "WSearch", units: []string{"WSearch"}, name: "Search indexing", desc: "Builds the index that makes file search instant.", max: manual, warn: "Searching for files from Start will be slower."},
	{id: "Xbox", units: []string{"XblAuthManager", "XblGameSave", "XboxNetApiSvc", "XboxGipSvc"}, name: "Xbox services", desc: "Xbox Live sign-in, saved games and networking.", max: manual,
		warn: "If you play with Game Pass, use the Xbox app, Game Bar or an Xbox controller, leave them on (Xbox Accessory Management is what controllers and Game Bar rely on)."},
	{id: "lfsvc", units: []string{"lfsvc"}, name: "Geolocation", desc: "Gives your location to apps that ask for it.", max: disabled, warn: "Apps that use your location will no longer know it."},
	{id: "PhoneSvc", units: []string{"PhoneSvc"}, name: "Phone service", desc: "Calls from the PC through your phone.", max: manual},
	{id: "WbioSrvc", units: []string{"WbioSrvc"}, name: "Biometrics", desc: "Windows Hello fingerprint and face recognition.", warn: "If you sign in with your fingerprint or face, don't touch it."},
}

// linuxServices is the same idea with the services Linux desktops start:
// what most people surely don't use in Balanced, what has a cost in
// Maximum. Manual means it starts only when something asks for it
// (systemctl disable); Disabled means it can't start (systemctl mask).
var linuxServices = []entry{
	{id: "cups", units: []string{"cups.service", "cups-browsed.service"}, name: "Printing (CUPS)", desc: "Needed to print.", bal: manual, max: disabled, printers: true},
	{id: "kerneloops", units: []string{"kerneloops.service"}, name: "Kernel crash reports", desc: "Sends reports of kernel failures to kerneloops.org.", bal: disabled, max: disabled},
	{id: "whoopsie", units: []string{"whoopsie.service", "apport.service"}, name: "Error reporting", desc: "Sends reports to your distribution when something fails.", max: disabled},
	{id: "ModemManager", units: []string{"ModemManager.service"}, name: "Mobile broadband modems", desc: "Connects through a SIM card or a USB modem.", max: manual, warn: "If you connect through a SIM card or a phone plugged in by USB, leave it on."},
	{id: "avahi", units: []string{"avahi-daemon.service", "avahi-daemon.socket"}, name: "Network discovery (Avahi)", desc: "Finds printers, speakers and shared folders on your network.", max: manual, warn: "Network printers and shared folders may no longer show up by themselves."},
	{id: "geoclue", units: []string{"geoclue.service"}, name: "Geolocation", desc: "Gives your location to apps that ask for it.", max: disabled, warn: "Apps that use your location will no longer know it."},
	{id: "bluetooth", units: []string{"bluetooth.service"}, name: "Bluetooth", desc: "Wireless headphones, mice, keyboards and phones.", warn: "If you use anything wireless through Bluetooth, don't touch it."},
}

// realPrinters drops virtual printers (PDF, XPS, OneNote, fax…), which
// don't need the print spooler to be useful, as in StellarHub.
func realPrinters(names []string) []string {
	virt := []string{"pdf", "xps", "onenote", "fax", "anydesk", "send to", "evernote", "snagit", "cutepdf", "writer"}
	var out []string
	for _, n := range names {
		l := strings.ToLower(n)
		if n != "" && !slices.ContainsFunc(virt, func(v string) bool { return strings.Contains(l, v) }) {
			out = append(out, n)
		}
	}
	return out
}

// ---- Windows commands ----

func scStart(s core.ServiceStart, delayed bool) string {
	switch s {
	case core.StartAuto:
		if delayed {
			return "delayed-auto"
		}
		return "auto"
	case core.StartDisabled:
		return "disabled"
	}
	return "demand"
}

// scSet is StellarHub's services_apply: the start type, and a disabled
// service is stopped too (as Stop-Service -Force; it may not stop).
func scSet(u unit, to core.ServiceStart) []core.Command {
	cmds := []core.Command{{Program: "sc.exe", Args: []string{"config", u.Name, "start=", scStart(to, false)}}}
	switch {
	case to == core.StartDisabled && u.Running:
		cmds = append(cmds, core.Command{Program: "sc.exe", Args: []string{"stop", u.Name}, OKCodes: []int{0, 1051, 1052, 1061, 1062}})
	case to == core.StartAuto && !u.Running:
		cmds = append(cmds, core.Command{Program: "sc.exe", Args: []string{"start", u.Name}, OKCodes: []int{0, 1056}})
	}
	return cmds
}

// scRestore is StellarHub's _restore_service: the start type (delayed
// included), and started again if it was running.
func scRestore(u unit) []core.Command {
	cmds := []core.Command{{Program: "sc.exe", Args: []string{"config", u.Name, "start=", scStart(u.Start, u.Delayed)}}}
	if u.Start == core.StartAuto || u.Running && u.Start != core.StartDisabled {
		cmds = append(cmds, core.Command{Program: "sc.exe", Args: []string{"start", u.Name}, OKCodes: []int{0, 1056}})
	}
	return cmds
}

func ps(script string) core.Command {
	return core.Command{Program: "powershell.exe", Args: []string{"-NoProfile", "-ExecutionPolicy", "Bypass", "-Command", script}}
}

// wuScript stops the Windows Update services, renames their caches, keeps
// only the newest renamed copy and always starts the services again.
const wuScript = `$ErrorActionPreference='Continue'
$svc='wuauserv','cryptSvc','bits','msiserver'
$was=@{};foreach($s in $svc){$was[$s]=((Get-Service $s -ErrorAction SilentlyContinue).Status -eq 'Running')}
try{
 foreach($s in $svc){Write-Host "Stopping $s";net stop $s /y | Out-Host}
 $stamp=Get-Date -Format yyyyMMddHHmmss
 foreach($d in "$env:WINDIR\SoftwareDistribution","$env:WINDIR\System32\catroot2"){
  Write-Host "Renaming $d"
  try{Rename-Item -LiteralPath $d -NewName ((Split-Path $d -Leaf)+".old-$stamp") -ErrorAction Stop;Write-Host "$d -> $(Split-Path $d -Leaf).old-$stamp"}catch{Write-Host "Couldn't rename ${d}: $($_.Exception.Message)"}
  Get-ChildItem -Directory -Path "$d.old-*" -ErrorAction SilentlyContinue|Sort-Object Name|Select-Object -SkipLast 1|%{Remove-Item -Recurse -Force -LiteralPath $_.FullName -ErrorAction SilentlyContinue;Write-Host "Deleted the older copy $($_.Name)"}
 }
}finally{
 [array]::Reverse($svc)
 foreach($s in $svc){if($s -eq 'msiserver' -and -not $was[$s]){continue};Write-Host "Starting $s";net start $s | Out-Host}
}
Write-Host 'Windows Update is ready to search again.'`

// netSaveScript saves every adapter's IP and DNS settings before the
// network reset; it fails (and the reset doesn't run) when it can't.
func netSaveScript(dir string) string {
	return `$ErrorActionPreference='Stop'
$d=Join-Path ` + quotePS(dir) + ` (Get-Date -Format yyyyMMdd-HHmmss)
New-Item -ItemType Directory -Force -Path $d | Out-Null
$dump=netsh interface ip dump | Out-String
$show=netsh interface ip show config | Out-String
if(-not $dump.Trim() -or -not $show.Trim()){Remove-Item -Recurse -Force $d;throw "Windows didn't give the network configuration. The reset was cancelled."}
Set-Content -Encoding UTF8 -Path (Join-Path $d 'restore.netsh') -Value $dump
Set-Content -Encoding UTF8 -Path (Join-Path $d 'adapters.txt') -Value $show
Write-Host "Your network settings (static IP, DNS) were saved in $d. To put them back, run 'netsh -f restore.netsh' from there as administrator."`
}

// iconsScript rebuilds the icon and thumbnail caches (and the font cache
// as administrator) and opens File Explorer again.
const iconsScript = `Write-Host 'Closing File Explorer'
taskkill /f /im explorer.exe | Out-Null
Start-Sleep -Milliseconds 600
$n=0
foreach($p in "$env:LOCALAPPDATA\Microsoft\Windows\Explorer\iconcache_*.db","$env:LOCALAPPDATA\Microsoft\Windows\Explorer\thumbcache_*.db","$env:LOCALAPPDATA\IconCache.db"){
 Get-ChildItem -Path $p -Force -ErrorAction SilentlyContinue|%{try{Remove-Item -Force -LiteralPath $_.FullName -ErrorAction Stop;$n++}catch{}}
}
Write-Host "$n icon cache files deleted."
if(([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)){
 Write-Host 'Font cache'
 net stop FontCache /y | Out-Host
 Get-ChildItem "$env:WINDIR\ServiceProfiles\LocalService\AppData\Local\FontCache\*FontCache*" -Force -ErrorAction SilentlyContinue|Remove-Item -Force -ErrorAction SilentlyContinue
 net start FontCache | Out-Host
}else{Write-Host 'The font cache needs administrator rights: skipped.'}
ie4uinit.exe -show
Write-Host 'Opening File Explorer'
Start-Process explorer.exe
Write-Host 'Icons rebuilt.'`

const explorerScript = `Write-Host 'Closing explorer.exe'
taskkill /f /im explorer.exe | Out-Null
Start-Sleep -Milliseconds 600
Write-Host 'Opening explorer.exe'
Start-Process explorer.exe
Write-Host 'File Explorer restarted.'`

func quotePS(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// windowsRepairs is StellarHub's Repair list. admin is whether ATLAS runs
// as administrator; netDir is where network settings are saved.
func windowsRepairs(admin bool, drive, netDir string) []repairDef {
	if drive == "" {
		drive = "C:"
	}
	need := func(what string) string {
		if admin {
			return ""
		}
		return "Needs administrator rights " + what + " Start ATLAS as administrator."
	}
	fixed := func(cmds ...core.Command) func() ([]core.Command, error) {
		return func() ([]core.Command, error) { return cmds, nil }
	}
	return []repairDef{
		{core.RepairTool{ID: "sfc", Title: "Check Windows files", Command: "sfc /scannow", Duration: "5 to 15 min", Admin: true, Blocked: need("to check Windows files."),
			Desc: "Looks for damaged system files and replaces them with good copies.", When: "Odd errors, Windows apps that won't open, blue screens after an update."},
			fixed(core.Command{Program: "sfc", Args: []string{"/scannow"}})},
		{core.RepairTool{ID: "dism", Title: "Repair the Windows image", Command: "DISM /Online /Cleanup-Image /RestoreHealth", Duration: "10 to 20 min", Admin: true, Blocked: need("to repair the Windows image."),
			Desc: "Repairs the copy of Windows that SFC takes good files from. Uses Windows Update.", When: "When SFC says it found damaged files and couldn't fix them."},
			fixed(core.Command{Program: "DISM", Args: []string{"/Online", "/Cleanup-Image", "/RestoreHealth"}, RestartCodes: []int{3010}})},
		{core.RepairTool{ID: "chkdsk", Title: "Check the disk", Command: "chkdsk " + drive + " /scan", Duration: "1 to 3 min", Admin: true, Blocked: need("to check the disk."),
			Desc: "Looks for file system errors without unmounting the disk.", When: "Files that won't open, folders that disappear or disk warnings."},
			fixed(core.Command{Program: "chkdsk", Args: []string{drive, "/scan"}, OKCodes: []int{0, 1, 2}})},
		{core.RepairTool{ID: "wu", Title: "Repair Windows Update", Command: "net stop wuauserv, ren SoftwareDistribution", Duration: "1 min", Admin: true, Blocked: need("to repair Windows Update."),
			Desc: "Stops the update services, renames their cache and starts them again.", When: "Updates that fail again and again or get stuck at 0%."},
			fixed(ps(wuScript))},
		{core.RepairTool{ID: "net", Title: "Reset the network", Command: "netsh winsock reset, netsh int ip reset, ipconfig /flushdns", Duration: "30 s", Admin: true, Reboot: true, Blocked: need("to reset the network."),
			Desc: "Fixes connections that don't load pages or failing DNS.", When: "There's Wi-Fi but pages don't load, or only some sites fail.",
			Warn: "This resets static IP and DNS settings. ATLAS saves them first and tells you where."},
			func() ([]core.Command, error) {
				if netDir == "" {
					return nil, fmt.Errorf("ATLAS has no data folder to save your network settings in, so the reset wasn't started")
				}
				return []core.Command{ps(netSaveScript(netDir)),
					{Program: "ipconfig", Args: []string{"/flushdns"}},
					{Program: "netsh", Args: []string{"winsock", "reset"}},
					{Program: "netsh", Args: []string{"int", "ip", "reset"}, OKCodes: []int{0, 1}}}, nil
			}},
		{core.RepairTool{ID: "icons", Title: "Rebuild icons and fonts", Command: "ie4uinit -show, delete iconcache_*.db", Duration: "20 s",
			Desc: "For blank or wrong icons and fonts that look odd.", When: "Blank icons, stale thumbnails or text that looks wrong."},
			fixed(ps(iconsScript))},
		{core.RepairTool{ID: "explorer", Title: "Restart File Explorer", Command: "taskkill /f /im explorer.exe && start explorer", Duration: "5 s",
			Desc: "If the taskbar or the Start menu hangs.", When: "The taskbar doesn't respond or the Start menu won't open."},
			fixed(ps(explorerScript))},
	}
}
