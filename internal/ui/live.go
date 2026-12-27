package ui

import (
	"fmt"
	"math"
	"strings"

	"github.com/CharlesJUDITH/omlxtop/internal/mac"
	"github.com/CharlesJUDITH/omlxtop/internal/omlx"
	"github.com/CharlesJUDITH/omlxtop/internal/track"
)

// hero draws one model with its streams and speeds.
func (s *Screen) hero(c *Canvas, x, y, w, h int, m *omlx.Model, th Theme) {
	side := 0
	switch {
	case w >= 108:
		side = 20
	case w >= 80:
		side = 18
	}
	coreH := min(h, 5)
	if side == 0 {
		coreH = 3 // the speeds take the lines above and below
	}
	coreY := y + (h-coreH)/2

	name, lines := "No model loaded", []string{"oMLX loads one when a request comes in"}
	id := ""
	var read, write float64
	if m != nil {
		id, name = m.ID, bare(m.ID)
		read, write = rates(*m)
		lines = s.coreLines(m, side > 0 && w < 100)
	}
	st := s.stream(id)

	coreW := width(name) + 6
	for _, l := range lines {
		if coreH >= 5 { // a lower box holds only the name
			coreW = max(coreW, width(l)+6)
		}
	}
	coreW = min(max(coreW, 26), w*2/5)
	if side == 0 {
		coreW = min(coreW, w-24)
	}
	coreX := x + (w-coreW)/2

	left := x + side
	right := coreX + coreW + 1
	flowY, flowH := y, h
	if side == 0 && h >= 5 {
		flowY, flowH = y+1, h-2 // speeds go on the first and last line
	}
	st.draw(c, left, flowY, coreX-1-left, flowH, false, th)
	st.draw(c, right, flowY, x+w-side-right, flowH, true, th)

	// The model itself. Its frame warms up while it works.
	hot := th.Out2
	if write == 0 && read > 0 {
		hot = th.In2
	}
	pulse := 0.82 + 0.18*math.Sin(s.clock*4)
	frame := mix(th.Line, hot, st.glow*pulse)
	if m != nil && m.Loading {
		frame = mix(th.Line, th.In2, 0.5+0.5*math.Sin(s.clock*3))
	}
	box(c, coreX, coreY, coreW, coreH, frame)
	center := func(row int, t string, sty Style) {
		t = cut(t, coreW-4)
		c.Text(coreX+(coreW-width(t))/2, coreY+row, t, sty)
	}
	if coreH >= 5 {
		center(1, name, Style{FG: th.Text, Bold: true})
		for i, l := range lines[:min(len(lines), 2)] {
			col := th.Soft
			if i > 0 {
				col = th.Faint
			}
			center(2+i, l, Style{FG: col})
		}
		if m != nil && m.Loading {
			s.loadBar(c, coreX+3, coreY+3, coreW-6, m, th)
		}
	} else {
		center(1, name, Style{FG: th.Text, Bold: true})
	}

	// Speeds. At rest they show the average, and say so.
	avgR, avgW := s.averages(id)
	if side == 0 {
		if h >= 5 {
			s.smallSpeed(c, x, y, "reading", read, avgR, th.In2, th, false)
			s.smallSpeed(c, x+w, y, "writing", write, avgW, th.Out2, th, true)
			c.Text(x+(w-width(lines[0]))/2, y+h-1, cutEnd(lines[0], w), Style{FG: th.Soft})
		}
		return
	}
	s.bigSpeed(c, x, y, side-2, h, "Reading", read, avgR, th.In2, th.In1, th, false)
	s.bigSpeed(c, x+w-side+2, y, side-2, h, "Writing", write, avgW, th.Out2, th.Out1, th, true)
	if h >= 7 {
		each := func(n int) string {
			if n == 1 {
				return "1 dot, 1 token"
			}
			return "1 dot, " + commas(int64(n)) + " tokens"
		}
		if read > 0 && coreX-left >= 18 {
			c.Text(left, y+h-1, each(st.eachIn), Style{FG: th.Faint})
		}
		if write > 0 && x+w-side-right >= 18 {
			c.Right(x+w-side, y+h-1, each(st.eachOut), Style{FG: th.Faint})
		}
	}
}

