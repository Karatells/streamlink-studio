package api_test

import (
	"strings"
	"testing"

	"github.com/Karatells/streamlink-studio/internal/api/apitest"
)

func TestFTPSettingsValidation(t *testing.T) {
	a, _ := apitest.New(t)
	if c, _ := apitest.Call(t, a, "PUT", "/api/settings", map[string]any{"ftp_on": true}); c != 400 {
		t.Fatal("enabling FTP without credentials must fail", c)
	}
	if c, _ := apitest.Call(t, a, "PUT", "/api/settings", map[string]any{"ftp_user": "u", "ftp_pass": "short"}); c != 400 {
		t.Fatal("short password accepted", c)
	}
	c, raw := apitest.Call(t, a, "PUT", "/api/settings", map[string]any{"ftp_on": true, "ftp_user": "u", "ftp_pass": "longenough1", "ftp_passive": "50000-50010", "ftp_public_ip": "203.0.113.5"})
	if c != 200 || strings.Contains(string(raw), "longenough1") || !strings.Contains(string(raw), `"has_ftp_pass":true`) || !strings.Contains(string(raw), `"ftp_port":2121`) {
		t.Fatal(c, string(raw))
	}
	if c, _ := apitest.Call(t, a, "PUT", "/api/settings", map[string]any{"ftp_public_ip": "not-an-ip"}); c != 400 {
		t.Fatal("bad ip", c)
	}
}

func TestTelegramAppSettingAndSignIn(t *testing.T) {
	p, _ := apitest.New(t)
	if code, _ := apitest.Call(t, p, "POST", "/api/telegram/login", map[string]any{"data": "user=%7B%22id%22%3A1%7D&hash=00"}); code != 403 {
		t.Fatalf("sign-in with the bot off: %d", code)
	}
	if code, _ := apitest.Call(t, p, "PUT", "/api/settings", map[string]any{"telegram_app_url": "http://studio.example.com"}); code != 400 {
		t.Fatalf("an address without HTTPS: %d", code)
	}
	code, body := apitest.Call(t, p, "PUT", "/api/settings", map[string]any{"telegram_app_url": "https://studio.example.com/"})
	if code != 200 || !strings.Contains(string(body), `"telegram_app_url":"https://studio.example.com"`) {
		t.Fatalf("%d %s", code, body)
	}
}
