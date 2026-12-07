package screens

import (
	"fmt"
	"runtime"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/deepakraj1207/atlas/internal/config"
	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/components"
	"github.com/deepakraj1207/atlas/internal/tui/theme"
)

// SetKind is a Settings tab: one of StellarHub's Settings sections (D106).
type SetKind int

const (
	SetAppearance SetKind = iota
	SetHome
	SetProfiles
	SetGeneral
	SetTools
	SetData
	SetShortcuts
	SetAdmin
	SetUpdates
	SetAbout
)

// SettingsView is what the Settings tabs show besides the settings.
type SettingsView struct {
	// Dark is the mode in use (Match the terminal resolved).
	Dark bool
	// Update is the last check for a newer ATLAS; nil before one.
	Update     *ATLASUpdate
	Checking   bool
	CheckErr   string
	ExportedTo string
	// Undo holds the settings a reset replaced, while it can be undone.
	Undo *config.Config
}

// ATLASUpdate is what GitHub says about ATLAS's latest release.
type ATLASUpdate struct {
	Latest string
	URL    string
	Newer  bool
	At     time.Time
}

// Messages from the Settings tabs.
type (
	// SetUIMsg changes settings and saves them; What names the change.
	SetUIMsg struct {
		Apply func(*config.Config)
		What  string
	}
	// OpenToolMsg opens one of Windows' tools.
	OpenToolMsg struct{ Exe, Name string }
	// SettingsExportMsg writes the settings to a file in Downloads.
	SettingsExportMsg struct{}
	// SettingsImportMsg reads settings from a file.
	SettingsImportMsg struct{ Path string }
	// OpenDataFolderMsg opens ATLAS's data folder.
	OpenDataFolderMsg struct{}
	// SettingsResetMsg puts the settings back the way they came.
	SettingsResetMsg struct{}
	// SettingsUndoResetMsg brings back the settings a reset replaced.
	SettingsUndoResetMsg struct{}
	// CheckATLASUpdateMsg asks GitHub for ATLAS's latest release.
	CheckATLASUpdateMsg struct{}
)

// SettingsTab is one Settings tab.
type SettingsTab struct {
	kind   SetKind
	cursor int
	// editing is the row whose text is being typed (a colour, a path).
	editing string
	in      textinput.Model
	// custom shows the colour fields although the colours are a pair.
	custom bool
	// picking is the profile whose "Add an app" list is open; pick its row.
	picking string
	pick    int
}

// NewSettingsTab creates a Settings tab.
func NewSettingsTab(kind SetKind) *SettingsTab {
	in := textinput.New()
	in.Prompt = ""
	in.CharLimit = 1024
	in.Cursor.SetMode(cursor.CursorStatic)
	return &SettingsTab{kind: kind, in: in}
}

// Kind is the tab's section.
func (s *SettingsTab) Kind() SetKind { return s.kind }

// Cursor is the focused row (for tests).
func (s *SettingsTab) Cursor() int { return s.cursor }

// SelfScrolling: the tab keeps the focused row on screen.
func (s *SettingsTab) SelfScrolling() bool { return true }

// CapturesInput while text is typed or apps are picked.
func (s *SettingsTab) CapturesInput() bool { return s.editing != "" || s.picking != "" }

// HandlesBack: Esc stops typing or picking.
func (s *SettingsTab) HandlesBack(Context) bool { return s.editing != "" || s.picking != "" }

// setRow is one row: StellarHub's .set, a label, a line under it and a
// control (a switch, a choice, a button, or nothing).
type setRow struct {
	id, label, sub string
	// choices is a segmented control; cur is the chosen one.
	choices []string
	cur     int
	// toggle is a switch's state.
	toggle *bool
	// button is the action's name; value is a figure shown instead.
	button, value string
	// swatches are colour pairs; the current one is cur (len: custom).
	swatches [][2]string
	// act runs on Enter; for a choice it gets the next one.
	act func(ctx Context, next int) tea.Cmd
	// edit types text: its placeholder and what it does with it.
	edit     string
	editDone func(ctx Context, text string) tea.Cmd
	// muted rows say something but can't be changed.
	muted bool
	// group starts a card (Settings › Profiles): "title|line|chip".
	group string
}

