package omlx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Severity is how bad an event is.
type Severity int

const (
	Normal Severity = iota
	Caution
	Severe
)

// Event is one thing oMLX's log tells of.
//
// At debug level the log holds pieces of prompts. So no line is ever kept or
// shown as it is. A line of a known form gives an Event, made of the numbers and
// names picked out of it, and of words that are omlxtop's own. For a warning of
// an unknown form there is only a word that it's there. The rest is dropped.
type Event struct {
	At    time.Time
	Code  string // what kind it is, one of the Ev constants
	Sev   Severity
	Model string
	Text  string

	// Only for EvDone. Zero means the log doesn't say.
	Tokens, Prompt int
	Took, TPS      float64
	TTFT           float64
	Finish         string

	Route  string // only for EvHTTP: method and path
	Status int
}

// The kinds of events.
const (
	EvStart    = "start"
	EvLoad     = "load"
	EvLoaded   = "loaded"
	EvLoadFail = "load failed"
	EvUnload   = "unload"
	EvEvict    = "evict"
	EvDone     = "request"
	EvPressure = "memory"
	EvAbort    = "abort"
	EvRequeue  = "requeue"
	EvGuard    = "refused"
	EvStall    = "stall"
	EvThrottle = "throttle"
	EvMetalCap = "metal cap"
	EvCache    = "cache"
	EvCacheBad = "cache error"
	EvDiskSlow = "slow disk"
	EvDiskFull = "disk full"
	EvHTTP     = "refusal"
	EvFail     = "error"
	EvOther    = "other"
)

type rule struct {
	prefix string // checked first, since it's much faster
	form   *regexp.Regexp
	make   func(m []string, e *Event)
}

const (
	reSize  = `([\d.]+ ?[KMGT]?B)`
	reModel = `'([^']{1,200})'`
)

// say makes a rule whose text has the captured parts filled in. The model, when
// there is one, is the first of them.
func say(prefix, rest, code string, sev Severity, model bool, text string) rule {
	return rule{prefix, regexp.MustCompile(`^` + regexp.QuoteMeta(prefix) + rest), func(m []string, e *Event) {
		e.Code, e.Sev = code, sev
		m = m[1:]
		if model {
			e.Model, m = m[0], m[1:]
		}
		args := make([]any, len(m))
		for i, v := range m {
			args[i] = v
		}
		e.Text = fmt.Sprintf(text, args...)
	}}
}

// skip is for lines that repeat what another line says.
func skip(prefix string) rule { return rule{prefix: prefix} }

func done(prefix string) rule {
	return rule{prefix, regexp.MustCompile(`^` + prefix + `model=([^,]{1,200}), (\d+) tokens in ([\d.]+)s \(([\d.]+) tok/s[^)]*\)(?:, prompt: (\d+))?(?:, finish_reason=(\w+))?`),
		func(m []string, e *Event) {
			e.Code, e.Model = EvDone, m[1]
			e.Tokens, _ = strconv.Atoi(m[2])
			e.Took, _ = strconv.ParseFloat(m[3], 64)
			e.TPS, _ = strconv.ParseFloat(m[4], 64)
			e.Prompt, _ = strconv.Atoi(m[5])
			if e.Finish = m[6]; e.Finish == "None" {
				e.Finish = ""
			}
			e.Text = fmt.Sprintf("wrote %s tokens at %s tok/s, in %ss", m[2], m[4], m[3])
			if e.Finish == "length" {
				e.Text += ", cut at its limit"
			}
		}}
}

var ttft = regexp.MustCompile(`, stream_model_ttft=([\d.]+)s`)

