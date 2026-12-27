package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/CharlesJUDITH/omlxtop/internal/demo"
	"github.com/CharlesJUDITH/omlxtop/internal/mac"
	"github.com/CharlesJUDITH/omlxtop/internal/omlx"
	"github.com/CharlesJUDITH/omlxtop/internal/prom"
	"github.com/CharlesJUDITH/omlxtop/internal/ui"
)

// source is where the readings of one server come from.
type source struct {
	name   string
	target omlx.Target
	client *omlx.Client
	host   string
	watch  func(ctx context.Context, out func(mac.Sample)) // nil when there is no Mac to read
	why    string                                          // why watch is nil
	close  func()
}

// openAll opens every address given with --url, or the one that is found
// without. An address can carry a name, as in studio=http://...
func openAll(o options) ([]*source, error) {
	if len(o.urls) == 0 {
		s, err := open(o)
		if err != nil {
			return nil, err
		}
		return []*source{s}, nil
	}
	var all []*source
	seen := map[string]bool{}
	for i, raw := range o.urls {
		one := o
		one.url = raw
		if name, rest, ok := strings.Cut(raw, "="); ok && name != "" && !strings.ContainsAny(name, "/:?") {
			one.name, one.url = name, rest
		}
		if one.url == "" {
			return nil, errors.New("--url needs an address")
		}
		one.many, one.nth = len(o.urls) > 1, i+1
		s, err := open(one)
		if err != nil {
			return nil, err
		}
		if seen[s.name] {
			return nil, fmt.Errorf("two servers are called %q. Name them, as in --url studio=http://...", s.name)
		}
		seen[s.name] = true
		all = append(all, s)
	}
	return all, nil
}

func open(o options) (*source, error) {
	s := &source{close: func() {}}
	if o.demo {
		sim := demo.New(time.Now(), 3)
		url, stop, err := demo.Serve(sim)
		if err != nil {
			return nil, err
		}
		s.close = stop
		// Nothing of this computer's settings or keys goes into the demo.
		none := omlx.Env{Getenv: func(string) string { return "" }, Home: filepath.Join(os.DevNull, "none")}
		if s.target, err = omlx.Discover(url, none); err != nil {
			return nil, err
		}
		s.watch = func(ctx context.Context, out func(mac.Sample)) {
			t := time.NewTicker(time.Second)
			defer t.Stop()
			for {
				out(sim.Sensors(time.Now()))
				select {
				case <-ctx.Done():
					return
				case <-t.C:
				}
			}
		}
	} else {
		env := omlx.SystemEnv()
		if o.many {
			// Each server can have a key of its own.
			env.Getenv = func(k string) string {
				if k == "OMLXTOP_API_KEY" {
					if v := os.Getenv(fmt.Sprintf("%s_%d", k, o.nth)); v != "" {
						return v
					}
				}
				return os.Getenv(k)
			}
		}
		var err error
		if s.target, err = omlx.Discover(o.url, env); err != nil {
			return nil, err
		}
		exe, err := os.Executable()
		switch {
		case !mac.Supported:
			s.why = "this isn't a Mac"
		case o.noMac:
			s.why = "left out with --no-mac"
		case !s.target.Local:
			s.why = "oMLX runs on another computer"
		case o.many && !s.target.Own:
			// Among several, a local address is most likely a tunnel.
			s.why = "this address isn't the one of this Mac's own oMLX"
		case err != nil:
			s.why = "the sensor process can't be started"
		default:
			s.watch = func(ctx context.Context, out func(mac.Sample)) { mac.Watch(ctx, exe, time.Second, out) }
		}
	}
	s.client, s.host = omlx.NewClient(s.target), s.target.Hostname()
	if s.name = o.name; s.name == "" {
		s.name = s.host
	}
	return s, nil
}

func (s *source) start(ctx context.Context, every time.Duration, snap func(omlx.Snapshot), sample func(mac.Sample)) {
	go s.client.Run(ctx, every, snap)
	if s.watch != nil {
		go s.watch(ctx, sample)
	}
}

// feeds collects the readings of all servers when there is no live screen.
// Whoever looks at the trackers has to hold mu.
type feeds struct {
	mu                sync.Mutex
	srcs              []*source
	servers           []*ui.Server
	haveMac, haveSnap []bool
	began             time.Time
}

func collect(ctx context.Context, srcs []*source, servers []*ui.Server, every time.Duration, after func(int)) *feeds {
	f := &feeds{srcs: srcs, servers: servers, haveMac: make([]bool, len(srcs)), haveSnap: make([]bool, len(srcs)), began: time.Now()}
	for i, src := range srcs {
		f.haveMac[i] = src.watch == nil
		src.start(ctx, every, func(x omlx.Snapshot) {
			f.mu.Lock()
			defer f.mu.Unlock()
			servers[i].T.Snapshot(x, time.Now())
			f.haveSnap[i] = true
			after(i)
		}, func(x mac.Sample) {
			f.mu.Lock()
			defer f.mu.Unlock()
			servers[i].T.Sample(x, time.Now())
			f.haveMac[i] = true
		})
	}
	return f
}

