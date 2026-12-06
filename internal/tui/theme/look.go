package theme

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/deepakraj1207/atlas/internal/config"
)

// Look is what Settings › Appearance chooses: StellarHub's light or dark
// mode, its three themes, the two accent colours and the corners (D106).
type Look struct {
	Dark    bool
	Palette string // deep, dusk or eclipse
	Accent  string // the primary colour, #RRGGBB
	Accent2 string // the secondary colour
	Square  bool   // square corners instead of round ones
}

// LookOf is the look the settings ask for, with dark already resolved.
func LookOf(ui config.UIConfig, dark bool) Look {
	return Look{Dark: dark, Palette: ui.Palette, Accent: ui.Accent, Accent2: ui.Accent2, Square: ui.Corners == config.CornersSharp}
}

// ground is one of StellarHub's six colour sets (ui/css/base.css): the
// panel colour, the raised row and line tints laid over it, the three text
// tiers and the state colours.
type ground struct {
	deep                    string
	raise, line             [4]float64 // r, g, b, alpha over deep
	ink, mute, faint        string
	ok, warn, bad, onAccent string
}

var grounds = map[string][2]ground{
	// [dark, light]: Deep space and Star chart, Dusk and Dawn, Eclipse and Zenith.
	config.PaletteDeep: {
		{deep: "#0B1222", raise: [4]float64{158, 190, 240, .13}, line: [4]float64{170, 200, 245, .2}, ink: "#E9EEF7", mute: "#97A3BA", faint: "#7683A0", ok: "#7FE0B4", warn: "#F4C26B", bad: "#FF6B7A", onAccent: "#1C0A06"},
		{deep: "#FFFFFF", raise: [4]float64{38, 48, 78, .12}, line: [4]float64{38, 48, 78, .23}, ink: "#141A2A", mute: "#454C5E", faint: "#5A6072", ok: "#18794E", warn: "#8F5C00", bad: "#BE2D3A", onAccent: "#FFFFFF"},
	},
	config.PaletteDusk: {
		{deep: "#18233D", raise: [4]float64{185, 208, 250, .16}, line: [4]float64{190, 212, 250, .26}, ink: "#EEF2F9", mute: "#A6B2C8", faint: "#8A97B2", ok: "#7FE0B4", warn: "#F4C26B", bad: "#FF6B7A", onAccent: "#1C0A06"},
		{deep: "#FFFCFA", raise: [4]float64{84, 44, 72, .12}, line: [4]float64{84, 44, 72, .23}, ink: "#2A1F2E", mute: "#56495A", faint: "#66586A", ok: "#18794E", warn: "#8F5C00", bad: "#BE2D3A", onAccent: "#FFFFFF"},
	},
	config.PaletteEclipse: {
		{deep: "#090C12", raise: [4]float64{158, 190, 240, .11}, line: [4]float64{170, 200, 245, .18}, ink: "#E9EEF7", mute: "#97A3BA", faint: "#7683A0", ok: "#7FE0B4", warn: "#F4C26B", bad: "#FF6B7A", onAccent: "#1C0A06"},
		{deep: "#FFFFFF", raise: [4]float64{16, 26, 46, .12}, line: [4]float64{16, 26, 46, .3}, ink: "#05080F", mute: "#333D51", faint: "#475166", ok: "#18794E", warn: "#8F5C00", bad: "#BE2D3A", onAccent: "#FFFFFF"},
	},
}

// ThemeName is the name StellarHub gives a theme in a mode (core.js
// themeNames): each theme has a dark and a light version.
func ThemeName(palette string, dark bool) string {
	n := map[string][2]string{
		config.PaletteDeep:    {"Deep space", "Star chart"},
		config.PaletteDusk:    {"Dusk", "Dawn"},
		config.PaletteEclipse: {"Eclipse", "Zenith"},
	}[palette]
	if n[0] == "" {
		n = [2]string{"Deep space", "Star chart"}
	}
	if dark {
		return n[0]
	}
	return n[1]
}

// Build makes the theme for a look.
func Build(l Look) Theme {
	g, ok := grounds[l.Palette]
	if !ok {
		g = grounds[config.PaletteDeep]
	}
	gr, name := g[0], config.ThemeDark
	if !l.Dark {
		gr, name = g[1], config.ThemeLight
	}
	a, b := l.Accent, l.Accent2
	if _, ok := hexRGB(a); !ok {
		a = config.DefaultAccent
	}
	if _, ok := hexRGB(b); !ok {
		b = config.DefaultAccent2
	}
	mode := "dark"
	if !l.Dark {
		mode = "light"
	}
	acc, acc2 := ToneColor(a, mode), ToneColor(b, mode)
	p := Palette{
		Name:       name,
		Accent:     lipgloss.Color(acc),
		AccentSoft: lipgloss.Color(acc2),
		Text:       lipgloss.Color(gr.ink),
		Muted:      lipgloss.Color(gr.mute),
		Subtle:     lipgloss.Color(gr.faint),
		Surface:    lipgloss.Color(over(gr.raise, gr.deep)),
		Border:     lipgloss.Color(over(gr.line, gr.deep)),
		Success:    lipgloss.Color(gr.ok),
		Warning:    lipgloss.Color(gr.warn),
		Danger:     lipgloss.Color(gr.bad),
		Info:       lipgloss.Color(acc2),
		OnAccent:   lipgloss.Color(gr.onAccent),
	}
	t := New(p)
	if l.Square {
		t.Corners = SquareCorners
		t.Panel = t.Panel.Border(lipgloss.NormalBorder())
	}
	return t
}