// rules follow the messages in the source of oMLX 0.8.9 and 0.8.10.dev1.
var rules = []rule{
	done("Chat completion: "), done("Completion: "), done("Anthropic message: "), done("Responses API: "),
	say("Embedding: ", `model=([^,]{1,200}), (\d+) inputs, .*? in ([\d.]+)s$`, "request", Normal, true, "embedded %s inputs in %ss"),
	say("Rerank: ", `model=([^,]{1,200}), (\d+) docs, .*? in ([\d.]+)s$`, "request", Normal, true, "ranked %s documents in %ss"),

	say("Process memory enforcer started", ` \(tier=\w+, ceiling=`+reSize, EvStart, Normal, false, "oMLX started, with %s for models"),
	say("Loading model as LM", ` \(force_lm=True\): (\S.{0,199})$`, EvLoad, Normal, true, "starts to load"),
	say("Loading model: ", `(\S.{0,199})$`, EvLoad, Normal, true, "starts to load"),
	say("Loaded model: ", `(.{1,200}?) \(actual: `+reSize, EvLoaded, Normal, true, "loaded, takes %s"),
	say("Failed to preload pinned model ", `([^:]{1,200}):`, EvLoadFail, Severe, true, "couldn't be loaded"),
	say("Model load aborted by memory enforcer: ", `(\S.{0,199})$`, EvLoadFail, Severe, true, "loading stopped, there isn't enough memory"),
	say("Aborting in-progress load of ", reModel, EvLoadFail, Severe, true, "loading stopped, there isn't enough memory"),
	say("Skipping load retry for ", reModel, EvLoadFail, Caution, true, "not loaded again, since it failed just before"),
	say("Unloaded model: ", `(.{1,200}?), freed=`+reSize, EvUnload, Normal, true, "unloaded, which freed %s"),
	skip("Unloading model: "),
	say("Evicting idle model ", reModel, EvEvict, Normal, true, "unloaded, to make room for a prompt"),
	say("Evicting model ", reModel+` \(pressure=(\w+)`, EvEvict, Caution, true, "unloaded, since oMLX is over its %s memory limit"),
	say("Evicting ", reModel+` to fit '`, EvEvict, Normal, true, "unloaded, to make room for another model"),
	say("TTL expired for model ", reModel, EvUnload, Normal, true, "unused for long enough to be unloaded"),
	say("Single model mode: unloading ", reModel, EvEvict, Normal, true, "unloaded, since oMLX is set to keep one model"),

	{"Memory pressure level: ", regexp.MustCompile(`^Memory pressure level: \w+ -> (\w+) \(current=` + reSize + `, soft=` + reSize + `, hard=` + reSize), func(m []string, e *Event) {
		e.Code = EvPressure
		switch m[1] {
		case "ok":
			e.Text = fmt.Sprintf("back under the limits, with %s in use", m[2])
		case "hard":
			e.Sev, e.Text = Severe, fmt.Sprintf("over the hard limit: %s of %s", m[2], m[4])
		default:
			e.Sev, e.Text = Caution, fmt.Sprintf("over the soft limit: %s of %s", m[2], m[3])
		}
	}},
	say("Hard memory pressure: aborted ", `(\d+) request\(s\)`, EvAbort, Severe, false, "%s requests stopped, over the hard memory limit"),
	say("Hard memory pressure: requested abort/unload for ", reModel, EvAbort, Severe, true, "has to stop and unload, over the hard memory limit"),
	say("Hard memory pressure: keeping ", `(\d+) request\(s\)`, EvRequeue, Caution, false, "%s requests sent back to the queue, over the hard memory limit"),
	skip("Hard memory pressure, no evictable models"),
	say("Emergency memory pressure: aborted ", `(\d+) in-flight`, EvAbort, Severe, false, "%s requests stopped in a memory emergency"),
	skip("Aborted "), // told by the lines above
	say("Memory pressure: requeued ", `(\d+) request\(s\)`, EvRequeue, Caution, false, "%s requests sent back to the queue to free memory"),
	say("Requeued ", `\S+ for prefill retry (\d+)/(\d+)`, EvRequeue, Caution, false, "a prompt is read again after running short of memory, try %s of %s"),
	say("Prefill for ", `\S+ exhausted (\d+) memory-pressure retries`, EvAbort, Severe, false, "a request failed after %s tries, for lack of memory"),
	say("Preflight rejected (", `(\d+) tokens`, EvGuard, Caution, false, "a prompt of %s tokens was refused, it needs too much memory"),
	say("Preflight safety-cap rejected (", `(\d+) tokens`, EvGuard, Caution, false, "a prompt of %s tokens was refused, it needs too much memory"),
	say("Prefill above max_bytes at ", `(\d+) tokens`, EvThrottle, Normal, false, "a prompt went over the memory target after %s tokens"),
	skip("Anthropic streaming prefill rejected"), skip("Responses API streaming prefill rejected"),
	skip("SSE generator prefill rejected"), skip("JSON keepalive prefill rejected"),
	say("Prefill throttled for ", `\S+: chunk (\d+) -> (\d+)`, EvThrottle, Normal, false, "reading in smaller steps to save memory, %s to %s tokens"),
	say("Memory admission stalled for ", `\S+`, EvStall, Severe, false, "a request can't start, for lack of memory"),
	say("Store-cache admission stalled for ", `\S+`, EvStall, Caution, false, "a request waits for the prompt cache to be written"),
	say("Metal cap (", `([\d.]+GB)[^)]*(?:\)[^(]*)?\) is below the oMLX (?:memory|static) ceiling \(([\d.]+GB)\)`, EvMetalCap, Caution, false, "macOS lets the GPU use %s, less than the %s oMLX may use"),

	say("SSD cache evicted ", `(\d+) files to stay within `+reSize, EvCache, Normal, false, "%s old files left the SSD cache, to stay within %s"),
	say("SSD cache startup cleanup: ", `evicted=(\d+), freed=`+reSize, EvCache, Normal, false, "%s files removed from the SSD cache at the start, %s"),
	say("SSD cache disk full", ``, EvDiskFull, Severe, false, "the disk is full, so prompts can't be cached"),
	{"SSD cache ", regexp.MustCompile(`^SSD cache \w+ write failed`), func(_ []string, e *Event) {
		e.Code, e.Sev, e.Text = EvCacheBad, Caution, "a write to the SSD cache failed"
	}},
	say("SSD cache write queue saturated", ``, EvDiskSlow, Caution, false, "the SSD can't keep up with the prompt cache"),
	say("SSD write queue saturated", ``, EvDiskSlow, Caution, false, "the SSD can't keep up with the prompt cache"),
	say("SSD cache file missing", ``, EvCacheBad, Caution, false, "a file of the SSD cache is gone"),
	say("Failed to load block from SSD cache", ``, EvCacheBad, Caution, false, "a part of the SSD cache can't be read"),
	say("Failed to prepare block for SSD cache", ``, EvCacheBad, Caution, false, "a write to the SSD cache failed"),
	say("Failed to initialize paged SSD cache", ``, EvCacheBad, Severe, false, "the SSD cache couldn't be opened"),
	say("Cache corruption detected", ``, EvCacheBad, Caution, false, "a damaged prompt cache was dropped, and the prompt read again"),

	say("Rejected API key", ``, EvHTTP, Caution, false, "a program came with a wrong key"),
	say("Engine loop error", ``, EvFail, Severe, false, "a model's engine failed"),
	say("Chunked prefill failed for ", `\S+`, EvFail, Severe, false, "reading a prompt failed"),
	say("Prefill failed for ", `\S+`, EvFail, Severe, false, "reading a prompt failed"),
	say("Error in batch generation step", ``, EvFail, Severe, false, "writing failed for the requests at work"),
	say("Generation overflow detected", ``, EvFail, Caution, false, "writing overflowed, and is tried again one by one"),
}

