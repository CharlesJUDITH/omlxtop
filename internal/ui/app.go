package ui

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/CharlesJUDITH/omlxtop/internal/mac"
	"github.com/CharlesJUDITH/omlxtop/internal/omlx"
)

// SnapshotMsg and SampleMsg carry new readings to the screen.
type (
	SnapshotMsg omlx.Snapshot
	SampleMsg   mac.Sample
	frameMsg    struct{ id int }
	// FromMsg is a reading of one of several servers.
	FromMsg struct {
		Server int
		Msg    tea.Msg // a SnapshotMsg or a SampleMsg
	}
)

// App is the live screen in a terminal.
type App struct {
	S     *Screen
	FPS   int
	Fixed bool // the person chose light or dark

	// After, when set, is called once a server's tracker took in a snapshot, also
	// while the screen is paused.
	After func(server int)

	last  time.Time
	frame int  // the frame being waited for; older ones are ignored
	fast  bool // the wait is for a frame of an animation
}

// Init starts the clock.
func (a *App) Init() tea.Cmd {
	a.last = time.Now()
	return tea.Batch(tea.RequestBackgroundColor, a.wait(false))
}

// wait asks for the next frame. When nothing moves, one a second is enough to
// keep the times on screen right, and costs next to nothing.
func (a *App) wait(fast bool) tea.Cmd {
	a.frame++
	a.fast = fast
	id := a.frame
	d := time.Second
	if fast {
		d = time.Second / time.Duration(max(1, a.FPS))
	}
	return tea.Tick(d, func(time.Time) tea.Msg { return frameMsg{id} })
}

// Update takes in keys, readings and time.
func (a *App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	s := a.S
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		s.W, s.H = msg.Width, msg.Height
	case tea.BackgroundColorMsg:
		if !a.Fixed {
			s.Dark = msg.IsDark()
		}
	case SnapshotMsg:
		return a, a.take(0, msg)
	case SampleMsg:
		return a, a.take(0, msg)
	case FromMsg:
		return a, a.take(msg.Server, msg.Msg)
	case frameMsg:
		if msg.id != a.frame {
			return a, nil
		}
		now := time.Now()
		if !s.Paused {
			s.Now = now
			s.Step(now.Sub(a.last))
		}
		a.last = now
		return a, a.wait(!s.Paused && (s.Moving() || s.Working()))
	case tea.KeyPressMsg:
		return a.key(msg.String())
	}
	return a, nil
}

// take gives a reading to the tracker it belongs to.
func (a *App) take(server int, msg tea.Msg) tea.Cmd {
	s, now := a.S, time.Now()
	t := s.Servers[server].T // never the still copy
	switch msg := msg.(type) {
	case SnapshotMsg:
		t.Snapshot(omlx.Snapshot(msg), now)
		if a.After != nil {
			a.After(server)
		}
	case SampleMsg:
		t.Sample(mac.Sample(msg), now)
	}
	if s.Paused {
		return nil
	}
	s.Now = now
	// Work has begun: don't wait out the slow second.
	if !a.fast && s.Working() {
		a.last = now
		return a.wait(true)
	}
	return nil
}

// Working says whether any model has something to do.
func (s *Screen) Working() bool {
	act := s.T.Snap.Activity
	if act == nil || s.T.Snap.Access != omlx.Full {
		return false
	}
	for _, m := range act.Models {
		if m.Loading || len(m.Prefilling)+len(m.Generating) > 0 {
			return true
		}
	}
	return false
}

func (a *App) key(k string) (tea.Model, tea.Cmd) {
	s := a.S
	if s.Help && k != "q" && k != "ctrl+c" {
		s.Help = false
		return a, nil
	}
	if s.Detail {
		switch k {
		case "esc", "enter", "backspace":
			s.Detail = false
			return a, nil
		}
	}
	goTo := func(v View) { s.View, s.Scroll, s.sel, s.Detail = v, 0, "", false }
	pages := Servers // that page is for more than one
	if len(s.Servers) > 1 {
		pages++
	}
	switch k {
	case "q", "ctrl+c", "esc":
		return a, tea.Quit
	case "?", "h":
		s.Help = true
	case "1", "2", "3", "4", "5", "6", "7", "8", "9":
		if v := View(k[0] - '1'); v < pages {
			goTo(v)
		}
	case "enter":
		if s.View == Servers {
			goTo(Live)
		} else {
			s.Open()
		}
	case "n":
		s.show(s.At + 1)
	case "N":
		s.show(s.At - 1)
	case "s":
		if s.View == History && !s.Detail {
			s.order, s.Scroll, s.sel = (s.order+1)%len(orders), 0, ""
		}
	case "f":
		if s.View == History && !s.Detail {
			s.nextModel()
		}
		if s.View == Events {
			s.sieve, s.Scroll = (s.sieve+1)%len(sieves), 0
		}
	case "u":
		if s.View == Usage {
			s.month, s.Scroll = !s.month, 0
		}
	case "tab", "right", "l":
		goTo((s.View + 1) % pages)
	case "shift+tab", "left":
		goTo((s.View + pages - 1) % pages)
	case "t":
		s.Theme = (s.Theme + 1) % len(tints)
	case "T":
		s.Theme = (s.Theme + len(tints) - 1) % len(tints)
	case "[":
		s.Span = max(0, s.Span-1)
	case "]":
		s.Span = min(len(Spans)-1, s.Span+1)
	case "j", "down":
		a.step(1)
	case "k", "up":
		a.step(-1)
	case "p", "space":
		if s.pause(!s.Paused); s.Paused {
			return a, nil
		}
		s.Now = time.Now()
		a.last = s.Now
		return a, a.wait(true)
	}
	return a, nil
}

// step goes one line down or up, in whatever this page lists.
func (a *App) step(by int) {
	s := a.S
	switch s.View {
	case Servers:
		s.show(min(max(s.At+by, 0), len(s.Servers)-1))
	case Live, History:
		if s.View == History || s.Detail {
			s.move(by)
		}
	default:
		s.Scroll = max(0, s.Scroll+by)
	}
}

// View draws the screen for Bubble Tea.
func (a *App) View() tea.View {
	v := tea.NewView(a.S.Draw().String())
	v.AltScreen = true
	v.WindowTitle = "omlxtop"
	return v
}