func setUI(what string, apply func(*config.Config)) tea.Cmd {
	return send(SetUIMsg{Apply: apply, What: what})
}

func boolp(b bool) *bool { return &b }

// accents are StellarHub's six colour pairs (shell.js ACCENTS).
var accents = []struct{ a, b, name string }{
	{"#FF7A66", "#9ED6FF", "Coral and ice"}, {"#9ED6FF", "#FF9E7A", "Ice and coral"}, {"#F4C26B", "#8FD3E8", "Amber"},
	{"#7FE0B4", "#FFB08A", "Mint"}, {"#FF8FB1", "#A6E3FF", "Pink"}, {"#C9D4E8", "#FF7A66", "Silver"},
}

// windowsTools are StellarHub's Settings › Tools (engine_api.py TOOLS).
var windowsTools = [][2]string{
	{"Device Manager", "devmgmt.msc"}, {"Services", "services.msc"}, {"Event Viewer", "eventvwr.msc"}, {"Task Scheduler", "taskschd.msc"},
	{"Disk Management", "diskmgmt.msc"}, {"Task Manager", "taskmgr.exe"}, {"Resource Monitor", "resmon.exe"}, {"System Information", "msinfo32.exe"},
	{"System Configuration", "msconfig.exe"}, {"Registry Editor", "regedit.exe"}, {"System Properties", "sysdm.cpl"}, {"Visual effects", "SystemPropertiesPerformance.exe"},
	{"Power Options", "powercfg.cpl"}, {"Network Connections", "ncpa.cpl"}, {"Programs and Features", "appwiz.cpl"}, {"Control Panel", "control.exe"},
	{"Disk Cleanup", "cleanmgr.exe"}, {"Optimize Drives", "dfrgui.exe"}, {"System Restore", "rstrui.exe"}, {"Command Prompt", "cmd.exe"}, {"PowerShell", "powershell.exe"},
}

// ShortcutList is Settings › Shortcuts: how to get around without a mouse.
var ShortcutList = [][2]string{
	{"Ctrl K", "Search for a tool or action"},
	{",", "Open settings"},
	{"1 to 9, 0, -, =, .", "Go to a module"},
	{"← / →", "The module's tabs"},
	{"↑ / ↓", "Move through a list"},
	{"Enter", "Open or change what is highlighted"},
	{"Esc", "Close, or go back to the module list"},
	{"t", "Light or dark"},
	{"m", "Simple or Advanced"},
	{"?", "Help for the screen you are on"},
	{"q", "Quit ATLAS"},
}

func (s *SettingsTab) title() (string, string) {
	switch s.kind {
	case SetAppearance:
		return "Appearance", "How ATLAS looks."
	case SetHome:
		return "Home", "What you see when you open ATLAS."
	case SetProfiles:
		return "Profiles", "One key to get your PC ready for a game, or to save battery. Switching back puts everything as it was. Ctrl+P switches."
	case SetGeneral:
		return "General", "How the app behaves."
	case SetTools:
		return "Windows tools", "The system tools that are usually hidden away, one key away."
	case SetData:
		return "Data", "Your settings and the data ATLAS keeps on this PC."
	case SetShortcuts:
		return "Shortcuts", "To get around with the keyboard."
	case SetAdmin:
		return "Administrator", "Installing drivers, cleaning system files and repairing Windows need administrator rights. Without them, ATLAS runs in limited mode."
	case SetUpdates:
		return "Updates", "ATLAS's new versions are published on its GitHub page."
	default:
		return "About", "ATLAS, the control center for your PC in a terminal."
	}
}

