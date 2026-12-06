package screens

import (
	"slices"
	"testing"
)

func TestKbLayouts(t *testing.T) {
	// Real keyboards: ANSI full size has 104 keys, ISO 105, ABNT 106.
	want := map[string][3]int{"full": {104, 105, 106}, "tkl": {87, 88, 89}, "laptop": {78, 79, 80}, "laptopnum": {95, 96, 97}, "p75": {83, 84, 85}, "p65": {67, 68, 69}}
	for _, f := range kbFormats {
		for i, lang := range []string{"en-US", "es-ES", "pt-BR"} {
			b := kbLayout(f.id, lang)
			if got := len(b.codes()); got != want[f.id][i] {
				t.Errorf("%s %s: %d keys, want %d", f.id, lang, got, want[f.id][i])
			}
			if b.w <= 0 || b.h <= 0 {
				t.Errorf("%s %s: size %vx%v", f.id, lang, b.w, b.h)
			}
			if slices.Contains(b.codes(), "Fn") {
				t.Errorf("%s %s: Fn counts as a key", f.id, lang)
			}
		}
	}
	for _, l := range kbLangs {
		if b := kbLayout("full", l.id); b.lang != l.id {
			t.Errorf("layout for %s is %s", l.id, b.lang)
		}
	}
}

func TestKbCodes(t *testing.T) {
	cases := []struct {
		lang, key string
		want      []string
	}{
		{"en-US", "a", []string{"KeyA"}},
		{"en-US", "A", []string{"KeyA"}},
		{"en-US", "!", []string{"Digit1"}},
		{"en-US", "~", []string{"Backquote"}},
		{"en-US", "ctrl+a", []string{"KeyA"}},
		{"en-US", "alt+1", []string{"Digit1"}},
		{"en-US", "f12", []string{"F12"}},
		{"en-US", "esc", []string{"Escape"}},
		{"en-US", " ", []string{"Space"}},
		{"en-US", "shift+tab", []string{"Tab"}},
		{"en-US", "pgdown", []string{"PageDown"}},
		{"fr-FR", "a", []string{"KeyQ"}},
		{"fr-FR", "q", []string{"KeyA"}},
		{"fr-FR", "&", []string{"Digit1"}},
		{"de-DE", "z", []string{"KeyY"}},
		{"de-DE", "y", []string{"KeyZ"}},
		{"de-DE", "ß", []string{"Minus"}},
		{"es-ES", "ñ", []string{"Semicolon"}},
		{"es-ES", "Ñ", []string{"Semicolon"}},
		{"es-ES", "ç", []string{"Backslash"}},
	}
	for _, c := range cases {
		l, ok := kbLangByID(c.lang)
		if !ok {
			t.Fatalf("no layout %s", c.lang)
		}
		if got := l.codesFor(c.key); !slices.Equal(got, c.want) {
			t.Errorf("%s %q: %v, want %v", c.lang, c.key, got, c.want)
		}
	}
}
