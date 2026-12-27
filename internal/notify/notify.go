// Package notify tells the person when something happened that they may be
// waiting for, or should look at, while omlxtop isn't in view.
package notify

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/CharlesJUDITH/omlxtop/internal/omlx"
	"github.com/CharlesJUDITH/omlxtop/internal/track"
)

const (
	stalled = 15.0            // seconds without a token
	again   = 5 * time.Minute // at most one message about memory in this time
)

// Bell decides what is worth a message. It isn't safe for use from several
// goroutines.
type Bell struct {
	// Long is how long a request has to take for its end to be told.
	Long time.Duration
	// Send delivers a message, and must not block.
	Send func(title, text string)

	servers map[string]*state
}

type state struct {
	hard   bool
	told   time.Time
	stalls map[string]bool
}

// New makes a bell that uses the Mac's notifications.
func New(long time.Duration) (*Bell, error) {
	if runtime.GOOS != "darwin" {
		return nil, errors.New("--notify works on a Mac only")
	}
	return &Bell{Long: long, Send: func(title, text string) { go send(title, text) }}, nil
}

// The words go in as arguments and not as part of the script, because a model's
// name could hold anything.
var script = []string{"-e", "on run argv", "-e", "display notification (item 2 of argv) with title (item 1 of argv)", "-e", "end run"}

func send(title, text string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = exec.CommandContext(ctx, "/usr/bin/osascript", append(script[:len(script):len(script)], title, text)...).Run()
}

func title(server string) string {
	if server == "" {
		return "omlxtop"
	}
	return "omlxtop: " + server
}

func bare(id string) string { return id[strings.LastIndex(id, "/")+1:] }

// Done hears of a request that ended. server is empty when there is only one.
func (b *Bell) Done(server string, r track.Request) {
	took := time.Duration((r.Waited + r.Read + r.Wrote) * float64(time.Second))
	if r.Tokens == 0 || took < b.Long {
		return
	}
	b.Send(title(server), fmt.Sprintf("%s is done: %d tokens in %s, %s a second.",
		bare(r.Model), r.Tokens, took.Round(time.Second), strconv.FormatFloat(math.Round(r.AvgTPS()*10)/10, 'f', -1, 64)))
}

// Check looks at a server after each new reading.
func (b *Bell) Check(server string, t *track.Tracker, now time.Time) {
	s := b.servers[server]
	if s == nil {
		if b.servers == nil {
			b.servers = map[string]*state{}
		}
		s = &state{stalls: map[string]bool{}}
		b.servers[server] = s
	}
	if t.Snap.Access != omlx.Full || t.Snap.Activity == nil {
		return
	}
	hard := t.Snap.Activity.Pressure.Level == "hard"
	if hard && !s.hard && (s.told.IsZero() || now.Sub(s.told) >= again) {
		s.told = now
		b.Send(title(server), "oMLX is over its hard memory limit and may stop requests or unload models.")
	}
	s.hard = hard

	stalls := map[string]bool{}
	for _, r := range t.Live {
		if r.Phase != track.Writing || r.Stalled < stalled {
			continue
		}
		stalls[r.Key()] = true
		if !s.stalls[r.Key()] {
			b.Send(title(server), fmt.Sprintf("%s hasn't produced a token for %.0f seconds.", bare(r.Model), r.Stalled))
		}
	}
	s.stalls = stalls
}
