package ui

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/CharlesJUDITH/omlxtop/internal/omlx"
	"github.com/CharlesJUDITH/omlxtop/internal/track"
)

// problems is what may slow the models down, what was measured, and what to try.
func (s *Screen) problems(c *Canvas, th Theme) {
	x, y, w := 1, 2, s.W-2
	list := append(s.T.Problems(s.Now), s.Notices...)
	right := ""
	if len(list) > 0 {
		right = "the most serious first"
	}
	heading(c, x, y, w, "Problems", right, th)
	bottom := s.H - 2
	if t := s.noLog(); t != "" {
		c.Text(x, bottom-1, cutEnd(t+" Problems that only the log tells of are missing.", w), Style{FG: th.Faint})
		bottom -= 2
	}
	y += 2
	if len(list) == 0 {
		t := "Nothing stands out."
		if s.T.Snap.At.IsZero() {
			t = "Waiting for the first answer from oMLX."
		}
		c.Text(x, y, t, Style{FG: th.Good})
		return
	}
	s.Scroll = max(0, min(s.Scroll, len(list)-1))
	for i, n := range list[s.Scroll:] {
		text, try := wrap(n.Text, w-14), []string(nil)
		if n.Try != "" {
			try = wrap(n.Try, w-14)
		}
		if y+len(text)+len(try) > bottom && i > 0 {
			c.Right(x+w, bottom, fmt.Sprintf("%d more below, press j", len(list)-s.Scroll-i), Style{FG: th.Faint})
			return
		}
		col := []RGB{th.In2, th.Warn, th.Bad}[n.Level]
		c.Text(x+2, y, cut(n.Area, 9), Style{FG: th.Faint})
		put := func(lines []string, st Style) {
			for _, l := range lines {
				if y < bottom {
					c.Set(x, y, '▌', Style{FG: col})
					c.Text(x+13, y, l, st)
				}
				y++
			}
		}
		put(text, Style{FG: col, Bold: n.Level > track.Info})
		put(try, Style{FG: th.Soft})
		if s.H >= 20 {
			y++
		}
	}
}

// noLog says why there are no events, or nothing when the log is being read.
func (s *Screen) noLog() string {
	sn := s.T.Snap
	switch {
	case sn.LogRead:
		return ""
	case sn.LogProblem != "":
		return "oMLX's log can't be read: " + sn.LogProblem + "."
	case sn.Access == omlx.Health || sn.Access == omlx.Basic:
		return "oMLX's log needs its main API key."
	}
	return "oMLX's log hasn't been read yet."
}

// sieves are the ways to look at the events.
var sieves = []struct {
	name string
	keep func(omlx.Event) bool
}{
	{"everything", func(omlx.Event) bool { return true }},
	{"all but requests", func(e omlx.Event) bool { return e.Code != omlx.EvDone && e.Code != "request" }},
	{"warnings and errors", func(e omlx.Event) bool { return e.Sev > omlx.Normal }},
}

type eventRow struct {
	omlx.Event
	n int
}

// eventRows lists the events, the newest first. Equal ones in a row become one.
func (s *Screen) eventRows() []eventRow {
	var out []eventRow
	all := s.T.Snap.Events
	for i := len(all) - 1; i >= 0; i-- {
		e := all[i]
		if !sieves[s.sieve].keep(e) {
			continue
		}
		if n := len(out); n > 0 && out[n-1].Code == e.Code && out[n-1].Model == e.Model && out[n-1].Text == e.Text {
			out[n-1].n++
			continue
		}
		out = append(out, eventRow{e, 1})
	}
	return out
}

