package track

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/CharlesJUDITH/omlxtop/internal/mac"
	"github.com/CharlesJUDITH/omlxtop/internal/omlx"
)

var t0 = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func at(s float64) time.Time { return t0.Add(time.Duration(s * float64(time.Second))) }
func p[T any](v T) *T        { return &v }

func snap(sec float64, models ...omlx.Model) omlx.Snapshot {
	return omlx.Snapshot{At: at(sec), Access: omlx.Full, Activity: &omlx.Activity{Models: models}}
}

func writing(tokens int, tps float64) omlx.Model {
	return omlx.Model{ID: "m", Generating: []omlx.Write{{ID: "r", Tokens: tokens, TPS: tps, Elapsed: p(float64(tokens) / tps), PromptTokens: 500}}}
}

func TestALifeOfARequest(t *testing.T) {
	k := New()
	k.Snapshot(snap(0, omlx.Model{ID: "m", Waiting: []omlx.Wait{{ID: "r", Position: 1, Elapsed: 2.5, PromptTokens: 500}}}), at(0))
	k.Snapshot(snap(1, omlx.Model{ID: "m", Prefilling: []omlx.Read{{ID: "r", Processed: 100, Total: 400, Speed: 200, Elapsed: 0.5}}}), at(1))
	if k.ReadTPS != 200 || k.Live[0].Phase != Reading {
		t.Fatalf("reading: %+v", k.Live)
	}
	k.Snapshot(snap(2, writing(50, 25)), at(2))
	k.Snapshot(snap(3, writing(75, 25)), at(3))
	if k.WriteTPS != 25 || len(k.Live) != 1 || k.Peak != 25 {
		t.Fatalf("writing: %+v", k.Live)
	}
	k.Snapshot(snap(4), at(4))
	if len(k.Live) != 0 || len(k.Done) != 1 || k.WriteTPS != 0 {
		t.Fatalf("after the end: %+v, %+v", k.Live, k.Done)
	}
	d := k.Done[0]
	if d.Waited != 2.5 || d.Read != 0.5 || d.ReadTotal != 400 || d.Tokens != 75 || d.AvgTPS() != 25 || d.Prompt != 500 || !d.End.Equal(at(4)) {
		t.Errorf("done = %+v", d)
	}
}

func TestACloneStandsStill(t *testing.T) {
	k := New()
	ended := 0
	k.OnDone = func(Request) { ended++ }
	k.Snapshot(snap(0, writing(25, 25)), at(0))
	k.Sample(mac.Sample{GPUPercent: p(10.0)}, at(0))
	still := k.Clone()
	k.Sample(mac.Sample{GPUPercent: p(90.0)}, at(0.5))
	k.Snapshot(snap(1, writing(75, 50)), at(1))
	if len(still.Live) != 1 || still.Live[0].Tokens != 25 || still.WriteTPS != 25 {
		t.Errorf("the clone's requests changed: %+v", still.Live)
	}
	if got := still.points[0].GPU; got != 10 {
		t.Errorf("the clone's chart changed to %v", got)
	}
	k.Snapshot(snap(2), at(2))
	if len(k.Done) != 1 || len(still.Done) != 0 || ended != 1 {
		t.Errorf("done %d, in the clone %d, told of %d", len(k.Done), len(still.Done), ended)
	}
}

func TestTheSameIDInTwoModelsIsTwoRequests(t *testing.T) {
	k := New()
	a, b := writing(5, 10), writing(9, 20)
	b.ID = "n"
	k.Snapshot(snap(0, a, b), at(0))
	if len(k.Live) != 2 || k.WriteTPS != 30 {
		t.Errorf("live = %+v", k.Live)
	}
}

func TestAMissedAnswerDoesNotEndRequests(t *testing.T) {
	k := New()
	s := snap(0, writing(50, 25))
	k.Snapshot(s, at(0))
	s.Access = omlx.Down
	k.Snapshot(s, at(2))
	if len(k.Live) != 1 || len(k.Done) != 0 {
		t.Fatal("one missed answer dropped the request")
	}
	k.Snapshot(s, at(20))
	if len(k.Live) != 0 || len(k.Done) != 0 {
		t.Error("a server that is gone should show nothing live, and claim no endings")
	}
}

func sample(watts float64) mac.Sample { return mac.Sample{SystemWatts: &watts} }

