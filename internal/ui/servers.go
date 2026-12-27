package ui

import (
	"fmt"

	"github.com/CharlesJUDITH/omlxtop/internal/omlx"
	"github.com/CharlesJUDITH/omlxtop/internal/track"
)

// Server is one oMLX being watched. The screen shows one at a time, and the
// Servers page all of them in a table.
type Server struct {
	Name    string
	T       *track.Tracker
	NoMac   string // why there are no readings of its Mac, else empty
	Host    string
	Notices []track.Note

	still *track.Tracker // what a paused screen shows
}

func (sv *Server) shown(paused bool) *track.Tracker {
	if paused && sv.still != nil {
		return sv.still
	}
	return sv.T
}

// Watch sets the servers to show, and starts with the first.
func (s *Screen) Watch(servers ...*Server) {
	s.Servers = servers
	s.show(0)
}

// show turns the screen to another server.
func (s *Screen) show(i int) {
	n := len(s.Servers)
	if n == 0 {
		return
	}
	i = (i%n + n) % n
	if i != s.At {
		s.streams = map[string]*stream{}
		s.Scroll, s.sel, s.only, s.Detail = 0, "", "", false
	}
	s.At = i
	sv := s.Servers[i]
	s.T, s.NoMac, s.Host, s.Notices = sv.shown(s.Paused), sv.NoMac, sv.Host, sv.Notices
}

// pause holds the picture of every server, or lets go of it.
func (s *Screen) pause(on bool) {
	s.Paused = on
	for _, sv := range s.Servers {
		sv.still = nil
		if on {
			sv.still = sv.T.Clone()
		}
	}
	s.show(s.At)
}

func (s *Screen) servers(c *Canvas, th Theme) {
	x, y, w := 1, 2, s.W-2
	right := ""
	if len(s.Servers) > 1 {
		right = "j k to choose, enter to open"
	}
	heading(c, x, y, w, "Servers", right, th)
	cols := []column{{"Server", 14, false, 0}, {"State", 20, false, 0}, {"Requests", 8, true, 0}, {"Writes", 12, true, 60},
		{"Reads", 12, true, 86}, {"oMLX's memory", 18, true, 100}, {"Power", 8, true, 112}, {"Models", 6, true, 74}}
	colors := make([]RGB, len(s.Servers))
	rows := make([][]string, len(s.Servers))
	for i, sv := range s.Servers {
		t := sv.shown(s.Paused)
		var word string
		word, colors[i] = s.state(t, th)
		row := []string{sv.Name, word, "", "", "", "", "", ""}
		if a := t.Snap.Activity; a != nil && t.Snap.Access == omlx.Full {
			row[2] = commas(int64(len(t.Live)))
			if t.WriteTPS > 0 {
				row[3] = speed(t.WriteTPS) + " tok/s"
			}
			if t.ReadTPS > 0 {
				row[4] = speed(t.ReadTPS) + " tok/s"
			}
			row[5] = size(a.MemUsed)
			if a.MemMax > 0 {
				row[5] += " of " + size(a.MemMax)
			}
			row[7] = fmt.Sprint(len(a.Models))
		} else if st := t.Snap.Status; st != nil && t.Snap.Access == omlx.Basic {
			row[2], row[7] = commas(int64(st.Active+st.Waiting)), fmt.Sprint(len(st.LoadedModels))
		}
		if v := t.Mac.SystemWatts; v != nil && sv.NoMac == "" {
			row[6] = fmt.Sprintf("%.0f W", *v)
		}
		rows[i] = row
	}
	table(c, x, y+2, w, s.H-6, cols, len(rows), func(r int) []string { return rows[r] }, func(r, col int) Style {
		switch col {
		case 0:
			return Style{FG: th.Text, Bold: r == s.At}
		case 1:
			return Style{FG: colors[r]}
		case 3:
			return Style{FG: th.Out2}
		case 4:
			return Style{FG: th.In2}
		}
		return Style{FG: th.Soft}
	}, &s.Scroll, s.At, th)
}

// compare puts the models side by side, on what their finished requests gave.
func (s *Screen) compare(c *Canvas, th Theme) {
	x, y, w := 1, 2, s.W-2
	heading(c, x, y, w, "Models compared", "middle value of each model's last requests", th)
	ys := s.T.Tallies()
	if len(ys) == 0 {
		c.Text(x, y+2, cutEnd("Nothing to compare yet. Each request counts once it's over.", w), Style{FG: th.Faint})
		return
	}
	cols := []column{{"Model", 14, false, 0}, {"Requests", 8, true, 70}, {"Writes", 12, true, 0}, {"Reads", 12, true, 60},
		{"Waited", 7, true, 84}, {"Energy", 12, true, 0}, {"Written", 9, true, 98}}
	bestSpeed, bestEnergy := 0.0, 0.0
	for _, m := range ys {
		if v, ok := m.WriteTPS(); ok {
			bestSpeed = max(bestSpeed, v)
		}
		if v, ok := m.JoulesPerToken(); ok && (bestEnergy == 0 || v < bestEnergy) {
			bestEnergy = v
		}
	}
	table(c, x, y+2, w, s.H-8, cols, len(ys), func(r int) []string {
		m := ys[r]
		row := []string{bare(m.Model), commas(int64(m.Requests)), "", "", "", "", count(int64(m.Tokens))}
		if v, ok := m.WriteTPS(); ok {
			row[2] = speed(v) + " tok/s"
		}
		if v, ok := m.ReadTPS(); ok {
			row[3] = speed(v) + " tok/s"
		}
		if v, ok := m.Waited(); ok {
			row[4] = seconds(v)
		}
		if v, ok := m.JoulesPerToken(); ok {
			row[5] = fmt.Sprintf("%.2f J/token", v)
		}
		return row
	}, func(r, col int) Style {
		// The best of a column stands out, when there is something to beat.
		if len(ys) > 1 {
			if v, ok := ys[r].WriteTPS(); col == 2 && ok && v == bestSpeed {
				return Style{FG: th.Out2, Bold: true}
			}
			if v, ok := ys[r].JoulesPerToken(); col == 5 && ok && v == bestEnergy {
				return Style{FG: th.Good, Bold: true}
			}
		}
		if col == 0 {
			return Style{FG: th.Text}
		}
		return Style{FG: th.Soft}
	}, &s.Scroll, -1, th)
	t := "Since omlxtop started. With --history FILE, earlier requests count too."
	if s.Kept {
		t = "Includes the requests in your history file."
	}
	c.Text(x, s.H-3, cutEnd(t+" Energy is the whole Mac's.", w), Style{FG: th.Faint})
}
