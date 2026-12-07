package backups

import (
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

// Pure parsers (StellarHub's engine/backups.py, tested).

const guidRE = `[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`

// unbounded is the "no limit" size Windows reports.
const unbounded = math.MaxUint64

var (
	cimRE     = regexp.MustCompile(`^(\d{14})(?:\.(\d{1,6}))?([+-])(\d{3})$`)
	msDateRE  = regexp.MustCompile(`^/Date\((-?\d+)\)/$`)
	volRE     = regexp.MustCompile(`Volume\{(` + guidRE + `)\}`)
	sppDrive  = regexp.MustCompile(`\(([A-Za-z])%3A\)`)
	sizeRE    = regexp.MustCompile(`(?i)(\d[\d.,\x{00a0}\x{202f} ]*)\s*(bytes?|octets?|KB|MB|GB|TB|PB|Ko|Mo|Go|To|B)([A-Za-z]?)`)
	pctRE     = regexp.MustCompile(`\((\d+(?:[.,]\d+)?)\s*%\)`)
	storVolRE = regexp.MustCompile(`(?:\(([A-Za-z]):\))?\s*\\\\\?\\Volume\{(` + guidRE + `)\}`)
	guidOnly  = regexp.MustCompile(`^` + guidRE + `$`)
)

// parseTime reads a CIM date ("20261118163012.123456-300"), "/Date(ms)/" or
// ISO 8601. ok is false if it can't be read.
func parseTime(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	if m := cimRE.FindStringSubmatch(s); m != nil {
		t, err := time.Parse("20060102150405", m[1])
		if err != nil {
			return time.Time{}, false
		}
		if m[2] != "" {
			us, _ := strconv.Atoi((m[2] + "000000")[:6])
			t = t.Add(time.Duration(us) * time.Microsecond)
		}
		off, _ := strconv.Atoi(m[4]) // minutes east of UTC
		if m[3] == "-" {
			off = -off
		}
		return t.Add(-time.Duration(off) * time.Minute), true
	}
	if m := msDateRE.FindStringSubmatch(s); m != nil {
		ms, _ := strconv.ParseInt(m[1], 10, 64)
		return time.UnixMilli(ms).UTC(), true
	}
	for _, f := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.9999999", "2006-01-02T15:04:05", "2006-01-02 15:04:05"} {
		if t, err := time.Parse(f, strings.Replace(s, "Z", "+00:00", 1)); err == nil {
			return t.UTC(), true
		}
		if t, err := time.Parse(f, s); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

// rawPoint is a row of Get-ComputerRestorePoint.
type rawPoint struct {
	Seq  *int   `json:"seq"`
	Desc string `json:"desc"`
	Type *int   `json:"type"`
	T    string `json:"t"`
}

// parsePoints keeps the rows that have a sequence number, newest first.
func parsePoints(rows []rawPoint) []core.RestorePoint {
	out := []core.RestorePoint{}
	for _, r := range rows {
		if r.Seq == nil {
			continue
		}
		p := core.RestorePoint{Seq: *r.Seq, Desc: r.Desc, Type: -1}
		if r.Type != nil {
			p.Type = *r.Type
		}
		p.At, _ = parseTime(r.T)
		out = append(out, p)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Seq > out[j].Seq })
	return out
}

// parseSPPClients reads the System Restore client's value (one entry per
// protected volume, like `\\?\Volume{56580811-...}\:(C%3A)`) → volume guid
// (lower case) → drive letter, or "".
func parseSPPClients(entries []string) map[string]string {
	out := map[string]string{}
	for _, e := range entries {
		m := volRE.FindStringSubmatch(e)
		if m == nil {
			continue
		}
		d := ""
		if dm := sppDrive.FindStringSubmatch(e); dm != nil {
			d = strings.ToUpper(dm[1]) + ":"
		}
		out[strings.ToLower(m[1])] = d
	}
	return out
}

// parseSize reads "4.66 GB (5%)", "4,66 GB", "0 bytes", "512 KB", "1,5 Go"
// → bytes; -1 for anything else (UNBOUNDED…).
func parseSize(s string) int64 {
	for _, m := range sizeRE.FindAllStringSubmatch(s, -1) {
		if m[3] != "" { // a longer word ("Bytesize"): not a unit
			continue
		}
		num := strings.NewReplacer(" ", "", " ", "", " ", "").Replace(m[1])
		switch {
		case strings.Contains(num, ",") && strings.Contains(num, "."):
			if strings.LastIndex(num, ",") > strings.LastIndex(num, ".") {
				num = strings.ReplaceAll(strings.ReplaceAll(num, ".", ""), ",", ".")
			} else {
				num = strings.ReplaceAll(num, ",", "")
			}
		case strings.Contains(num, ","):
			num = strings.ReplaceAll(num, ",", ".")
		}
		v, err := strconv.ParseFloat(num, 64)
		if err != nil {
			return -1
		}
		u := strings.ToUpper(m[2])
		mult := 1.0
		switch {
		case strings.HasPrefix(u, "BYTE"), strings.HasPrefix(u, "OCTET"), u == "B":
		case u[0] == 'K':
			mult = 1 << 10
		case u[0] == 'M':
			mult = 1 << 20
		case u[0] == 'G':
			mult = 1 << 30
		case u[0] == 'T':
			mult = 1 << 40
		case u[0] == 'P':
			mult = 1 << 50
		}
		return int64(math.Round(v * mult))
	}
	return -1
}

// parsePct reads "(5%)"; -1 when there is none.
func parsePct(s string) float64 {
	m := pctRE.FindStringSubmatch(s)
	if m == nil {
		return -1
	}
	v, err := strconv.ParseFloat(strings.Replace(m[1], ",", ".", 1), 64)
	if err != nil {
		return -1
	}
	return v
}

// storage is one shadow storage association: the space for restore points.
type storage struct {
	Drive, Vol, On string
	Used, Alloc    int64
	Max            int64 // 0: no limit; -1 unknown
	MaxPct         float64
}

// parseShadowStorage reads `vssadmin list shadowstorage`. Windows
// translates the labels, so it goes by position: two volume lines ("for
// volume", "storage volume") then the used, allocated and maximum space.
func parseShadowStorage(text string) []storage {
	var lines []string
	for _, l := range strings.Split(text, "\n") {
		lines = append(lines, strings.TrimSpace(l))
	}
	drive := func(s string) string {
		if s == "" {
			return ""
		}
		return strings.ToUpper(s) + ":"
	}
	var out []storage
	for i := 0; i < len(lines); {
		m1 := storVolRE.FindStringSubmatch(lines[i])
		var m2 []string
		if i+1 < len(lines) {
			m2 = storVolRE.FindStringSubmatch(lines[i+1])
		}
		if m1 != nil && m2 != nil && i+4 < len(lines) {
			vals := lines[i+2 : i+5]
			ok := true
			for _, v := range vals {
				ok = ok && strings.Contains(v, ":")
			}
			if ok {
				after := func(v string) string { return v[strings.Index(v, ":")+1:] }
				st := storage{Drive: drive(m1[1]), Vol: strings.ToLower(m1[2]), On: drive(m2[1]),
					Used: parseSize(after(vals[0])), Alloc: parseSize(after(vals[1])), Max: parseSize(after(vals[2])), MaxPct: parsePct(after(vals[2]))}
				if st.Max < 0 {
					st.Max = 0 // UNBOUNDED
				}
				out = append(out, st)
				i += 5
				continue
			}
		}
		i++
	}
	return out
}

// cimStorage is a Win32_ShadowStorage row.
type cimStorage struct {
	Vol   string  `json:"vol"`
	Used  *uint64 `json:"used"`
	Alloc *uint64 `json:"alloc"`
	Max   *uint64 `json:"max"`
}

func storageFromCIM(rows []cimStorage) []storage {
	out := []storage{}
	n := func(p *uint64) int64 {
		if p == nil {
			return -1
		}
		return int64(min(*p, math.MaxInt64))
	}
	for _, r := range rows {
		m := volRE.FindStringSubmatch(r.Vol)
		if m == nil {
			continue
		}
		st := storage{Vol: strings.ToLower(m[1]), Used: n(r.Used), Alloc: n(r.Alloc), Max: n(r.Max), MaxPct: -1}
		if r.Max != nil && *r.Max >= unbounded {
			st.Max = 0
		}
		out = append(out, st)
	}
	return out
}

// rawShadow is a Win32_ShadowCopy row.
type rawShadow struct {
	ID  string `json:"id"`
	Vol string `json:"vol"`
	T   string `json:"t"`
}

// matchShadows pairs each restore point with the shadow copy Windows made
// for it: same system volume, created within tolerance, and the only
// candidate (anything ambiguous stays unpaired). → seq → shadow id.
func matchShadows(points []core.RestorePoint, shadows []rawShadow, systemVol string, tolerance time.Duration) map[int]string {
	type cand struct {
		id string
		t  time.Time
	}
	var cands []cand
	for _, s := range shadows {
		vol := volRE.FindStringSubmatch(s.Vol)
		sid := strings.Trim(strings.TrimSpace(s.ID), "{}")
		ts, ok := parseTime(s.T)
		if vol != nil && strings.EqualFold(vol[1], systemVol) && ok && guidOnly.MatchString(sid) {
			cands = append(cands, cand{strings.ToLower(sid), ts})
		}
	}
	near := func(a, b time.Time) bool { d := a.Sub(b); return d <= tolerance && d >= -tolerance }
	out := map[int]string{}
	for i, p := range points {
		if p.At.IsZero() {
			continue
		}
		var hit []cand
		for _, c := range cands {
			if near(c.t, p.At) {
				hit = append(hit, c)
			}
		}
		if len(hit) != 1 {
			continue
		}
		// the shadow must be close to this point and to no other one
		rival := false
		for j, q := range points {
			if j != i && !q.At.IsZero() && near(hit[0].t, q.At) {
				rival = true
			}
		}
		if !rival {
			out[p.Seq] = hit[0].id
		}
	}
	return out
}

// driveRows builds the drives' System Protection. protected is nil when it
// can't be read.
func driveRows(drives []string, sysDrive string, guid func(string) string, total func(string) int64, protected map[string]string, stor []storage) []core.ProtectedDrive {
	rows := []core.ProtectedDrive{}
	for _, d := range drives {
		g := guid(d)
		r := core.ProtectedDrive{Drive: d, System: strings.EqualFold(d, sysDrive), Total: total(d), Used: -1, Max: -1, MaxPct: -1}
		if protected != nil {
			_, on := protected[g]
			r.Enabled = &on
		}
		for _, s := range stor {
			if (g != "" && s.Vol == g) || strings.EqualFold(s.Drive, d) {
				r.Used, r.Max, r.MaxPct = s.Used, s.Max, s.MaxPct
				break
			}
		}
		if r.MaxPct < 0 && r.Max > 0 && r.Total > 0 {
			r.MaxPct = math.Round(float64(r.Max)/float64(r.Total)*1000) / 10
		}
		rows = append(rows, r)
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].System != rows[j].System {
			return rows[i].System
		}
		return rows[i].Drive < rows[j].Drive
	})
	return rows
}
