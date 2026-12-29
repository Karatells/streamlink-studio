package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/Karatells/streamlink-studio/internal/chat"
	"github.com/Karatells/streamlink-studio/internal/fsutil"
	"github.com/Karatells/streamlink-studio/internal/httpx"
	"github.com/Karatells/streamlink-studio/internal/store"
)

// Trash. A deleted video (or folder) is moved to a hidden folder of the same
// directory tree it lived in, so nothing is copied and nothing crosses file
// systems:
//
//	<recordings>/.trash/<id>/info.json      what it was and where it belongs
//	<recordings>/.trash/<id>/files/...      the video with its chat files
//	<saved>/.trash/<id>/...                 the same for kept videos
//
// Hidden names are skipped by every listing, by FTP and by the storage rules.

const (
	trashDirName     = ".trash"
	defaultTrashDays = 3
	maxTrashDays     = 365
)

var trashIDRe = regexp.MustCompile(`^[0-9a-f]{12}$`)

type TrashItem struct {
	ID       string    `json:"id"`
	Ref      string    `json:"ref"` // where it was: "name.mp4" or "saved/<path>"
	Name     string    `json:"name"`
	Dir      bool      `json:"dir"`
	Size     int64     `json:"size"` // with the chat files
	Media    bool      `json:"media"`
	Streamer string    `json:"streamer,omitempty"`
	Platform string    `json:"platform,omitempty"`
	Title    string    `json:"title,omitempty"`
	Started  time.Time `json:"started"`
	Deleted  time.Time `json:"deleted"`

	// Meta holds the library entries of the file ("") or of the files in the folder.
	Meta map[string]RecMeta `json:"meta,omitempty"`
}

func trashDays(s store.Settings) int {
	if s.TrashDays <= 0 {
		return defaultTrashDays
	}
	return s.TrashDays
}

func (m *Manager) trashRoots() []string {
	return []string{filepath.Join(m.cfg.RecDir, trashDirName), filepath.Join(m.cfg.SavedDir, trashDirName)}
}

// trashFind returns an entry and its folder.
func (m *Manager) trashFind(id string) (*TrashItem, string, error) {
	if trashIDRe.MatchString(id) {
		for _, root := range m.trashRoots() {
			dir := filepath.Join(root, id)
			if it := readTrashInfo(dir); it != nil && it.ID == id {
				return it, dir, nil
			}
		}
	}
	return nil, "", httpx.NewError(404, "not in the trash any more")
}

func readTrashInfo(dir string) *TrashItem {
	b, err := os.ReadFile(filepath.Join(dir, "info.json"))
	if err != nil {
		return nil
	}
	var it TrashItem
	if json.Unmarshal(b, &it) != nil || it.Name == "" || filepath.Base(it.Name) != it.Name {
		return nil
	}
	return &it
}

