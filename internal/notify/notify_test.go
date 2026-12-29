package notify

import (
	"path/filepath"
	"testing"
)

func TestNotifierBasics(t *testing.T) {
	path := filepath.Join(t.TempDir(), "n.json")
	var muted []string
	n := Open(path, func() []string { return muted })
	n.Notify("job_done", "", map[string]string{"output": "a.mp4"}, "")
	n.Notify("rec_failed", "twitch", nil, "x|boom")
	n.Notify("rec_failed", "twitch", nil, "x|boom") // deduplicated
	muted = []string{"stream_live"}
	n.Notify("stream_live", "twitch", nil, "") // muted
	if s := n.Summary(); s["unread"] != 2 {
		t.Fatalf("summary %v", s)
	}
	n.MarkAllRead()
	if s := n.Summary(); s["unread"] != 0 || s["last_id"] != 2 {
		t.Fatalf("after read %v", s)
	}
	n.Notify("job_started", "", nil, "")
	if n.Summary()["unread"] != 1 {
		t.Fatal("new item must be unread")
	}
	// persisted, ids keep growing after a restart
	n2 := Open(path, nil)
	if items, last := n2.List(); len(items) != 3 || last != 2 || items[0].Type != "job_started" {
		t.Fatalf("reload: %+v %d", items, last)
	}
	n2.Notify("job_done", "", nil, "")
	if items, _ := n2.List(); items[0].ID != 4 {
		t.Fatalf("id after restart: %d", items[0].ID)
	}
	n2.Clear()
	if items, _ := n2.List(); len(items) != 0 || n2.Summary()["unread"] != 0 {
		t.Fatal("clear")
	}
}

func TestNotifierCap(t *testing.T) {
	n := Open(filepath.Join(t.TempDir(), "n.json"), nil)
	for i := 0; i < maxNotifications+25; i++ {
		n.Notify("job_done", "", nil, "")
	}
	if items, _ := n.List(); len(items) != maxNotifications {
		t.Fatal(len(items))
	}
}