var (
	lineForm = regexp.MustCompile(`^(\d{4}-\d\d-\d\d \d\d:\d\d:\d\d)[,.](\d{3}) - (omlx[\w.]{0,80}) - (INFO|WARNING|ERROR|CRITICAL) - (?:\[[^\]]{0,80}\] - )?(.*)$`)
	httpForm = regexp.MustCompile(`^(GET|POST|PUT|DELETE|PATCH|HEAD) (/[\w./~:@%+-]{0,120})\S* (?:→|->) (\d{3})(?: \(unhandled\))?: (.*)$`)
	noModel  = regexp.MustCompile(`^Model ` + reModel + ` not found`)
)

// ParseLog turns one line into an event. The log writes the server's local time,
// which is why it needs loc.
func ParseLog(line string, loc *time.Location) (Event, bool) {
	// Most lines are debug ones. They go at once.
	if len(line) < 40 || strings.Contains(line[:min(len(line), 120)], " - DEBUG - ") {
		return Event{}, false
	}
	m := lineForm.FindStringSubmatch(line)
	if m == nil {
		return Event{}, false
	}
	at, err := time.ParseInLocation("2006-01-02 15:04:05.000", m[1]+"."+m[2], loc)
	if err != nil {
		return Event{}, false
	}
	e, msg := Event{At: at}, m[5]
	for _, r := range rules {
		if !strings.HasPrefix(msg, r.prefix) {
			continue
		}
		if r.form == nil {
			return Event{}, false
		}
		if p := r.form.FindStringSubmatch(msg); p != nil {
			r.make(p, &e)
			if t := ttft.FindStringSubmatch(msg); e.Code == EvDone && t != nil {
				e.TTFT, _ = strconv.ParseFloat(t[1], 64)
			}
			return e, true
		}
	}
	if m[4] == "INFO" {
		return Event{}, false
	}
	if p := httpForm.FindStringSubmatch(msg); p != nil {
		e.Code, e.Sev, e.Route = EvHTTP, Caution, p[1]+" "+p[2]
		e.Status, _ = strconv.Atoi(p[3])
		if e.Status >= 500 {
			e.Sev = Severe
		}
		e.Text = fmt.Sprintf("%s was answered with error %d", e.Route, e.Status)
		if q := noModel.FindStringSubmatch(p[4]); q != nil {
			e.Model, e.Text = q[1], e.Route+" asked for a model that isn't there"
		}
		return e, true
	}
	e.Code, e.Sev = EvOther, Caution
	word := "a warning"
	if m[4] != "WARNING" {
		e.Sev, word = Severe, "an error"
	}
	e.Text = word + " that omlxtop doesn't know, from " + m[3]
	return e, true
}

