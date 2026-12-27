package ui

import (
	"math"
	"math/rand/v2"
)

// The stream is the picture in the middle of the screen: prompt tokens run into
// the model from the left, and written tokens come out on the right. How many
// dots there are follows the speeds oMLX reports. A dot isn't a particular
// token.

type drop struct {
	at     float64 // 0 at the start of its way, 1 at the end
	lane   float64 // -1 to 1, away from the middle
	pace   float64
	wobble float64
}

type stream struct {
	in, out      []drop
	owedIn       float64
	owedOut      float64
	eachIn       int // tokens per dot
	eachOut      int
	glow         float64 // 0 at rest, 1 at work
	rnd          *rand.Rand
	rateI, rateO float64
}

func newStream(seed uint64) *stream {
	return &stream{rnd: rand.New(rand.NewPCG(seed, 7)), eachIn: 1, eachOut: 1}
}

const (
	crossing = 1.7 // seconds a dot takes from end to end
	maxDots  = 120 // per second and side
)

// perDot picks how many tokens one dot stands for: a round number that keeps the
// picture readable. It only changes when the present one is clearly off, so the
// legend doesn't flicker.
func perDot(tps float64, now int) int {
	if d := tps / float64(max(now, 1)); d <= maxDots*1.3 && (d >= maxDots/4 || now == 1) {
		return max(now, 1)
	}
	for _, n := range []int{1, 2, 5, 10, 20, 50, 100, 200, 500, 1000, 2000, 5000} {
		if tps/float64(n) <= maxDots {
			return n
		}
	}
	return 10000
}

// step moves the picture on by dt seconds.
func (s *stream) step(dt, readTPS, writeTPS float64) {
	dt = math.Min(dt, 0.25)
	// Ease toward a new speed, since readings come twice a second.
	ease := 1 - math.Exp(-dt*5)
	s.rateI += (readTPS - s.rateI) * ease
	s.rateO += (writeTPS - s.rateO) * ease
	want := 0.0
	if readTPS > 0 || writeTPS > 0 {
		want = 1
	}
	s.glow += (want - s.glow) * (1 - math.Exp(-dt*4))

	if readTPS > 0 {
		s.eachIn = perDot(s.rateI, s.eachIn)
		s.owedIn += s.rateI * dt / float64(s.eachIn)
	}
	if writeTPS > 0 {
		s.eachOut = perDot(s.rateO, s.eachOut)
		s.owedOut += s.rateO * dt / float64(s.eachOut)
	}
	spawn := func(list []drop, owed *float64) []drop {
		for *owed >= 1 && len(list) < 600 {
			*owed--
			// Denser near the middle, like water in a pipe.
			lane := (s.rnd.Float64() + s.rnd.Float64() - 1)
			list = append(list, drop{at: -s.rnd.Float64() * dt / crossing, lane: lane,
				pace: 0.85 + 0.3*s.rnd.Float64(), wobble: s.rnd.Float64() * 2 * math.Pi})
		}
		return list
	}
	s.in = spawn(s.in, &s.owedIn)
	s.out = spawn(s.out, &s.owedOut)
	move := func(list []drop) []drop {
		keep := list[:0]
		for _, d := range list {
			if d.at += dt / crossing * d.pace; d.at <= 1 {
				keep = append(keep, d)
			}
		}
		return keep
	}
	s.in, s.out = move(s.in), move(s.out)
}

func (s *stream) moving() bool { return len(s.in) > 0 || len(s.out) > 0 || s.glow > 0.02 }

// draw paints one side. For the way in, dots gather toward the model on the
// right. For the way out, they spread from the model on the left.
func (s *stream) draw(c *Canvas, x, y, w, h int, out bool, th Theme) {
	if w < 2 || h < 1 {
		return
	}
	d := newDots(w, h)
	W, H := float64(w*2-1), float64(h*4-1)
	mid := H / 2
	lo, hi, list := th.In1, th.In2, s.in
	if out {
		lo, hi, list = th.Out1, th.Out2, s.out
	}
	// The bed: a faint line that shows where the stream runs, also at rest.
	for i := 0; i < w*2; i += 4 {
		d.put(i, int(math.Round(mid)), 0.22, th.Soft)
	}
	for _, p := range list {
		const tail = 4
		for k := range tail {
			at := p.at - float64(k)*1.15/W
			if at < 0 || at > 1 {
				continue
			}
			spread := 1 - at // wide at the far end, narrow at the model
			if out {
				spread = at
			}
			open := 0.16 + 0.84*math.Pow(spread, 0.7)
			py := mid + p.lane*open*mid + math.Sin(p.wobble+at*7)*0.6*spread
			// Bright at the model, fading with distance.
			bright := 0.45 + 0.55*(1-spread)
			bright *= 1 - 0.27*float64(k)
			d.put(int(math.Round(at*W)), int(math.Round(py)), bright, mix(lo, hi, 1-spread*0.85))
		}
	}
	d.draw(c, x, y, th.Back)
}

// Big digits, three dots wide and five high, drawn with half blocks.
var glyphs = map[rune][5]string{
	'0': {"###", "# #", "# #", "# #", "###"},
	'1': {" # ", "## ", " # ", " # ", "###"},
	'2': {"###", "  #", "###", "#  ", "###"},
	'3': {"###", "  #", " ##", "  #", "###"},
	'4': {"# #", "# #", "###", "  #", "  #"},
	'5': {"###", "#  ", "###", "  #", "###"},
	'6': {"###", "#  ", "###", "# #", "###"},
	'7': {"###", "  #", "  #", " # ", " # "},
	'8': {"###", "# #", "###", "# #", "###"},
	'9': {"###", "# #", "###", "  #", "###"},
	'k': {"# #", "# #", "## ", "# #", "# #"},
	'.': {" ", " ", " ", " ", "#"},
	',': {" ", " ", " ", "#", "#"},
}

func bigWidth(s string) int {
	n := 0
	for i, r := range s {
		if i > 0 {
			n++
		}
		n += len(glyphs[r][0])
	}
	return n
}

// big draws s three rows high, brightest at the top.
func big(c *Canvas, x, y int, s string, top, bottom RGB) int {
	for i, r := range s {
		g, ok := glyphs[r]
		if !ok {
			continue
		}
		if i > 0 {
			x++
		}
		for col := range len(g[0]) {
			for row := range 3 {
				up := g[row*2][col] == '#'
				down := row*2+1 < 5 && g[row*2+1][col] == '#'
				a := mix(top, bottom, float64(row*2)/4)
				b := mix(top, bottom, float64(row*2+1)/4)
				switch {
				case up && down:
					c.Set(x+col, y+row, '▀', Style{FG: a, BG: b})
				case up:
					c.Set(x+col, y+row, '▀', Style{FG: a})
				case down:
					c.Set(x+col, y+row, '▄', Style{FG: b})
				}
			}
		}
		x += len(g[0])
	}
	return x
}
