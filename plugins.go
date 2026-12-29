package main

import (
	"bytes"
	"embed"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// Streamlink plugins that are not part of streamlink itself. They are embedded
// in the binary and written to <data>/plugins at every start, so any kind of
// update (in-app, install.sh, a manual swap) brings the matching version along.

//go:embed plugins/*.py
var pluginFS embed.FS

func (s *Streamlink) PluginDir() string {
	dir := filepath.Join(s.dataDir, "plugins")
	if abs, err := filepath.Abs(dir); err == nil {
		return abs
	}
	return dir
}

// installPlugins writes the embedded plugins that are missing or outdated.
func (s *Streamlink) installPlugins() error {
	dir := s.PluginDir()
	if err := ensureDir(dir); err != nil {
		return err
	}
	es, err := pluginFS.ReadDir("plugins")
	if err != nil {
		return err
	}
	for _, e := range es {
		want, err := pluginFS.ReadFile("plugins/" + e.Name())
		if err != nil {
			return err
		}
		dst := filepath.Join(dir, e.Name())
		if have, err := os.ReadFile(dst); err == nil && bytes.Equal(have, want) {
			continue
		}
		tmp := dst + ".tmp"
		if err := os.WriteFile(tmp, want, 0o640); err != nil {
			return err
		}
		if err := os.Rename(tmp, dst); err != nil {
			return err
		}
	}
	return nil
}

// ------------------------------------------------------------------ Patreon

// PatreonSession returns the session_id used for a channel: its own one, its own
// cookies.txt, the global setting, or the global cookies.txt (in this order).
func (s *Streamlink) PatreonSession(ch Channel) string {
	if ch.PatreonSession != "" {
		return ch.PatreonSession
	}
	st := s.st.Settings()
	fromFile := func(id string) string {
		cs, _ := parseNetscapeCookies(cookiePath(s.dataDir, id), "www.patreon.com")
		for _, c := range cs {
			if c.Name == "session_id" {
				return c.Value
			}
		}
		return ""
	}
	if ch.HasCookies {
		if v := fromFile(ch.ID); v != "" {
			return v
		}
	}
	if st.PatreonSession != "" {
		return st.PatreonSession
	}
	if st.HasCookies {
		return fromFile("global")
	}
	return ""
}

// cleanPatreonSession accepts the bare cookie value or "session_id=<value>".
func cleanPatreonSession(raw string) (string, error) {
	v := strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(raw), "session_id="), ";")
	if len(v) > 1024 || strings.ContainsAny(v, " \t\r\n;,\"'") {
		return "", errBad("that does not look like a Patreon session_id cookie value")
	}
	return v, nil
}

// patreonCreator extracts the creator from a patreon.com URL ("" = not in the URL).
func patreonCreator(u *url.URL) string {
	segs := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(segs) > 1 && (segs[0] == "c" || segs[0] == "cw") {
		segs = segs[1:]
	}
	if segs[0] == "posts" { // /posts/<title>-<id> does not name the creator
		return ""
	}
	return segs[0]
}
