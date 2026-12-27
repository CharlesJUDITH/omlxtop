package ui

import (
	"context"
	"math"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/mattn/go-runewidth"

	"github.com/CharlesJUDITH/omlxtop/internal/demo"
	"github.com/CharlesJUDITH/omlxtop/internal/mac"
	"github.com/CharlesJUDITH/omlxtop/internal/omlx"
	"github.com/CharlesJUDITH/omlxtop/internal/track"
)

// busy gives a screen after some sample time.
func busy(t testing.TB, warm time.Duration) *Screen {
	t.Helper()
	clock := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	sim := demo.New(clock, 3)
	srv := httptest.NewServer(sim.Handler(func() time.Time { return clock }, ""))
	t.Cleanup(srv.Close)
	target, err := omlx.Discover(srv.URL, omlx.Env{Getenv: func(string) string { return "" }, Home: os.DevNull})
	if err != nil {
		t.Fatal(err)
	}
	c := omlx.NewClient(target)
	c.Clock(func() time.Time { return clock })
	s := NewScreen(track.New())
	s.Sample = true
	for end := clock.Add(warm); clock.Before(end); {
		clock = clock.Add(500 * time.Millisecond)
		s.T.Snapshot(c.Poll(context.Background()), clock)
		s.T.Sample(sim.Sensors(clock), clock)
		s.Now = clock
		for range 10 {
			s.Step(50 * time.Millisecond)
		}
	}
	return s
}

var ansi = regexp.MustCompile("\x1b\\[[0-9;]*m")

func TestEveryPageFitsEveryWindow(t *testing.T) {
	s := busy(t, 163*time.Second)
	// Sizes on both sides of every change in the layout.
	for _, w := range []int{1, 20, 49, 50, 57, 71, 73, 79, 81, 99, 103, 111, 124, 200} {
		for _, h := range []int{1, 11, 12, 15, 19, 21, 25, 27, 33, 34, 39, 40, 60} {
			for v := range views {
				s.W, s.H, s.View, s.Help = w, h, v, w%2 == 0
				out := s.Draw().String()
				lines := strings.Split(ansi.ReplaceAllString(out, ""), "\n")
				if len(lines) != h {
					t.Fatalf("%dx%d page %d has %d lines", w, h, v, len(lines))
				}
				for _, l := range lines {
					if runewidth.StringWidth(l) > w {
						t.Fatalf("%dx%d page %d: %q is too wide", w, h, v, l)
					}
				}
				if w >= 50 && h >= 12 && !strings.Contains(lines[0], "SAMPLE DATA") {
					t.Fatalf("%dx%d page %d doesn't say that the data is made up", w, h, v)
				}
			}
		}
	}
}

func TestLiveShowsWhatTheServerSaid(t *testing.T) {
	s := busy(t, 163*time.Second)
	s.W, s.H = 140, 44
	out := s.Draw().Plain()
	a := s.T.Snap.Activity
	for _, m := range a.Models {
		if !strings.Contains(out, bare(m.ID)) {
			t.Errorf("model %s isn't shown", m.ID)
		}
		for _, g := range m.Generating {
			for _, want := range []string{track.Short(g.ID), speed(g.TPS) + " tok/s", commas(int64(g.Tokens)) + " tokens"} {
				if !strings.Contains(out, want) {
					t.Errorf("%q isn't shown", want)
				}
			}
		}
	}
	for _, want := range []string{"oMLX's limit 38.4 GB", "whole Mac", "Since oMLX started", "thermal pressure"} {
		if !strings.Contains(out, want) {
			t.Errorf("%q isn't shown", want)
		}
	}
	if t.Failed() {
		t.Log("\n" + out)
	}
}

func TestMissingReadingsAreLeftOut(t *testing.T) {
	s := NewScreen(track.New())
	now := time.Now()
	s.Now = now
	s.T.Snapshot(omlx.Snapshot{At: now, Access: omlx.Full, Activity: &omlx.Activity{Models: []omlx.Model{{ID: "m"}}}}, now)
	s.T.Sample(mac.Sample{Source: "commands", GPUPercent: new(float64)}, now)
	out := s.Draw().Plain()
	for _, no := range []string{"Power", "Heat", "Energy", "CPU", "°C", "MHz", "NaN", "Inf", "<nil>"} {
		if strings.Contains(out, no) {
			t.Errorf("%q is shown without a reading:\n%s", no, out)
		}
	}
	if !strings.Contains(out, "GPU") {
		t.Error("a reading of zero should show")
	}
}

