package tui

import (
	"context"
	"errors"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/tui/components"
	"github.com/deepakraj1207/atlas/internal/tui/screens"
	"github.com/deepakraj1207/atlas/internal/tui/theme"
)

// answerView is the AI's answer, shown in an overlay until closed.
type answerView struct {
	subject string
	name    string // who answered: "Claude" or "Ollama"
	ex      core.Explanation
	sent    int
}

type explainDoneMsg struct {
	subject  string
	question string
	ex       core.Explanation
	err      error
}

func (m Model) aiStatus() screens.AIStatus {
	if m.explain == nil {
		return screens.AIStatus{}
	}
	ready, reason := m.explain.Ready()
	return screens.AIStatus{Available: true, Ready: ready, Reason: reason, Model: m.explain.Model(), Instructions: m.explain.Instructions(), Provider: m.explain.Provider()}
}

// requestExplain shows the preview, or says why nothing can be sent.
func (m Model) requestExplain(msg screens.RequestExplainMsg) (tea.Model, tea.Cmd) {
	warn := func(text string) (tea.Model, tea.Cmd) {
		return m, m.setStatus(components.Status{Text: text, Kind: components.StatusWarning})
	}
	switch {
	case !m.cfg.AI.Enabled:
		return warn("AI explanations are off. Turn them on in Settings (,) if you want them. Nothing was sent.")
	case m.explain == nil:
		return warn("AI explanations aren't available in this session. Nothing was sent.")
	case m.explaining != nil:
		return warn("Already asking " + m.explain.Provider().Name + ". Wait for the answer, or press x to stop.")
	}
	if ok, reason := m.explain.Ready(); !ok {
		return warn("Nothing was sent. " + core.Sentence(reason))
	}
	// Minimise first, so the preview shows exactly what will be sent.
	question := m.explain.Prepare(msg.Question)
	plan := screens.ExplainPlan(m.ctx(), msg.Subject, question)
	// Sending text to an AI is always previewed: the plan lists it under
	// "What will change", so "preview read-only actions" can't skip it.
	return m.Update(screens.ShowActionPreviewMsg{Plan: plan, Confirm: screens.StartExplainMsg{Subject: msg.Subject, Question: question}})
}

// startExplain sends the question the user just confirmed.
func (m Model) startExplain(msg screens.StartExplainMsg) (tea.Model, tea.Cmd) {
	ctx, cancel := context.WithCancel(context.Background())
	m.explaining = cancel
	svc := m.explain
	m.log.Info("asking the AI", "subject", msg.Subject)
	ask := func() tea.Msg {
		ex, err := svc.Explain(ctx, msg.Subject, msg.Question)
		return explainDoneMsg{subject: msg.Subject, question: msg.Question, ex: ex, err: err}
	}
	return m, tea.Batch(m.setStatus(components.Status{Text: "Asking " + svc.Provider().Name + " about " + msg.Subject + "… Press x to stop."}), ask)
}

func (m Model) explainDone(msg explainDoneMsg) (tea.Model, tea.Cmd) {
	if m.explaining != nil {
		m.explaining()
		m.explaining = nil
	}
	reload := loadData(m.inv) // the log has a new entry
	if msg.err != nil {
		text := m.explain.Provider().Name + " couldn't answer"
		var se *core.SourceError
		if errors.As(msg.err, &se) {
			text = se.Message
		}
		kind := components.StatusError
		if errors.Is(msg.err, context.Canceled) || strings.HasPrefix(text, "Stopped") {
			text, kind = "Stopped. Nothing more was sent", components.StatusWarning
		}
		return m, tea.Batch(m.setStatus(components.Status{Text: core.Sentence(text) + " See Scheduled Tasks › Log (=).", Kind: kind}), reload)
	}
	name := m.explain.Provider().Name
	m.answer = &answerView{subject: msg.subject, name: name, ex: msg.ex, sent: len([]rune(msg.question))}
	m.overlayScroll = 0
	return m, tea.Batch(m.setStatus(components.Status{Text: name + " answered. Esc to close.", Kind: components.StatusSuccess}), reload)
}

// renderAnswer shows the answer, clearly labelled as written by AI.
func renderAnswer(t theme.Theme, width int, a answerView, advanced bool) string {
	w := max(width-2, 10)
	var b strings.Builder
	b.WriteString(t.Title.Render(a.name + "'s explanation: " + a.subject))
	b.WriteString("\n")
	b.WriteString(t.Warning.Render(components.Wrap("Written by AI, not by ATLAS. It can be wrong: check anything important before acting on it.", w)))
	b.WriteString("\n\n")
	text := strings.ReplaceAll(a.ex.Text, "**", "")
	b.WriteString(t.Body.Render(components.Wrap(text, w)))
	b.WriteString("\n\n")
	if a.ex.Truncated {
		b.WriteString(t.Warning.Render(components.Wrap("The answer reached its length limit and was cut short. You can raise ai.max_output_tokens in the settings file.", w)))
		b.WriteString("\n")
	}
	note := "The question and this answer are recorded in Scheduled Tasks › Log (=)."
	if advanced {
		note += " Model: " + a.ex.Model + "."
	}
	b.WriteString(t.Muted.Render(components.Wrap(note, w)))
	b.WriteString("\n")
	b.WriteString(t.Subtle.Render("Esc to close"))
	return b.String()
}
