package studio_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Karatells/streamlink-studio/internal/api/apitest"
	"github.com/Karatells/streamlink-studio/internal/fsutil"
	"github.com/Karatells/streamlink-studio/internal/store"
	"github.com/Karatells/streamlink-studio/internal/studio"
)

func put(t *testing.T, p string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
}

type libResp struct {
	Items   []studio.LibItem
	Folders []studio.FolderNode
	Trash   struct {
		Count int
		Size  int64
	}
}

func getLib(t *testing.T, a *apitest.Panel) libResp {
	t.Helper()
	c, b := apitest.Call(t, a, "GET", "/api/library", nil)
	var l libResp
	if err := json.Unmarshal(b, &l); c != 200 || err != nil {
		t.Fatal(c, err, string(b))
	}
	return l
}

type delResp struct {
	Done, Trash []string
	Failed      []studio.FailResult
}

func del(t *testing.T, a *apitest.Panel, permanent bool, refs ...string) delResp {
	t.Helper()
	c, b := apitest.Call(t, a, "POST", "/api/library/delete", map[string]any{"refs": refs, "permanent": permanent})
	var d delResp
	if json.Unmarshal(b, &d); c != 200 {
		t.Fatal(c, string(b))
	}
	return d
}

func TestTrashRoundTrip(t *testing.T) {
	a, rec := apitest.New(t)
	saved := a.M.Config.SavedDir
	put(t, filepath.Join(rec, "a.mp4"))
	put(t, filepath.Join(rec, "a.chat.txt"))
	put(t, filepath.Join(saved, "Games", "b.mp4"))
	put(t, filepath.Join(saved, "Games", "b.chat.jsonl"))
	put(t, filepath.Join(saved, "notes.pdf"))
	started := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	a.M.SetMeta([]string{"a.mp4", "saved/Games/b.mp4"}, studio.RecMeta{Streamer: "bob", Title: "Final", Started: started})

	l := getLib(t, a)
	if len(l.Items) != 3 || len(l.Folders) != 1 { // chat files are not items of their own
		t.Fatalf("library: %+v", l)
	}
	d := del(t, a, false, "a.mp4", "saved/Games", "saved/notes.pdf")
	if len(d.Trash) != 3 || len(d.Failed) != 0 {
		t.Fatalf("delete: %+v", d)
	}
	if l = getLib(t, a); len(l.Items) != 0 || len(l.Folders) != 0 || l.Trash.Count != 3 || l.Trash.Size != 20 {
		t.Fatalf("after delete: %+v", l)
	}
	if n := len(a.M.Meta()); n != 0 {
		t.Fatal("metadata of deleted files left behind", n)
	}
	put(t, filepath.Join(rec, "a.mp4")) // the name was taken meanwhile
	if c, b := apitest.Call(t, a, "POST", "/api/trash/restore", map[string]any{"ids": d.Trash}); c != 200 {
		t.Fatal(c, string(b))
	}
	for _, p := range []string{filepath.Join(rec, "a_2.mp4"), filepath.Join(rec, "a_2.chat.txt"),
		filepath.Join(saved, "Games", "b.mp4"), filepath.Join(saved, "Games", "b.chat.jsonl"), filepath.Join(saved, "notes.pdf")} {
		if !fsutil.Exists(p) {
			t.Error("not restored:", p)
		}
	}
	ms := a.M.Meta()
	if ms["a_2.mp4"].Streamer != "bob" || ms["saved/Games/b.mp4"].Title != "Final" {
		t.Fatalf("metadata not restored: %+v", ms)
	}
	if n := len(a.M.Trash()); n != 0 {
		t.Fatal("trash must be empty", n)
	}
}

func TestTrashRefusesBusyAndBadRefs(t *testing.T) {
	a, rec := apitest.New(t)
	put(t, filepath.Join(rec, "busy.mp4"))
	put(t, filepath.Join(a.M.Config.SavedDir, "F", "in.mp4"))
	a.M.AddJob(&studio.Job{Status: "running", Input: "busy.mp4", Output: "saved/F/in.mp4"})
	for _, perm := range []bool{false, true} {
		if d := del(t, a, perm, "busy.mp4", "saved/F"); len(d.Failed) != 2 {
			t.Fatalf("permanent=%v: %+v", perm, d)
		}
	}
	for _, ref := range []string{"../x.mp4", "saved/", "saved/../x", "saved/.trash", "/etc/passwd"} {
		if c, _ := apitest.Call(t, a, "POST", "/api/library/delete", map[string]any{"refs": []string{ref}}); c != 400 {
			t.Errorf("%q accepted: %d", ref, c)
		}
	}
	for _, id := range []string{"../../rec", "000000000000", ""} {
		if _, err := a.M.PurgeTrash(id); err == nil {
			t.Errorf("purged %q", id)
		}
	}
	if !fsutil.Exists(filepath.Join(rec, "busy.mp4")) {
		t.Fatal("file lost")
	}
}