func (s *Screen) averages(id string) (read, write float64) {
	if st, ok := s.T.Snap.PerModel[id]; ok && st.Requests > 0 {
		return st.AvgPrefillTPS, st.AvgOutputTPS
	}
	return 0, 0
}

func (s *Screen) smallSpeed(c *Canvas, x, y int, word string, v, avg float64, col RGB, th Theme, right bool) {
	t, st := word+" "+speed(v)+" tok/s", Style{FG: col, Bold: true}
	if v <= 0 {
		t, st = word+" stopped", Style{FG: th.Faint}
		if avg > 0 {
			t = word + " averages " + speed(avg) + " tok/s"
		}
	}
	if right {
		c.Right(x, y, t, st)
	} else {
		c.Text(x, y, t, st)
	}
}

func (s *Screen) bigSpeed(c *Canvas, x, y, w, h int, word string, v, avg float64, top, bottom RGB, th Theme, right bool) {
	num, unit := bigSpeedText(v), "tokens a second"
	wordCol := top
	if v <= 0 {
		top, bottom, wordCol = th.Faint, th.Line, th.Faint
		num = "0"
		if avg > 0 {
			num, unit = bigSpeedText(avg), "tok/s on average"
		}
	}
	put := func(row int, t string, st Style) {
		if right {
			c.Right(x+w, row, t, st)
		} else {
			c.Text(x, row, t, st)
		}
	}
	bx := x
	if right {
		bx = x + w - bigWidth(num)
	}
	switch {
	case h >= 7:
		put(y+1, word, Style{FG: wordCol, Bold: true})
		big(c, bx, y+2, num, top, bottom)
		put(y+5, unit, Style{FG: th.Faint})
	case h >= 5:
		put(y, word, Style{FG: wordCol, Bold: true})
		big(c, bx, y+1, num, top, bottom)
		put(y+4, unit, Style{FG: th.Faint})
	case v > 0:
		big(c, bx, y, num, top, bottom)
	case avg > 0:
		put(y+1, "average "+speed(avg), Style{FG: th.Faint})
	}
}

// coreLines says what a model is doing and what it is. Short leaves out the
// queue, which the list below shows too.
func (s *Screen) coreLines(m *omlx.Model, short bool) []string {
	if m.Loading {
		l := "loading"
		if m.LoadElapsed != nil {
			l += " for " + seconds(*m.LoadElapsed)
		}
		if m.LoadRemaining != nil {
			l += ", about " + seconds(*m.LoadRemaining) + " to go"
		}
		return []string{l, ""}
	}
	var did []string
	if n := len(m.Generating); n > 0 {
		did = append(did, fmt.Sprintf("writing %d", n))
	}
	if n := len(m.Prefilling); n > 0 {
		did = append(did, fmt.Sprintf("reading %d", n))
	}
	if n := len(m.Activities); n > 0 {
		did = append(did, fmt.Sprintf("working on %d", n))
	}
	if n := m.WaitingCount; n > 0 && (!short || len(did) < 2) {
		did = append(did, fmt.Sprintf("%d waiting", n))
	}
	first := strings.Join(did, ", ")
	if first == "" {
		first = "idle"
		if m.Idle != nil && *m.Idle >= 1 {
			first = "idle for " + seconds(*m.Idle)
		}
	}
	var facts []string
	if m.Size() > 0 {
		facts = append(facts, size(m.Size()))
	}
	for _, i := range s.T.Snap.Models {
		if i.ID == m.ID && contextOf(i) > 0 {
			facts = append(facts, contextName(contextOf(i))+" context")
		}
	}
	if m.TTL != nil && len(did) == 0 && !m.Pinned {
		facts = append(facts, "unloads in "+seconds(*m.TTL))
	} else if m.Pinned {
		facts = append(facts, "pinned")
	}
	return []string{first, strings.Join(facts, ", ")}
}

