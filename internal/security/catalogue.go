package security

import (
	"slices"
	"strconv"
	"strings"

	"github.com/deepakraj1207/atlas/internal/core"
)

// --- Windows settings -------------------------------------------------------
//
// Every tweak is a per-user registry value under HKEY_CURRENT_USER, the same
// ones the Settings app changes, so none needs administrator rights and each
// can also be undone in Settings.

const (
	cdm      = `Software\Microsoft\Windows\CurrentVersion\ContentDeliveryManager`
	advanced = `Software\Microsoft\Windows\CurrentVersion\Explorer\Advanced`
)

var windowsTweaks = slices.Concat(trackingTweaks, adTweaks)

// trackingTweaks are StellarHub's Windows privacy settings (engine/privacy.py,
// TRACKING), in its order and groups, with the same registry values. Each
// row is a Windows feature that shares something about you; "applied"
// means it is off. The first value that exists decides whether the feature
// is on; when none exists, Windows' default applies.
var trackingTweaks = []tweakDef{
	trk("adid", "Ads and promotions", "Advertising ID", 2, true,
		"Apps get an ID that lets them show you ads based on what you do in them.",
		dw("HKCU", `Software\Microsoft\Windows\CurrentVersion\AdvertisingInfo`, "Enabled", "0", "1")),
	trk("tailored", "Ads and promotions", "Tailored experiences", 1.5, true,
		"Microsoft uses your diagnostic data to show you tips, ads and recommendations.",
		dw("HKCU", `Software\Microsoft\Windows\CurrentVersion\Privacy`, "TailoredExperiencesWithDiagnosticDataEnabled", "0", "1")),
	trk("langlist", "Ads and promotions", "Websites see your language list", .5, true,
		"Websites can read the languages you use to show local content. It also helps tell you apart from others.",
		dw("HKCU", `Control Panel\International\User Profile`, "HttpAcceptLanguageOptOut", "1", "")),
	trk("syncads", "Ads and promotions", "Promotions in File Explorer", .5, true,
		"File Explorer shows notices from Microsoft, such as OneDrive and Microsoft 365 offers.",
		dw("HKCU", advanced, "ShowSyncProviderNotifications", "0", "1")),
	trk("lockfacts", "Ads and promotions", "Fun facts and tips on the lock screen", .5, true,
		"The lock screen shows tips, facts and promotions picked by Microsoft.",
		dw("HKCU", cdm, "RotatingLockScreenOverlayEnabled", "0", "1"), dw("HKCU", cdm, "SubscribedContent-338387Enabled", "0", "1")),
	lock(trk("diag", "Diagnostics and activity", "Optional diagnostic data", 2, true,
		"Besides the required data, Windows sends Microsoft which websites you visit and how you use apps.",
		dw("HKLM", `SOFTWARE\Microsoft\Windows\CurrentVersion\Policies\DataCollection`, "AllowTelemetry", "1", "3")),
		trackVal{Hive: "HKLM", Key: `SOFTWARE\Policies\Microsoft\Windows\DataCollection`, Name: "AllowTelemetry"}),
	trk("activity", "Diagnostics and activity", "Activity history", 1, true,
		"Windows keeps a history of the apps, files and websites you open on this PC.",
		dw("HKLM", `SOFTWARE\Policies\Microsoft\Windows\System`, "PublishUserActivities", "0", ""),
		dw("HKLM", `SOFTWARE\Policies\Microsoft\Windows\System`, "UploadUserActivities", "0", "")),
	trk("launch", "Diagnostics and activity", "App launch tracking", 1, true,
		"Windows records which apps you open to improve Start and search results.",
		dw("HKCU", advanced, "Start_TrackProgs", "0", "1")),
	trk("feedback", "Diagnostics and activity", "Feedback requests", .5, true,
		"Windows asks you from time to time what you think of it.",
		dw("HKCU", `Software\Microsoft\Siuf\Rules`, "NumberOfSIUFInPeriod", "0", "")),
	trk("startrec", "Start, search and Settings", "Recommendations in Start", 1, true,
		"Start shows tips, shortcuts and new apps that Microsoft recommends.",
		dw("HKCU", advanced, "Start_IrisRecommendations", "0", "1")),
	trk("settingsads", "Start, search and Settings", "Suggested content in Settings", 1, true,
		"The Settings app shows suggestions and offers for Microsoft products.",
		dw("HKCU", cdm, "SubscribedContent-338393Enabled", "0", "1"), dw("HKCU", cdm, "SubscribedContent-353694Enabled", "0", "1"),
		dw("HKCU", cdm, "SubscribedContent-353696Enabled", "0", "1")),
	trk("tips", "Start, search and Settings", "Tips and suggestions", 1, true,
		"Notifications with tips, tricks and suggestions while you use Windows.",
		dw("HKCU", cdm, "SubscribedContent-338389Enabled", "0", "1"), dw("HKCU", cdm, "SoftLandingEnabled", "0", "1")),
	trk("welcome", "Start, search and Settings", "Welcome screens after updates", .5, true,
		"After some updates Windows shows what is new and suggests finishing setting up your device.",
		dw("HKCU", cdm, "SubscribedContent-310093Enabled", "0", "1"),
		dw("HKCU", `Software\Microsoft\Windows\CurrentVersion\UserProfileEngagement`, "ScoobeSystemSettingEnabled", "0", "1")),
	note(trk("bing", "Start, search and Settings", "Web results in Start search", 1.5, true,
		"What you type in Start search is also sent to Bing to show web results.",
		dw("HKCU", `Software\Policies\Microsoft\Windows\Explorer`, "DisableSearchBoxSuggestions", "1", ""),
		dw("HKCU", `Software\Microsoft\Windows\CurrentVersion\Search`, "BingSearchEnabled", "0", "")),
		"Takes effect after you sign out or restart File Explorer."),
	trk("searchhist", "Start, search and Settings", "Search history on this device", .5, true,
		"Windows remembers what you searched for to improve suggestions.",
		dw("HKCU", searchSettings, "IsDeviceSearchHistoryEnabled", "0", "1")),
	trk("cloudsearch", "Start, search and Settings", "Search your online accounts", .5, true,
		"Start search includes content from your Microsoft account, such as OneDrive and Outlook.",
		dw("HKCU", searchSettings, "IsMSACloudSearchEnabled", "0", "1"), dw("HKCU", searchSettings, "IsAADCloudSearchEnabled", "0", "1")),
	off(trk("speech", "Speech, inking and typing", "Online speech recognition", 1, true,
		"Your voice is sent to Microsoft to be recognized when you dictate or talk to apps.",
		dw("HKCU", `Software\Microsoft\Speech_OneCore\Settings\OnlineSpeechPrivacy`, "HasAccepted", "0", "1"))),
	trk("inking", "Speech, inking and typing", "Inking and typing personalization", 1, true,
		"Windows learns words you write and type, and your contacts, to build a personal dictionary.",
		dw("HKCU", `Software\Microsoft\CPSS\Store\InkingAndTypingPersonalization`, "Value", "0", "1"),
		dw("HKCU", `Software\Microsoft\InputPersonalization`, "RestrictImplicitTextCollection", "1", "0"),
		dw("HKCU", `Software\Microsoft\InputPersonalization`, "RestrictImplicitInkCollection", "1", "0"),
		dw("HKCU", `Software\Microsoft\InputPersonalization\TrainedDataStore`, "HarvestContacts", "0", "1"),
		dw("HKCU", `Software\Microsoft\Personalization\Settings`, "AcceptedPrivacyPolicy", "0", "1")),
	trk("typing", "Speech, inking and typing", "Typing insights", .5, true,
		"Windows keeps statistics of your typing, such as words per minute and corrections.",
		dw("HKCU", `Software\Microsoft\input\Settings`, "InsightsEnabled", "0", "1")),
	trk("location", "Location", "Location for apps", 0, false,
		"Apps you allow can see where you are. Weather, Maps and Find my device need it.",
		trackVal{Hive: "HKCU", Key: `Software\Microsoft\Windows\CurrentVersion\CapabilityAccessManager\ConsentStore\location`, Name: "Value", Str: true, Off: "Deny", On: "Allow"}),
}