func TestTrashExpiresAndPermanentDelete(t *testing.T) {
	a, rec := apitest.New(t)
	for _, n := range []string{"old.mp4", "gone.mp4"} {
		put(t, filepath.Join(rec, n))
	}
	if del(t, a, true, "gone.mp4"); fsutil.Exists(filepath.Join(rec, "gone.mp4")) || len(a.M.Trash()) != 0 {
		t.Fatal("permanent delete must not use the trash")
	}
	del(t, a, false, "old.mp4")
	now := time.Now()
	if n, _ := a.M.ExpireTrash(now.Add(71 * time.Hour)); n != 0 {
		t.Fatal("expired before 3 days")
	}
	if n, size := a.M.ExpireTrash(now.AddDate(0, 0, 3).Add(time.Minute)); n != 1 || size != 4 {
		t.Fatal("not expired after 3 days", n, size)
	}
	if es, _ := os.ReadDir(filepath.Join(rec, studio.TrashDirName)); len(es) != 0 {
		t.Fatal("files left on disk")
	}
	if c, _ := apitest.Call(t, a, "PUT", "/api/settings", map[string]any{"trash_days": 0}); c != 400 {
		t.Fatal("0 days accepted")
	}
	if c, _ := apitest.Call(t, a, "PUT", "/api/settings", map[string]any{"trash_days": 10, "delete_mode": "trash"}); c != 200 || studio.TrashDays(a.M.Store.Settings()) != 10 {
		t.Fatal("trash settings not stored")
	}
}

// A kept or trashed video older than the age rule must survive the next cleanup
// after it returns to the temporary ones.
func TestReturnedVideoIsNotCleanedAtOnce(t *testing.T) {
	a, rec := apitest.New(t)
	s := a.M.Store.Settings()
	s.RetainDays, s.RetainAuto = 14, true
	a.M.Store.SetSettings(s)
	month := 30 * 24 * time.Hour
	os.MkdirAll(a.M.Config.SavedDir, 0o755)
	aged(t, filepath.Join(a.M.Config.SavedDir, "kept.mp4"), 10, month)
	aged(t, filepath.Join(rec, "tr.mp4"), 10, month)
	d := del(t, a, false, "tr.mp4")
	if _, err := a.M.RestoreTrash(d.Trash[0]); err != nil {
		t.Fatal(err)
	}
	a.M.RestoreRecordings([]string{"kept.mp4"})
	if p := a.M.PlanCleanup(studio.RulesFrom(a.M.Store.Settings()), time.Now()); p.Count != 0 || p.LibCount != 2 {
		t.Fatalf("would be deleted: %+v", p)
	}
	for _, it := range getLib(t, a).Items {
		if it.Expires == nil || time.Until(*it.Expires) < 13*24*time.Hour {
			t.Errorf("%s: wrong expiry %v", it.Name, it.Expires)
		}
	}
}

func TestActivityBins(t *testing.T) {
	a, rec := apitest.New(t)
	put(t, filepath.Join(rec, "v.mp4"))
	os.WriteFile(filepath.Join(rec, "v.chat.jsonl"), []byte(`{"offset":0,"text":"a"}`+"\n"+`{"offset":1,"text":"b"}`+"\n"+`{"offset":99,"text":"c"}`+"\n"), 0o644)
	c, b := apitest.Call(t, a, "GET", "/api/activity?ref=v.mp4&bins=10", nil)
	var r struct {
		Bins     []int
		Messages int
	}
	json.Unmarshal(b, &r)
	if c != 200 || r.Messages != 3 || len(r.Bins) != 10 || r.Bins[0] != 2 || r.Bins[9] != 1 {
		t.Fatal(c, string(b))
	}
}

func TestLibraryRename(t *testing.T) {
	a, rec := apitest.New(t)
	put(t, filepath.Join(rec, "a.mp4"))
	put(t, filepath.Join(rec, "a.chat.txt"))
	put(t, filepath.Join(rec, "taken.mp4"))
	a.M.SetMeta([]string{"a.mp4"}, studio.RecMeta{Streamer: "bob", Title: "Stream title", Started: time.Now()})
	for name, want := range map[string]int{"taken.mp4": 409, "../x.mp4": 400, "x.txt": 400, ".x.mp4": 400} {
		if c, b := apitest.Call(t, a, "POST", "/api/library/rename", map[string]any{"ref": "a.mp4", "name": name}); c != want {
			t.Errorf("%q: %d %s", name, c, b)
		}
	}
	if c, b := apitest.Call(t, a, "POST", "/api/library/rename", map[string]any{"ref": "a.mp4", "name": "Мой финал.mp4"}); c != 200 {
		t.Fatal(c, string(b))
	}
	md := a.M.Meta()["Мой финал.mp4"]
	if !fsutil.Exists(filepath.Join(rec, "Мой финал.chat.txt")) || md.Streamer != "bob" || md.Title != "" {
		t.Fatalf("chat or metadata lost: %+v", md)
	}
}

func TestChannelPatreonSession(t *testing.T) {
	a, _ := apitest.New(t)
	s := a.M.Store.Settings()
	s.PatreonSession = "global"
	a.M.Store.SetSettings(s)
	ch := store.Channel{Plugin: "patreon"}
	if a.M.Streamlink.PatreonSession(ch) != "global" {
		t.Fatal("global session not used")
	}
	own := "session_id=own_value-1"
	if err := studio.ApplyInput(&ch, studio.ChannelInput{PatreonSession: &own}); err != nil || a.M.Streamlink.PatreonSession(ch) != "own_value-1" {
		t.Fatal("own session not used", err, ch.PatreonSession)
	}
}
