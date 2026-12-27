package omlx

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"syscall"
	"time"
)

const maxReply = 16 << 20

var (
	errNotOMLX  = errors.New("something answers there, but it isn't oMLX")
	errKey      = errors.New("oMLX refused the key")
	errNoKey    = errors.New("oMLX asks for a key")
	errNotFound = errors.New("this oMLX doesn't have that page")
)

// Client reads one server.
type Client struct {
	Target
	http *http.Client
	now  func() time.Time

	snap       Snapshot
	next       map[string]time.Time
	loadedSet  string
	noActivity time.Time  // this oMLX had no /admin/api/activity, so use the stats until then
	log        *logReader // only fetch touches it
	keyPause   time.Time  // after a refused key, wait before sending it again
}

// NewClient makes a client for t.
func NewClient(t Target) *Client {
	return &Client{Target: t, http: newHTTPClient(t), now: time.Now,
		log:  &logReader{path: t.LogFile, loc: time.Local},
		next: map[string]time.Time{}, snap: Snapshot{URL: t.URL, PerModel: map[string]Stats{}}}
}

func (c *Client) get(ctx context.Context, path string, withKey bool, into any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.URL+path, nil)
	if err != nil {
		return errors.New("that address can't be used")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "omlxtop")
	if withKey && c.key != "" {
		req.Header.Set("Authorization", "Bearer "+c.key)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return plainError(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, maxReply))
	if err != nil {
		return plainError(err)
	}
	switch {
	case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
		if c.key == "" {
			return errNoKey
		}
		return errKey
	case res.StatusCode == http.StatusNotFound:
		return errNotFound
	case res.StatusCode == http.StatusServiceUnavailable && path == "/health":
		// oMLX answers 503 with a normal body while pinned models load.
	case res.StatusCode != http.StatusOK:
		return fmt.Errorf("oMLX answered with error %d", res.StatusCode)
	}
	if err := json.Unmarshal(body, into); err != nil {
		// One field of another type than expected leaves just that field out. A
		// newer oMLX shouldn't blank the whole screen.
		var one *json.UnmarshalTypeError
		if !errors.As(err, &one) || one.Field == "" {
			return errNotOMLX
		}
	}
	return nil
}

// plainError says what happened without the address or headers in Go's errors.
func plainError(err error) error {
	var ne net.Error
	switch {
	case errors.Is(err, syscall.ECONNREFUSED):
		return errors.New("nothing is listening there")
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.As(err, &ne) && ne.Timeout():
		return errors.New("oMLX took too long to answer")
	case strings.Contains(err.Error(), "certificate"):
		return errors.New("the server's certificate isn't trusted")
	case strings.Contains(err.Error(), "no such host"):
		return errors.New("that computer name can't be found")
	}
	return errors.New("the connection failed")
}

func (c *Client) due(what string, every time.Duration) bool {
	now := c.now()
	if now.Before(c.next[what]) {
		return false
	}
	c.next[what] = now.Add(every)
	return true
}

// Poll reads whatever is due and returns the newest picture. Activity is read on
// every call. The heavier pages have a slower rhythm of their own.
func (c *Client) Poll(ctx context.Context) Snapshot {
	if w, any := c.wanted(c.pollLive(ctx)); any {
		c.apply(c.fetch(ctx, w))
	}
	return c.copy()
}

// pollLive reads what the live view can't do without, and says whether the
// server lets us see everything.
func (c *Client) pollLive(ctx context.Context) bool {
	c.snap.Failing = false
	checked := false // /health answered just now
	if c.snap.Access == Down || c.due("health", 5*time.Second) {
		if err := c.pollHealth(ctx); err != nil {
			c.down(err)
			return false
		}
		checked = true
	}
	if !c.now().Before(c.keyPause) {
		err := c.pollActivity(ctx)
		switch {
		case err == nil:
			c.snap.Access, c.snap.Error, c.snap.Hint = Full, "", ""
			return true
		case errors.Is(err, errKey), errors.Is(err, errNoKey):
			c.keyPause = c.now().Add(time.Minute)
			c.limited(err)
		default:
			c.failed(ctx, err, checked)
			return false
		}
	}
	c.pollBasic(ctx, checked)
	return false
}

func (c *Client) pollHealth(ctx context.Context) error {
	var h HealthReply
	start := c.now()
	// No key here: the answer decides whether this is oMLX at all.
	if err := c.get(ctx, "/health", false, &h); err != nil {
		if errors.Is(err, errNotFound) {
			return errNotOMLX
		}
		return err
	}
	if h.EnginePool == nil || h.Status == "" {
		return errNotOMLX
	}
	c.snap.Health, c.snap.Latency = &h, c.now().Sub(start)
	c.next["health"] = c.now().Add(5 * time.Second)
	if c.snap.Access == Down {
		c.snap.Access = Health
	}
	return nil
}