const searchSettings = `Software\Microsoft\Windows\CurrentVersion\SearchSettings`

// trk builds a tracking setting. rec is whether turning it off is
// recommended (StellarHub recommends off for all but Location).
func trk(id, section, name string, weight float64, rec bool, desc string, vals ...trackVal) tweakDef {
	return tweakDef{ID: id, Group: "privacy", Section: section, Title: name, Explain: desc, Weight: weight, Recommend: rec, DefaultOn: true, Vals: vals}
}

// dw is a DWORD value: off is written to turn the feature off, on to turn
// it on ("" deletes it, which is Windows' default).
func dw(hive, key, name, off, on string) trackVal {
	return trackVal{Hive: hive, Key: key, Name: name, Off: off, On: on}
}

func lock(d tweakDef, v ...trackVal) tweakDef { d.Lock = v; return d }
func note(d tweakDef, n string) tweakDef      { d.Note = n; return d }

// off marks a feature that Windows has off until you turn it on.
func off(d tweakDef) tweakDef { d.DefaultOn = false; return d }

// adTweaks are the advertising settings on the Debloat tab.
var adTweaks = []tweakDef{
	{ID: "startads", Group: "ads", Title: "Turn off suggested apps in Start",
		Explain: "Start stops showing apps Microsoft is promoting.",
		Reg: []regValue{
			{cdm, "SubscribedContent-338388Enabled", 0},
			{cdm, "SystemPaneSuggestionsEnabled", 0},
		}},
	{ID: "silentapps", Group: "ads", Title: "Stop Windows installing promoted apps",
		Explain: "Windows stops quietly adding sponsored apps and games.",
		Reg: []regValue{
			{cdm, "SilentInstalledAppsEnabled", 0},
			{cdm, "OemPreInstalledAppsEnabled", 0},
			{cdm, "PreInstalledAppsEnabled", 0},
		}},
	{ID: "tips", Group: "ads", Title: "Turn off tips and tricks",
		Explain: "No more \"get the most out of Windows\" tips and suggestions while you work.",
		Reg: []regValue{
			{cdm, "SubscribedContent-338389Enabled", 0},
			{cdm, "SoftLandingEnabled", 0},
		}},
	{ID: "lockads", Group: "ads", Title: "Turn off fun facts on the lock screen",
		Explain: "The lock screen stops showing tips and offers over the picture.",
		Reg: []regValue{
			{cdm, "RotatingLockScreenOverlayEnabled", 0},
			{cdm, "SubscribedContent-338387Enabled", 0},
		}},
	{ID: "settingsads", Group: "ads", Title: "Turn off suggestions in Settings",
		Explain: "Settings stops showing suggested content and offers.",
		Reg: []regValue{
			{cdm, "SubscribedContent-338393Enabled", 0},
			{cdm, "SubscribedContent-353694Enabled", 0},
			{cdm, "SubscribedContent-353696Enabled", 0},
		}},
	{ID: "explorerads", Group: "ads", Title: "Turn off offers in File Explorer",
		Explain: "File Explorer stops advertising OneDrive and Microsoft 365.",
		Reg:     []regValue{{advanced, "ShowSyncProviderNotifications", 0}}},
	{ID: "recommend", Group: "ads", Title: "Turn off recommendations in Start",
		Explain: "Start stops recommending tips, shortcuts and new apps.",
		Reg:     []regValue{{advanced, "Start_IrisRecommendations", 0}}},
	{ID: "websearch", Group: "ads", Title: "Keep Start search on this computer",
		Explain: "Typing in Start no longer searches Bing. (Some Windows 11 versions ignore this.)",
		Reg: []regValue{
			{`Software\Microsoft\Windows\CurrentVersion\Search`, "BingSearchEnabled", 0},
			{`Software\Microsoft\Windows\CurrentVersion\Search`, "CortanaConsent", 0},
		}},
	{ID: "copilot", Group: "ads", Title: "Hide the Copilot button",
		Explain: "Removes the Copilot button from the taskbar. Copilot itself stays.",
		Reg:     []regValue{{advanced, "ShowCopilotButton", 0}}},
	{ID: "widgets", Group: "ads", Title: "Hide Widgets and its news feed",
		Explain: "Removes the weather and news button from the taskbar.",
		Reg:     []regValue{{advanced, "TaskbarDa", 0}},
		Note:    "Newer Windows 11 versions protect this one; change it in Settings › Personalisation › Taskbar."},
	{ID: "scoobe", Group: "ads", Title: "Stop \"finish setting up\" reminders",
		Explain: "Windows stops asking you to finish setting up Microsoft services.",
		Reg:     []regValue{{`Software\Microsoft\Windows\CurrentVersion\UserProfileEngagement`, "ScoobeSystemSettingEnabled", 0}}},
}

