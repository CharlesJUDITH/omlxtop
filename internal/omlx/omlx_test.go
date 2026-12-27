package omlx

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const secret = "sk-main-key-that-must-not-leak"

func env(home string, vars map[string]string) Env {
	return Env{Getenv: func(k string) string { return vars[k] }, Home: home}
}

func settings(t *testing.T, dir, body string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestDiscover(t *testing.T) {
	with := `{"server":{"host":"127.0.0.1","port":8123},"auth":{"api_key":"` + secret + `"}}`
	cases := []struct {
		name, settings, flag string
		vars                 map[string]string
		url, keyFrom         string
		wantErr              bool
	}{
		{name: "nothing set up", url: "http://127.0.0.1:8000"},
		{name: "settings file", settings: with, url: "http://127.0.0.1:8123", keyFrom: "oMLX's settings file"},
		{name: "open to the network", settings: `{"server":{"host":"0.0.0.0","port":9000}}`, url: "http://127.0.0.1:9000"},
		{name: "two addresses", settings: `{"server":{"host":"127.0.0.1,100.64.0.9"}}`, url: "http://127.0.0.1:8000"},
		{name: "https keeps http on loopback", settings: `{"server":{"host":"100.64.0.9","port":8000},"tls":{"enabled":true}}`, url: "http://127.0.0.1:8000"},
		{name: "broken settings", settings: `{"server":`, url: "http://127.0.0.1:8000"},
		{name: "port from the environment", settings: with, vars: map[string]string{"OMLX_PORT": "8200"}, url: "http://127.0.0.1:8200", keyFrom: "oMLX's settings file"},
		{name: "a bad port", vars: map[string]string{"OMLX_PORT": "x"}, wantErr: true},
		{name: "another computer doesn't get the file's key", settings: with, flag: "http://203.0.113.5:8123", url: "http://203.0.113.5:8123"},
		{name: "another port doesn't get the file's key", settings: with, flag: "localhost:9999", url: "http://localhost:9999"},
		{name: "a key set on purpose goes anywhere", settings: with, flag: "http://203.0.113.5:8123", vars: map[string]string{"OMLXTOP_API_KEY": "k"}, url: "http://203.0.113.5:8123", keyFrom: "OMLXTOP_API_KEY"},
		{name: "own variable first", vars: map[string]string{"OMLXTOP_API_KEY": "a", "OMLX_API_KEY": "b"}, url: "http://127.0.0.1:8000", keyFrom: "OMLXTOP_API_KEY"},
		{name: "a pasted api address", flag: "http://127.0.0.1:8000/v1/", url: "http://127.0.0.1:8000"},
		{name: "a key in the address", flag: "http://me:pw@127.0.0.1:8000", wantErr: true},
		{name: "not a web address", flag: "ftp://127.0.0.1", wantErr: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			home := t.TempDir()
			if c.settings != "" {
				settings(t, filepath.Join(home, ".omlx"), c.settings)
			}
			got, err := Discover(c.flag, env(home, c.vars))
			if (err != nil) != c.wantErr {
				t.Fatalf("error = %v", err)
			}
			if err != nil {
				return
			}
			if got.URL != c.url || got.KeyFrom != c.keyFrom || got.HasKey() != (c.keyFrom != "") {
				t.Errorf("got %s with key from %q", got.URL, got.KeyFrom)
			}
		})
	}
}

func TestBasePath(t *testing.T) {
	home := t.TempDir()
	if got := BasePath(env(home, nil)); got != filepath.Join(home, ".omlx") {
		t.Errorf("default = %s", got)
	}
	note := filepath.Join(home, "Library", "Application Support", "oMLX")
	_ = os.MkdirAll(note, 0o700)
	_ = os.WriteFile(filepath.Join(note, "base-path"), []byte("~/moved\n"), 0o600)
	if got := BasePath(env(home, nil)); got != filepath.Join(home, "moved") {
		t.Errorf("moved = %s", got)
	}
	if got := BasePath(env(home, map[string]string{"OMLX_BASE_PATH": "/x"})); got != "/x" {
		t.Errorf("variable = %s", got)
	}
}

// server is an oMLX with just enough pages. want is the key it takes for admin
// pages, sub a key that opens only /api/status.
type server struct {
	want, sub  string
	noActivity bool
	health     string
	hits       map[string]int
	sawKey     map[string]bool
	raw        map[string]string
	fail       map[string]int // pages that answer with this error
}

