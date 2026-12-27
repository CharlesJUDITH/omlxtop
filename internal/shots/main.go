// shots draws the screen on sample data and writes each frame as JSON, for
// scripts/pictures.py to turn into the pictures in docs.
//
//	go run ./internal/shots -w 124 -h 38 -view 1 -frames 1
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"time"

	"github.com/CharlesJUDITH/omlxtop/internal/demo"
	"github.com/CharlesJUDITH/omlxtop/internal/omlx"
	"github.com/CharlesJUDITH/omlxtop/internal/track"
	"github.com/CharlesJUDITH/omlxtop/internal/ui"
)

func main() {
	w := flag.Int("w", 124, "columns")
	h := flag.Int("h", 38, "rows")
	view := flag.Int("view", 1, "page")
	frames := flag.Int("frames", 1, "how many")
	fps := flag.Int("fps", 20, "frames a second")
	theme := flag.String("theme", "ember", "colors")
	light := flag.Bool("light", false, "light window")
	warm := flag.Duration("warm", 150*time.Second, "sample time before the first frame")
	seed := flag.Uint64("seed", 3, "which sample")
	help := flag.Bool("help-page", false, "with the help window open")
	open := flag.Bool("open", false, "with the first request of the page open")
	flag.Parse()

	// Time is pretend too, so that a minute of history takes no minute to make.
	clock := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	sim := demo.New(clock, *seed)
	srv := httptest.NewServer(sim.Handler(func() time.Time { return clock }, ""))
	defer srv.Close()
	target, err := omlx.Discover(srv.URL, omlx.Env{Getenv: func(string) string { return "" }, Home: os.DevNull})
	if err != nil {
		panic(err)
	}
	client := omlx.NewClient(target)
	client.Clock(func() time.Time { return clock })
	s := ui.NewScreen(track.New())
	s.W, s.H, s.View, s.Sample, s.Dark, s.Help = *w, *h, ui.View(*view-1), true, !*light, *help
	s.Theme = ui.ThemeIndex(*theme)
	ctx := (&http.Request{}).Context()

	dt := time.Second / time.Duration(*fps)
	enc := json.NewEncoder(os.Stdout)
	poll, sense := clock, clock
	total := int(*warm/dt) + *frames
	for i := range total {
		clock = clock.Add(dt)
		if !clock.Before(poll) {
			s.T.Snapshot(client.Poll(ctx), clock)
			poll = clock.Add(500 * time.Millisecond)
		}
		if !clock.Before(sense) {
			s.T.Sample(sim.Sensors(clock), clock)
			sense = clock.Add(time.Second)
		}
		s.Now = clock
		s.Step(dt)
		if i >= total-*frames {
			if *open && !s.Detail {
				s.Open()
			}
			if err := enc.Encode(s.Draw().Cells()); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
		}
	}
}
