package ui

import (
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/CharlesJUDITH/omlxtop/internal/omlx"
	"github.com/CharlesJUDITH/omlxtop/internal/track"
)

func secondsOf(v float64) time.Duration { return time.Duration(v * float64(time.Second)) }

type column struct {
	name  string
	w     int
	right bool
	min   int // left out when the window is narrower than this
}

// table draws n rows under column names. It asks for only those that show, and
// keeps row sel in view, unless that is -1.
func table(c *Canvas, x, y, w, h int, cols []column, n int, row func(int) []string, paint func(row, col int) Style, scroll *int, sel int, th Theme) {
	var use []int
	total := 0
	for i, k := range cols {
		if w >= k.min {
			use = append(use, i)
			total += k.w + 2
		}
	}
	// The first column takes the space that is left.
	extra := max(w-total+2, 8-cols[0].w)
	fit := h - 1
	if sel >= 0 {
		*scroll = min(max(*scroll, sel-fit+1), sel)
	}
	*scroll = max(0, min(*scroll, n-fit))
	at := func(i int) int {
		if i == use[0] {
			return cols[i].w + extra
		}
		return cols[i].w
	}
	cx := x
	for _, i := range use {
		if cols[i].right {
			c.Right(cx+at(i), y, cols[i].name, Style{FG: th.Faint})
		} else {
			c.Text(cx, y, cols[i].name, Style{FG: th.Faint})
		}
		cx += at(i) + 2
	}
	for r := 0; r < fit && r+*scroll < n; r++ {
		cx = x
		cells := row(r + *scroll)
		for _, i := range use {
			t := cut(cells[i], at(i))
			if cols[i].right {
				c.Right(cx+at(i), y+1+r, t, paint(r+*scroll, i))
			} else {
				c.Text(cx, y+1+r, t, paint(r+*scroll, i))
			}
			cx += at(i) + 2
		}
		if r+*scroll == sel {
			for i := range w {
				if p := c.at(x+i, y+1+r); p != nil {
					p.style.BG = th.Track
				}
			}
		}
	}
	if left := n - *scroll - fit; left > 0 {
		c.Right(x+w, y+h, fmt.Sprintf("%d more below, press j", left), Style{FG: th.Faint})
	}
}

