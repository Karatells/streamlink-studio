package api_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Karatells/streamlink-studio/internal/api"
	"github.com/Karatells/streamlink-studio/internal/api/apitest"
	"github.com/Karatells/streamlink-studio/internal/auth"
	"github.com/Karatells/streamlink-studio/internal/ftp"
	"github.com/Karatells/streamlink-studio/internal/store"
	"github.com/Karatells/streamlink-studio/internal/update"
)

const testCookies = "# Netscape HTTP Cookie File\n.example.com\tTRUE\t/\tTRUE\t0\tsid\tSECRET-cookie\n"

// full is a panel where every secret is set. All of them contain SECRET.
func full(t *testing.T) *apitest.Panel {
	t.Helper()
	p, _ := apitest.New(t)
	if code, b := apitest.Call(t, p, "PUT", "/api/settings", map[string]any{"twitch_token": "SECRETtwitch", "patreon_session": "SECRETpatreon", "proxy": "http://me:SECRET@proxy:1",
		"gotify_on": true, "gotify_url": "https://gotify.example", "gotify_token": "SECRETgotify", "telegram_on": true, "telegram_token": "123456:SECRET_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "telegram_users": []int{7},
		"ftp_user": "ftp", "ftp_pass": "SECRETftp", "default_quality": "720p", "trash_days": 9, "ffmpeg_bin": "/old/ffmpeg"}); code != 200 {
		t.Fatalf("settings: %d %s", code, b)
	}
	for _, c := range []map[string]any{
		{"url": "https://www.twitch.tv/one", "name": "One", "quality": "480p", "auth_mode": "custom", "oauth_token": "SECRETone", "email": "SECRET@example.com", "password": "SECRETpw", "headers": "X-Key=SECRET", "extra_args": "--http-cookie a=SECRET", "proxy": "socks5://a:SECRET@b:1", "auto_record": false},
		{"url": "https://site.example/live?room=5&token=SECRET", "name": "Two", "extra_args": "--hls-live-edge 3", "auto_record": false},
	} {
		if code, b := apitest.Call(t, p, "POST", "/api/channels", c); code != 200 && code != 201 {
			t.Fatalf("channel: %d %s", code, b)
		}
	}
	if w := apitest.Raw(p, "PUT", "/api/settings/cookies", []byte(testCookies)); w.Code >= 300 {
		t.Fatal(w.Body)
	}
	if w := apitest.Raw(p, "PUT", "/api/channels/"+p.M.Store.Channels()[0].ID+"/cookies", []byte(testCookies)); w.Code >= 300 {
		t.Fatal(w.Body)
	}
	if err := p.Telegram.SetPeople([]byte(`{"7":{"lang":"uk","quiet":"23-8"},"../x":{}}`)); err != nil {
		t.Fatal(err)
	}
	return p
}

func makeBackup(t *testing.T, p *apitest.Panel, body map[string]any) string {
	t.Helper()
	code, b := apitest.Call(t, p, "POST", "/api/backup", body)
	if code != 200 {
		t.Fatalf("backup: %d %s", code, b)
	}
	return string(b)
}

type planView struct {
	Secrets             bool
	New, Changed, Extra []string
	Missing             []struct {
		Channel string
		What    []string
	}
	Error string
}

func send(t *testing.T, p *apitest.Panel, path string, body map[string]any) (v planView, code int) {
	t.Helper()
	code, b := apitest.Call(t, p, "POST", "/api/backup/"+path, body)
	_ = json.Unmarshal(b, &v)
	if strings.Contains(string(b), "SECRET") {
		t.Errorf("a secret in the answer: %s", b)
	}
	return v, code
}

func TestBackupWithSecrets(t *testing.T) {
	p := full(t)
	if code, _ := apitest.Call(t, p, "POST", "/api/backup", map[string]any{"secrets": true, "password": "short"}); code != 400 {
		t.Fatal("a short password was accepted")
	}
	file := makeBackup(t, p, map[string]any{"secrets": true, "password": "long enough"})
	if strings.Contains(file, "SECRET") || strings.Contains(file, "twitch.tv") {
		t.Fatal("the file can be read")
	}
	q, _ := apitest.New(t)
	if v, code := send(t, q, "check", map[string]any{"file": file, "password": "wrong one"}); code != 403 || v.Error != "backup_password" {
		t.Fatal(code, v)
	}
	in := map[string]any{"file": file, "password": "long enough"}
	if v, code := send(t, q, "check", in); code != 200 || !v.Secrets || len(v.New) != 2 || len(v.Missing) != 0 {
		t.Fatal(code, v)
	}
	if len(q.M.Store.Channels()) != 0 {
		t.Fatal("looking has changed something")
	}
	if v, code := send(t, q, "restore", in); code != 200 {
		t.Fatal(code, v)
	}
	a, b := p.M.Store.Settings(), q.M.Store.Settings()
	if b.FFmpegBin == a.FFmpegBin {
		t.Error("the path of ffmpeg belongs to the old server")
	}
	a.FFmpegBin = b.FFmpegBin
	same := func(what string, a, b any) {
		t.Helper()
		x, _ := json.Marshal(a)
		y, _ := json.Marshal(b)
		if string(x) != string(y) {
			t.Errorf("%s differ:\n%s\n%s", what, x, y)
		}
	}
	same("people", p.Telegram.People(), q.Telegram.People())
	if b.TelegramTypes != nil || b.GotifyTypes != nil {
		t.Error("\"all types\" became a fixed list")
	}
	if a.TwitchToken != b.TwitchToken || a.TelegramToken != b.TelegramToken || a.FTPPass != b.FTPPass || a.Proxy != b.Proxy || !b.TelegramOn || !b.GotifyOn || b.TrashDays != 9 || !b.HasCookies {
		t.Errorf("settings: %+v", b)
	}
	same("channels", p.M.Store.Channels(), q.M.Store.Channels())
	for _, id := range []string{"global", p.M.Store.Channels()[0].ID} {
		path := store.CookiePath(q.M.Config.DataDir, id)
		if c, _ := os.ReadFile(path); string(c) != testCookies {
			t.Errorf("cookies of %s: %q", id, c)
		}
		if st, err := os.Stat(path); err != nil || st.Mode().Perm() != 0o600 {
			t.Errorf("cookies of %s can be read by others", id)
		}
	}
}

