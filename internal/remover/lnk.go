package remover

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"os"
	"regexp"
	"strings"
	"unicode/utf16"
)

// Shell link (.lnk, MS-SHLLINK) flags.
const (
	lnkIDList   = 0x1
	lnkLinkInfo = 0x2
	lnkName     = 0x4
	lnkRelPath  = 0x8
	lnkWorkDir  = 0x10
	lnkArgs     = 0x20
	lnkIcon     = 0x40
	lnkUnicode  = 0x80
)

// LnkInfo is what a .lnk points to.
type LnkInfo struct {
	Target, Args, WorkDir, Icon string
	FromIcon                    bool
}

func cstr(b []byte, off int, wide bool) string {
	if off < 0 || off >= len(b) {
		return ""
	}
	if wide {
		var u []uint16
		for i := off; i+1 < len(b); i += 2 {
			c := binary.LittleEndian.Uint16(b[i:])
			if c == 0 {
				break
			}
			u = append(u, c)
		}
		return string(utf16.Decode(u))
	}
	end := bytes.IndexByte(b[off:], 0)
	if end < 0 {
		end = len(b) - off
	}
	return string(b[off : off+end])
}

func u16s(b []byte) string {
	u := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		c := binary.LittleEndian.Uint16(b[i:])
		if c == 0 {
			break
		}
		u = append(u, c)
	}
	return string(utf16.Decode(u))
}