func contextOf(i omlx.ModelInfo) int {
	if i.MaxContext > 0 {
		return i.MaxContext
	}
	return i.ContextLength
}

func contextName(n int) string {
	if n >= 1024 {
		if n%1000 == 0 && n%1024 != 0 {
			return fmt.Sprintf("%dk", n/1000)
		}
		return fmt.Sprintf("%dk", n/1024)
	}
	return commas(int64(n))
}

// loadBar shows how far loading is when oMLX has an estimate, else only that it
// is under way.
func (s *Screen) loadBar(c *Canvas, x, y, w int, m *omlx.Model, th Theme) {
	if m.LoadElapsed != nil && m.LoadEstimate != nil && *m.LoadEstimate > 0 {
		thin(c, x, y, w, math.Min(0.98, *m.LoadElapsed / *m.LoadEstimate), th.In1, th.In2, th.Line)
		return
	}
	at := (math.Sin(s.clock*2) + 1) / 2 * float64(w-1)
	for i := range w {
		c.Set(x+i, y, '━', Style{FG: mix(th.In2, th.Line, math.Abs(float64(i)-at)/5)})
	}
}

// requests lists what is under way. hidden is how many models at work have no
// stream of their own above.
func (s *Screen) requests(c *Canvas, x, y, w, rows, hidden int, th Theme) int {
	right := ""
	if n := len(s.T.Live); n > 0 {
		word := "requests"
		if n == 1 {
			word = "request"
		}
		right = fmt.Sprintf("%d %s", n, word)
	}
	if hidden > 0 {
		word := "models"
		if hidden == 1 {
			word = "model"
		}
		if right != "" {
			right += ", "
		}
		right += fmt.Sprintf("%d more %s at work", hidden, word)
	}
	heading(c, x, y, w, "Now", right, th)
	y++
	live := s.T.Live
	if len(live) == 0 {
		c.Text(x, y, "No requests.", Style{FG: th.Faint})
		s.ended(c, x, y+1, w, rows-1, th)
		return y + rows
	}
	more := 0
	if len(live) > rows {
		more = len(live) - rows + 1
		live = live[:rows-1]
		if rows == 1 {
			more, live = len(s.T.Live)-1, s.T.Live[:1]
		}
	}
	several := map[string]bool{}
	for _, r := range s.T.Live {
		several[r.Model] = true
	}
	for i, r := range live {
		s.request(c, x, y+i, w, r, len(several) > 1 && w >= 104, th)
	}
	s.ended(c, x, y+len(live), w, rows-len(live)-more, th)
	if more > 0 && rows > 1 {
		c.Text(x+2, y+rows-1, fmt.Sprintf("and %d more", more), Style{FG: th.Faint})
	}
	return y + rows
}

// ended fills the lines left over with the requests that finished last.
func (s *Screen) ended(c *Canvas, x, y, w, rows int, th Theme) {
	for i := 0; i < rows && i < len(s.T.Done); i++ {
		r := s.T.Done[i]
		c.Text(x+2, y+i, track.Short(r.ID), Style{FG: th.Line})
		t := "ended " + long(s.Now.Sub(r.End)) + " ago"
		c.Text(x+10, y+i, t, Style{FG: th.Faint})
		if r.Tokens > 0 && w >= 72 {
			end := x + w
			c.Right(end, y+i, seconds(r.Wrote), Style{FG: th.Faint})
			c.Right(end-13, y+i, speed(r.AvgTPS())+" tok/s", Style{FG: th.Faint})
			c.Right(end-28, y+i, commas(int64(r.Tokens))+" tokens", Style{FG: th.Faint})
		}
	}
}

