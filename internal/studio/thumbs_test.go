package studio_test

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Karatells/streamlink-studio/internal/api/apitest"
	"github.com/Karatells/streamlink-studio/internal/testkit"
)

func TestThumbStripCachedAndShared(t *testing.T) {
	a, rec := apitest.New(t)
	testkit.MakeSilentVideo(t, filepath.Join(rec, "v.mp4"), 6)
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ { // concurrent requests share one render
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, raw := apitest.Call(t, a, "GET", "/api/thumb?ref=v.mp4", nil)
			if c != 200 || len(raw) < 500 || raw[0] != 0xFF || raw[1] != 0xD8 {
				t.Errorf("%d %d", c, len(raw))
			}
		}()
	}
	wg.Wait()
	es, _ := os.ReadDir(a.M.ThumbDir())
	if len(es) != 1 || !strings.HasSuffix(es[0].Name(), ".jpg") {
		t.Fatalf("%v", es)
	}
	// a changed file gets a new strip
	testkit.MakeSilentVideo(t, filepath.Join(rec, "v.mp4"), 6)
	ts := time.Now().Add(time.Hour)
	os.Chtimes(filepath.Join(rec, "v.mp4"), ts, ts)
	if c, _ := apitest.Call(t, a, "GET", "/api/thumb?ref=v.mp4", nil); c != 200 {
		t.Fatal(c)
	}
	if es, _ = os.ReadDir(a.M.ThumbDir()); len(es) != 2 {
		t.Fatalf("%v", es)
	}
}

func TestThumbSavedAndRefusals(t *testing.T) {
	a, rec := apitest.New(t)
	os.MkdirAll(filepath.Join(a.M.Config.SavedDir, "clips"), 0o755)
	testkit.MakeSilentVideo(t, filepath.Join(a.M.Config.SavedDir, "clips", "c.mp4"), 6)
	if c, _ := apitest.Call(t, a, "GET", "/api/thumb?ref="+url.QueryEscape("saved/clips/c.mp4"), nil); c != 200 {
		t.Fatal(c)
	}
	os.WriteFile(filepath.Join(rec, "junk.mp4"), []byte("not a video"), 0o644)
	for i := 0; i < 2; i++ { // second answer comes from the negative cache
		if c, _ := apitest.Call(t, a, "GET", "/api/thumb?ref=junk.mp4", nil); c != 404 {
			t.Fatal(c)
		}
	}
	for _, bad := range []string{"", "../x.mp4", "saved/../../etc/passwd", "missing.mp4", "notes.txt"} {
		if c, _ := apitest.Call(t, a, "GET", "/api/thumb?ref="+url.QueryEscape(bad), nil); c != 400 && c != 404 {
			t.Errorf("%q -> %d", bad, c)
		}
	}
	testkit.MakeSilentVideo(t, filepath.Join(rec, "live.mp4"), 6)
	a.M.PretendRecording("c1", "live.mp4", "live.mp4")
	if c, _ := apitest.Call(t, a, "GET", "/api/thumb?ref=live.mp4", nil); c != 404 {
		t.Fatal("active recording must not get a preview", c)
	}
}
