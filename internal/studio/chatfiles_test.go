package studio_test

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Karatells/streamlink-studio/internal/api/apitest"
	"github.com/Karatells/streamlink-studio/internal/chat"
	"github.com/Karatells/streamlink-studio/internal/fsutil"
	"github.com/Karatells/streamlink-studio/internal/studio"
	"github.com/Karatells/streamlink-studio/internal/testkit"
)

func TestMergeJoinsChatAndRemovesSources(t *testing.T) {
	a, rec := apitest.New(t)
	base := time.Date(2026, 11, 1, 10, 0, 0, 0, time.Local)
	for i, n := range []string{"one", "two"} {
		testkit.MakeVideo(t, filepath.Join(rec, n+".mp4"), "red")
		a.M.SetMeta([]string{n + ".mp4"}, studio.RecMeta{Streamer: "bob", Started: base.Add(time.Duration(i) * time.Hour)})
		msgs := []chat.Message{{Offset: 1, Kind: "msg", Name: n, Text: "hi"}}
		testkit.WriteFile(t, filepath.Join(rec, n+".chat.txt"), "# Chat of "+n+"\n\n"+msgs[0].TxtLine())
		testkit.WriteJSONL(t, filepath.Join(rec, n+".chat.jsonl"), msgs)
		testkit.WriteFile(t, filepath.Join(rec, n+".chat.srt"), "1\n00:00:01,000 --> 00:00:07,000\n"+n+": hi\n\n")
	}
	c, raw := apitest.Call(t, a, "POST", "/api/recordings/merge", map[string]any{"names": []string{"one.mp4", "two.mp4"}, "delete_sources": true})
	if c != 202 {
		t.Fatal(c, string(raw))
	}
	var j studio.Job
	_ = json.Unmarshal(raw, &j)
	if r := apitest.WaitJob(t, a, j.ID); r.Status != "done" {
		t.Fatalf("%+v", r)
	}
	testkit.WaitFor(t, "sources to be removed", func() bool { return !fsutil.Exists(filepath.Join(rec, "two.chat.srt")) })
	if got := chatFilesIn(rec); len(got) != 3 || fsutil.Exists(filepath.Join(rec, "one.mp4")) {
		t.Fatalf("only the merged chat may remain: %v", got)
	}
	stem := filepath.Join(rec, chat.Stem(j.Output))
	if txt := testkit.ReadFile(t, stem+".chat.txt"); txt != "# Chat of one\n\n[00:00:01] one: hi\n[00:00:03] two: hi\n" {
		t.Fatalf("txt:\n%s", txt)
	}
	msgs, err := chat.ReadJSONL(stem + ".chat.jsonl")
	if err != nil || len(msgs) != 2 || msgs[0].Offset != 1 || msgs[1].Offset < 2.9 || msgs[1].Offset > 3.2 {
		t.Fatalf("jsonl: %v %+v", err, msgs)
	}
	if srt := testkit.ReadFile(t, stem+".chat.srt"); !strings.HasPrefix(srt, "1\n00:00:01,000 --> 00:00:07,000\none: hi\n\n2\n00:00:03,") {
		t.Fatalf("srt:\n%s", srt)
	}
}

func TestCompressCarriesChat(t *testing.T) {
	a, rec := apitest.New(t)
	for _, n := range []string{"r.ts", "k.mp4"} {
		mkBigVideo(t, filepath.Join(rec, n))
		testkit.WriteFile(t, filepath.Join(rec, chat.Stem(n)+".chat.txt"), "c")
	}
	run := func(name string, replace bool) {
		c, raw := apitest.Call(t, a, "POST", "/api/recordings/compress", map[string]any{"names": []string{name}, "level": "strong", "replace": replace})
		if c != 202 {
			t.Fatal(c, string(raw))
		}
		var jobs []studio.Job
		_ = json.Unmarshal(raw, &jobs)
		if j := apitest.WaitJob(t, a, jobs[0].ID); j.Status != "done" {
			t.Fatalf("%+v", j)
		}
	}
	run("r.ts", true)
	testkit.WaitFor(t, "chat to move", func() bool { return fsutil.Exists(filepath.Join(rec, "r_compressed.chat.txt")) })
	if fsutil.Exists(filepath.Join(rec, "r.ts")) || fsutil.Exists(filepath.Join(rec, "r.chat.txt")) {
		t.Fatal("the original and its chat must be gone")
	}
	run("k.mp4", false)
	testkit.WaitFor(t, "chat to be copied", func() bool { return fsutil.Exists(filepath.Join(rec, "k_compressed.chat.txt")) })
	if !fsutil.Exists(filepath.Join(rec, "k.chat.txt")) {
		t.Fatal("the original keeps its chat")
	}
}

func TestBusyFilesCannotBeDeletedOrMoved(t *testing.T) {
	a, rec := apitest.New(t)
	for _, n := range []string{"in.mp4", "out.mp4", "src2.mp4", "free.mp4"} {
		testkit.WriteFile(t, filepath.Join(rec, n), "v")
	}
	saved := a.M.Config.SavedDir
	testkit.WriteFile(t, filepath.Join(saved, "Dir", "s.mp4"), "v")
	j := a.M.NewMergeJob("out.mp4", "in.mp4", "src2.mp4", "saved/Dir/s.mp4")

	for _, n := range []string{"in.mp4", "out.mp4", "src2.mp4"} {
		if c, _ := apitest.Call(t, a, "DELETE", "/api/recordings/"+n, nil); c != 409 {
			t.Errorf("DELETE %s: %d", n, c)
		}
		if a.M.DeleteForever(n) == nil {
			t.Errorf("%s was deleted", n)
		}
	}
	_, raw := apitest.Call(t, a, "POST", "/api/recordings/delete", map[string]any{"names": []string{"src2.mp4", "free.mp4"}})
	if !strings.Contains(string(raw), `"deleted":["free.mp4"]`) || !strings.Contains(string(raw), `"failed":["src2.mp4"]`) {
		t.Errorf("bulk: %s", raw)
	}
	for _, p := range []string{"Dir", "Dir/s.mp4"} {
		if res := a.M.DeleteSaved([]string{p}); len(res.Failed) != 1 {
			t.Errorf("deleted %s", p)
		}
		if _, err := a.M.RenameSaved(p, "x.mp4"); err == nil {
			t.Errorf("renamed %s", p)
		}
		if a.M.MoveRenameSaved(p, "y.mp4") == nil {
			t.Errorf("moved %s over FTP", p)
		}
	}
	a.M.SetJob(j, func(j *studio.Job) { j.Status = "done" })
	if c, _ := apitest.Call(t, a, "DELETE", "/api/recordings/in.mp4", nil); c != 204 {
		t.Errorf("a finished job must release the file: %d", c)
	}
	if res := a.M.DeleteSaved([]string{"Dir"}); len(res.Failed) != 0 {
		t.Errorf("%+v", res)
	}
}
