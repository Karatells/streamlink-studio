package telegram

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

func signApp(token string, uid int64, at time.Time) url.Values {
	q := url.Values{"auth_date": {fmt.Sprint(at.Unix())}, "query_id": {"AAE"}, "signature": {"x_y-z"},
		"user": {fmt.Sprintf(`{"id":%d,"first_name":"Ann & Bob"}`, uid)}}
	var l []string
	for k, v := range q {
		l = append(l, k+"="+v[0])
	}
	slices.Sort(l)
	mac := func(key []byte, s string) []byte {
		h := hmac.New(sha256.New, key)
		h.Write([]byte(s))
		return h.Sum(nil)
	}
	q.Set("hash", hex.EncodeToString(mac(mac([]byte("WebAppData"), token), strings.Join(l, "\n"))))
	return q
}

func (p *panel) setApp(t *testing.T, u string) {
	t.Helper()
	s := p.m.Store.Settings()
	s.TelegramAppURL = u
	if err := p.m.Store.SetSettings(s); err != nil {
		t.Fatal(err)
	}
}

func TestAppSignIn(t *testing.T) {
	p, _ := setupTG(t, false, 111)
	now := time.Now()
	check := func(name string, q url.Values, want error) {
		t.Helper()
		id, err := p.tg.AppUser(q.Encode(), now)
		if !errors.Is(err, want) || (want == nil) != (id == 111) {
			t.Errorf("%s: %d %v, want %v", name, id, err, want)
		}
	}
	good := signApp(tgTestToken, 111, now)
	check("no address", good, errAppOff)
	p.setApp(t, "https://studio.example.com")
	check("good", good, nil)
	check("a stranger", signApp(tgTestToken, 999, now), errAppDenied)
	check("another bot", signApp("123456:"+strings.Repeat("x", 35), 111, now), errAppData)
	check("old", signApp(tgTestToken, 111, now.Add(-2*time.Hour)), errAppExpired)
	check("from the future", signApp(tgTestToken, 111, now.Add(time.Hour)), errAppExpired)
	check("empty", url.Values{}, errAppData)
	forged := signApp(tgTestToken, 999, now)
	forged.Set("user", good.Get("user"))
	check("forged", forged, errAppData)
	twice := signApp(tgTestToken, 111, now)
	twice.Add("user", `{"id":999}`)
	check("twice", twice, errAppData)

	if ok, control := p.tg.AppAccess(111); !ok || control {
		t.Error("a bot that only shows must give a panel that only shows")
	}
	if ok, _ := p.tg.AppAccess(999); ok {
		t.Error("a stranger has access")
	}
	s := p.m.Store.Settings()
	s.TelegramOn = false
	_ = p.m.Store.SetSettings(s)
	if ok, _ := p.tg.AppAccess(111); ok {
		t.Error("access with the bot switched off")
	}
	check("bot off", good, errAppOff)
}

func TestCleanAppURL(t *testing.T) {
	for in, want := range map[string]string{"": "", " https://a.example/ ": "https://a.example", "HTTPS://a.example:8443/studio/": "https://a.example:8443/studio"} {
		if got, err := CleanAppURL(in); err != nil || got != want {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	for _, in := range []string{"http://a.example", "a.example", "https://", "https://u:p@a.example", "https://a.example/?x=1", "https://a.example/#x", "javascript:alert(1)"} {
		if _, err := CleanAppURL(in); err == nil {
			t.Errorf("%q was accepted", in)
		}
	}
}

func TestAppButtons(t *testing.T) {
	p, f := setupTG(t, true, 111, 222)
	ctx := context.Background()
	home := func() string {
		p.tg.handle(msg(111, 111, "private", "/menu"))
		s := f.sent()
		return s[len(s)-1].buttons()
	}
	menu := func() (out []tgCall) {
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, c := range f.calls {
			if c.Method == "setChatMenuButton" {
				out = append(out, c)
			}
		}
		f.calls = nil
		return
	}
	kind := func(c tgCall) string { return fmt.Sprint(c.P["chat_id"], c.P["menu_button"]) }

	if strings.Contains(home(), "web_app") {
		t.Fatal("a button of the Mini App without an address")
	}
	p.setApp(t, "https://studio.example.com/s")
	p.tg.appSync(ctx, p.m.Store.Settings())
	p.tg.appSync(ctx, p.m.Store.Settings())
	if c := menu(); len(c) != 2 || !strings.Contains(kind(c[0]), "https://studio.example.com/s/tg.html") {
		t.Fatalf("menu buttons: %v", c)
	}
	if !strings.Contains(home(), `"web_app":{"url":"https://studio.example.com/s/tg.html"}`) {
		t.Fatal("no button in the menu: " + home())
	}
	if u := p.tg.appVideo(p.m.Store.Settings(), "saved/a b&c.mp4"); u != "https://studio.example.com/s/tg.html?to=%2Fvideo%3Fref%3Dsaved%252Fa%2520b%2526c.mp4" {
		t.Fatal(u)
	}

	s := p.m.Store.Settings() // somebody is taken off the list
	s.TelegramUsers = []int64{111}
	_ = p.m.Store.SetSettings(s)
	menu()
	p.tg.appSync(ctx, s)
	if c := menu(); len(c) != 2 || !strings.HasPrefix(kind(c[0]), "222") || !strings.Contains(kind(c[0]), "default") {
		t.Fatalf("the button of a removed person stays: %v", c)
	}

	f.reject = func(method string, _ map[string]any) string {
		if method == "setChatMenuButton" {
			return "Bad Request: menu button Web App URL is invalid"
		}
		return ""
	}
	p.setApp(t, "https://localhost")
	p.tg.appSync(ctx, p.m.Store.Settings())
	if strings.Contains(home(), "web_app") {
		t.Fatal("a refused address is still used in messages")
	}
	f.reject = nil
	p.setApp(t, "")
	menu()
	p.tg.appSync(ctx, p.m.Store.Settings())
	if c := menu(); len(c) != 1 || !strings.Contains(kind(c[0]), "default") {
		t.Fatalf("the button stays after the address was removed: %v", c)
	}
}
