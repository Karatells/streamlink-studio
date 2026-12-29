package api_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Karatells/streamlink-studio/internal/api"
	"github.com/Karatells/streamlink-studio/internal/api/apitest"
	"github.com/Karatells/streamlink-studio/internal/notify"
)

func TestNotificationAPI(t *testing.T) {
	a, _ := apitest.New(t)
	a.M.Notes.Notify("job_done", "", map[string]string{"output": "x.mp4"}, "")
	_, b := apitest.Call(t, a, "GET", "/api/state", nil)
	var st struct {
		Notifications map[string]int64 `json:"notifications"`
	}
	json.Unmarshal(b, &st)
	if st.Notifications["unread"] != 1 {
		t.Fatalf("state: %s", b)
	}
	if c, _ := apitest.Call(t, a, "POST", "/api/notifications/read", nil); c != 204 {
		t.Fatal(c)
	}
	_, b = apitest.Call(t, a, "GET", "/api/notifications", nil)
	if !strings.Contains(string(b), `"last_read":1`) || !strings.Contains(string(b), `"job_done"`) {
		t.Fatal(string(b))
	}
	// mute through settings
	if c, _ := apitest.Call(t, a, "PUT", "/api/settings", map[string]any{"notify_off": []string{"job_done"}}); c != 200 {
		t.Fatal(c)
	}
	a.M.Notes.Notify("job_done", "", nil, "")
	if items, _ := a.M.Notes.List(); len(items) != 1 {
		t.Fatal("muted type was stored")
	}
	if c, _ := apitest.Call(t, a, "PUT", "/api/settings", map[string]any{"notify_off": []string{"bogus"}}); c != 400 {
		t.Fatal("unknown type accepted", c)
	}
	if c, _ := apitest.Call(t, a, "DELETE", "/api/notifications", nil); c != 204 {
		t.Fatal(c)
	}
}

func TestIcons(t *testing.T) {
	a, _ := apitest.New(t)
	dir := filepath.Join(a.M.Config.DataDir, "icons")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "twitch.svg"), []byte("<svg xmlns='http://www.w3.org/2000/svg'/>"), 0o644)
	os.WriteFile(filepath.Join(dir, "evil.txt"), []byte("x"), 0o644)
	if c, _ := apitest.Call(t, a, "GET", "/icons/twitch.svg", nil); c != 200 {
		t.Fatal("icon", c)
	}
	for _, p := range []string{"/icons/evil.txt", "/icons/..%2Fsettings.json", "/icons/Twitch.SVG", "/icons/missing.svg"} {
		if c, _ := apitest.Call(t, a, "GET", p, nil); c == 200 {
			t.Fatalf("%s must not be served", p)
		}
	}
	_, b := apitest.Call(t, a, "GET", "/api/state", nil)
	if !strings.Contains(string(b), `"icons":{"twitch":"twitch.svg"}`) {
		t.Fatalf("state icons: %s", b)
	}
}

type gotifyMsg struct {
	Key, Title, Message string
	Priority            int
}

func fakeGotify(t *testing.T, status int) (*httptest.Server, func() []gotifyMsg) {
	t.Helper()
	var mu sync.Mutex
	var got []gotifyMsg
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var in struct {
			Title, Message string
			Priority       int
		}
		_ = json.Unmarshal(b, &in)
		if r.URL.Path != "/message" || r.Method != "POST" {
			http.NotFound(w, r)
			return
		}
		if status != 200 {
			http.Error(w, "nope", status)
			return
		}
		mu.Lock()
		got = append(got, gotifyMsg{r.Header.Get("X-Gotify-Key"), in.Title, in.Message, in.Priority})
		mu.Unlock()
		w.Write([]byte("{}"))
	}))
	t.Cleanup(srv.Close)
	return srv, func() []gotifyMsg { mu.Lock(); defer mu.Unlock(); return append([]gotifyMsg{}, got...) }
}

