package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Karatells/streamlink-studio/internal/fsutil"
)

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestTelegramDeleteRemovesChat(t *testing.T) {
	api, _ := setupTG(t, true, 111)
	rec := api.m.cfg.RecDir
	writeFile(t, filepath.Join(rec, "a.mp4"), "v")
	writeFile(t, filepath.Join(rec, "a.chat.txt"), "c")
	if err := api.tg.deleteRecording("a.mp4"); err != nil {
		t.Fatal(err)
	}
	if fsutil.Exists(filepath.Join(rec, "a.mp4")) || fsutil.Exists(filepath.Join(rec, "a.chat.txt")) {
		t.Fatal("the video and its chat must be gone")
	}
}

func TestFTPRenameMovesChat(t *testing.T) {
	a, addr := startFTP(t, nil)
	saved := a.m.cfg.SavedDir
	writeFile(t, filepath.Join(saved, "a.mp4"), "v")
	writeFile(t, filepath.Join(saved, "a.chat.txt"), "c")
	writeFile(t, filepath.Join(saved, "Dir", "keep.txt"), "k")
	f := dialFTP(t, addr)
	if !f.login("alice", "s3cret-pass") {
		t.Fatal("login")
	}
	f.want(350, "RNFR a.mp4")
	f.want(250, "RNTO Dir/b.mp4")
	if !fsutil.Exists(filepath.Join(saved, "Dir", "b.chat.txt")) || fsutil.Exists(filepath.Join(saved, "a.chat.txt")) {
		t.Fatal("chat did not follow the renamed video")
	}
}

func TestMoveChatKeepsItForSibling(t *testing.T) {
	d, d2 := t.TempDir(), t.TempDir()
	writeFile(t, filepath.Join(d, "a.mp4"), "v") // a.ts was just moved away
	writeFile(t, filepath.Join(d, "a.chat.txt"), "c")
	moveChat(d, "a.ts", d2, "a.ts", false)
	if !fsutil.Exists(filepath.Join(d, "a.chat.txt")) || !fsutil.Exists(filepath.Join(d2, "a.chat.txt")) {
		t.Fatal("both videos need the chat")
	}
}

func TestMergeJoinsChatAndRemovesSources(t *testing.T) {
	a, rec := testAPI(t)
	base := time.Date(2026, 11, 1, 10, 0, 0, 0, time.Local)
	for i, n := range []string{"one", "two"} {
		mkVideo(t, filepath.Join(rec, n+".mp4"), "red")
		a.m.meta.set([]string{n + ".mp4"}, RecMeta{Streamer: "bob", Started: base.Add(time.Duration(i) * time.Hour)})
		msgs := []ChatMsg{{Offset: 1, Kind: "msg", Name: n, Text: "hi"}}
		writeFile(t, filepath.Join(rec, n+".chat.txt"), "# Chat of "+n+"\n\n"+msgs[0].txtLine())
		writeJSONL(t, filepath.Join(rec, n+".chat.jsonl"), msgs)
		var b strings.Builder
		writeSRT(t, &b, msgs)
		writeFile(t, filepath.Join(rec, n+".chat.srt"), b.String())
	}
	c, raw := call(t, a, "POST", "/api/recordings/merge", map[string]any{"names": []string{"one.mp4", "two.mp4"}, "delete_sources": true})
	if c != 202 {
		t.Fatal(c, string(raw))
	}
	var j Job
	_ = json.Unmarshal(raw, &j)
	if r := waitJob(t, a, j.ID); r.Status != "done" {
		t.Fatalf("%+v", r)
	}
	waitFor(t, "sources to be removed", func() bool { return !fsutil.Exists(filepath.Join(rec, "two.chat.srt")) })
	if got := chatFilesIn(rec); len(got) != 3 || fsutil.Exists(filepath.Join(rec, "one.mp4")) {
		t.Fatalf("only the merged chat may remain: %v", got)
	}
	stem := filepath.Join(rec, chatStem(j.Output))
	if txt := readFile(t, stem+".chat.txt"); txt != "# Chat of one\n\n[00:00:01] one: hi\n[00:00:03] two: hi\n" {
		t.Fatalf("txt:\n%s", txt)
	}
	msgs, err := readChatJSONL(stem + ".chat.jsonl")
	if err != nil || len(msgs) != 2 || msgs[0].Offset != 1 || msgs[1].Offset < 2.9 || msgs[1].Offset > 3.2 {
		t.Fatalf("jsonl: %v %+v", err, msgs)
	}
	if srt := readFile(t, stem+".chat.srt"); !strings.HasPrefix(srt, "1\n00:00:01,000 --> 00:00:07,000\none: hi\n\n2\n00:00:03,") {
		t.Fatalf("srt:\n%s", srt)
	}
}

