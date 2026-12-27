package ui

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/CharlesJUDITH/omlxtop/internal/omlx"
	"github.com/CharlesJUDITH/omlxtop/internal/track"
)

// View is one of the pages.
type View int

const (
	Live View = iota
	Models
	History
	Compare
	Problems
	Events
	Cache
	Usage
	Servers // only reachable with more than one
	views
)

// Spans are the lengths of time the charts can show.
var Spans = []time.Duration{time.Minute, 2 * time.Minute, 5 * time.Minute, 15 * time.Minute, 30 * time.Minute}

// Screen is everything needed to draw. It knows nothing about the terminal, so
// the same code makes the live view, the printed picture and the tests.
type Screen struct {
	T       *track.Tracker
	W, H    int
	Now     time.Time
	Dark    bool
	Theme   int
	View    View
	Help    bool
	Paused  bool
	Sample  bool   // sample data: say so on every page
	NoMac   string // why there are no readings of this Mac, else empty
	Span    int
	Scroll  int
	Host    string
	Release string
	Notices []track.Note // about the setup rather than a reading
	Kept    bool         // earlier requests came from a history file
	Detail  bool         // the selected request is open

	Servers []*Server
	At      int // the one that T, NoMac, Host and Notices belong to

	sel   string // the selected request
	only  string // the one model in the history, or empty for all
	order int    // of the history
	sieve int    // of the events
	month bool   // the use of 30 days rather than 7

	streams map[string]*stream
	clock   float64
}

// NewScreen makes a screen that shows t.
func NewScreen(t *track.Tracker) *Screen {
	return &Screen{T: t, W: 120, H: 36, Dark: true, Span: 1, Now: time.Now(), streams: map[string]*stream{},
		Servers: []*Server{{T: t}}}
}

// Step moves the animation on.
func (s *Screen) Step(dt time.Duration) {
	s.clock += dt.Seconds()
	seen := map[string]bool{"": true}
	if a := s.T.Snap.Activity; a != nil && s.T.Snap.Access == omlx.Full {
		for _, m := range a.Models {
			seen[m.ID] = true
			r, w := rates(m)
			s.stream(m.ID).step(dt.Seconds(), r, w)
		}
	}
	for id := range s.streams {
		if !seen[id] {
			delete(s.streams, id)
		}
	}
}

// Moving says whether the picture changes between readings.
func (s *Screen) Moving() bool {
	for _, st := range s.streams {
		if st.moving() {
			return true
		}
	}
	// The last activity is kept when the server is gone, and is old news then.
	if a := s.T.Snap.Activity; a != nil && s.T.Snap.Access == omlx.Full {
		for _, m := range a.Models {
			if m.Loading {
				return true
			}
		}
	}
	return false
}

func (s *Screen) stream(id string) *stream {
	st := s.streams[id]
	if st == nil {
		st = newStream(uint64(len(id)) + 11)
		s.streams[id] = st
	}
	return st
}

func rates(m omlx.Model) (read, write float64) {
	for _, r := range m.Prefilling {
		read += r.Speed
	}
	for _, g := range m.Generating {
		write += g.Rate()
	}
	return
}

// Draw paints the whole screen.
func (s *Screen) Draw() *Canvas {
	c := NewCanvas(s.W, s.H)
	th := theme(s.Theme, s.Dark)
	if s.W < 50 || s.H < 12 {
		c.Text(0, 0, "omlxtop needs a window of", Style{FG: th.Soft})
		c.Text(0, 1, "50 by 12 characters or more", Style{FG: th.Soft})
		return c
	}
	s.header(c, th)
	switch s.View {
	case Models:
		s.models(c, th)
	case History:
		s.history(c, th)
	case Compare:
		s.compare(c, th)
	case Problems:
		s.problems(c, th)
	case Events:
		s.events(c, th)
	case Cache:
		s.cache(c, th)
	case Usage:
		s.usage(c, th)
	case Servers:
		s.servers(c, th)
	default:
		s.live(c, th)
	}
	s.footer(c, th)
	if s.Detail {
		s.detail(c, th)
	}
	if s.Help {
		s.help(c, th)
	}
	return c
}

