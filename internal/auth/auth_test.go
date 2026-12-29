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
