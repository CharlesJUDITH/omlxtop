// Package track turns single readings into a story: charts, finished requests,
// energy per token, and what is worth a warning.
package track

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"sort"
	"time"

	"github.com/CharlesJUDITH/omlxtop/internal/mac"
	"github.com/CharlesJUDITH/omlxtop/internal/omlx"
)

// Phase is what a request is doing.
type Phase int

const (
	Waiting Phase = iota
	Reading
	Writing
	Working // a task without tokens, such as embeddings
)

func (p Phase) String() string { return [...]string{"waiting", "reading", "writing", "working"}[p] }

// Request is one request, from the first time it was seen.
type Request struct {
	ID    string
	Model string
	Phase Phase
	Note  string // what a Working task is

	Prompt   int // prompt tokens, 0 when unknown
	Position int // place in the queue

	ReadDone, ReadTotal int
	Cached              int // prompt tokens that came from oMLX's cache
	ReadTPS             float64
	ReadETA             *float64

	Tokens   int
	WriteTPS float64
	MaxOut   int
	Stalled  float64 // seconds since the last token

	Waited, Read, Wrote float64 // seconds in each phase, as oMLX counts them

	Speeds []float64 // recent writing speeds, for the small chart
	Trace  []float64 // writing speeds over the whole answer, evenly spaced

	// Energy of the whole Mac while EnergyTokens of the tokens were written.
	Joules       float64
	EnergyTokens int

	Finish  string  // why the answer ended, as oMLX's log says: stop, length, ...
	TTFT    float64 // seconds to the first token, when the log says
	FromLog bool    // too short to be seen live, so only the log knows it
	inLog   bool    // joined with its line in the log
	told    bool    // counted, and passed to OnDone

	Server string // where it ran, in a history file

	sum          float64 // readings on their way into Trace
	held, merged int

	writing bool // seen writing before
	seenAt  time.Time
	End     time.Time // when it was gone
}

// AvgTPS is the writing speed over the whole answer.
func (r Request) AvgTPS() float64 {
	if r.Wrote <= 0 {
		return 0
	}
	return float64(r.Tokens) / r.Wrote
}

// Point is one second of history. NaN means there was no reading.
type Point struct {
	Write, Read float64
	GPU, Watts  float64
	Mem         float64
}

const (
	step        = time.Second
	keep        = 30 * 60 // points
	keepDone    = 2000
	keepSpeeds  = 60
	powerWindow = 15 * time.Second
	// Readings come about once a second, but never exactly. Up to this long
	// between two of them is one unbroken line in a chart, not a gap.
	bridge = 2500 * time.Millisecond
)

type energy struct {
	at     time.Time
	joules float64
	tokens int
	whole  bool // from the whole-Mac figure rather than the GPU's
}

// Tracker holds the story so far. It isn't safe for use from several goroutines.
type Tracker struct {
	Snap omlx.Snapshot
	Mac  mac.Sample

	Live []Request // in a steady order: reading, writing, working, waiting
	Done []Request // newest first
	Peak float64   // highest total writing speed seen
	// Every is how often oMLX is asked, when that is slower than usual.
	Every time.Duration
	// OnDone, when set, is told of each request that ended, once its final
	// numbers are in. Call Flush before the end, for the last ones.
	OnDone func(Request)

	WriteTPS, ReadTPS float64 // totals right now

	points []Point
	base   time.Time
	first  int // seconds dropped from the front of points so far

	live      map[string]*Request
	tallies   map[string]Tally // by model
	spent     []spent
	lastSpent time.Time
	lastSnap  time.Time
	began     time.Time // the first reading

	seenEvents int
	logged     []logged // requests in the log that aren't in Done yet
	lastGood   time.Time
	lastSpeed  time.Time // the last reading that went into the speed chart
	lastMac    time.Time
	swapSince  time.Time

	// Energy and tokens since the last entry in power. mixed says that some of
	// that time wasn't plain writing, so the two don't belong together.
	power     []energy
	joules    float64
	newTokens int
	fresh     map[*Request]int // newTokens by request
	mixed     bool
	sawSystem bool
}

// New makes an empty tracker.
func New() *Tracker {
	return &Tracker{live: map[string]*Request{}, tallies: map[string]Tally{}, fresh: map[*Request]int{}}
}

// Clone gives a copy to look at. It stays as it is while t takes in more, and
// isn't meant to take in readings itself.
func (t *Tracker) Clone() *Tracker {
	c := *t
	c.OnDone = nil
	c.live = map[string]*Request{}
	c.Live, c.Done = slices.Clone(t.Live), slices.Clone(t.Done)
	c.points, c.power = slices.Clone(t.points), slices.Clone(t.power)
	c.logged = nil
	c.tallies, c.spent, c.fresh = maps.Clone(t.tallies), slices.Clone(t.spent), map[*Request]int{}
	return &c
}