func (c *Client) pollActivity(ctx context.Context) error {
	start := c.now()
	if !start.Before(c.noActivity) {
		var a struct {
			ActiveModels *Activity `json:"active_models"`
		}
		err := c.get(ctx, "/admin/api/activity", true, &a)
		if err == nil && a.ActiveModels != nil {
			c.setActivity(a.ActiveModels, start)
			return nil
		}
		if err == nil || errors.Is(err, errNotFound) {
			// oMLX may be updated while we watch, so look again now and then.
			c.noActivity = start.Add(time.Minute)
		} else {
			return err
		}
	}
	var s Stats
	if err := c.get(ctx, "/admin/api/stats", true, &s); err != nil {
		return err
	}
	if s.Activity == nil {
		return errors.New("this oMLX doesn't report live activity")
	}
	c.snap.Stats = &s
	c.next["stats"] = c.now().Add(2 * time.Second)
	c.setActivity(s.Activity, start)
	return nil
}

func (c *Client) setActivity(a *Activity, start time.Time) {
	sort.SliceStable(a.Models, func(i, j int) bool { return a.Models[i].ID < a.Models[j].ID })
	c.snap.Activity, c.snap.At = a, c.now()
	c.snap.Latency = c.now().Sub(start)
	ids := make([]string, 0, len(a.Models))
	for _, m := range a.Models {
		if !m.Loading {
			ids = append(ids, m.ID)
		}
	}
	if set := strings.Join(ids, "\n"); set != c.loadedSet {
		c.loadedSet = set
		c.next["models"] = time.Time{}
	}
}

// wants names the slower pages that are due.
type wants struct {
	stats, status, models, allTime, perModel, usage, log bool

	loaded []string // the models to ask about for perModel
}

// slowPages holds what came back. A page that failed is nil, and the last good
// answer stays.
type slowPages struct {
	stats, allTime *Stats
	status         *Status
	models         []ModelInfo
	perModel       map[string]Stats
	week, month    *Usage
	events         []Event
	logTried       bool
	logErr         error
}

// wanted says what is due. When the server is gone or closed to us, that is only
// the log, if it's a file here. It may tell why.
func (c *Client) wanted(full bool) (w wants, any bool) {
	if !full {
		w.log = c.LogFile != "" && c.due("log", 2*time.Second)
		return w, w.log
	}
	w.stats = c.due("stats", 2*time.Second)
	w.status = c.due("status", time.Minute)
	w.models = c.due("models", 15*time.Second)
	w.allTime = c.due("alltime", 30*time.Second)
	w.perModel = c.due("permodel", 15*time.Second)
	w.usage = c.due("usage", time.Minute)
	every := 2 * time.Second
	if c.LogFile == "" {
		every = 5 * time.Second // the server reads the whole file for each answer
	}
	w.log = c.due("log", every)
	if w.perModel {
		for _, m := range c.snap.Activity.Models[:min(8, len(c.snap.Activity.Models))] {
			w.loaded = append(w.loaded, m.ID)
		}
	}
	return w, w.stats || w.status || w.models || w.allTime || w.perModel || w.usage || w.log
}

// fetch reads the slower pages. Run calls it on the side, so it must leave
// everything in c alone that changes.
func (c *Client) fetch(ctx context.Context, w wants) (p slowPages) {
	stats := func(query string) *Stats {
		var s Stats
		if c.get(ctx, "/admin/api/stats"+query, true, &s) != nil {
			return nil
		}
		return &s
	}
	if w.stats {
		p.stats = stats("")
	}
	if w.status {
		var s Status
		if c.get(ctx, "/api/status", true, &s) == nil {
			p.status = &s
		}
	}
	if w.models {
		p.models = c.fetchModels(ctx)
	}
	if w.allTime {
		p.allTime = stats("?scope=alltime")
	}
	if w.perModel {
		// oMLX filters by loaded model, so the average speeds come one by one.
		p.perModel = map[string]Stats{}
		for _, id := range w.loaded {
			if s := stats("?model=" + url.QueryEscape(id)); s != nil {
				p.perModel[id] = *s
			}
		}
	}
	if w.usage {
		p.week, p.month = c.fetchUsage(ctx, "7d"), c.fetchUsage(ctx, "30d")
		// The log writes the time of the server's own zone.
		if p.week != nil && c.LogFile == "" {
			if t, err := time.Parse(time.RFC3339, p.week.Start); err == nil {
				c.log.loc = t.Location()
			}
		}
	}
	if w.log {
		p.logTried = true
		if c.LogFile != "" {
			p.events, p.logErr = c.log.readFile()
		} else {
			p.events, p.logErr = c.log.readServer(ctx, c)
		}
	}
	return p
}

func (c *Client) fetchUsage(ctx context.Context, days string) *Usage {
	var u Usage
	if c.get(ctx, "/admin/api/usage?include_details=true&range="+days, true, &u) != nil {
		return nil
	}
	return &u
}