func (s *Screen) state(t *track.Tracker, th Theme) (string, RGB) {
	sn := t.Snap
	switch sn.Access {
	case omlx.Down:
		if sn.At.IsZero() && sn.Error == "" {
			return "connecting", th.Faint
		}
		if sn.Failing {
			return "not answering", th.Warn
		}
		return "offline", th.Bad
	case omlx.Health, omlx.Basic:
		if sn.Status != nil && sn.Status.Active > 0 {
			return "working", th.Out2
		}
		return "limited view", th.Warn
	}
	loading := false
	if sn.Activity != nil {
		for _, m := range sn.Activity.Models {
			loading = loading || m.Loading
		}
	}
	phases := map[track.Phase]bool{}
	for _, r := range t.Live {
		phases[r.Phase] = true
	}
	switch {
	case phases[track.Reading] && phases[track.Writing]:
		return "reading and writing", th.Out2
	case phases[track.Writing]:
		return "writing", th.Out2
	case phases[track.Reading]:
		return "reading", th.In2
	case phases[track.Working]:
		return "working", th.Out2
	case loading:
		return "loading a model", th.In2
	case phases[track.Waiting]:
		return "waiting", th.Warn
	case sn.Activity == nil || len(sn.Activity.Models) == 0:
		return "no model loaded", th.Faint
	}
	return "idle", th.Good
}

func (s *Screen) header(c *Canvas, th Theme) {
	x := 1
	for i, r := range "omlxtop" {
		c.Set(x+i, 0, r, Style{FG: mix(th.In2, th.Out2, float64(i)/6), Bold: true})
	}
	x += 9
	word, col := s.state(s.T, th)
	c.Set(x, 0, '●', Style{FG: col})
	x = c.Text(x+2, 0, word, Style{FG: th.Text}) + 2
	if n := len(s.Servers); n > 1 {
		x = c.Text(x, 0, cut(s.Servers[s.At].Name, 20), Style{FG: th.Out2, Bold: true}) + 1
		x = c.Text(x, 0, fmt.Sprintf("%d of %d", s.At+1, n), Style{FG: th.Faint}) + 2
	}
	badge := func(t string, bg RGB) {
		x = c.Text(x, 0, " "+t+" ", Style{FG: th.Back, BG: bg, Bold: true}) + 2
	}
	if s.Sample {
		badge("SAMPLE DATA", th.Warn)
	}
	if s.Paused {
		badge("PAUSED", th.Soft)
	}
	var facts []string
	if st := s.T.Snap.Status; st != nil && st.Version != "" {
		facts = append(facts, "oMLX "+st.Version)
	}
	if s.NoMac != "" {
		if s.Host != "" {
			facts = append(facts, s.Host)
		}
	} else {
		m := s.T.Mac
		if m.Chip != "" {
			facts = append(facts, strings.TrimPrefix(m.Chip, "Apple "))
		}
		if m.GPUCores > 0 {
			facts = append(facts, fmt.Sprintf("%d GPU cores", m.GPUCores))
		}
		if m.MemTotal > 0 {
			facts = append(facts, fmt.Sprintf("%d GB", m.MemTotal>>30))
		}
	}
	for len(facts) > 0 {
		t := strings.Join(facts, "  ")
		if x+width(t)+1 <= s.W {
			c.Right(s.W-1, 0, t, Style{FG: th.Faint})
			break
		}
		facts = facts[:len(facts)-1]
	}
}