func TestMergeChatNeverOverwrites(t *testing.T) {
	d := t.TempDir()
	writeFile(t, filepath.Join(d, "a.chat.txt"), "[00:00:01] x: y\n")
	writeFile(t, filepath.Join(d, "out.chat.txt"), "mine")
	if mergeChats([]string{filepath.Join(d, "a.mp4")}, []float64{0}, filepath.Join(d, "out.mp4")) == nil {
		t.Fatal("expected an error")
	}
	if readFile(t, filepath.Join(d, "out.chat.txt")) != "mine" {
		t.Fatal("existing chat overwritten")
	}
}

func TestCompressCarriesChat(t *testing.T) {
	a, rec := testAPI(t)
	for _, n := range []string{"r.ts", "k.mp4"} {
		mkBigVideo(t, filepath.Join(rec, n))
		writeFile(t, filepath.Join(rec, chatStem(n)+".chat.txt"), "c")
	}
	run := func(name string, replace bool) {
		c, raw := call(t, a, "POST", "/api/recordings/compress", map[string]any{"names": []string{name}, "level": "strong", "replace": replace})
		if c != 202 {
			t.Fatal(c, string(raw))
		}
		var jobs []Job
		_ = json.Unmarshal(raw, &jobs)
		if j := waitJob(t, a, jobs[0].ID); j.Status != "done" {
			t.Fatalf("%+v", j)
		}
	}
	run("r.ts", true)
	waitFor(t, "chat to move", func() bool { return fsutil.Exists(filepath.Join(rec, "r_compressed.chat.txt")) })
	if fsutil.Exists(filepath.Join(rec, "r.ts")) || fsutil.Exists(filepath.Join(rec, "r.chat.txt")) {
		t.Fatal("the original and its chat must be gone")
	}
	run("k.mp4", false)
	waitFor(t, "chat to be copied", func() bool { return fsutil.Exists(filepath.Join(rec, "k_compressed.chat.txt")) })
	if !fsutil.Exists(filepath.Join(rec, "k.chat.txt")) {
		t.Fatal("the original keeps its chat")
	}
}

func TestBusyFilesCannotBeDeletedOrMoved(t *testing.T) {
	a, rec := testAPI(t)
	for _, n := range []string{"in.mp4", "out.mp4", "src2.mp4", "free.mp4"} {
		writeFile(t, filepath.Join(rec, n), "v")
	}
	saved := a.m.cfg.SavedDir
	writeFile(t, filepath.Join(saved, "Dir", "s.mp4"), "v")
	j := a.m.newJob("merge", "in.mp4 +1", "out.mp4")
	a.m.setJob(j, func(j *Job) { j.sources = []string{"in.mp4", "src2.mp4", "saved/Dir/s.mp4"} })

	for _, n := range []string{"in.mp4", "out.mp4", "src2.mp4"} {
		if c, _ := call(t, a, "DELETE", "/api/recordings/"+n, nil); c != 409 {
			t.Errorf("DELETE %s: %d", n, c)
		}
		if a.tg.deleteRecording(n) == nil {
			t.Errorf("Telegram deleted %s", n)
		}
	}
	_, raw := call(t, a, "POST", "/api/recordings/delete", map[string]any{"names": []string{"src2.mp4", "free.mp4"}})
	if !strings.Contains(string(raw), `"deleted":["free.mp4"]`) || !strings.Contains(string(raw), `"failed":["src2.mp4"]`) {
		t.Errorf("bulk: %s", raw)
	}
	for _, p := range []string{"Dir", "Dir/s.mp4"} {
		if res := a.m.DeleteSaved([]string{p}); len(res.Failed) != 1 {
			t.Errorf("deleted %s", p)
		}
		if _, err := a.m.RenameSaved(p, "x.mp4"); err == nil {
			t.Errorf("renamed %s", p)
		}
		if a.m.MoveRenameSaved(p, "y.mp4") == nil {
			t.Errorf("moved %s over FTP", p)
		}
	}
	a.m.setJob(j, func(j *Job) { j.Status = "done" })
	if c, _ := call(t, a, "DELETE", "/api/recordings/in.mp4", nil); c != 204 {
		t.Errorf("a finished job must release the file: %d", c)
	}
	if res := a.m.DeleteSaved([]string{"Dir"}); len(res.Failed) != 0 {
		t.Errorf("%+v", res)
	}
}