// Snapshot takes in a new picture of oMLX.
func (t *Tracker) Snapshot(s omlx.Snapshot, now time.Time) {
	t.takeEvents(s, now)
	defer t.settle(now)
	t.Snap = s
	if s.Activity == nil || s.Access != omlx.Full {
		// A server deep in work can miss one answer, so wait a little before
		// giving up on the requests seen last.
		if s.Access == omlx.Down && now.Sub(t.lastGood) < 10*time.Second {
			return
		}
		t.live = map[string]*Request{}
		t.Live, t.WriteTPS, t.ReadTPS = nil, 0, 0
		t.mixed = true
		return
	}
	if now.Sub(t.lastGood) > t.slack() {
		t.mixed = true // a pause or missed answers: tokens come in one lump
	}
	t.lastGood = now
	if s.At.Equal(t.lastSnap) {
		return
	}
	t.lastSnap = s.At

	seen := map[string]bool{}
	get := func(m omlx.Model, id string, p Phase) *Request {
		k := m.ID + "\x00" + id
		seen[k] = true
		r := t.live[k]
		if r == nil {
			r = &Request{ID: id, Model: m.ID, seenAt: now}
			t.live[k] = r
		}
		r.Phase = p
		return r
	}
	t.WriteTPS, t.ReadTPS = 0, 0
	young, writers := false, 0
	for _, m := range s.Activity.Models {
		for _, w := range m.Waiting {
			r := get(m, w.ID, Waiting)
			r.Position, r.Waited, r.Prompt = w.Position, w.Elapsed, w.PromptTokens
		}
		for _, p := range m.Prefilling {
			r := get(m, p.ID, Reading)
			r.ReadDone, r.ReadTotal, r.ReadTPS, r.ReadETA, r.Read = p.Processed, p.Total, p.Speed, p.ETA, p.Elapsed
			r.Cached = p.Cached
			t.ReadTPS += p.Speed
			t.mixed = true
		}
		for _, g := range m.Generating {
			r := get(m, g.ID, Writing)
			if g.PromptTokens > 0 {
				r.Prompt = g.PromptTokens
			}
			if g.MaxTokens != nil {
				r.MaxOut = *g.MaxTokens
			}
			// The first sight of a request may be in the middle of its answer.
			// Only tokens that came while we watched count for energy.
			writers++
			if !r.writing {
				r.writing, t.mixed = true, true
			} else if g.Tokens > r.Tokens {
				t.newTokens += g.Tokens - r.Tokens
				t.fresh[r] += g.Tokens - r.Tokens
			}
			r.Tokens, r.WriteTPS = g.Tokens, g.Rate()
			r.Stalled = 0
			if g.LastActivity != nil {
				r.Stalled = *g.LastActivity
			}
			if g.Elapsed != nil {
				r.Wrote = *g.Elapsed
			}
			if g.Young() {
				young = true
				continue
			}
			r.trace(g.TPS)
			r.Speeds = append(r.Speeds, g.TPS)
			if len(r.Speeds) > keepSpeeds {
				r.Speeds = r.Speeds[len(r.Speeds)-keepSpeeds:]
			}
			t.WriteTPS += g.TPS
		}
		for _, a := range m.Activities {
			r := get(m, a.ID, Working)
			r.Note = a.Detail
			if a.Elapsed != nil {
				r.Wrote = *a.Elapsed
			}
		}
	}
	t.Peak = max(t.Peak, t.WriteTPS)

	for k, r := range t.live {
		if seen[k] {
			continue
		}
		delete(t.live, k)
		t.mixed = true // its last tokens were never seen
		r.End = now
		t.Done = append([]Request{*r}, t.Done...)
	}
	if len(t.Done) > keepDone {
		t.Done = t.Done[:keepDone]
	}

	t.Live = t.Live[:0]
	for _, r := range t.live {
		t.Live = append(t.Live, *r)
	}
	order := map[Phase]int{Reading: 0, Writing: 0, Working: 1, Waiting: 2}
	sort.Slice(t.Live, func(i, j int) bool {
		a, b := t.Live[i], t.Live[j]
		if order[a.Phase] != order[b.Phase] {
			return order[a.Phase] < order[b.Phase]
		}
		if a.Phase == Waiting && a.Position != b.Position {
			return a.Position < b.Position
		}
		if !a.seenAt.Equal(b.seenAt) {
			return a.seenAt.Before(b.seenAt)
		}
		return a.ID < b.ID
	})

	t.spend(now)

	if writers == 0 {
		t.mixed = true
	}

	t.point(now).Mem = float64(s.Activity.MemUsed)
	if young && t.WriteTPS == 0 {
		// No speed to chart yet. The next reading covers this moment too.
		if t.lastSpeed.IsZero() {
			t.lastSpeed = now.Add(-step)
		}
		return
	}
	for i, ps := 0, t.since(t.lastSpeed, now, t.slack()); i < len(ps); i++ {
		if p := &ps[i]; i == len(ps)-1 || math.IsNaN(p.Write) {
			p.Write, p.Read = maxOf(p.Write, t.WriteTPS), maxOf(p.Read, t.ReadTPS)
		}
	}
	t.lastSpeed = now
}

