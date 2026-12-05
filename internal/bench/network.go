package bench

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
)

// netHost is the speed test server: Cloudflare's public speed test.
const netHost = "speed.cloudflare.com"

// netCap is the most data moved in each direction, so a very fast line
// doesn't use gigabytes.
const netCap = 600 * 1000 * 1000

func (s *Service) unreachable() error {
	return fmt.Errorf("could not reach %s. Check your internet connection", s.host)
}

// client makes HTTP/1.1 connections, one per stream, as StellarHub's test
// does (HTTP/2 would share one connection).
func (s *Service) client() *http.Client {
	return &http.Client{Transport: &http.Transport{
		Proxy:               http.ProxyFromEnvironment,
		TLSClientConfig:     s.tls,
		ForceAttemptHTTP2:   false,
		TLSNextProto:        map[string]func(string, *tls.Conn) http.RoundTripper{},
		MaxIdleConnsPerHost: 8,
		DisableCompression:  true,
		DialContext:         (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
		TLSHandshakeTimeout: 10 * time.Second,
	}}
}

func (s *Service) request(ctx context.Context, method, path string, body io.Reader, n int64) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, "https://"+s.host+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "ATLAS benchmark")
	req.Header.Set("Accept-Encoding", "identity")
	if body != nil {
		req.ContentLength = n
		req.Header.Set("Content-Type", "application/octet-stream")
	}
	return req, nil
}

// zeros is an upload body that counts what it sends and ends early when
// told to stop.
type zeros struct {
	left  int64
	moved *atomic.Int64
	stop  *atomic.Bool
}

var zeroChunk = make([]byte, 64*1024)

func (z *zeros) Read(p []byte) (int, error) {
	if z.stop.Load() {
		return 0, errors.New("stopped")
	}
	if z.left <= 0 {
		return 0, io.EOF
	}
	n := copy(p, zeroChunk[:min(int64(len(zeroChunk)), z.left)])
	z.left -= int64(n)
	z.moved.Add(int64(n))
	return n, nil
}

// transfer runs nconn streams for secs and returns Mbit/s measured after a
// one-second ramp-up, and the bytes moved.
func (s *Service) transfer(ctx context.Context, cl *http.Client, up bool, secs float64, nconn int, report func(rate, frac float64)) (float64, int64, error) {
	var moved atomic.Int64
	var stop atomic.Bool
	var alive atomic.Int32
	var wg sync.WaitGroup
	tctx, cancel := context.WithCancel(ctx)
	defer cancel()
	for range nconn {
		wg.Add(1)
		alive.Add(1)
		go func() {
			defer wg.Done()
			defer alive.Add(-1)
			buf := make([]byte, 64*1024)
			for !stop.Load() {
				var req *http.Request
				var err error
				if up {
					const total = 8 * 1000 * 1000
					req, err = s.request(tctx, "POST", "/__up", &zeros{left: total, moved: &moved, stop: &stop}, total)
				} else {
					req, err = s.request(tctx, "GET", "/__down?bytes=25000000", nil, 0)
				}
				if err != nil {
					return
				}
				resp, err := cl.Do(req)
				if err != nil {
					return // a dropped connection only ends that stream
				}
				for !stop.Load() {
					n, err := resp.Body.Read(buf)
					if !up {
						moved.Add(int64(n))
					}
					if err != nil {
						break
					}
				}
				resp.Body.Close()
				if resp.StatusCode >= 400 {
					return
				}
			}
		}()
	}
	t0 := time.Now()
	var baseT time.Time
	var baseB int64
	lastT, lastB := t0, int64(0)
	tick := time.NewTicker(200 * time.Millisecond)
loop:
	for {
		select {
		case <-ctx.Done():
			break loop
		case now := <-tick.C:
			tot := moved.Load()
			if baseT.IsZero() && now.Sub(t0) >= time.Second {
				baseT, baseB = now, tot
			}
			report(float64(tot-lastB)*8/1e6/max(now.Sub(lastT).Seconds(), 1e-6), min(1, now.Sub(t0).Seconds()/secs))
			lastT, lastB = now, tot
			if now.Sub(t0).Seconds() >= secs || tot >= netCap || alive.Load() == 0 {
				break loop
			}
		}
	}
	tick.Stop()
	stop.Store(true)
	endT, endB := time.Now(), moved.Load()
	cancel()
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return 0, 0, err
	}
	if baseT.IsZero() || endT.Sub(baseT) < 500*time.Millisecond {
		baseT, baseB = t0, 0
	}
	if endB-baseB <= 0 {
		return 0, 0, s.unreachable()
	}
	return float64(endB-baseB) * 8 / 1e6 / endT.Sub(baseT).Seconds(), endB, nil
}