func (s *Screen) request(c *Canvas, x, y, w int, r track.Request, model bool, th Theme) {
	col := map[track.Phase]RGB{track.Reading: th.In2, track.Writing: th.Out2, track.Working: th.Out2, track.Waiting: th.Faint}[r.Phase]
	c.Set(x, y, '▌', Style{FG: col})
	cx := x + 2
	c.Text(cx, y, track.Short(r.ID), Style{FG: th.Faint})
	cx += 8
	if model {
		c.Text(cx, y, cut(bare(r.Model), 20), Style{FG: th.Soft})
		cx += 22
	}
	c.Text(cx, y, r.Phase.String(), Style{FG: col, Bold: r.Phase != track.Waiting})
	cx += 9

	// Fixed columns on the right, so numbers don't jump about.
	end := x + w
	timeCol, speedCol, tokenCol := end, end-13, end-13-15
	left := func(t string) { c.Right(timeCol, y, t, Style{FG: th.Soft}) }
	bar := tokenCol - 21 - cx
	if w < 72 {
		bar = 0
	}
	switch r.Phase {
	case track.Reading:
		if r.ReadETA != nil {
			left(seconds(*r.ReadETA) + " left")
		} else {
			left(seconds(r.Read))
		}
		if r.ReadTPS > 0 {
			c.Right(speedCol, y, speed(r.ReadTPS)+" tok/s", Style{FG: th.Text})
		}
		if r.ReadTotal > 0 {
			share := float64(r.ReadDone) / float64(r.ReadTotal)
			if bar > 0 {
				c.Right(tokenCol, y, commas(int64(r.ReadDone))+" of "+commas(int64(r.ReadTotal)), Style{FG: th.Soft})
			} else {
				c.Text(cx, y, fmt.Sprintf("%.0f%%", 100*share), Style{FG: th.In2})
			}
			if bar >= 8 {
				thin(c, cx, y, bar-5, share, th.In1, th.In2, th.Line)
				c.Right(cx+bar, y, fmt.Sprintf("%.0f%%", 100*share), Style{FG: th.In2})
			}
		}
	case track.Writing:
		left(seconds(r.Wrote))
		if r.WriteTPS > 0 || len(r.Speeds) > 0 {
			c.Right(speedCol, y, speed(r.WriteTPS)+" tok/s", Style{FG: th.Text})
		}
		if bar > 0 {
			c.Right(tokenCol, y, commas(int64(r.Tokens))+" tokens", Style{FG: th.Soft})
		}
		if bar >= 8 {
			spark(c, cx, y, bar, r.Speeds, math.Max(highest(r.Speeds), 1), th.Out1, th.Out2)
			if n := min(len(r.Speeds), bar); n < bar {
				for i := 0; i < bar-n; i++ {
					c.Set(cx+i, y, '▁', Style{FG: th.Line})
				}
			}
		}
	case track.Waiting:
		left(seconds(r.Waited))
		t := "in the queue"
		if r.Position > 0 {
			t = ordinal(r.Position) + " in line"
		}
		if r.Prompt > 0 {
			t += ", " + commas(int64(r.Prompt)) + " tokens to read"
		}
		c.Text(cx, y, cutEnd(t, timeCol-13-cx), Style{FG: th.Faint})
	case track.Working:
		left(seconds(r.Wrote))
		c.Text(cx, y, cutEnd(r.Note, timeCol-13-cx), Style{FG: th.Soft})
	}
}

type part struct {
	name  string
	bytes int64
	col   RGB
}