// ready says whether there is enough for a first line. The Mac may be late.
func (f *feeds) ready(i int) bool {
	return f.haveSnap[i] && (f.haveMac[i] || time.Since(f.began) >= 5*time.Second)
}

type line struct {
	At       time.Time      `json:"at"`
	Server   string         `json:"server,omitempty"` // only with several
	Sample   bool           `json:"sample_data,omitempty"`
	Access   string         `json:"access"`
	Error    string         `json:"error,omitempty"`
	ReadTPS  float64        `json:"prompt_tokens_per_second"`
	WriteTPS float64        `json:"written_tokens_per_second"`
	Joules   *float64       `json:"joules_per_written_token,omitempty"`
	Whole    *bool          `json:"joules_whole_mac,omitempty"`
	Activity *omlx.Activity `json:"activity,omitempty"`
	Stats    *omlx.Stats    `json:"stats,omitempty"`
	Status   *omlx.Status   `json:"status,omitempty"`
	Mac      *mac.Sample    `json:"mac,omitempty"`
	Notes    []string       `json:"notes,omitempty"`
	Problems []problem      `json:"problems,omitempty"`
}

type problem struct {
	Level string `json:"level"` // info, warning or serious
	Area  string `json:"area"`
	Text  string `json:"text"`
	Try   string `json:"try,omitempty"`
}

// line is what is known of server i. The caller holds mu.
func (f *feeds) line(i int, sample bool) line {
	t, now := f.servers[i].T, time.Now()
	l := line{At: now, Sample: sample, Access: t.Snap.Access.String(), Error: t.Snap.Error, ReadTPS: t.ReadTPS, WriteTPS: t.WriteTPS}
	if len(f.servers) > 1 {
		l.Server = f.servers[i].Name
	}
	if t.Snap.Access == omlx.Full {
		l.Activity, l.Stats = t.Snap.Activity, t.Snap.Stats
	} else if t.Snap.Access == omlx.Basic {
		l.Status = t.Snap.Status
	}
	if j, whole, ok := t.JoulesPerToken(); ok {
		l.Joules, l.Whole = &j, &whole
	}
	if t.Mac.Source != "" {
		m := t.Mac
		l.Mac = &m
	}
	for _, x := range t.Notes(now) {
		l.Notes = append(l.Notes, x.Text)
	}
	for _, x := range t.Problems(now) {
		l.Problems = append(l.Problems, problem{[...]string{"info", "warning", "serious"}[x.Level], x.Area, x.Text, x.Try})
	}
	// The activity inside stats is there for old servers, and is a copy.
	if l.Stats != nil {
		c := *l.Stats
		c.Activity = nil
		l.Stats = &c
	}
	return l
}

// stream prints readings as JSON, one line a second or slower for each server.
func (f *feeds) stream(ctx context.Context, o options, out io.Writer) error {
	enc := json.NewEncoder(out)
	tick := time.NewTicker(max(o.interval, time.Second))
	defer tick.Stop()
	for n := 0; ; {
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
		var lines []line
		f.mu.Lock()
		for i := range f.servers {
			if f.ready(i) {
				lines = append(lines, f.line(i, o.demo))
			}
		}
		f.mu.Unlock()
		for _, l := range lines {
			if err := enc.Encode(l); err != nil {
				return nil // the reader went away
			}
			if n++; o.count > 0 && n >= o.count {
				return nil
			}
		}
	}
}

// serve answers Prometheus until ctx ends.
func (f *feeds) serve(ctx context.Context, o options, out io.Writer) error {
	ln, err := net.Listen("tcp", o.listen)
	if err != nil {
		return fmt.Errorf("can't listen on %s: %w", o.listen, err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintln(w, "omlxtop: the numbers for Prometheus are at /metrics")
	})
	mux.HandleFunc("GET /metrics", func(w http.ResponseWriter, _ *http.Request) {
		var all []prom.Server
		for _, sv := range f.servers {
			all = append(all, prom.Server{Name: sv.Name, T: sv.T})
		}
		// Written to memory first, so that a slow reader doesn't hold the lock.
		var page strings.Builder
		f.mu.Lock()
		err := prom.Write(&page, all, o.demo, time.Now())
		f.mu.Unlock()
		if err != nil {
			http.Error(w, "the numbers can't be written", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		_, _ = io.WriteString(w, page.String())
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	defer context.AfterFunc(ctx, func() { _ = srv.Close() })()
	fmt.Fprintf(out, "omlxtop serves http://%s/metrics\n", ln.Addr())
	if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