func TestJoulesPerToken(t *testing.T) {
	k := New()
	// 40 W for one second per 80 tokens is half a joule each.
	for i := range 10 {
		k.Snapshot(snap(float64(i), writing(1000+80*i, 80)), at(float64(i)))
		k.Sample(sample(40), at(float64(i)+0.1))
	}
	j, whole, ok := k.JoulesPerToken()
	if !ok || !whole || math.Abs(j-0.5) > 0.001 {
		t.Errorf("got %v J, whole %v, ok %v", j, whole, ok)
	}
	// The first sight of a running answer must not count its earlier tokens.
	k = New()
	k.Snapshot(snap(0, writing(5000, 80)), at(0))
	k.Sample(sample(40), at(0.1))
	if len(k.power) != 0 {
		t.Error("tokens from before the start were counted")
	}
}

func TestReadingIsLeftOutOfEnergy(t *testing.T) {
	k := New()
	for i := range 10 {
		m := writing(1000+80*i, 80)
		m.Prefilling = []omlx.Read{{ID: "x", Processed: i, Total: 100, Speed: 900}}
		k.Snapshot(snap(float64(i), m), at(float64(i)))
		k.Sample(sample(60), at(float64(i)+0.1))
	}
	if _, _, ok := k.JoulesPerToken(); ok {
		t.Error("energy that went into reading was counted as writing")
	}
}

