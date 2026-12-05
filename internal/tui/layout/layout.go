// Package layout turns a terminal size into layout decisions. Everything
// here is a pure function so the responsive behaviour is unit-testable.
package layout

// Breakpoint classifies the terminal width.
type Breakpoint int

const (
	// TooSmall means the UI cannot render usefully; show a short notice.
	TooSmall Breakpoint = iota
	// Narrow: no sidebar, abbreviated top tabs, one-column content.
	Narrow
	// Medium: no sidebar, full-name top tabs, one-column content.
	Medium
	// Wide: sidebar navigation and two-column content where useful.
	Wide
)

// String returns a short label for diagnostics.
func (b Breakpoint) String() string {
	switch b {
	case TooSmall:
		return "too-small"
	case Narrow:
		return "narrow"
	case Medium:
		return "medium"
	default:
		return "wide"
	}
}

// Thresholds. Exported so screens and tests share them.
const (
	MinWidth  = 40
	MinHeight = 10

	NarrowMax = 79  // widths below 80 are Narrow
	MediumMax = 109 // widths below 110 are Medium

	SidebarWidth = 26 // fits "Privacy & Security" and its key
	HeaderHeight = 3  // title line, thin rule, blank gutter
	FooterHeight = 2  // message line + hints line
	// TabBarHeight is used instead of the sidebar on Narrow/Medium.
	TabBarHeight = 2

	// ShortTabsWidth is the width one row of short module names needs
	// ("1 Home  2 Monitor …  , Settings"); TwoRowTabsWidth is what the
	// same names need on two rows. Below that, or on short terminals, only
	// the current module is named. A components test keeps these in step
	// with the names. With fourteen sections ShortTabsWidth is wider than
	// MediumMax, so a tab bar with room uses two rows.
	ShortTabsWidth  = 153
	TwoRowTabsWidth = 80
	// TwoRowTabsMinHeight is the shortest terminal that spends a second
	// row on section names.
	TwoRowTabsMinHeight = 20
)

// Layout is the set of decisions derived from a terminal size.
type Layout struct {
	Width, Height int
	Breakpoint    Breakpoint

	// ShowSidebar is true on Wide terminals. Otherwise a tab bar is shown.
	ShowSidebar bool
	// ShowTabBar is the inverse of ShowSidebar when not TooSmall.
	ShowTabBar bool
	// ShowHeader is false on very short terminals to preserve content rows.
	ShowHeader bool
	// ShowHints is false when the footer must collapse to a single line.
	ShowHints bool
	// TwoColumn suggests side-by-side panels in the content area.
	TwoColumn bool
	// UseShortTitles tells tab bars to use abbreviated section names.
	UseShortTitles bool
	// TabRows is how many rows of section names the tab bar has: 2 when
	// one row can't name every section but two can, otherwise 1.
	TabRows int

	// ContentWidth and ContentHeight are the space left for the active screen.
	ContentWidth, ContentHeight int
	// VisibleHeight is the content height that fits on screen. It stays
	// the same when a screen is rendered taller so the root can scroll it.
	VisibleHeight int
	// SidebarWidth is 0 when the sidebar is hidden.
	SidebarWidth int
	// ContentPad is the blank margin on each side of the content area:
	// more room to breathe on wide terminals, less when space is tight.
	ContentPad int
}

// Compute derives a Layout from the terminal size. It never returns negative
// content dimensions.
func Compute(width, height int) Layout {
	l := Layout{Width: width, Height: height}

	if width < MinWidth || height < MinHeight {
		l.Breakpoint = TooSmall
		l.ContentWidth = max(width, 0)
		l.ContentHeight = max(height, 0)
		return l
	}

	switch {
	case width <= NarrowMax:
		l.Breakpoint = Narrow
	case width <= MediumMax:
		l.Breakpoint = Medium
	default:
		l.Breakpoint = Wide
	}

	l.ShowSidebar = l.Breakpoint == Wide
	l.ShowTabBar = !l.ShowSidebar
	l.UseShortTitles = l.Breakpoint == Narrow
	l.ShowHeader = height >= 16
	l.ShowHints = height >= 14
	l.TwoColumn = l.Breakpoint == Wide && height >= 20

	used := FooterHeight
	if !l.ShowHints {
		used = 1
	}
	if l.ShowHeader {
		used += HeaderHeight
	}
	if l.ShowTabBar {
		l.TabRows = 1
		if width < ShortTabsWidth && width >= TwoRowTabsWidth && height >= TwoRowTabsMinHeight {
			l.TabRows = 2
		}
		used += TabBarHeight + l.TabRows - 1
	}
	l.ContentHeight = max(height-used, 1)
	l.VisibleHeight = l.ContentHeight

	if l.ShowSidebar {
		l.SidebarWidth = SidebarWidth
		l.ContentWidth = max(width-SidebarWidth, 1)
		l.ContentPad = 2
	} else {
		l.ContentWidth = width
		l.ContentPad = 1
	}
	return l
}