// ParseLnk reads a shell link without COM (StellarHub's read_lnk). dir is
// the link's folder, for a relative target; expand expands %variables%.
func ParseLnk(data []byte, dir string, expand func(string) string) (out LnkInfo) {
	defer func() { _ = recover() }() // a truncated file gives what was read
	if len(data) < 0x4C || binary.LittleEndian.Uint32(data) != 0x4C {
		return
	}
	defer func() {
		if expand != nil {
			out.Target, out.WorkDir, out.Icon = expand(out.Target), expand(out.WorkDir), expand(out.Icon)
		}
	}()
	flags := binary.LittleEndian.Uint32(data[0x14:])
	off := 0x4C
	u32 := func(o int) int { return int(binary.LittleEndian.Uint32(data[o:])) }
	if flags&lnkIDList != 0 {
		off += 2 + int(binary.LittleEndian.Uint16(data[off:]))
	}
	if flags&lnkLinkInfo != 0 {
		size, hdr, liFlags := u32(off), u32(off+4), u32(off+8)
		baseOff, suffixOff := u32(off+16), u32(off+24)
		if liFlags&1 != 0 {
			var base, suffix string
			if hdr >= 0x24 {
				if bu := u32(off + 0x1C); bu != 0 {
					base = cstr(data, off+bu, true)
				} else {
					base = cstr(data, off+baseOff, false)
				}
				if su := u32(off + 0x20); su != 0 {
					suffix = cstr(data, off+su, true)
				} else {
					suffix = cstr(data, off+suffixOff, false)
				}
			} else {
				base, suffix = cstr(data, off+baseOff, false), cstr(data, off+suffixOff, false)
			}
			out.Target = base
			if suffix != "" {
				out.Target = strings.TrimRight(base, `\`) + `\` + suffix
			}
		}
		off += size
	}
	wide := flags&lnkUnicode != 0
	var rel string
	for _, f := range []uint32{lnkName, lnkRelPath, lnkWorkDir, lnkArgs, lnkIcon} {
		if flags&f == 0 {
			continue
		}
		n := int(binary.LittleEndian.Uint16(data[off:]))
		off += 2
		size := n
		if wide {
			size *= 2
		}
		raw := data[off : off+size]
		off += size
		var s string
		if wide {
			s = u16s(raw)
		} else {
			s, _, _ = strings.Cut(string(raw), "\x00")
		}
		switch f {
		case lnkRelPath:
			rel = s
		case lnkWorkDir:
			out.WorkDir = s
		case lnkArgs:
			out.Args = s
		case lnkIcon:
			out.Icon = s
		}
	}
	// Extra blocks: the environment-variable target (%ProgramFiles%\…).
	for off+8 <= len(data) {
		size, sig := u32(off), uint32(u32(off+4))
		if size < 8 {
			break
		}
		if sig == 0xA0000001 && out.Target == "" && off+8+260+520 <= len(data) {
			out.Target = u16s(data[off+8+260 : off+8+260+520])
			if out.Target == "" {
				out.Target = cstr(data, off+8, false)
			}
		}
		off += size
	}
	if out.Target == "" && rel != "" && dir != "" {
		out.Target = winClean(strings.TrimRight(dir, `\`) + `\` + rel)
	}
	if out.Target == "" && out.Icon != "" {
		out.Target, _, _ = strings.Cut(out.Icon, ",")
		out.FromIcon = true
	}
	return
}

// winClean resolves "." and ".." in a Windows path.
func winClean(p string) string {
	parts := strings.Split(p, `\`)
	var out []string
	for _, c := range parts {
		switch c {
		case ".":
		case "..":
			if len(out) > 1 {
				out = out[:len(out)-1]
			}
		default:
			out = append(out, c)
		}
	}
	return strings.Join(out, `\`)
}

// ParseURLFile reads an Internet shortcut's URL and icon.
func ParseURLFile(data []byte) (url, icon string) {
	in := false
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "[") {
			in = strings.EqualFold(line, "[InternetShortcut]")
			continue
		}
		if !in {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "url":
			url = v
		case "iconfile":
			icon = v
		}
	}
	return
}

// readShortcut reads a .lnk or .url file.
func readShortcut(path string, expand func(string) string) Shortcut {
	data, err := os.ReadFile(path)
	if err != nil {
		return Shortcut{Path: path}
	}
	low := strings.ToLower(path)
	switch {
	case strings.HasSuffix(low, ".lnk"):
		dir := path
		if i := strings.LastIndexAny(path, `\/`); i >= 0 {
			dir = path[:i]
		}
		l := ParseLnk(data, dir, expand)
		return Shortcut{Path: path, Target: l.Target, WorkDir: l.WorkDir}
	case strings.HasSuffix(low, ".url"):
		u, _ := ParseURLFile(data)
		return Shortcut{Path: path, Target: u}
	}
	return Shortcut{Path: path}
}

// ---- scheduled tasks ----------------------------------------------------------

type taskXML struct {
	Actions struct {
		Exec []struct {
			Command   string `xml:"Command"`
			Arguments string `xml:"Arguments"`
		} `xml:"Exec"`
	} `xml:"Actions"`
}

// ParseTaskXML reads a task's commands from its XML definition.
func ParseTaskXML(text, uri string, expand func(string) string) (Task, bool) {
	text = strings.TrimPrefix(text, "\ufeff")
	// The definition says UTF-16; it has been decoded already.
	text = regexp.MustCompile(`(?i)encoding="UTF-16"`).ReplaceAllString(text, `encoding="UTF-8"`)
	var x taskXML
	if err := xml.Unmarshal([]byte(text), &x); err != nil {
		return Task{}, false
	}
	t := Task{Path: uri, Name: uri[strings.LastIndex(uri, `\`)+1:]}
	for _, e := range x.Actions.Exec {
		c := strings.Trim(strings.TrimSpace(e.Command), `"`)
		if expand != nil {
			c = expand(c)
		}
		t.Commands = append(t.Commands, [2]string{c, strings.TrimSpace(e.Arguments)})
	}
	return t, true
}

var taskSplit = regexp.MustCompile(`<!-- (.*?) -->`)

// ParseTaskDump splits "schtasks /query /xml ONE" into tasks, leaving out
// Microsoft's own.
func ParseTaskDump(text string, expand func(string) string) []Task {
	if !strings.Contains(text, "<Tasks>") {
		return nil
	}
	idx := taskSplit.FindAllStringSubmatchIndex(text, -1)
	var out []Task
	for i, m := range idx {
		uri := strings.TrimSpace(text[m[2]:m[3]])
		if strings.HasPrefix(strings.ToLower(uri), `\microsoft\`) {
			continue
		}
		end := len(text)
		if i+1 < len(idx) {
			end = idx[i+1][0]
		}
		body := strings.TrimSpace(strings.ReplaceAll(text[m[1]:end], "\r", ""))
		body = strings.TrimSpace(strings.TrimSuffix(body, "</Tasks>"))
		if t, ok := ParseTaskXML(body, uri, expand); ok {
			out = append(out, t)
		}
	}
	return out
}

func utf16Encode(s string) []uint16 { return utf16.Encode([]rune(s)) }
