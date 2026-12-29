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
