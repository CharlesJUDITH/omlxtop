package mac

import (
	"bufio"
	"context"
	"encoding/json"
	"os/exec"
	"strings"
	"sync/atomic"
	"time"
)

// HelperArg is the hidden command that starts the sensor process.
const HelperArg = "__sensors"

// Variables, so that the tests don't have to wait this long.
var (
	silence   = 10 * time.Second // a sensor process quiet for this long hangs
	restart   = time.Second      // the wait before starting it again
	lookAgain = 5 * time.Minute  // how long commands stand in before the next try
)

// Watch hands a Sample to out about once a second until ctx ends. exe is this
// program, which is started again as the sensor process.
func Watch(ctx context.Context, exe string, every time.Duration, out func(Sample)) {
	if !Supported {
		return
	}
	for {
		why := watchSensors(ctx, exe, every, out)
		for until := time.Now().Add(lookAgain); ctx.Err() == nil && time.Now().Before(until); {
			s := byCommands(ctx, run)
			if ctx.Err() != nil {
				return
			}
			s.Missing = append(s.Missing, "the sensor process stopped ("+why+"), so basic commands are used")
			out(s)
			pause(ctx, max(every, 2*time.Second))
		}
		if ctx.Err() != nil {
			return
		}
	}
}

func pause(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

// watchSensors keeps the sensor process going, and gives up with a reason when
// it crashes three times in a row or hangs from the start.
func watchSensors(ctx context.Context, exe string, every time.Duration, out func(Sample)) string {
	for try := 1; ; try++ {
		began := time.Now()
		why, hung := watchHelper(ctx, exe, every, out)
		if ctx.Err() != nil {
			return ""
		}
		if time.Since(began) > time.Minute {
			try = 0
		} else if hung || try >= 3 {
			return why
		}
		pause(ctx, restart)
	}
}

// head keeps the start of what is written to it.
type head []byte

func (h *head) Write(p []byte) (int, error) {
	*h = append(*h, p[:min(len(p), 4096-len(*h))]...)
	return len(p), nil
}

// line is the first line with something on it. That is where Go names a crash.
func (h head) line() string {
	first, _, _ := strings.Cut(strings.TrimSpace(string(h)), "\n")
	if r := []rune(first); len(r) > 120 {
		first = string(r[:120]) + "…"
	}
	return first
}

// watchHelper runs the sensor process once. It says why that ended, and whether
// it had to be stopped because nothing came.
func watchHelper(ctx context.Context, exe string, every time.Duration, out func(Sample)) (why string, hung bool) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, HelperArg, every.String())
	cmd.WaitDelay = time.Second
	var said head
	cmd.Stderr = &said
	in, err := cmd.StdinPipe() // closing it tells the helper to stop
	if err != nil {
		return "it can't be started", false
	}
	defer in.Close()
	lines, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return "it can't be started", false
	}
	// A reading that hangs is as bad as a crash.
	var late atomic.Bool
	alarm := time.AfterFunc(silence, func() { late.Store(true); cancel() })
	defer alarm.Stop()
	sc := bufio.NewScanner(lines)
	for sc.Scan() {
		var s Sample
		if json.Unmarshal(sc.Bytes(), &s) != nil {
			continue
		}
		alarm.Reset(max(silence, 5*every))
		out(s)
	}
	alarm.Stop()
	// It is most likely gone. If not, give it a moment to say why it ends.
	defer time.AfterFunc(time.Second, cancel).Stop()
	err = cmd.Wait()
	switch {
	case late.Load():
		return "it gave no reading for a while", true
	case said.line() != "":
		return said.line(), false
	case err != nil:
		return err.Error(), false
	}
	return "it ended by itself", false
}
