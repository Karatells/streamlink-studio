package api_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Karatells/streamlink-studio/internal/api/apitest"
	"github.com/Karatells/streamlink-studio/internal/store"
	"github.com/Karatells/streamlink-studio/internal/testkit"
)

func TestMetricsAndHealth(t *testing.T) {
	p, _ := apitest.New(t)
	testkit.MakeVideo(t, filepath.Join(p.M.Config.RecDir, "v.mp4"), "red")
	p.M.Counters.Inc("streamlink_studio_checks_total", "result", "live")
	p.M.Notes.Notify("stream_live", "twitch", map[string]string{"channel": "bob"}, "")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	p.M.Run(ctx) // one pass of the poller

	c, raw := apitest.Call(t, p, "GET", "/metrics", nil)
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

	c, raw = apitest.Call(t, p, "GET", "/api/health", nil)
	if c != 200 || !strings.Contains(string(raw), `"id":"rec_dir","status":"ok"`) || !strings.Contains(string(raw), `"id":"poller","status":"ok"`) {
		t.Fatalf("health: %d %s", c, raw)
	}
}

func TestEventsAPIAndRecordingJournal(t *testing.T) {
	p, _ := apitest.New(t)
	ch := store.Channel{ID: "c1", URL: "https://twitch.tv/zed"}
	p.M.Log.Add(ch, "record", "error", "recording failed", "streamlink: error: no plugin")
	c, raw := apitest.Call(t, p, "GET", "/api/events?level=error", nil)
	if c != 200 || !strings.Contains(string(raw), "no plugin") || !strings.Contains(string(raw), `"platform":"twitch"`) {
		t.Fatalf("events: %d %s", c, raw)
	}
	if c, _ := apitest.Call(t, p, "DELETE", "/api/events", nil); c != 204 {
		t.Fatalf("clear: %d", c)
	}
	_, raw = apitest.Call(t, p, "GET", "/api/events", nil)
	if strings.Contains(string(raw), "no plugin") {
		t.Fatal("clear did not clear")
	}
}
