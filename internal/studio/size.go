package studio

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Karatells/streamlink-studio/internal/chat"
	"github.com/Karatells/streamlink-studio/internal/fsutil"
)

// LibrarySize counts the files on disk.
type LibrarySize struct {
	Files, Saved int
	Bytes        int64
	SavedBytes   int64
	at           time.Time
}

type libCache struct {
	mu sync.Mutex
	v  LibrarySize
}

// LibraryChanged makes the next LibrarySize scan the disk again.
func (m *Manager) LibraryChanged() {
	m.lib.mu.Lock()
	m.lib.v.at = time.Time{}
	m.lib.mu.Unlock()
}

// LibrarySize scans the recordings directory at most every 30 seconds.
func (m *Manager) LibrarySize() LibrarySize {
	m.lib.mu.Lock()
	defer m.lib.mu.Unlock()
	if time.Since(m.lib.v.at) < 30*time.Second {
		return m.lib.v
	}
	v := LibrarySize{at: time.Now()}
	es, _ := os.ReadDir(m.Config.RecDir)
	for _, e := range es {
		if e.IsDir() || !fsutil.IsMedia(e.Name()) {
			continue
		}
		if fi, err := e.Info(); err == nil {
			v.Files++
			v.Bytes += fi.Size()
		}
	}
	_ = filepath.WalkDir(m.Config.SavedDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") && p != m.Config.SavedDir {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() {
			if fi, err := d.Info(); err == nil {
				if !chat.IsSidecar(d.Name()) {
					v.Saved++
				}
				v.SavedBytes += fi.Size()
			}
		}
		return nil
	})
	m.lib.v = v
	return v
}