// --- Linux settings (GNOME) ------------------------------------------------

var gnomeTweaks = []tweakDef{
	{ID: "recent", Group: "privacy", Section: "Diagnostics and activity", Recommend: true, Weight: 1, Title: "Stop remembering recent files",
		Explain: "The desktop stops keeping a list of files you opened.",
		Schema:  "org.gnome.desktop.privacy", Key: "remember-recent-files", Value: "false"},
	{ID: "appusage", Group: "privacy", Section: "Diagnostics and activity", Recommend: true, Weight: 1, Title: "Stop tracking app usage",
		Explain: "The desktop stops counting which apps you use.",
		Schema:  "org.gnome.desktop.privacy", Key: "remember-app-usage", Value: "false"},
	{ID: "location", Group: "privacy", Section: "Location", Recommend: true, Weight: 1, Title: "Turn off location services",
		Explain: "Apps can't ask where you are.",
		Schema:  "org.gnome.system.location", Key: "enabled", Value: "false"},
	{ID: "problems", Group: "privacy", Section: "Diagnostics and activity", Recommend: true, Weight: 1, Title: "Don't send problem reports",
		Explain: "Crash reports aren't sent automatically.",
		Schema:  "org.gnome.desktop.privacy", Key: "report-technical-problems", Value: "false"},
	{ID: "usage", Group: "privacy", Section: "Diagnostics and activity", Recommend: true, Weight: 1, Title: "Don't send usage statistics",
		Explain: "Software usage figures aren't sent.",
		Schema:  "org.gnome.desktop.privacy", Key: "send-software-usage-stats", Value: "false"},
	{ID: "tempfiles", Group: "privacy", Section: "Files", Recommend: true, Weight: 1, Title: "Empty the trash and temporary files after 30 days",
		Explain: "Old files you deleted don't stay around for ever.",
		Schema:  "org.gnome.desktop.privacy", Key: "remove-old-trash-files", Value: "true"},
}

