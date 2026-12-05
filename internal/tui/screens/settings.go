package screens

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/deepakraj1207/atlas/internal/tui/components"
)

// Settings lets the user change persisted preferences.
type Settings struct {
	cursor int
}

// NewSettings creates the Settings screen.
func NewSettings() *Settings { return &Settings{} }

type settingRow struct {
	label  string
	value  string
	help   string
	toggle func(ctx Context) tea.Msg
	// action rows open a preview instead of flipping a value.
	action bool
}

func (s *Settings) rows(ctx Context) []settingRow {
	ui := ctx.Config.UI
	onOff := func(b bool) string {
		if b {
			return "On"
		}
		return "Off"
	}
	rows := []settingRow{
		{
			label:  "Mode",
			value:  ui.Mode.Label(),
			help:   "Simple hides technical detail. Advanced shows package IDs, versions, paths and command previews.",
			toggle: func(ctx Context) tea.Msg { return SetModeMsg{Mode: ctx.Config.UI.Mode.Toggle()} },
		},
		{
			label:  "Theme",
			value:  ui.Theme.Label(),
			help:   "Dark or light colours with a teal accent.",
			toggle: func(ctx Context) tea.Msg { return SetThemeMsg{Theme: ctx.Config.UI.Theme.Toggle()} },
		},
		{
			label:  "Keyboard hints",
			value:  onOff(ui.ShowHints),
			help:   "Show the key reminders at the bottom of the screen.",
			toggle: func(ctx Context) tea.Msg { return SetShowHintsMsg{Show: !ctx.Config.UI.ShowHints} },
		},
		{
			label:  "Preview read-only actions",
			value:  onOff(ui.ConfirmActions),
			help:   "Show what an action will do before it runs, even when it only reads information (such as scanning). Actions that change anything always ask first.",
			toggle: func(ctx Context) tea.Msg { return SetConfirmActionsMsg{Confirm: !ctx.Config.UI.ConfirmActions} },
		},
		{
			label:  "Saved software list",
			value:  savedListValue(ctx),
			help:   "Delete the list ATLAS saved from your last scan. No software on your computer is touched.",
			action: true,
			toggle: func(ctx Context) tea.Msg {
				return ShowActionPreviewMsg{Plan: ClearPlan(ctx), Confirm: ClearInventoryMsg{}}
			},
		},
		{
			label:  "AI explanations",
			value:  aiValue(ctx),
			help:   aiHelp(ctx),
			toggle: func(ctx Context) tea.Msg { return SetAIEnabledMsg{Enabled: !ctx.Config.AI.Enabled} },
		},
	}
	if ctx.Data.RegistryAvailable {
		rows = append(rows, settingRow{
			label: "Registry cleaner",
			value: onOff(ctx.Config.Optimizer.RegistryCleaner),
			help: "Microsoft doesn't usually recommend registry cleaners: Windows doesn't need one to stay fast. You can turn it on if you'd like to use it; " +
				"everything it changes is backed up and can be undone. It adds a Registry tab to Super Optimizer and is never part of Optimize everything.",
			toggle: func(ctx Context) tea.Msg {
				return SetRegistryCleanerMsg{On: !ctx.Config.Optimizer.RegistryCleaner}
			},
		})
	}
	return rows
}

func aiValue(ctx Context) string {
	via := ""
	if p := ctx.AI.Provider; p.Service != "" {
		via = " · " + p.Service
	}
	switch {
	case !ctx.Config.AI.Enabled:
		return "Off"
	case !ctx.AI.Available:
		return "On · not available in this session"
	case !ctx.AI.Ready && ctx.AI.Provider.Name == "Claude":
		return "On · no API key found"
	case !ctx.AI.Ready:
		return "On" + via + " · not set up"
	default:
		return "On" + via
	}
}

func aiHelp(ctx Context) string {
	help := "Off unless you turn it on. When on, press e on an app in Program Remover to ask an AI to explain it. " +
		"You always see exactly what will be sent first, and nothing else from your computer is sent. Answers are advice only; ATLAS never runs what they suggest. "
	if ctx.AI.Provider.Local {
		return help + "It uses Ollama on this computer: free, and nothing goes over the internet (ai.provider: ollama)."
	}
	return help + "It uses Claude, Anthropic's AI, billed to your Anthropic API account by the token (not covered by a Claude.ai subscription); needs ANTHROPIC_API_KEY or \"ant auth login\". " +
		"To use a free local model instead, set ai.provider: ollama and ai.model in the settings file."
}

func savedListValue(ctx Context) string {
	d := ctx.Data
	switch {
	case !d.Available:
		return "Unavailable"
	case d.Summary == nil:
		return "Empty"
	default:
		return "Clear…"
	}
}