func (s *server) start(t *testing.T) string {
	t.Helper()
	s.hits, s.sawKey = map[string]int{}, map[string]bool{}
	if s.health == "" {
		s.health = `{"status":"healthy","engine_pool":{"model_count":3,"loaded_count":1},"pid":1}`
	}
	activity := `{"models":[{"id":"b","actual_size":null,"estimated_size":7,"loading_elapsed_seconds":null,"prefilling":[{"request_id":"r1","processed":10,"total":40,"speed":5.5,"eta":5.4,"elapsed":2,"detail":null}],"generating":[{"request_id":"r2","elapsed_seconds":null,"generated_tokens":12,"tokens_per_second":30.5,"last_activity_age_seconds":0.1,"prompt_tokens":9,"max_tokens":null}]},{"id":"a","is_loading":true}],"model_memory_used":5,"model_memory_max":9,"memory_pressure":{"pressure_level":"soft"},"total_active_requests":2}`
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.hits[r.URL.Path]++
		key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if key != "" {
			s.sawKey[r.URL.Path] = true
		}
		if code, ok := s.fail[r.URL.Path]; ok {
			w.WriteHeader(code)
			return
		}
		if body, ok := s.raw[r.URL.Path]; ok {
			fmt.Fprint(w, body)
			return
		}
		admin := strings.HasPrefix(r.URL.Path, "/admin")
		switch {
		case r.URL.Path == "/health":
			fmt.Fprint(w, s.health)
		case admin && s.want != "" && key != s.want, !admin && s.want != "" && key != s.want && (s.sub == "" || key != s.sub):
			w.WriteHeader(401)
			fmt.Fprint(w, `{"detail":"Admin authentication required"}`)
		case r.URL.Path == "/admin/api/activity" && !s.noActivity:
			fmt.Fprintf(w, `{"active_models":%s}`, activity)
		case r.URL.Path == "/admin/api/stats":
			fmt.Fprintf(w, `{"total_requests":4,"avg_generation_tps":31.5,"runtime_cache":{"hot_cache_max_bytes":8},"active_models":%s}`, activity)
		case r.URL.Path == "/api/status":
			fmt.Fprint(w, `{"version":"0.8.9","loaded_models":["b"],"active_requests":1,"model_memory_max":null}`)
		case r.URL.Path == "/v1/models/status":
			fmt.Fprint(w, `{"models":[{"id":"b","loaded":true,"max_context_window":null,"model_context_length":4096}]}`)
		default:
			w.WriteHeader(404)
		}
	})
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv.URL
}

func client(t *testing.T, url, key string) *Client {
	t.Helper()
	target, err := Discover(url, env(t.TempDir(), map[string]string{"OMLXTOP_API_KEY": key}))
	if err != nil {
		t.Fatal(err)
	}
	return NewClient(target)
}

func TestFullView(t *testing.T) {
	s := &server{want: secret}
	c := client(t, s.start(t), secret)
	got := c.Poll(context.Background())
	if got.Access != Full || got.Error != "" {
		t.Fatalf("access %v, error %q", got.Access, got.Error)
	}
	a := got.Activity
	if len(a.Models) != 2 || a.Models[0].ID != "a" || !a.Models[0].Loading || a.Pressure.Level != "soft" {
		t.Errorf("models = %+v", a.Models)
	}
	b := a.Models[1]
	if b.Size() != 7 || b.Prefilling[0].Speed != 5.5 || *b.Prefilling[0].ETA != 5.4 || b.Generating[0].Tokens != 12 || b.Generating[0].Elapsed != nil {
		t.Errorf("model b = %+v", b)
	}
	if got.Status.Version != "0.8.9" || got.Stats.Requests != 4 || got.Stats.Cache.HotMax != 8 || got.PerModel["b"].AvgOutputTPS != 31.5 || got.Models[0].ContextLength != 4096 {
		t.Errorf("slow pages = %+v", got)
	}
	if s.sawKey["/health"] {
		t.Error("the key went to /health, before it was clear that this is oMLX")
	}
	// The next poll is due for the live page only.
	before := s.hits["/admin/api/stats"]
	c.Poll(context.Background())
	if s.hits["/admin/api/activity"] != 2 || s.hits["/admin/api/stats"] != before {
		t.Errorf("hits = %v", s.hits)
	}
}

func TestOlderServerWithoutActivity(t *testing.T) {
	s := &server{noActivity: true}
	got := client(t, s.start(t), "").Poll(context.Background())
	if got.Access != Full || got.Activity == nil || got.Activity.Active != 2 {
		t.Fatalf("access %v, activity %+v, error %q", got.Access, got.Activity, got.Error)
	}
}

func TestSubKeyGivesTheBasicView(t *testing.T) {
	s := &server{want: secret, sub: "sub"}
	c := client(t, s.start(t), "sub")
	got := c.Poll(context.Background())
	if got.Access != Basic || got.Status.Active != 1 || got.Activity != nil {
		t.Fatalf("got %+v", got)
	}
	if !strings.Contains(got.Hint, "main API key") {
		t.Errorf("hint = %q", got.Hint)
	}
}