// Trash lists the entries, the most recently deleted first.
func (m *Manager) Trash() []TrashItem {
	out := []TrashItem{}
	for _, root := range m.trashRoots() {
		es, _ := os.ReadDir(root)
		for _, e := range es {
			if e.IsDir() && trashIDRe.MatchString(e.Name()) {
				if it := readTrashInfo(filepath.Join(root, e.Name())); it != nil {
					out = append(out, *it)
				}
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Deleted.After(out[j].Deleted) })
	return out
}

// MoveToTrash puts a recording, a kept file or a folder into the trash.
func (m *Manager) MoveToTrash(ref string) (*TrashItem, error) {
	src, err := m.refPath(ref)
	if err != nil {
		return nil, err
	}
	if strings.TrimPrefix(ref, savedPrefix) == "" {
		return nil, httpx.BadRequest("invalid path")
	}
	fi, err := os.Lstat(src)
	if err != nil || !(fi.IsDir() && isSavedRef(ref) || fi.Mode().IsRegular()) {
		return nil, httpx.NewError(404, "file not found")
	}
	if err := m.busyErr(ref); err != nil {
		return nil, err
	}
	name := filepath.Base(src)
	it := &TrashItem{ID: store.NewID(), Ref: ref, Name: name, Dir: fi.IsDir(), Media: !fi.IsDir() && fsutil.IsMedia(name),
		Started: fi.ModTime(), Deleted: time.Now(), Meta: map[string]RecMeta{}}
	metas := m.meta.snapshot()
	if it.Dir {
		it.Size = fsutil.DirSize(src)
		for k, v := range metas {
			if rest, ok := strings.CutPrefix(k, ref+"/"); ok {
				it.Meta[rest] = v
			}
		}
	} else {
		it.Size = fi.Size()
		if v, ok := metas[ref]; ok {
			it.Meta[""] = v
		}
		if it.Media {
			chs := m.st.Channels()
			it.Streamer, it.Platform, it.Title, it.Started = mediaInfo(ref, name, fi.ModTime(), metas, chs, channelIndex(chs))
		}
	}
	root := m.trashRoots()[0]
	if isSavedRef(ref) {
		root = m.trashRoots()[1]
	}
	dir := filepath.Join(root, it.ID)
	files := filepath.Join(dir, "files")
	if err := os.MkdirAll(files, 0o750); err != nil {
		return nil, err
	}
	write := func() error {
		b, err := json.Marshal(it)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dir, "info.json"), b, 0o640)
	}
	if err := write(); err != nil { // first, so the file can always be found again
		_ = os.RemoveAll(dir)
		return nil, err
	}
	if err := fsutil.MoveEntry(src, filepath.Join(files, name)); err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	if !it.Dir {
		chat.Move(filepath.Dir(src), name, files, name, false)
		if n := fsutil.DirSize(files); n != it.Size {
			it.Size = n
			_ = write()
		}
	}
	m.meta.removePrefix(ref)
	return it, nil
}

// RestoreTrash moves an entry back to where it was and returns its new ref. A
// missing folder is created again; an occupied name gets a number.
func (m *Manager) RestoreTrash(id string) (string, error) {
	it, dir, err := m.trashFind(id)
	if err != nil {
		return "", err
	}
	dirRef, _ := splitRef(it.Ref)
	dst, err := m.dirRefPath(dirRef)
	if err != nil {
		return "", err
	}
	if err := fsutil.EnsureDir(dst); err != nil {
		return "", err
	}
	files := filepath.Join(dir, "files")
	name := fsutil.UniqueTarget(dst, it.Name, it.Dir)
	if err := fsutil.MoveEntry(filepath.Join(files, it.Name), filepath.Join(dst, name)); err != nil {
		return "", err
	}
	ref := joinRef(dirRef, name)
	if !it.Dir {
		chat.Move(files, it.Name, dst, name, false)
		if !isSavedRef(ref) {
			m.freshen(filepath.Join(dst, name))
		}
	}
	for rest, v := range it.Meta {
		key := ref
		if rest != "" {
			key = ref + "/" + rest
		}
		m.meta.set([]string{key}, v)
	}
	_ = os.RemoveAll(dir)
	return ref, nil
}

// freshen restarts the age of a recording that the "older than N days" rule
// would delete right after it came back to the temporary ones.
func (m *Manager) freshen(path string) {
	days := m.st.Settings().RetainDays
	if fi, err := os.Stat(path); err == nil && days > 0 && fi.ModTime().Before(time.Now().AddDate(0, 0, -days)) {
		now := time.Now()
		_ = os.Chtimes(path, now, now)
	}
}

// PurgeTrash deletes one entry for good.
func (m *Manager) PurgeTrash(id string) (int64, error) {
	it, dir, err := m.trashFind(id)
	if err != nil {
		return 0, err
	}
	return it.Size, os.RemoveAll(dir)
}