func (s *SettingsTab) rows(ctx Context) []setRow {
	ui := ctx.Config.UI
	st := ctx.Data.Settings
	switch s.kind {
	case SetAppearance:
		mode := map[config.ColorMode]int{config.ColorSystem: 0, config.ColorLight: 1, config.ColorDark: 2}[ui.ColorMode]
		names := func(dark bool) []string {
			return []string{theme.ThemeName(config.PaletteDeep, dark), theme.ThemeName(config.PaletteDusk, dark), theme.ThemeName(config.PaletteEclipse, dark)}
		}
		other := names(!st.Dark)
		other_ := "light"
		if !st.Dark {
			other_ = "dark"
		}
		pals := []string{config.PaletteDeep, config.PaletteDusk, config.PaletteEclipse}
		pal := 0
		for i, p := range pals {
			if p == ui.Palette {
				pal = i
			}
		}
		sw := make([][2]string, len(accents))
		cur := len(accents)
		for i, a := range accents {
			sw[i] = [2]string{a.a, a.b}
			if strings.EqualFold(ui.Accent, a.a) && strings.EqualFold(ui.Accent2, a.b) {
				cur = i
			}
		}
		if s.custom {
			cur = len(accents)
		}
		colourName := "Custom colors"
		if cur < len(accents) {
			colourName = accents[cur].name
		}
		corners := map[string]int{config.CornersSoft: 0, config.CornersMid: 1, config.CornersSharp: 2}[ui.Corners]
		rows := []setRow{
			{id: "mode", label: "Mode", sub: "Match the terminal follows its background: light or dark. Light and Dark always use that one.",
				choices: []string{"Match the terminal", "Light", "Dark"}, cur: mode, act: func(ctx Context, n int) tea.Cmd {
					m := []config.ColorMode{config.ColorSystem, config.ColorLight, config.ColorDark}[n]
					return setUI("Mode: "+[]string{"match the terminal", "light", "dark"}[n], func(c *config.Config) { c.UI.ColorMode = m })
				}},
			{id: "theme", label: "Theme", sub: fmt.Sprintf("Each theme has a light and a dark version. In %s mode they are %s, %s and %s.", other_, other[0], other[1], other[2]),
				choices: names(st.Dark), cur: pal, act: func(ctx Context, n int) tea.Cmd {
					return setUI("Theme: "+names(ctx.Data.Settings.Dark)[n], func(c *config.Config) { c.UI.Palette = pals[n] })
				}},
			{id: "colors", label: "Colors", sub: colourName + ". Enter shows the next pair; the last one is your own.", swatches: sw, cur: cur,
				act: func(ctx Context, n int) tea.Cmd {
					s.custom = n >= len(accents)
					if s.custom {
						return nil // the fields show; the colours change as they are typed
					}
					a := accents[n]
					return setUI("Colors: "+a.name, func(c *config.Config) { c.UI.Accent, c.UI.Accent2 = a.a, a.b })
				}},
		}
		if cur == len(accents) {
			hexEdit := func(second bool) func(Context, string) tea.Cmd {
				return func(ctx Context, text string) tea.Cmd {
					v := strings.ToUpper(strings.TrimSpace(text))
					if !strings.HasPrefix(v, "#") {
						v = "#" + v
					}
					if !isHex(v) {
						return send(StatusMsg{Status: components.Status{Text: "A colour is written like #FF7A66. Nothing was changed.", Kind: components.StatusWarning}})
					}
					return setUI("Colors: your own", func(c *config.Config) {
						if second {
							c.UI.Accent2 = v
						} else {
							c.UI.Accent = v
						}
					})
				}
			}
			rows = append(rows,
				setRow{id: "primary", label: "Primary", value: ui.Accent, edit: "#FF7A66", editDone: hexEdit(false)},
				setRow{id: "secondary", label: "Secondary", value: ui.Accent2, edit: "#9ED6FF", editDone: hexEdit(true)})
		}
		return append(rows, setRow{id: "corners", label: "Corners", choices: []string{"Very round", "Round", "Square"}, cur: corners,
			sub: "The corners of the boxes. A terminal draws Very round and Round the same way.",
			act: func(ctx Context, n int) tea.Cmd {
				v := []string{config.CornersSoft, config.CornersMid, config.CornersSharp}[n]
				return setUI("Corners: "+[]string{"very round", "round", "square"}[n], func(c *config.Config) { c.UI.Corners = v })
			}})

	case SetHome:
		start := map[string]int{config.StartHome: 0, config.StartMonitor: 1, config.StartLast: 2}[ui.StartView]
		return []setRow{{id: "start", label: "When the app opens", sub: "Where you start each time.", choices: []string{"Home", "Live Monitor", "Where I left off"}, cur: start,
			act: func(ctx Context, n int) tea.Cmd {
				v := []string{config.StartHome, config.StartMonitor, config.StartLast}[n]
				return setUI("ATLAS opens on "+[]string{"Home", "Live Monitor", "the module you left it on"}[n], func(c *config.Config) { c.UI.StartView = v })
			}}}

	case SetProfiles:
		return profileRows(ctx)

	case SetGeneral:
		rate := 1
		for i, r := range config.LiveRates {
			if r == ui.LiveRate {
				rate = i
			}
		}
		rows := []setRow{
			{id: "analyze", label: "Analyze automatically when opening a module", toggle: boolp(ui.AutoAnalyze),
				sub: "Super Optimizer's Cleanup and Privacy & Security check the PC as soon as you open them. Off: they wait for you to press s.",
				act: func(ctx Context, _ int) tea.Cmd {
					v := !ctx.Config.UI.AutoAnalyze
					return setUI(setOnOff("Analyze automatically", v), func(c *config.Config) { c.UI.AutoAnalyze = v })
				}},
		}
		if ctx.Data.RegistryAvailable {
			rows = append(rows, setRow{id: "registry", label: "Registry cleaner", toggle: boolp(ctx.Config.Optimizer.RegistryCleaner),
				sub: "Microsoft doesn't usually recommend registry cleaners: Windows doesn't need one to stay fast. You can turn it on if you'd like to use it; everything it changes is backed up and can be undone.",
				act: func(ctx Context, _ int) tea.Cmd {
					return send(SetRegistryCleanerMsg{On: !ctx.Config.Optimizer.RegistryCleaner})
				}})
		}
		if ctx.Data.Weekly.Available {
			rows = append(rows, setRow{id: "weekly", label: "Weekly report", toggle: boolp(ctx.Data.Weekly.On),
				sub: "Once a week, a short summary of what ATLAS did and how your PC’s health is trending.",
				act: func(ctx Context, _ int) tea.Cmd { return send(SetWeeklyReportMsg{On: !ctx.Data.Weekly.On}) }})
		}
		rows = append(rows,
			setRow{id: "danger", label: "Confirm anything that cannot be undone", value: "Always", muted: true,
				sub: "ATLAS always asks, and only r confirms it: Enter never does. Everything else can be undone."},
			setRow{id: "rate", label: "Live data refresh rate", sub: "Faster is smoother; slower uses less power.", choices: []string{"Fast", "Normal", "Saver"}, cur: rate,
				act: func(ctx Context, n int) tea.Cmd {
					v := config.LiveRates[n]
					return setUI("Live data: "+[]string{"fast", "normal", "saver"}[n], func(c *config.Config) { c.UI.LiveRate = v })
				}},
			setRow{id: "detail", label: "Detail", sub: "Simple hides technical detail. Advanced shows package IDs, versions, paths and command previews (m).",
				choices: []string{"Simple", "Advanced"}, cur: map[config.Mode]int{config.ModeSimple: 0, config.ModeAdvanced: 1}[ui.Mode],
				act: func(ctx Context, n int) tea.Cmd {
					return send(SetModeMsg{Mode: []config.Mode{config.ModeSimple, config.ModeAdvanced}[n]})
				}},
			setRow{id: "hints", label: "Keyboard hints", sub: "The key reminders at the bottom of the screen.", toggle: boolp(ui.ShowHints),
				act: func(ctx Context, _ int) tea.Cmd { return send(SetShowHintsMsg{Show: !ctx.Config.UI.ShowHints}) }},
			setRow{id: "preview", label: "Preview read-only actions", toggle: boolp(ui.ConfirmActions),
				sub: "Show what an action will do before it runs, even when it only reads information. Actions that change anything always ask first.",
				act: func(ctx Context, _ int) tea.Cmd {
					return send(SetConfirmActionsMsg{Confirm: !ctx.Config.UI.ConfirmActions})
				}},
			setRow{id: "ai", label: "AI explanations", value: aiValue(ctx), toggle: boolp(ctx.Config.AI.Enabled), sub: aiHelp(ctx),
				act: func(ctx Context, _ int) tea.Cmd { return send(SetAIEnabledMsg{Enabled: !ctx.Config.AI.Enabled}) }},
		)
		if ctx.Data.Available {
			rows = append(rows, setRow{id: "saved", label: "Saved software list", button: savedListValue(ctx),
				sub: "Delete the list ATLAS saved from your last scan. No software on your computer is touched.",
				act: func(ctx Context, _ int) tea.Cmd {
					return send(ShowActionPreviewMsg{Plan: ClearPlan(ctx), Confirm: ClearInventoryMsg{}})
				}})
		}
		return rows

	case SetTools:
		var rows []setRow
		for _, tl := range windowsTools {
			tl := tl
			rows = append(rows, setRow{id: tl[1], label: tl[0], button: "Open", act: func(Context, int) tea.Cmd {
				return send(OpenToolMsg{Exe: tl[1], Name: tl[0]})
			}})
		}
		return rows

	case SetData:
		rows := []setRow{
			{id: "export", label: "Export settings", sub: "A file to take them to another PC. It is saved in your Downloads folder.", button: "Export",
				act: func(Context, int) tea.Cmd { return send(SettingsExportMsg{}) }},
			{id: "import", label: "Import settings", sub: "From a file you exported before. Type its path.", button: "Import", edit: "C:\\Users\\you\\Downloads\\atlas-settings.yaml",
				editDone: func(_ Context, text string) tea.Cmd {
					return send(SettingsImportMsg{Path: strings.Trim(strings.TrimSpace(text), `"`)})
				}},
			{id: "folder", label: "Data folder", sub: "Settings, logs and quarantine.", button: "Open",
				act: func(Context, int) tea.Cmd { return send(OpenDataFolderMsg{}) }},
			{id: "reset", label: "Reset settings", sub: "Puts the settings back the way they came. Your scheduled tasks, history and kits are kept. You can undo it.", button: "Reset",
				act: func(ctx Context, _ int) tea.Cmd {
					return send(ShowActionPreviewMsg{Plan: ResetSettingsPlan(ctx), Confirm: SettingsResetMsg{}})
				}},
		}
		if st.Undo != nil {
			rows = append(rows, setRow{id: "undo", label: "Undo the reset", sub: "Brings back the settings you had.", button: "Undo",
				act: func(Context, int) tea.Cmd { return send(SettingsUndoResetMsg{}) }})
		}
		return rows

	case SetShortcuts:
		var rows []setRow
		for _, k := range ShortcutList {
			rows = append(rows, setRow{id: k[0], label: k[0], value: k[1], muted: true})
		}
		return rows

	case SetAdmin:
		status := "You are in normal mode right now."
		val := "Normal"
		if ctx.Elevated {
			status, val = "ATLAS is running as administrator.", "Administrator"
		}
		how := "ATLAS never asks for administrator rights itself. To use them, close ATLAS, open Terminal with \"Run as administrator\" and start atlas again."
		if runtime.GOOS != "windows" {
			how = "ATLAS never asks for administrator rights itself. To use them, start it with sudo."
		}
		return []setRow{
			{id: "status", label: "Status", sub: status, value: val, muted: true},
			{id: "how", label: "Turn on", sub: how, muted: true},
		}

	case SetUpdates:
		sub := "ATLAS " + versionText(ctx.Version)
		rows := []setRow{{id: "check", label: "Installed version", sub: sub, button: "Check now",
			act: func(Context, int) tea.Cmd { return send(CheckATLASUpdateMsg{}) }}}
		switch u := st.Update; {
		case st.Checking:
			rows = append(rows, setRow{id: "state", label: "Checking…", muted: true})
		case st.CheckErr != "":
			rows = append(rows, setRow{id: "state", label: "Couldn't check", sub: st.CheckErr, muted: true})
		case u != nil && u.Newer:
			how := "Update it with: winget upgrade Deepakraj1207.ATLAS (close ATLAS first), or download it from " + u.URL
			if runtime.GOOS != "windows" {
				how = "Download it from " + u.URL + ", or update it with your package manager."
			}
			rows = append(rows, setRow{id: "state", label: "ATLAS " + u.Latest + " is available", sub: how, button: "Skip this version",
				act: func(Context, int) tea.Cmd {
					v := u.Latest
					return setUI("ATLAS "+v+" skipped", func(c *config.Config) { c.UI.SkipVersion = v })
				}})
		case u != nil:
			rows = append(rows, setRow{id: "state", label: "ATLAS is up to date", sub: "Checked " + homeAgo(ctx.Now, u.At) + ".", muted: true})
		}
		return append(rows, setRow{id: "auto", label: "Check for updates automatically", toggle: boolp(ui.CheckUpdates),
			sub: "When the app opens and every few hours, ATLAS asks GitHub for its latest version. Nothing about you or this PC is sent.",
			act: func(ctx Context, _ int) tea.Cmd {
				v := !ctx.Config.UI.CheckUpdates
				return setUI(setOnOff("Check for updates automatically", v), func(c *config.Config) { c.UI.CheckUpdates = v })
			}})

	default:
		pc := "—"
		if p := ctx.Data.Home.PC; p != nil {
			pc = p.Model + ", " + p.OS
		} else if ctx.System != nil {
			pc = ctx.System.OS
		}
		return []setRow{
			{id: "version", label: "ATLAS", sub: "Version " + versionText(ctx.Version) + ". The control center for your PC.", muted: true},
			{id: "by", label: "Created by", sub: "Deepakraj1207. A port of StellarHub, by Esteban Arosemena and Claude.", muted: true},
			{id: "source", label: "Source code", sub: "Free software under the GNU GPLv3 license. github.com/deepakraj1207/atlas", muted: true},
			{id: "built", label: "Built with", sub: "Go, Bubble Tea and Lip Gloss.", muted: true},
			{id: "pc", label: "This PC", sub: pc, muted: true},
		}
	}
}

