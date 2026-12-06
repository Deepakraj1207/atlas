package screens

import "strings"

// StellarHub's keyboard layouts (tester.js: KB_LANGS, KB_FORMATS and
// kbLayout), in key units: 1 u is one letter key.

type kbKey struct {
	code, label string
	x, y, w, h  float64
	fn          bool
}

type kbLang struct {
	id, name string
	iso      bool
	abnt     bool
	names    string // "es" or "en"
	keys     map[string]string
	// shift is what the keys type with Shift, for a terminal that only
	// passes on the character.
	shift map[string]string
}

var kbNames = map[string]map[string]string{
	"es": {"Escape": "Esc", "Backspace": "Retroceso", "Tab": "Tab", "CapsLock": "Bloq Mayús", "Enter": "Intro", "ShiftLeft": "Mayús", "ShiftRight": "Mayús", "ControlLeft": "Ctrl", "ControlRight": "Ctrl", "MetaLeft": "Win", "MetaRight": "Win", "AltLeft": "Alt", "AltRight": "Alt Gr", "ContextMenu": "Menú", "Space": "", "Fn": "Fn", "PrintScreen": "Impr", "ScrollLock": "Bl Despl", "Pause": "Pausa", "Insert": "Insert", "Delete": "Supr", "Home": "Inicio", "End": "Fin", "PageUp": "Re Pág", "PageDown": "Av Pág", "NumLock": "Bloq Num", "NumpadEnter": "Intro"},
	"en": {"Escape": "Esc", "Backspace": "Backspace", "Tab": "Tab", "CapsLock": "Caps Lock", "Enter": "Enter", "ShiftLeft": "Shift", "ShiftRight": "Shift", "ControlLeft": "Ctrl", "ControlRight": "Ctrl", "MetaLeft": "Win", "MetaRight": "Win", "AltLeft": "Alt", "AltRight": "AltGr", "ContextMenu": "Menu", "Space": "", "Fn": "Fn", "PrintScreen": "PrtSc", "ScrollLock": "ScrLk", "Pause": "Pause", "Insert": "Ins", "Delete": "Del", "Home": "Home", "End": "End", "PageUp": "PgUp", "PageDown": "PgDn", "NumLock": "Num", "NumpadEnter": "Enter"},
}

var kbCommon = map[string]string{"ArrowUp": "↑", "ArrowDown": "↓", "ArrowLeft": "←", "ArrowRight": "→", "NumpadDivide": "/", "NumpadMultiply": "*", "NumpadSubtract": "−", "NumpadAdd": "+", "NumpadDecimal": ",",
	"Numpad0": "0", "Numpad1": "1", "Numpad2": "2", "Numpad3": "3", "Numpad4": "4", "Numpad5": "5", "Numpad6": "6", "Numpad7": "7", "Numpad8": "8", "Numpad9": "9"}

