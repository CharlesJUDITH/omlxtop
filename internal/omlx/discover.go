package omlx

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Target is a server address and the key to use there.
type Target struct {
	URL string
	key string
	// KeyFrom names where the key came from, for messages. Never the key.
	KeyFrom string
	Local   bool
	Own     bool   // Local, and on the port that oMLX's settings name
	Base    string // oMLX's own folder
	// Problem says what is wrong with oMLX's settings file, else it's empty. It
	// never holds anything from the file.
	Problem string
	LogFile string // oMLX's log, when it's on this computer
	rootCA  *x509.CertPool
}

// KeyInClear says whether the key goes to another computer without encryption.
func (t Target) KeyInClear() bool {
	return t.HasKey() && !t.Local && strings.HasPrefix(t.URL, "http://")
}

// HasKey says whether there is a key to send.
func (t Target) HasKey() bool { return t.key != "" }

// Env is what Discover looks at, so that tests can replace it.
type Env struct {
	Getenv func(string) string
	Home   string
}

// SystemEnv is the real environment.
func SystemEnv() Env {
	home, _ := os.UserHomeDir()
	return Env{Getenv: os.Getenv, Home: home}
}

type settingsFile struct {
	Server struct {
		Host string `json:"host"`
		Port int    `json:"port"`
	} `json:"server"`
	Auth struct {
		APIKey string `json:"api_key"`
	} `json:"auth"`
	TLS struct {
		Enabled bool `json:"enabled"`
	} `json:"tls"`
	Logging struct {
		Dir string `json:"log_dir"`
	} `json:"logging"`
}

func expandHome(p string, env Env) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		return filepath.Join(env.Home, strings.TrimPrefix(p, "~"))
	}
	return p
}

// BasePath finds oMLX's folder the way oMLX does: OMLX_BASE_PATH, then the note
// that the Mac app leaves when the folder was moved, then ~/.omlx.
func BasePath(env Env) string {
	expand := func(p string) string { return expandHome(p, env) }
	if p := env.Getenv("OMLX_BASE_PATH"); p != "" {
		return expand(p)
	}
	note := filepath.Join(env.Home, "Library", "Application Support", "oMLX", "base-path")
	if raw, err := os.ReadFile(note); err == nil {
		if p := strings.TrimSpace(string(raw)); p != "" {
			return expand(p)
		}
	}
	return filepath.Join(env.Home, ".omlx")
}

// Discover works out where oMLX is and which key to use.
//
// The key in oMLX's settings file is only ever used for a server on this
// computer, on the port in that same file. For any other address the key has to
// come from OMLXTOP_API_KEY or OMLX_API_KEY.
func Discover(flagURL string, env Env) (Target, error) {
	t := Target{Base: BasePath(env)}
	expand := func(p string) string { return expandHome(p, env) }
	var s settingsFile
	path := filepath.Join(t.Base, "settings.json")
	raw, err := os.ReadFile(path)
	switch {
	case err == nil:
		t.Problem = parseSettings(raw, &s)
	case !errors.Is(err, os.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR):
		t.Problem = "can't be opened."
	}
	if t.Problem != "" {
		if rest, ok := strings.CutPrefix(path, env.Home+string(filepath.Separator)); ok && env.Home != "" {
			path = filepath.Join("~", rest)
		}
		t.Problem = "oMLX's settings file " + path + " " + t.Problem
	}
	// A server can be started with a port from the environment or a flag.
	port := s.Server.Port
	if port == 0 {
		port = 8000
	}
	if p := env.Getenv("OMLX_PORT"); p != "" {
		if _, err := fmt.Sscanf(p, "%d", &port); err != nil {
			return t, fmt.Errorf("OMLX_PORT is not a number: %q", p)
		}
	}
	host := "127.0.0.1"
	// With HTTPS on, oMLX keeps plain HTTP on 127.0.0.1 for local tools.
	if first := strings.TrimSpace(strings.Split(s.Server.Host, ",")[0]); first != "" && !s.TLS.Enabled {
		switch first {
		case "0.0.0.0", "::", "localhost":
		default:
			host = first
		}
	}
	own := "http://" + net.JoinHostPort(host, fmt.Sprint(port))

	t.URL = own
	if flagURL == "" {
		flagURL = env.Getenv("OMLXTOP_URL")
	}
	if flagURL != "" {
		u, err := cleanURL(flagURL)
		if err != nil {
			return t, err
		}
		t.URL = u
	}
	u, err := url.Parse(t.URL)
	if err != nil {
		return t, errors.New("that address can't be read")
	}
	t.Local = isLocal(u.Hostname())
	t.Own = t.Local && u.Port() == fmt.Sprint(port)
	if t.Own {
		dir := filepath.Join(t.Base, "logs")
		if s.Logging.Dir != "" {
			dir = expand(s.Logging.Dir)
		}
		t.LogFile = filepath.Join(dir, "server.log")
	}

	switch {
	case env.Getenv("OMLXTOP_API_KEY") != "":
		t.key, t.KeyFrom = env.Getenv("OMLXTOP_API_KEY"), "OMLXTOP_API_KEY"
	case env.Getenv("OMLX_API_KEY") != "":
		t.key, t.KeyFrom = env.Getenv("OMLX_API_KEY"), "OMLX_API_KEY"
	case s.Auth.APIKey != "" && t.Own:
		t.key, t.KeyFrom = s.Auth.APIKey, "oMLX's settings file"
	}
	return t, nil
}

// parseSettings fills s and says what is wrong with the file. Go's own error can
// quote a value, which could be the key, so it isn't passed on.
func parseSettings(raw []byte, s *settingsFile) string {
	err := json.Unmarshal(raw, s)
	var kind *json.UnmarshalTypeError
	var syntax *json.SyntaxError
	switch {
	case err == nil:
		return ""
	case errors.As(err, &kind) && kind.Field != "":
		return "has a value of the wrong kind for " + kind.Field + "." // the others are filled in
	case errors.As(err, &syntax):
		line := 1 + bytes.Count(raw[:min(int(syntax.Offset), len(raw))], []byte("\n"))
		return fmt.Sprintf("isn't valid JSON, from line %d.", line)
	}
	return "isn't what omlxtop expects."
}

func cleanURL(raw string) (string, error) {
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return "", errors.New("that address can't be read, use something like http://127.0.0.1:8000")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", errors.New("the address has to start with http:// or https://")
	}
	if u.User != nil {
		return "", errors.New("leave the key out of the address and set OMLXTOP_API_KEY instead")
	}
	// Someone may paste the /v1 or /admin address.
	path := strings.TrimSuffix(u.Path, "/")
	path = strings.TrimSuffix(strings.TrimSuffix(path, "/v1"), "/admin")
	return u.Scheme + "://" + u.Host + path, nil
}

// isLocal reports whether a host name is this computer.
func isLocal(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	if ip.IsLoopback() {
		return true
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return false
	}
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.Equal(ip) {
			return true
		}
	}
	return false
}

func newHTTPClient(t Target) *http.Client {
	return &http.Client{
		Timeout: 4 * time.Second,
		// A redirect could carry the key to another server.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			Proxy:               nil, // a proxy would see the key
			TLSClientConfig:     &tls.Config{RootCAs: t.rootCA, MinVersion: tls.VersionTLS12},
			MaxIdleConnsPerHost: 2,
			IdleConnTimeout:     30 * time.Second,
		},
	}
}