func TestWrongKeyIsNotSentAgainAtOnce(t *testing.T) {
	s := &server{want: secret}
	c := client(t, s.start(t), "wrong-key-123")
	now := time.Now()
	c.Clock(func() time.Time { return now })
	for range 20 {
		if got := c.Poll(context.Background()); got.Access != Health || strings.Contains(got.Error+got.Hint, "wrong-key-123") {
			t.Fatalf("got %+v", got)
		}
		now = now.Add(time.Second)
	}
	if n := s.hits["/admin/api/activity"] + s.hits["/api/status"]; n != 2 {
		t.Errorf("the wrong key was sent %d times in 20 seconds", n)
	}
	now = now.Add(time.Minute)
	c.Poll(context.Background())
	if s.hits["/admin/api/activity"] != 2 {
		t.Error("the key was never tried again")
	}
}

func TestNoKeyAsksForOne(t *testing.T) {
	s := &server{want: secret}
	got := client(t, s.start(t), "").Poll(context.Background())
	if got.Access != Health || !strings.Contains(got.Hint, "OMLXTOP_API_KEY") {
		t.Fatalf("got %+v", got)
	}
}

func TestOtherServersNeverGetTheKey(t *testing.T) {
	other := &server{raw: map[string]string{"/health": `{"status":"ok"}`}}
	c := client(t, other.start(t), secret)
	for range 3 {
		if got := c.Poll(context.Background()); got.Access != Down || !strings.Contains(got.Error, "isn't oMLX") {
			t.Fatalf("got %+v", got)
		}
	}
	if len(other.sawKey) > 0 {
		t.Errorf("the key was sent to %v", other.sawKey)
	}
}

func TestRedirectsAreNotFollowed(t *testing.T) {
	thief := &server{}
	thiefURL := thief.start(t)
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"status":"healthy","engine_pool":{}}`)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, thiefURL+r.URL.Path, 307) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	client(t, srv.URL, secret).Poll(context.Background())
	if len(thief.hits) > 0 {
		t.Errorf("followed a redirect: %v", thief.hits)
	}
}

func TestOneOddFieldDoesNotBlankTheScreen(t *testing.T) {
	s := &server{raw: map[string]string{"/admin/api/activity": `{"active_models":{"model_memory_used":"lots","models":[{"id":"a","active_requests":1.5,"generating":[{"request_id":"r","tokens_per_second":9}]}]}}`}}
	got := client(t, s.start(t), "").Poll(context.Background())
	if got.Access != Full || got.Activity.Models[0].Generating[0].TPS != 9 {
		t.Fatalf("got %+v", got)
	}
}

func TestDownAndBack(t *testing.T) {
	c := client(t, "http://127.0.0.1:1", "")
	got := c.Poll(context.Background())
	if got.Access != Down || got.Error != "nothing is listening there" || got.Hint == "" {
		t.Fatalf("got %+v", got)
	}
	s := &server{}
	c.URL = s.start(t)
	if got = c.Poll(context.Background()); got.Access != Full || got.Error != "" || got.Hint != "" {
		t.Fatalf("after coming back: %+v", got)
	}
}

func TestLoadingServer(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(503)
		fmt.Fprint(w, `{"status":"loading","engine_pool":{"model_count":1}}`)
	})
	mux.HandleFunc("/admin/api/activity", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"active_models":{"models":[{"id":"a","is_loading":true}]}}`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	if got := client(t, srv.URL, "").Poll(context.Background()); got.Access != Full || !got.Activity.Models[0].Loading {
		t.Fatalf("got %+v", got)
	}
}

