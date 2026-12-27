package track

import (
	"math"
	"strings"
	"testing"

	"github.com/CharlesJUDITH/omlxtop/internal/mac"
	"github.com/CharlesJUDITH/omlxtop/internal/omlx"
)

func near(a, b float64) bool { return math.Abs(a-b) < 0.01 }

func TestTalliesUseTheMiddle(t *testing.T) {
	k := New()
	var rs []Request
	for _, tps := range []int{10, 1000, 12} { // one odd request
		rs = append(rs, Request{Model: "slow", ID: "x", Tokens: tps * 2, Wrote: 2, ReadDone: 300, Read: 1, Waited: 1, Joules: 30, EnergyTokens: 10})
	}
	rs = append(rs, Request{Model: "fast", Tokens: 100, Wrote: 1}, Request{Model: "odd", Tokens: 2, Wrote: 0.01})
	k.Restore(rs)
	ys := k.Tallies()
	if len(ys) != 3 || ys[0].Model != "fast" || ys[1].Model != "slow" {
		t.Fatalf("tallies = %+v", ys)
	}
	w, _ := ys[1].WriteTPS()
	r, _ := ys[1].ReadTPS()
	q, _ := ys[1].Waited()
	j, ok := ys[1].JoulesPerToken()
	if w != 12 || r != 300 || q != 1 || !ok || j != 3 || ys[1].Requests != 3 {
		t.Errorf("write %v, read %v, waited %v, energy %v %v", w, r, q, j, ok)
	}
	if _, ok := ys[0].JoulesPerToken(); ok {
		t.Error("energy without a reading")
	}
	if _, ok := ys[2].WriteTPS(); ok {
		t.Error("two tokens make a speed")
	}
	if len(k.Done) != 5 || k.Done[0].Model != "odd" {
		t.Errorf("done = %+v", k.Done)
	}
}

// Two requests write side by side, one twice as fast. Each gets the energy of
// its own tokens, and together all of it.
func TestEnergyOfEachRequest(t *testing.T) {
	k := New()
	two := func(a, b int) omlx.Model {
		return omlx.Model{ID: "m", Generating: []omlx.Write{{ID: "a", Tokens: a, TPS: 20}, {ID: "b", Tokens: b, TPS: 10}}}
	}
	for i := range 6 {
		k.Snapshot(snap(float64(i), two(20*i, 10*i)), at(float64(i)))
		k.Sample(mac.Sample{SystemWatts: p(60.0)}, at(float64(i)+0.1))
	}
	k.Snapshot(snap(6), at(6))
	if len(k.Done) != 2 {
		t.Fatalf("done = %+v", k.Done)
	}
	for _, r := range k.Done {
		want := map[string]int{"a": 100, "b": 50}[r.ID]
		if r.EnergyTokens != want || !near(r.Joules/float64(r.EnergyTokens), 2) {
			t.Errorf("%s: %.1f J over %d tokens", r.ID, r.Joules, r.EnergyTokens)
		}
	}
}

func TestATraceCoversTheWholeAnswer(t *testing.T) {
	r := &Request{}
	for i := range 5000 {
		old := r.Trace
		var first float64
		if len(old) > 0 {
			first = old[0]
		}
		r.trace(float64(i))
		if len(old) > 0 && old[0] != first {
			t.Fatal("a copy's trace changed")
		}
	}
	n := len(r.Trace)
	if n < keepTrace/2 || n >= keepTrace || r.Trace[0] > 50 || r.Trace[n-1] < 4900 {
		t.Errorf("%d points from %v to %v", n, r.Trace[0], r.Trace[n-1])
	}
}

func TestBottleneck(t *testing.T) {
	wait := omlx.Wait{ID: "w", Elapsed: 1}
	read := omlx.Read{ID: "r", Processed: 1, Total: 9}
	cases := []struct {
		name string
		m    omlx.Model
		want string
	}{
		{"queue", omlx.Model{ID: "m", Waiting: []omlx.Wait{wait, {ID: "w2"}}, Prefilling: []omlx.Read{read}}, "Waiting in the queue took 67%"},
		{"prompts", omlx.Model{ID: "m", Prefilling: []omlx.Read{read}}, "Reading prompts took 100%"},
		{"writing is no bottleneck", writing(50, 25), ""},
	}
	for _, c := range cases {
		k := New()
		for i := range 21 {
			k.Snapshot(snap(float64(i), c.m), at(float64(i)))
		}
		var all []string
		for _, n := range k.Notes(at(20)) {
			all = append(all, n.Text)
		}
		got := strings.Join(all, "\n")
		if c.want == "" && strings.Contains(got, " took ") || !strings.Contains(got, c.want) {
			t.Errorf("%s: notes = %q", c.name, got)
		}
		if _, _, ok := k.Bottleneck(at(200)); ok {
			t.Errorf("%s: an old minute still counts", c.name)
		}
	}
}