// --- Preinstalled Windows apps ---------------------------------------------

type bloatDef struct {
	name    string // the package Name, or a prefix ending in "*"
	title   string
	why     string
	sponsor bool
}

var bloatCatalogue = []bloatDef{
	{"Microsoft.BingNews", "Microsoft News", "News headlines; any web browser does the same.", false},
	{"Microsoft.BingWeather", "Weather", "A weather app; easy to put back if you use it.", false},
	{"Microsoft.BingSearch", "Bing Search", "Bing web search inside Windows.", false},
	{"Microsoft.GetHelp", "Get Help", "Opens Microsoft's support pages.", false},
	{"Microsoft.Getstarted", "Tips", "Tips for new Windows users.", false},
	{"Microsoft.MicrosoftSolitaireCollection", "Solitaire Collection", "Card games with ads and a subscription.", false},
	{"Microsoft.MicrosoftOfficeHub", "Microsoft 365 (Office)", "Mostly an advert for a Microsoft 365 subscription; Office itself isn't affected.", false},
	{"Microsoft.People", "People", "An old contacts app; Outlook keeps your contacts.", false},
	{"Microsoft.PowerAutomateDesktop", "Power Automate", "A tool for automating office tasks.", false},
	{"Microsoft.Todos", "Microsoft To Do", "A to-do list app.", false},
	{"Microsoft.WindowsFeedbackHub", "Feedback Hub", "Sends feedback to Microsoft.", false},
	{"Microsoft.WindowsMaps", "Maps", "Offline maps; most people use a web browser.", false},
	{"Microsoft.ZuneVideo", "Movies & TV", "Plays videos you bought from Microsoft.", false},
	{"Microsoft.YourPhone", "Phone Link", "Links an Android phone or iPhone.", false},
	{"Microsoft.549981C3F5F10", "Cortana", "Microsoft's old voice assistant; it no longer works.", false},
	{"Clipchamp.Clipchamp", "Clipchamp", "A video editor.", false},
	{"Microsoft.MixedReality.Portal", "Mixed Reality Portal", "Only for VR headsets.", false},
	{"Microsoft.SkypeApp", "Skype", "Skype has closed.", false},
	{"Microsoft.Microsoft3DViewer", "3D Viewer", "Views 3D models.", false},
	{"Microsoft.GamingApp", "Xbox", "Only needed for Xbox Game Pass games.", false},
	{"MicrosoftCorporationII.QuickAssist", "Quick Assist", "Lets someone else control this computer. Scammers often ask people to open it.", false},
	{"MicrosoftTeams", "Teams (personal)", "The free Teams chat; work Teams is separate and isn't affected.", false},
	{"Microsoft.Copilot", "Copilot", "Microsoft's AI chat app.", false},
	{"Microsoft.Windows.DevHome", "Dev Home", "A dashboard for programmers; Microsoft has retired it.", false},
	{"king.com.*", "", "A game installed as an advert.", true},
	{"SpotifyAB.SpotifyMusic", "Spotify", "Installed as an advert. Keep it if you use it.", true},
	{"Disney.*", "Disney+", "Installed as an advert.", true},
	{"Facebook.*", "Facebook", "Installed as an advert.", true},
	{"BytedancePte.Ltd.TikTok", "TikTok", "Installed as an advert.", true},
	{"AmazonVideo.PrimeVideo", "Prime Video", "Installed as an advert.", true},
	{"4DF9E0F8.Netflix", "Netflix", "Installed as an advert.", true},
	{"5319275A.WhatsAppDesktop", "WhatsApp", "Installed as an advert. Keep it if you use it.", true},
	{"7EE7776C.LinkedInforWindows", "LinkedIn", "Installed as an advert.", true},
}