func TestSeriesKeepsGapsAndHighs(t *testing.T) {
	k := New()
	for _, v := range []struct{ s, tps float64 }{{0, 10}, {1, 20}, {1.4, 50}, {4, 5}} {
		k.Snapshot(snap(v.s, writing(int(v.s*10)+100, v.tps)), at(v.s))
	}
	got := k.Series(at(5), 5*time.Second, 5, func(p Point) float64 { return p.Write })
	want := []float64{10, 50, math.NaN(), math.NaN(), 5}
	for i := range want {
		if got[i] != want[i] && !(math.IsNaN(got[i]) && math.IsNaN(want[i])) {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	// Before the first reading there is nothing.
	if got := k.Series(at(5), 10*time.Second, 10, func(p Point) float64 { return p.Write }); !math.IsNaN(got[0]) {
		t.Errorf("before the start: %v", got)
	}
}

func TestHistoryStaysSmall(t *testing.T) {
	k := New()
	for i := range 3 * keep {
		k.point(at(float64(i)))
	}
	if len(k.points) > keep+61 {
		t.Errorf("%d points kept", len(k.points))
	}
	if i := int(at(float64(3*keep-1)).Sub(k.base) / step); i != len(k.points)-1 {
		t.Errorf("the newest point is at %d of %d", i, len(k.points))
	}
	// A Mac that slept for a day.
	k.point(at(float64(3*keep + 86400)))
	if len(k.points) != 1 {
		t.Errorf("after sleep: %d points", len(k.points))
	}
	for range 3 * keepDone {
		k.Snapshot(snap(float64(time.Now().UnixNano()), writing(1, 1)), at(1e6))
		k.Snapshot(snap(float64(time.Now().UnixNano())), at(1e6))
	}
	if len(k.Done) > keepDone {
		t.Errorf("%d finished requests kept", len(k.Done))
	}
}

func TestNotes(t *testing.T) {
	k := New()
	if n := k.Notes(at(0)); len(n) != 0 {
		t.Fatalf("notes out of nothing: %v", n)
	}
	m := writing(50, 25)
	m.Generating[0].LastActivity = p(8.0)
	m.Waiting = []omlx.Wait{{ID: "w", Elapsed: 12}}
	s := snap(0, m)
	s.Activity.Pressure.Level = "hard"
	k.Snapshot(s, at(0))
	k.Sample(mac.Sample{Thermal: p(1), MemPressure: p(2), SwapInRate: p(80e6)}, at(0))
	if strings.Contains(text(k.Notes(at(0))), "swap") {
		t.Error("one reading of swap is not yet worth a warning")
	}
	k.Sample(mac.Sample{Thermal: p(1), MemPressure: p(2), SwapInRate: p(80e6)}, at(3))
	notes := k.Notes(at(3))
	if notes[0].Level != Bad || !strings.Contains(notes[0].Text, "hard memory limit") {
		t.Errorf("first note = %+v", notes[0])
	}
	all := text(notes)
	for _, want := range []string{"80 MB/s back from swap", "moderate thermal pressure", "token for 8 seconds", "1 request is waiting", "raised memory pressure"} {
		if !strings.Contains(all, want) {
			t.Errorf("no note says %q in:\n%s", want, all)
		}
	}
}

func text(n []Note) string {
	var out []string
	for _, x := range n {
		out = append(out, x.Text)
	}
	return strings.Join(out, "\n")
}

func TestShort(t *testing.T) {
	for in, want := range map[string]string{"chatcmpl-abcdef123": "abcdef", "ab": "ab", "": "", "0f1e2d3c-aa": "0f1e2d"} {
		if got := Short(in); got != want {
			t.Errorf("Short(%q) = %q", in, got)
		}
	}
}

func gpu(p Point) float64   { return p.GPU }
func write(p Point) float64 { return p.Write }

// steady feeds sec seconds of even work, with timers that run a little late.
func steady(k *Tracker, sec float64) {
	nextMac := 0.3
	for s, next := 0.0, 0.0; s < sec; s += 0.01 {
		if s >= next {
			next = s + 0.505
			k.Snapshot(snap(s, writing(int(s*100)+1, 100)), at(s))
		}
		if s >= nextMac {
			nextMac = s + 1.004
			k.Sample(mac.Sample{GPUPercent: p(50 + 40*math.Sin(s))}, at(s))
		}
	}
}

func TestLateTimersLeaveNoHoles(t *testing.T) {
	k := New()
	steady(k, 600)
	for _, span := range []time.Duration{time.Minute, 2 * time.Minute, 5 * time.Minute} {
		for name, pick := range map[string]func(Point) float64{"GPU": gpu, "speed": write} {
			for i, v := range k.Series(at(600), span, 114, pick) {
				if math.IsNaN(v) {
					t.Errorf("%s over %v has a hole at %d", name, span, i)
				}
			}
		}
	}
}

func TestAChartOnlySlides(t *testing.T) {
	for _, sec := range []float64{600, 2400} { // before and after old points go
		k := New()
		steady(k, sec)
		for _, span := range []time.Duration{time.Minute, 2 * time.Minute, 5 * time.Minute, 15 * time.Minute} {
			const n = 114
			a, b := k.Series(at(sec-1), span, n, gpu), k.Series(at(sec), span, n, gpu)
			slid := false
			for by := 0; by <= 3 && !slid; by++ {
				slid = true
				for i := 1; i+by < n-1; i++ { // the newest slice is still filling
					x, y := a[i+by], b[i]
					slid = slid && (x == y || math.IsNaN(x) && math.IsNaN(y))
				}
			}
			if !slid {
				t.Errorf("after %v s, the chart over %v changes shape", sec, span)
			}
		}
	}
}

func TestTheFirstTokensAreNoSpeedRecord(t *testing.T) {
	k := New()
	m := writing(2, 900)
	m.Generating[0].Elapsed = p(0.002)
	k.Snapshot(snap(0, m), at(0))
	if k.Peak != 0 || k.WriteTPS != 0 || len(k.Live) != 1 || len(k.Live[0].Speeds) != 0 {
		t.Errorf("peak %v, speed %v, %+v", k.Peak, k.WriteTPS, k.Live)
	}
	k.Snapshot(snap(1.2, writing(100, 80)), at(1.2))
	if got := k.Series(at(2.1), 2*time.Second, 2, write); got[0] != 80 || got[1] != 80 || k.Peak != 80 {
		t.Errorf("chart = %v, peak %v", got, k.Peak)
	}
}

func TestEnergyFitsItsTokens(t *testing.T) {
	near := func(name string, k *Tracker) {
		t.Helper()
		if j, _, ok := k.JoulesPerToken(); !ok || math.Abs(j-0.5) > 0.03 {
			t.Errorf("%s: %v J, ok %v, want 0.5", name, j, ok)
		}
	}
	// oMLX asked only every 5 seconds, the sensors every second.
	k := New()
	k.Every = 5 * time.Second
	for i := range 40 {
		if i%5 == 0 {
			k.Snapshot(snap(float64(i), writing(1000+80*i, 80)), at(float64(i)))
		}
		k.Sample(sample(40), at(float64(i)+0.1))
	}
	near("slow asking", k)
	// A pause of 20 seconds, after which all its tokens show at once.
	k = New()
	for i := range 40 {
		if i >= 10 && i < 30 {
			continue
		}
		k.Sample(sample(40), at(float64(i)-0.1))
		k.Snapshot(snap(float64(i), writing(1000+80*i, 80)), at(float64(i)))
	}
	near("after a pause", k)
	// Answers of 4.5 seconds with 1.5 seconds between them.
	k = New()
	for i := range 80 {
		s := float64(i) / 2
		m := omlx.Model{ID: "m"}
		if in := math.Mod(s, 6); in < 4.5 {
			m = writing(1+int(80*in), 80)
			m.Generating[0].ID = string(rune('a' + int(s/6)))
		}
		k.Snapshot(snap(s, m), at(s))
		if i%2 == 0 {
			k.Sample(sample(40), at(s+0.1))
		}
	}
	near("short answers", k)
}