func (s *Screen) events(c *Canvas, th Theme) {
	x, y, w := 1, 2, s.W-2
	heading(c, x, y, w, "Events in oMLX's log", sieves[s.sieve].name+", newest first", th)
	rows := s.eventRows()
	if len(rows) == 0 {
		t := s.noLog()
		if t == "" {
			t = "Nothing to show. Press f for another selection."
		}
		c.Text(x, y+2, cutEnd(t, w), Style{FG: th.Faint})
		return
	}
	// The event is the widest, so it gets what the others leave.
	modelW := min(30, w/4)
	cols := []column{{"Time", 12, false, 0}, {"Kind", 11, false, 64}, {"Model", modelW, false, 90}, {"What happened", 0, false, 0}}
	used := cols[0].w + 2
	for _, k := range cols[1:3] {
		if w >= k.min {
			used += k.w + 2
		}
	}
	cols[3].w = max(10, w-used)
	today := s.Now.Format(time.DateOnly)
	table(c, x, y+2, w, s.H-6, cols, len(rows), func(i int) []string {
		r := rows[i]
		at := r.At.In(s.Now.Location())
		when := at.Format("15:04:05")
		if at.Format(time.DateOnly) != today {
			when = at.Format("Jan _2 15:04")
		}
		text := r.Text
		if w < 90 && r.Model != "" {
			text = bare(r.Model) + ": " + text
		}
		if r.n > 1 {
			text = fmt.Sprintf("%d× %s", r.n, text)
		}
		return []string{when, r.Code, bare(r.Model), cutEnd(text, cols[3].w)}
	}, func(r, col int) Style {
		mark := []RGB{th.Soft, th.Warn, th.Bad}[rows[r].Sev]
		switch col {
		case 0:
			return Style{FG: th.Faint}
		case 1:
			if rows[r].Sev == omlx.Normal {
				return Style{FG: th.In2}
			}
			return Style{FG: mark, Bold: true}
		case 2:
			return Style{FG: th.Text}
		}
		return Style{FG: mark}
	}, &s.Scroll, -1, th)
}

// full says whether the admin pages can be read, and else explains.
func (s *Screen) full(c *Canvas, th Theme) bool {
	if s.T.Snap.Access == omlx.Full {
		return true
	}
	s.closed(c, 1, 2, s.W-2, 5, th)
	return false
}

func (s *Screen) cache(c *Canvas, th Theme) {
	x, y, w := 1, 2, s.W-2
	if !s.full(c, th) {
		return
	}
	st := s.T.Snap.Stats
	heading(c, x, y, w, "Prompt cache", "parts of prompts that oMLX needn't read again", th)
	if st == nil {
		c.Text(x, y+2, "Waiting for oMLX's numbers.", Style{FG: th.Faint})
		return
	}
	y += 2
	bar := func(name string, used, most int64) {
		c.Text(x, y, name, Style{FG: th.Soft})
		switch {
		case most > 0:
			t := size(used) + " of " + size(most)
			c.Right(x+w, y, t, Style{FG: th.Text})
			thin(c, x+16, y, max(4, w-16-22), float64(used)/float64(most), th.In1, th.In2, th.Track)
		case used > 0:
			c.Text(x+16, y, size(used), Style{FG: th.Text})
		default:
			c.Text(x+16, y, "off", Style{FG: th.Faint})
		}
		y++
	}
	k := st.Cache
	bar("In RAM", k.HotBytes, k.HotMax)
	if k.DiskGone {
		c.Text(x, y, "On the SSD", Style{FG: th.Soft})
		c.Text(x+16, y, "the folder can't be used", Style{FG: th.Warn})
		y++
	} else {
		bar("On the SSD", k.DiskBytes, k.DiskMax)
	}
	share := func(name string, a *omlx.Stats) {
		if a == nil || a.PromptTokens == 0 {
			return
		}
		c.Text(x, y, name, Style{FG: th.Soft})
		e := c.Text(x+16, y, fmt.Sprintf("%.0f%%", a.CachePercent), Style{FG: th.Text, Bold: true})
		c.Text(e+1, y, cutEnd(fmt.Sprintf("of prompt tokens came from the cache, %s of %s", count(a.CachedTokens), count(a.PromptTokens)), x+w-e-1), Style{FG: th.Faint})
		y++
	}
	share("Since start", st)
	share("All time", s.T.Snap.AllTime)
	y++
	heading(c, x, y, w, "Loaded models", "blocks since each was loaded", th)
	if len(k.Models) == 0 {
		c.Text(x, y+2, cutEnd("None has a cache right now. The counters start when a model is loaded.", w), Style{FG: th.Faint})
		return
	}
	cols := []column{{"Model", 14, false, 0}, {"Found", 8, true, 0}, {"Not found", 9, true, 0}, {"From RAM", 8, true, 76}, {"Saved", 8, true, 86},
		{"Removed", 8, true, 66}, {"Not saved", 9, true, 98}, {"Errors", 6, true, 0}, {"In RAM", 8, true, 108}, {"On SSD", 8, true, 58}, {"Block", 11, true, 122}}
	num := func(v *int64) string {
		if v == nil {
			return ""
		}
		return commas(*v)
	}
	table(c, x, y+2, w, s.H-y-4, cols, len(k.Models), func(i int) []string {
		m := k.Models[i]
		block := ""
		if m.BlockSize > 0 {
			block = commas(m.BlockSize) + " tokens"
		}
		return []string{bare(m.ID), num(m.Hits), num(m.Misses), num(m.HotHits), num(m.Saves), num(m.Evictions), num(m.Dropped), num(m.Errors),
			size(m.HotBytes), size(m.DiskBytes), block}
	}, func(r, col int) Style {
		m := k.Models[r]
		switch {
		case col == 0:
			return Style{FG: th.Text, Bold: true}
		case col == 7 && m.Errors != nil && *m.Errors > 0, col == 6 && m.Dropped != nil && *m.Dropped > 0:
			return Style{FG: th.Warn, Bold: true}
		case col == 1:
			return Style{FG: th.In2}
		}
		return Style{FG: th.Soft}
	}, &s.Scroll, -1, th)
}

