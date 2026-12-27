package prom

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/CharlesJUDITH/omlxtop/internal/mac"
	"github.com/CharlesJUDITH/omlxtop/internal/omlx"
	"github.com/CharlesJUDITH/omlxtop/internal/track"
)

var line = regexp.MustCompile(`^[a-z_]+(\{[a-z]+="([^"\\\n]|\\["\\n])*"(,[a-z]+="([^"\\\n]|\\["\\n])*")*\})? [0-9.e+-]+$`)

func TestPage(t *testing.T) {
	now := time.Now()
	busy := 50.0
	a, b := track.New(), track.New()
	a.Snapshot(omlx.Snapshot{At: now, Access: omlx.Full, Stats: &omlx.Stats{Requests: 7}, Activity: &omlx.Activity{MemUsed: 5,
		Models: []omlx.Model{{ID: "odd\"\\\nname", ActualSize: 9, Generating: []omlx.Write{{ID: "r", Tokens: 9, TPS: 12.5}}}}}}, now)
	a.Sample(mac.Sample{Source: "sensors", GPUPercent: &busy}, now)
	write := func(at time.Time) string {
		var out strings.Builder
		if err := Write(&out, []Server{{"one", a}, {"two", b}}, false, at); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	got := write(now)
	for _, want := range []string{`omlxtop_up{server="one"} 1`, `omlxtop_up{server="two"} 0`, `omlxtop_tokens_per_second{server="one",direction="write"} 12.5`,
		`omlxtop_requests{server="one",phase="writing"} 1`, `omlxtop_requests{server="one",phase="waiting"} 0`, `omlxtop_requests_total{server="one"} 7`,
		`omlxtop_model_memory_bytes{server="one",model="odd\"\\\nname"} 9`, `omlxtop_busy_ratio{server="one",part="gpu"} 0.5`} {
		if !strings.Contains(got, want+"\n") {
			t.Errorf("no %s in:\n%s", want, got)
		}
	}
	for _, not := range []string{"power_watts", `requests{server="two"`, "sample_data"} {
		if strings.Contains(got, not) {
			t.Errorf("%s has no reading, but shows", not)
		}
	}
	// Each name once under its own heading, as the format asks.
	last, seen := "", map[string]bool{}
	for _, l := range strings.Split(strings.TrimSpace(got), "\n") {
		if strings.HasPrefix(l, "# HELP ") {
			if last = strings.Fields(l)[2]; seen[last] {
				t.Errorf("%s comes twice", last)
			}
			seen[last] = true
		} else if !strings.HasPrefix(l, "# TYPE "+last+" ") && (!line.MatchString(l) || !strings.HasPrefix(l, last)) {
			t.Errorf("odd line %q", l)
		}
	}
	if strings.Contains(write(now.Add(time.Minute)), "busy_ratio") {
		t.Error("an old reading of the Mac still shows")
	}
}