func versionText(v string) string {
	if v == "" {
		return "(development build)"
	}
	return v
}

func setOnOff(what string, v bool) string {
	if v {
		return what + ": on"
	}
	return what + ": off"
}

func isHex(v string) bool {
	if len(v) != 7 || v[0] != '#' {
		return false
	}
	for _, c := range v[1:] {
		if !strings.ContainsRune("0123456789ABCDEFabcdef", c) {
			return false
		}
	}
	return true
}

// ResetSettingsPlan describes Reset settings.
func ResetSettingsPlan(ctx Context) core.ActionPlan {
	return core.ActionPlan{
		Title:       "Reset settings",
		WhatHappens: "ATLAS puts every setting back the way it came: the look, where it opens, the switches in General and the AI explanations.",
		Why:         "To start again from the defaults.",
		Safety:      "Safe. Only ATLAS's settings file changes. Your scheduled tasks, history, kits, quarantine and saved results are kept.",
		Reversible:  "Yes. Settings › Data has Undo until you close ATLAS.",
		Available:   true,
	}
}

// Update moves through the rows and changes them.
func (s *SettingsTab) Update(msg tea.Msg, ctx Context) (Screen, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		if s.editing != "" {
			var cmd tea.Cmd
			s.in, cmd = s.in.Update(msg)
			return s, cmd
		}
		return s, nil
	}
	if s.picking != "" && s.editing == "" {
		return s, s.pickKey(key.String(), ctx)
	}
	rows := s.rows(ctx)
	if s.editing != "" {
		switch key.String() {
		case "esc":
			s.editing = ""
			s.in.Blur()
			return s, nil
		case "enter":
			id, text := s.editing, s.in.Value()
			s.editing = ""
			s.in.Blur()
			if strings.HasSuffix(id, ".type") {
				return s, s.typedApp(ctx, text)
			}
			for _, r := range rows {
				if r.id == id && r.editDone != nil {
					return s, r.editDone(ctx, text)
				}
			}
			return s, nil
		}
		var cmd tea.Cmd
		s.in, cmd = s.in.Update(msg)
		return s, cmd
	}
	if len(rows) == 0 {
		return s, nil
	}
	s.cursor = min(s.cursor, len(rows)-1)
	switch key.String() {
	case "up", "k":
		s.cursor = (s.cursor + len(rows) - 1) % len(rows)
	case "down", "j":
		s.cursor = (s.cursor + 1) % len(rows)
	case "g", "home":
		s.cursor = 0
	case "G", "end":
		s.cursor = len(rows) - 1
	case "enter", " ":
		r := rows[s.cursor]
		switch {
		case strings.HasSuffix(r.id, ".add"):
			s.picking, s.pick = strings.TrimSuffix(r.id, ".add"), 0
			return s, send(LoadProfileCandidatesMsg{})
		case r.edit != "":
			s.editing = r.id
			s.in.Placeholder = r.edit
			s.in.SetValue("")
			if r.value != "" && r.id != "import" {
				s.in.SetValue(r.value)
				s.in.CursorEnd()
			}
			return s, s.in.Focus()
		case r.act == nil:
			return s, nil
		case len(r.choices) > 0:
			return s, r.act(ctx, (r.cur+1)%len(r.choices))
		case len(r.swatches) > 0:
			return s, r.act(ctx, (r.cur+1)%(len(r.swatches)+1))
		default:
			return s, r.act(ctx, 0)
		}
	}
	return s, nil
}

