// omlxtop shows live what an oMLX server on a Mac is doing.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/term"

	"github.com/CharlesJUDITH/omlxtop/internal/demo"
	"github.com/CharlesJUDITH/omlxtop/internal/mac"
	"github.com/CharlesJUDITH/omlxtop/internal/omlx"
	"github.com/CharlesJUDITH/omlxtop/internal/track"
	"github.com/CharlesJUDITH/omlxtop/internal/ui"
)

// version is set when a release is built.
var version = ""

func release() string {
	if version != "" {
		return version
	}
	if i, ok := debug.ReadBuildInfo(); ok && i.Main.Version != "" && i.Main.Version != "(devel)" {
		return strings.TrimPrefix(i.Main.Version, "v")
	}
	return "dev"
}

const usage = `omlxtop shows live what oMLX is doing on this Mac.

  omlxtop              the live view
  omlxtop demo         the live view on made-up data, on any computer
  omlxtop doctor       check what can be read, and why something is missing

Options:
  --url URL            oMLX's address, if it isn't the one in oMLX's settings
  --interval 500ms     how often to ask oMLX
  --theme NAME         ember, reef, signal or paper
  --light, --dark      colors for a light or dark window, found by itself otherwise
  --fps 20             frames a second while something moves
  --once               print one picture and stop
  --json               print one line of JSON for each reading
  --count N            stop --json after N lines
  --history FILE       keep finished requests in this CSV file, and show them again next time
  --no-mac             leave out this Mac's readings, for an oMLX reached through a tunnel
  --version

The key comes from OMLXTOP_API_KEY, OMLX_API_KEY or oMLX's own settings file.
omlxtop only reads. It never loads, unloads or changes anything.
`

type options struct {
	url, theme  string
	interval    time.Duration
	light, dark bool
	fps, count  int
	once, json  bool
	demo        bool
	noMac       bool
	history     string
	showVersion bool
}

const keyInClear = "oMLX's key goes to that computer without encryption. Use https://, or an SSH tunnel together with --no-mac."

func main() {
	if len(os.Args) > 1 && os.Args[1] == mac.HelperArg {
		every := time.Second
		if len(os.Args) > 2 {
			if d, err := time.ParseDuration(os.Args[2]); err == nil && d >= 100*time.Millisecond {
				every = d
			}
		}
		// Ctrl-C in the terminal reaches this process too. The main one decides
		// when to stop, by closing the pipe.
		signal.Ignore(os.Interrupt)
		if err := mac.Helper(os.Stdin, os.Stdout, every); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if err := run(os.Args[1:], os.Stdout); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return
		}
		fmt.Fprintln(os.Stderr, "omlxtop:", err)
		os.Exit(1)
	}
}

// askColor asks the terminal for its background, and waits a moment for the answer.
type askColor struct{ dark bool }

type tooLate struct{}

func (a *askColor) Init() tea.Cmd {
	return tea.Batch(tea.RequestBackgroundColor, tea.Tick(500*time.Millisecond, func(time.Time) tea.Msg { return tooLate{} }))
}

func (a *askColor) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.BackgroundColorMsg:
		a.dark = msg.IsDark()
		return a, tea.Quit
	case tooLate, tea.KeyPressMsg:
		return a, tea.Quit
	}
	return a, nil
}

func (a *askColor) View() tea.View { return tea.NewView("") }

// darkWindow says whether the terminal is dark, and yes when it doesn't tell.
func darkWindow(ctx context.Context) bool {
	a := &askColor{dark: true}
	if term.IsTerminal(os.Stdin.Fd()) && term.IsTerminal(os.Stdout.Fd()) {
		_, _ = tea.NewProgram(a, tea.WithContext(ctx)).Run()
	}
	return a.dark
}

