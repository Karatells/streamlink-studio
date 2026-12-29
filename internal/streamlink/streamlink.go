// Package streamlink runs the streamlink program: arguments, credentials,
// plugins, checks and the choice of quality.
package streamlink

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/Karatells/streamlink-studio/internal/eventlog"
	"github.com/Karatells/streamlink-studio/internal/fsutil"
	"github.com/Karatells/streamlink-studio/internal/store"
	"github.com/Karatells/streamlink-studio/internal/util"
)

type CheckResult struct {
	Live      bool     `json:"live"`
	Plugin    string   `json:"plugin"`
	Streams   []string `json:"streams"`
	Title     string   `json:"title"`
	StreamID  string   `json:"stream_id,omitempty"`
	Error     string   `json:"error"`
	AuthError bool     `json:"auth_error"`
	Requested string   `json:"requested,omitempty"` // quality setting of the channel
	Resolved  string   `json:"resolved,omitempty"`  // stream that would actually be recorded
}

// Client builds its command lines and asks it about channels.
type Client struct {
	st      *store.Store
	dataDir string
}

func New(st *store.Store, dataDir string) *Client {
	return &Client{st: st, dataDir: dataDir}
}

// Bin is the program to run.
func (s *Client) Bin() string {
	if s := s.st.Settings().StreamlinkBin; s != "" {
		return s
	}
	if e := os.Getenv("STREAMLINK_BIN"); e != "" {
		return e
	}
	return "streamlink"
}

// -------------------------------------------------------- streamlink args

var authHints = []string{"401", "403", "unauthorized", "forbidden", "login", "log in", "sign in",
	"authenticat", "oauth", "token", "members-only", "members only", "subscriber", "age-restricted", "age restricted", "no access"}

func LooksLikeAuthError(msg string) bool {
	msg = strings.ToLower(msg)
	for _, h := range authHints {
		if strings.Contains(msg, h) {
			return true
		}
	}
	return false
}

func oneLine(s string) string {
	return strings.NewReplacer("\r", "", "\n", "").Replace(s)
}

// AuthActive reports whether any credential will be used for the channel.
func (s *Client) AuthActive(ch store.Channel) bool {
	st := s.st.Settings()
	plugin := ch.Plugin
	if plugin == "" {
		plugin = store.DetectPlatform(ch.URL)
	}
	if plugin == "patreon" {
		return s.PatreonSession(ch) != ""
	}
	if ch.HasCookies || st.HasCookies || ch.Email != "" {
		return true
	}
	if plugin == "twitch" {
		return ch.OAuthToken != "" && ch.AuthMode == "custom" || st.TwitchToken != "" && ch.AuthMode != "custom"
	}
	return false
}

