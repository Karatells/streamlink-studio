package studio

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Karatells/streamlink-studio/internal/chat"
	"github.com/Karatells/streamlink-studio/internal/fsutil"
)

// RecInfo describes one file of the recordings folder.
type RecInfo struct {
	Name      string    `json:"name"`
	Size      int64     `json:"size"`
	ModTime   time.Time `json:"mod_time"`
	Started   time.Time `json:"started"` // recording start (metadata > date in name > mtime)
	Streamer  string    `json:"streamer"`
	Platform  string    `json:"platform"`
	Title     string    `json:"title,omitempty"`
	Ext       string    `json:"ext"`
	Recording bool      `json:"recording"`
	Chat      []string  `json:"chat,omitempty"` // formats of the saved chat
}

// ListRecordings builds the library. Streamer / platform / start time come from
// the metadata saved when the recording started, so they do not depend on the
// file-name template. Files without metadata fall back to guessLegacy.
func (m *Manager) ListRecordings() []RecInfo {
	entries, _ := os.ReadDir(m.Config.RecDir)
	channels := m.Store.Channels()
	byID := channelIndex(channels)
	metas := m.meta.snapshot()
	out := []RecInfo{}
	for _, e := range entries {
		if e.IsDir() || !fsutil.IsMedia(e.Name()) || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		ri := RecInfo{Name: e.Name(), Size: fi.Size(), ModTime: fi.ModTime(),
			Ext: strings.TrimPrefix(strings.ToLower(filepath.Ext(e.Name())), "."), Recording: m.ActiveFile(e.Name())}
		ri.Streamer, ri.Platform, ri.Title, ri.Started = mediaInfo(e.Name(), e.Name(), fi.ModTime(), metas, channels, byID)
		ri.Chat = chat.FormatsOf(m.Config.RecDir, e.Name())
		out = append(out, ri)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Started.After(out[j].Started) })
	return out
}