var kbLangs = []kbLang{
	{id: "es-ES", name: "Spanish (Spain)", iso: true, names: "es",
		keys:  map[string]string{"Backquote": "º", "Minus": "'", "Equal": "¡", "BracketLeft": "`", "BracketRight": "+", "Semicolon": "Ñ", "Quote": "´", "Backslash": "Ç", "IntlBackslash": "<", "Comma": ",", "Period": ".", "Slash": "-"},
		shift: map[string]string{"!": "Digit1", "\"": "Digit2", "·": "Digit3", "$": "Digit4", "%": "Digit5", "&": "Digit6", "/": "Digit7", "(": "Digit8", ")": "Digit9", "=": "Digit0", "?": "Minus", "¿": "Equal", "ª": "Backquote", "^": "BracketLeft", "*": "BracketRight", "¨": "Quote", ">": "IntlBackslash", ";": "Comma", ":": "Period", "_": "Slash"}},
	{id: "es-419", name: "Spanish (Latin America)", iso: true, names: "es",
		keys:  map[string]string{"Backquote": "|", "Minus": "'", "Equal": "¿", "BracketLeft": "´", "BracketRight": "+", "Semicolon": "Ñ", "Quote": "{", "Backslash": "}", "IntlBackslash": "<", "Comma": ",", "Period": ".", "Slash": "-"},
		shift: map[string]string{"!": "Digit1", "\"": "Digit2", "#": "Digit3", "$": "Digit4", "%": "Digit5", "&": "Digit6", "/": "Digit7", "(": "Digit8", ")": "Digit9", "=": "Digit0", "?": "Minus", "¡": "Equal", "°": "Backquote", "¨": "BracketLeft", "*": "BracketRight", "[": "Quote", "]": "Backslash", ">": "IntlBackslash", ";": "Comma", ":": "Period", "_": "Slash"}},
	{id: "en-US", name: "English (US)", names: "en",
		keys:  map[string]string{"Backquote": "`", "Minus": "-", "Equal": "=", "BracketLeft": "[", "BracketRight": "]", "Backslash": "\\", "Semicolon": ";", "Quote": "'", "Comma": ",", "Period": ".", "Slash": "/", "AltRight": "Alt"},
		shift: map[string]string{"!": "Digit1", "@": "Digit2", "#": "Digit3", "$": "Digit4", "%": "Digit5", "^": "Digit6", "&": "Digit7", "*": "Digit8", "(": "Digit9", ")": "Digit0", "_": "Minus", "+": "Equal", "{": "BracketLeft", "}": "BracketRight", "|": "Backslash", ":": "Semicolon", "\"": "Quote", "<": "Comma", ">": "Period", "?": "Slash", "~": "Backquote"}},
	{id: "en-GB", name: "English (UK)", iso: true, names: "en",
		keys:  map[string]string{"Backquote": "`", "Minus": "-", "Equal": "=", "BracketLeft": "[", "BracketRight": "]", "Semicolon": ";", "Quote": "'", "Backslash": "#", "IntlBackslash": "\\", "Comma": ",", "Period": ".", "Slash": "/"},
		shift: map[string]string{"!": "Digit1", "\"": "Digit2", "£": "Digit3", "$": "Digit4", "%": "Digit5", "^": "Digit6", "&": "Digit7", "*": "Digit8", "(": "Digit9", ")": "Digit0", "_": "Minus", "+": "Equal", "{": "BracketLeft", "}": "BracketRight", ":": "Semicolon", "@": "Quote", "~": "Backslash", "|": "IntlBackslash", "<": "Comma", ">": "Period", "?": "Slash", "¬": "Backquote"}},
	{id: "fr-FR", name: "French", iso: true, names: "en",
		keys:  map[string]string{"Backquote": "²", "Digit1": "&", "Digit2": "é", "Digit3": "\"", "Digit4": "'", "Digit5": "(", "Digit6": "-", "Digit7": "è", "Digit8": "_", "Digit9": "ç", "Digit0": "à", "Minus": ")", "Equal": "=", "KeyQ": "A", "KeyW": "Z", "KeyA": "Q", "KeyZ": "W", "Semicolon": "M", "KeyM": ",", "Comma": ";", "Period": ":", "Slash": "!", "BracketLeft": "^", "BracketRight": "$", "Quote": "ù", "Backslash": "*", "IntlBackslash": "<"},
		shift: map[string]string{"1": "Digit1", "2": "Digit2", "3": "Digit3", "4": "Digit4", "5": "Digit5", "6": "Digit6", "7": "Digit7", "8": "Digit8", "9": "Digit9", "0": "Digit0", "°": "Minus", "+": "Equal", "¨": "BracketLeft", "£": "BracketRight", "%": "Quote", "µ": "Backslash", ">": "IntlBackslash", "?": "KeyM", ".": "Comma", "/": "Period", "§": "Slash"}},
	{id: "de-DE", name: "German", iso: true, names: "en",
		keys:  map[string]string{"Backquote": "^", "Minus": "ß", "Equal": "´", "KeyY": "Z", "KeyZ": "Y", "BracketLeft": "Ü", "BracketRight": "+", "Semicolon": "Ö", "Quote": "Ä", "Backslash": "#", "IntlBackslash": "<", "Comma": ",", "Period": ".", "Slash": "-"},
		shift: map[string]string{"!": "Digit1", "\"": "Digit2", "§": "Digit3", "$": "Digit4", "%": "Digit5", "&": "Digit6", "/": "Digit7", "(": "Digit8", ")": "Digit9", "=": "Digit0", "?": "Minus", "`": "Equal", "°": "Backquote", "*": "BracketRight", "'": "Backslash", ">": "IntlBackslash", ";": "Comma", ":": "Period", "_": "Slash"}},
	{id: "pt-BR", name: "Portuguese (Brazil)", iso: true, abnt: true, names: "en",
		keys:  map[string]string{"Backquote": "'", "Minus": "-", "Equal": "=", "BracketLeft": "´", "BracketRight": "[", "Semicolon": "Ç", "Quote": "~", "Backslash": "]", "IntlBackslash": "\\", "Comma": ",", "Period": ".", "Slash": ";", "IntlRo": "/"},
		shift: map[string]string{"!": "Digit1", "@": "Digit2", "#": "Digit3", "$": "Digit4", "%": "Digit5", "¨": "Digit6", "&": "Digit7", "*": "Digit8", "(": "Digit9", ")": "Digit0", "_": "Minus", "+": "Equal", "`": "BracketLeft", "{": "BracketRight", "^": "Quote", "}": "Backslash", "|": "IntlBackslash", "<": "Comma", ">": "Period", ":": "Slash", "?": "IntlRo", "\"": "Backquote"}},
}

