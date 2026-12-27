package track

import (
	"strings"
	"testing"
	"time"

	"github.com/CharlesJUDITH/omlxtop/internal/omlx"
)

func full(at time.Time, events []omlx.Event, seen int, ms ...omlx.Model) omlx.Snapshot {
	return omlx.Snapshot{At: at, Access: omlx.Full, Activity: &omlx.Activity{Models: ms}, Events: events, EventsSeen: seen, LogRead: true}
}

func TestTheLogCompletesARequest(t *testing.T) {
	k, now := New(), time.Now()
	k.Snapshot(full(now, nil, 0, omlx.Model{ID: "m", Generating: []omlx.Write{{ID: "a", Tokens: 90, TPS: 50}, {ID: "b", Tokens: 40, TPS: 50}}}), now)
	es := []omlx.Event{
		{At: now.Add(-time.Hour), Code: omlx.EvDone, Model: "m", Tokens: 7},                                        // before the start
		{At: now.Add(time.Second), Code: omlx.EvDone, Model: "m", Tokens: 100, TPS: 50, TTFT: 1.5, Finish: "stop"}, // a
		{At: now.Add(time.Second), Code: omlx.EvDone, Model: "m", Tokens: 12, TPS: 60, Finish: "length"},           // never seen live
	}
	told := 0
	k.OnDone = func(Request) { told++ }
	for i := 1; i < 8; i++ {
		at := now.Add(time.Duration(i) * time.Second)
		k.Snapshot(full(at, es, 3), at)
	}
	if len(k.Done) != 3 || told != 3 {
		t.Fatalf("%d finished, told of %d: %+v", len(k.Done), told, k.Done)
	}
	for _, r := range k.Done {
		switch {
		case r.ID == "a":
			if s, exact, ok := r.FirstToken(); r.Tokens != 100 || r.Finish != "stop" || !ok || !exact || s != 1.5 || r.Wrote != 2 {
				t.Errorf("a: %+v", r)
			}
		case r.ID == "b":
			if r.Tokens != 40 || r.Finish != "" {
				t.Errorf("b took another's line: %+v", r)
			}
		case !r.FromLog || r.Tokens != 12 || r.Finish != "length":
			t.Errorf("the short one: %+v", r)
		}
	}
}

func TestProblems(t *testing.T) {
	now := time.Now()
	ev := func(ago time.Duration, code, model, text string) omlx.Event {
		return omlx.Event{At: now.Add(-ago), Code: code, Model: model, Text: text}
	}
	has := func(k *Tracker, want string) bool {
		for _, p := range k.Problems(now) {
			if strings.Contains(p.Text, want) {
				if p.Area == "" {
					t.Errorf("no area for %q", p.Text)
				}
				return true
			}
		}
		return false
	}
	k := New()
	k.Snapshot(full(now, nil, 0), now)
	if p := k.Problems(now); len(p) > 0 {
		t.Errorf("a quiet server has problems: %+v", p)
	}
	refused := ev(time.Minute, omlx.EvHTTP, "gpt", "POST /v1/x asked for a model that isn't there")
	es := []omlx.Event{
		ev(time.Hour, omlx.EvLoadFail, "m", ""), // long ago
		ev(2*time.Hour, omlx.EvMetalCap, "", "macOS lets the GPU use 1GB"),
		ev(time.Minute, omlx.EvEvict, "a", ""), ev(time.Minute, omlx.EvEvict, "b", ""), ev(time.Minute, omlx.EvEvict, "a", ""),
		ev(time.Minute, omlx.EvAbort, "", ""), refused, refused, refused,
	}
	k.Snapshot(full(now.Add(1), es, len(es)), now)
	for _, want := range []string{"stopped requests for lack of memory, once", "unloaded 3 times", "a model that isn't there, 3 times", "macOS lets the GPU"} {
		if !has(k, want) {
			t.Errorf("no %q in %+v", want, k.Problems(now))
		}
	}
	if has(k, "couldn't be loaded") {
		t.Error("an old failure still counts")
	}
	if p := k.Problems(now); p[0].Level != Bad {
		t.Error("the most serious isn't first")
	}
	es = append(es, ev(time.Second, omlx.EvStart, "", ""))
	k.Snapshot(full(now.Add(2), es, len(es)), now)
	if has(k, "macOS lets the GPU") {
		t.Error("the limit was lifted by the restart")
	}
	one := int64(1)
	s := full(now.Add(3), nil, len(es), omlx.Model{ID: "x/y", Loading: true})
	s.Latency = 3 * time.Second
	s.Activity.Pressure = omlx.Pressure{Enabled: true, Level: "ok", Current: 95, Hard: 100}
	s.Stats = &omlx.Stats{Requests: 50, PromptTokens: 1e6, CachePercent: 4, Cache: omlx.Cache{DiskMax: 1, Models: []omlx.ModelCache{{ID: "x/y", Errors: &one}}}}
	k.Snapshot(s, now)
	for _, want := range []string{"y is being loaded", "3.0 seconds to answer", "95% of its memory limit", "Only 4% of prompt", "cache of y counts 1 errors"} {
		if !has(k, want) {
			t.Errorf("no %q in %+v", want, k.Problems(now))
		}
	}
	k.Snapshot(omlx.Snapshot{Access: omlx.Down, Error: "nothing is listening there"}, now)
	if !has(k, "No answer from oMLX") {
		t.Error("a missing server is no problem")
	}
}
