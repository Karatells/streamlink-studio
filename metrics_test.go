package main

import (
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Karatells/streamlink-studio/internal/store"
	"github.com/Karatells/streamlink-studio/internal/testkit"
)

func TestMetricsAndHealth(t *testing.T) {
	api, _ := testAPI(t)
	testkit.MakeVideo(t, filepath.Join(api.m.cfg.RecDir, "v.mp4"), "red")
	api.m.cnt.Inc("streamlink_studio_checks_total", "result", "live")
	api.m.notes.Notify("stream_live", "twitch", map[string]string{"channel": "bob"}, "")
	api.m.lastTick.Store(time.Now().UnixNano())

	c, raw := call(t, api, "GET", "/metrics", nil)
	if c != 200 {
		t.Fatalf("metrics: %d", c)
	}
	body := string(raw)
	for _, want := range []string{
		"# TYPE streamlink_studio_build_info gauge", "streamlink_studio_library_files 1",
		`streamlink_studio_channels_by_status{status="offline"} 0`,
		`streamlink_studio_checks_total{result="live"} 1`,
		`streamlink_studio_notifications_total{type="stream_live"} 1`,
		"streamlink_studio_health_status ", "go_goroutines ",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("metrics miss %q:\n%s", want, body)
		}
	}
	// every TYPE line appears once per metric name (Prometheus rejects duplicates)
	seen := map[string]bool{}
	for _, l := range strings.Split(body, "\n") {
		if strings.HasPrefix(l, "# TYPE ") {
			if seen[l] {
				t.Fatalf("duplicate %s", l)
			}
			seen[l] = true
		}
	}

	c, raw = call(t, api, "GET", "/api/health", nil)
	if c != 200 || !strings.Contains(string(raw), `"id":"rec_dir","status":"ok"`) || !strings.Contains(string(raw), `"id":"poller","status":"ok"`) {
		t.Fatalf("health: %d %s", c, raw)
	}
}

func TestHealthzStalls(t *testing.T) {
	api, _ := testAPI(t)
	rec := httptest.NewRecorder()
	api.healthz(rec, httptest.NewRequest("GET", "/healthz", nil))
	if rec.Code != 200 {
		t.Fatalf("fresh process must be healthy: %d", rec.Code)
	}
	api.m.lastTick.Store(time.Now().Add(-2 * time.Minute).UnixNano())
	rec = httptest.NewRecorder()
	api.healthz(rec, httptest.NewRequest("GET", "/healthz", nil))
	if rec.Code != 503 {
		t.Fatalf("stalled poller must fail the probe: %d", rec.Code)
	}
}

func TestEventsAPIAndRecordingJournal(t *testing.T) {
	api, _ := testAPI(t)
	ch := store.Channel{ID: "c1", URL: "https://twitch.tv/zed"}
	api.m.elog.Add(ch, "record", "error", "recording failed", "streamlink: error: no plugin")
	c, raw := call(t, api, "GET", "/api/events?level=error", nil)
	if c != 200 || !strings.Contains(string(raw), "no plugin") || !strings.Contains(string(raw), `"platform":"twitch"`) {
		t.Fatalf("events: %d %s", c, raw)
	}
	if c, _ := call(t, api, "DELETE", "/api/events", nil); c != 204 {
		t.Fatalf("clear: %d", c)
	}
	_, raw = call(t, api, "GET", "/api/events", nil)
	if strings.Contains(string(raw), "no plugin") {
		t.Fatal("clear did not clear")
	}
}
