package chat

import (
	"path/filepath"
	"testing"

	"github.com/Karatells/streamlink-studio/internal/fsutil"
	"github.com/Karatells/streamlink-studio/internal/testkit"
)

func TestMoveChatKeepsItForSibling(t *testing.T) {
	d, d2 := t.TempDir(), t.TempDir()
	testkit.WriteFile(t, filepath.Join(d, "a.mp4"), "v") // a.ts was just moved away
	testkit.WriteFile(t, filepath.Join(d, "a.chat.txt"), "c")
	Move(d, "a.ts", d2, "a.ts", false)
	if !fsutil.Exists(filepath.Join(d, "a.chat.txt")) || !fsutil.Exists(filepath.Join(d2, "a.chat.txt")) {
		t.Fatal("both videos need the chat")
	}
}

func TestMergeChatNeverOverwrites(t *testing.T) {
	d := t.TempDir()
	testkit.WriteFile(t, filepath.Join(d, "a.chat.txt"), "[00:00:01] x: y\n")
	testkit.WriteFile(t, filepath.Join(d, "out.chat.txt"), "mine")
	if Merge([]string{filepath.Join(d, "a.mp4")}, []float64{0}, filepath.Join(d, "out.mp4")) == nil {
		t.Fatal("expected an error")
	}
	if testkit.ReadFile(t, filepath.Join(d, "out.chat.txt")) != "mine" {
		t.Fatal("existing chat overwritten")
	}
}
