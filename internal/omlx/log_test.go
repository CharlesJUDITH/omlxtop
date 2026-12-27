package omlx

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const stamp = "2026-12-27 13:42:01,250 - "

func TestParseLog(t *testing.T) {
	for _, c := range []struct{ line, code, model, text string }{
		{"omlx.engine_pool - INFO - [-] - Loaded model: org/m-4bit (actual: 4.20 GB, local estimate: 4.00 GB, full model", EvLoaded, "org/m-4bit", "loaded, takes 4.20 GB"},
		{"omlx.engine_pool - INFO - [-] - Unloaded model: m, freed=4.20 GB (expected>=1 B)", EvUnload, "m", "unloaded, which freed 4.20 GB"},
		{"omlx.engine_pool - INFO - [-] - Evicting 'a' to fit 'b' under the admission soft target", EvEvict, "a", "unloaded, to make room for another model"},
		{"omlx.process_memory_enforcer - WARNING - [-] - Evicting model 'a' (pressure=hard)", EvEvict, "a", "unloaded, since oMLX is over its hard memory limit"},
		{"omlx.process_memory_enforcer - WARNING - [-] - Memory pressure level: soft -> hard (current=14.0GB, soft=12.4GB, hard=12.9GB, x", EvPressure, "", "over the hard limit: 14.0GB of 12.9GB"},
		{"omlx.process_memory_enforcer - WARNING - [-] - Metal cap (37.4GB, Apple max_recommended_working_set_size) is below the oMLX static ceiling (44.2GB); leaving", EvMetalCap, "", "macOS lets the GPU use 37.4GB, less than the 44.2GB oMLX may use"},
		{"omlx.process_memory_enforcer - WARNING - [-] - Metal cap (37.4GB, kernel (x) cap) is below the oMLX memory ceiling (44.2GB); ", EvMetalCap, "", "macOS lets the GPU use 37.4GB, less than the 44.2GB oMLX may use"},
		{"omlx.server - WARNING - [-] - POST /v1/messages → 404: Model 'gpt' not found. Available models: a", EvHTTP, "gpt", "POST /v1/messages asked for a model that isn't there"},
		{"omlx.server - WARNING - POST /v1/messages?key=s3cret -> 503: busy", EvHTTP, "", "POST /v1/messages was answered with error 503"},
		{"omlx.cache.paged_ssd_cache - ERROR - [-] - SSD cache background write failed for ab: x", EvCacheBad, "", "a write to the SSD cache failed"},
	} {
		e, ok := ParseLog(stamp+c.line, time.UTC)
		if !ok || e.Code != c.code || e.Model != c.model || e.Text != c.text {
			t.Errorf("%s\n gave %v %q %q %q", c.line, ok, e.Code, e.Model, e.Text)
		}
		if want := time.Date(2026, 12, 27, 13, 42, 1, 250e6, time.UTC); !e.At.Equal(want) {
			t.Errorf("time %v", e.At)
		}
	}
	e, _ := ParseLog(stamp+"omlx.server - INFO - [-] - Chat completion: model=org/m, 512 tokens in 9.50s (61.5 tok/s), prompt: 2048, finish_reason=length, max_tokens=512, request_max_tokens=512, stream_model_ttft=1.18s, stream_visible_ttft=1.18s", time.UTC)
	if e.Code != EvDone || e.Tokens != 512 || e.Prompt != 2048 || e.Took != 9.5 || e.TPS != 61.5 || e.TTFT != 1.18 || e.Finish != "length" {
		t.Errorf("completion: %+v", e)
	}
	e, _ = ParseLog(stamp+"omlx.server - INFO - [-] - Anthropic message: model=m, 5 tokens in 0.50s (10.0 tok/s)", time.UTC)
	if e.Code != EvDone || e.Tokens != 5 || e.Finish != "" {
		t.Errorf("short completion: %+v", e)
	}
}

// oMLX's log can quote prompts, and errors can quote anything.
func TestNoTextOfPromptsLeavesTheLog(t *testing.T) {
	const p = "my private words"
	for _, l := range []string{
		"omlx.scheduler - DEBUG - [-] - Request ab: first divergence at token 9: stored=...'" + p + "' vs prompt=...'" + p + "'",
		"omlx.scheduler - INFO - [-] - Something new: " + p,
		"omlx.scheduler - WARNING - [-] - Something new: " + p,
		"omlx.server - ERROR - [-] - Error during chat: " + p,
		"omlx.server - WARNING - [-] - POST /v1/chat/completions → 422: bad input " + p,
		"omlx.server - WARNING - [-] - POST /v1/x?q=my private words → 422: " + p,
		"omlx.scheduler - ERROR - [-] - Prefill failed for ab: " + p,
		"omlx.scheduler - ERROR - [" + p + "] - Engine loop error: " + p,
		"httpx - WARNING - [-] - " + p,
		p,
	} {
		if e, _ := ParseLog(stamp+l, time.UTC); strings.Contains(fmt.Sprintf("%+v", e), "private") {
			t.Errorf("%q gave %+v", l, e)
		}
	}
}

func warn(n int) string {
	return fmt.Sprintf("2026-12-27 13:%02d:00,000 - omlx.server - WARNING - [-] - POST /v1/n%d → 500: x\n", n, n)
}

func routes(es []Event) (out string) {
	for _, e := range es {
		out += strings.TrimPrefix(e.Route, "POST /v1/n") + " "
	}
	return out
}

func TestFollowTheLogFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "server.log")
	l := &logReader{path: path, loc: time.UTC}
	if _, err := l.readFile(); err == nil {
		t.Error("a missing file gave no error")
	}
	add := func(name, s string) {
		f, err := os.OpenFile(name, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if _, err := f.WriteString(s); err != nil {
			t.Fatal(err)
		}
	}
	want := func(w string) {
		t.Helper()
		es, err := l.readFile()
		if err != nil || routes(es) != w {
			t.Errorf("got %q, want %q (%v)", routes(es), w, err)
		}
	}
	two := warn(2)
	add(path, warn(1)+two[:50])
	want("1 ")
	add(path, two[50:])
	want("2 ")
	want("")
	// Midnight: a last line in the old file, then a new one.
	if err := os.Rename(path, path+".old"); err != nil {
		t.Fatal(err)
	}
	add(path+".old", warn(3))
	add(path, warn(4))
	want("3 4 ")
	if err := os.Truncate(path, 0); err != nil {
		t.Fatal(err)
	}
	want("")
	add(path, warn(5))
	want("5 ")
	l.close()
}

func TestFollowTheLogThroughTheServer(t *testing.T) {
	text := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprintf(w, `{"logs":%q}`, text) }))
	defer srv.Close()
	c := NewClient(Target{URL: srv.URL})
	for _, step := range []struct{ text, want string }{
		{"", ""}, {warn(1) + warn(2), "1 2 "}, {warn(1) + warn(2), ""}, {warn(2) + warn(3), "3 "},
		{warn(1) + warn(3) + "2026-12-27 13:03:30,000 - omlx.x - DEBUG - [-] - noise that is long enough\n", ""},
		{warn(3) + warn(8), "8 "}, // the last line is gone, so time decides
	} {
		text = step.text
		es, err := c.log.readServer(t.Context(), c)
		if err != nil || routes(es) != step.want {
			t.Errorf("after %q: %q, want %q (%v)", text, routes(es), step.want, err)
		}
	}
}