const (
	backlog  = 8 << 20 // how much of an existing log is read at the start
	logBatch = 8 << 20 // the most that is read at once later
	logLines = 3000    // the most lines asked of the server at once
	keepLog  = 3000    // events
)

// logReader follows oMLX's log, as a file or through the server.
type logReader struct {
	path string // of the file, or empty

	f     *os.File
	off   int64
	rest  []byte // the start of a line whose end isn't written yet
	begun bool

	last   uint64 // hash of the last line the server gave
	lastAt time.Time
	loc    *time.Location
}

func (l *logReader) parse(raw []byte) (out []Event) {
	for line := range bytes.Lines(raw) {
		if e, ok := ParseLog(string(bytes.TrimRight(line, "\r\n")), l.loc); ok {
			out = append(out, e)
		}
	}
	return out[max(0, len(out)-keepLog):]
}

// readFile gives what was added to the file since the last time.
func (l *logReader) readFile() ([]Event, error) {
	var out []Event
	info, err := os.Stat(l.path)
	if err != nil || !info.Mode().IsRegular() {
		l.close()
		return nil, errors.New("oMLX's log file can't be found")
	}
	if l.f != nil {
		// At midnight oMLX renames the file and starts a new one. What was still
		// added to the old one comes first.
		was, err := l.f.Stat()
		if err != nil || !os.SameFile(was, info) || info.Size() < l.off {
			out, _ = l.more()
			l.close()
		}
	}
	if l.f == nil {
		if l.f, err = os.Open(l.path); err != nil {
			l.f = nil
			return out, errors.New("oMLX's log file can't be opened")
		}
		if !l.begun && info.Size() > backlog {
			l.off = info.Size() - backlog // the first line is cut, and won't parse
		}
		l.begun = true
	}
	more, err := l.more()
	return append(out, more...), err
}

func (l *logReader) more() ([]Event, error) {
	raw, err := io.ReadAll(io.NewSectionReader(l.f, l.off, logBatch))
	if err != nil {
		return nil, errors.New("oMLX's log file can't be read")
	}
	l.off += int64(len(raw))
	raw = append(l.rest, raw...)
	end := bytes.LastIndexByte(raw, '\n') + 1
	l.rest = bytes.Clone(raw[end:])
	if len(l.rest) > 1<<20 {
		l.rest = nil // no line is that long
	}
	return l.parse(raw[:end]), nil
}

func (l *logReader) close() {
	if l.f != nil {
		_ = l.f.Close()
	}
	l.f, l.off, l.rest = nil, 0, nil
}

// readServer asks the server for the end of its log and gives what is new there.
func (l *logReader) readServer(ctx context.Context, c *Client) ([]Event, error) {
	var a struct {
		Logs string `json:"logs"`
	}
	if err := c.get(ctx, fmt.Sprintf("/admin/api/logs?lines=%d", logLines), true, &a); err != nil {
		return nil, err
	}
	lines := strings.Split(strings.TrimRight(a.Logs, "\n"), "\n")
	hash := func(s string) uint64 { h := fnv.New64a(); _, _ = io.WriteString(h, s); return h.Sum64() }
	from, found := 0, false
	for i := len(lines) - 1; i >= 0 && l.last != 0; i-- {
		if hash(lines[i]) == l.last {
			from, found = i+1, true
			break
		}
	}
	out := l.parse([]byte(strings.Join(lines[from:], "\n")))
	if l.last != 0 && !found {
		// More was written than fits one answer, or the log was started anew.
		for len(out) > 0 && !out[0].At.After(l.lastAt) {
			out = out[1:]
		}
	}
	if a.Logs != "" {
		l.last = hash(lines[len(lines)-1])
	}
	if len(out) > 0 {
		l.lastAt = out[len(out)-1].At
	}
	return out, nil
}
