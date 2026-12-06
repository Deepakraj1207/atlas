package screens

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/deepakraj1207/atlas/internal/config"
	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/components"
)

// Settings › Profiles: StellarHub's two cards, what each profile does and
// which apps it closes.

// saveProfile changes one profile's settings and saves them.
func saveProfile(name, what string, change func(*config.ProfileConfig)) tea.Cmd {
	return setUI(what, func(c *config.Config) {
		p, _ := c.Profiles.Of(name)
		p.Apps = append([]config.ProfileApp(nil), p.Apps...)
		change(&p)
		c.Profiles.Set(name, p)
	})
}

func profileRows(ctx Context) []setRow {
	if !ctx.Data.Profile.Supported {
		return []setRow{{id: "none", label: "Profiles change Windows' power mode, notifications and Game Mode", sub: "There is nothing for them to change on this system.", muted: true}}
	}
	var rows []setRow
	for _, name := range []string{config.ProfileGaming, config.ProfileQuiet} {
		p, _ := ctx.Config.Profiles.Of(name)
		label := ProfileLabel(name)
		chip := ""
		if ctx.Data.Profile.State.Active == name {
			chip = "On"
		}
		group := label + "|" + ProfileDesc(name) + "|" + chip
		tog := func(key, title, sub string, on bool, change func(*config.ProfileConfig, bool)) setRow {
			return setRow{id: name + "." + key, label: title, sub: sub, toggle: boolp(on), group: group,
				act: func(Context, int) tea.Cmd {
					return saveProfile(name, fmt.Sprintf("%s: %s %s", label, strings.ToLower(title[:1])+title[1:], map[bool]string{true: "on", false: "off"}[!on]),
						func(c *config.ProfileConfig) { change(c, !on) })
				}}
		}
		power := func(c *config.ProfileConfig, on bool) {
			c.Power = "keep"
			if on {
				c.Power = map[string]string{config.ProfileGaming: "best", config.ProfileQuiet: "efficiency"}[name]
			}
		}
		calm := tog("calm", "Calm ATLAS", "Pause scheduled tasks and the animations while it’s on.", p.Calm, func(c *config.ProfileConfig, v bool) { c.Calm = v })
		mute := tog("mute", "Turn off Windows notifications", "", p.Mute, func(c *config.ProfileConfig, v bool) { c.Mute = v })
		if name == config.ProfileGaming {
			rows = append(rows,
				tog("power", "Power mode", "Best performance", p.Power != "keep", power), mute,
				tog("gameMode", "Game Mode", "Make sure Windows Game Mode is on.", p.GameMode, func(c *config.ProfileConfig, v bool) { c.GameMode = v }),
				calm)
		} else {
			rows = append(rows,
				tog("power", "Power mode", "Best power efficiency", p.Power != "keep", power),
				tog("lite", "Lighter effects", "Live figures every 2 seconds and no animations.", p.Lite, func(c *config.ProfileConfig, v bool) { c.Lite = v }),
				mute, calm)
		}
		rows = append(rows, setRow{id: name + ".add", label: "Close these apps", group: group,
			sub: "Only your own apps. ATLAS asks them to close, as if you closed them yourself.", button: "Add an app",
			act: func(Context, int) tea.Cmd { return nil }})
		for _, a := range p.Apps {
			exe := a.Exe
			rows = append(rows, setRow{id: name + ".app." + strings.ToLower(exe), label: "  " + a.Name, sub: exe, button: "Remove", group: group,
				act: func(Context, int) tea.Cmd {
					return saveProfile(name, label+": "+a.Name+" removed", func(c *config.ProfileConfig) {
						var keep []config.ProfileApp
						for _, x := range c.Apps {
							if !strings.EqualFold(x.Exe, exe) {
								keep = append(keep, x)
							}
						}
						c.Apps = keep
					})
				}})
		}
		if len(p.Apps) > 0 {
			rows = append(rows, tog("reopen", "Open them again afterwards", "", p.Reopen, func(c *config.ProfileConfig, v bool) { c.Reopen = v }))
		}
	}
	return rows
}

// groupLines draw a card's head: its name, its line and "On".
func groupLines(ctx Context, group string, w int) []string {
	t := ctx.Theme
	parts := strings.SplitN(group+"||", "|", 3)
	head := t.Heading.Render(parts[0])
	if c := strings.TrimSuffix(parts[2], "|"); c != "" {
		head += "  " + t.Success.Render("● "+c)
	}
	return []string{components.Truncate(head, w), components.Truncate(t.Muted.Render(parts[1]), w), ""}
}

// pickList is the picker's rows: running apps first, then the chosen ones.
func (s *SettingsTab) pickList(ctx Context) []core.ProfileCandidate {
	p, _ := ctx.Config.Profiles.Of(s.picking)
	chosen := map[string]bool{}
	for _, a := range p.Apps {
		chosen[strings.ToLower(a.Exe)] = true
	}
	var out []core.ProfileCandidate
	seen := map[string]bool{}
	for _, c := range ctx.Data.Profile.Cands {
		c.Chosen = chosen[strings.ToLower(c.Exe)]
		seen[strings.ToLower(c.Exe)] = true
		out = append(out, c)
	}
	for _, a := range p.Apps {
		if !seen[strings.ToLower(a.Exe)] {
			out = append(out, core.ProfileCandidate{Exe: a.Exe, Name: a.Name, Chosen: true})
		}
	}
	return out
}