func (s *Screen) memory(c *Canvas, x, y, w, bottom int, th Theme) int {
	sn, m := s.T.Snap, s.T.Mac
	var used, limit int64
	var models []omlx.Model
	switch {
	case sn.Activity != nil && sn.Access == omlx.Full:
		used, limit, models = sn.Activity.MemUsed, sn.Activity.MemMax, sn.Activity.Models
	case sn.Status != nil && sn.Access == omlx.Basic:
		used, limit = sn.Status.MemUsed, sn.Status.MemMax
	}
	total := m.MemTotal
	if s.NoMac != "" {
		total = 0
	}
	scale := total
	if scale == 0 {
		scale = max(limit, used)
	}
	if scale == 0 {
		return y
	}
	var parts []part
	var sum int64
	for i, mo := range models {
		if mo.Loading || mo.Size() == 0 {
			continue
		}
		parts = append(parts, part{bare(mo.ID), mo.Size(), th.Models[i%len(th.Models)]})
		sum += mo.Size()
	}
	if sum > used {
		// The parts don't add up, so show only the total that oMLX measured.
		parts, sum = nil, 0
	}
	if rest := used - sum; rest > 0 {
		name := "oMLX's working memory"
		if len(parts) == 0 {
			name = "oMLX"
		}
		parts = append(parts, part{name, rest, mix(th.Out1, th.Back, 0.25)})
	}
	shown := used
	if total > 0 && m.MemUsed != nil {
		if other := *m.MemUsed - used; other > 0 {
			parts = append(parts, part{"other apps and macOS", other, mix(th.Faint, th.Back, 0.35)})
			shown += other
		}
	}
	shown = min(shown, scale)
	right := size(shown) + " of " + size(scale) + " used"
	if total == 0 {
		right = size(shown) + " of oMLX's " + size(scale) + " limit"
	}
	heading(c, x, y, w, "Memory", right, th)
	y++
	tall := 1
	if s.H >= 38 {
		tall = 2
	}
	at := 0.0
	per := float64(w) / float64(scale)
	for i := range w {
		for j := range tall {
			c.Set(x+i, y+j, ' ', Style{BG: th.Track})
		}
	}
	for _, p := range parts {
		from, to := int(math.Round(at)), int(math.Round(at+float64(p.bytes)*per))
		if to == from && to < w {
			to++ // a small model still shows
		}
		for i := from; i < min(to, w); i++ {
			for j := range tall {
				c.Set(x+i, y+j, ' ', Style{BG: p.col})
			}
		}
		at += float64(p.bytes) * per
	}
	mark := -1
	if total > 0 && limit > 0 && limit < scale {
		mark = min(int(math.Round(float64(limit)*per)), w-1)
		for j := range tall {
			cl := c.at(x+mark, y+j)
			cl.r, cl.style.FG, cl.style.Bold = '┃', th.Text, true
		}
	}
	y += tall
	// The key below the bar, on as many lines as there is room for.
	lx, ly := x, y
	put := func(sym rune, col RGB, name, val string) {
		n := 2 + width(name) + 1 + width(val) + 3
		if lx+n-3 > x+w {
			if ly+1 >= min(bottom, y+2) {
				return
			}
			lx, ly = x, ly+1
		}
		c.Set(lx, ly, sym, Style{FG: col, Bold: sym == '┃'})
		e := c.Text(lx+2, ly, name, Style{FG: th.Soft})
		c.Text(e+1, ly, val, Style{FG: th.Text})
		lx += n
	}
	for _, p := range parts {
		put('■', p.col, cut(p.name, 28), size(p.bytes))
	}
	if mark >= 0 {
		put('┃', th.Text, "oMLX's limit", size(limit))
	}
	if total > 0 {
		put('■', th.Line, "free", size(scale-shown))
	}
	return ly + 1
}

func (s *Screen) charts(c *Canvas, x, y, w, h int, th Theme) {
	span := Spans[s.Span]
	gpu := s.NoMac == "" && s.T.Mac.GPUPercent != nil
	if gpu && s.T.Peak == 0 && s.T.Snap.Access != omlx.Full {
		vals := s.T.Series(s.Now, span, (w-7)*2, func(p track.Point) float64 { return p.GPU })
		s.chartBox(c, x, y, w, h, "GPU busy", "", vals, 100, func(v float64) string { return trimZero(v) + "%" }, th.In1, th.In2, true, th)
		return
	}
	second := h >= 13 && gpu
	first := h
	if second {
		first = h - h/2 + 1
		if (h-first)%2 == 1 {
			first = h - h/2
		}
	}
	n := (w - 7) * 2
	vals := s.T.Series(s.Now, span, n, func(p track.Point) float64 { return p.Write })
	high := highest(vals)
	peak := ""
	if high > 0 {
		peak = "peak " + speed(high) // of what the chart shows, so the two agree
	}
	top := niceTop(high * 1.05)
	s.chartBox(c, x, y, w, first, "Tokens written a second", peak, vals, top, func(v float64) string { return trimZero(v) }, th.Out1, th.Out2, !second, th)
	if second {
		vals = s.T.Series(s.Now, span, n, func(p track.Point) float64 { return p.GPU })
		s.chartBox(c, x, y+first, w, h-first, "GPU busy", "", vals, 100, func(v float64) string { return trimZero(v) + "%" }, th.In1, th.In2, true, th)
	}
}

