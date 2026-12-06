package screens

import (
	"strings"

	"github.com/deepakraj1207/atlas/internal/tui/components"
)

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

func settingsFileStatus(ctx Context) string {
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
