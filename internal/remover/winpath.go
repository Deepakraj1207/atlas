package remover

import (
	"regexp"
	"strings"
)

// winPaths are Windows path rules as text, so they run (and are tested)
// anywhere. long, short and real are the PC's answers when there is one:
// a C:\PROGRA~1 name made long, the short form of a long name, and the
// final path behind links; nil leaves the text as it is.
type winPaths struct {
	getenv func(string) string
	long   func(string) string
	short  func(string) string
	real   func(string) string
}

func (w winPaths) Windows() bool { return true }
func (w winPaths) Sep() byte     { return '\\' }

func (w winPaths) IsAbs(p string) bool {
	return len(p) >= 3 && p[1] == ':' && (p[2] == '\\' || p[2] == '/') || strings.HasPrefix(p, `\\`)
}

func (w winPaths) expand(s string) string {
	if !strings.Contains(s, "%") || w.getenv == nil {
		return s
	}
	return envVar.ReplaceAllStringFunc(s, func(m string) string {
		if v := w.getenv(m[1 : len(m)-1]); v != "" {
			return v
		}
		return m
	})
}

// cleanText: variables expanded, quotes and \\?\ \??\ prefixes removed,
// / made \, "." and ".." resolved, doubled separators dropped.
func (w winPaths) cleanText(p string) string {
	p = w.expand(strings.Trim(strings.TrimSpace(p), `"`))
	switch {
	case strings.HasPrefix(p, `\??\`):
		p = p[4:]
	case strings.HasPrefix(strings.ToUpper(p), `\\?\UNC\`):
		p = `\\` + p[8:]
	case strings.HasPrefix(p, `\\?\`):
		p = p[4:]
	}
	p = strings.ReplaceAll(p, "/", `\`)
	unc := strings.HasPrefix(p, `\\`)
	var parts []string
	for i, c := range strings.Split(p, `\`) {
		switch {
		case c == "" && i > 0:
		case c == ".":
		case c == "..":
			if len(parts) > 1 {
				parts = parts[:len(parts)-1]
			}
		default:
			parts = append(parts, c)
		}
	}
	out := strings.Join(parts, `\`)
	if unc {
		out = `\` + out
	}
	if len(out) == 2 && out[1] == ':' {
		out += `\`
	}
	return out
}

// noTrailingDots: Windows ignores trailing dots and spaces in a name.
func noTrailingDots(p string) string {
	parts := strings.Split(p, `\`)
	for i, c := range parts {
		if c != "." && c != ".." {
			if t := strings.TrimRight(c, ". "); t != "" {
				parts[i] = t
			}
		}
	}
	return strings.Join(parts, `\`)
}

func finish(p string) string {
	p = strings.ToLower(noTrailingDots(p))
	if len(p) > 3 {
		p = strings.TrimRight(p, `\`)
	}
	return p
}

func (w winPaths) Clean(p string) string {
	if p == "" {
		return ""
	}
	p = noTrailingDots(w.cleanText(p))
	if len(p) > 3 {
		p = strings.TrimRight(p, `\`)
	}
	return p
}

// Norm is the path for comparisons: lowercase, no trailing separator,
// variables and short (8.3) names expanded.
func (w winPaths) Norm(p string) string {
	if p == "" {
		return ""
	}
	p = noTrailingDots(w.cleanText(p))
	if strings.Contains(p, "~") && w.long != nil && w.IsAbs(p) {
		p = w.long(p)
	}
	return finish(p)
}

// Forms: the text form, where it really is, and its short name.
func (w winPaths) Forms(n string) []string {
	if n == "" {
		return nil
	}
	out := []string{n}
	add := func(f string) {
		if f != "" && !contains(out, f) {
			out = append(out, f)
		}
	}
	if w.real != nil && w.IsAbs(n) && len(n) > 3 {
		add(finish(w.real(n)))
	}
	if w.short != nil && w.IsAbs(n) {
		add(finish(w.short(n)))
	}
	return out
}

var drivePath = regexp.MustCompile(`[a-z]:\\[^"*?<>|\r\n,;]*`)

// ForCompare: a command line or value lowercased with \ and its variables
// expanded; short names in it made long.
func (w winPaths) ForCompare(text string) string {
	t := strings.ReplaceAll(strings.ToLower(w.expand(text)), "/", `\`)
	if strings.Contains(t, "~") && w.long != nil {
		t = drivePath.ReplaceAllStringFunc(t, func(m string) string { return w.Norm(m) })
	}
	return t
}
