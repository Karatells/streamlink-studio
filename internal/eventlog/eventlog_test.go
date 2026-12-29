package eventlog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Karatells/streamlink-studio/internal/store"
)

func TestEventLogCollapseFilterAndPersist(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.json")
	l := Open(path)
	a := store.Channel{ID: "a", URL: "https://twitch.tv/bob"}
	b := store.Channel{ID: "b", URL: "https://kick.com/al"}
	l.Add(a, "check", "warn", "check failed", "boom")
	l.Add(a, "check", "warn", "check failed", "boom again")
	l.Add(b, "check", "warn", "check failed", "x")
	l.Add(a, "record", "info", "recording started", "")
	l.Add(a, "check", "warn", "check failed", "boom") // not consecutive for a -> new entry
	if got := l.List("a", "info", 50); len(got) != 3 || got[2].Count != 2 || got[2].Detail != "boom again" {
		t.Fatalf("collapse wrong: %+v", got)
	}
	if got := l.List("", "warn", 50); len(got) != 3 {
		t.Fatalf("level filter wrong: %+v", got)
	}
	if got := l.List("b", "info", 50); len(got) != 1 || got[0].Platform != "kick" {
		t.Fatalf("channel filter wrong: %+v", got)
	}
	l.Close()
	if _, err := os.Stat(path); err != nil {
		t.Fatal("log must be persisted on close")
	}
	l2 := Open(path)
	defer l2.Close()
	if len(l2.List("", "info", 50)) != 4 { // 3 warn entries + the record entry
		t.Fatal("entries lost after reopen")
	}
	l2.Add(a, "check", "info", "again", "")
	if got := l2.List("", "info", 1); got[0].ID <= 4 {
		t.Fatalf("IDs must keep growing after reopen: %+v", got)
	}
}

func TestEventLogRedactsSecrets(t *testing.T) {
	l := Open(filepath.Join(t.TempDir(), "e.json"))
	defer l.Close()
	l.Add(store.Channel{ID: "a", URL: "https://twitch.tv/x"}, "check", "error",
		"bad url https://x/y?token=SECRET1&sig=abc123&q=1", "Authorization: OAuth abcdefghijklmnop\npassword=hunter2 ok")
	e := l.List("", "info", 1)[0]
	for _, bad := range []string{"SECRET1", "abc123", "abcdefghijklmnop", "hunter2"} {
		if strings.Contains(e.Msg+e.Detail, bad) {
			t.Fatalf("%q leaked: %+v", bad, e)
		}
	}
	if !strings.Contains(e.Msg, "q=1") {
		t.Fatalf("harmless params must survive: %q", e.Msg)
	}
}