func run(args []string, out io.Writer) (failed error) {
	var o options
	command := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		command, args = args[0], args[1:]
	}
	f := flag.NewFlagSet("omlxtop", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	f.StringVar(&o.url, "url", "", "")
	f.StringVar(&o.theme, "theme", "ember", "")
	f.DurationVar(&o.interval, "interval", 500*time.Millisecond, "")
	f.BoolVar(&o.light, "light", false, "")
	f.BoolVar(&o.dark, "dark", false, "")
	f.IntVar(&o.fps, "fps", 20, "")
	f.IntVar(&o.count, "count", 0, "")
	f.BoolVar(&o.once, "once", false, "")
	f.BoolVar(&o.json, "json", false, "")
	f.BoolVar(&o.demo, "demo", false, "")
	f.BoolVar(&o.noMac, "no-mac", false, "")
	f.StringVar(&o.history, "history", "", "")
	f.BoolVar(&o.showVersion, "version", false, "")
	err := f.Parse(args)
	if err == nil && command == "" && f.NArg() > 0 {
		// The command may also come after options.
		command = f.Arg(0)
		err = f.Parse(f.Args()[1:])
	}
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprint(out, usage)
			return err
		}
		return fmt.Errorf("%w. See omlxtop --help", err)
	}
	if f.NArg() > 0 {
		return fmt.Errorf("%q isn't an option. See omlxtop --help", f.Arg(0))
	}
	switch command {
	case "":
	case "demo":
		o.demo = true
	case "doctor", "version":
	case "help":
		fmt.Fprint(out, usage)
		return nil
	default:
		return fmt.Errorf("%q isn't a command. See omlxtop --help", command)
	}
	if o.showVersion || command == "version" {
		fmt.Fprintf(out, "omlxtop %s, %s/%s\n", release(), runtime.GOOS, runtime.GOARCH)
		return nil
	}
	theme := ui.ThemeIndex(o.theme)
	if theme < 0 {
		return fmt.Errorf("no theme is called %q. There are %s", o.theme, strings.Join(ui.ThemeNames(), ", "))
	}
	if o.history != "" && (o.demo || o.once || command == "doctor") {
		return errors.New("--history works with the live view and --json, on real data")
	}
	o.interval = max(o.interval, 200*time.Millisecond)
	o.fps = min(max(o.fps, 1), 60)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	src, err := open(o)
	if err != nil {
		return err
	}
	defer src.close()

	if command == "doctor" {
		return doctor(ctx, src, out)
	}
	t := track.New()
	t.Every = o.interval
	if o.history != "" {
		l, old, err := track.OpenLog(o.history)
		if err != nil {
			return err
		}
		t.Done, t.OnDone = old, l.Add
		defer func() { failed = errors.Join(failed, l.Close()) }()
	}
	if src.target.KeyInClear() && (o.json || o.once) {
		fmt.Fprintln(os.Stderr, "omlxtop:", keyInClear)
	}
	if o.json {
		return stream(ctx, src, t, o, out)
	}
	s := ui.NewScreen(t)
	if src.target.KeyInClear() {
		s.Notices = append(s.Notices, track.Note{Level: track.Warn, Text: keyInClear})
	}
	s.Theme, s.Sample, s.NoMac, s.Host, s.Release = theme, o.demo, src.why, src.host, release()
	if o.light {
		s.Dark = false
	}
	if o.once {
		if !o.light && !o.dark && out == io.Writer(os.Stdout) {
			s.Dark = darkWindow(ctx)
		}
		return once(ctx, src, s, o, out)
	}
	p := tea.NewProgram(&ui.App{S: s, FPS: o.fps, Fixed: o.light || o.dark}, tea.WithContext(ctx), tea.WithFPS(o.fps))
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	src.start(ctx, o.interval, func(x omlx.Snapshot) { p.Send(ui.SnapshotMsg(x)) }, func(x mac.Sample) { p.Send(ui.SampleMsg(x)) })
	if _, err := p.Run(); err != nil && !errors.Is(err, tea.ErrProgramKilled) && !errors.Is(err, tea.ErrInterrupted) {
		return err
	}
	return nil
}

// source is where the readings come from.
type source struct {
	target omlx.Target
	client *omlx.Client
	host   string
	watch  func(ctx context.Context, out func(mac.Sample)) // nil when there is no Mac to read
	why    string                                          // why watch is nil
	close  func()
}

func open(o options) (*source, error) {
	s := &source{close: func() {}}
	if o.demo {
		sim := demo.New(time.Now(), 3)
		url, stop, err := demo.Serve(sim)
		if err != nil {
			return nil, err
		}
		s.close = stop
		// Nothing of this computer's settings or keys goes into the demo.
		none := omlx.Env{Getenv: func(string) string { return "" }, Home: filepath.Join(os.DevNull, "none")}
		if s.target, err = omlx.Discover(url, none); err != nil {
			return nil, err
		}
		s.watch = func(ctx context.Context, out func(mac.Sample)) {
			t := time.NewTicker(time.Second)
			defer t.Stop()
			for {
				out(sim.Sensors(time.Now()))
				select {
				case <-ctx.Done():
					return
				case <-t.C:
				}
			}
		}
	} else {
		var err error
		if s.target, err = omlx.Discover(o.url, omlx.SystemEnv()); err != nil {
			return nil, err
		}
		exe, err := os.Executable()
		switch {
		case !mac.Supported:
			s.why = "this isn't a Mac"
		case o.noMac:
			s.why = "left out with --no-mac"
		case !s.target.Local:
			s.why = "oMLX runs on another computer"
		case err != nil:
			s.why = "the sensor process can't be started"
		default:
			s.watch = func(ctx context.Context, out func(mac.Sample)) { mac.Watch(ctx, exe, time.Second, out) }
		}
	}
	s.client, s.host = omlx.NewClient(s.target), s.target.Hostname()
	return s, nil
}

