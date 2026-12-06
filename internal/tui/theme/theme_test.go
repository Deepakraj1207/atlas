package theme

import (
	"fmt"
	"testing"

	"github.com/deepakraj1207/atlas/internal/config"
)

func TestByNameSelectsPalette(t *testing.T) {
	if ByName(config.ThemeLight).Name != config.ThemeLight {
		t.Error("light theme not selected")
	}
	if ByName(config.ThemeDark).Name != config.ThemeDark {
		t.Error("dark theme not selected")
	}
	if ByName(config.Theme("nonsense")).Name != config.ThemeDark {
		t.Error("unknown theme should default to dark")
	}
}

func TestPalettesAreComplete(t *testing.T) {
	for _, p := range []Palette{Dark, Light} {
		for name, c := range map[string]string{
			"Accent": string(p.Accent), "Text": string(p.Text), "Muted": string(p.Muted),
			"Border": string(p.Border), "Danger": string(p.Danger), "OnAccent": string(p.OnAccent),
		} {
			if c == "" {
				t.Errorf("%s palette missing %s", p.Name, name)
			}
		}
	}
}

func TestDotsDifferByTone(t *testing.T) {
	th := New(Dark)
	seen := map[string]bool{}
	for _, tone := range []Tone{ToneNeutral, ToneOK, ToneBusy, ToneWarn, ToneBad} {
		seen[fmt.Sprint(th.ToneStyle(tone).GetForeground())] = true
	}
	if len(seen) != 5 {
		t.Errorf("each tone needs its own colour, got %d distinct", len(seen))
	}
	if th.Dot(ToneNeutral) == th.Dot(ToneOK) {
		t.Error("an unknown state must look different from a good one even without colour")
	}
}

func TestToneMatchesStellarHub(t *testing.T) {
	// Dark mode keeps the colour; light mode deepens one too light to read
	// on white and leaves a dark one as it is.
	if got := ToneColor("#FF7A66", "dark"); got != "#FF7A66" {
		t.Error(got)
	}
	got := ToneColor("#9ED6FF", "light")
	c, _ := hexRGB(got)
	if got == "#9ED6FF" || !reads(c) {
		t.Errorf("ice in light mode: %s", got)
	}
	if got := ToneColor("#1F2B4A", "light"); got != "#1F2B4A" {
		t.Error(got)
	}
	if ThemeName(config.PaletteDusk, false) != "Dawn" || ThemeName(config.PaletteEclipse, true) != "Eclipse" {
		t.Error("theme names")
	}
	sq := Build(Look{Dark: true, Palette: config.PaletteEclipse, Square: true})
	if sq.Corners != SquareCorners || New(Dark).Corners != RoundCorners {
		t.Error("corners")
	}
}