// slack is how far apart two answers of oMLX may be and still belong together.
func (t *Tracker) slack() time.Duration { return max(bridge, t.Every*3/2) }

// Sample takes in a new reading of the Mac.
func (t *Tracker) Sample(s mac.Sample, now time.Time) {
	t.Mac = s
	// A Mac that has given its whole power once isn't charted by its GPU alone
	// when one reading fails.
	t.sawSystem = t.sawSystem || s.SystemWatts != nil
	watts := s.SystemWatts
	if !t.sawSystem {
		watts = s.GPUWatts
	}
	// A reading covers the time since the one before, so it fills that time.
	for i, ps := 0, t.since(t.lastMac, now, bridge); i < len(ps); i++ {
		p, last := &ps[i], i == len(ps)-1
		if s.GPUPercent != nil && (last || math.IsNaN(p.GPU)) {
			p.GPU = *s.GPUPercent
		}
		if watts != nil && (last || math.IsNaN(p.Watts)) {
			p.Watts = *watts
		}
	}

	// Energy per token: the energy used and the tokens written over the same
	// stretch. A stretch in which a prompt was read, an answer began or ended, or
	// nothing was written is left out, since not all of its energy went into
	// tokens that were counted.
	took := now.Sub(t.lastMac)
	if t.lastMac.IsZero() || took <= 0 || took > 5*time.Second || watts == nil {
		t.mixed = true
	} else {
		t.joules += *watts * took.Seconds()
	}
	if !t.mixed && t.newTokens > 0 {
		if n := len(t.power); n > 0 && t.power[n-1].whole != t.sawSystem {
			t.power = nil
		}
		t.power = append(t.power, energy{now, t.joules, t.newTokens, t.sawSystem})
		if t.sawSystem {
			// Requests that wrote side by side share the energy by their tokens.
			for r, n := range t.fresh {
				r.Joules += t.joules * float64(n) / float64(t.newTokens)
				r.EnergyTokens += n
			}
		}
	}
	if t.mixed || t.newTokens > 0 {
		t.joules, t.newTokens, t.mixed = 0, 0, false
		clear(t.fresh)
	}
	t.lastMac = now
	for len(t.power) > 0 && now.Sub(t.power[0].at) > powerWindow {
		t.power = t.power[1:]
	}

	if s.SwapInRate != nil && *s.SwapInRate > 5e6 {
		if t.swapSince.IsZero() {
			t.swapSince = now
		}
	} else {
		t.swapSince = time.Time{}
	}
}

// JoulesPerToken is the energy each written token took over the last seconds.
// whole says it counts the whole Mac, else only the GPU.
func (t *Tracker) JoulesPerToken() (joules float64, whole, ok bool) {
	tokens := 0
	for _, e := range t.power {
		joules += e.joules
		tokens += e.tokens
		whole = e.whole
	}
	if len(t.power) < 3 || tokens < 20 {
		return 0, false, false
	}
	return joules / float64(tokens), whole, true
}

func maxOf(a, b float64) float64 {
	if math.IsNaN(a) || b > a {
		return b
	}
	return a
}

// since gives the points after the one of from, up to the one of now. When from
// is longer ago than most, there was a real gap, and only now's point is given.
func (t *Tracker) since(from, now time.Time, most time.Duration) []Point {
	t.point(now)
	last := len(t.points) - 1
	i := last
	if !from.IsZero() && now.Sub(from) <= most {
		i = min(int(from.Sub(t.base)/step)+1, last)
	}
	return t.points[max(i, 0):]
}

func (t *Tracker) point(now time.Time) *Point {
	if t.base.IsZero() {
		t.base = now
	}
	i := int(now.Sub(t.base) / step)
	nan := math.NaN()
	// After a long sleep of the Mac, start over instead of filling hours.
	if i-len(t.points) > keep {
		t.points, t.base, t.first, i = nil, now, 0, 0
	}
	for len(t.points) <= i {
		t.points = append(t.points, Point{nan, nan, nan, nan, nan})
	}
	if extra := len(t.points) - keep; extra > 60 {
		t.points = append([]Point(nil), t.points[extra:]...)
		t.base = t.base.Add(time.Duration(extra) * step)
		t.first += extra
		i -= extra
	}
	return &t.points[max(i, 0)]
}

