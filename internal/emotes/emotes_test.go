package emotes

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const gif = "GIF89a\x01\x00\x01\x00\x00\x00\x00;"

// services answers instead of all sites; answers can be changed while it runs.
type services struct {
	mu   sync.Mutex
	data map[string]string
	hits map[string]int
}

func (f *services) set(k, v string) { f.mu.Lock(); f.data[k] = v; f.mu.Unlock() }
func (f *services) count(k string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.hits[k]
}

func open(t *testing.T, dir string, on *bool) (*Store, *services) {
	t.Helper()
	f := &services{hits: map[string]int{}, data: map[string]string{
		"7tv.io/v3/emote-sets/global":                           `{"emotes":[{"id":"G1","name":"EZ"},{"id":"../x","name":"evil"}]}`,
		"7tv.io/v3/users/twitch/42":                             `{"id":"42","emote_set":{"emotes":[{"id":"S1","name":"KEKW"},{"id":"S2","name":"Both"}]}}`,
		"api.betterttv.net/3/cached/emotes/global":              `[{"id":"B0","code":":tf:"}]`,
		"api.betterttv.net/3/cached/users/twitch/42":            `{"channelEmotes":[{"id":"B1","code":"Both"}],"sharedEmotes":[{"id":"B2","code":"catJAM"}]}`,
		"api.frankerfacez.com/v1/set/global":                    `{"default_sets":[3],"sets":{"3":{"emoticons":[{"id":9,"name":"ZreknarF"}]},"4":{"emoticons":[{"id":8,"name":"Private"}]}}}`,
		"api.frankerfacez.com/v1/room/bob":                      `{"sets":{"7":{"emoticons":[{"id":5,"name":"Move","animated":{"1":"x"}}]}}}`,
		"static-cdn.jtvnw.net/emoticons/v2/25/default/dark/2.0": gif,
		"cdn.7tv.app/emote/S1/2x.webp":                          gif,
		"cdn.betterttv.net/emote/B2/2x.webp":                    "<html>not a picture",
	}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		k := strings.TrimPrefix(r.URL.Path, "/")
		f.mu.Lock()
		f.hits[k]++
		v, ok := f.data[k]
		f.mu.Unlock()
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(v))
	}))
	t.Cleanup(srv.Close)
	s := Open(dir, func() bool { return *on })
	s.Base = srv.URL
	s.RoomID = func(context.Context, string) (string, error) { return "42", nil }
	return s, f
}

func TestNames(t *testing.T) {
	dir, on := t.TempDir(), true
	s, f := open(t, dir, &on)
	got := s.Names(context.Background(), "bob")
	for name, want := range map[string]string{"EZ": "7tv/G1", "KEKW": "7tv/S1", "Both": "7tv/S2", "catJAM": "bttv/B2", ":tf:": "bttv/B0", "ZreknarF": "ffz/9", "Move": "ffz/5a", "Private": "", "evil": ""} {
		if got[name] != want {
			t.Errorf("%s = %q, want %q", name, got[name], want)
		}
	}
	s.Names(context.Background(), "bob")
	if n := f.count("7tv.io/v3/users/twitch/42"); n != 1 {
		t.Errorf("the list was fetched %d times", n)
	}

	// after a restart, with an emote removed from the channel: old recordings still have it
	s, f = open(t, dir, &on)
	f.set("7tv.io/v3/users/twitch/42", `{"emote_set":{"emotes":[{"id":"S9","name":"New"}]}}`)
	s.mu.Lock()
	s.listLocked("bob").Updated = time.Time{}
	s.mu.Unlock()
	if got = s.Names(context.Background(), "bob"); got["KEKW"] != "7tv/S1" || got["New"] != "7tv/S9" {
		t.Errorf("after a change: KEKW=%q New=%q", got["KEKW"], got["New"])
	}
	on = false
	if got = s.Names(context.Background(), "bob"); len(got) != 0 {
		t.Errorf("switched off, but %d names", len(got))
	}
	on = true
	if got = s.Names(context.Background(), "../bob"); len(got) != 0 {
		t.Error("a wrong login was accepted")
	}
}

func TestImage(t *testing.T) {
	dir, on := t.TempDir(), true
	s, f := open(t, dir, &on)
	const addr = "static-cdn.jtvnw.net/emoticons/v2/25/default/dark/2.0"
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if b, typ, err := s.Image(context.Background(), "twitch", "25"); err != nil || typ != "image/gif" || string(b) != gif {
				t.Errorf("%q %s %v", b, typ, err)
			}
		}()
	}
	wg.Wait()
	if n := f.count(addr); n != 1 {
		t.Errorf("fetched %d times", n)
	}
	for _, x := range [][2]string{{"twitch", "../../studio"}, {"twitch", ".."}, {"sets", "bob"}, {"twitch", ""}, {"bttv", "B2"}, {"7tv", "none"}} {
		if _, _, err := s.Image(context.Background(), x[0], x[1]); err == nil {
			t.Errorf("%v was served", x)
		}
	}
	s.Image(context.Background(), "7tv", "none")
	if n := f.count("cdn.7tv.app/emote/none/2x.webp"); n != 1 {
		t.Errorf("a missing picture was asked for %d times", n)
	}
	on = false // what is on the disk stays, nothing new is fetched
	if _, _, err := s.Image(context.Background(), "twitch", "25"); err != nil {
		t.Error(err)
	}
	if _, _, err := s.Image(context.Background(), "7tv", "S1"); err == nil {
		t.Error("fetched although it is switched off")
	}
}

func TestSeen(t *testing.T) {
	dir, on := t.TempDir(), true
	s, _ := open(t, dir, &on)
	s.RoomID = nil // the chat itself names the channel
	s.Seen("bob", "42", "", nil)
	wait(t, func() bool { s.mu.Lock(); defer s.mu.Unlock(); return !s.listLocked("bob").Updated.IsZero() })
	s.Seen("bob", "42", "Kappa hello KEKW", map[string]string{"Kappa": "25"})
	for _, p := range []string{"twitch/25", "7tv/S1"} {
		wait(t, func() bool { _, err := os.Stat(filepath.Join(dir, p)); return err == nil })
	}
	if got := s.Names(context.Background(), "bob"); got["Kappa"] != "twitch/25" {
		t.Errorf("Kappa = %q", got["Kappa"])
	}
	wait(t, func() bool { s.mu.Lock(); defer s.mu.Unlock(); return !s.working })
}

func wait(t *testing.T, ok func() bool) {
	t.Helper()
	for range 500 {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timeout")
}