func TestServerStates(t *testing.T) {
	now := time.Now()
	cases := []struct {
		name string
		snap omlx.Snapshot
		want []string
	}{
		{"before the first answer", omlx.Snapshot{URL: "http://127.0.0.1:8000"}, []string{"connecting", "Looking for oMLX at http://127.0.0.1:8000"}},
		{"down", omlx.Snapshot{URL: "http://127.0.0.1:8000", Error: "nothing is listening there", Hint: "Start oMLX"}, []string{"offline", "No oMLX at", "nothing is listening there", "Start oMLX"}},
		{"failing", omlx.Snapshot{Failing: true, Error: "oMLX answered with error 500", Hint: "omlxtop keeps trying."}, []string{"not answering", "oMLX is running, but its live page fails", "error 500", "keeps trying"}},
		{"basic", omlx.Snapshot{At: now, Access: omlx.Basic, Error: "oMLX refused the key", Hint: "main API key", Status: &omlx.Status{LoadedModels: []string{"a/b"}, Active: 2, MemUsed: 5 << 30, MemMax: 9 << 30}},
			[]string{"keeps its live view closed", "main API key", "It has b loaded, and 2 requests are at work"}},
		{"nothing loaded", omlx.Snapshot{At: now, Access: omlx.Full, Activity: &omlx.Activity{}}, []string{"no model loaded", "No model loaded", "No requests"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := NewScreen(track.New())
			s.Now = now
			s.T.Snapshot(c.snap, now)
			for _, size := range [][2]int{{120, 40}, {60, 20}} {
				s.W, s.H = size[0], size[1]
				out := strings.Join(strings.Fields(s.Draw().Plain()), " ")
				out = strings.ReplaceAll(out, "▌ ", "")
				for _, w := range c.want {
					if !strings.Contains(out, w) {
						t.Errorf("%v: no %q in:\n%s", size, w, s.Draw().Plain())
					}
				}
			}
		})
	}
}

func TestLoadingModel(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	s := NewScreen(track.New())
	now := time.Now()
	s.Now = now
	s.T.Snapshot(omlx.Snapshot{At: now, Access: omlx.Full, Activity: &omlx.Activity{Models: []omlx.Model{
		{ID: "x/big", Loading: true, LoadElapsed: f(4), LoadEstimate: f(10), LoadRemaining: f(6)}}}}, now)
	out := s.Draw().Plain()
	if !strings.Contains(out, "loading for 4.0s, about 6.0s to go") || !strings.Contains(out, "loading a model") || !s.Moving() {
		t.Errorf("got:\n%s", out)
	}
}

// A model's name comes from a file name, so it could hold anything.
func TestNamesCannotSendTerminalCodes(t *testing.T) {
	s := NewScreen(track.New())
	now := time.Now()
	s.Now = now
	id := "evil\x1b]0;owned\x07\x1b[2J\u202e模型\u0301"
	s.T.Snapshot(omlx.Snapshot{At: now, Access: omlx.Full, Models: []omlx.ModelInfo{{ID: id, Loaded: true}},
		Activity: &omlx.Activity{Models: []omlx.Model{{ID: id, Generating: []omlx.Write{{ID: "\x1b[31mr", TPS: 1}}}}}}, now)
	for v := range views {
		s.View = v
		out := ansi.ReplaceAllString(s.Draw().String(), "")
		for _, r := range out {
			if r < ' ' && r != '\n' || r == 0x7f || r == 0x202e {
				t.Fatalf("page %d lets %U through", v, r)
			}
		}
	}
}