func (s *SettingsTab) pickKey(k string, ctx Context) tea.Cmd {
	list := s.pickList(ctx)
	name := s.picking
	label := ProfileLabel(name)
	switch k {
	case "esc", "enter", "d":
		s.picking = ""
		return nil
	case "up", "k":
		if len(list) > 0 {
			s.pick = (s.pick + len(list) - 1) % len(list)
		}
	case "down", "j":
		if len(list) > 0 {
			s.pick = (s.pick + 1) % len(list)
		}
	case "r":
		return send(LoadProfileCandidatesMsg{})
	case "a":
		s.editing = name + ".type"
		s.in.Placeholder = "Discord.exe"
		s.in.SetValue("")
		return s.in.Focus()
	case " ", "space":
		if len(list) == 0 {
			return nil
		}
		c := list[min(s.pick, len(list)-1)]
		p, _ := ctx.Config.Profiles.Of(name)
		if !c.Chosen && len(p.Apps) >= config.ProfileAppsMax {
			return send(StatusMsg{Status: components.Status{Text: fmt.Sprintf("A profile closes at most %d apps.", config.ProfileAppsMax), Kind: components.StatusWarning}})
		}
		what := label + ": " + c.Name + " added"
		if c.Chosen {
			what = label + ": " + c.Name + " removed"
		}
		return saveProfile(name, what, func(pc *config.ProfileConfig) { pc.Apps = toggleApp(pc.Apps, c.Exe, c.Name) })
	}
	return nil
}

func toggleApp(apps []config.ProfileApp, exe, name string) []config.ProfileApp {
	var out []config.ProfileApp
	found := false
	for _, a := range apps {
		if strings.EqualFold(a.Exe, exe) {
			found = true
			continue
		}
		out = append(out, a)
	}
	if !found {
		out = append(out, config.ProfileApp{Exe: exe, Name: name})
	}
	return out
}

// typedApp adds an app by its file name ("Add another app…").
func (s *SettingsTab) typedApp(ctx Context, text string) tea.Cmd {
	name := s.picking
	exe := strings.TrimSpace(text)
	if i := strings.LastIndexAny(exe, `\/`); i >= 0 {
		exe = exe[i+1:]
	}
	if !strings.HasSuffix(strings.ToLower(exe), ".exe") {
		exe += ".exe"
	}
	if len(config.CleanProfileApps([]config.ProfileApp{{Exe: exe}})) == 0 {
		return send(StatusMsg{Status: components.Status{Text: "That isn't a program's file name, such as Discord.exe.", Kind: components.StatusWarning}})
	}
	if ctx.ProfileDenied != nil && ctx.ProfileDenied(exe) {
		return send(StatusMsg{Status: components.Status{Text: "ATLAS never closes that app.", Kind: components.StatusWarning}})
	}
	p, _ := ctx.Config.Profiles.Of(name)
	for _, a := range p.Apps {
		if strings.EqualFold(a.Exe, exe) {
			return nil
		}
	}
	if len(p.Apps) >= config.ProfileAppsMax {
		return send(StatusMsg{Status: components.Status{Text: fmt.Sprintf("A profile closes at most %d apps.", config.ProfileAppsMax), Kind: components.StatusWarning}})
	}
	label := strings.TrimSuffix(exe, exe[len(exe)-4:])
	return saveProfile(name, ProfileLabel(name)+": "+label+" added", func(pc *config.ProfileConfig) {
		pc.Apps = append(pc.Apps, config.ProfileApp{Exe: exe, Name: label})
	})
}

func (s *SettingsTab) pickView(ctx Context, w int) string {
	t := ctx.Theme
	list := s.pickList(ctx)
	lines := []string{t.Heading.Render("Add an app"), t.Muted.Render("Running apps you can add · " + ProfileLabel(s.picking)), ""}
	if s.editing != "" {
		lines = append(lines, t.Body.Render("The program's file name: ")+s.in.View(), "")
	}
	sel := 0
	switch {
	case ctx.Data.Profile.CandsLoading && len(list) == 0:
		lines = append(lines, t.Muted.Render("Looking at what is running…"))
	case len(list) == 0:
		lines = append(lines, t.Muted.Render("No apps of yours with a window are open."))
	}
	s.pick = min(s.pick, max(len(list)-1, 0))
	for i, c := range list {
		box := "[ ]"
		if c.Chosen {
			box = t.Accent.Render("[✓]")
		}
		prefix := "  "
		if i == s.pick {
			prefix = t.Accent.Render("› ")
			sel = len(lines)
		}
		sub := c.Exe
		if c.Mem > 0 {
			sub += " · " + humanBytes(int64(c.Mem))
		}
		lines = append(lines, components.Truncate(prefix+box+" "+t.Body.Bold(true).Render(c.Name)+"  "+t.Muted.Render(sub), w))
	}
	lines = append(lines, "", t.Muted.Render(components.Wrap("Not in the list? Open the app and press r, or press a to type its file name.", w)))
	return strings.Join(windowLines(strings.Split(strings.Join(lines, "\n"), "\n"), sel, sel+1, ctx.Layout.ContentHeight), "\n")
}
