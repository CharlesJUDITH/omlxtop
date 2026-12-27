package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CharlesJUDITH/omlxtop/internal/demo"
	"github.com/CharlesJUDITH/omlxtop/internal/mac"
	"github.com/CharlesJUDITH/omlxtop/internal/track"
	"github.com/CharlesJUDITH/omlxtop/internal/ui"
)

const secret = "sk-test-key-that-must-not-show"

// TestMain lets this test program be the sensor process too. On a Mac, omlxtop
// starts its own executable for that, which here is the test program. Without
// this, each start would run all tests again, and those would start more.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == mac.HelperArg {
		main()
		return
	}
	os.Exit(m.Run())
}

func pretendServer(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(demo.New(time.Now(), 3).Handler(time.Now, secret))
	t.Cleanup(srv.Close)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("OMLX_BASE_PATH", "")
	t.Setenv("OMLX_API_KEY", "")
	t.Setenv("OMLXTOP_API_KEY", secret)
	return srv.URL
}

func TestJSON(t *testing.T) {
	url := pretendServer(t)
	var out bytes.Buffer
	if err := run([]string{"--json", "--count", "2", "--url", url}, &out); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("%d lines", len(lines))
	}
	var l map[string]any
	if err := json.Unmarshal([]byte(lines[1]), &l); err != nil {
		t.Fatal(err)
	}
	if l["access"] != "full" || l["activity"] == nil || l["stats"] == nil || l["sample_data"] != nil {
		t.Errorf("line = %s", lines[1])
	}
	if strings.Contains(out.String(), secret) {
		t.Error("the key is in the output")
	}
}

func TestOnceAndDoctorKeepTheKeyOut(t *testing.T) {
	url := pretendServer(t)
	for _, args := range [][]string{{"--once", "--url", url}, {"doctor", "--url", url}} {
		var out bytes.Buffer
		if err := run(args, &out); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(out.String(), secret) {
			t.Errorf("%v shows the key", args)
		}
		if args[0] == "doctor" && (!strings.Contains(out.String(), "live view              open") || strings.Contains(out.String(), "Qwen")) {
			t.Errorf("doctor says:\n%s", out.String())
		}
	}
}

func TestDemoIgnoresTheRealSettings(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("OMLXTOP_API_KEY", secret)
	if err := os.MkdirAll(filepath.Join(home, ".omlx"), 0o700); err != nil {
		t.Fatal(err)
	}
	src, err := open(options{demo: true})
	if err != nil {
		t.Fatal(err)
	}
	defer src.close()
	if src.target.HasKey() {
		t.Error("the demo picked up a real key")
	}
	var out bytes.Buffer
	if err := run([]string{"demo", "--json", "--count", "1"}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"sample_data":true`) || !strings.Contains(out.String(), `"source":"sample data"`) {
		t.Error("the demo's JSON doesn't say that it is made up")
	}
}

func TestOptionsBeforeTheCommand(t *testing.T) {
	var out bytes.Buffer
	if err := run([]string{"--theme", "reef", "version"}, &out); err != nil || !strings.HasPrefix(out.String(), "omlxtop ") {
		t.Errorf("%q, %v", out.String(), err)
	}
	if err := run([]string{"--theme", "reef", "nope"}, &out); err == nil || !strings.Contains(err.Error(), "isn't a command") {
		t.Errorf("error = %v", err)
	}
}

func TestHistoryAndNoMac(t *testing.T) {
	url := pretendServer(t)
	path := filepath.Join(t.TempDir(), "history.csv")
	var out bytes.Buffer
	if err := run([]string{"--json", "--count", "1", "--no-mac", "--history", path, "--url", url}, &out); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), `"mac":`) {
		t.Error("--no-mac still reads the Mac")
	}
	if raw, err := os.ReadFile(path); err != nil || !strings.HasPrefix(string(raw), "ended,model,") {
		t.Errorf("the history file holds %q, %v", raw, err)
	}
}

func TestSeveralServers(t *testing.T) {
	one, two := pretendServer(t), ""
	srv := httptest.NewServer(demo.New(time.Now(), 4).Handler(time.Now, "another-key"))
	t.Cleanup(srv.Close)
	two = srv.URL
	t.Setenv("OMLXTOP_API_KEY_2", "another-key")
	var out bytes.Buffer
	if err := run([]string{"--json", "--count", "4", "--no-mac", "--url", "desk=" + one, "--url", "studio=" + two}, &out); err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, raw := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		var l struct{ Server, Access string }
		if err := json.Unmarshal([]byte(raw), &l); err != nil {
			t.Fatal(err)
		}
		got[l.Server+" "+l.Access]++
	}
	if got["desk full"] == 0 || got["studio full"] == 0 || len(got) != 2 {
		t.Errorf("lines = %v", got)
	}
}

// lines hands over what is written, line by line.
type lines chan string

func (l lines) Write(p []byte) (int, error) { l <- string(p); return len(p), nil }

func TestServe(t *testing.T) {
	url := pretendServer(t)
	srcs, err := openAll(options{urls: []string{"desk=" + url}, noMac: true})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f := collect(ctx, srcs, []*ui.Server{{Name: srcs[0].name, T: track.New()}}, 200*time.Millisecond, func(int) {})
	said, ended := make(lines, 1), make(chan error, 1)
	go func() { ended <- f.serve(ctx, options{listen: "127.0.0.1:0"}, said) }()
	at := strings.TrimSpace(strings.TrimPrefix(<-said, "omlxtop serves "))
	body := ""
	for range 50 {
		res, err := http.Get(at)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if body = string(raw); strings.Contains(body, `omlxtop_requests_total{server="desk"}`) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !strings.Contains(body, `omlxtop_up{server="desk"} 1`) || !strings.Contains(body, "omlxtop_requests_total") || strings.Contains(body, secret) {
		t.Errorf("metrics:\n%s", body)
	}
	cancel()
	select {
	case err := <-ended:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(5 * time.Second):
		t.Error("serve doesn't stop")
	}
}

func TestBadCommandLines(t *testing.T) {
	for _, args := range [][]string{{"nope"}, {"serve", "--json"}, {"demo", "--url", "x"}, {"--url", "http://127.0.0.1:1", "--url", "http://127.0.0.1:1"}, {"demo", "--history", "x.csv"}, {"--once", "--history", "x.csv"}, {"--nope"}, {"--theme", "nope"}, {"--url", "ftp://x"}, {"demo", "extra"}} {
		if err := run(args, &bytes.Buffer{}); err == nil {
			t.Errorf("%v was accepted", args)
		}
	}
	var out bytes.Buffer
	if err := run([]string{"--version"}, &out); err != nil || !strings.HasPrefix(out.String(), "omlxtop ") {
		t.Errorf("version: %q %v", out.String(), err)
	}
}