// expireTrash deletes what has been in the trash longer than the settings allow.
func (m *Manager) expireTrash(now time.Time) (n int, freed int64) {
	cut := now.AddDate(0, 0, -trashDays(m.st.Settings()))
	for _, it := range m.Trash() {
		if it.Deleted.Before(cut) {
			if size, err := m.PurgeTrash(it.ID); err == nil {
				n, freed = n+1, freed+size
			}
		}
	}
	return
}

// trashForSpace deletes the oldest entries until need bytes are free again.
func (m *Manager) trashForSpace(need int64) (freed int64) {
	items := m.Trash()
	for i := len(items) - 1; i >= 0 && freed < need; i-- {
		if size, err := m.PurgeTrash(items[i].ID); err == nil {
			freed += size
		}
	}
	return
}

// deleteForever removes a recording, a kept file or a folder without the trash.
func (m *Manager) deleteForever(ref string) error {
	if isSavedRef(ref) {
		if res := m.DeleteSaved([]string{strings.TrimPrefix(ref, savedPrefix)}); len(res.Failed) > 0 {
			return httpx.BadRequest(res.Failed[0].Error)
		}
		return nil
	}
	if !fsutil.SafeName(ref) {
		return httpx.BadRequest("invalid file name")
	}
	if err := m.busyErr(ref); err != nil {
		return err
	}
	return m.removeRecording(ref)
}

// ------------------------------------------------------------------ HTTP

// POST /api/library/delete {refs, permanent}
func (a *API) libraryDelete(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Refs      []string `json:"refs"`
		Permanent bool     `json:"permanent"`
	}
	if err := httpx.ReadJSON(r, &in); err != nil {
		httpx.WriteErr(w, err)
		return
	}
	refs, err := a.recNames(in.Refs)
	if err != nil {
		httpx.WriteErr(w, err)
		return
	}
	done, ids, failed := []string{}, []string{}, []FailResult{}
	for _, ref := range refs {
		var err error
		if in.Permanent {
			err = a.m.deleteForever(ref)
		} else {
			var it *TrashItem
			if it, err = a.m.MoveToTrash(ref); err == nil {
				ids = append(ids, it.ID)
			}
		}
		if err != nil {
			failed = append(failed, FailResult{ref, err.Error()})
			continue
		}
		done = append(done, ref)
	}
	a.m.lib.invalidate()
	httpx.WriteJSON(w, 200, map[string]any{"done": done, "trash": ids, "failed": failed})
}

func (a *API) trashList(w http.ResponseWriter, r *http.Request) {
	items := a.m.Trash()
	var size int64
	for i := range items {
		size += items[i].Size
		items[i].Meta = nil
	}
	httpx.WriteJSON(w, 200, map[string]any{"items": items, "size": size, "days": trashDays(a.m.st.Settings())})
}

// POST /api/trash/restore {ids} and /api/trash/delete {ids, all}
func (a *API) trashAction(restore bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			IDs []string `json:"ids"`
			All bool     `json:"all"`
		}
		if err := httpx.ReadJSON(r, &in); err != nil {
			httpx.WriteErr(w, err)
			return
		}
		if in.All && !restore {
			in.IDs = nil
			for _, it := range a.m.Trash() {
				in.IDs = append(in.IDs, it.ID)
			}
		} else if len(in.IDs) == 0 {
			httpx.WriteErr(w, httpx.BadRequest("nothing selected"))
			return
		}
		done, failed := []string{}, []FailResult{}
		var freed int64
		for _, id := range in.IDs {
			res, err := id, error(nil)
			if restore {
				res, err = a.m.RestoreTrash(id)
			} else {
				var n int64
				n, err = a.m.PurgeTrash(id)
				freed += n
			}
			if err != nil {
				failed = append(failed, FailResult{id, err.Error()})
				continue
			}
			done = append(done, res)
		}
		a.m.lib.invalidate()
		httpx.WriteJSON(w, 200, map[string]any{"done": done, "failed": failed, "freed": freed})
	}
}
