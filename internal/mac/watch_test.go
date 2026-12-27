package mac

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// pretend makes a script that stands in for the sensor process.
func pretend(t *testing.T, body string) string {
	t.Helper()
	if !Supported {
		t.Skip("no sensors on this computer")
	}
	exe := filepath.Join(t.TempDir(), "sensors")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\n"+body), 0o700); err != nil {
		t.Fatal(err)
	}
	s, r, l := silence, restart, lookAgain
	t.Cleanup(func() { silence, restart, lookAgain = s, r, l })
	silence, restart, lookAgain = 5*time.Second, time.Millisecond, time.Millisecond
	return exe
}

// until watches until a reading from source comes, and gives what is missing.
func until(t *testing.T, exe, source string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	missing := "no such reading"
	Watch(ctx, exe, 100*time.Millisecond, func(s Sample) {
		if s.Source == source && ctx.Err() == nil {
			missing = strings.Join(s.Missing, "\n")
			cancel()
		}
	})
	return missing
}

func TestACrashSaysWhy(t *testing.T) {
	if got := until(t, pretend(t, "echo 'boom: no such sensor' >&2\necho more >&2\nexit 3\n"), "commands"); !strings.Contains(got, "(boom: no such sensor)") {
		t.Errorf("missing = %q", got)
	}
	if got := until(t, pretend(t, "exit 3\n"), "commands"); !strings.Contains(got, "(exit status 3)") {
		t.Errorf("missing = %q", got)
	}
}

func TestAHangIsNotTriedThreeTimes(t *testing.T) {
	exe := pretend(t, "echo x >>\"$0.count\"\nexec sleep 30\n")
	silence = time.Second
	if got := until(t, exe, "commands"); !strings.Contains(got, "gave no reading") {
		t.Errorf("missing = %q", got)
	}
	if n, _ := os.ReadFile(exe + ".count"); strings.Count(string(n), "x") != 1 {
		t.Errorf("started %d times", strings.Count(string(n), "x"))
	}
}

func TestSensorsAreTriedAgain(t *testing.T) {
	exe := pretend(t, `echo x >>"$0.count"
[ "$(wc -l <"$0.count")" -gt 3 ] || exit 1
echo '{"source":"sensors"}'
exec sleep 30
`)
	if got := until(t, exe, "sensors"); got != "" {
		t.Errorf("the sensors never came back: %q", got)
	}
}
