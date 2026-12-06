// Package hangar is App Hangar (StellarHub's engine/hangar.py): pick apps
// and install them all at once with winget, one after another.
//
// The curated catalog, its categories and the ready-made kits are
// StellarHub's. What is installed comes from `winget list` (read-only),
// matched by winget ID and, for names without a version, by name; the
// result is kept on disk so App Hangar opens at once. Search is `winget
// search` (read-only). Installing is `winget install --id <id> --exact
// --silent …`, with the download and install phases read from winget's
// output; every result goes to the history. The winget plumbing is
// Program Updater's.
package hangar

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/deepakraj1207/atlas/internal/core"
)

// App is a catalog entry.
type App struct {
	ID, Name, Pub, Cat, Desc string
}

// Source is where winget installs it from: the Microsoft Store for a
// Store product ID, otherwise the winget source.
func (a App) Source() string { return SourceOf(a.ID) }

// Hangar is the app as the queue and the selection keep it.
func (a App) Hangar() core.HangarApp {
	return core.HangarApp{ID: a.ID, Name: a.Name, Pub: a.Pub, Source: a.Source()}
}

var (
	// IDRE is a valid winget package ID.
	IDRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]{0,127}$`)
	// StoreRE is a Microsoft Store product ID (9NKSQGP7F2NH).
	StoreRE = regexp.MustCompile(`^[0-9A-Z]{12}$`)
)

// SourceOf is the source for a package ID.
func SourceOf(id string) string {
	if StoreRE.MatchString(id) {
		return "msstore"
	}
	return "winget"
}

// Cat is a catalog category.
type Cat struct{ ID, Name string }

// Cats are the categories, in StellarHub's order.
var Cats = []Cat{
	{"browsers", "Browsers"}, {"communication", "Communication"}, {"media", "Media & music"},
	{"creative", "Creative"}, {"gaming", "Gaming"}, {"dev", "Development"},
	{"productivity", "Productivity"}, {"utilities", "Utilities"}, {"security", "Security & privacy"},
	{"runtimes", "Runtimes"},
}

// CatName names a category.
func CatName(id string) string {
	for _, c := range Cats {
		if c.ID == id {
			return c.Name
		}
	}
	return ""
}

// byID finds a catalog app and its position (its number in share codes).
var byID = func() map[string]int {
	m := map[string]int{}
	for i, a := range Catalog {
		m[a.ID] = i
	}
	return m
}()

// Find returns the catalog's app with that ID.
func Find(id string) (App, bool) {
	i, ok := byID[id]
	if !ok {
		return App{}, false
	}
	return Catalog[i], true
}

// AppOf is an app as the queue keeps it: the catalog's when it is there.
func AppOf(a core.HangarApp) core.HangarApp {
	if c, ok := Find(a.ID); ok {
		return c.Hangar()
	}
	if a.Name == "" {
		a.Name = a.ID
	}
	if a.Source != "winget" && a.Source != "msstore" {
		a.Source = SourceOf(a.ID)
	}
	return a
}

// Kit is a ready-made kit.
type Kit struct {
	ID, Name, Desc string
	Apps           []string
}

// Kits are StellarHub's ready-made kits.
var Kits = []Kit{
	{"essentials", "Essentials", "The apps almost every PC needs.",
		[]string{"Google.Chrome", "7zip.7zip", "VideoLAN.VLC", "voidtools.Everything", "ShareX.ShareX", "SumatraPDF.SumatraPDF", "TheDocumentFoundation.LibreOffice", "Microsoft.VCRedist.2015+.x64", "Microsoft.DotNet.DesktopRuntime.8"}},
	{"fresh", "Fresh Windows", "Tools and runtimes worth having on a clean install.",
		[]string{"Microsoft.PowerToys", "7zip.7zip", "voidtools.Everything", "File-New-Project.EarTrumpet", "Microsoft.WindowsTerminal", "OO-Software.ShutUp10", "Klocman.BulkCrapUninstaller", "Microsoft.VCRedist.2015+.x64", "Microsoft.VCRedist.2015+.x86", "Microsoft.DotNet.DesktopRuntime.8", "Microsoft.EdgeWebView2Runtime"}},
	{"gamer", "Gamer", "Every launcher, voice chat and the runtimes games need.",
		[]string{"Valve.Steam", "EpicGames.EpicGamesLauncher", "GOG.Galaxy", "9MV0B5HZVK9Z", "Discord.Discord", "Playnite.Playnite", "Guru3D.Afterburner", "Microsoft.DirectX", "Microsoft.VCRedist.2015+.x64", "Microsoft.VCRedist.2015+.x86", "Microsoft.DotNet.DesktopRuntime.8"}},
	{"dev", "Developer", "Editor, Git, terminals, languages and containers.",
		[]string{"Microsoft.VisualStudioCode", "Git.Git", "GitHub.GitHubDesktop", "GitHub.cli", "Microsoft.WindowsTerminal", "Microsoft.PowerShell", "Python.Python.3.13", "OpenJS.NodeJS.LTS", "astral-sh.uv", "Docker.DockerDesktop", "Postman.Postman", "Notepad++.Notepad++"}},
	{"creator", "Creator", "Edit photos, video, audio and 3D, and stream.",
		[]string{"OBSProject.OBSStudio", "GIMP.GIMP.3", "KDE.Krita", "Inkscape.Inkscape", "BlenderFoundation.Blender", "Meltytech.Shotcut", "Audacity.Audacity", "HandBrake.HandBrake", "dotPDN.PaintDotNet"}},
	{"student", "Student", "Office, notes, references and video classes.",
		[]string{"TheDocumentFoundation.LibreOffice", "DigitalScholar.Zotero", "Anki.Anki", "Obsidian.Obsidian", "SumatraPDF.SumatraPDF", "Zoom.Zoom", "Google.GoogleDrive", "Mozilla.Firefox"}},
	{"remote", "Remote work", "Meetings, chat, shared files and remote access.",
		[]string{"Zoom.Zoom", "Microsoft.Teams", "SlackTechnologies.Slack", "Notion.Notion", "Dropbox.Dropbox", "AnyDesk.AnyDesk", "Bitwarden.Bitwarden", "Mozilla.Thunderbird"}},
	{"privacy", "Privacy first", "A private browser, passwords, VPN and encryption.",
		[]string{"Brave.Brave", "Bitwarden.Bitwarden", "Proton.ProtonVPN", "OpenWhisperSystems.Signal", "IDRIX.VeraCrypt", "Cryptomator.Cryptomator", "OO-Software.ShutUp10", "Safing.Portmaster"}},
}

// KitApps are a ready-made kit's apps.
func (k Kit) KitApps() []core.HangarApp {
	var out []core.HangarApp
	for _, id := range k.Apps {
		if a, ok := Find(id); ok {
			out = append(out, a.Hangar())
		}
	}
	return out
}

// ---- share codes ------------------------------------------------------------------
//
// HG1.<bitmask of catalog positions>[.<base64url JSON {n: name, x: [[id,
// name], ...]} for the rest>], the same codes as StellarHub's.

type codeMeta struct {
	N string          `json:"n,omitempty"`
	X json.RawMessage `json:"x,omitempty"`
}

// KitCode is a kit's share code.
func KitCode(name string, apps []core.HangarApp) string {
	var mask []byte
	var extra [][2]string
	for _, a := range apps {
		i, ok := byID[a.ID]
		if !ok {
			extra = append(extra, [2]string{a.ID, a.Name})
			continue
		}
		for len(mask) <= i>>3 {
			mask = append(mask, 0)
		}
		mask[i>>3] |= 1 << (i & 7)
	}
	code := "HG1." + base64.RawURLEncoding.EncodeToString(mask)
	m := codeMeta{N: name}
	if len(extra) > 0 {
		m.X, _ = marshal(extra)
	}
	if m.N != "" || len(m.X) > 0 {
		b, _ := marshal(m)
		code += "." + base64.RawURLEncoding.EncodeToString(b)
	}
	return code
}

// marshal is JSON as a browser writes it (no HTML escapes, no newline).
func marshal(v any) ([]byte, error) {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(b.Bytes(), "\n"), nil
}

var codeRE = regexp.MustCompile(`HG1\.([A-Za-z0-9_-]*)(?:\.([A-Za-z0-9_-]+))?`)

func unb64(s string) ([]byte, error) {
	return base64.RawURLEncoding.DecodeString(strings.TrimRight(s, "="))
}

// ParseCode reads a share code (anywhere in s). ok is false when it isn't
// one, or it names no app.
func ParseCode(s string) (name string, apps []core.HangarApp, ok bool) {
	m := codeRE.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return "", nil, false
	}
	mask, err := unb64(m[1])
	if err != nil {
		return "", nil, false
	}
	seen := map[string]bool{}
	for i, b := range mask {
		for j := 0; j < 8; j++ {
			if b&(1<<j) != 0 && i*8+j < len(Catalog) {
				a := Catalog[i*8+j].Hangar()
				apps = append(apps, a)
				seen[a.ID] = true
			}
		}
	}
	if m[2] != "" {
		raw, err := unb64(m[2])
		if err != nil {
			return "", nil, false
		}
		var meta codeMeta
		if json.Unmarshal(raw, &meta) != nil {
			return "", nil, false
		}
		name = cut(meta.N, 60)
		var xs []json.RawMessage
		_ = json.Unmarshal(meta.X, &xs)
		for _, x := range xs {
			var id, n string
			var pair []any
			if json.Unmarshal(x, &pair) == nil && len(pair) > 0 {
				id, _ = pair[0].(string)
				if len(pair) > 1 {
					n, _ = pair[1].(string)
				}
			} else if json.Unmarshal(x, &id) != nil {
				continue
			}
			if !IDRE.MatchString(id) || seen[id] {
				continue
			}
			seen[id] = true
			if n == "" {
				n = id
			}
			apps = append(apps, AppOf(core.HangarApp{ID: id, Name: cut(n, 80)}))
		}
	}
	return name, apps, len(apps) > 0
}

func cut(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// ---- kits as files ----------------------------------------------------------------

// KitFormat names App Hangar's kit files.
const KitFormat = "stellarhub-hangar-kit"

// CleanKit reads a kit file's JSON (or a plain list of IDs): its name and
// up to 300 valid, distinct apps. ok is false when it holds none.
func CleanKit(data []byte) (name string, apps []core.HangarApp, ok bool) {
	var list []json.RawMessage
	if json.Unmarshal(data, &list) != nil {
		var obj struct {
			Name any               `json:"name"`
			Apps []json.RawMessage `json:"apps"`
		}
		if json.Unmarshal(data, &obj) != nil {
			return "", nil, false
		}
		if s, isStr := obj.Name.(string); isStr {
			name = cut(strings.Join(strings.Fields(s), " "), 60)
		}
		list = obj.Apps
	}
	seen := map[string]bool{}
	for _, raw := range list {
		var a struct {
			ID     string `json:"id"`
			Name   any    `json:"name"`
			Source string `json:"source"`
		}
		var id string
		if json.Unmarshal(raw, &id) == nil {
			a.ID = id
		} else if json.Unmarshal(raw, &a) != nil {
			continue
		}
		wid := strings.TrimSpace(a.ID)
		if !IDRE.MatchString(wid) || seen[strings.ToLower(wid)] {
			continue
		}
		seen[strings.ToLower(wid)] = true
		n, _ := a.Name.(string)
		if n == "" {
			n = wid
		}
		src := strings.ToLower(a.Source)
		if src != "winget" && src != "msstore" {
			src = SourceOf(wid)
		}
		apps = append(apps, core.HangarApp{ID: wid, Name: cut(n, 80), Source: src})
		if len(apps) >= 300 {
			break
		}
	}
	return name, apps, len(apps) > 0
}

// ---- what is installed ------------------------------------------------------------

var (
	archRE    = regexp.MustCompile(`\((x64|x86|64-bit|32-bit|64 bits|32 bits)\)`)
	nonAlnum  = regexp.MustCompile(`[^a-z0-9]+`)
	trailVer  = regexp.MustCompile(`\s+v?\d+(\.\d+)+.*$`)
	versioned = regexp.MustCompile(`(^|\s)v?\d+([.\-]\d+)*(\s|\)|$)`)
)

func norm(s string) string {
	return nonAlnum.ReplaceAllString(archRE.ReplaceAllString(strings.ToLower(s), ""), "")
}

// MatchInstalled returns the apps that `winget list` shows: by winget ID,
// or by exact name when the name carries no version (a "Python 3.13" must
// not match Python 3.12; "7-Zip" may match "7-Zip 24.08 (x64)").
func MatchInstalled(apps []App, rows [][2]string) []string {
	ids, names := map[string]bool{}, map[string]bool{}
	for _, r := range rows {
		ids[strings.ToLower(r[1])] = true
		n := strings.ReplaceAll(r[0], "…", "")
		names[norm(trailVer.ReplaceAllString(n, ""))] = true
		names[norm(n)] = true
	}
	delete(names, "")
	var out []string
	for _, a := range apps {
		if a.ID == "" {
			continue
		}
		if ids[strings.ToLower(a.ID)] || (a.Name != "" && !versioned.MatchString(a.Name) && names[norm(a.Name)]) {
			out = append(out, a.ID)
		}
	}
	return out
}