func TestStreamFollowsTheSpeed(t *testing.T) {
	count := func(tps float64) (dots float64) {
		s := newStream(1)
		for range 400 { // 20 seconds
			before := len(s.out)
			s.step(0.05, 0, tps)
			_ = before
		}
		// What is on its way is what was sent in one crossing.
		return float64(len(s.out)*s.eachOut) / crossing
	}
	for _, tps := range []float64{20, 60, 110, 400, 3000} {
		if got := count(tps); math.Abs(got-tps)/tps > 0.3 {
			t.Errorf("%.0f tok/s is drawn as %.0f", tps, got)
		}
	}
	s := newStream(1)
	for range 100 {
		s.step(0.05, 0, 50)
	}
	for range 200 {
		s.step(0.05, 0, 0)
	}
	if s.moving() {
		t.Error("the stream goes on after the work has stopped")
	}
}

func TestPerDotDoesNotFlicker(t *testing.T) {
	n, changes := 1, 0
	for i := range 200 {
		next := perDot(1200+150*math.Sin(float64(i)), n)
		if next != n {
			changes++
		}
		n = next
	}
	if changes > 1 {
		t.Errorf("the legend changed %d times", changes)
	}
}

func TestCut(t *testing.T) {
	for _, c := range []struct {
		in, want string
		w        int
	}{{"short", "short", 9}, {"Qwen4-35B-A3B-4bit", "Qwen4…-4bit", 11}, {"abc", "…", 1}, {"abc", "", 0}, {"模型模型模型", "模…型", 6}} {
		if got := cut(c.in, c.w); got != c.want || runewidth.StringWidth(got) > c.w {
			t.Errorf("cut(%q, %d) = %q", c.in, c.w, got)
		}
	}
}

