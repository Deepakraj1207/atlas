// Package hwinfo reads the hardware details and recent errors the Live
// Monitor shows besides the live load: disks, memory modules, battery
// wear, network connections and the system log's errors of the last week.
// It only reads.
package hwinfo

import (
	"context"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

// Days is how far back the health check looks, as StellarHub does.
const Days = 7

// Service implements core.DetailsService.
type Service struct {
	now func() time.Time
}

// New returns the service for this computer.
func New() *Service { return &Service{now: time.Now} }

var _ core.DetailsService = (*Service)(nil)

// Hardware reads the details once.
func (s *Service) Hardware(ctx context.Context) (core.Hardware, error) { return readHardware(ctx) }

// Health reads the errors of the last Days days.
func (s *Service) Health(ctx context.Context) (core.HealthReport, error) {
	r := core.HealthReport{Days: Days}
	evs, err := readEvents(ctx, s.now().Add(-Days*24*time.Hour))
	if err != nil {
		r.EventsErr = err.Error()
	}
	r.Events = group(evs)
	r.FastStartup = fastStartup()
	return r, nil
}

var digits = regexp.MustCompile(`[0-9]+`)

// group joins the same error from the same source: newest first, with how
// many times it happened.
func group(evs []core.HealthEvent) []core.HealthEvent {
	type key struct {
		src string
		id  int
		msg string
	}
	at := map[key]int{}
	var out []core.HealthEvent
	for _, e := range evs {
		k := key{e.Source, e.ID, ""}
		if e.ID == 0 { // no event IDs (Linux): the message without its numbers
			k.msg = digits.ReplaceAllString(firstLine(e.Message), "#")
		}
		i, ok := at[k]
		if !ok {
			e.Count = 1
			e.Message = firstLine(e.Message)
			at[k] = len(out)
			out = append(out, e)
			continue
		}
		g := &out[i]
		g.Count++
		g.Level = min(g.Level, e.Level)
		if e.Last.After(g.Last) {
			g.Last, g.Message = e.Last, firstLine(e.Message)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Last.After(out[j].Last) })
	if len(out) > 30 {
		out = out[:30]
	}
	return out
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	if r := []rune(s); len(r) > 200 {
		s = string(r[:200]) + "…"
	}
	return s
}
