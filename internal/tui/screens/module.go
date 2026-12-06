package screens

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/deepakraj1207/atlas/internal/tui/components"
)

// A Module is one of StellarHub's modules: a title and a row of tabs, each
// tab an ordinary screen. The module draws its title and the tabs in place
// of the tab's own heading (see pageHead), switches tabs with ←/→, and
// passes everything else to the open tab.
type Module struct {
	title string
	tabs  []ModuleTab
	cur   int
}

// ModuleTab is one tab of a module.
type ModuleTab struct {
	Name   string
	Screen Screen
	// Hidden tabs are left out until shown (an opt-in tab).
	Hidden bool
}

// ModuleHead is what a tab needs to draw its module's heading.
type ModuleHead struct {
	Title   string
	Tabs    []string
	Current int
}

// NewModule creates a module with its tabs in order.
func NewModule(title string, tabs ...ModuleTab) *Module {
	return &Module{title: title, tabs: tabs}
}

// Title is the module's name.
func (m *Module) Title() string { return m.title }

// Tabs are the names of the module's shown tabs, in order.
func (m *Module) Tabs() []string {
	var names []string
	for _, t := range m.tabs {
		if !t.Hidden {
			names = append(names, t.Name)
		}
	}
	return names
}

// SetHidden shows or hides a tab. Hiding the open tab opens the first one.
func (m *Module) SetHidden(name string, hidden bool) {
	for i := range m.tabs {
		if m.tabs[i].Name == name {
			m.tabs[i].Hidden = hidden
			if hidden && i == m.cur {
				m.cur = 0
			}
		}
	}
}

// shown are the indexes of the shown tabs.
func (m *Module) shown() []int {
	var out []int
	for i, t := range m.tabs {
		if !t.Hidden {
			out = append(out, i)
		}
	}
	return out
}

// TabName is the open tab's name.
func (m *Module) TabName() string { return m.tabs[m.cur].Name }

// Active is the open tab's screen.
func (m *Module) Active() Screen { return m.tabs[m.cur].Screen }

// Tab is the screen of the tab with this name, or nil.
func (m *Module) Tab(name string) Screen {
	for _, t := range m.tabs {
		if t.Name == name {
			return t.Screen
		}
	}
	return nil
}

// Open opens the tab with this name and reports whether it exists.
func (m *Module) Open(name string) bool {
	for i, t := range m.tabs {
		if t.Name == name && !t.Hidden {
			m.cur = i
			return true
		}
	}
	return false
}

func (m *Module) ctx(ctx Context) Context {
	cur := 0
	for n, i := range m.shown() {
		if i == m.cur {
			cur = n
		}
	}
	ctx.Module = &ModuleHead{Title: m.title, Tabs: m.Tabs(), Current: cur}
	return ctx
}

// switching reports whether k moves between tabs: ←/→ when there is more
// than one tab and the open one isn't taking every key.
func (m *Module) switching(k string) bool {
	if len(m.shown()) < 2 || m.CapturesInput() {
		return false
	}
	if a, ok := m.tabs[m.cur].Screen.(ArrowCapturer); ok && a.CapturesArrows() {
		return false
	}
	switch k {
	case "left", "h", "right", "l":
		return true
	}
	return false
}

// Update switches tabs or passes the message to the open tab.
func (m *Module) Update(msg tea.Msg, ctx Context) (Screen, tea.Cmd) {
	if key, ok := msg.(tea.KeyMsg); ok && m.switching(key.String()) {
		shown := m.shown()
		n, at := len(shown), 0
		for p, i := range shown {
			if i == m.cur {
				at = p
			}
		}
		if k := key.String(); k == "right" || k == "l" {
			m.cur = shown[(at+1)%n]
		} else {
			m.cur = shown[(at+n-1)%n]
		}
		return m, nil
	}
	scr, cmd := m.Active().Update(msg, m.ctx(ctx))
	m.tabs[m.cur].Screen = scr
	return m, cmd
}

// View draws the open tab, which draws the module's heading.
func (m *Module) View(ctx Context) string { return m.Active().View(m.ctx(ctx)) }

// Hints are the open tab's keys, with ←/→ for the tabs first.
func (m *Module) Hints(ctx Context) []components.KeyHint {
	var out []components.KeyHint
	if len(m.shown()) > 1 && !m.CapturesInput() {
		out = append(out, components.KeyHint{Key: "←/→", Desc: "tab"})
	}
	for _, h := range m.Active().Hints(m.ctx(ctx)) {
		if h.Key == "←/→" && h.Desc == "tab" {
			continue
		}
		out = append(out, h)
	}
	return out
}

// SelfScrolling follows the open tab.
func (m *Module) SelfScrolling() bool {
	s, ok := m.Active().(SelfScrolling)
	return ok && s.SelfScrolling()
}

// CapturesInput follows the open tab.
func (m *Module) CapturesInput() bool {
	c, ok := m.Active().(InputCapturer)
	return ok && c.CapturesInput()
}

// HandlesBack follows the open tab.
func (m *Module) HandlesBack(ctx Context) bool {
	b, ok := m.Active().(BackHandler)
	return ok && b.HandlesBack(m.ctx(ctx))
}

// FullScreen follows the open tab.
func (m *Module) FullScreen(width, height int) (string, bool) {
	if f, ok := m.Active().(FullScreener); ok {
		return f.FullScreen(width, height)
	}
	return "", false
}

// pageHead draws a screen's title, subtitle and rule. Inside a module it
// shows the module's title instead, with the module's tabs under it.
func pageHead(ctx Context, title, sub string, w int) string {
	if m := ctx.Module; m != nil {
		head := components.PageHead(ctx.Theme, m.Title, sub, w)
		if len(m.Tabs) > 0 {
			head += "\n" + tabStrip(ctx.Theme, m.Tabs, m.Current, w)
		}
		return head
	}
	return components.PageHead(ctx.Theme, title, sub, w)
}

// headExtra is how many lines pageHead adds inside a module, for screens
// that work out their list height from a fixed count of heading lines.
func headExtra(ctx Context) int {
	if m := ctx.Module; m != nil && len(m.Tabs) > 0 {
		return 1
	}
	return 0
}

var (
	_ SelfScrolling = (*Module)(nil)
	_ InputCapturer = (*Module)(nil)
	_ BackHandler   = (*Module)(nil)
	_ FullScreener  = (*Module)(nil)
)

// headed draws the module's heading and tabs above a tab that fits itself
// to the height, giving the tab what is left.
func headed(ctx Context, title, sub string, view func(Context) string) string {
	head := pageHead(ctx, title, sub, ctx.Width()) + "\n\n"
	inner := ctx
	inner.Layout.ContentHeight = max(ctx.Layout.ContentHeight-strings.Count(head, "\n"), 4)
	return head + view(inner)
}