func trimZero(v float64) string {
	return strings.TrimSuffix(strings.TrimRight(commasF(v), "0"), ".")
}

func commasF(v float64) string {
	if v == math.Trunc(v) {
		return commas(int64(v)) + "."
	}
	return fmt.Sprintf("%.1f", v)
}

func (s *Screen) chartBox(c *Canvas, x, y, w, h int, title, right string, vals []float64, top float64, label func(float64) string, lo, hi RGB, times bool, th Theme) {
	heading(c, x, y, w, title, right, th)
	y, h = y+1, h-1
	if h < 2 {
		return
	}
	if times {
		h--
	}
	c.Right(x+5, y, label(top), Style{FG: th.Faint})
	c.Right(x+5, y+h-1, "0", Style{FG: th.Faint})
	chart(c, x+7, y, w-7, h, vals, top, lo, hi, th.Back)
	if times {
		c.Text(x+7, y+h, fmt.Sprintf("%d min ago", int(Spans[s.Span].Minutes())), Style{FG: th.Faint})
		c.Right(x+w, y+h, "now", Style{FG: th.Faint})
	}
}

func (s *Screen) mac(c *Canvas, x, y, w, h int, th Theme) {
	m := s.T.Mac
	heading(c, x, y, w, "This Mac", "", th)
	end := y + h
	y++
	row := func(name string) bool {
		if y >= end {
			return false
		}
		c.Text(x, y, name, Style{FG: th.Soft})
		return true
	}
	const col = 8
	if s.NoMac != "" || m.Source == "" {
		t := "Waiting for the first reading."
		if s.NoMac != "" {
			t = "No readings of the Mac: " + s.NoMac + "."
		}
		for _, l := range wrap(t, w) {
			if y < end {
				c.Text(x, y, l, Style{FG: th.Faint})
				y++
			}
		}
		s.caches(c, x, y, w, end, th)
		return
	}
	load := func(name string, pct *float64, extra string, lo, hi RGB) {
		if pct == nil || !row(name) {
			return
		}
		bar := max(min(w-col-24, 30), 6)
		thin(c, x+col, y, bar, *pct/100, lo, hi, th.Line)
		c.Right(x+col+bar+5, y, fmt.Sprintf("%.0f%%", *pct), Style{FG: th.Text, Bold: true})
		c.Text(x+col+bar+7, y, cutEnd(extra, w-col-bar-7), Style{FG: th.Faint})
		y++
	}
	words := func(l ...string) string {
		var out []string
		for _, v := range l {
			if v != "" {
				out = append(out, v)
			}
		}
		return strings.Join(out, "  ")
	}
	num := func(v *float64, f string) string {
		if v == nil {
			return ""
		}
		return fmt.Sprintf(f, *v)
	}
	mhz := ""
	if m.GPUMHz != nil {
		mhz = commas(int64(*m.GPUMHz)) + " MHz"
	}
	load("GPU", m.GPUPercent, words(mhz, num(m.GPUTemp, "%.0f°C")), th.In1, th.In2)
	load("CPU", m.CPUPercent, words(num(m.CPUTemp, "%.0f°C")), th.In1, th.In2)
	text := func(name string, strong, rest string) {
		if strong == "" || !row(name) {
			return
		}
		e := c.Text(x+col, y, strong, Style{FG: th.Text, Bold: true})
		if rest != "" {
			c.Text(e+1, y, cutEnd(rest, x+w-e-1), Style{FG: th.Faint})
		}
		y++
	}
	switch {
	case m.SystemWatts != nil:
		rest := "whole Mac"
		if m.GPUWatts != nil {
			rest += fmt.Sprintf(", GPU %.1f W", *m.GPUWatts)
		}
		if m.CPUWatts != nil {
			rest += fmt.Sprintf(", CPU %.1f W", *m.CPUWatts)
		}
		text("Power", fmt.Sprintf("%.1f W", *m.SystemWatts), rest)
	case m.GPUWatts != nil:
		text("Power", fmt.Sprintf("%.1f W", *m.GPUWatts), "for the GPU")
	}
	if j, whole, ok := s.T.JoulesPerToken(); ok {
		rest := "for each token written, whole Mac"
		if !whole {
			rest = "for each token written, GPU only"
		}
		text("Energy", fmt.Sprintf("%.2f J", j), rest)
	}
	if m.Thermal != nil {
		rest := "thermal pressure"
		if m.FanRPM != nil {
			rest += fmt.Sprintf(", fan %s rpm", commas(int64(*m.FanRPM)))
			if *m.FanRPM < 1 {
				rest = "thermal pressure, fan off"
			}
		}
		text("Heat", mac.ThermalName(*m.Thermal), rest)
	}
	if m.SwapUsed != nil {
		rest := "used"
		if m.SwapInRate != nil && *m.SwapInRate >= 1e5 {
			rest += fmt.Sprintf(", reading back %.1f MB/s", *m.SwapInRate/1e6)
		}
		text("Swap", size(*m.SwapUsed), rest)
	}
	y = s.caches(c, x, y, w, end, th)
	// Room left over on a large window goes to a second chart.
	if left := end - y - 1; left >= 6 && w >= 40 && (m.SystemWatts != nil || m.GPUWatts != nil) {
		vals := s.T.Series(s.Now, Spans[s.Span], (w-7)*2, func(p track.Point) float64 { return p.Watts })
		title := "Power, whole Mac"
		if m.SystemWatts == nil {
			title = "Power, GPU"
		}
		s.chartBox(c, x, y+1, w, left, title, "", vals, niceTop(highest(vals)*1.05), func(v float64) string { return trimZero(v) + " W" }, th.Out1, th.Out2, true, th)
	}
}