// Cursor returns the selected row (for tests).
func (s *Settings) Cursor() int { return s.cursor }

// Update handles row movement and toggling.
func (s *Settings) Update(msg tea.Msg, ctx Context) (Screen, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return s, nil
	}
	rows := s.rows(ctx)
	switch key.String() {
	case "up", "k":
		s.cursor = (s.cursor + len(rows) - 1) % len(rows)
	case "down", "j":
		s.cursor = (s.cursor + 1) % len(rows)
	case "enter", " ", "left", "right", "h", "l":
		row := rows[s.cursor]
		if row.action && key.String() != "enter" && key.String() != " " {
			return s, nil
		}
		return s, send(row.toggle(ctx))
	}
	return s, nil
}

// Hints lists Settings keys.
func (s *Settings) Hints(ctx Context) []components.KeyHint {
	return []components.KeyHint{
		{Key: "↑/↓", Desc: "choose setting"},
		{Key: "enter", Desc: "change"},
	}
}

// View renders the settings list and, in Advanced mode, file locations.
func (s *Settings) View(ctx Context) string {
	t := ctx.Theme
	w := ctx.Width()
	var b strings.Builder

	b.WriteString(components.PageHead(t, "Settings", "Saved as soon as you change them", w))
	b.WriteString("\n\n")

	rows := s.rows(ctx)
	labelW := 0
	for _, r := range rows {
		labelW = max(labelW, len(r.label))
	}
	for i, r := range rows {
		prefix := "  "
		label := t.Body.Width(labelW + 2).Render(r.label)
		value := t.Button.Render(r.value)
		if i == s.cursor {
			prefix = t.Accent.Render("› ")
			label = t.Accent.Bold(true).Width(labelW + 2).Render(r.label)
			value = t.ButtonOn.Render(r.value)
		}
		b.WriteString(prefix + label + value)
		b.WriteString("\n")
		if i == s.cursor {
			b.WriteString("    " + t.Muted.Render(strings.ReplaceAll(components.Wrap(r.help, max(w-4, 10)), "\n", "\n    ")))
			b.WriteString("\n")
		}
	}

	b.WriteString("\n")
	b.WriteString(s.fileStatus(ctx))

	if ctx.Advanced() {
		b.WriteString("\n\n")
		b.WriteString(components.Section(t, t.Heading.Render("Where things live"), w))
		b.WriteString("\n")
		b.WriteString(components.LabelValue(t, [][2]string{
			{"Settings file", ctx.ConfigPath},
			{"Database", ctx.DBPath},
			{"Log file", ctx.LogPath},
			{"Log level", string(ctx.Config.Logging.Level)},
		}))
	}
	return b.String()
}

func (s *Settings) fileStatus(ctx Context) string {
	t := ctx.Theme
	w := ctx.Width()
	res := ctx.ConfigResult
	var b strings.Builder

	switch {
	case res.Err != nil:
		b.WriteString(components.ErrorState{
			Title:       "Settings file problem",
			Summary:     res.Err.Summary + ". Changing any setting here writes a fresh file; the old one is kept as a .bak copy.",
			Details:     res.Err.Details,
			ShowDetails: ctx.Advanced(),
		}.Render(t, w))
	case !res.Found:
		b.WriteString(t.Muted.Render(components.Wrap("Using the defaults until you change something.", w)))
	default:
		b.WriteString(t.Muted.Render(components.Wrap("Loaded from your settings file.", w)))
	}

	if len(res.Warnings) > 0 {
		b.WriteString("\n")
		b.WriteString(t.Warning.Render("Some settings were ignored:"))
		b.WriteString("\n")
		b.WriteString(components.Bullets(t, w, res.Warnings))
	}
	if !ctx.Data.Available {
		b.WriteString("\n")
		b.WriteString(components.ErrorState{
			Title:       "Saved data is unavailable",
			Summary:     "ATLAS couldn't open its database, so scanning and the log are turned off this session. Your settings still work.",
			Details:     ctx.Data.StoreErr,
			ShowDetails: ctx.Advanced(),
			Hint:        "Check that the data folder is writable, then restart ATLAS.",
		}.Render(t, w))
	}
	if ctx.LogError != "" {
		b.WriteString("\n")
		b.WriteString(components.ErrorState{
			Title:       "Logging is off",
			Summary:     "The log file could not be opened, so nothing is being recorded this session. ATLAS still works normally.",
			Details:     ctx.LogError,
			ShowDetails: ctx.Advanced(),
		}.Render(t, w))
	}
	return b.String()
}

var _ Screen = (*Settings)(nil)
