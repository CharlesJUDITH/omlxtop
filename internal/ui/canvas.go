// Package ui draws the screen.
package ui

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/mattn/go-runewidth"
)

// RGB is a color. The zero value with set=false means the terminal's own.
type RGB struct {
	R, G, B uint8
	set     bool
}

func hex(s string) RGB {
	var c RGB
	_, _ = fmt.Sscanf(s, "#%02x%02x%02x", &c.R, &c.G, &c.B)
	c.set = true
	return c
}

// mix goes from a to b as t goes from 0 to 1.
func mix(a, b RGB, t float64) RGB {
	t = math.Max(0, math.Min(1, t))
	f := func(x, y uint8) uint8 { return uint8(math.Round(float64(x) + (float64(y)-float64(x))*t)) }
	return RGB{f(a.R, b.R), f(a.G, b.G), f(a.B, b.B), true}
}

// Style is how a cell looks.
type Style struct {
	FG, BG RGB
	Bold   bool
}

type cell struct {
	r     rune
	style Style
	tail  bool // the second half of a wide character
}

// Canvas is a grid of characters.
type Canvas struct {
	W, H  int
	cells []cell
}

// NewCanvas makes an empty canvas.
func NewCanvas(w, h int) *Canvas {
	c := &Canvas{W: max(w, 0), H: max(h, 0)}
	c.cells = make([]cell, c.W*c.H)
	for i := range c.cells {
		c.cells[i].r = ' '
	}
	return c
}

func (c *Canvas) at(x, y int) *cell {
	if x < 0 || y < 0 || x >= c.W || y >= c.H {
		return nil
	}
	return &c.cells[y*c.W+x]
}

// Set puts one narrow character down.
func (c *Canvas) Set(x, y int, r rune, s Style) {
	if p := c.at(x, y); p != nil {
		*p = cell{r: r, style: s}
	}
}

// Text writes s and returns the column after it. Control characters, which a
// model's name could hold, are dropped.
func (c *Canvas) Text(x, y int, s string, st Style) int {
	for _, r := range s {
		w := runewidth.RuneWidth(r)
		if r < ' ' || r == 0x7f || w == 0 {
			continue
		}
		if w == 2 && x+1 >= c.W {
			return x
		}
		c.Set(x, y, r, st)
		if w == 2 {
			if p := c.at(x+1, y); p != nil {
				*p = cell{style: st, tail: true}
			}
		}
		x += w
	}
	return x
}

// Right writes s so that it ends just before column x.
func (c *Canvas) Right(x, y int, s string, st Style) int {
	x -= width(s)
	c.Text(x, y, s, st)
	return x
}

func width(s string) int {
	n := 0
	for _, r := range s {
		if r >= ' ' && r != 0x7f {
			n += runewidth.RuneWidth(r)
		}
	}
	return n
}

// cut shortens s to w columns. It takes from the middle, because model names
// differ at both ends.
func cut(s string, w int) string {
	if width(s) <= w {
		return s
	}
	if w <= 1 {
		return strings.Repeat("…", max(w, 0))
	}
	rs := []rune(s)
	left, right := (w-1)-(w-1)/2, (w-1)/2
	a, n := "", 0
	for _, r := range rs {
		if n+runewidth.RuneWidth(r) > left {
			break
		}
		a += string(r)
		n += runewidth.RuneWidth(r)
	}
	b, n := "", 0
	for i := len(rs) - 1; i >= 0; i-- {
		if n+runewidth.RuneWidth(rs[i]) > right {
			break
		}
		b = string(rs[i]) + b
		n += runewidth.RuneWidth(rs[i])
	}
	return a + "…" + b
}

// Dim pushes every color toward to, for a screen under a window.
func (c *Canvas) Dim(to RGB, by float64) {
	for i := range c.cells {
		s := &c.cells[i].style
		if s.FG.set {
			s.FG = mix(s.FG, to, by)
		}
		if s.BG.set {
			s.BG = mix(s.BG, to, by)
		}
		s.Bold = false
	}
}