// Args returns the streamlink options for a channel. Secrets (tokens,
// cookies, passwords, proxy credentials) go into a private temporary config
// file passed with --config so they do not show up in the process list.
func (s *Client) Args(ch store.Channel) ([]string, func(), error) {
	st := s.st.Settings()
	noop := func() {}
	plugin := ch.Plugin
	if plugin == "" {
		plugin = store.DetectPlatform(ch.URL)
	}
	var args, secret []string

	proxy := ch.Proxy
	if proxy == "" {
		proxy = st.Proxy
	}
	if proxy != "" {
		secret = append(secret, "http-proxy="+proxy)
	}
	for _, line := range strings.Split(ch.Headers, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if !strings.Contains(line, "=") { // allow "Name: value"
			if i := strings.Index(line, ":"); i > 0 {
				line = strings.TrimSpace(line[:i]) + "=" + strings.TrimSpace(line[i+1:])
			} else {
				continue
			}
		}
		secret = append(secret, "http-header="+line)
	}

	if plugin == "twitch" {
		tok := st.TwitchToken
		if ch.AuthMode == "custom" {
			tok = ch.OAuthToken
		}
		if tok != "" {
			secret = append(secret, "twitch-api-header=Authorization=OAuth "+tok)
		}
		if ch.DisableAds {
			args = append(args, "--twitch-disable-ads")
		}
		if ch.LowLatency {
			args = append(args, "--twitch-low-latency")
		}
	}

	if plugin == "patreon" { // our own plugin, see plugins.go
		args = append(args, "--plugin-dir", s.PluginDir())
		if sid := s.PatreonSession(ch); sid != "" {
			secret = append(secret, "patreon-session-id="+sid)
		}
	}

	// Cookies: streamlink has no cookies.txt option, so the Netscape file is
	// converted to --http-cookie entries (only those matching the host).
	// Not for Patreon: these cookies go to every host, and session_id must not
	// reach the video CDN (the plugin sends it to patreon.com only).
	cpath := ""
	if plugin == "patreon" {
		// handled above
	} else if ch.HasCookies {
		cpath = store.CookiePath(s.dataDir, ch.ID)
	} else if st.HasCookies {
		cpath = store.CookiePath(s.dataDir, "global")
	}
	if cpath != "" {
		host := ""
		if u, err := url.Parse(ch.URL); err == nil {
			host = u.Hostname()
		}
		if cs, err := parseNetscapeCookies(cpath, host); err == nil {
			for _, c := range cs {
				secret = append(secret, "http-cookie="+c.Name+"="+c.Value)
			}
		}
	}

	if ch.Email != "" && plugin != "" && plugin != "patreon" { // the Patreon plugin has no such options
		secret = append(secret, plugin+"-email="+ch.Email)
		if ch.Password != "" {
			secret = append(secret, plugin+"-password="+ch.Password)
		}
	}
	args = append(args, strings.Fields(ch.ExtraArgs)...)

	if len(secret) == 0 {
		return args, noop, nil
	}
	tmpDir := filepath.Join(s.dataDir, "tmp")
	if err := fsutil.EnsureDir(tmpDir); err != nil {
		return nil, noop, err
	}
	f, err := os.CreateTemp(tmpDir, "run-*.conf")
	if err != nil {
		return nil, noop, err
	}
	_ = f.Chmod(0o600)
	for _, l := range secret {
		fmt.Fprintln(f, oneLine(l))
	}
	f.Close()
	cleanup := func() { _ = os.Remove(f.Name()) }
	return append([]string{"--config", f.Name()}, args...), cleanup, nil
}

// ------------------------------------------------------------------ check

// Check asks streamlink whether the channel is live (streamlink --json).
func (s *Client) Check(ctx context.Context, ch store.Channel) CheckResult {
	args, cleanup, err := s.Args(ch)
	defer cleanup()
	if err != nil {
		return CheckResult{Error: err.Error()}
	}
	cctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	full := append([]string{"--json"}, args...)
	full = append(full, ch.URL)
	cmd := exec.CommandContext(cctx, s.Bin(), full...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	runErr := cmd.Run()
	if errors.Is(runErr, exec.ErrNotFound) {
		return CheckResult{Error: "streamlink not found (install it or set STREAMLINK_BIN)"}
	}
	var j struct {
		Plugin   string                     `json:"plugin"`
		Error    string                     `json:"error"`
		Streams  map[string]json.RawMessage `json:"streams"`
		Metadata struct {
			Title  string `json:"title"`
			Author string `json:"author"`
			ID     any    `json:"id"`
		} `json:"metadata"`
	}
	if err := json.Unmarshal(out.Bytes(), &j); err != nil {
		msg := util.LastLine(errb.String())
		if msg == "" && runErr != nil {
			msg = runErr.Error()
		}
		if msg == "" {
			msg = "unexpected streamlink output"
		}
		msg = eventlog.Redact(msg) // argument errors quote the options, secrets included
		return CheckResult{Error: msg, AuthError: LooksLikeAuthError(msg)}
	}
	res := CheckResult{Plugin: j.Plugin, Title: j.Metadata.Title}
	if j.Metadata.ID != nil {
		res.StreamID = fmt.Sprint(j.Metadata.ID)
	}
	for name := range j.Streams {
		switch name {
		case "best", "worst", "best-unfiltered", "worst-unfiltered":
		default:
			res.Streams = append(res.Streams, name)
		}
	}
	sortQualities(res.Streams)
	if len(j.Streams) > 0 {
		res.Live = true
		return res
	}
	if j.Error != "" {
		low := strings.ToLower(j.Error)
		if strings.Contains(low, "no playable streams") {
			return res // simply offline
		}
		res.Error = j.Error
		res.AuthError = LooksLikeAuthError(j.Error)
	}
	return res
}