func (c *Client) apply(p slowPages) {
	if p.logTried {
		c.snap.LogRead, c.snap.LogProblem = p.logErr == nil, ""
		if p.logErr != nil {
			c.snap.LogProblem = p.logErr.Error()
		}
		if len(p.events) > 0 {
			// A new list each time, since others still look at the old one.
			all := append(append([]Event(nil), c.snap.Events...), p.events...)
			c.snap.Events = all[max(0, len(all)-keepLog):]
			c.snap.EventsSeen += len(p.events)
		}
	}
	if c.snap.Access != Full && c.snap.Access != Basic {
		return
	}
	if p.week != nil {
		c.snap.Week = p.week
	}
	if p.month != nil {
		c.snap.Month = p.month
	}
	if p.stats != nil {
		c.snap.Stats = p.stats
	}
	if p.status != nil {
		c.snap.Status = p.status
	}
	if p.models != nil {
		c.snap.Models = p.models
	}
	if p.allTime != nil {
		c.snap.AllTime = p.allTime
	}
	if p.perModel != nil {
		c.snap.PerModel = p.perModel
	}
}

// fetchModels lists all models, or gives nil when that fails.
func (c *Client) fetchModels(ctx context.Context) []ModelInfo {
	var l struct {
		Models []ModelInfo `json:"models"`
	}
	if c.get(ctx, "/v1/models/status", true, &l) != nil {
		return nil
	}
	return append([]ModelInfo{}, l.Models...)
}

// pollBasic is for a server that keeps its admin pages closed to us.
func (c *Client) pollBasic(ctx context.Context, checked bool) {
	c.snap.Activity, c.snap.Stats, c.snap.AllTime = nil, nil, nil
	if !c.due("basic", 2*time.Second) {
		return
	}
	var s Status
	err := c.get(ctx, "/api/status", true, &s)
	switch {
	case err == nil:
		c.snap.Access, c.snap.Status, c.snap.At = Basic, &s, c.now()
		if c.due("models", 15*time.Second) {
			c.apply(slowPages{models: c.fetchModels(ctx)})
		}
	case errors.Is(err, errKey), errors.Is(err, errNoKey):
		c.snap.Access, c.snap.Status, c.snap.At = Health, nil, c.now()
		// The key is known to be wrong here too, so leave it for a while.
		c.next["basic"] = c.keyPause
	default:
		c.failed(ctx, err, checked)
	}
}

// failed is for a page we need that didn't come. If /health still answers, oMLX
// runs, and telling the person to start it would be wrong.
func (c *Client) failed(ctx context.Context, err error, checked bool) {
	if !checked {
		if herr := c.pollHealth(ctx); herr != nil {
			c.down(herr)
			return
		}
	}
	c.down(err)
	c.snap.Failing = true
	if errors.Is(err, errNotOMLX) {
		c.snap.Error = "oMLX's answer can't be read"
	}
	c.snap.Hint = "omlxtop keeps trying. If this stays, oMLX's log may say why."
}

func (c *Client) limited(err error) {
	c.snap.Error = err.Error()
	switch {
	case errors.Is(err, errNoKey) && c.Problem != "":
		c.snap.Hint = c.Problem + " Repair it, or set OMLXTOP_API_KEY to oMLX's main API key."
	case errors.Is(err, errNoKey):
		c.snap.Hint = "Set OMLXTOP_API_KEY to oMLX's main API key to see live requests."
	default:
		c.snap.Hint = "The key from " + c.KeyFrom + " doesn't open the live view. It has to be oMLX's main API key, not a sub key."
	}
}

func (c *Client) down(err error) {
	c.snap.Access, c.snap.Error = Down, err.Error()
	c.snap.Hint = "Start oMLX, or name another address with --url http://host:port."
	if errors.Is(err, errNotOMLX) {
		c.snap.Hint = "Name oMLX's own address with --url http://host:port."
	}
	if c.Problem != "" {
		c.snap.Hint = c.Problem + " " + c.snap.Hint
	}
}

func (c *Client) copy() Snapshot {
	s := c.snap
	return s
}

// Run polls until ctx ends and hands each picture to out. The slower pages are
// read on the side, so that they never hold up the live one.
func (c *Client) Run(ctx context.Context, every time.Duration, out func(Snapshot)) {
	t := time.NewTimer(0)
	defer t.Stop()
	slow, fetching := make(chan slowPages, 1), false
	for {
		select {
		case <-ctx.Done():
			return
		case p := <-slow:
			fetching = false
			if c.snap.Access != Full {
				p = slowPages{events: p.events, logTried: p.logTried, logErr: p.logErr}
			}
			c.apply(p)
			out(c.copy())
			continue
		case <-t.C:
		}
		full := c.pollLive(ctx)
		if ctx.Err() != nil {
			return
		}
		if !fetching {
			if w, any := c.wanted(full); any {
				fetching = true
				go func() { slow <- c.fetch(ctx, w) }()
			}
		}
		s := c.copy()
		out(s)
		wait := every
		if s.Access == Down {
			wait = max(every, 2*time.Second)
		}
		t.Reset(wait)
	}
}

// Hostname is the host in the address, for the header.
func (t Target) Hostname() string {
	u, err := url.Parse(t.URL)
	if err != nil {
		return ""
	}
	return u.Host
}

// Clock replaces the client's sense of time, for tests and pictures.
func (c *Client) Clock(now func() time.Time) { c.now = now }