// appxPackage is what Get-AppxPackage reports.
type appxPackage struct {
	Name         string `json:"Name"`
	FullName     string `json:"PackageFullName"`
	Family       string `json:"PackageFamilyName"`
	NonRemovable bool   `json:"NonRemovable"`
	Display      string `json:"Display"`
}

// matchBloat turns installed packages into the apps ATLAS offers to remove.
func matchBloat(pkgs []appxPackage) []core.BloatApp {
	var out []core.BloatApp
	seen := map[string]bool{}
	for _, p := range pkgs {
		for _, d := range bloatCatalogue {
			ok := p.Name == d.name
			if strings.HasSuffix(d.name, "*") {
				ok = strings.HasPrefix(p.Name, strings.TrimSuffix(d.name, "*"))
			}
			if !ok || seen[p.Family] {
				continue
			}
			seen[p.Family] = true
			name := d.title
			if name == "" {
				name = p.Display
			}
			if name == "" || strings.HasPrefix(name, "ms-resource:") {
				name = prettyPackage(p.Name)
			}
			a := core.BloatApp{Name: name, Package: p.FullName, Family: p.Family, Why: d.why, CanRemove: !p.NonRemovable,
				StoreURL: "ms-windows-store://pdp/?PFN=" + p.Family}
			if p.NonRemovable {
				a.Note = "Windows marks it as part of the system."
			}
			out = append(out, a)
			break
		}
	}
	return out
}

