package streamlink

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"

	"github.com/Karatells/streamlink-studio/internal/fsutil"
	"github.com/Karatells/streamlink-studio/internal/httpx"
	"github.com/Karatells/streamlink-studio/internal/store"
	"github.com/Karatells/streamlink-studio/plugins"
)

func (s *Client) PluginDir() string {
	dir := filepath.Join(s.dataDir, "plugins")
	if abs, err := filepath.Abs(dir); err == nil {
		return abs
	}
	return dir
}

// InstallPlugins writes the embedded plugins that are missing or outdated.
func (s *Client) InstallPlugins() error {
	dir := s.PluginDir()
	if err := fsutil.EnsureDir(dir); err != nil {
		return err
	}
	es, err := plugins.Files.ReadDir(".")
	if err != nil {
		return err
	}
	for _, e := range es {
		want, err := plugins.Files.ReadFile(e.Name())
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
func (s *Client) PatreonSession(ch store.Channel) string {
	if ch.PatreonSession != "" {
		return ch.PatreonSession
	}
	st := s.st.Settings()
	fromFile := func(id string) string {
		cs, _ := parseNetscapeCookies(store.CookiePath(s.dataDir, id), "www.patreon.com")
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

// CleanPatreonSession accepts the bare cookie value or "session_id=<value>".
func CleanPatreonSession(raw string) (string, error) {
	v := strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(raw), "session_id="), ";")
	if len(v) > 1024 || strings.ContainsAny(v, " \t\r\n;,\"'") {
		return "", httpx.BadRequest("that does not look like a Patreon session_id cookie value")
	}
	return v, nil
}