// sgr adds the terminal code for a style. It runs for every change of color in
// every frame, so it avoids fmt.
func (s Style) sgr(b []byte) []byte {
	b = append(b, "\x1b[0"...)
	if s.Bold {
		b = append(b, ";1"...)
	}
	col := func(code string, c RGB) {
		b = append(b, code...)
		b = strconv.AppendUint(b, uint64(c.R), 10)
		b = append(b, ';')
		b = strconv.AppendUint(b, uint64(c.G), 10)
		b = append(b, ';')
		b = strconv.AppendUint(b, uint64(c.B), 10)
	}
	if s.FG.set {
		col(";38;2;", s.FG)
	}
	if s.BG.set {
		col(";48;2;", s.BG)
	}
	return append(b, 'm')
}

// String is the canvas as terminal text, with color changes only where needed.
func (c *Canvas) String() string {
	b := make([]byte, 0, c.W*c.H*8)
	for y := range c.H {
		if y > 0 {
			b = append(b, '\n')
		}
		row := c.cells[y*c.W : (y+1)*c.W]
		end := len(row)
		for end > 0 && row[end-1].r == ' ' && !row[end-1].style.BG.set {
			end--
		}
		var cur Style
		for _, x := range row[:end] {
			if x.tail {
				continue
			}
			st := x.style
			if x.r == ' ' {
				st.FG, st.Bold = cur.FG, cur.Bold // invisible on a space
			}
			if st != cur {
				b = st.sgr(b)
				cur = st
			}
			b = utf8.AppendRune(b, x.r)
		}
		if cur != (Style{}) {
			b = append(b, "\x1b[0m"...)
		}
	}
	return string(b)
}

// Plain is the canvas without color.
func (c *Canvas) Plain() string {
	var lines []string
	for y := range c.H {
		var b strings.Builder
		for _, x := range c.cells[y*c.W : (y+1)*c.W] {
			if !x.tail {
				b.WriteRune(x.r)
			}
		}
		lines = append(lines, strings.TrimRight(b.String(), " "))
	}
	return strings.Join(lines, "\n")
}

// dots is a drawing surface of 2 by 4 dots per character.
type dots struct {
	w, h int // in characters
	on   []float64
	col  []RGB
}

func newDots(w, h int) *dots {
	return &dots{w: w, h: h, on: make([]float64, w*2*h*4), col: make([]RGB, w*2*h*4)}
}

// put lights a dot. The brightest light on a dot wins.
func (d *dots) put(x, y int, bright float64, c RGB) {
	if x < 0 || y < 0 || x >= d.w*2 || y >= d.h*4 || bright <= 0 {
		return
	}
	if i := y*d.w*2 + x; bright > d.on[i] {
		d.on[i], d.col[i] = bright, c
	}
}

var brailleBit = [4][2]rune{{0x01, 0x08}, {0x02, 0x10}, {0x04, 0x20}, {0x40, 0x80}}

// draw puts the dots on the canvas. Each character takes the color of its
// brightest dot, faded toward back.
func (d *dots) draw(c *Canvas, x0, y0 int, back RGB) {
	for cy := range d.h {
		for cx := range d.w {
			var bits rune
			best := 0.0
			var col RGB
			for dy := range 4 {
				for dx := range 2 {
					i := (cy*4+dy)*d.w*2 + cx*2 + dx
					if d.on[i] > 0 {
						bits |= brailleBit[dy][dx]
						if d.on[i] > best {
							best, col = d.on[i], d.col[i]
						}
					}
				}
			}
			if bits != 0 {
				c.Set(x0+cx, y0+cy, 0x2800+bits, Style{FG: mix(back, col, best)})
			}
		}
	}
}

// Cell is one character and its colors as "#rrggbb", empty for the terminal's
// own. It's what the picture maker in internal/shots needs.
type Cell struct {
	Rune   rune
	FG, BG string
	Bold   bool
}

// Cells gives the canvas row by row.
func (c *Canvas) Cells() [][]Cell {
	name := func(v RGB) string {
		if !v.set {
			return ""
		}
		return fmt.Sprintf("#%02x%02x%02x", v.R, v.G, v.B)
	}
	out := make([][]Cell, c.H)
	for y := range c.H {
		for _, x := range c.cells[y*c.W : (y+1)*c.W] {
			r := x.r
			if x.tail {
				r = 0
			}
			out[y] = append(out[y], Cell{r, name(x.style.FG), name(x.style.BG), x.style.Bold})
		}
	}
	return out
}
