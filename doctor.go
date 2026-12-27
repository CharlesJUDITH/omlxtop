package main

import (
	"context"
	"fmt"
	"io"
	"runtime"
	"strings"
	"time"

	"github.com/CharlesJUDITH/omlxtop/internal/mac"
	"github.com/CharlesJUDITH/omlxtop/internal/omlx"
)

// doctor says what can be read and what can't. It prints no key and no names of
// models, so the text can go into a bug report.
func doctor(ctx context.Context, srcs []*source, out io.Writer) error {
	p := func(name, f string, a ...any) { fmt.Fprintf(out, "  %-22s %s\n", name, fmt.Sprintf(f, a...)) }
	fmt.Fprintf(out, "omlxtop %s on %s/%s\n", release(), runtime.GOOS, runtime.GOARCH)
	src := srcs[0] // the one whose Mac is read
	for i := len(srcs) - 1; i >= 0; i-- {
		if srcs[i].watch != nil {
			src = srcs[i]
		}
	}
	for i, one := range srcs {
		if len(srcs) > 1 {
			fmt.Fprintf(out, "\noMLX %d\n", i+1)
		} else {
			fmt.Fprintf(out, "\noMLX\n")
		}
		doctorServer(ctx, one, p)
	}
	return doctorMac(ctx, src, p, out)
}

func doctorServer(ctx context.Context, src *source, p func(name, f string, a ...any)) {
	p("address", "%s", src.target.URL)
	if src.target.HasKey() {
		p("key", "from %s", src.target.KeyFrom)
	} else {
		p("key", "none found")
	}
	if src.target.Problem != "" {
		p("settings", "%s", src.target.Problem)
	}
	if src.target.KeyInClear() {
		p("warning", "%s", keyInClear)
	}
	s := src.client.Poll(ctx)
	switch s.Access {
	case omlx.Down:
		if s.Failing {
			p("live view", "oMLX is running, but the page fails: %s", s.Error)
		} else {
			p("answer", "none: %s", s.Error)
		}
		p("what to do", "%s", s.Hint)
	case omlx.Full:
		p("live view", "open")
	default:
		p("live view", "closed: %s", s.Error)
		p("what to do", "%s", s.Hint)
	}
	if s.Status != nil {
		p("version", "%s", s.Status.Version)
	}
	if s.Activity != nil {
		p("models loaded", "%d", len(s.Activity.Models))
		p("requests", "%d at work, %d waiting", s.Activity.Active, s.Activity.Waiting)
		p("answer took", "%s", s.Latency.Round(time.Millisecond))
	}
	where := "through the server"
	if src.target.LogFile != "" {
		where = "from its file"
	}
	switch {
	case s.LogRead:
		p("oMLX's log", "read %s, %d events", where, len(s.Events))
	case s.LogProblem != "":
		p("oMLX's log", "not read: %s", s.LogProblem)
	}
	if s.Access == omlx.Full {
		if s.Week != nil {
			p("past use", "read")
		} else {
			p("past use", "not available")
		}
	}
}

func doctorMac(ctx context.Context, src *source, p func(name, f string, a ...any), out io.Writer) error {
	fmt.Fprintf(out, "\nThis Mac\n")
	if src.watch == nil {
		p("sensors", "not read: %s", src.why)
		return nil
	}
	// Long enough for a sensor process that hangs and the commands after it.
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	got := make(chan mac.Sample, 16)
	go src.watch(ctx, func(m mac.Sample) {
		select {
		case got <- m:
		default:
		}
	})
	// The first reading has no rates yet, so take the second.
	var m mac.Sample
	for range 2 {
		select {
		case m = <-got:
		case <-ctx.Done():
			p("sensors", "no reading within 30 seconds")
			return nil
		}
	}
	p("read by", "%s", m.Source)
	p("chip", "%s, macOS %s", or(m.Chip), or(m.OS))
	num := func(name string, v *float64, unit string) {
		if v == nil {
			p(name, "no reading")
		} else {
			p(name, "%.1f %s", *v, unit)
		}
	}
	num("GPU busy", m.GPUPercent, "%")
	num("GPU clock", m.GPUMHz, "MHz")
	num("GPU temperature", m.GPUTemp, "°C")
	num("GPU power", m.GPUWatts, "W")
	num("CPU busy", m.CPUPercent, "%")
	num("CPU temperature", m.CPUTemp, "°C")
	num("CPU power", m.CPUWatts, "W")
	num("whole Mac power", m.SystemWatts, "W")
	num("fan", m.FanRPM, "rpm")
	if m.Thermal != nil {
		p("thermal pressure", "%s", mac.ThermalName(*m.Thermal))
	} else {
		p("thermal pressure", "no reading")
	}
	if m.MemUsed != nil {
		p("memory", "%.1f of %.1f GB used", float64(*m.MemUsed)/(1<<30), float64(m.MemTotal)/(1<<30))
	} else {
		p("memory", "no reading")
	}
	if len(m.Missing) > 0 {
		p("missing", "%s", strings.Join(m.Missing, "\n"+strings.Repeat(" ", 25)))
	}
	return nil
}

func or(s string) string {
	if s == "" {
		return "unknown"
	}
	return s
}