func (s *Screen) models(c *Canvas, th Theme) {
	x, y, w := 1, 2, s.W-2
	sn := s.T.Snap
	if sn.Access == omlx.Down {
		s.closed(c, x, y, w, 5, th)
		return
	}
	live := map[string]omlx.Model{}
	if sn.Activity != nil {
		for _, m := range sn.Activity.Models {
			live[m.ID] = m
		}
	}
	list := append([]omlx.ModelInfo(nil), sn.Models...)
	if len(list) == 0 {
		for _, m := range live {
			list = append(list, omlx.ModelInfo{ID: m.ID, Loaded: !m.Loading, Loading: m.Loading, ActualSize: m.ActualSize, EstimatedSize: m.EstimatedSize})
		}
	}
	rank := func(m omlx.ModelInfo) int {
		if l, ok := live[m.ID]; ok {
			if l.Loading {
				return 1
			}
			return 0
		}
		if m.Loaded && sn.Activity == nil {
			return 0
		}
		return 2
	}
	sort.SliceStable(list, func(i, j int) bool {
		if a, b := rank(list[i]), rank(list[j]); a != b {
			return a < b
		}
		return list[i].ID < list[j].ID
	})
	loaded := 0
	cols := []column{{"Model", 14, false, 0}, {"State", 16, false, 0}, {"Memory", 9, true, 0}, {"Context", 8, true, 66},
		{"Kind", 11, false, 90}, {"Reads", 12, true, 104}, {"Writes", 12, true, 80}, {"Unloads in", 11, true, 118}}
	var rows [][]string
	for _, m := range list {
		l, on := live[m.ID]
		state, ttl := "not loaded", ""
		mem := m.EstimatedSize
		switch {
		case on && l.Loading || m.Loading && !on:
			state = "loading"
		case on:
			loaded++
			state = "idle"
			switch {
			case len(l.Generating) > 0:
				state = "writing"
			case len(l.Prefilling) > 0:
				state = "reading"
			case l.Active > 0:
				state = "working"
			case l.Idle != nil && *l.Idle >= 1:
				state = "idle " + seconds(*l.Idle)
			}
			mem = l.Size()
			if l.Pinned {
				ttl = "pinned"
			} else if l.TTL != nil {
				ttl = seconds(*l.TTL)
			}
		case m.Loaded && sn.Activity == nil:
			loaded++
			state, mem = "loaded", max(m.ActualSize, m.EstimatedSize)
		}
		ctx, reads, writes := "", "", ""
		if n := contextOf(m); n > 0 {
			ctx = contextName(n)
		}
		if st, ok := sn.PerModel[m.ID]; ok && st.Requests > 0 {
			reads, writes = speed(st.AvgPrefillTPS)+" tok/s", speed(st.AvgOutputTPS)+" tok/s"
		}
		kind := m.ModelType
		if kind == "" {
			kind = m.EngineType
		}
		memory := size(mem)
		if mem == 0 {
			memory = ""
		}
		rows = append(rows, []string{bare(m.ID), state, memory, ctx, kind, reads, writes, ttl})
	}
	heading(c, x, y, w, "Models", fmt.Sprintf("%d loaded of %d", loaded, len(list)), th)
	if len(rows) == 0 {
		c.Text(x, y+2, "oMLX lists no models yet.", Style{FG: th.Faint})
		return
	}
	table(c, x, y+2, w, s.H-6, cols, len(rows), func(r int) []string { return rows[r] }, func(r, col int) Style {
		off := rank(list[r]) == 2
		switch {
		case col == 0 && !off:
			return Style{FG: th.Text, Bold: true}
		case col == 1 && rows[r][1] == "writing":
			return Style{FG: th.Out2, Bold: true}
		case col == 1 && (rows[r][1] == "reading" || rows[r][1] == "loading"):
			return Style{FG: th.In2, Bold: true}
		case off:
			return Style{FG: th.Faint}
		}
		return Style{FG: th.Soft}
	}, &s.Scroll, -1, th)
}

func (s *Screen) history(c *Canvas, th Theme) {
	x, y, w := 1, 2, s.W-2
	if a := s.T.Snap.AllTime; a != nil && s.H >= 20 {
		heading(c, x, y, w, "All time", "kept by oMLX", th)
		cx := x
		for _, p := range [][2]string{{commas(a.Requests), "requests"}, {count(a.PromptTokens), "prompt tokens"},
			{fmt.Sprintf("%.0f%%", a.CachePercent), "from cache"}, {count(a.OutputTokens), "written"},
			{speed(a.AvgOutputTPS), "tok/s writing, on average"}} {
			if cx+width(p[0])+1+width(p[1]) > x+w {
				break
			}
			cx = c.Text(cx, y+1, p[0], Style{FG: th.Text, Bold: true})
			cx = c.Text(cx+1, y+1, p[1], Style{FG: th.Faint}) + 3
		}
		y += 3
	}
	title := "Requests that ended while you watched"
	if s.Kept {
		title = "Finished requests"
	}
	how := orders[s.order].name
	if s.only != "" {
		how = "only " + cut(bare(s.only), 24) + ", " + how
	}
	heading(c, x, y, w, title, how, th)
	if len(s.T.Done) == 0 {
		t := "None yet. A request shows here once it's over."
		if s.T.Snap.Access != omlx.Full {
			t = "Requests show only with the live view open. See the first page."
		}
		c.Text(x, y+2, cutEnd(t, w), Style{FG: th.Faint})
		return
	}
	cols := []column{{"Model", 14, false, 0}, {"Ended", 11, true, 0}, {"Prompt", 9, true, 60}, {"Waited", 8, true, 100},
		{"Read in", 8, true, 84}, {"Written", 8, true, 0}, {"Wrote in", 9, true, 72}, {"Speed", 12, true, 0}, {"First token", 11, true, 126}, {"Request", 7, false, 118}}
	list := s.past()
	top := 0.0
	for _, r := range list {
		top = math.Max(top, r.AvgTPS())
	}
	some := func(v float64) string {
		if v <= 0 {
			return ""
		}
		return seconds(v)
	}
	table(c, x, y+2, w, s.H-y-4, cols, len(list), func(i int) []string {
		r := list[i]
		p, tok, sp, first, id := "", "", "", "", track.Short(r.ID)
		if v, _, ok := r.FirstToken(); ok {
			first = seconds(v)
		}
		if r.FromLog {
			id = "log"
		}
		if n := r.PromptTokens(); n > 0 {
			p = commas(int64(n))
		}
		if r.Tokens > 0 {
			tok, sp = commas(int64(r.Tokens)), speed(r.AvgTPS())+" tok/s"
		}
		return []string{bare(r.Model), long(s.Now.Sub(r.End)) + " ago", p, some(r.Waited), some(r.Read), tok, some(r.Wrote), sp, first, id}
	}, func(r, col int) Style {
		switch col {
		case 0:
			return Style{FG: th.Text}
		case 7:
			return Style{FG: mix(th.Out1, th.Out2, list[r].AvgTPS()/math.Max(top, 1))}
		}
		return Style{FG: th.Soft}
	}, &s.Scroll, s.selected(list), th)
}