func kbLangByID(id string) (kbLang, bool) {
	for _, l := range kbLangs {
		if l.id == id {
			return l, true
		}
	}
	return kbLang{}, false
}

var kbFormats = []struct{ id, name string }{
	{"laptop", "Laptop"}, {"laptopnum", "Laptop + numpad"}, {"full", "Full 100%"}, {"tkl", "TKL 80%"}, {"p75", "75%"}, {"p65", "65%"},
}

// kbLaptopMissing are the keys laptops rarely have: on a laptop the 100%
// and TKL layouts start with them marked as missing.
var kbLaptopMissing = []string{"MetaRight", "ContextMenu", "ScrollLock", "Pause"}

func kbLabel(l kbLang, code string) string {
	if v, ok := l.keys[code]; ok {
		return v
	}
	if v, ok := kbCommon[code]; ok {
		return v
	}
	if v, ok := kbNames[l.names][code]; ok {
		return v
	}
	switch {
	case strings.HasPrefix(code, "Key"):
		return code[3:]
	case strings.HasPrefix(code, "Digit"):
		return code[5:]
	}
	return code
}

type kbBoard struct {
	keys []kbKey
	w, h float64
	lang string
}

// kbLayout is StellarHub's kbLayout.
func kbLayout(format, langID string) kbBoard {
	l, ok := kbLangByID(langID)
	if !ok {
		l, _ = kbLangByID("es-ES")
	}
	var keys []kbKey
	add := func(code string, x, y float64, wh ...float64) {
		w, h := 1.0, 1.0
		if len(wh) > 0 {
			w = wh[0]
		}
		if len(wh) > 1 {
			h = wh[1]
		}
		keys = append(keys, kbKey{code: code, label: kbLabel(l, code), x: x, y: y, w: w, h: h})
	}
	main := func(y0, shiftEnd float64) float64 {
		add("Backquote", 0, y0)
		for i, d := range "1234567890" {
			add("Digit"+string(d), 1+float64(i), y0)
		}
		add("Minus", 11, y0)
		add("Equal", 12, y0)
		add("Backspace", 13, y0, 2)
		y := y0 + 1
		add("Tab", 0, y, 1.5)
		for i, c := range "QWERTYUIOP" {
			add("Key"+string(c), 1.5+float64(i), y)
		}
		add("BracketLeft", 11.5, y)
		add("BracketRight", 12.5, y)
		if l.iso {
			add("Enter", 13.5, y, 1.5)
		} else {
			add("Backslash", 13.5, y, 1.5)
		}
		y = y0 + 2
		add("CapsLock", 0, y, 1.75)
		for i, c := range "ASDFGHJKL" {
			add("Key"+string(c), 1.75+float64(i), y)
		}
		add("Semicolon", 10.75, y)
		add("Quote", 11.75, y)
		if l.iso {
			add("Backslash", 12.75, y)
			add("Enter", 13.75, y, 1.25) // the ISO Enter's lower half: the same key
		} else {
			add("Enter", 12.75, y, 2.25)
		}
		y = y0 + 3
		x := 2.25
		if l.iso {
			add("ShiftLeft", 0, y, 1.25)
			add("IntlBackslash", 1.25, y)
		} else {
			add("ShiftLeft", 0, y, 2.25)
		}
		for i, c := range "ZXCVBNM" {
			add("Key"+string(c), x+float64(i), y)
		}
		add("Comma", x+7, y)
		add("Period", x+8, y)
		add("Slash", x+9, y)
		x += 10
		if l.abnt {
			add("IntlRo", x, y)
			x++
		}
		add("ShiftRight", x, y, shiftEnd-x)
		return y0 + 4
	}
	fnRow := func(y, h float64, codes []string, xs []float64) {
		for i, c := range codes {
			keys = append(keys, kbKey{code: c, label: kbLabel(l, c), x: xs[i], y: y, w: 1, h: h, fn: true})
		}
	}
	fkeys := func(xs func(i int) float64) ([]string, []float64) {
		var c []string
		var x []float64
		for i := 1; i <= 12; i++ {
			c = append(c, "F"+itoa(i))
			x = append(x, xs(i))
		}
		return c, x
	}
	W, H := 15.0, 6.0
	switch format {
	case "laptop", "laptopnum":
		c, x := fkeys(func(i int) float64 { return float64(i) })
		fnRow(0, .7, append(append([]string{"Escape"}, c...), "PrintScreen", "Delete"), append(append([]float64{0}, x...), 13, 14))
		y := main(.9, 15)
		add("ControlLeft", 0, y, 1.25)
		add("Fn", 1.25, y)
		add("MetaLeft", 2.25, y)
		add("AltLeft", 3.25, y, 1.25)
		add("Space", 4.5, y, 5.5)
		add("AltRight", 10, y)
		add("ControlRight", 11, y)
		add("ArrowLeft", 12, y+.5, 1, .5)
		add("ArrowUp", 13, y, 1, .5)
		add("ArrowDown", 13, y+.5, 1, .5)
		add("ArrowRight", 14, y+.5, 1, .5)
		W, H = 15, y+1
		if format == "laptopnum" {
			nx, y0 := 15.3, .9
			numpad(add, nx, y0)
			W = nx + 4
		}
	case "full", "tkl":
		var codes []string
		var xs []float64
		codes, xs = append(codes, "Escape"), append(xs, 0)
		for i := 1; i <= 12; i++ {
			codes = append(codes, "F"+itoa(i))
			off := 1.0
			switch {
			case i > 8:
				off = 2
			case i > 4:
				off = 1.5
			}
			xs = append(xs, off+float64(i))
		}
		codes = append(codes, "PrintScreen", "ScrollLock", "Pause")
		xs = append(xs, 15.25, 16.25, 17.25)
		fnRow(0, 1, codes, xs)
		y := main(1.5, 15)
		x := 0.0
		for _, k := range []struct {
			c string
			w float64
		}{{"ControlLeft", 1.25}, {"MetaLeft", 1.25}, {"AltLeft", 1.25}, {"Space", 6.25}, {"AltRight", 1.25}, {"MetaRight", 1.25}, {"ContextMenu", 1.25}, {"ControlRight", 1.25}} {
			add(k.c, x, y, k.w)
			x += k.w
		}
		add("Insert", 15.25, 1.5)
		add("Home", 16.25, 1.5)
		add("PageUp", 17.25, 1.5)
		add("Delete", 15.25, 2.5)
		add("End", 16.25, 2.5)
		add("PageDown", 17.25, 2.5)
		add("ArrowUp", 16.25, y-1)
		add("ArrowLeft", 15.25, y)
		add("ArrowDown", 16.25, y)
		add("ArrowRight", 17.25, y)
		W, H = 18.25, y+1
		if format == "full" {
			numpad(add, 18.5, 1.5)
			W = 22.5
		}
	default:
		has75 := format == "p75"
		y0 := 0.0
		if has75 {
			c, x := fkeys(func(i int) float64 { return float64(i) })
			fnRow(0, 1, append(append([]string{"Escape"}, c...), "PrintScreen", "Insert", "Delete"), append(append([]float64{0}, x...), 13, 14, 15))
			y0 = 1.15
		}
		y := main(y0, 14)
		if !has75 {
			for i, k := range keys {
				if k.code == "Backquote" {
					keys = append(keys[:i], keys[i+1:]...)
					break
				}
			}
			add("Escape", 0, y0)
		}
		if has75 {
			add("Home", 15, y0)
		} else {
			add("Delete", 15, y0)
		}
		add("PageUp", 15, y0+1)
		add("PageDown", 15, y0+2)
		add("ArrowUp", 14, y0+3)
		add("End", 15, y0+3)
		x := 0.0
		for _, k := range []struct {
			c string
			w float64
		}{{"ControlLeft", 1.25}, {"MetaLeft", 1.25}, {"AltLeft", 1.25}, {"Space", 6.25}, {"AltRight", 1}, {"Fn", 1}, {"ControlRight", 1}} {
			add(k.c, x, y, k.w)
			x += k.w
		}
		add("ArrowLeft", 13, y)
		add("ArrowDown", 14, y)
		add("ArrowRight", 15, y)
		W, H = 16, y+1
	}
	return kbBoard{keys: keys, w: W, h: H, lang: l.id}
}