func (s *Screen) footer(c *Canvas, th Theme) {
	y := s.H - 1
	x := 1
	keys := [][2]string{{"1", "live"}, {"2", "models"}, {"3", "history"}, {"4", "compare"}, {"5", "problems"}, {"6", "events"}, {"7", "cache"}, {"8", "usage"}}
	if len(s.Servers) > 1 {
		keys = append(keys, [2]string{"9", "servers"})
	}
	more := [][2]string{{"p", "pause"}, {"[ ]", "time"}, {"t", "theme"}}
	switch s.View {
	case Live:
		more = append([][2]string{{"enter", "request"}}, more...)
	case History:
		more = [][2]string{{"enter", "request"}, {"s", "sort"}, {"f", "model"}, {"p", "pause"}}
	case Events:
		more = [][2]string{{"f", "choose"}, {"p", "pause"}}
	case Usage:
		more = [][2]string{{"u", "7 or 30 days"}, {"p", "pause"}}
	case Compare, Problems, Cache, Servers:
		more = more[:1]
	}
	last := [][2]string{{"?", "help"}, {"q", "quit"}}
	need := func(l [][2]string) (n int) {
		for _, k := range l {
			if n += width(k[0]) + 1; k[1] != "" {
				n += width(k[1]) + 3
			}
		}
		return n
	}
	// Where the names don't fit, the other pages show as a number.
	if need(keys)+need(more[:1])+need(last) >= s.W {
		for i := range keys {
			if i != int(s.View) {
				keys[i][1] = ""
			}
		}
	}
	for len(more) > 0 && need(keys)+need(more)+need(last) >= s.W {
		more = more[:len(more)-1]
	}
	pages, bad := len(keys), false
	for _, n := range s.notes() {
		bad = bad || n.Level > track.Info
	}
	keys = append(append(keys, more...), last...)
	for i, k := range keys {
		ks, ws := Style{FG: th.Soft, Bold: true}, Style{FG: th.Faint}
		if i == int(s.View) {
			ks, ws = Style{FG: th.Out2, Bold: true}, Style{FG: th.Text}
		}
		if i == int(Problems) && i != int(s.View) && bad {
			ks = Style{FG: th.Warn, Bold: true}
		}
		if i == pages && keys[i-1][1] == "" {
			x += 2
		}
		if x+width(k[0])+width(k[1])+1 >= s.W {
			break
		}
		x = c.Text(x, y, k[0], ks) + 1
		if k[1] == "" {
			continue
		}
		x = c.Text(x, y, k[1], ws) + 3
	}
	if l := s.T.Snap.Latency; l > time.Second && s.T.Snap.Access != omlx.Down {
		c.Right(s.W-1, y, fmt.Sprintf("oMLX took %s to answer", seconds(l.Seconds())), Style{FG: th.Warn})
	} else if age := s.Now.Sub(s.T.Snap.At); !s.T.Snap.At.IsZero() && age > 4*time.Second && !s.Paused {
		c.Right(s.W-1, y, "last reading "+long(age)+" ago", Style{FG: th.Warn})
	}
}

// heroes picks which models get a stream: those at work, else the one loading,
// else the one used last.
func heroes(a *omlx.Activity) []omlx.Model {
	if a == nil {
		return nil
	}
	busy := func(m omlx.Model) float64 {
		r, w := rates(m)
		n := float64(m.Active + m.WaitingCount)
		if n == 0 && !m.Loading {
			return 0
		}
		return 1 + n + w*10 + r/100
	}
	ms := append([]omlx.Model(nil), a.Models...)
	sort.SliceStable(ms, func(i, j int) bool { return busy(ms[i]) > busy(ms[j]) })
	working := 0
	for _, m := range ms {
		if busy(m) > 0 {
			working++
		}
	}
	if working > 0 {
		return ms[:working]
	}
	if len(ms) == 0 {
		return nil
	}
	idle := func(m omlx.Model) float64 {
		if m.Idle == nil {
			return math.Inf(1)
		}
		return *m.Idle
	}
	sort.SliceStable(ms, func(i, j int) bool { return idle(ms[i]) < idle(ms[j]) })
	return ms[:1]
}

func (s *Screen) live(c *Canvas, th Theme) {
	x, w := 1, s.W-2
	y := 2
	hero := 5
	switch {
	case s.H >= 34:
		hero = 7
	case s.H < 20:
		hero, y = 3, 1
	case s.H < 26:
		y = 1
	}
	bottom := s.H - 2 // the note sits here, above the keys
	if s.T.Snap.Access != omlx.Full {
		y = s.closed(c, x, y, w, hero, th)
	} else {
		list := heroes(s.T.Snap.Activity)
		var moving []omlx.Model
		for _, m := range list {
			if r, w := rates(m); r+w > 0 || m.Loading {
				moving = append(moving, m)
			}
		}
		if len(moving) > 0 {
			list = moving
		}
		shown := 1
		if len(moving) >= 2 && hero >= 7 {
			shown = 2
			// A steady order, whichever of the two is busier just now.
			if list[0].ID > list[1].ID {
				list[0], list[1] = list[1], list[0]
			}
			s.hero(c, x, y, w, 3, &list[0], th)
			s.hero(c, x, y+4, w, 3, &list[1], th)
		} else if len(list) > 0 {
			s.hero(c, x, y, w, hero, &list[0], th)
		} else {
			s.hero(c, x, y, w, hero, nil, th)
		}
		y += hero
		if s.H >= 26 {
			y++
		}
		rows := 1
		switch {
		case s.H >= 40:
			rows = 5
		case s.H >= 34:
			rows = 4
		case s.H >= 28:
			rows = 3
		case s.H >= 20:
			rows = 2
		}
		y = s.requests(c, x, y, w, rows, len(moving)-shown, th)
	}
	if y+3 < bottom {
		if s.H >= 28 {
			y++
		}
		y = s.memory(c, x, y, w, bottom, th)
	}
	totals := 0
	if s.T.Snap.Access == omlx.Full && s.T.Snap.Stats != nil && bottom-y >= 9 {
		totals = 3
	}
	if left := bottom - totals - y; left >= 3 {
		if s.H >= 28 {
			y++
			left--
		}
		if s.H >= 34 && totals > 0 {
			left--
		}
		if w >= 96 {
			lw := w * 11 / 20
			s.charts(c, x, y, lw-2, left, th)
			s.mac(c, x+lw+1, y, w-lw-1, left, th)
		} else {
			s.mac(c, x, y, w, left, th)
		}
		y += left
	}
	if totals > 0 {
		s.totals(c, x, bottom-2, w, th)
	}
	s.note(c, x, bottom, w, th)
}

