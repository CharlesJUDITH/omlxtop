package track

import (
	"slices"
	"sort"
	"time"
)

// keepTally is how many of a model's newest requests its middle values rest on.
const keepTally = 1000

// Tally sums up the finished requests of one model.
type Tally struct {
	Model    string
	Requests int
	Tokens   int // written

	writes, reads, waits []float64
	joules               float64
	energyTokens         int
}

func (y *Tally) add(r Request) {
	y.Model = r.Model
	y.Requests++
	y.Tokens += r.Tokens
	push := func(to *[]float64, v float64) {
		*to = append(*to, v)
		*to = (*to)[max(0, len(*to)-keepTally):]
	}
	// A few tokens or a split second say little about speed.
	if r.Tokens >= 10 && r.Wrote >= 0.5 {
		push(&y.writes, r.AvgTPS())
	}
	if r.ReadDone > 0 && r.Read >= 0.5 {
		push(&y.reads, float64(r.ReadDone)/r.Read)
	}
	if !r.FromLog { // the log doesn't tell how long it waited
		push(&y.waits, r.Waited)
	}
	y.joules += r.Joules
	y.energyTokens += r.EnergyTokens
}

// middle is the median. Unlike an average, one odd request doesn't move it.
func middle(v []float64) (float64, bool) {
	if len(v) == 0 {
		return 0, false
	}
	s := slices.Sorted(slices.Values(v))
	n := len(s)
	return (s[(n-1)/2] + s[n/2]) / 2, true
}

// WriteTPS, ReadTPS and Waited are middle values. ok is false without any.
func (y Tally) WriteTPS() (float64, bool) { return middle(y.writes) }
func (y Tally) ReadTPS() (float64, bool)  { return middle(y.reads) }
func (y Tally) Waited() (float64, bool)   { return middle(y.waits) }

// JoulesPerToken is the energy of the whole Mac for each written token.
func (y Tally) JoulesPerToken() (float64, bool) {
	if y.energyTokens < 20 {
		return 0, false
	}
	return y.joules / float64(y.energyTokens), true
}

// Tallies gives one Tally for each model, the fastest writer first.
func (t *Tracker) Tallies() []Tally {
	out := make([]Tally, 0, len(t.tallies))
	for _, y := range t.tallies {
		out = append(out, y)
	}
	sort.Slice(out, func(i, j int) bool {
		a, _ := out[i].WriteTPS()
		b, _ := out[j].WriteTPS()
		if a != b {
			return a > b
		}
		return out[i].Model < out[j].Model
	})
	return out
}

func (t *Tracker) tally(r Request) {
	y := t.tallies[r.Model]
	y.add(r)
	t.tallies[r.Model] = y
}

// Restore takes in requests from an earlier time, oldest first. It is meant for
// a new tracker.
func (t *Tracker) Restore(rs []Request) {
	for _, r := range rs {
		t.tally(r)
	}
	t.Done = slices.Clone(rs[max(0, len(rs)-keepDone):])
	slices.Reverse(t.Done)
	for i := range t.Done {
		t.Done[i].told = true
	}
}

// keepTrace is the most points a request's own speed chart holds. When it is
// full, neighbors are merged, so it always covers the whole answer.
const keepTrace = 240

func (r *Request) trace(tps float64) {
	r.sum += tps
	r.held++
	if r.held <= r.merged {
		return
	}
	r.Trace = append(r.Trace, r.sum/float64(r.held))
	r.sum, r.held = 0, 0
	if len(r.Trace) < keepTrace {
		return
	}
	// A new slice, since copies of the request share the old one.
	half := make([]float64, keepTrace/2)
	for i := range half {
		half[i] = (r.Trace[2*i] + r.Trace[2*i+1]) / 2
	}
	r.Trace, r.merged = half, 2*r.merged+1
}

// PromptTokens is the size of the prompt, as far as it's known.
func (r Request) PromptTokens() int {
	if r.Prompt > 0 {
		return r.Prompt
	}
	return r.ReadTotal + r.Cached
}

// Key tells requests apart, also across models.
func (r Request) Key() string { return r.Model + "\x00" + r.ID }

// spent is the time that all requests together passed in each phase during one
// stretch between two readings.
type spent struct {
	at                        time.Time
	waiting, reading, writing float64
}

const (
	hintWindow     = time.Minute
	readingPrompts = "Reading prompts"
)

// spend notes what the requests did since the reading before.
func (t *Tracker) spend(now time.Time) {
	if took := now.Sub(t.lastSpent); !t.lastSpent.IsZero() && took > 0 && took <= t.slack() {
		s := spent{at: now}
		for _, r := range t.Live {
			switch r.Phase {
			case Waiting:
				s.waiting += took.Seconds()
			case Reading:
				s.reading += took.Seconds()
			case Writing:
				s.writing += took.Seconds()
			}
		}
		t.spent = append(t.spent, s)
	}
	t.lastSpent = now
	for len(t.spent) > 0 && now.Sub(t.spent[0].at) > hintWindow {
		t.spent = t.spent[1:]
	}
}

// Bottleneck says what took at least half of the requests' time in the last
// minute, when that wasn't writing. It is measured time, not a guess at a cause.
func (t *Tracker) Bottleneck(now time.Time) (what string, share float64, ok bool) {
	var w, r, all float64
	for _, s := range t.spent {
		if now.Sub(s.at) <= hintWindow {
			w, r, all = w+s.waiting, r+s.reading, all+s.waiting+s.reading+s.writing
		}
	}
	switch {
	case all < 10: // too little to speak of
	case w >= all/2:
		return "Waiting in the queue", w / all, true
	case r >= all/2:
		return readingPrompts, r / all, true
	}
	return "", 0, false
}

// MacFresh says whether the last reading of the Mac is recent.
func (t *Tracker) MacFresh(now time.Time) bool {
	return t.Mac.Source != "" && now.Sub(t.lastMac) < 15*time.Second
}
