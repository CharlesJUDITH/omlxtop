package ui

import (
	"fmt"
	"math"
	"sort"

	"github.com/CharlesJUDITH/omlxtop/internal/track"
)

// orders are the ways to sort the history. The first is how it comes.
var orders = []struct {
	name string
	by   func(track.Request) float64
}{
	{"newest first", nil},
	{"fastest first", track.Request.AvgTPS},
	{"longest first", func(r track.Request) float64 { return r.Waited + r.Read + r.Wrote }},
	{"largest prompt first", func(r track.Request) float64 { return float64(r.PromptTokens()) }},
	{"most written first", func(r track.Request) float64 { return float64(r.Tokens) }},
}

// past is the history as the person wants to see it.
func (s *Screen) past() []track.Request {
	list := s.T.Done
	if s.only != "" {
		list = nil
		for _, r := range s.T.Done {
			if r.Model == s.only {
				list = append(list, r)
			}
		}
	}
	if by := orders[s.order].by; by != nil {
		list = append([]track.Request(nil), list...)
		sort.SliceStable(list, func(i, j int) bool { return by(list[i]) > by(list[j]) })
	}
	return list
}

// nextModel moves the filter on: all models, then each one, then all again.
func (s *Screen) nextModel() {
	have := map[string]bool{}
	for _, r := range s.T.Done {
		have[r.Model] = true
	}
	var names []string
	for m := range have {
		names = append(names, m)
	}
	sort.Strings(names)
	next := ""
	for _, m := range names {
		if m > s.only {
			next = m
			break
		}
	}
	s.only, s.sel, s.Scroll = next, "", 0
}

// choices are the requests that j, k and enter move through on this page.
func (s *Screen) choices() []track.Request {
	switch s.View {
	case Live:
		return s.T.Live
	case History:
		return s.past()
	}
	return nil
}

func (s *Screen) selected(list []track.Request) int {
	for i, r := range list {
		if r.Key() == s.sel {
			return i
		}
	}
	return -1
}

// move selects another request. A request that is new moves the others down,
// so what is remembered is the request and not its line.
func (s *Screen) move(by int) {
	list := s.choices()
	if len(list) == 0 {
		return
	}
	i := s.selected(list)
	if i < 0 {
		i = 0
	} else {
		i = max(0, min(i+by, len(list)-1))
	}
	s.sel = list[i].Key()
}

// Open shows the selected request, or the first when none is.
func (s *Screen) Open() {
	s.move(0)
	_, s.Detail = s.find()
}

// find looks up the selected request. One that ends while it's open is found
// among the finished ones.
func (s *Screen) find() (track.Request, bool) {
	for _, list := range [][]track.Request{s.T.Live, s.T.Done} {
		if i := s.selected(list); i >= 0 {
			return list[i], true
		}
	}
	return track.Request{}, false
}

func (s *Screen) detail(c *Canvas, th Theme) {
	r, ok := s.find()
	if !ok {
		return
	}
	c.Dim(th.Back, 0.72)
	w, h := min(76, s.W-4), min(24, s.H-2)
	x, y := (s.W-w)/2, max(1, (s.H-h)/2)
	for j := range h {
		for i := range w {
			c.Set(x+i, y+j, ' ', Style{BG: th.Back})
		}
	}
	box(c, x, y, w, h, th.Soft)
	title := " Request " + track.Short(r.ID) + " "
	if r.FromLog {
		title = " Request from oMLX's log "
	}
	c.Text(x+3, y, title, Style{FG: th.Text, Bold: true})
	c.Right(x+w-3, y+h-1, " j k next, esc closes ", Style{FG: th.Faint})
	end, row := y+h-1, y+2
	left, in := x+3, w-6

	when := r.Phase.String()
	if !r.End.IsZero() {
		when = "ended " + long(s.Now.Sub(r.End)) + " ago"
	}
	if row < end {
		c.Right(left+in, row, when, Style{FG: th.Faint})
		c.Text(left, row, cut(bare(r.Model), in-width(when)-2), Style{FG: th.Text, Bold: true})
	}
	row += 2

	// Where the time went.
	phases := []struct {
		name string
		took float64
		col  RGB
	}{{"waited", r.Waited, th.Faint}, {"read", r.Read, th.In2}, {"wrote", r.Wrote, th.Out2}}
	all := r.Waited + r.Read + r.Wrote
	if all > 0 && row+1 < end {
		at, lx := 0.0, left
		for _, p := range phases {
			from := int(math.Round(at / all * float64(in)))
			at += p.took
			for i := from; i < int(math.Round(at/all*float64(in))); i++ {
				c.Set(left+i, row, '━', Style{FG: p.col, Bold: true})
			}
			if p.took > 0 {
				lx = c.Text(lx, row+1, p.name, Style{FG: p.col}) + 1
				lx = c.Text(lx, row+1, seconds(p.took), Style{FG: th.Text}) + 3
			}
		}
		row += 3
	}

	line := func(name, strong, rest string) {
		if strong == "" || row >= end {
			return
		}
		c.Text(left, row, name, Style{FG: th.Soft})
		e := c.Text(left+13, row, strong, Style{FG: th.Text, Bold: true})
		if rest != "" {
			c.Text(e+1, row, cutEnd(rest, left+in-e-1), Style{FG: th.Faint})
		}
		row++
	}
	if n := r.PromptTokens(); n > 0 {
		rest := "tokens"
		if r.Cached > 0 {
			rest += fmt.Sprintf(", %s of them from cache (%.0f%%)", commas(int64(r.Cached)), 100*float64(r.Cached)/float64(max(n, r.Cached)))
		}
		line("Prompt", commas(int64(n)), rest)
	}
	if r.ReadDone > 0 && r.Read > 0 {
		line("Reading", speed(float64(r.ReadDone)/r.Read), "tok/s on average")
	}
	if r.Tokens > 0 {
		rest := "tokens"
		if r.MaxOut > 0 {
			rest += " of at most " + commas(int64(r.MaxOut))
		}
		line("Written", commas(int64(r.Tokens)), rest)
		if r.Wrote > 0 {
			line("Writing", speed(r.AvgTPS()), "tok/s on average")
		}
	}
	if v, exact, ok := r.FirstToken(); ok {
		rest := "waiting and reading, as seen"
		if exact {
			rest = "measured by oMLX"
		}
		line("First token", seconds(v), rest)
	}
	switch r.Finish {
	case "":
	case "stop":
		line("Ended", "by itself", "")
	case "length":
		line("Ended", "cut off", "at its token limit")
	case "tool_calls":
		line("Ended", "with a tool call", "")
	default:
		line("Ended", r.Finish, "")
	}
	if r.EnergyTokens >= 20 {
		line("Energy", fmt.Sprintf("%.2f J", r.Joules/float64(r.EnergyTokens)), "for each token written, whole Mac")
	}
	if r.Note != "" {
		line("Task", r.Note, "")
	}
	row++
	switch room := end - row; {
	case len(r.Trace) >= 2 && room >= 4:
		cw := in - 7
		vals := make([]float64, cw*2)
		for i := range vals {
			vals[i] = r.Trace[i*len(r.Trace)/len(vals)]
		}
		top := highest(vals)
		s.chartBox(c, left, row, in, room, "Writing speed, start to end", "", vals, niceTop(top*1.05), trimZero, th.Out1, th.Out2, false, th)
	case len(r.Trace) < 2 && r.Tokens > 0 && !r.End.IsZero() && room >= 1:
		c.Text(left, row, cutEnd("Its speed over time isn't known. Only what was seen live has that.", in), Style{FG: th.Faint})
	}
}