func numpad(add func(string, float64, float64, ...float64), nx, y0 float64) {
	add("NumLock", nx, y0)
	add("NumpadDivide", nx+1, y0)
	add("NumpadMultiply", nx+2, y0)
	add("NumpadSubtract", nx+3, y0)
	add("Numpad7", nx, y0+1)
	add("Numpad8", nx+1, y0+1)
	add("Numpad9", nx+2, y0+1)
	add("NumpadAdd", nx+3, y0+1, 1, 2)
	add("Numpad4", nx, y0+2)
	add("Numpad5", nx+1, y0+2)
	add("Numpad6", nx+2, y0+2)
	add("Numpad1", nx, y0+3)
	add("Numpad2", nx+1, y0+3)
	add("Numpad3", nx+2, y0+3)
	add("NumpadEnter", nx+3, y0+3, 1, 2)
	add("Numpad0", nx, y0+4, 2)
	add("NumpadDecimal", nx+2, y0+4)
}

func itoa(i int) string {
	if i < 10 {
		return string(rune('0' + i))
	}
	return string(rune('0'+i/10)) + string(rune('0'+i%10))
}

// codes are the board's distinct keys, without Fn (StellarHub doesn't
// count it: the keyboard never reports it).
func (b kbBoard) codes() []string {
	seen := map[string]bool{}
	var out []string
	for _, k := range b.keys {
		if k.code != "Fn" && !seen[k.code] {
			seen[k.code] = true
			out = append(out, k.code)
		}
	}
	return out
}