func waitMsgs(t *testing.T, get func() []gotifyMsg, n int) []gotifyMsg {
	t.Helper()
	for i := 0; i < 100; i++ {
		if g := get(); len(g) >= n {
			return g
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("expected %d gotify messages, got %d", n, len(get()))
	return nil
}

func TestGotifyFilterLangMuteAndPriority(t *testing.T) {
	p, _ := apitest.New(t)
	srv, get := fakeGotify(t, 200)
	if c, _ := apitest.Call(t, p, "PUT", "/api/settings", map[string]any{
		"gotify_on": true, "gotify_url": srv.URL + "/", "gotify_token": "tok123", "gotify_lang": "ru",
		"gotify_types": []string{"stream_live", "rec_failed"}, "notify_off": []string{"stream_live"}}); c != 200 {
		t.Fatalf("put settings: %d", c)
	}
	m := p.M
	m.Notes.Notify("stream_ended", "twitch", map[string]string{"channel": "bob"}, "") // type not selected
	m.Notes.Notify("stream_live", "twitch", map[string]string{"channel": "bob"}, "")  // muted in UI, still sent
	m.Notes.Notify("rec_failed", "kick", map[string]string{"channel": "al", "error": "boom"}, "")
	msgs := waitMsgs(t, get, 2)
	time.Sleep(100 * time.Millisecond)
	if msgs = get(); len(msgs) != 2 {
		t.Fatalf("want 2 messages, got %+v", msgs)
	}
	if msgs[0].Key != "tok123" || msgs[0].Title != "Эфир начался" || !strings.Contains(msgs[0].Message, "bob") || msgs[0].Priority != 4 {
		t.Fatalf("live msg wrong: %+v", msgs[0])
	}
	if !strings.Contains(msgs[1].Message, "boom") || msgs[1].Priority != 8 {
		t.Fatalf("fail msg wrong: %+v", msgs[1])
	}
	items, _ := m.Notes.List()
	for _, it := range items {
		if it.Type == "stream_live" {
			t.Fatal("muted type must not appear in the in-app list")
		}
	}
}

func TestGotifyValidationAndSecrecy(t *testing.T) {
	p, _ := apitest.New(t)
	for _, body := range []map[string]any{
		{"gotify_url": "ftp://x"}, {"gotify_url": "http://"}, {"gotify_types": []string{"bogus"}},
		{"gotify_lang": "../x"}, {"gotify_on": true}, // no url/token
	} {
		if c, _ := apitest.Call(t, p, "PUT", "/api/settings", body); c != 400 {
			t.Fatalf("%v: want 400, got %d", body, c)
		}
	}
	apitest.Call(t, p, "PUT", "/api/settings", map[string]any{"gotify_url": "http://h:8080/", "gotify_token": "sec"})
	_, raw := apitest.Call(t, p, "GET", "/api/settings", nil)
	if strings.Contains(string(raw), "sec\"") || !strings.Contains(string(raw), `"has_gotify_token":true`) || !strings.Contains(string(raw), "http://h:8080\"") {
		t.Fatalf("settings view leaks or misses fields: %s", raw)
	}
	var v api.SettingsView
	_ = json.Unmarshal(raw, &v)
	if len(v.GotifyTypes) != len(notify.Types) {
		t.Fatalf("default should be all types, got %v", v.GotifyTypes)
	}
	apitest.Call(t, p, "PUT", "/api/settings", map[string]any{"gotify_types": []string{}})
	_, raw = apitest.Call(t, p, "GET", "/api/settings", nil)
	_ = json.Unmarshal(raw, &v)
	if len(v.GotifyTypes) != 0 {
		t.Fatalf("empty selection must stay empty: %v", v.GotifyTypes)
	}
}

func TestGotifyTestEndpointAndRetry(t *testing.T) {
	p, _ := apitest.New(t)
	srv, get := fakeGotify(t, 200)
	if c, _ := apitest.Call(t, p, "POST", "/api/gotify/test", map[string]any{"url": srv.URL, "token": "k", "lang": "uk"}); c != 200 {
		t.Fatalf("test endpoint: %d", c)
	}
	if g := get(); len(g) != 1 || g[0].Key != "k" || g[0].Message == "gotify_test_msg" {
		t.Fatalf("bad test message: %+v", g)
	}
	bad, _ := fakeGotify(t, 401)
	c, raw := apitest.Call(t, p, "POST", "/api/gotify/test", map[string]any{"url": bad.URL, "token": "zzz"})
	if c != 502 || strings.Contains(string(raw), "zzz") {
		t.Fatalf("want 502 w/o token, got %d %s", c, raw)
	}
	_, raw = apitest.Call(t, p, "GET", "/api/gotify", nil)
	if !strings.Contains(string(raw), "401") {
		t.Fatalf("status should report error: %s", raw)
	}
	if c, _ := apitest.Call(t, p, "POST", "/api/gotify/test", map[string]any{"url": "nonsense", "token": "k"}); c != 400 {
		t.Fatalf("bad url: %d", c)
	}
}
