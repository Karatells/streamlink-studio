package studio_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Karatells/streamlink-studio/internal/api/apitest"
	"github.com/Karatells/streamlink-studio/internal/store"
	"github.com/Karatells/streamlink-studio/internal/streamlink"
	"github.com/Karatells/streamlink-studio/internal/studio"
	"github.com/Karatells/streamlink-studio/internal/testkit"
)

func types(a *apitest.Panel) []string {
	items, _ := a.M.Notes.List() // newest first
	out := make([]string, 0, len(items))
	for i := len(items) - 1; i >= 0; i-- {
		out = append(out, items[i].Type)
	}
	return out
}

func TestStreamEvents(t *testing.T) {
	a, _ := apitest.New(t)
	ch := store.Channel{ID: "c1", URL: "https://www.twitch.tv/bob", Name: "bob"}
	a.M.Store.PutChannel(ch)
	m := a.M
	check := func(r streamlink.CheckResult) {
		m.ApplyCheck(ch, r)
	}

	check(streamlink.CheckResult{Live: true}) // already live when the app starts: no notification
	if got := types(a); len(got) != 0 {
		t.Fatalf("startup: %v", got)
	}
	check(streamlink.CheckResult{}) // offline -> ended
	check(streamlink.CheckResult{}) // still offline: nothing new
	check(streamlink.CheckResult{Live: true})
	check(streamlink.CheckResult{Live: true}) // still live: nothing new
	if got := strings.Join(types(a), ","); got != "stream_ended,stream_live" {
		t.Fatalf("events: %s", got)
	}
	items, _ := m.Notes.List()
	if items[0].Platform != "twitch" || items[0].Params["channel"] != "bob" {
		t.Fatalf("params: %+v", items[0])
	}
	check(streamlink.CheckResult{AuthError: true, Error: "401"})
	check(streamlink.CheckResult{AuthError: true, Error: "401"}) // same state: one notification
	n := 0
	for _, x := range types(a) {
		if x == "auth_error" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("auth_error x%d", n)
	}
}

func TestJobNotifications(t *testing.T) {
	a, rec := apitest.New(t)
	testkit.MakeVideo(t, filepath.Join(rec, "v.mkv"), "red")
	a.M.SetMeta([]string{"v.mkv"}, studio.RecMeta{Streamer: "bob", Started: time.Now()})
	_, b := apitest.Call(t, a, "POST", "/api/recordings/v.mkv/convert", nil)
	var j studio.Job
	json.Unmarshal(b, &j)
	apitest.WaitJob(t, a, j.ID)
	time.Sleep(100 * time.Millisecond)
	if got := strings.Join(types(a), ","); got != "job_started,job_done" {
		t.Fatalf("events: %s", got)
	}
	// a failing job
	os.WriteFile(filepath.Join(rec, "bad.mkv"), []byte("not a video"), 0o644)
	_, b = apitest.Call(t, a, "POST", "/api/recordings/bad.mkv/convert", nil)
	json.Unmarshal(b, &j)
	apitest.WaitJob(t, a, j.ID)
	time.Sleep(100 * time.Millisecond)
	items, _ := a.M.Notes.List()
	if items[0].Type != "job_failed" || items[0].Params["error"] == "" || items[0].Level != "error" {
		t.Fatalf("failed event: %+v", items[0])
	}
}