// notes puts what stands out in the readings before what is always so.
func (s *Screen) notes() []track.Note { return append(s.T.Notes(s.Now), s.Notices...) }

func (s *Screen) note(c *Canvas, x, y, w int, th Theme) {
	if s.T.Snap.Access != omlx.Full {
		return
	}
	notes := s.notes()
	if len(notes) == 0 {
		return
	}
	col := []RGB{th.In2, th.Warn, th.Bad}[notes[0].Level]
	c.Set(x, y, '▌', Style{FG: col})
	t := notes[0].Text
	if len(notes) > 1 {
		t += fmt.Sprintf(" And %d more, press 5", len(notes)-1)
	}
	c.Text(x+2, y, cutEnd(t, w-3), Style{FG: col})
}

func cutEnd(s string, w int) string {
	if width(s) <= w {
		return s
	}
	out := ""
	for _, r := range s {
		if width(out)+width(string(r)) > w-1 {
			break
		}
		out += string(r)
	}
	return strings.TrimRight(out, " ") + "…"
}

// closed explains why there is no live picture.
func (s *Screen) closed(c *Canvas, x, y, w, h int, th Theme) int {
	sn := s.T.Snap
	lines := []string{}
	switch {
	case sn.Access == omlx.Down && sn.Error == "":
		lines = append(lines, "Looking for oMLX at "+sn.URL)
	case sn.Failing:
		lines = append(lines, "oMLX is running, but its live page fails", "What happened: "+sn.Error+".", sn.Hint)
	case sn.Access == omlx.Down:
		lines = append(lines, "No oMLX at "+sn.URL, "What happened: "+sn.Error+".", sn.Hint)
	default:
		lines = append(lines, "oMLX is running, but it keeps its live view closed", "What happened: "+sn.Error+".", sn.Hint)
		if st := sn.Status; st != nil {
			at := fmt.Sprintf("%d requests are", st.Active)
			if st.Active == 1 {
				at = "1 request is"
			}
			lines = append(lines, "", fmt.Sprintf("It has %s loaded, and %s at work.", names(st.LoadedModels), at))
		}
	}
	col := th.Warn
	if sn.Access == omlx.Down && !sn.Failing {
		col = th.Bad
	}
	if sn.Error == "" {
		col = th.In2
	}
	for i, l := range lines {
		for _, part := range wrap(l, w-3) {
			c.Set(x, y, '▌', Style{FG: col})
			st := Style{FG: th.Soft}
			if i == 0 {
				st = Style{FG: th.Text, Bold: true}
			}
			c.Text(x+2, y, part, st)
			y++
		}
	}
	return y
}

func names(l []string) string {
	switch len(l) {
	case 0:
		return "no model"
	case 1:
		return bare(l[0])
	}
	return fmt.Sprintf("%s and %d more", bare(l[0]), len(l)-1)
}

func wrap(s string, w int) []string {
	if s == "" {
		return []string{""}
	}
	var out []string
	line := ""
	for _, word := range strings.Fields(s) {
		switch {
		case line == "":
			line = word
		case width(line)+1+width(word) <= w:
			line += " " + word
		default:
			out = append(out, line)
			line = word
		}
	}
	return append(out, line)
}