// prettyPackage makes "king.com.CandyCrushSaga" read "Candy Crush Saga".
func prettyPackage(name string) string {
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		name = name[i+1:]
	}
	var b strings.Builder
	for i, r := range name {
		if i > 0 && r >= 'A' && r <= 'Z' {
			prev := name[i-1]
			if prev >= 'a' && prev <= 'z' {
				b.WriteByte(' ')
			}
		}
		b.WriteRune(r)
	}
	return b.String()
}

// knownApps names apps whose package or program name doesn't say what
// they are. Keys are lower case: a package family name before "_", or a
// program's file name without ".exe".
var knownApps = map[string]string{
	"windows.immersivecontrolpanel":         "Settings",
	"microsoftwindows.client.webexperience": "Widgets",
	"microsoft.windows.cortana":             "Cortana",
	"microsoft.windowsmaps":                 "Maps",
	"microsoft.windowssoundrecorder":        "Sound Recorder",
	"microsoft.zunevideo":                   "Films & TV",
	"msteams":                               "Microsoft Teams",
	"msedge":                                "Microsoft Edge",
	"msedgewebview2":                        "Edge WebView (used inside other apps)",
	"chrome":                                "Google Chrome",
	"firefox":                               "Firefox",
	"brave":                                 "Brave",
	"opera":                                 "Opera",
	"ms-teams":                              "Microsoft Teams",
	"zoom":                                  "Zoom",
	"discord":                               "Discord",
	"explorer":                              "File Explorer",
	"dllhost":                               "Windows (COM Surrogate)",
	"svchost":                               "Windows (service host)",
	"rundll32":                              "Windows (rundll32)",
}

// consentApp turns a ConsentStore subkey into an app name:
// "Microsoft.WindowsCamera_8wekyb3d8bbwe" → "Windows Camera" and
// "C:#Program Files#Zoom#bin#Zoom.exe" → "Zoom". For a program that isn't
// from the Store, describe (if not nil) reads the description built into
// the file at that path, the name Task Manager shows.
func consentApp(key string, describe func(path string) string) string {
	if strings.Contains(key, "#") {
		base := key[strings.LastIndexByte(key, '#')+1:]
		base = strings.TrimSuffix(strings.TrimSuffix(base, ".exe"), ".EXE")
		if n, ok := knownApps[strings.ToLower(base)]; ok {
			return n
		}
		if describe != nil {
			if d := strings.TrimSpace(describe(strings.ReplaceAll(key, "#", `\`))); d != "" && len(d) <= 60 {
				return d
			}
		}
		return base
	}
	if i := strings.IndexByte(key, '_'); i > 0 {
		key = key[:i]
	}
	if n, ok := knownApps[strings.ToLower(key)]; ok {
		return n
	}
	return prettyPackage(key)
}

// parseNetstat reads `netstat -ano` and returns the listening TCP sockets.
// It doesn't rely on the (translated) state column: a TCP socket whose
// remote address has port 0 is listening.
func parseNetstat(out string) []core.Listener {
	var ls []core.Listener
	seen := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) != 5 || !strings.EqualFold(f[0], "TCP") {
			continue
		}
		if !strings.HasSuffix(f[2], ":0") {
			continue
		}
		i := strings.LastIndexByte(f[1], ':')
		if i < 0 {
			continue
		}
		port, err1 := strconv.Atoi(f[1][i+1:])
		pid, err2 := strconv.Atoi(f[4])
		if err1 != nil || err2 != nil {
			continue
		}
		addr := strings.Trim(f[1][:i], "[]")
		key := addr + ":" + f[1][i+1:]
		if seen[key] {
			continue
		}
		seen[key] = true
		ls = append(ls, core.Listener{Proto: "TCP", Address: addr, Port: port, PID: pid, Public: !loopback(addr)})
	}
	return ls
}

func loopback(addr string) bool {
	return strings.HasPrefix(addr, "127.") || addr == "::1" || addr == "localhost"
}

// bitlockerUnknown means the BitLocker state couldn't be read.
const bitlockerUnknown = -1
