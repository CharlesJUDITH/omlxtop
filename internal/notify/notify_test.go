package notify

import (
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/CharlesJUDITH/omlxtop/internal/omlx"
	"github.com/CharlesJUDITH/omlxtop/internal/track"
)

func TestBell(t *testing.T) {
	var got []string
	b := &Bell{Long: time.Minute, Send: func(title, text string) { got = append(got, title+"|"+text) }}
	want := func(step string, parts ...string) {
		t.Helper()
		if len(got) != len(parts) {
			t.Fatalf("%s: %q", step, got)
		}
		for i := range parts {
			if !strings.Contains(got[i], parts[i]) {
				t.Errorf("%s: %q has no %q", step, got[i], parts[i])
			}
		}
		got = nil
	}
	now := time.Now()
	look := func(level string, stall float64) {
		now = now.Add(time.Second)
		k := track.New()
		k.Snapshot(omlx.Snapshot{At: now, Access: omlx.Full, Activity: &omlx.Activity{Pressure: omlx.Pressure{Level: level},
			Models: []omlx.Model{{ID: "x/m", Generating: []omlx.Write{{ID: "r", Tokens: 5, TPS: 1, LastActivity: &stall}}}}}}, now)
		b.Check("", k, now)
	}

	b.Done("", track.Request{Model: "x/m", Tokens: 50, Wrote: 59})
	b.Done("", track.Request{Model: "x/m", Wrote: 500}) // nothing written: given up
	want("short or empty")
	b.Done("studio", track.Request{Model: "x/m", Tokens: 1000, Waited: 10, Read: 10, Wrote: 80})
	want("long", "omlxtop: studio|m is done: 1000 tokens in 1m40s, 12.5 a second.")

	look("ok", 1)
	want("all well")
	look("hard", 1)
	look("hard", 1)
	want("over the limit", "hard memory limit")
	look("ok", 1)
	look("hard", 1)
	want("back and forth")
	look("ok", 1)
	now = now.Add(again)
	look("hard", 1)
	want("later", "hard memory limit")

	look("ok", 16)
	look("ok", 17)
	want("a stall", "m hasn't produced a token for 16 seconds")
	look("ok", 0)
	look("ok", 20)
	want("the next stall", "for 20 seconds")
}

// The same script, but giving the words back instead of showing them.
func TestWordsStayWords(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("needs a Mac")
	}
	odd := `-x" & (do shell script "echo no") & "`
	args := append([]string{}, script...)
	args[3] = strings.Replace(args[3], "display notification (item 2 of argv) with title (item 1 of argv)", "return (item 1 of argv) & \"|\" & (item 2 of argv)", 1)
	out, err := exec.Command("/usr/bin/osascript", append(args, "omlxtop", odd)...).CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "omlxtop|"+odd {
		t.Errorf("got %q, %v", out, err)
	}
}
