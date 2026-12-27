package ui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/mattn/go-runewidth"

	"github.com/CharlesJUDITH/omlxtop/internal/omlx"
	"github.com/CharlesJUDITH/omlxtop/internal/track"
)

func press(a *App, keys ...string) (quit bool) {
	special := map[string]rune{"enter": tea.KeyEnter, "esc": tea.KeyEscape}
	for _, k := range keys {
		msg := tea.KeyPressMsg{Code: []rune(k)[0], Text: k}
		if c, ok := special[k]; ok {
			msg = tea.KeyPressMsg{Code: c}
		}
		if _, cmd := a.Update(msg); cmd != nil {
			if _, ok := cmd().(tea.QuitMsg); ok {
				quit = true
			}
		}
	}
	return quit
}

func TestARequestInDetail(t *testing.T) {
	a := &App{S: busy(t, 163*time.Second), FPS: 20}
	s := a.S
	press(a, "3", "enter")
	first := s.T.Done[0]
	out := s.Draw().Plain()
	for _, want := range []string{"Request " + track.Short(first.ID), "waited", "read", "wrote", "tokens", "tok/s on average", "J for each token written", "Writing speed, start to end"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
	press(a, "j")
	if r, _ := s.find(); r.Key() != s.T.Done[1].Key() {
		t.Error("j should show the next request")
	}
	if press(a, "esc") || s.Detail {
		t.Error("esc should close the request, not omlxtop")
	}
	if !press(a, "esc") {
		t.Error("the second esc should quit")
	}
	// Any size, and nothing sticks out.
	press(a, "enter")
	for _, w := range []int{50, 60, 81, 200} {
		for h := 12; h < 30; h++ {
			s.W, s.H = w, h
			for _, l := range strings.Split(s.Draw().Plain(), "\n") {
				if runewidth.StringWidth(l) > w {
					t.Fatalf("%dx%d: %q", w, h, l)
				}
			}
		}
	}
}

func TestALiveRequestStaysOpenWhenItEnds(t *testing.T) {
	now := time.Now()
	a := &App{S: NewScreen(track.New()), FPS: 20}
	a.Update(SnapshotMsg(omlx.Snapshot{At: now, Access: omlx.Full, Activity: &omlx.Activity{Models: []omlx.Model{{ID: "m", Generating: []omlx.Write{{ID: "abc", Tokens: 9, TPS: 9}}}}}}))
	press(a, "enter")
	if out := a.S.Draw().Plain(); !strings.Contains(out, "Request abc") {
		t.Fatalf("it isn't open:\n%s", out)
	}
	a.Update(SnapshotMsg(omlx.Snapshot{At: now.Add(1), Access: omlx.Full, Activity: &omlx.Activity{}}))
	if out := a.S.Draw().Plain(); !strings.Contains(out, "Request abc") || !strings.Contains(out, "ended") {
		t.Errorf("after its end:\n%s", out)
	}
}

func TestSortAndFilterTheHistory(t *testing.T) {
	k := track.New()
	k.Restore([]track.Request{
		{Model: "x/a", ID: "1", Tokens: 100, Wrote: 10, Prompt: 5},
		{Model: "x/b", ID: "2", Tokens: 300, Wrote: 10, Prompt: 9},
		{Model: "x/a", ID: "3", Tokens: 200, Wrote: 40, Prompt: 7},
	})
	a := &App{S: NewScreen(k), FPS: 20}
	ids := func() (out string) {
		for _, r := range a.S.past() {
			out += r.ID
		}
		return out
	}
	press(a, "3")
	for _, want := range []string{"321", "213", "321", "231", "231"} { // new, fast, long, prompt, written
		if got := ids(); got != want {
			t.Errorf("%s: %s, want %s", orders[a.S.order].name, got, want)
		}
		press(a, "s")
	}
	press(a, "f")
	if out := a.S.Draw().Plain(); ids() != "31" || !strings.Contains(out, "only a, newest first") {
		t.Errorf("only a: %s\n%s", ids(), out)
	}
	press(a, "f")
	if ids() != "2" {
		t.Errorf("only b: %s", ids())
	}
	press(a, "f")
	if ids() != "321" {
		t.Errorf("all again: %s", ids())
	}
	if k.Done[0].ID != "3" {
		t.Error("sorting changed the history itself")
	}
}

// A choice is a request, so it moves along when a new one comes in above it.
func TestTheChoiceFollowsTheRequest(t *testing.T) {
	k := track.New()
	k.Restore([]track.Request{{Model: "m", ID: "1"}, {Model: "m", ID: "2"}})
	a := &App{S: NewScreen(k), FPS: 20}
	press(a, "3", "j", "j")
	k.Done = append([]track.Request{{Model: "m", ID: "3"}}, k.Done...)
	if r, _ := a.S.find(); r.ID != "1" {
		t.Errorf("now on %q", r.ID)
	}
}

func TestCompare(t *testing.T) {
	s := NewScreen(track.New())
	s.View = Compare
	if out := s.Draw().Plain(); !strings.Contains(out, "Nothing to compare yet") {
		t.Errorf("empty:\n%s", out)
	}
	s.T.Restore([]track.Request{
		{Model: "x/slow", Tokens: 100, Wrote: 10, Joules: 100, EnergyTokens: 100},
		{Model: "x/fast", Tokens: 500, Wrote: 10, Joules: 250, EnergyTokens: 500, ReadDone: 900, Read: 1},
	})
	out := s.Draw().Plain()
	if strings.Index(out, "fast") > strings.Index(out, "slow") {
		t.Error("the faster model should come first")
	}
	for _, want := range []string{"50.0 tok/s", "900 tok/s", "0.50 J/token", "10.0 tok/s", "1.00 J/token"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
}

func TestSeveralServers(t *testing.T) {
	now := time.Now()
	full := func(id string) SnapshotMsg {
		return SnapshotMsg(omlx.Snapshot{At: now, Access: omlx.Full, Activity: &omlx.Activity{Models: []omlx.Model{{ID: id, Active: 1, Generating: []omlx.Write{{ID: "r" + id, Tokens: 9, TPS: 9}}}}}})
	}
	s := NewScreen(track.New())
	s.Watch(&Server{Name: "desk", T: track.New()}, &Server{Name: "studio", T: track.New(), NoMac: "far away"})
	told := map[int]int{}
	a := &App{S: s, FPS: 20, After: func(i int) { told[i]++ }}
	a.Init()
	a.Update(FromMsg{0, full("here")})
	a.Update(FromMsg{1, full("there")})
	press(a, "5")
	if out := s.Draw().Plain(); !strings.Contains(out, "desk") || !strings.Contains(out, "studio") || strings.Count(out, "writing") < 2 {
		t.Errorf("servers:\n%s", out)
	}
	press(a, "j", "enter")
	if out := s.Draw().Plain(); s.View != Live || s.NoMac != "far away" || !strings.Contains(out, "studio 2 of 2") || !strings.Contains(out, "there") || strings.Contains(out, "│ here") {
		t.Errorf("the second:\n%s", out)
	}
	// A pause holds both, and records both.
	press(a, "p")
	a.Update(FromMsg{0, SnapshotMsg(omlx.Snapshot{At: now.Add(1), Access: omlx.Full, Activity: &omlx.Activity{}})})
	press(a, "n")
	if s.At != 0 || len(s.T.Live) != 1 {
		t.Error("the paused picture of the other server changed")
	}
	press(a, "p")
	if len(s.T.Live) != 0 || len(s.T.Done) != 1 || told[0] != 2 || told[1] != 1 {
		t.Errorf("after the pause: %d live, %d done, told %v", len(s.T.Live), len(s.T.Done), told)
	}
	// With one server there is no such page.
	b := &App{S: NewScreen(track.New()), FPS: 20}
	press(b, "5")
	if b.S.View != Live {
		t.Error("5 opened the servers page for one server")
	}
	for range 4 {
		press(b, "l")
	}
	if b.S.View != Live {
		t.Errorf("tab goes round to page %d", b.S.View)
	}
}