// network is StellarHub's internet speed test.
func (s *Service) network(ctx context.Context, scale float64, progress func(core.BenchProgress)) (core.NetBench, error) {
	t0 := time.Now()
	scale = max(.2, scale)
	r := core.NetBench{Host: s.host}
	rep := newReporter(progress)
	rep.send(core.BenchProgress{Frac: .01, Title: "Connecting to " + s.host + "…"}, true)
	cl := s.client()
	defer cl.CloseIdleConnections()
	ping := func() (time.Duration, http.Header, error) {
		req, err := s.request(ctx, "GET", "/__down?bytes=0", nil, 0)
		if err != nil {
			return 0, nil, err
		}
		t := time.Now()
		resp, err := cl.Do(req)
		if err != nil {
			return 0, nil, err
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		return time.Since(t), resp.Header, nil
	}
	_, h, err := ping()
	if err != nil {
		if ctx.Err() != nil {
			return r, ctx.Err()
		}
		return r, s.unreachable()
	}
	r.Server = serverName(h.Get("colo"), h.Get("city"))
	// latency: the time to open a TCP connection (one round trip), 12
	// samples. Where only a proxy reaches the internet, the time of a small
	// request on the open connection instead.
	var lat []float64
	addrs, _ := net.DefaultResolver.LookupHost(ctx, s.host)
	direct := len(addrs) > 0
	for i := range 12 {
		if err := ctx.Err(); err != nil {
			return r, err
		}
		if direct {
			d := net.Dialer{Timeout: 3 * time.Second}
			t := time.Now()
			c, err := d.DialContext(ctx, "tcp", net.JoinHostPort(addrs[0], "443"))
			if err == nil {
				lat = append(lat, float64(time.Since(t).Microseconds())/1000)
				c.Close()
			} else if i == 1 && len(lat) == 0 {
				direct = false
			}
		} else if d, _, err := ping(); err == nil {
			lat = append(lat, float64(d.Microseconds())/1000)
		}
		p := core.BenchProgress{Frac: float64(i+1) / 12 / 3, Title: "Measuring latency…", Unit: "ms"}
		if len(lat) > 0 {
			p.Rate = round1(lat[len(lat)-1])
		}
		rep.send(p, true)
		time.Sleep(50 * time.Millisecond)
	}
	if len(lat) == 0 {
		return r, s.unreachable()
	}
	if len(lat) > 4 {
		lat = lat[1:] // the first connection also pays for cold caches along the way
	}
	r.Latency = round1(median(lat))
	jit := 0.0
	for i := 1; i < len(lat); i++ {
		jit += abs(lat[i] - lat[i-1])
	}
	r.Jitter = round1(jit / float64(max(1, len(lat)-1)))
	rep.done["latency"], rep.done["jitter"] = r.Latency, r.Jitter
	for step, up := range []bool{false, true} {
		title, key := "Measuring download speed…", "down"
		if up {
			title, key = "Measuring upload speed…", "up"
		}
		mbps, moved, err := s.transfer(ctx, cl, up, 7*scale, 4, func(rate, frac float64) {
			rep.send(core.BenchProgress{Frac: (float64(step+1) + frac) / 3, Title: title, Rate: round1(rate), Unit: "Mbps"}, false)
		})
		if err != nil {
			return r, err
		}
		if up {
			r.Up, r.UpMB = round1(mbps), int(float64(moved)/1e6+.5)
		} else {
			r.Down, r.DownMB = round1(mbps), int(float64(moved)/1e6+.5)
		}
		rep.done[key] = round1(mbps)
		rep.send(core.BenchProgress{Frac: float64(step+2) / 3, Title: title, Rate: round1(mbps), Unit: "Mbps"}, true)
	}
	r.Secs = round1(time.Since(t0).Seconds())
	return r, nil
}

func serverName(colo, city string) string {
	colo, city = strings.TrimSpace(colo), strings.TrimSpace(city)
	switch {
	case city != "" && colo != "":
		return city + " (" + colo + ")"
	case city != "":
		return city
	}
	return colo
}

func abs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}
