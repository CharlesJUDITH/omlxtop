package track

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/CharlesJUDITH/omlxtop/internal/omlx"
)

// The limits below are rules of thumb. Each problem says what was measured, so
// that the person can judge.
const (
	recently    = 10 * time.Minute // how long something in the log counts
	nearLimit   = 0.92             // of oMLX's hard memory limit
	slowAnswer  = time.Second
	slowShare   = 0.5 // of a model's usual writing speed
	idleGPU     = 35  // percent, while writing
	lowReuse    = 15  // percent of prompt tokens from the cache
	cutReplies  = 3   // of the last 20 requests
	manyRefused = 3
)

// Problems is everything that may slow the models down or make requests fail,
// the most serious first. It holds the Notes, what the log tells, and some checks
// that rest on a rule of thumb.
func (t *Tracker) Problems(now time.Time) []Note {
	out := t.Notes(now)
	add := func(l Level, area, try, f string, a ...any) {
		out = append(out, Note{Level: l, Text: fmt.Sprintf(f, a...), Area: area, Try: try})
	}
	s := t.Snap
	switch {
	case s.Failing:
		add(Bad, "server", s.Hint, "oMLX runs, but its live page fails: %s.", s.Error)
	case s.Access == omlx.Down && s.Error != "":
		add(Bad, "server", s.Hint, "No answer from oMLX: %s.", s.Error)
	case s.Access == omlx.Health || s.Access == omlx.Basic:
		add(Warn, "server", s.Hint, "oMLX keeps its live view closed: %s.", s.Error)
	}
	t.logProblems(now, add)
	if s.Access == omlx.Full {
		t.liveProblems(now, add)
		t.cacheProblems(add)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Level > out[j].Level })
	return out
}

type adder func(l Level, area, try, f string, a ...any)

// logProblems sums up what the log told in the last minutes.
func (t *Tracker) logProblems(now time.Time, add adder) {
	type seen struct {
		n    int
		last omlx.Event
	}
	by := map[string]seen{}
	routes, loads := map[string]seen{}, map[string]int{}
	var refused seen // for which the route with the most counts
	var metal *omlx.Event
	for i := range t.Snap.Events {
		e := t.Snap.Events[i]
		switch e.Code {
		case omlx.EvStart:
			metal = nil // a new start says it again, if it's still so
		case omlx.EvMetalCap:
			metal = &t.Snap.Events[i]
		}
		if now.Sub(e.At) > recently {
			continue
		}
		b := by[e.Code]
		by[e.Code] = seen{b.n + 1, e}
		switch e.Code {
		case omlx.EvLoaded:
			loads[e.Model]++
		case omlx.EvHTTP:
			r := routes[e.Text]
			r = seen{r.n + 1, e}
			routes[e.Text] = r
			if r.n > refused.n {
				refused = r
			}
		}
	}
	times := func(n int) string {
		if n == 1 {
			return "once"
		}
		return fmt.Sprintf("%d times", n)
	}
	from := func(code string, l Level, area, what, try string) {
		if b := by[code]; b.n > 0 {
			add(l, area, try, "%s, %s in the last 10 minutes.", what, times(b.n))
		}
	}
	from(omlx.EvLoadFail, Bad, "models", "A model couldn't be loaded", "Unload another model, or pick a smaller or more strongly quantized one.")
	from(omlx.EvAbort, Bad, "memory", "oMLX stopped requests for lack of memory", "Use shorter prompts, fewer requests at once, or a smaller model.")
	from(omlx.EvFail, Bad, "server", "oMLX logged an error while it worked on requests", "oMLX's own log has the details.")
	from(omlx.EvStall, Bad, "memory", "A request couldn't start", "Let the running requests end, or unload a model you don't need.")
	from(omlx.EvDiskFull, Bad, "cache", "The disk was full when oMLX saved prompts", "Free some disk space, or set a smaller SSD cache in oMLX.")
	from(omlx.EvGuard, Warn, "memory", "oMLX refused a prompt that needs too much memory", "Shorten the prompt, or use a smaller model.")
	from(omlx.EvRequeue, Warn, "memory", "Requests went back to the queue to free memory", "Run fewer requests at once.")
	from(omlx.EvCacheBad, Warn, "cache", "The SSD cache had errors", "Check the disk that holds oMLX's cache folder.")
	from(omlx.EvDiskSlow, Warn, "cache", "The SSD couldn't keep up with the prompt cache", "Something else may be using the disk heavily.")
	from(omlx.EvThrottle, Info, "memory", "Prompts were read in smaller, slower steps to save memory", "Free some memory: close apps, or unload a model you don't need.")
	if b := by[omlx.EvEvict]; b.n >= 3 {
		add(Warn, "models", "Use fewer different models at once, or smaller ones that fit side by side.",
			"Models were unloaded %d times in the last 10 minutes to make room.", b.n)
	} else {
		for m, n := range loads {
			if n >= 3 {
				add(Warn, "models", "Pin the model in oMLX, or let it stay loaded for longer.", "%s was loaded %d times in the last 10 minutes.", nameOf(m), n)
			}
		}
	}
	if refused.n >= manyRefused {
		try := "Look at the program that sends these requests."
		if refused.last.Model != "" {
			try = "Change the model's name in the program that asks for it, or add the model to oMLX."
		}
		add(Warn, "clients", try, "%s, %d times in the last 10 minutes.", refused.last.Text, refused.n)
	}
	if metal != nil {
		add(Info, "memory", "Only matters for models near that size. The setting is iogpu.wired_limit_mb, and oMLX's log names a value for it.",
			"%s.", upper(metal.Text))
	}
}

