package main

import (
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Karatells/streamlink-studio/internal/chat"
	"github.com/Karatells/streamlink-studio/internal/fsutil"
	"github.com/Karatells/streamlink-studio/internal/httpx"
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
	Expires   *time.Time `json:"expires,omitempty"` // when the age rule deletes it
}

const libraryMax = 20000

// Library lists every video and file on disk.
func (m *Manager) Library() []LibItem {
	s := m.st.Settings()
	metas := m.meta.snapshot()
	out := []LibItem{}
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
		out = append(out, it)
	}
	channels := m.st.Channels()
	byID := channelIndex(channels)
	stems := map[string]bool{} // "<dir>/<stem>" of the videos: their chat files are not listed
	var sidecars []LibItem
	_ = filepath.WalkDir(m.cfg.SavedDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == m.cfg.SavedDir {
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
		rel, _ := filepath.Rel(m.cfg.SavedDir, p)
		rel = filepath.ToSlash(rel)
		name := d.Name()
		it := LibItem{Ref: savedPrefix + rel, Name: name, Folder: strings.TrimSuffix(strings.TrimSuffix(rel, name), "/"), Kept: true,
			Media: fsutil.IsMedia(name), Size: fi.Size(), Started: fi.ModTime(), Ext: strings.TrimPrefix(strings.ToLower(filepath.Ext(name)), ".")}
		if it.Media {
			it.Streamer, it.Platform, it.Title, it.Started = mediaInfo(it.Ref, name, fi.ModTime(), metas, channels, byID)
			it.Quality = metas[it.Ref].Quality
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

// GET /api/library
func (a *API) library(w http.ResponseWriter, r *http.Request) {
	trash := a.m.Trash()
	var tsize int64
	for _, t := range trash {
		tsize += t.Size
	}
	httpx.WriteJSON(w, 200, map[string]any{"items": a.m.Library(), "folders": a.m.SavedTree(),
		"trash": map[string]any{"count": len(trash), "size": tsize}, "disk": fsutil.Disk(a.m.cfg.RecDir)})
}

// POST /api/library/rename {ref, name} works for both kinds of videos.
func (a *API) libraryRename(w http.ResponseWriter, r *http.Request) {
	var in struct{ Ref, Name string }
	if err := httpx.ReadJSON(r, &in); err != nil {
		httpx.WriteErr(w, err)
		return
	}
	var ref string
	var err error
	if rel, ok := strings.CutPrefix(in.Ref, savedPrefix); ok {
		if ref, err = a.m.RenameSaved(rel, in.Name); err == nil {
			ref = savedPrefix + ref
		}
	} else {
		ref, err = a.m.RenameRecording(in.Ref, in.Name)
	}
	if err != nil {
		httpx.WriteErr(w, err)
		return
	}
	a.m.lib.invalidate()
	httpx.WriteJSON(w, 200, map[string]string{"ref": ref})
}

// GET /api/activity?ref=<name | saved/path>&bins=96: chat messages per time slice.
func (a *API) activity(w http.ResponseWriter, r *http.Request) {
	ref := r.URL.Query().Get("ref")
	p, err := a.m.refPath(ref)
	if err != nil {
		httpx.WriteErr(w, err)
		return
	}
	if fi, err := os.Stat(p); err != nil || !fi.Mode().IsRegular() {
		httpx.WriteErr(w, httpx.NewError(404, "file not found"))
		return
	}
	n := min(max(queryInt(r, "bins", 96), 10), 400)
	bins := make([]int, n)
	msgs, _ := chat.ReadJSONL(filepath.Join(filepath.Dir(p), chat.Name(chat.Stem(filepath.Base(p)), "jsonl")))
	dur := 0.0
	if len(msgs) > 0 {
		dur = a.m.probeDuration(p)
		if dur <= 0 {
			dur = msgs[len(msgs)-1].Offset + 1
		}
		for _, msg := range msgs {
			if i := int(msg.Offset / dur * float64(n)); msg.Offset >= 0 && i < n {
				bins[i]++
			}
		}
	}
	httpx.WriteJSON(w, 200, map[string]any{"bins": bins, "messages": len(msgs), "duration": dur})
}
