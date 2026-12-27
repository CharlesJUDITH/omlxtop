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
	noActivity bool      // this oMLX has no /admin/api/activity
	keyPause   time.Time // after a refused key, wait before sending it again
}

// NewClient makes a client for t.
func NewClient(t Target) *Client {
	return &Client{Target: t, http: newHTTPClient(t), now: time.Now,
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
	if c.snap.Access == Down || c.due("health", 5*time.Second) {
		if err := c.pollHealth(ctx); err != nil {
			c.down(err)
			return c.copy()
		}
	}
	keyOK := !c.now().Before(c.keyPause)
	if keyOK {
		err := c.pollActivity(ctx)
		switch {
		case err == nil:
			c.snap.Access, c.snap.Error, c.snap.Hint = Full, "", ""
			c.pollRest(ctx)
			return c.copy()
		case errors.Is(err, errKey), errors.Is(err, errNoKey):
			c.keyPause = c.now().Add(time.Minute)
			c.limited(err)
		default:
			c.down(err)
			return c.copy()
		}
	}
	c.pollBasic(ctx)
	return c.copy()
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
	if !c.noActivity {
		var a struct {
			ActiveModels *Activity `json:"active_models"`
		}
		err := c.get(ctx, "/admin/api/activity", true, &a)
		if err == nil && a.ActiveModels != nil {
			c.setActivity(a.ActiveModels, start)
			return nil
		}
		if err == nil || errors.Is(err, errNotFound) {
			c.noActivity = true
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

// pollRest reads the slower pages. A failure keeps the last good answer.
func (c *Client) pollRest(ctx context.Context) {
	if c.due("stats", 2*time.Second) {
		var s Stats
		if c.get(ctx, "/admin/api/stats", true, &s) == nil {
			c.snap.Stats = &s
		}
	}
	if c.due("status", time.Minute) {
		var s Status
		if c.get(ctx, "/api/status", true, &s) == nil {
			c.snap.Status = &s
		}
	}
	if c.due("models", 15*time.Second) {
		c.pollModels(ctx)
	}
	if c.due("alltime", 30*time.Second) {
		var s Stats
		if c.get(ctx, "/admin/api/stats?scope=alltime", true, &s) == nil {
			c.snap.AllTime = &s
		}
	}
	if c.due("permodel", 15*time.Second) {
		// oMLX filters by loaded model, so the average speeds come one by one.
		per := map[string]Stats{}
		for i, m := range c.snap.Activity.Models {
			if i == 8 {
				break
			}
			var s Stats
			if c.get(ctx, "/admin/api/stats?model="+url.QueryEscape(m.ID), true, &s) == nil {
				per[m.ID] = s
			}
		}
		c.snap.PerModel = per
	}
}

func (c *Client) pollModels(ctx context.Context) {
	var l struct {
		Models []ModelInfo `json:"models"`
	}
	if c.get(ctx, "/v1/models/status", true, &l) == nil {
		c.snap.Models = l.Models
	}
}

// pollBasic is for a server that keeps its admin pages closed to us.
func (c *Client) pollBasic(ctx context.Context) {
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
			c.pollModels(ctx)
		}
	case errors.Is(err, errKey), errors.Is(err, errNoKey):
		c.snap.Access, c.snap.Status, c.snap.At = Health, nil, c.now()
		// The key is known to be wrong here too, so leave it for a while.
		c.next["basic"] = c.keyPause
	default:
		c.down(err)
	}
}

func (c *Client) limited(err error) {
	c.snap.Error = err.Error()
	switch {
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
}

func (c *Client) copy() Snapshot {
	s := c.snap
	return s
}

// Run polls until ctx ends and hands each picture to out.
func (c *Client) Run(ctx context.Context, every time.Duration, out func(Snapshot)) {
	t := time.NewTimer(0)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		s := c.Poll(ctx)
		if ctx.Err() != nil {
			return
		}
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