// Hints are the tab's keys.
func (s *SettingsTab) Hints(ctx Context) []components.KeyHint {
	if s.editing != "" {
		return updHint("enter", "save", "esc", "cancel")
	}
	if s.picking != "" {
		return updHint("↑/↓", "choose", "space", "add or remove", "a", "type a name", "r", "look again", "esc", "done")
	}
	rows := s.rows(ctx)
	if len(rows) == 0 {
		return nil
	}
	r := rows[min(s.cursor, len(rows)-1)]
	h := updHint("↑/↓", "choose")
	switch {
	case r.edit != "":
		h = append(h, updHint("enter", "type")...)
	case len(r.choices) > 0 || len(r.swatches) > 0:
		h = append(h, updHint("enter", "next choice")...)
	case r.toggle != nil:
		h = append(h, updHint("enter", "turn on or off")...)
	case r.button != "" && r.act != nil:
		h = append(h, updHint("enter", strings.ToLower(r.button))...)
	}
	return h
}

// View draws the section like StellarHub's: a title, a line, then rows.
func (s *SettingsTab) View(ctx Context) string {
	title, sub := s.title()
	return headed(ctx, "Settings", "Saved as soon as you change them", func(ctx Context) string {
		t := ctx.Theme
		w := ctx.Width()
		if s.picking != "" {
			return s.pickView(ctx, w)
		}
		rows := s.rows(ctx)
		s.cursor = min(s.cursor, max(len(rows)-1, 0))
		lines := []string{t.Heading.Render(title)}
		for _, l := range strings.Split(components.Wrap(sub, w), "\n") {
			lines = append(lines, t.Muted.Render(l))
		}
		lines = append(lines, "")
		if s.kind == SetTools && runtime.GOOS != "windows" {
			lines = append(lines, t.Muted.Render("These are Windows' tools."))
		}
		selStart, selEnd := 0, 0
		group := ""
		for i, r := range rows {
			if r.group != "" && r.group != group {
				group = r.group
				lines = append(lines, groupLines(ctx, r.group, w)...)
			}
			if i == s.cursor {
				selStart = len(lines)
			}
			lines = append(lines, s.rowLines(ctx, r, i == s.cursor, w)...)
			if i == s.cursor {
				selEnd = len(lines)
			}
		}
		if s.kind == SetGeneral || s.kind == SetData {
			lines = append(lines, "", settingsFileStatus(ctx))
		}
		if s.kind == SetData && ctx.Advanced() {
			lines = append(lines, "", t.Heading.Render("Where things live"), components.LabelValue(t, [][2]string{
				{"Settings file", ctx.ConfigPath}, {"Database", ctx.DBPath}, {"Log file", ctx.LogPath}, {"Log level", string(ctx.Config.Logging.Level)},
			}))
		}
		flat := strings.Split(strings.Join(lines, "\n"), "\n")
		return strings.Join(windowLines(flat, selStart, selEnd, ctx.Layout.ContentHeight), "\n")
	})
}

