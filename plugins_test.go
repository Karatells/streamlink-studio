package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Karatells/streamlink-studio/internal/eventlog"
	"github.com/Karatells/streamlink-studio/internal/store"
)

func TestPluginInstalledAndRefreshedAtStart(t *testing.T) {
	a, _ := testAPI(t)
	p := filepath.Join(a.m.sl.PluginDir(), "patreon.py")
	want, _ := pluginFS.ReadFile("plugins/patreon.py")
	check := func(when string) {
		if got, err := os.ReadFile(p); err != nil || string(got) != string(want) {
			t.Fatalf("%s: plugin not in place: %v", when, err)
		}
	}
	check("fresh data directory")
	os.WriteFile(p, []byte("# old version"), 0o640)
	NewManager(a.m.cfg, a.m.st)
	check("outdated file")
	os.RemoveAll(a.m.sl.PluginDir())
	NewManager(a.m.cfg, a.m.st)
	check("update from a version without plugins")
}

func argsOf(t *testing.T, a *API, ch store.Channel) (args, conf string) {
	t.Helper()
	list, cleanup, err := a.m.sl.Args(ch)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	if len(list) > 1 && list[0] == "--config" {
		b, _ := os.ReadFile(list[1])
		conf = string(b)
	}
	return strings.Join(list, " "), conf
}

func TestPatreonArgsAndSecrecy(t *testing.T) {
	a, _ := testAPI(t)
	ch := store.Channel{ID: "p1", URL: "https://www.patreon.com/CheAnD", Email: "me@example.com"}
	if args, conf := argsOf(t, a, ch); !strings.Contains(args, "--plugin-dir "+a.m.sl.PluginDir()) || conf != "" || a.m.sl.AuthActive(ch) {
		t.Fatalf("%q %q", args, conf)
	}
	c, raw := call(t, a, "PUT", "/api/settings", map[string]any{"patreon_session": " session_id=GLOBALSID "})
	if c != 200 || strings.Contains(string(raw), "GLOBALSID") || !strings.Contains(string(raw), `"has_patreon_session":true`) {
		t.Fatal(c, string(raw))
	}
	if c, _ := call(t, a, "PUT", "/api/settings", map[string]any{"patreon_session": "a b\nc"}); c != 400 {
		t.Fatal(c)
	}
	args, conf := argsOf(t, a, ch)
	if conf != "patreon-session-id=GLOBALSID\n" || strings.Contains(args, "GLOBALSID") || !a.m.sl.AuthActive(ch) {
		t.Fatalf("%q %q", args, conf)
	}
	// a channel's cookies.txt wins, and never becomes a cookie for every host
	os.MkdirAll(filepath.Join(a.m.cfg.DataDir, "cookies"), 0o755)
	os.WriteFile(store.CookiePath(a.m.cfg.DataDir, "p1"), []byte(".patreon.com\tTRUE\t/\tTRUE\t0\tsession_id\tOWNSID\n"), 0o600)
	ch.HasCookies = true
	if _, conf := argsOf(t, a, ch); conf != "patreon-session-id=OWNSID\n" {
		t.Fatalf("%q", conf)
	}
	// other platforms see neither the plugin nor the session
	if args, conf := argsOf(t, a, store.Channel{ID: "t", URL: "https://twitch.tv/bob"}); strings.Contains(args+conf, "plugin-dir") || strings.Contains(conf, "SID") {
		t.Fatalf("%q %q", args, conf)
	}
	if s := eventlog.Redact("unrecognized arguments: --patreon-session-id=OWNSID"); strings.Contains(s, "OWNSID") {
		t.Fatal(s)
	}
}

func TestPatreonNames(t *testing.T) {
	for u, want := range map[string]string{
		"https://www.patreon.com/CheAnD":            "CheAnD",
		"https://www.patreon.com/cw/CheAnD/home":    "CheAnD",
		"https://patreon.com/c/CheAnD/posts":        "CheAnD",
		"https://www.patreon.com/CheAnD/events/123": "CheAnD",
		"https://www.patreon.com/posts/title-123":   "title-123",
	} {
		if got := store.StreamerFromURL(u); got != want {
			t.Errorf("%s: %q, want %q", u, got, want)
		}
	}
}

// The real streamlink must accept the plugin together with the secret config
// file, and "no access" must reach the panel as an authorization problem.
func TestPatreonPluginWithRealStreamlink(t *testing.T) {
	if _, err := exec.LookPath("streamlink"); err != nil {
		t.Skip("streamlink unavailable")
	}
	a, _ := testAPI(t)
	s := a.m.st.Settings()
	s.PatreonSession = "SID"
	a.m.st.SetSettings(s)
	// replace the network part only
	p := filepath.Join(a.m.sl.PluginDir(), "patreon.py")
	src, _ := os.ReadFile(p)
	run := func(view, state string) CheckResult {
		stub := strings.Replace(string(src), "__plugin__ = Patreon", `
def fake_post(self, post_id):
    assert self.get_option("session-id") == "SID"
    return {"post_type": "livestream_native", "title": "T", "current_user_can_view": `+view+`}, {"state": "`+state+`"}, {"livestream_id": "livestream:1"}
def fake_json(self, method, url, **kw):
    return {"call": {"egress": {"hls": {"playlist_url": "http://127.0.0.1:9/x.m3u8"}}}}
Patreon._get_post, Patreon._json = fake_post, fake_json
Patreon._get_stream_token = lambda self: "tok"
HLSStream.parse_variant_playlist = classmethod(lambda cls, *a, **k: {})
__plugin__ = Patreon`, 1)
		os.WriteFile(p, []byte(stub), 0o640)
		os.RemoveAll(filepath.Join(a.m.sl.PluginDir(), "__pycache__"))
		return a.m.sl.Check(t.Context(), store.Channel{ID: "p", URL: "https://www.patreon.com/CheAnD/events/123"})
	}
	if r := run("True", "live"); !r.Live || r.Plugin != "patreon" || r.Title != "T" {
		t.Fatalf("live: %+v", r)
	}
	if r := run("False", "live"); r.Live || !r.AuthError || !strings.Contains(r.Error, "No access") {
		t.Fatalf("no access: %+v", r)
	}
	if r := run("True", "ended"); r.Live || r.Error != "" {
		t.Fatalf("offline: %+v", r)
	}
}
