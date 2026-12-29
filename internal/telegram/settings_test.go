package telegram_test

import (
	"strings"
	"testing"

	"github.com/Karatells/streamlink-studio/internal/api/apitest"
	"github.com/Karatells/streamlink-studio/internal/telegram"
)

func TestTelegramSettingsAPIAndSecrecy(t *testing.T) {
	api, _ := apitest.New(t)
	f := telegram.NewFakeTG(t)
	api.Telegram.UseServer(f.URL())
	for _, body := range []map[string]any{
		{"telegram_token": "garbage"}, {"telegram_users": []int64{-5}}, {"telegram_on": true},
		{"telegram_types": []string{"bogus"}}, {"telegram_lang": "../x"},
	} {
		if c, _ := apitest.Call(t, api, "PUT", "/api/settings", body); c != 400 {
			t.Fatalf("%v: want 400, got %d", body, c)
		}
	}
	c, raw := apitest.Call(t, api, "PUT", "/api/settings", map[string]any{"telegram_token": telegram.TestToken, "telegram_users": []int64{5, 5, 7}, "telegram_control": true, "telegram_lang": "uk", "telegram_on": true})
	if c != 200 || strings.Contains(string(raw), telegram.TestToken) || !strings.Contains(string(raw), `"has_telegram_token":true`) || !strings.Contains(string(raw), `"telegram_users":[5,7]`) {
		t.Fatalf("put: %d %s", c, raw)
	}
	_, raw = apitest.Call(t, api, "GET", "/api/settings", nil)
	if strings.Contains(string(raw), telegram.TestToken) {
		t.Fatal("token leaked in settings view")
	}
	c, raw = apitest.Call(t, api, "POST", "/api/telegram/test", map[string]any{})
	if c != 200 || !strings.Contains(string(raw), "studio_bot") || !strings.Contains(string(raw), "[5,7]") {
		t.Fatalf("test: %d %s", c, raw)
	}
	bad := "999999:WRONGtokenWRONGtokenWRONGtokenWRONG1"
	c, raw = apitest.Call(t, api, "POST", "/api/telegram/test", map[string]any{"token": bad})
	if c != 502 || strings.Contains(string(raw), bad) {
		t.Fatalf("wrong token: %d %s", c, raw)
	}
	_, raw = apitest.Call(t, api, "GET", "/api/telegram", nil)
	if strings.Contains(string(raw), bad) || strings.Contains(string(raw), telegram.TestToken) {
		t.Fatalf("status leaks a token: %s", raw)
	}
	if c, _ := apitest.Call(t, api, "PUT", "/api/settings", map[string]any{"telegram_token": "", "telegram_on": false}); c != 200 {
		t.Fatal("clearing the token must work")
	}
}
