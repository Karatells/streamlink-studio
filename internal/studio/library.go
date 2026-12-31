package studio

import (
	"io/fs"
	"path/filepath"
	"strings"
	"time"

	"github.com/Karatells/streamlink-studio/internal/chat"
	"github.com/Karatells/streamlink-studio/internal/fsutil"
)

// The library is one list of everything on disk: temporary recordings (the
// recordings folder, subject to the storage rules) and kept files (the Saved
// tree with its folders, never touched by the rules).

type LibItem struct {
	Ref       string     `json:"ref"`
	Name      string     `json:"name"`
	Folder    string     `json:"folder"` // folder of the Saved tree, "" = its root
	Kept      bool       `json:"kept"`
	Media     bool       `json:"media"`
	Size      int64      `json:"size"`
	Started   time.Time  `json:"started"`
	Streamer  string     `json:"streamer,omitempty"`
	Platform  string     `json:"platform,omitempty"`
	Title     string     `json:"title,omitempty"`
	Quality   string     `json:"quality,omitempty"`
	Ext       string     `json:"ext"`
	Recording bool       `json:"recording,omitempty"`
	Busy      bool       `json:"busy,omitempty"` // a job reads or writes it
	Chat      []string   `json:"chat,omitempty"`
	Watched   *Watched   `json:"watched,omitempty"`
	Expires   *time.Time `json:"expires,omitempty"` // when the age rule deletes it
}

const libraryMax = 20000

// Library lists every video and file on disk.
func (m *Manager) Library() []LibItem {
	s := m.Store.Settings()
	metas := m.meta.snapshot()
	out := []LibItem{}
	watched := func(ref string) *Watched {
		if s.WatchHistoryOff {
			return nil
		}
		return metas[ref].Watched
	}
	jobs := m.Jobs()
	busy := func(ref string) bool {
		for i := range jobs {
			if jobs[i].uses(ref) {
				return true
			}
		}
		return false
	}
	for _, r := range m.ListRecordings() {
		it := LibItem{Ref: r.Name, Name: r.Name, Media: true, Size: r.Size, Started: r.Started, Streamer: r.Streamer, Platform: r.Platform,
			Title: r.Title, Quality: metas[r.Name].Quality, Ext: r.Ext, Recording: r.Recording, Busy: busy(r.Name), Chat: r.Chat}
		if s.RetainAuto && s.RetainDays > 0 && !r.Recording {
			t := r.ModTime.AddDate(0, 0, s.RetainDays)
			it.Expires = &t
		}
		it.Watched = watched(r.Name)
		out = append(out, it)
	}
	channels := m.Store.Channels()
	byID := channelIndex(channels)
	stems := map[string]bool{} // "<dir>/<stem>" of the videos: their chat files are not listed
	var sidecars []LibItem
	_ = filepath.WalkDir(m.Config.SavedDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == m.Config.SavedDir {
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || len(out) >= libraryMax {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(m.Config.SavedDir, p)
		rel = filepath.ToSlash(rel)
		name := d.Name()
		it := LibItem{Ref: SavedPrefix + rel, Name: name, Folder: strings.TrimSuffix(strings.TrimSuffix(rel, name), "/"), Kept: true,
			Media: fsutil.IsMedia(name), Size: fi.Size(), Started: fi.ModTime(), Ext: strings.TrimPrefix(strings.ToLower(filepath.Ext(name)), ".")}
		if it.Media {
			it.Streamer, it.Platform, it.Title, it.Started = mediaInfo(it.Ref, name, fi.ModTime(), metas, channels, byID)
			it.Quality = metas[it.Ref].Quality
			it.Watched = watched(it.Ref)
			it.Chat = chat.FormatsOf(filepath.Dir(p), name)
			it.Busy = busy(it.Ref)
			stems[it.Folder+"/"+chat.Stem(name)] = true
		} else if chat.IsSidecar(name) {
			sidecars = append(sidecars, it)
			return nil
		}
		out = append(out, it)
		return nil
	})
	for _, it := range sidecars { // chat files without a video are ordinary files
		if !stems[it.Folder+"/"+it.Name[:strings.LastIndex(it.Name, ".chat.")]] {
			out = append(out, it)
		}
	}
	return out
}