func TestFormats(t *testing.T) {
	for got, want := range map[string]string{
		commas(1234567): "1,234,567", commas(-1234): "-1,234", commas(12): "12", count(12400): "12,400", count(1_240_000): "1.24M",
		count(180_000): "180k", speed(84.23): "84.2", speed(1840.4): "1,840", bigSpeedText(12345): "12.3k", size(21 << 30): "21.0 GB", size(600 << 20): "0.6 GB",
		size(20 << 20): "20 MB", seconds(4): "4.0s", seconds(75): "1m 15s", ordinal(1): "1st", ordinal(12): "12th", ordinal(23): "23rd", bare("a/b"): "b",
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestKeys(t *testing.T) {
	a := &App{S: busy(t, 20*time.Second), FPS: 20}
	press := func(k rune) tea.Cmd {
		_, cmd := a.Update(tea.KeyPressMsg{Code: k, Text: string(k)})
		return cmd
	}
	press('2')
	if a.S.View != Models {
		t.Error("2 should open the models")
	}
	press('3')
	press('t')
	press(']')
	if a.S.View != History || a.S.Theme != 1 || a.S.Span != 2 {
		t.Errorf("view %d, theme %d, span %d", a.S.View, a.S.Theme, a.S.Span)
	}
	press('p')
	live := len(a.S.T.Live)
	a.Update(SnapshotMsg(omlx.Snapshot{Access: omlx.Down}))
	if !a.S.Paused || len(a.S.T.Live) != live {
		t.Error("a paused screen changed")
	}
	press('p')
	press('?')
	if !a.S.Help {
		t.Error("? should open help")
	}
	press('x')
	if a.S.Help {
		t.Error("any key should close help")
	}
	if cmd := press('q'); cmd == nil {
		t.Error("q should quit")
	}
}

func TestAnIdleScreenRests(t *testing.T) {
	now := time.Now()
	a := &App{S: NewScreen(track.New()), FPS: 20}
	a.Init()
	a.S.T.Snapshot(omlx.Snapshot{At: now, Access: omlx.Full, Activity: &omlx.Activity{Models: []omlx.Model{{ID: "m"}}}}, now)
	a.Update(frameMsg{a.frame})
	if a.fast {
		t.Error("an idle model keeps the screen busy")
	}
	a.Update(SnapshotMsg(omlx.Snapshot{At: now.Add(1), Access: omlx.Full, Activity: &omlx.Activity{Models: []omlx.Model{{ID: "m", Generating: []omlx.Write{{ID: "r", TPS: 9}}}}}}))
	if !a.fast {
		t.Error("work should wake the screen at once")
	}
}

func TestPauseHoldsThePictureAndGoesOnRecording(t *testing.T) {
	write := func(at time.Time, m ...omlx.Model) SnapshotMsg {
		return SnapshotMsg(omlx.Snapshot{At: at, Access: omlx.Full, Activity: &omlx.Activity{Models: m}})
	}
	model := func(id string) omlx.Model {
		return omlx.Model{ID: "m", Generating: []omlx.Write{{ID: id, Tokens: 9, TPS: 9}}}
	}
	now := time.Now()
	a := &App{S: NewScreen(track.New()), FPS: 20}
	a.Init()
	pause := tea.KeyPressMsg{Code: 'p', Text: "p"}
	a.Update(write(now, model("first")))
	a.Update(pause)
	before := a.S.Draw().Plain()
	// A whole request comes and goes while the picture stands still.
	a.Update(write(now.Add(1), model("second")))
	a.Update(write(now.Add(2)))
	busy := 50.0
	a.Update(SampleMsg(mac.Sample{Source: "sensors", GPUPercent: &busy}))
	if a.S.Draw().Plain() != before {
		t.Error("the paused picture changed")
	}
	a.Update(pause)
	if len(a.S.T.Done) != 2 || len(a.S.T.Live) != 0 || a.S.T.Mac.GPUPercent == nil {
		t.Errorf("after the pause: %d done, %d live", len(a.S.T.Done), len(a.S.T.Live))
	}
}

func TestModelsWithoutAStreamAreCounted(t *testing.T) {
	now := time.Now()
	s := NewScreen(track.New())
	s.Now = now
	var ms []omlx.Model
	for _, id := range []string{"a", "b", "c", "d"} {
		ms = append(ms, omlx.Model{ID: id, Active: 1, Generating: []omlx.Write{{ID: "r" + id, Tokens: 9, TPS: 9}}})
	}
	for _, c := range []struct {
		models, h int
		want      string
	}{{4, 40, "4 requests, 2 more models at work"}, {3, 40, "3 requests, 1 more model at work"}, {2, 40, ""}, {2, 24, "2 requests, 1 more model at work"}, {1, 24, ""}} {
		s.T.Snapshot(omlx.Snapshot{At: now.Add(time.Duration(c.models * c.h)), Access: omlx.Full, Activity: &omlx.Activity{Models: ms[:c.models]}}, now)
		s.W, s.H = 120, c.h
		out := s.Draw().Plain()
		if c.want == "" && strings.Contains(out, "more model") || !strings.Contains(out, c.want) {
			t.Errorf("%d models, %d rows: want %q in:\n%s", c.models, c.h, c.want, out)
		}
	}
}

func TestNoticesShow(t *testing.T) {
	s := NewScreen(track.New())
	s.Notices = []track.Note{{Level: track.Warn, Text: "Mind the key."}}
	s.T.Snapshot(omlx.Snapshot{At: s.Now, Access: omlx.Full, Activity: &omlx.Activity{}}, s.Now)
	if !strings.Contains(s.Draw().Plain(), "Mind the key.") {
		t.Error("a notice doesn't show")
	}
}

func TestLosingTheServerWhileLoadingRests(t *testing.T) {
	now := time.Now()
	s := NewScreen(track.New())
	snap := omlx.Snapshot{At: now, Access: omlx.Full,
		Activity: &omlx.Activity{Models: []omlx.Model{{ID: "m", Loading: true}}}}
	s.T.Snapshot(snap, now)
	if !s.Moving() {
		t.Fatal("a loading model doesn't move")
	}
	// The client keeps the last activity when the server stops answering.
	snap.Access, snap.Error = omlx.Down, "nothing is listening there"
	s.T.Snapshot(snap, now.Add(time.Second))
	s.Step(50 * time.Millisecond)
	if s.Moving() {
		t.Error("the screen keeps moving for a server that is gone")
	}
}

func BenchmarkFrame(b *testing.B) {
	s := busy(b, 163*time.Second)
	s.W, s.H = 180, 50
	for b.Loop() {
		s.Step(50 * time.Millisecond)
		_ = s.Draw().String()
	}
}

func TestAChartDrawsTheFallToZero(t *testing.T) {
	c := NewCanvas(2, 2)
	chart(c, 0, 0, 2, 2, []float64{10, 10, 0, 0}, 10, RGB{}, RGB{}, RGB{})
	if got := c.at(1, 0).r; got == ' ' {
		t.Error("a fall to zero has no line, though a rise does")
	}
}