// Series gives n values that cover the last span, oldest first. Each value is
// the highest of its slice of time, and NaN where nothing was read.
func (t *Tracker) Series(now time.Time, span time.Duration, n int, pick func(Point) float64) []float64 {
	out := make([]float64, n)
	for i := range out {
		out[i] = math.NaN()
	}
	if t.base.IsZero() || n == 0 {
		return out
	}
	// Leave out the second under way. It may not have a reading yet.
	end := int(now.Sub(t.base)/step) - 1
	// The slices start at fixed moments, not at a distance from now. Otherwise a
	// reading would hop between neighbors, and the chart change shape, each second.
	per := span.Seconds() / float64(n)
	start := func(slice int) int { return int(math.Floor(float64(slice)*per+1e-9)) - t.first }
	newest := int(math.Floor(float64(end+t.first) / per))
	for start(newest+1) <= end {
		newest++
	}
	for i := range out {
		slice := newest - (n - 1 - i)
		from := start(slice)
		to := max(start(slice+1), from+1)
		for j := max(from, 0); j < min(to, end+1, len(t.points)); j++ {
			if v := pick(t.points[j]); !math.IsNaN(v) {
				out[i] = maxOf(out[i], v)
			}
		}
	}
	return out
}

// Level is how much a note matters.
type Level int

const (
	Info Level = iota
	Warn
	Bad
)

// Note is one line about something that slows the model down.
type Note struct {
	Level Level
	Text  string
	Area  string // what it's about: memory, speed, ...
	Try   string // what may help, empty when there is nothing to do
}

// Notes says what stands out, the most serious first. Each one rests on a
// reading, and says what was read rather than guessing at a cause.
func (t *Tracker) Notes(now time.Time) []Note {
	var out []Note
	add := func(l Level, area, try, f string, a ...any) {
		out = append(out, Note{Level: l, Text: fmt.Sprintf(f, a...), Area: area, Try: try})
	}
	busy := len(t.Live) > 0
	if a := t.Snap.Activity; a != nil {
		switch a.Pressure.Level {
		case "hard":
			add(Bad, "memory", "Unload a model you don't need, or use shorter prompts.", "oMLX is over its hard memory limit and may stop requests or unload models.")
		case "soft":
			add(Warn, "memory", "Run fewer requests at once, or unload a model you don't need.", "oMLX is over its soft memory limit, so new requests may have to wait.")
		}
	}
	if p := t.Mac.MemPressure; p != nil && *p >= 4 {
		add(Bad, "memory", "Close apps that use a lot of memory.", "macOS reports critical memory pressure.")
	}
	if !t.swapSince.IsZero() && now.Sub(t.swapSince) >= 2*time.Second && busy && t.Mac.SwapInRate != nil {
		add(Warn, "memory", "Close other apps, or use a smaller model.", "The Mac is reading %.0f MB/s back from swap while the model works.", *t.Mac.SwapInRate/1e6)
	}
	if l := t.Mac.Thermal; l != nil && *l > 0 {
		level := Warn
		if *l > 1 {
			level = Bad
		}
		add(level, "heat", "Give the Mac some air, or a pause.", "The Mac is hot: macOS reports %s thermal pressure and may slow the chip.", mac.ThermalName(*l))
	}
	for _, r := range t.Live {
		if r.Phase == Writing && r.Stalled >= 5 {
			add(Warn, "speed", "If it stays like this, stop the request in the program that sent it.", "Request %s hasn't produced a token for %.0f seconds.", Short(r.ID), r.Stalled)
			break
		}
	}
	if p := t.Mac.MemPressure; p != nil && *p == 2 {
		add(Warn, "memory", "Close apps that use a lot of memory.", "macOS reports raised memory pressure.")
	}
	if what, share, ok := t.Bottleneck(now); ok && busy {
		try := "Prompts that start alike are read from the cache. Shorter ones are read faster."
		if what != readingPrompts {
			try = "Send fewer requests at once, if you can."
		}
		add(Info, "speed", try, "%s took %.0f%% of the requests' time in the last minute.", what, 100*share)
	}
	waiting := 0
	longest := 0.0
	for _, r := range t.Live {
		if r.Phase == Waiting {
			waiting++
			longest = max(longest, r.Waited)
		}
	}
	if waiting > 0 && longest >= 2 {
		s := "s are"
		if waiting == 1 {
			s = " is"
		}
		add(Info, "queue", "", "%d request%s waiting, the longest for %.0f seconds.", waiting, s, longest)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Level > out[j].Level })
	return out
}

// Short is a request id cut down for a column.
func Short(id string) string {
	for _, p := range []string{"chatcmpl-", "cmpl-", "req-", "req_", "request-"} {
		if len(id) > len(p) && id[:len(p)] == p {
			id = id[len(p):]
			break
		}
	}
	if len(id) > 6 {
		id = id[:6]
	}
	return id
}
