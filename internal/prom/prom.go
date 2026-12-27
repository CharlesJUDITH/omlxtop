// Package prom writes what omlxtop knows in the text format that Prometheus reads.
package prom

import (
	"bufio"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/CharlesJUDITH/omlxtop/internal/omlx"
	"github.com/CharlesJUDITH/omlxtop/internal/track"
)

// Server is one oMLX and what is known of it.
type Server struct {
	Name string
	T    *track.Tracker
}

type family struct {
	name, kind, help string
	lines            []string
}

type page struct {
	byName map[string]*family
	order  []*family
}

// add puts one value down. labels come in pairs of name and value.
func (p *page) add(name, kind, help string, v float64, labels ...string) {
	f := p.byName[name]
	if f == nil {
		f = &family{name: name, kind: kind, help: help}
		p.byName[name] = f
		p.order = append(p.order, f)
	}
	var b strings.Builder
	b.WriteString(name)
	for i := 0; i+1 < len(labels); i += 2 {
		b.WriteByte("{,"[min(i, 1)])
		b.WriteString(labels[i] + `="` + escape.Replace(strings.ToValidUTF8(labels[i+1], "?")) + `"`)
	}
	if len(labels) > 0 {
		b.WriteByte('}')
	}
	b.WriteString(" " + strconv.FormatFloat(v, 'g', -1, 64))
	f.lines = append(f.lines, b.String())
}

var escape = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)

// Write writes the page. A reading that isn't there is left out, never zero.
func Write(w io.Writer, servers []Server, sample bool, now time.Time) error {
	p := &page{byName: map[string]*family{}}
	if sample {
		p.add("omlxtop_sample_data", "gauge", "1 when all numbers here are made up.", 1)
	}
	for _, s := range servers {
		p.server(s, now)
	}
	b := bufio.NewWriter(w)
	for _, f := range p.order {
		b.WriteString("# HELP " + f.name + " " + f.help + "\n# TYPE " + f.name + " " + f.kind + "\n")
		for _, l := range f.lines {
			b.WriteString(l + "\n")
		}
	}
	return b.Flush()
}

func (p *page) server(s Server, now time.Time) {
	t, sn := s.T, s.T.Snap
	gauge := func(name, help string, v float64, labels ...string) {
		p.add("omlxtop_"+name, "gauge", help, v, append([]string{"server", s.Name}, labels...)...)
	}
	counter := func(name, help string, v int64) {
		p.add("omlxtop_"+name, "counter", help, float64(v), "server", s.Name)
	}
	up := 0.0
	if sn.Access != omlx.Down {
		up = 1
	}
	gauge("up", "1 when oMLX answers.", up)

	if a := sn.Activity; a != nil && sn.Access == omlx.Full {
		const speed, speedHelp = "tokens_per_second", "Tokens a second right now, over all requests."
		gauge(speed, speedHelp, t.ReadTPS, "direction", "read")
		gauge(speed, speedHelp, t.WriteTPS, "direction", "write")
		n := map[track.Phase]int{}
		for _, r := range t.Live {
			n[r.Phase]++
		}
		for _, ph := range []track.Phase{track.Waiting, track.Reading, track.Writing, track.Working} {
			gauge("requests", "Requests under way, by what they do.", float64(n[ph]), "phase", ph.String())
		}
		gauge("omlx_memory_bytes", "Memory that oMLX uses.", float64(a.MemUsed))
		if a.MemMax > 0 {
			gauge("omlx_memory_limit_bytes", "oMLX's own memory limit.", float64(a.MemMax))
		}
		for _, m := range a.Models {
			if !m.Loading {
				gauge("model_memory_bytes", "Memory of each loaded model.", float64(m.Size()), "model", m.ID)
			}
		}
		if st := sn.Stats; st != nil {
			counter("requests_total", "Requests since oMLX started.", st.Requests)
			counter("prompt_tokens_total", "Prompt tokens since oMLX started.", st.PromptTokens)
			counter("cached_tokens_total", "Prompt tokens that came from the cache since oMLX started.", st.CachedTokens)
			counter("written_tokens_total", "Tokens written since oMLX started.", st.OutputTokens)
		}
		if j, whole, ok := t.JoulesPerToken(); ok && whole {
			gauge("joules_per_token", "Energy of the whole Mac for each written token, over the last seconds.", j)
		}
	}
	if !t.MacFresh(now) {
		return
	}
	m := t.Mac
	for _, x := range []struct {
		name, help string
		v          *float64
		by         float64
		labels     []string
	}{
		{"busy_ratio", "Share of the time a part was busy, 0 to 1.", m.GPUPercent, 0.01, []string{"part", "gpu"}},
		{"busy_ratio", "", m.CPUPercent, 0.01, []string{"part", "cpu"}},
		{"power_watts", "Power drawn.", m.SystemWatts, 1, []string{"part", "mac"}},
		{"power_watts", "Power drawn.", m.GPUWatts, 1, []string{"part", "gpu"}},
		{"power_watts", "Power drawn.", m.CPUWatts, 1, []string{"part", "cpu"}},
		{"temperature_celsius", "Average temperature.", m.GPUTemp, 1, []string{"part", "gpu"}},
		{"temperature_celsius", "Average temperature.", m.CPUTemp, 1, []string{"part", "cpu"}},
		{"fan_rpm", "Speed of the fastest fan.", m.FanRPM, 1, nil},
		{"swap_in_bytes_per_second", "Read back from swap.", m.SwapInRate, 1, nil},
	} {
		if x.help == "" {
			x.help = "Share of the time a part was busy, 0 to 1."
		}
		if x.v != nil {
			gauge(x.name, x.help, *x.v*x.by, x.labels...)
		}
	}
	if m.MemUsed != nil {
		gauge("mac_memory_bytes", "Memory in use on the Mac.", float64(*m.MemUsed))
	}
	if m.MemTotal > 0 {
		gauge("mac_memory_size_bytes", "Memory the Mac has.", float64(m.MemTotal))
	}
	if m.SwapUsed != nil {
		gauge("swap_bytes", "Swap in use.", float64(*m.SwapUsed))
	}
	if m.Thermal != nil {
		gauge("thermal_level", "macOS's thermal pressure, 0 is normal.", float64(*m.Thermal))
	}
}