// nameOf leaves out who published a model.
func nameOf(id string) string { return id[strings.LastIndexByte(id, '/')+1:] }

func upper(s string) string {
	if s != "" && s[0] >= 'a' && s[0] <= 'z' && len(s) > 5 && s[:5] != "macOS" {
		return string(s[0]-'a'+'A') + s[1:]
	}
	return s
}

func (t *Tracker) liveProblems(now time.Time, add adder) {
	a := t.Snap.Activity
	if l := t.Snap.Latency; l > slowAnswer {
		add(Warn, "server", "oMLX is too busy to answer quickly. The numbers here lag behind as well.", "oMLX took %.1f seconds to answer.", l.Seconds())
	}
	if a != nil {
		if p := a.Pressure; p.Enabled && p.Hard > 0 && p.Level == "ok" && float64(p.Current) > nearLimit*float64(p.Hard) {
			add(Info, "memory", "The next long prompt may have to wait.", "oMLX uses %.0f%% of its memory limit.", 100*float64(p.Current)/float64(p.Hard))
		}
		for _, m := range a.Models {
			if m.Loading {
				add(Info, "models", "Requests for it wait until it's there.", "%s is being loaded.", nameOf(m.ID))
			}
		}
	}
	for _, r := range t.Live {
		y := t.tallies[r.Model]
		usual, ok := y.WriteTPS()
		if r.Phase != Writing || !ok || len(y.writes) < 5 || r.Wrote < 5 || r.WriteTPS <= 0 || r.WriteTPS >= slowShare*usual {
			continue
		}
		add(Info, "speed", "Speed drops when several requests run at once, when the prompt is long, or when the Mac is hot.",
			"Request %s writes %.1f tokens a second. The usual for its model is %.1f.", Short(r.ID), r.WriteTPS, usual)
		break
	}
	if load, ok := t.idleWhileWriting(now); ok {
		add(Info, "speed", "Something other than the GPU may hold the model back, such as the CPU or the disk.",
			"The GPU was only %.0f%% busy over the last 10 seconds, while oMLX was writing.", load)
	}
	cut, of := 0, 0
	for _, r := range t.Done[:min(20, len(t.Done))] {
		if r.Finish != "" && now.Sub(r.End) < time.Hour {
			of++
			if r.Finish == "length" {
				cut++
			}
		}
	}
	if cut >= cutReplies {
		add(Info, "clients", "Raise max_tokens in the program that asks, if its answers end too early.",
			"%d of the last %d answers were cut off at their token limit.", cut, of)
	}
}

// idleWhileWriting gives the GPU's load when it was low all through the last
// seconds of writing.
func (t *Tracker) idleWhileWriting(now time.Time) (float64, bool) {
	sum, n := 0.0, 0
	end := int(now.Sub(t.base)/step) - 1
	for i := max(0, end-9); i <= end && i < len(t.points); i++ {
		p := t.points[i]
		if math.IsNaN(p.GPU) || math.IsNaN(p.Write) || p.Write <= 0 || p.GPU >= idleGPU {
			return 0, false
		}
		sum += p.GPU
		n++
	}
	if n < 8 {
		return 0, false
	}
	return sum / float64(n), true
}

func (t *Tracker) cacheProblems(add adder) {
	st := t.Snap.Stats
	if st == nil {
		return
	}
	k := st.Cache
	switch {
	case k.DiskGone:
		add(Warn, "cache", "Check that the disk with oMLX's cache folder is connected.", "oMLX can't use the folder for its SSD cache.")
	case k.HotMax == 0 && k.DiskMax == 0 && len(k.Models) > 0:
		add(Info, "cache", "Turn on the prompt cache in oMLX, if your prompts often start the same way.", "The prompt cache is off.")
	}
	if st.Requests >= 20 && st.PromptTokens >= 50_000 && st.CachePercent < lowReuse && k.HotMax+k.DiskMax > 0 {
		add(Info, "cache", "Only a prompt that starts exactly like an earlier one is reused. Put what changes, such as the date, at the end.",
			"Only %.0f%% of prompt tokens came from the cache since oMLX started.", st.CachePercent)
	}
	for _, m := range k.Models {
		if m.Errors != nil && *m.Errors > 0 {
			add(Info, "cache", "oMLX's own log has the details.", "The cache of %s counts %d errors since the model was loaded.", nameOf(m.ID), *m.Errors)
		}
		if m.Dropped != nil && *m.Dropped > 0 {
			add(Info, "cache", "The SSD was too slow to save them. Later prompts are then read in full.", "The cache of %s left out %d writes since the model was loaded.", nameOf(m.ID), *m.Dropped)
		}
	}
}
