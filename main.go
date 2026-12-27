// omlxtop shows live what an oMLX server on a Mac is doing.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/term"

	"github.com/CharlesJUDITH/omlxtop/internal/mac"
	"github.com/CharlesJUDITH/omlxtop/internal/notify"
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
  omlxtop serve        no screen, but numbers for Prometheus at /metrics

Options:
  --url URL            oMLX's address, if it isn't the one in oMLX's settings. Give it
                       again for more servers, with names: --url studio=http://...
  --interval 500ms     how often to ask oMLX
  --theme NAME         ember, reef, signal or paper
  --light, --dark      colors for a light or dark window, found by itself otherwise
  --fps 20             frames a second while something moves
  --once               print one picture and stop
  --json               print one line of JSON for each reading
  --count N            stop --json after N lines
  --history FILE       keep finished requests in this CSV file, and show them again next time
  --notify             tell you when a long request ends, one stalls, or memory runs out
  --notify-after 1m    how long a request has to take for that
  --listen ADDRESS     where serve answers, 127.0.0.1:9464 unless you say otherwise
  --no-mac             leave out this Mac's readings, for an oMLX reached through a tunnel
  --version

The key comes from OMLXTOP_API_KEY, OMLX_API_KEY or oMLX's own settings file.
With several servers, OMLXTOP_API_KEY_1 is for the first --url, and so on.
omlxtop only reads. It never loads, unloads or changes anything.
`

type options struct {
	urls        []string
	url, name   string // of one server
	many        bool   // one of several, the nth
	nth         int
	theme       string
	listen      string
	notify      bool
	notifyAfter time.Duration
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
	f.Func("url", "", func(u string) error { o.urls = append(o.urls, u); return nil })
	f.StringVar(&o.listen, "listen", "127.0.0.1:9464", "")
	f.BoolVar(&o.notify, "notify", false, "")
	f.DurationVar(&o.notifyAfter, "notify-after", time.Minute, "")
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
	case "doctor", "version", "serve":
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
		return errors.New("--history works with the live view, --json and serve, on real data")
	}
	if o.demo && len(o.urls) > 0 {
		return errors.New("the demo has a server of its own, so it takes no --url")
	}
	if command == "serve" && (o.json || o.once) {
		return errors.New("serve takes neither --json nor --once")
	}
	o.interval = max(o.interval, 200*time.Millisecond)
	o.fps = min(max(o.fps, 1), 60)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	srcs, err := openAll(o)
	if err != nil {
		return err
	}
	for _, src := range srcs {
		defer src.close()
	}
	if command == "doctor" {
		return doctor(ctx, srcs, out)
	}

	var log *track.Log
	var old []track.Request
	if o.history != "" {
		if log, old, err = track.OpenLog(o.history); err != nil {
			return err
		}
		defer func() { failed = errors.Join(failed, log.Close()) }()
	}
	var bell *notify.Bell
	if o.notify {
		if bell, err = notify.New(o.notifyAfter); err != nil {
			return err
		}
	}
	var servers []*ui.Server
	label := func(i int) string { // for messages, which need no name when there is one server
		if len(srcs) == 1 {
			return ""
		}
		return srcs[i].name
	}
	for i, src := range srcs {
		t := track.New()
		t.Every = o.interval
		// Lines from before there were names belong to the first server, and so
		// does everything when there is only one.
		t.Restore(slices.DeleteFunc(slices.Clone(old), func(r track.Request) bool {
			return len(srcs) > 1 && r.Server != src.name && (r.Server != "" || i > 0)
		}))
		t.OnDone = func(r track.Request) {
			if log != nil {
				r.Server = src.name
				log.Add(r)
			}
			if bell != nil {
				bell.Done(label(i), r)
			}
		}
		sv := &ui.Server{Name: src.name, T: t, NoMac: src.why, Host: src.host}
		if src.target.KeyInClear() {
			sv.Notices = append(sv.Notices, track.Note{Level: track.Warn, Text: keyInClear})
			if o.json || o.once || command == "serve" {
				fmt.Fprintf(os.Stderr, "omlxtop: %s: %s\n", src.name, keyInClear)
			}
		}
		servers = append(servers, sv)
	}
	// The last requests may still wait for their line in oMLX's log. This runs
	// when nothing adds to the trackers anymore, and before the history closes.
	defer func() {
		for _, sv := range servers {
			sv.T.Flush(time.Now())
		}
	}()
	after := func(i int) {
		if bell != nil {
			bell.Check(label(i), servers[i].T, time.Now())
		}
	}
	if o.json || command == "serve" {
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		f := collect(ctx, srcs, servers, o.interval, after)
		// Nothing may be added to the history once it's closed.
		defer f.mu.Lock()
		if command == "serve" {
			return f.serve(ctx, o, out)
		}
		return f.stream(ctx, o, out)
	}

	s := ui.NewScreen(servers[0].T)
	s.Watch(servers...)
	s.Theme, s.Sample, s.Release, s.Kept = theme, o.demo, release(), log != nil
	if o.light {
		s.Dark = false
	}
	if o.once {
		if !o.light && !o.dark && out == io.Writer(os.Stdout) {
			s.Dark = darkWindow(ctx)
		}
		if len(servers) > 1 {
			s.View = ui.Servers
		}
		return once(ctx, srcs, s, o, out)
	}
	p := tea.NewProgram(&ui.App{S: s, FPS: o.fps, Fixed: o.light || o.dark, After: after}, tea.WithContext(ctx), tea.WithFPS(o.fps))
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	for i, src := range srcs {
		src.start(ctx, o.interval,
			func(x omlx.Snapshot) { p.Send(ui.FromMsg{Server: i, Msg: ui.SnapshotMsg(x)}) },
			func(x mac.Sample) { p.Send(ui.FromMsg{Server: i, Msg: ui.SampleMsg(x)}) })
	}
	if _, err := p.Run(); err != nil && !errors.Is(err, tea.ErrProgramKilled) && !errors.Is(err, tea.ErrInterrupted) {
		return err
	}
	return nil
}

// once watches for a moment, then prints one picture.
func once(ctx context.Context, srcs []*source, s *ui.Screen, o options, out io.Writer) error {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	f := collect(ctx, srcs, s.Servers, o.interval, func(int) {})
	t := time.NewTicker(50 * time.Millisecond)
	defer t.Stop()
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
		case <-t.C:
			f.mu.Lock()
			s.Step(50 * time.Millisecond)
			f.mu.Unlock()
		}
	}
	f.mu.Lock() // for good: nothing may be added to the history once it's closed
	if w, h, err := term.GetSize(os.Stdout.Fd()); err == nil {
		s.W, s.H = w, max(12, h-1)
	}
	s.Now = time.Now()
	_, err := fmt.Fprintln(colorprofile.NewWriter(out, os.Environ()), s.Draw().String())
	return err
}