func (s *Screen) usage(c *Canvas, th Theme) {
	x, y, w := 1, 2, s.W-2
	if !s.full(c, th) {
		return
	}
	u, name, other := s.T.Snap.Week, "Last 7 days", "u for 30 days"
	if s.month {
		u, name, other = s.T.Snap.Month, "Last 30 days", "u for 7 days"
	}
	heading(c, x, y, w, name, other, th)
	switch {
	case u == nil:
		c.Text(x, y+2, cutEnd("oMLX hasn't given its record of past use. Older versions keep none.", w), Style{FG: th.Faint})
		return
	case !u.Enabled && u.Totals.Requests == 0:
		c.Text(x, y+2, cutEnd("oMLX is set to keep no record of past use.", w), Style{FG: th.Faint})
		return
	}
	cx := x
	parts := [][2]string{{commas(u.Totals.Requests), "requests"}, {count(u.Totals.PromptTokens), "prompt tokens"},
		{fmt.Sprintf("%.0f%%", 100*u.Totals.CacheShare), "from cache"}, {count(u.Totals.OutputTokens), "written"}}
	if v := u.Totals.WriteTPS; v != nil {
		parts = append(parts, [2]string{speed(*v), "tok/s writing"})
	}
	if v := u.Totals.AvgSeconds; v != nil {
		parts = append(parts, [2]string{seconds(*v), "a request, on average"})
	}
	for _, p := range parts {
		if cx+width(p[0])+1+width(p[1]) > x+w {
			break
		}
		cx = c.Text(cx, y+1, p[0], Style{FG: th.Text, Bold: true})
		cx = c.Text(cx+1, y+1, p[1], Style{FG: th.Faint}) + 3
	}
	y += 3
	if s.H >= 22 {
		if s.month {
			h := min(12, s.H-y-9)
			s.days(c, x, y, w, h, u, th)
			y += h + 1
		} else {
			y = s.hours(c, x, y, w, u, th) + 1
		}
	}
	if y+4 > s.H-2 || len(u.Models) == 0 {
		return
	}
	cols := []column{{"Model", 14, false, 0}, {"Requests", 8, true, 0}, {"Prompt", 9, true, 0}, {"From cache", 10, true, 72},
		{"Written", 9, true, 58}, {"Reads", 12, true, 94}, {"Writes", 12, true, 80}, {"Average", 9, true, 108}}
	table(c, x, y, w, s.H-y-2, cols, len(u.Models), func(i int) []string {
		m := u.Models[i]
		row := []string{bare(m.ID), commas(m.Requests), count(m.PromptTokens), fmt.Sprintf("%.0f%%", 100*m.CacheShare), count(m.OutputTokens), "", "", ""}
		if m.ReadTPS != nil {
			row[5] = speed(*m.ReadTPS) + " tok/s"
		}
		if m.WriteTPS != nil {
			row[6] = speed(*m.WriteTPS) + " tok/s"
		}
		if m.AvgSeconds != nil {
			row[7] = seconds(*m.AvgSeconds)
		}
		return row
	}, func(_, col int) Style {
		if col == 0 {
			return Style{FG: th.Text}
		}
		return Style{FG: th.Soft}
	}, &s.Scroll, -1, th)
}

