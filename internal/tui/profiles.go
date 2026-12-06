package tui

import (
	"context"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/deepakraj1207/atlas/internal/config"
	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/profiles"
	"github.com/deepakraj1207/atlas/internal/tui/components"
	"github.com/deepakraj1207/atlas/internal/tui/nav"
	"github.com/deepakraj1207/atlas/internal/tui/screens"
)

// Profiles' controller (StellarHub's ui/js/profiles.js, GPL-3.0): the
// chooser on Ctrl+P (StellarHub's top-bar popover), the preview before a
// switch, the switch with its steps, Settings › Profiles' app picker, the
// power-source tick, and Normal again when ATLAS quits.

// profileTickEvery is how often the engine hears that ATLAS still runs
// (the power source may have changed); 0 in tests.
var profileTickEvery = 10 * time.Second

// pfState is the chooser and a running switch.
type pfState struct {
	open bool
	idx  int
	// busy is the profile being switched to, step what it is doing.
	busy, step string
	cancel     context.CancelFunc
}

type (
	pfWrap struct {
		ch  chan tea.Msg
		msg tea.Msg
	}
	pfStepMsg struct{ step string }
	pfDoneMsg struct {
		name string
		r    core.ProfileResult
	}
	pfPlanMsg struct {
		name   string
		closes []string
	}
	pfCandsMsg struct{ c []core.ProfileCandidate }
	pfTickMsg  struct{}
)

// chooserRows: the three profiles, then "Change what profiles do".
const chooserRows = 4

// initProfiles reads the profile that is on when ATLAS starts.
func (m *Model) initProfiles() {
	if m.more.prof == nil {
		return
	}
	if mod, ok := m.screens[nav.Settings].(*screens.Module); ok {
		mod.SetHidden("Profiles", false)
	}
	m.data.Profile.Supported = true
	m.data.Profile.State = m.more.prof.State()
	if m.data.Profile.State.Leftover {
		m.status = components.Status{Text: "ATLAS returned to the Normal profile when it last closed."}
	}
}

// profileTick tells the engine every 10 s that ATLAS runs.
func (m Model) profileTick() tea.Cmd {
	if m.more.prof == nil || profileTickEvery <= 0 {
		return nil
	}
	return tea.Tick(profileTickEvery, func(time.Time) tea.Msg { return pfTickMsg{} })
}

// activeProfile is the profile that is on ("normal" without profiles).
func (m Model) activeProfile() string {
	if a := m.data.Profile.State.Active; a != "" {
		return a
	}
	return config.ProfileNormal
}

// profileLabel is the header's profile, empty without profiles.
func (m Model) profileLabel() string {
	if m.more.prof == nil {
		return ""
	}
	return screens.ProfileLabel(m.activeProfile())
}

// lite is Quiet's "Lighter effects"; calm Gaming's "Calm ATLAS". Both stop
// the animations.
func (m Model) noAnimations() bool {
	st := m.data.Profile.State
	return m.more.prof != nil && st.Active != config.ProfileNormal && (st.Lite || st.Calm)
}

func (m Model) openChooser() (tea.Model, tea.Cmd) {
	if m.more.prof == nil {
		return m, m.setStatus(components.Status{Text: "Profiles change Windows' power mode, notifications and Game Mode: there is nothing for them to change on this system."})
	}
	m.data.Profile.State = m.more.prof.State()
	m.more.pf.open = true
	m.more.pf.idx = 0
	for i, n := range screens.ProfileNames {
		if n == m.activeProfile() {
			m.more.pf.idx = i
		}
	}
	return m, nil
}

