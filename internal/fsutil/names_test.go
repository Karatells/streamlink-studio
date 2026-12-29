package fsutil

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSafeJoinRejectsEscapes(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Skip("no symlinks")
	}
	for _, bad := range []string{"../x", "a/../../x", "a//b/..", ".hidden", "a/.hidden/b", `a\b`, "link/x", "link"} {
		if _, err := SafeJoin(root, bad); err == nil {
			t.Errorf("%q must be rejected", bad)
		}
	}
	for _, good := range []string{"", "a", "a/b/c.mp4", "Папка/файл.mp4", "new/not/yet/there"} {
		if _, err := SafeJoin(root, good); err != nil {
			t.Errorf("%q must be accepted: %v", good, err)
		}
	}
}