func (s *Screen) help(c *Canvas, th Theme) {
	c.Dim(th.Back, 0.72)
	lines := [][2]string{
		{"", "Prompt tokens run in from the left, written tokens"},
		{"", "come out on the right. The number of dots follows the"},
		{"", "speeds oMLX reports. A dot isn't one certain token."},
		{"", ""},
		{"1 to 4", "live, models, history, compare (tab goes round)"},
		{"5 to 8", "problems, events, cache, usage"},
		{"enter", "open a request, on the live and history pages"},
		{"j k", "choose a request, or scroll a list"},
		{"s", "sort the history"},
		{"f", "history: one model only. Events: choose which"},
		{"u", "usage: 7 or 30 days"},
		{"[ ]", "shorter or longer charts"},
		{"t", "next color theme"},
		{"p", "hold the picture, recording goes on"},
		{"q", "quit"},
	}
	if len(s.Servers) > 1 {
		lines = append(lines, [2]string{"9 n", "all servers, next server"})
	}
	notes := s.notes()
	w, h := min(62, s.W-4), len(lines)+4
	if len(notes) > 0 && s.H >= h+len(notes)*2+4 {
		h += 1 + 2*len(notes)
	} else {
		notes = nil
	}
	h = min(h, s.H-2)
	x, y := (s.W-w)/2, max(1, (s.H-h)/2)
	for j := range h {
		for i := range w {
			c.Set(x+i, y+j, ' ', Style{BG: th.Back})
		}
	}
	box(c, x, y, w, h, th.Soft)
	title := " omlxtop "
	if s.Release != "" {
		title = " omlxtop " + s.Release + " "
	}
	c.Text(x+3, y, title, Style{FG: th.Text, Bold: true})
	r := y + 2
	put := func(cx int, t string, st Style) {
		if r < y+h-1 {
			c.Text(cx, r, cutEnd(t, x+w-2-cx), st)
		}
	}
	for _, l := range lines {
		if l[0] == "" {
			put(x+3, l[1], Style{FG: th.Soft})
		} else {
			put(x+3, l[0], Style{FG: th.Out2, Bold: true})
			put(x+12, l[1], Style{FG: th.Text})
		}
		r++
	}
	r++
	for _, n := range notes {
		col := []RGB{th.In2, th.Warn, th.Bad}[n.Level]
		for _, l := range wrap(n.Text, w-6) {
			put(x+3, l, Style{FG: col})
			r++
		}
	}
}