func (m Model) chooserKey(k string) (tea.Model, tea.Cmd) {
	pf := &m.more.pf
	switch k {
	case "esc", "ctrl+p", "q":
		pf.open = false
	case "up", "k", "shift+tab":
		pf.idx = (pf.idx + chooserRows - 1) % chooserRows
	case "down", "j", "tab":
		pf.idx = (pf.idx + 1) % chooserRows
	case "home":
		pf.idx = 0
	case "end":
		pf.idx = chooserRows - 1
	case "1", "2", "3":
		pf.idx = int(k[0] - '1')
		return m.chooserKey("enter")
	case "enter", " ":
		if pf.idx == chooserRows-1 {
			pf.open = false
			return m.Update(screens.NavigateMsg{Section: nav.Settings, Tab: "Profiles"})
		}
		if pf.busy != "" {
			return m, m.setStatus(components.Status{Text: "Wait a moment: the profile is still switching.", Kind: components.StatusWarning})
		}
		return m.Update(screens.ProfileChooseMsg{Name: screens.ProfileNames[pf.idx]})
	}
	return m, nil
}

// chooserView is StellarHub's popover: three choices and the way to
// Settings › Profiles.
func (m Model) chooserView(w int) string {
	t := m.theme
	st := m.data.Profile.State
	cur := m.activeProfile()
	lines := []string{t.Heading.Render("Profile"), t.Muted.Render(components.Wrap("One switch gets your PC ready for a game, or saves battery. Switching back puts everything as it was.", w)), ""}
	for i, n := range screens.ProfileNames {
		mark := "  "
		name := screens.ProfileLabel(n)
		if i == m.more.pf.idx {
			mark = t.Accent.Render("› ")
			name = t.Accent.Render(name)
		} else {
			name = t.Heading.Render(name)
		}
		check := ""
		if n == cur {
			check = "  " + t.Success.Render("✓ On")
		}
		lines = append(lines, mark+name+check)
		sub := screens.ProfileDesc(n)
		if m.more.pf.busy == n {
			if s := screens.ProfileStepText(m.more.pf.step); s != "" {
				sub = s
			} else {
				sub = "Switching…"
			}
		}
		lines = append(lines, "    "+t.Muted.Render(sub))
		if n == config.ProfileGaming && st.Src == "dc" && cur != config.ProfileGaming {
			lines = append(lines, "    "+t.Warning.Render("On battery, best performance drains it faster."))
		}
		lines = append(lines, "")
	}
	lines = append(lines, t.Subtle.Render(strings.Repeat("─", max(w, 1))))
	link := "Change what profiles do ›"
	if m.more.pf.idx == chooserRows-1 {
		lines = append(lines, t.Accent.Render("› "+link))
	} else {
		lines = append(lines, "  "+link)
	}
	for i, l := range lines {
		if lipgloss.Width(l) > w {
			lines[i] = components.Truncate(l, w)
		}
	}
	return strings.Join(lines, "\n")
}

func listenPf(ch chan tea.Msg) tea.Cmd {
	return func() tea.Msg {
		msg, ok := <-ch
		if !ok {
			return nil
		}
		return pfWrap{ch: ch, msg: msg}
	}
}