// codesFor turns what a terminal reports (bubbletea's key names and the
// characters typed) into the physical keys of this layout.
func (l kbLang) codesFor(key string) []string {
	switch key {
	case "enter":
		return []string{"Enter"}
	case "tab", "shift+tab":
		return []string{"Tab"}
	case "backspace", "ctrl+h":
		return []string{"Backspace"}
	case "esc":
		return []string{"Escape"}
	case " ", "space":
		return []string{"Space"}
	case "up":
		return []string{"ArrowUp"}
	case "down":
		return []string{"ArrowDown"}
	case "left":
		return []string{"ArrowLeft"}
	case "right":
		return []string{"ArrowRight"}
	case "home":
		return []string{"Home"}
	case "end":
		return []string{"End"}
	case "pgup":
		return []string{"PageUp"}
	case "pgdown":
		return []string{"PageDown"}
	case "insert":
		return []string{"Insert"}
	case "delete":
		return []string{"Delete"}
	}
	for _, p := range []string{"ctrl+shift+", "ctrl+alt+", "shift+", "ctrl+", "alt+"} {
		if strings.HasPrefix(key, p) && len(key) > len(p) {
			return l.codesFor(key[len(p):])
		}
	}
	if len(key) >= 2 && key[0] == 'f' && key[1] >= '1' && key[1] <= '9' {
		if n := strings.TrimPrefix(key, "f"); len(n) <= 2 {
			return []string{"F" + n}
		}
	}
	if r := []rune(key); len(r) == 1 {
		ch := string(r)
		if c, ok := l.shift[ch]; ok {
			return []string{c}
		}
		up := strings.ToUpper(ch)
		for code, lbl := range l.keys {
			if lbl == ch || lbl == up {
				return []string{code}
			}
		}
		if up >= "A" && up <= "Z" && len(up) == 1 {
			code := "Key" + up
			if _, moved := l.keys[code]; !moved {
				return []string{code}
			}
			// AZERTY and QWERTZ: the letter is printed on another key.
			for code, lbl := range l.keys {
				if lbl == up {
					return []string{code}
				}
			}
		}
		if ch >= "0" && ch <= "9" {
			if _, moved := l.keys["Digit"+ch]; !moved {
				return []string{"Digit" + ch}
			}
		}
	}
	return nil
}