func (s *SettingsTab) rowLines(ctx Context, r setRow, focus bool, w int) []string {
	t := ctx.Theme
	prefix, label := "  ", t.Body.Bold(true).Render(r.label)
	if focus {
		prefix, label = t.Accent.Render("› "), t.Accent.Bold(true).Render(r.label)
	}
	if r.muted && !focus {
		label = t.Body.Render(r.label)
	}
	ctrl := ""
	switch {
	case s.editing == r.id && s.editing != "":
		ctrl = s.in.View()
	case len(r.choices) > 0:
		var parts []string
		for i, c := range r.choices {
			switch {
			case i == r.cur && focus:
				parts = append(parts, t.ButtonOn.Render(c))
			case i == r.cur:
				parts = append(parts, t.Accent.Bold(true).Render(" "+c+" "))
			default:
				parts = append(parts, t.Muted.Render(" "+c+" "))
			}
		}
		ctrl = strings.Join(parts, "")
	case len(r.swatches) > 0:
		var parts []string
		for i, p := range r.swatches {
			sw := lipgloss.NewStyle().Foreground(lipgloss.Color(p[0])).Render("██") + lipgloss.NewStyle().Foreground(lipgloss.Color(p[1])).Render("█")
			if i == r.cur {
				sw = "[" + sw + "]"
			} else {
				sw = " " + sw + " "
			}
			parts = append(parts, sw)
		}
		custom := " + "
		if r.cur == len(r.swatches) {
			custom = "[+]"
		}
		ctrl = strings.Join(parts, "") + t.Muted.Render(custom)
	case r.toggle != nil:
		if *r.toggle {
			ctrl = t.Success.Render("● On")
		} else {
			ctrl = t.Subtle.Render("○ Off")
		}
		if r.value != "" && *r.toggle {
			ctrl = t.Success.Render("● ") + t.Body.Render(r.value)
		}
	case r.button != "" && r.act != nil:
		if focus {
			ctrl = t.ButtonOn.Render(r.button)
		} else {
			ctrl = t.Button.Render(r.button)
		}
	case r.value != "":
		ctrl = t.Body.Render(r.value)
	}
	var out []string
	head := prefix + label
	if ctrl != "" {
		gap := w - lipgloss.Width(head) - lipgloss.Width(ctrl)
		if gap >= 2 {
			head += strings.Repeat(" ", gap) + ctrl
		} else {
			out = append(out, components.Truncate(head, w))
			head = "    " + ctrl
		}
	}
	out = append(out, components.Truncate(head, w))
	if r.sub != "" {
		for _, l := range strings.Split(components.Wrap(r.sub, max(w-4, 10)), "\n") {
			out = append(out, "    "+t.Muted.Render(l))
		}
	}
	return append(out, "")
}

var _ Screen = (*SettingsTab)(nil)

// FocusedID is the focused row's id (for tests).
func (s *SettingsTab) FocusedID(ctx Context) string {
	rows := s.rows(ctx)
	if len(rows) == 0 {
		return ""
	}
	return rows[min(s.cursor, len(rows)-1)].id
}