func (m Model) updateProfiles(msg tea.Msg) (Model, tea.Cmd, bool) {
	switch msg := msg.(type) {
	case screens.OpenProfileChooserMsg:
		next, cmd := m.openChooser()
		return next.(Model), cmd, true

	case screens.ProfileChooseMsg:
		if m.more.prof == nil {
			return m, nil, true
		}
		if m.more.pf.busy != "" {
			return m, m.setStatus(components.Status{Text: "Wait a moment: the profile is still switching.", Kind: components.StatusWarning}), true
		}
		m.data.Profile.State = m.more.prof.State()
		if msg.Name == m.activeProfile() {
			m.more.pf.open = false
			return m, m.setStatus(components.Status{Text: "The " + screens.ProfileLabel(msg.Name) + " profile is already on. Nothing was changed."}), true
		}
		if msg.Name == config.ProfileNormal {
			return m.profilePreview(msg.Name, nil)
		}
		svc, name := m.more.prof, msg.Name
		return m, func() tea.Msg { return pfPlanMsg{name: name, closes: svc.Closes(name)} }, true

	case pfPlanMsg:
		return m.profilePreview(msg.name, msg.closes)

	case screens.ProfileApplyMsg:
		if m.more.prof == nil {
			return m, nil, true
		}
		if m.more.pf.busy != "" {
			return m, m.setStatus(components.Status{Text: "Wait a moment: the profile is still switching.", Kind: components.StatusWarning}), true
		}
		svc, name := m.more.prof, msg.Name
		ctx, cancel := context.WithCancel(context.Background())
		ch := make(chan tea.Msg, 16)
		go func() {
			defer close(ch)
			defer cancel()
			r := svc.Apply(ctx, name, func(step string) {
				select {
				case ch <- pfStepMsg{step: step}:
				default:
				}
			})
			ch <- pfDoneMsg{name: name, r: r}
		}()
		m.more.pf.busy, m.more.pf.step, m.more.pf.cancel = name, "", cancel
		m.data.Profile.Busy, m.data.Profile.Step = name, ""
		m.log.Info("profile switch", "to", name)
		return m, listenPf(ch), true

	case pfWrap:
		next, cmd, _ := m.updateProfiles(msg.msg)
		if _, done := msg.msg.(pfDoneMsg); done {
			return next, cmd, true
		}
		return next, tea.Batch(cmd, listenPf(msg.ch)), true

	case pfStepMsg:
		if msg.step != "done" {
			m.more.pf.step = msg.step
			m.data.Profile.Step = msg.step
		}
		return m, nil, true

	case pfDoneMsg:
		m.more.pf.busy, m.more.pf.step, m.more.pf.cancel = "", "", nil
		m.data.Profile.Busy, m.data.Profile.Step = "", ""
		m.more.pf.open = false
		m.data.Profile.State = m.more.prof.State()
		r := msg.r
		if !r.OK && r.Active == "" {
			return m, m.setStatus(components.Status{Text: "The profile couldn’t change. Try again.", Kind: components.StatusError}), true
		}
		if r.Again {
			return m, nil, true
		}
		kind := components.StatusSuccess
		if len(r.Refused) > 0 || !r.OK {
			kind = components.StatusWarning
		}
		for _, st := range r.Steps {
			if st.St == "bad" {
				kind = components.StatusWarning
			}
		}
		text := profiles.Summary(r)
		if r.Active != config.ProfileNormal {
			text += " · Ctrl+P to go back"
		}
		return m, m.setStatus(components.Status{Text: text, Kind: kind}), true

	case pfTickMsg:
		if m.more.prof == nil {
			return m, nil, true
		}
		svc := m.more.prof
		if m.more.pf.busy == "" {
			svc.Tick()
			m.data.Profile.State = svc.State()
		}
		return m, m.profileTick(), true

	case screens.LoadProfileCandidatesMsg:
		if m.more.prof == nil {
			return m, nil, true
		}
		m.data.Profile.CandsLoading = true
		svc := m.more.prof
		return m, func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			return pfCandsMsg{c: svc.Candidates(ctx)}
		}, true

	case pfCandsMsg:
		m.data.Profile.CandsLoading = false
		m.data.Profile.Cands = msg.c
		return m, nil, true
	}
	return m, nil, false
}

// profilePreview shows what switching to name does; Enter switches.
func (m Model) profilePreview(name string, closes []string) (Model, tea.Cmd, bool) {
	m.more.pf.open = false
	plan := screens.ProfilePlan(name, m.activeProfile(), m.cfg.Profiles, closes)
	next, cmd := m.Update(screens.ShowActionPreviewMsg{Plan: plan, Confirm: screens.ProfileApplyMsg{Name: name}})
	return next.(Model), cmd, true
}

// profileDenied is Settings › Profiles' check for an app typed by name.
func (m Model) profileDenied(exe string) bool {
	return m.more.prof != nil && m.more.prof.Denied(exe)
}

// restoreProfileOnQuit goes back to Normal before ATLAS closes, as
// StellarHub does when it exits.
func (m Model) restoreProfileOnQuit() {
	if m.more.prof == nil {
		return
	}
	if m.more.pf.cancel != nil {
		m.more.pf.cancel()
	}
	if m.more.prof.State().Active == config.ProfileNormal {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	r := m.more.prof.Restore(ctx, true)
	m.log.Info("profile restored on quit", "ok", r.OK)
}
