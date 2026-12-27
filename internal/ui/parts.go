package ui

import (
	"math"
)

// thin draws a one-line progress line.
func thin(c *Canvas, x, y, w int, share float64, lo, hi, track RGB) {
	share = math.Max(0, math.Min(1, share))
	n := int(math.Round(share * float64(w)))
	for i := range w {
		if i < n {
			c.Set(x+i, y, '━', Style{FG: mix(lo, hi, float64(i)/math.Max(1, float64(w-1)))})
		} else {
			c.Set(x+i, y, '─', Style{FG: track})
		}
	}
}

var levels = []rune("▁▂▃▄▅▆▇█")

// spark draws values as a row of small bars, the newest on the right.
func spark(c *Canvas, x, y, w int, vals []float64, top float64, lo, hi RGB) {
	if len(vals) > w {
		vals = vals[len(vals)-w:]
	}
	x += w - len(vals)
	for i, v := range vals {
		if math.IsNaN(v) || top <= 0 {
			continue
		}
		s := math.Max(0, math.Min(1, v/top))
		c.Set(x+i, y, levels[int(math.Round(s*5))], Style{FG: mix(lo, hi, s)})
	}
}

// niceTop rounds up to a scale people can read.
func niceTop(v float64) float64 {
	if v <= 0 || math.IsNaN(v) {
		return 10
	}
	p := math.Pow(10, math.Floor(math.Log10(v)))
	for _, m := range []float64{1, 1.5, 2, 3, 4, 5, 6, 8, 10} {
		if v <= m*p {
			return m * p
		}
	}
	return 10 * p
}

func highest(vals []float64) float64 {
	m := 0.0
	for _, v := range vals {
		if !math.IsNaN(v) {
			m = math.Max(m, v)
		}
	}
	return m
}

// chart fills a box with an area chart. vals holds two values per column. A gap
// in the readings stays a gap.
func chart(c *Canvas, x, y, w, h int, vals []float64, top float64, lo, hi, back RGB) {
	if w < 1 || h < 1 || top <= 0 {
		return
	}
	d := newDots(w, h)
	H := h * 4
	prev := -1
	for i := 0; i < w*2 && i < len(vals); i++ {
		v := vals[i]
		if math.IsNaN(v) {
			prev = -1
			continue
		}
		up := int(math.Round(math.Max(0, math.Min(1, v/top)) * float64(H-1)))
		if up == 0 && v <= 0 {
			d.put(i, H-1, 0.35, lo)
			for k := 0; k < prev; k++ { // the way down, as for any other fall
				d.put(i, H-1-k, 0.9, mix(lo, hi, float64(k)/float64(H-1)))
			}
			prev = 0
			continue
		}
		from := up
		if prev >= 0 && prev < up {
			from = min(prev+1, up)
		}
		for k := range up + 1 {
			share := float64(k) / float64(H-1)
			col := mix(lo, hi, share)
			switch {
			case k >= from: // the line itself, joined to the value before
				d.put(i, H-1-k, 1, col)
			case (i+k)%2 == 0: // a light fill below
				d.put(i, H-1-k, 0.30+0.25*float64(k)/float64(max(up, 1)), col)
			}
		}
		if prev > up {
			for k := up; k < prev; k++ {
				d.put(i, H-1-k, 0.9, mix(lo, hi, float64(k)/float64(H-1)))
			}
		}
		prev = up
	}
	d.draw(c, x, y, back)
}

// heading writes a section title with a line to the right edge, and says where
// the line can carry something on its right.
func heading(c *Canvas, x, y, w int, title, right string, th Theme) {
	end := c.Text(x, y, title, Style{FG: th.Soft, Bold: true})
	stop := x + w
	if right != "" && end+3+width(right) <= stop {
		stop = c.Right(stop, y, right, Style{FG: th.Faint}) - 1
	}
	for i := end + 1; i < stop; i++ {
		c.Set(i, y, '─', Style{FG: th.Line})
	}
}

// box draws a rounded frame.
func box(c *Canvas, x, y, w, h int, col RGB) {
	st := Style{FG: col}
	for i := 1; i < w-1; i++ {
		c.Set(x+i, y, '─', st)
		c.Set(x+i, y+h-1, '─', st)
	}
	for j := 1; j < h-1; j++ {
		c.Set(x, y+j, '│', st)
		c.Set(x+w-1, y+j, '│', st)
	}
	c.Set(x, y, '╭', st)
	c.Set(x+w-1, y, '╮', st)
	c.Set(x, y+h-1, '╰', st)
	c.Set(x+w-1, y+h-1, '╯', st)
}