// Corners are the four corner characters of a frame.
type Corners [4]string

var (
	RoundCorners  = Corners{"╭", "╮", "╰", "╯"}
	SquareCorners = Corners{"┌", "┐", "└", "┘"}
)

// over lays an rgba tint on a hex colour.
func over(c [4]float64, base string) string {
	b, _ := hexRGB(base)
	out := [3]float64{}
	for i := range out {
		out[i] = (c[i]/255)*c[3] + b[i]*(1-c[3])
	}
	return rgbHex(out)
}

func hexRGB(hex string) ([3]float64, bool) {
	h := strings.TrimPrefix(strings.TrimSpace(hex), "#")
	if len(h) == 3 {
		h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
	}
	if len(h) != 6 {
		return [3]float64{}, false
	}
	var c [3]float64
	for i := range c {
		v, err := strconv.ParseUint(h[i*2:i*2+2], 16, 8)
		if err != nil {
			return [3]float64{}, false
		}
		c[i] = float64(v) / 255
	}
	return c, true
}

func rgbHex(c [3]float64) string {
	var b strings.Builder
	b.WriteByte('#')
	for _, v := range c {
		fmt.Fprintf(&b, "%02X", int(math.Round(math.Min(1, math.Max(0, v))*255)))
	}
	return b.String()
}

func srgbLin(v float64) float64 {
	if v <= .04045 {
		return v / 12.92
	}
	return math.Pow((v+.055)/1.055, 2.4)
}

func linSrgb(v float64) float64 {
	if v <= .0031308 {
		return v * 12.92
	}
	return 1.055*math.Pow(v, 1/2.4) - .055
}

func lum(c [3]float64) float64 {
	return .2126*srgbLin(c[0]) + .7152*srgbLin(c[1]) + .0722*srgbLin(c[2])
}

func oklch(c [3]float64) (float64, float64, float64) {
	r, g, b := srgbLin(c[0]), srgbLin(c[1]), srgbLin(c[2])
	l := math.Cbrt(.4122214708*r + .5363325363*g + .0514459929*b)
	m := math.Cbrt(.2119034982*r + .6806995451*g + .1073969566*b)
	s := math.Cbrt(.0883024619*r + .2817188376*g + .6299787005*b)
	L := .2104542553*l + .7936177850*m - .0040720468*s
	A := 1.9779984951*l - 2.4285922050*m + .4505937099*s
	B := .0259040371*l + .7827717662*m - .8086757660*s
	return L, math.Hypot(A, B), math.Atan2(B, A)
}

func fromOklch(L, C, h float64) [3]float64 {
	A, B := C*math.Cos(h), C*math.Sin(h)
	l := math.Pow(L+.3963377774*A+.2158037573*B, 3)
	m := math.Pow(L-.1055613458*A-.0638541728*B, 3)
	s := math.Pow(L-.0894841775*A-1.2914855480*B, 3)
	return [3]float64{4.0767416621*l - 3.3077115913*m + .2309699292*s, -1.2684380046*l + 2.6097574011*m - .3413193965*s, -.0041960863*l - .7034186147*m + 1.7076147010*s}
}

// lightGround is the darkest light ground a toned colour must read on.
var lightGround = func() float64 { c, _ := hexRGB("#E9EDF4"); return lum(c) }()

func reads(c [3]float64) bool {
	y := lum(c)
	return 1.05/(y+.05) >= 4.8 && (lightGround+.05)/(y+.05) >= 4.5
}

// ToneColor is StellarHub's SH.tone (core.js): in light mode an accent too
// light to read on white is drawn deeper, keeping its hue and as much of
// its colour as fits. In dark mode it is unchanged.
func ToneColor(hex, mode string) string {
	c, ok := hexRGB(hex)
	if mode != "light" || !ok {
		return hex
	}
	if reads(c) {
		return hex
	}
	L0, C0, h := oklch(c)
	for L := L0; L > 0; L -= .004 {
		C := math.Max(C0, math.Min(.165, C0*math.Pow(L0/L, .75)))
		lin := fromOklch(L, C, h)
		outside := func() bool {
			for _, v := range lin {
				if v < -1e-4 || v > 1+1e-4 {
					return true
				}
			}
			return false
		}
		for C > 1e-4 && outside() {
			C *= .96
			lin = fromOklch(L, C, h)
		}
		var rgb [3]float64
		for i, v := range lin {
			rgb[i] = linSrgb(math.Min(1, math.Max(0, v)))
		}
		hx := rgbHex(rgb)
		if c2, _ := hexRGB(hx); reads(c2) {
			return hx
		}
	}
	return "#000000"
}