// hours draws one line for each day and one cell for each hour. The brighter a
// cell, the more tokens were read and written.
func (s *Screen) hours(c *Canvas, x, y, w int, u *omlx.Usage, th Theme) int {
	most := int64(0)
	for _, d := range u.Heatmap {
		for _, n := range d.Tokens {
			most = max(most, n)
		}
	}
	const left, right = 8, 9
	cw := min(5, (w-left-right)/24)
	if cw < 1 {
		return y - 1
	}
	c.Text(x, y, "Hour", Style{FG: th.Faint})
	for h := 0; h < 24; h += 6 {
		c.Text(x+left+h*cw, y, fmt.Sprintf("%d:00", h), Style{FG: th.Faint})
	}
	c.Right(x+left+24*cw+right, y, "Tokens", Style{FG: th.Faint})
	for _, d := range u.Heatmap[max(0, len(u.Heatmap)-7):] {
		y++
		name := d.Date
		if t, err := time.Parse(time.DateOnly, d.Date); err == nil {
			name = t.Format("Mon _2")
		}
		c.Text(x, y, cut(name, left-1), Style{FG: th.Soft})
		sum := int64(0)
		for h, n := range d.Tokens[:min(24, len(d.Tokens))] {
			sum += n
			col := th.Track
			if n > 0 {
				// The root keeps quiet hours visible beside a busy one.
				col = mix(th.Out1, th.Out2, math.Sqrt(float64(n)/float64(most)))
				col = mix(th.Track, col, 0.25+0.75*math.Sqrt(float64(n)/float64(most)))
			}
			for i := range max(1, cw-1) {
				c.Set(x+left+h*cw+i, y, '■', Style{FG: col})
			}
		}
		t := ""
		if sum > 0 {
			t = count(sum)
		}
		c.Right(x+left+24*cw+right, y, t, Style{FG: th.Soft})
	}
	return y + 1
}

func (s *Screen) days(c *Canvas, x, y, w, h int, u *omlx.Usage, th Theme) {
	if len(u.Daily) == 0 || h < 4 {
		return
	}
	vals := make([]float64, (w-7)*2)
	for i := range vals {
		vals[i] = float64(u.Daily[i*len(u.Daily)/len(vals)].Tokens)
	}
	day := func(i int) string {
		if t, err := time.Parse(time.DateOnly, u.Daily[i].Date); err == nil {
			return t.Format("Jan 2")
		}
		return u.Daily[i].Date
	}
	s.chartBox(c, x, y, w, h-1, "Tokens each day", "read and written", vals, niceTop(highest(vals)),
		func(v float64) string { return strings.TrimSuffix(count(int64(v)), ".0") }, th.Out1, th.Out2, false, th)
	c.Text(x+7, y+h-1, day(0), Style{FG: th.Faint})
	c.Right(x+w, y+h-1, day(len(u.Daily)-1), Style{FG: th.Faint})
}