func (s *source) start(ctx context.Context, every time.Duration, snap func(omlx.Snapshot), sample func(mac.Sample)) {
	go s.client.Run(ctx, every, snap)
	if s.watch != nil {
		go s.watch(ctx, sample)
	}
}

// once watches for a moment, then prints one picture.
func once(ctx context.Context, src *source, s *ui.Screen, o options, out io.Writer) error {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	var mu sync.Mutex
	locked := func(f func()) { mu.Lock(); defer mu.Unlock(); f() }
	src.start(ctx, o.interval,
		func(x omlx.Snapshot) { locked(func() { s.T.Snapshot(x, time.Now()) }) },
		func(x mac.Sample) { locked(func() { s.T.Sample(x, time.Now()) }) })
	t := time.NewTicker(50 * time.Millisecond)
	defer t.Stop()
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
		case <-t.C:
			locked(func() { s.Step(50 * time.Millisecond) })
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if w, h, err := term.GetSize(os.Stdout.Fd()); err == nil {
		s.W, s.H = w, max(12, h-1)
	}
	s.Now = time.Now()
	_, err := fmt.Fprintln(colorprofile.NewWriter(out, os.Environ()), s.Draw().String())
	return err
}

type line struct {
	At       time.Time      `json:"at"`
	Sample   bool           `json:"sample_data,omitempty"`
	Access   string         `json:"access"`
	Error    string         `json:"error,omitempty"`
	ReadTPS  float64        `json:"prompt_tokens_per_second"`
	WriteTPS float64        `json:"written_tokens_per_second"`
	Joules   *float64       `json:"joules_per_written_token,omitempty"`
	Whole    *bool          `json:"joules_whole_mac,omitempty"`
	Activity *omlx.Activity `json:"activity,omitempty"`
	Stats    *omlx.Stats    `json:"stats,omitempty"`
	Status   *omlx.Status   `json:"status,omitempty"`
	Mac      *mac.Sample    `json:"mac,omitempty"`
	Notes    []string       `json:"notes,omitempty"`
}

// stream prints readings as JSON, one line a second or slower.
func stream(ctx context.Context, src *source, t *track.Tracker, o options, out io.Writer) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var mu sync.Mutex
	haveMac, haveSnap := src.watch == nil, false
	src.start(ctx, o.interval,
		func(x omlx.Snapshot) { mu.Lock(); defer mu.Unlock(); t.Snapshot(x, time.Now()); haveSnap = true },
		func(x mac.Sample) { mu.Lock(); defer mu.Unlock(); t.Sample(x, time.Now()); haveMac = true })
	enc := json.NewEncoder(out)
	tick := time.NewTicker(max(o.interval, time.Second))
	defer tick.Stop()
	began := time.Now()
	for n := 0; o.count <= 0 || n < o.count; {
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
		mu.Lock()
		if !haveSnap || !haveMac && time.Since(began) < 5*time.Second {
			mu.Unlock()
			continue
		}
		now := time.Now()
		l := line{At: now, Sample: o.demo, Access: t.Snap.Access.String(), Error: t.Snap.Error, ReadTPS: t.ReadTPS, WriteTPS: t.WriteTPS}
		if t.Snap.Access == omlx.Full {
			l.Activity, l.Stats = t.Snap.Activity, t.Snap.Stats
		} else if t.Snap.Access == omlx.Basic {
			l.Status = t.Snap.Status
		}
		if j, whole, ok := t.JoulesPerToken(); ok {
			l.Joules, l.Whole = &j, &whole
		}
		if t.Mac.Source != "" {
			m := t.Mac
			l.Mac = &m
		}
		for _, x := range t.Notes(now) {
			l.Notes = append(l.Notes, x.Text)
		}
		mu.Unlock()
		// The activity inside stats is there for old servers, and is a copy.
		if l.Stats != nil {
			c := *l.Stats
			c.Activity = nil
			l.Stats = &c
		}
		if err := enc.Encode(l); err != nil {
			return nil // the reader went away
		}
		n++
	}
	return nil
}