// caches shows how full oMLX's stores of prompts it has read before are.
func (s *Screen) caches(c *Canvas, x, y, w, end int, th Theme) int {
	st := s.T.Snap.Stats
	if st == nil || y >= end {
		return y
	}
	one := func(name string, used, limit int64) {
		if y >= end || used == 0 && limit == 0 {
			return
		}
		c.Text(x, y, name, Style{FG: th.Soft})
		e := c.Text(x+8, y, size(used), Style{FG: th.Text, Bold: true})
		rest := "of prompts kept"
		if limit > 0 {
			rest = "of " + size(limit) + " for kept prompts"
		}
		c.Text(e+1, y, cutEnd(rest, x+w-e-1), Style{FG: th.Faint})
		y++
	}
	one("RAM", st.Cache.HotBytes, st.Cache.HotMax)
	one("SSD", st.Cache.DiskBytes, st.Cache.DiskMax)
	return y
}

func (s *Screen) totals(c *Canvas, x, y, w int, th Theme) {
	st := s.T.Snap.Stats
	heading(c, x, y-1, w, "Since oMLX started", long(secondsOf(st.Uptime))+" ago", th)
	cx := x
	put := func(v, t string) {
		if cx+width(v)+1+width(t) > x+w {
			cx = x + w
			return
		}
		cx = c.Text(cx, y, v, Style{FG: th.Text, Bold: true})
		cx = c.Text(cx+1, y, t, Style{FG: th.Faint}) + 3
	}
	put(commas(st.Requests), "requests")
	if st.CachedTokens > 0 {
		put(count(st.PromptTokens), fmt.Sprintf("prompt tokens, %.0f%% from cache", st.CachePercent))
	} else {
		put(count(st.PromptTokens), "prompt tokens")
	}
	put(count(st.OutputTokens), "written")
	put(speed(st.AvgPrefillTPS), "tok/s reading")
	last := "tok/s writing"
	if n := cx + width(speed(st.AvgOutputTPS)) + 1 + width(last+", on average"); n <= x+w {
		last += ", on average"
	}
	put(speed(st.AvgOutputTPS), last)
}