func TestSlowPagesDoNotHoldUpTheLiveOne(t *testing.T) {
	var live atomic.Int32
	stuck := make(chan struct{})
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"status":"healthy","engine_pool":{}}`)
	})
	mux.HandleFunc("/admin/api/activity", func(w http.ResponseWriter, _ *http.Request) {
		live.Add(1)
		fmt.Fprint(w, `{"active_models":{"models":[{"id":"a"}]}}`)
	})
	mux.HandleFunc("/admin/api/stats", func(w http.ResponseWriter, _ *http.Request) {
		<-stuck
		fmt.Fprint(w, `{"total_requests":4}`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	release := sync.OnceFunc(func() { close(stuck) })
	defer release()
	pictures, haveStats := 0, false
	client(t, srv.URL, "").Run(ctx, 10*time.Millisecond, func(s Snapshot) {
		if pictures++; pictures == 10 {
			if s.Stats != nil {
				t.Error("the stats came from nowhere")
			}
			release()
		}
		if s.Stats != nil && s.Stats.Requests == 4 {
			haveStats = true
			cancel()
		}
	})
	if live.Load() < 10 || !haveStats {
		t.Errorf("%d live readings, stats arrived: %v", live.Load(), haveStats)
	}
}

func TestAFailingPageIsNotAStoppedServer(t *testing.T) {
	s := &server{fail: map[string]int{"/admin/api/activity": 500}}
	c := client(t, s.start(t), "")
	for range 2 {
		got := c.Poll(context.Background())
		if got.Access != Down || !got.Failing || !strings.Contains(got.Error, "500") || strings.Contains(got.Hint, "Start oMLX") {
			t.Fatalf("got %+v", got)
		}
	}
	s.fail = nil
	if got := c.Poll(context.Background()); got.Access != Full || got.Failing || got.Error != "" {
		t.Fatalf("after coming back: %+v", got)
	}
	// Now /health fails as well, so this one is really down.
	s.fail = map[string]int{"/admin/api/activity": 500, "/health": 500}
	if got := c.Poll(context.Background()); got.Access != Down || got.Failing {
		t.Fatalf("got %+v", got)
	}
}

func TestActivityIsLookedForAgain(t *testing.T) {
	s := &server{noActivity: true}
	c := client(t, s.start(t), "")
	now := time.Now()
	c.Clock(func() time.Time { return now })
	c.Poll(context.Background())
	now = now.Add(10 * time.Second)
	c.Poll(context.Background())
	if n := s.hits["/admin/api/activity"]; n != 1 {
		t.Fatalf("a missing page was asked for %d times in 10 seconds", n)
	}
	s.noActivity = false // oMLX was updated
	for range 2 {
		now = now.Add(time.Minute)
		if got := c.Poll(context.Background()); got.Access != Full {
			t.Fatalf("got %+v", got)
		}
	}
	if n := s.hits["/admin/api/activity"]; n != 3 {
		t.Errorf("the page was asked for %d times, want 3", n)
	}
}

func TestSettingsProblems(t *testing.T) {
	cases := []struct{ name, body, want, keyFrom string }{
		{"fine", `{"auth":{"api_key":"` + secret + `"}}`, "", "oMLX's settings file"},
		{"cut off", "{\n\"auth\":{\"api_key\":\"" + secret + "\"", "isn't valid JSON, from line 2", ""},
		{"one odd value", `{"server":{"port":"x8000"},"auth":{"api_key":"` + secret + `"}}`, "wrong kind for server.port", "oMLX's settings file"},
		{"a number as the key", `{"auth":{"api_key":987654321}}`, "wrong kind for auth.api_key", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			home := t.TempDir()
			settings(t, filepath.Join(home, ".omlx"), c.body)
			got, err := Discover("", env(home, nil))
			if err != nil {
				t.Fatal(err)
			}
			if (got.Problem == "") != (c.want == "") || !strings.Contains(got.Problem, c.want) || got.KeyFrom != c.keyFrom {
				t.Errorf("problem %q, key from %q", got.Problem, got.KeyFrom)
			}
			if strings.Contains(got.Problem, secret) || strings.Contains(got.Problem, "987654321") || strings.Contains(got.Problem, home) {
				t.Errorf("says too much: %q", got.Problem)
			}
		})
	}
	// The person hears of it when the key is what's missing.
	home := t.TempDir()
	settings(t, filepath.Join(home, ".omlx"), `{"auth":`)
	target, err := Discover((&server{want: secret}).start(t), env(home, nil))
	if err != nil {
		t.Fatal(err)
	}
	if got := NewClient(target).Poll(context.Background()); !strings.Contains(got.Hint, "isn't valid JSON") || !strings.Contains(got.Hint, "OMLXTOP_API_KEY") {
		t.Errorf("hint = %q", got.Hint)
	}
}

func TestKeyInClear(t *testing.T) {
	for url, want := range map[string]bool{"http://203.0.113.5:8000": true, "https://203.0.113.5": false, "http://127.0.0.1:8000": false, "http://localhost:1": false} {
		target, err := Discover(url, env(t.TempDir(), map[string]string{"OMLXTOP_API_KEY": "k"}))
		if err != nil || target.KeyInClear() != want {
			t.Errorf("%s: %v, %v", url, target.KeyInClear(), err)
		}
	}
	if target, _ := Discover("http://203.0.113.5:8000", env(t.TempDir(), nil)); target.KeyInClear() {
		t.Error("there is no key to send")
	}
}

func TestSnapshotNeverHoldsTheKey(t *testing.T) {
	s := &server{want: secret}
	raw, err := json.Marshal(client(t, s.start(t), secret).Poll(context.Background()))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), secret) {
		t.Error("the key is in the snapshot")
	}
}
