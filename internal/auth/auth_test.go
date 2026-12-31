package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMetricsBearerToken(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("STUDIO_METRICS_TOKEN", "scrape-me")
	a := New("admin", "pw", dir)
	h := a.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("data")) }))
	do := func(path, authz string) int {
		req := httptest.NewRequest("GET", path, nil)
		if authz != "" {
			req.Header.Set("Authorization", authz)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	if do("/metrics", "") == 200 {
		t.Fatal("anonymous must be rejected")
	}
	if do("/metrics", "Bearer wrong") == 200 {
		t.Fatal("wrong token must be rejected")
	}
	if do("/metrics", "Bearer scrape-me") != 200 {
		t.Fatal("token should open /metrics")
	}
	if do("/api/state", "Bearer scrape-me") == 200 {
		t.Fatal("token must not open anything but /metrics")
	}
}

func TestAppSession(t *testing.T) {
	a := New("admin", "pw", t.TempDir())
	ok, control := true, true
	a.AppAccess = func(uid int64) (bool, bool) { return ok && uid == 7, control }
	h := a.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("data")) }))
	w := httptest.NewRecorder()
	a.AppLogin(w, httptest.NewRequest("POST", "/api/telegram/login", nil), 7)
	c := w.Result().Cookies()[0]
	if !c.HttpOnly || !c.Secure || !c.Partitioned || c.SameSite != http.SameSiteNoneMode {
		t.Fatalf("cookie: %v", c)
	}
	do := func(name, method, path, origin string) int {
		req := httptest.NewRequest(method, path, nil)
		req.AddCookie(&http.Cookie{Name: name, Value: c.Value})
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	want := func(what string, got, want int) {
		t.Helper()
		if got != want {
			t.Errorf("%s: %d, want %d", what, got, want)
		}
	}
	want("look", do(c.Name, "GET", "/api/state", ""), 200)
	want("change", do(c.Name, "PUT", "/api/settings", ""), 200)
	want("change from another site", do(c.Name, "PUT", "/api/settings", "https://evil.example"), 403)
	want("as an ordinary session", do(cookieName, "GET", "/api/state", ""), 401)
	control = false
	want("look only", do(c.Name, "GET", "/api/state", ""), 200)
	want("change, look only", do(c.Name, "PUT", "/api/settings", ""), 403)
	want("delete, look only", do(c.Name, "DELETE", "/api/watched", ""), 403)
	want("progress, look only", do(c.Name, "PUT", "/api/watched", ""), 200)
	ok = false // taken off the list
	want("removed", do(c.Name, "GET", "/api/state", ""), 401)
}
