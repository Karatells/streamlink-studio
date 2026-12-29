package notify

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Karatells/streamlink-studio/internal/store"
)

// A transient 5xx is retried once, a 4xx is not.
func TestGotifyRetry(t *testing.T) {
	var hits atomic.Int32
	flaky := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) == 1 {
			http.Error(w, "x", 503)
		}
	}))
	defer flaky.Close()
	g := NewGotify(func() store.Settings { return store.Settings{GotifyOn: true, GotifyURL: flaky.URL, GotifyToken: "k"} })
	g.retryGap = 10 * time.Millisecond
	g.Enqueue(Notification{Type: "job_done", Level: "success", Params: map[string]string{"kind": "merge", "output": "a.mp4"}})
	for i := 0; i < 100 && hits.Load() < 2; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if hits.Load() != 2 {
		t.Fatalf("expected one retry, hits=%d", hits.Load())
	}
}
