package mac

import (
	"bufio"
	"context"
	"encoding/json"
	"os/exec"
	"time"
)

// HelperArg is the hidden command that starts the sensor process.
const HelperArg = "__sensors"

// Watch hands a Sample to out about once a second until ctx ends. exe is this
// program, which is started again as the sensor process.
func Watch(ctx context.Context, exe string, every time.Duration, out func(Sample)) {
	if !Supported {
		return
	}
	for try := 0; try < 3; try++ {
		began := time.Now()
		if watchHelper(ctx, exe, every, out); ctx.Err() != nil {
			return
		}
		if time.Since(began) > time.Minute {
			try = 0
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
	for {
		s := byCommands(ctx, run)
		s.Missing = append(s.Missing, "the sensor process stopped, so basic commands are used")
		out(s)
		select {
		case <-ctx.Done():
			return
		case <-time.After(max(every, 2*time.Second)):
		}
	}
}

func watchHelper(ctx context.Context, exe string, every time.Duration, out func(Sample)) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, HelperArg, every.String())
	in, err := cmd.StdinPipe() // closing it tells the helper to stop
	if err != nil {
		return
	}
	defer in.Close()
	lines, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return
	}
	// A reading that hangs is as bad as a crash.
	alarm := time.AfterFunc(10*time.Second, cancel)
	defer alarm.Stop()
	sc := bufio.NewScanner(lines)
	for sc.Scan() {
		var s Sample
		if json.Unmarshal(sc.Bytes(), &s) != nil {
			continue
		}
		alarm.Reset(max(10*time.Second, 5*every))
		out(s)
	}
	cancel()
	_ = cmd.Wait()
}
