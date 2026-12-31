package studio_test

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/Karatells/streamlink-studio/internal/api/apitest"
	"github.com/Karatells/streamlink-studio/internal/studio"
	"github.com/Karatells/streamlink-studio/internal/testkit"
)

func watched(t *testing.T, a *apitest.Panel, ref string) *studio.Watched {
	t.Helper()
	for _, i := range a.M.Library() {
		if i.Ref == ref {
			return i.Watched
		}
	}
	t.Fatal("not in the library: " + ref)
	return nil
}

func TestWatchHistory(t *testing.T) {
	a, rec := apitest.New(t)
	testkit.WriteFile(t, filepath.Join(rec, "a.mp4"), "x")
	put := func(ref string, pos, dur float64) int {
		c, _ := apitest.Call(t, a, "PUT", "/api/watched", map[string]any{"ref": ref, "pos": pos, "dur": dur})
		return c
	}
	if c := put("a.mp4", 1200, 3600); c != 204 {
		t.Fatal(c)
	}
	if w := watched(t, a, "a.mp4"); w == nil || w.Pos != 1200 || w.Dur != 3600 || w.Done {
		t.Fatalf("%+v", w)
	}
	for _, c := range []int{put("none.mp4", 5, 10), put("../studio.json", 5, 10), put("a.mp4", -1, 10), put("a.mp4", 5, 0)} {
		if c < 400 {
			t.Error("accepted", c)
		}
	}

	// the position belongs to the video, whatever happens to the file
	_, raw := apitest.Call(t, a, "POST", "/api/library/rename", map[string]string{"ref": "a.mp4", "name": "b.mp4"})
	if w := watched(t, a, "b.mp4"); w == nil || w.Pos != 1200 {
		t.Fatal("rename", string(raw), w)
	}
	apitest.Call(t, a, "POST", "/api/recordings/save", map[string]any{"names": []string{"b.mp4"}, "dest": ""})
	if w := watched(t, a, "saved/b.mp4"); w == nil || w.Pos != 1200 {
		t.Fatal("keep", w)
	}
	_, raw = apitest.Call(t, a, "POST", "/api/library/delete", map[string]any{"refs": []string{"saved/b.mp4"}})
	var del struct{ Trash []string }
	_ = json.Unmarshal(raw, &del)
	apitest.Call(t, a, "POST", "/api/trash/restore", map[string]any{"ids": del.Trash})
	if w := watched(t, a, "saved/b.mp4"); w == nil || w.Pos != 1200 {
		t.Fatal("trash", string(raw), w)
	}

	put("saved/b.mp4", 3570, 3600)
	if w := watched(t, a, "saved/b.mp4"); w == nil || !w.Done {
		t.Fatal("not seen to the end", w)
	}
	put("saved/b.mp4", 1, 3600)
	if w := watched(t, a, "saved/b.mp4"); w != nil {
		t.Fatal("the beginning is remembered", w)
	}

	// switched off: nothing is shown or saved
	put("saved/b.mp4", 100, 3600)
	apitest.Call(t, a, "PUT", "/api/settings", map[string]any{"watch_history": false})
	put("saved/b.mp4", 200, 3600)
	if w := watched(t, a, "saved/b.mp4"); w != nil {
		t.Fatal("shown although switched off", w)
	}
	apitest.Call(t, a, "PUT", "/api/settings", map[string]any{"watch_history": true})
	if w := watched(t, a, "saved/b.mp4"); w == nil || w.Pos != 100 {
		t.Fatal("saved although switched off", w)
	}
	if c, _ := apitest.Call(t, a, "DELETE", "/api/watched", nil); c != 204 || watched(t, a, "saved/b.mp4") != nil {
		t.Fatal("history not cleared", c)
	}
}

func TestClipIsNotWatched(t *testing.T) {
	a, rec := apitest.New(t)
	testkit.MakeVideo(t, filepath.Join(rec, "a.mp4"), "red")
	a.M.SetWatched("a.mp4", 1, 2)
	j, err := a.M.Trim("a.mp4", 0, 1, "fast", nil)
	if err != nil {
		t.Fatal(err)
	}
	apitest.WaitJob(t, a, j.ID)
	if watched(t, a, "a.mp4") == nil || watched(t, a, j.Output) != nil {
		t.Fatal("the clip took over the position")
	}
}

// What was watched during the recording is continued in the finished video.
func TestWatchedDuringRecording(t *testing.T) {
	a, rec := apitest.New(t)
	makeTS(t, filepath.Join(rec, "r.ts"), 10, 20)
	a.M.PretendRecording("x", "r.ts", "r.mp4")
	if err := a.M.SetWatched("r.ts", 10, 10); err != nil {
		t.Fatal(err)
	}
	if w := watched(t, a, "r.ts"); w == nil || w.Done {
		t.Fatalf("%+v", w)
	}
	a.M.PretendRecording("x", "", "")
	act := studio.ActiveRec{Tmp: "r.ts", Final: "r.mp4"}
	act.AddPart(0, act.Meta.Started)
	a.M.Finalize(act)
	if w := watched(t, a, "r.mp4"); w == nil || w.Pos != 10 || w.Dur < 19 {
		t.Fatalf("%+v", w)
	}
}
