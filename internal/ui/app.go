package ui

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/CharlesJUDITH/omlxtop/internal/mac"
	"github.com/CharlesJUDITH/omlxtop/internal/omlx"
	"github.com/CharlesJUDITH/omlxtop/internal/track"
)

// SnapshotMsg and SampleMsg carry new readings to the screen.
type (
	SnapshotMsg omlx.Snapshot
	SampleMsg   mac.Sample
	frameMsg    struct{ id int }
)

// App is the live screen in a terminal.
type App struct {
	S     *Screen
	FPS   int
	Fixed bool // the person chose light or dark

	// behind is the real tracker while the screen is paused. It goes on taking
	// readings, and S.T is a copy that stands still.
	behind *track.Tracker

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
		if s.Paused {
			a.behind.Snapshot(omlx.Snapshot(msg), time.Now())
			return a, nil
		}
		s.Now = time.Now()
		s.T.Snapshot(omlx.Snapshot(msg), s.Now)
		// Work has begun: don't wait out the slow second.
		if !a.fast && s.Working() {
			a.last = s.Now
			return a, a.wait(true)
		}
	case SampleMsg:
		if s.Paused {
			a.behind.Sample(mac.Sample(msg), time.Now())
			return a, nil
		}
		s.Now = time.Now()
		s.T.Sample(mac.Sample(msg), s.Now)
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
	switch k {
	case "q", "ctrl+c", "esc":
		return a, tea.Quit
	case "?", "h":
		s.Help = true
	case "1", "2", "3":
		s.View, s.Scroll = View(k[0]-'1'), 0
	case "tab", "right", "l":
		s.View, s.Scroll = (s.View+1)%views, 0
	case "shift+tab", "left":
		s.View, s.Scroll = (s.View+views-1)%views, 0
	case "t":
		s.Theme = (s.Theme + 1) % len(tints)
	case "T":
		s.Theme = (s.Theme + len(tints) - 1) % len(tints)
	case "[":
		s.Span = max(0, s.Span-1)
	case "]":
		s.Span = min(len(Spans)-1, s.Span+1)
	case "j", "down":
		s.Scroll++
	case "k", "up":
		s.Scroll = max(0, s.Scroll-1)
	case "p", "space":
		s.Paused = !s.Paused
		if s.Paused {
			a.behind, s.T = s.T, s.T.Clone()
			return a, nil
		}
		s.T, a.behind = a.behind, nil
		s.Now = time.Now()
		a.last = s.Now
		return a, a.wait(true)
	}
	return a, nil
}

// View draws the screen for Bubble Tea.
func (a *App) View() tea.View {
	v := tea.NewView(a.S.Draw().String())
	v.AltScreen = true
	v.WindowTitle = "omlxtop"
	return v
}
