package track

import (
	"fmt"
	"slices"
	"time"

	"github.com/CharlesJUDITH/omlxtop/internal/omlx"
)

const (
	// matchWithin is how far apart the log and the live page may put the end of
	// the same request.
	matchWithin = 5 * time.Second
	// matchWait is how long a logged request waits to be seen as finished before
	// it counts as one that was too short to be seen at all.
	matchWait = 4 * time.Second
)

type logged struct {
	omlx.Event
	came time.Time
}

// takeEvents picks the requests out of what is new in the log.
func (t *Tracker) takeEvents(s omlx.Snapshot, now time.Time) {
	if t.began.IsZero() {
		t.began = now
	}
	n := min(s.EventsSeen-t.seenEvents, len(s.Events))
	t.seenEvents = s.EventsSeen
	for _, e := range s.Events[len(s.Events)-max(n, 0):] {
		// What ended before this start wasn't watched. It's in the events only.
		if e.Code == omlx.EvDone && !e.At.Before(t.began) {
			t.logged = append(t.logged, logged{e, now})
		}
	}
}

// settle joins the requests in the log with those seen on the live page. The log
// has no request ids, so model, time, prompt and number of tokens have to agree. The
// live page is read twice a second and misses the last tokens, never too few.
func (t *Tracker) settle(now time.Time) {
	t.logged = slices.DeleteFunc(t.logged, func(l logged) bool {
		best := -1
		for i := range t.Done {
			r := &t.Done[i]
			if now.Sub(r.End) > matchWait+2*matchWithin {
				break // newest first, so the rest is older still
			}
			if r.inLog || r.Model != l.Model || r.Tokens > l.Tokens || r.End.Sub(l.At).Abs() > matchWithin {
				continue
			}
			if r.Prompt > 0 && l.Prompt > 0 && r.Prompt != l.Prompt {
				continue // requests in quick succession, and this is another one's line
			}
			if best < 0 || r.Tokens > t.Done[best].Tokens {
				best = i
			}
		}
		if best >= 0 {
			r := &t.Done[best]
			r.inLog, r.Finish, r.TTFT = true, l.Finish, l.TTFT
			if l.TPS > 0 {
				r.Wrote = float64(l.Tokens) / l.TPS
			}
			r.Tokens = l.Tokens
			return true
		}
		if now.Sub(l.came) < matchWait {
			return false
		}
		r := Request{ID: fmt.Sprintf("log-%d-%d", l.At.UnixMilli(), l.Tokens), Model: l.Model, Phase: Writing,
			Prompt: l.Prompt, Tokens: l.Tokens, Finish: l.Finish, TTFT: l.TTFT, FromLog: true, inLog: true, End: l.At}
		if l.TPS > 0 {
			r.Wrote = float64(l.Tokens) / l.TPS
		}
		at := slices.IndexFunc(t.Done, func(d Request) bool { return !d.End.After(r.End) })
		if at < 0 {
			at = len(t.Done)
		}
		t.Done = slices.Insert(t.Done, at, r)
		t.Done = t.Done[:min(len(t.Done), keepDone)]
		return true
	})
	t.tell(now)
}

// tell passes on what ended, oldest first. What was seen live lacks its last
// tokens until its line in the log is found, so it waits for that a moment.
func (t *Tracker) tell(now time.Time) {
	for i := len(t.Done) - 1; i >= 0; i-- {
		r := &t.Done[i]
		if r.told || !r.inLog && t.Snap.LogRead && now.Sub(r.End) < matchWait {
			continue
		}
		r.told = true
		t.tally(*r)
		if t.OnDone != nil {
			t.OnDone(*r)
		}
	}
}

// Flush passes on what still waits for the log. Call it before leaving.
func (t *Tracker) Flush(now time.Time) { t.settle(now.Add(matchWait)) }

// FirstToken is how long the person waited for the first token. exact says that
// oMLX measured it, else it's the waiting and reading time that was seen.
func (r Request) FirstToken() (seconds float64, exact, ok bool) {
	if r.TTFT > 0 {
		return r.TTFT, true, true
	}
	if r.FromLog || r.Tokens == 0 || r.Waited+r.Read <= 0 {
		return 0, false, false
	}
	return r.Waited + r.Read, false, true
}
