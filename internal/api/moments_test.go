package api_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Karatells/streamlink-studio/internal/api/apitest"
	"github.com/Karatells/streamlink-studio/internal/chat"
	"github.com/Karatells/streamlink-studio/internal/studio"
	"github.com/Karatells/streamlink-studio/internal/testkit"
)

func TestMomentsAPIAndClips(t *testing.T) {
	a, rec := apitest.New(t)
	testkit.MakeSilentVideo(t, filepath.Join(rec, "s.mp4"), 240)
	if c, _ := apitest.Call(t, a, "GET", "/api/moments?ref=s.mp4", nil); c != 404 {
		t.Fatal("no chat -> 404", c)
	}
	var msgs []chat.Message
	for s := 0.0; s < 240; s += 4 {
		msgs = append(msgs, chat.Message{Offset: s, Kind: "msg", Text: "hi"})
	}
	for i := 0; i < 60; i++ {
		msgs = append(msgs, chat.Message{Offset: 120 + float64(i)*0.1, Kind: "msg", Text: "LUL LUL"})
	}
	testkit.WriteJSONL(t, filepath.Join(rec, "s.chat.jsonl"), msgs)
	c, raw := apitest.Call(t, a, "GET", "/api/moments?ref=s.mp4", nil)
	var res struct {
		Moments []chat.Moment `json:"moments"`
	}
	json.Unmarshal(raw, &res)
	if c != 200 || len(res.Moments) != 1 || res.Moments[0].Start > 120 || res.Moments[0].End < 120 {
		t.Fatal(c, string(raw))
	}
	for _, bad := range []string{"", "../x", "missing.mp4"} {
		if c, _ := apitest.Call(t, a, "GET", "/api/moments?ref="+bad, nil); c != 400 && c != 404 {
			t.Errorf("%q -> %d", bad, c)
		}
	}
	// clips go to a Saved folder
	os.MkdirAll(filepath.Join(a.M.Config.SavedDir, "clips"), 0o755)
	dest := "clips"
	c, raw = apitest.Call(t, a, "POST", "/api/moments/clip", map[string]any{"ref": "s.mp4", "dest": dest, "mode": "fast",
		"clips": []map[string]float64{{"start": 0, "end": 2}, {"start": 3, "end": 5}}})
	var jobs []studio.Job
	json.Unmarshal(raw, &jobs)
	if c != 202 || len(jobs) != 2 {
		t.Fatal(c, string(raw))
	}
	for _, j := range jobs {
		if r := apitest.WaitJob(t, a, j.ID); r.Status != "done" {
			t.Fatalf("%+v", r)
		}
	}
	es, _ := os.ReadDir(filepath.Join(a.M.Config.SavedDir, "clips"))
	if len(es) != 2 || !strings.HasPrefix(es[0].Name(), "s_moment_00-00-00") && !strings.HasPrefix(es[1].Name(), "s_moment_00-00-00") {
		t.Fatalf("%v", es)
	}
	if c, _ := apitest.Call(t, a, "POST", "/api/moments/clip", map[string]any{"ref": "s.mp4", "clips": []any{}}); c != 400 {
		t.Fatal(c)
	}
	if c, _ := apitest.Call(t, a, "POST", "/api/moments/clip", map[string]any{"ref": "s.mp4", "clips": []map[string]float64{{"start": 5, "end": 2}}}); c != 400 {
		t.Fatal(c)
	}
}