func TestBackupWithoutSecrets(t *testing.T) {
	p := full(t)
	file := makeBackup(t, p, map[string]any{"password": "ignored here"})
	if strings.Contains(file, "SECRET") {
		t.Fatalf("a secret in the readable file:\n%s", file)
	}
	for _, want := range []string{"--hls-live-edge 3", "room=5", `"720p"`} {
		if !strings.Contains(file, want) {
			t.Errorf("%s is not in the file", want)
		}
	}
	q, _ := apitest.New(t)
	v, code := send(t, q, "restore", map[string]any{"file": file})
	if code != 200 || len(v.Missing) != 3 || len(v.Missing[0].What) != 7 || len(v.Missing[1].What) != 7 {
		t.Fatal(code, v)
	}
	if s := q.M.Store.Settings(); s.TelegramOn || s.GotifyOn || s.DefaultQuality != "720p" || len(s.TelegramUsers) != 1 {
		t.Errorf("%+v", s)
	}
	// On the same panel nothing is lost.
	state := func() string {
		_, view := apitest.Call(t, p, "GET", "/api/settings", nil) // with the defaults
		s := p.M.Store.Settings()
		b, _ := json.Marshal([]any{string(view), s.TwitchToken, s.PatreonSession, s.GotifyToken, s.TelegramToken, s.FTPPass, s.Proxy, p.M.Store.Channels()})
		return string(b)
	}
	before := state()
	if v, code := send(t, p, "restore", map[string]any{"file": file, "remove": true}); code != 200 || len(v.Changed) != 2 || len(v.Extra) != 0 || len(v.Missing) != 0 {
		t.Fatal(code, v)
	}
	if after := state(); after != before {
		t.Errorf("changed:\n%s\n%s", before, after)
	}
	old := filepath.Join(p.M.Config.DataDir, "studio.json.before-restore")
	if st, err := os.Stat(old); err != nil || st.Mode().Perm() != 0o600 {
		t.Error("no private copy of the old settings")
	}
}

func TestRestoreMerges(t *testing.T) {
	p, _ := apitest.New(t)
	file := func(channels string) map[string]any {
		return map[string]any{"file": `{"app":"streamlink-studio","format":1,"data":{"settings":{},"channels":[` + channels + `]}}`}
	}
	apitest.Call(t, p, "POST", "/api/channels", map[string]any{"url": "https://www.twitch.tv/here", "oauth_token": "keep", "auth_mode": "custom", "auto_record": false})
	apitest.Call(t, p, "POST", "/api/channels", map[string]any{"url": "https://www.twitch.tv/extra", "auto_record": false})
	here := p.M.Store.Channels()[0]
	in := file(`{"id":"../../../evil","url":"https://www.twitch.tv/new","auto_record":false},{"id":"aaaaaaaaaaaa","url":"https://www.twitch.tv/here","name":"Named","auto_record":false}`)
	if v, code := send(t, p, "restore", in); code != 200 || len(v.New) != 1 || len(v.Changed) != 1 || len(v.Extra) != 1 {
		t.Fatal(code, v)
	}
	chs := p.M.Store.Channels()
	if len(chs) != 3 || chs[0].ID != here.ID || chs[0].Name != "Named" || chs[0].OAuthToken != "keep" || len(chs[2].ID) != 12 || strings.Contains(chs[2].ID, ".") {
		t.Fatalf("%+v", chs)
	}
	in["remove"] = true
	if _, code := send(t, p, "restore", in); code != 200 || len(p.M.Store.Channels()) != 2 {
		t.Fatal("the extra channel is still there")
	}
	// One bad channel: nothing at all changes.
	for _, bad := range []string{`{"url":"https://www.twitch.tv/good"},{"url":"https://www.twitch.tv/bad","check_interval":1}`, `{"name":"no link"}`, `5`} {
		if _, code := send(t, p, "restore", file(bad)); code != 400 || len(p.M.Store.Channels()) != 2 {
			t.Errorf("%s: %d", bad, code)
		}
	}
	for _, f := range []string{"", "hello", "{}"} {
		if v, code := send(t, p, "check", map[string]any{"file": f}); code != 400 || v.Error != "backup_file" {
			t.Errorf("%q: %d %v", f, code, v)
		}
	}
}

// An open page is not enough to take the secrets away.
func TestBackupAsksForPanelPassword(t *testing.T) {
	p := full(t)
	a := auth.New("admin", "panel-pass", t.TempDir())
	p.API = api.New(p.M, a, update.New(p.M.Store, p.M.Notes), p.Telegram, ftp.New(p.M))
	ask := func(pass string) (int, string) {
		code, b := apitest.Call(t, p, "POST", "/api/backup", map[string]any{"secrets": true, "password": "long enough", "panel_password": pass})
		return code, string(b)
	}
	if code, b := ask(""); code != 403 || !strings.Contains(b, "backup_panel") {
		t.Fatal(code, b)
	}
	if code, _ := ask("panel-pass"); code != 200 {
		t.Fatal(code)
	}
	for i := 0; i < 20; i++ {
		if code, _ := ask("wrong"); code == http.StatusTooManyRequests {
			return
		}
	}
	t.Fatal("the password can be guessed without end")
}
