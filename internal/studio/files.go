package studio

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Karatells/streamlink-studio/internal/chat"
	"github.com/Karatells/streamlink-studio/internal/fsutil"
	"github.com/Karatells/streamlink-studio/internal/httpx"
	"github.com/Karatells/streamlink-studio/internal/store"
)

// The "Saved" tab is a real directory tree (Config.SavedDir) managed like a
// file manager. Files are addressed by a *ref*:
//
//	"name.mp4"              a recording in the recordings directory
//	"saved/<rel>"           a file inside the Saved tree ("/" separated)
//
// Metadata (streamer, start time, ...) is keyed by the ref, so it follows
// files when they are renamed or moved.

const (
	SavedPrefix = "saved/"
	savedRoot   = "saved"
)

// IsSavedRef tells whether a ref points into the Saved tree.
func IsSavedRef(ref string) bool { return strings.HasPrefix(ref, SavedPrefix) }

// SavedAbs returns the path of a file in the Saved tree.
func (m *Manager) SavedAbs(rel string) (string, error) {
	return fsutil.SafeJoin(m.Config.SavedDir, rel)
}

// splitRef returns the directory part ("" = recordings dir, "saved/a/b") and base name.
func splitRef(ref string) (dirRef, name string) {
	if IsSavedRef(ref) {
		i := strings.LastIndex(ref, "/")
		return ref[:i], ref[i+1:]
	}
	return "", ref
}

func joinRef(dirRef, name string) string {
	if dirRef == "" {
		return name
	}
	return dirRef + "/" + name
}

// RefPath maps a ref to an absolute file path.
func (m *Manager) RefPath(ref string) (string, error) {
	if IsSavedRef(ref) {
		return m.SavedAbs(strings.TrimPrefix(ref, SavedPrefix))
	}
	if !fsutil.SafeName(ref) {
		return "", httpx.BadRequest("invalid file name")
	}
	return filepath.Join(m.Config.RecDir, ref), nil
}

// dirRefPath maps a directory ref ("", "saved", "saved/a") to an absolute path.
func (m *Manager) dirRefPath(dirRef string) (string, error) {
	switch {
	case dirRef == "":
		return m.Config.RecDir, nil
	case dirRef == savedRoot:
		return m.Config.SavedDir, nil
	case IsSavedRef(dirRef + "/"):
		return m.SavedAbs(strings.TrimPrefix(dirRef, SavedPrefix))
	}
	return "", httpx.BadRequest("invalid folder")
}

// ------------------------------------------------------------ listing

// FileEntry is one row of a Saved folder.
type FileEntry struct {
	Name     string    `json:"name"`
	Path     string    `json:"path"` // relative to the Saved root
	Dir      bool      `json:"dir"`
	Size     int64     `json:"size"`
	Items    int       `json:"items,omitempty"` // folders: entries inside
	ModTime  time.Time `json:"mod_time"`
	Ext      string    `json:"ext,omitempty"`
	Media    bool      `json:"media"`
	Streamer string    `json:"streamer,omitempty"`
	Platform string    `json:"platform,omitempty"`
	Title    string    `json:"title,omitempty"`
	Started  time.Time `json:"started"`
	Chat     []string  `json:"chat,omitempty"`
}

// FileListing is the content of a Saved folder.
type FileListing struct {
	Path    string      `json:"path"`
	Entries []FileEntry `json:"entries"`
	Files   int         `json:"files"`
	Folders int         `json:"folders"`
	Size    int64       `json:"size"`
}

// mediaInfo works out streamer / platform / title / start for a media file.
func mediaInfo(key, name string, mod time.Time, metas map[string]RecMeta, channels []store.Channel, byID map[string]store.Channel) (streamer, platform, title string, started time.Time) {
	if md, ok := metas[key]; ok && md.Streamer != "" {
		streamer, platform, title, started = md.Streamer, md.Platform, md.Title, md.Started
		if c, ok := byID[md.ChannelID]; ok { // follow channel renames
			streamer = store.StreamerName(c)
		}
	} else {
		streamer, platform, started = guessLegacy(name, mod, channels)
	}
	if started.IsZero() {
		started = mod
	}
	return
}

func channelIndex(channels []store.Channel) map[string]store.Channel {
	byID := map[string]store.Channel{}
	for _, c := range channels {
		byID[c.ID] = c
	}
	return byID
}

// ListSaved lists one folder of the Saved tree (folders first, then by name).
func (m *Manager) ListSaved(rel string) (*FileListing, error) {
	rel, err := fsutil.CleanRel(rel)
	if err != nil {
		return nil, err
	}
	abs, err := m.SavedAbs(rel)
	if err != nil {
		return nil, err
	}
	fi, err := os.Stat(abs)
	if err != nil {
		return nil, httpx.NewError(404, "folder not found")
	}
	if !fi.IsDir() {
		return nil, httpx.BadRequest("not a folder")
	}
	es, err := os.ReadDir(abs)
	if err != nil {
		return nil, err
	}
	channels := m.Store.Channels()
	byID := channelIndex(channels)
	metas := m.meta.snapshot()
	out := &FileListing{Path: rel, Entries: []FileEntry{}}
	stems := map[string]bool{} // chat files belong to their video and are not listed on their own
	for _, e := range es {
		if !e.IsDir() && fsutil.IsMedia(e.Name()) {
			stems[chat.Stem(e.Name())] = true
		}
	}
	for _, e := range es {
		name := e.Name()
		if strings.HasPrefix(name, ".") || e.Type()&fs.ModeSymlink != 0 {
			continue
		}
		if !e.IsDir() && chat.IsSidecar(name) && stems[strings.TrimSuffix(name[:strings.LastIndex(name, ".chat.")], "")] {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		p := name
		if rel != "" {
			p = rel + "/" + name
		}
		fe := FileEntry{Name: name, Path: p, Dir: e.IsDir(), ModTime: info.ModTime(), Started: info.ModTime()}
		if e.IsDir() {
			if sub, err := os.ReadDir(filepath.Join(abs, name)); err == nil {
				for _, s := range sub {
					if !strings.HasPrefix(s.Name(), ".") {
						fe.Items++
					}
				}
			}
			out.Folders++
		} else {
			fe.Size = info.Size()
			fe.Ext = strings.TrimPrefix(strings.ToLower(filepath.Ext(name)), ".")
			fe.Media = fsutil.IsMedia(name)
			if fe.Media {
				fe.Streamer, fe.Platform, fe.Title, fe.Started = mediaInfo(SavedPrefix+p, name, info.ModTime(), metas, channels, byID)
				fe.Chat = chat.FormatsOf(abs, name)
			}
			out.Files++
			out.Size += fe.Size
		}
		out.Entries = append(out.Entries, fe)
	}
	sort.Slice(out.Entries, func(i, j int) bool {
		a, b := out.Entries[i], out.Entries[j]
		if a.Dir != b.Dir {
			return a.Dir
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
	return out, nil
}

// FolderNode is one folder of the Saved tree.
type FolderNode struct {
	Path  string `json:"path"`
	Name  string `json:"name"`
	Depth int    `json:"depth"`
}

// SavedTree lists every folder (depth first, alphabetical) for the folder picker.
func (m *Manager) SavedTree() []FolderNode {
	out := []FolderNode{}
	var walk func(abs, rel string, depth int)
	walk = func(abs, rel string, depth int) {
		if len(out) >= 3000 || depth > 20 {
			return
		}
		es, err := os.ReadDir(abs)
		if err != nil {
			return
		}
		var names []string
		for _, e := range es {
			if e.IsDir() && !strings.HasPrefix(e.Name(), ".") && e.Type()&fs.ModeSymlink == 0 {
				names = append(names, e.Name())
			}
		}
		sort.Slice(names, func(i, j int) bool { return strings.ToLower(names[i]) < strings.ToLower(names[j]) })
		for _, n := range names {
			p := n
			if rel != "" {
				p = rel + "/" + n
			}
			out = append(out, FolderNode{Path: p, Name: n, Depth: depth})
			walk(filepath.Join(abs, n), p, depth+1)
		}
	}
	walk(m.Config.SavedDir, "", 0)
	return out
}

// ------------------------------------------------------------ operations

// MoveResult tells where a file went.
type MoveResult struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// FailResult tells why a file was left alone.
type FailResult struct {
	Path  string `json:"path"`
	Error string `json:"error"`
}

// OpResult is the outcome of an operation on several files.
type OpResult struct {
	Done   []MoveResult `json:"done"`
	Failed []FailResult `json:"failed"`
}

// Mkdir creates a folder in the Saved tree and returns its path.
func (m *Manager) Mkdir(parent, name string) (string, error) {
	name = strings.TrimSpace(name)
	if err := fsutil.ValidName(name); err != nil {
		return "", err
	}
	dir, err := m.SavedAbs(parent)
	if err != nil {
		return "", err
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return "", httpx.NewError(404, "folder not found")
	}
	if fsutil.Exists(filepath.Join(dir, name)) {
		return "", httpx.NewError(409, "a file or folder with this name already exists")
	}
	if err := os.Mkdir(filepath.Join(dir, name), 0o750); err != nil {
		return "", err
	}
	p, _ := fsutil.CleanRel(parent)
	if p != "" {
		p += "/"
	}
	return p + name, nil
}

// RenameSaved renames a file or folder in place (never overwrites).
func (m *Manager) RenameSaved(rel, newName string) (string, error) {
	rel, err := fsutil.CleanRel(rel)
	if err != nil || rel == "" {
		return "", httpx.BadRequest("invalid path")
	}
	newName = strings.TrimSpace(newName)
	if err := fsutil.ValidName(newName); err != nil {
		return "", err
	}
	src, err := m.SavedAbs(rel)
	if err != nil {
		return "", err
	}
	fi, err := os.Lstat(src)
	if err != nil {
		return "", httpx.NewError(404, "not found")
	}
	dst := filepath.Join(filepath.Dir(src), newName)
	if dst == src {
		return rel, nil
	}
	if err := m.BusyErr(SavedPrefix + rel); err != nil {
		return "", err
	}
	if fsutil.Exists(dst) && !strings.EqualFold(filepath.Base(src), newName) { // case-only renames are fine
		return "", httpx.NewError(409, "a file or folder with this name already exists")
	}
	if err := os.Rename(src, dst); err != nil {
		return "", err
	}
	if !fi.IsDir() {
		chat.Move(filepath.Dir(src), filepath.Base(src), filepath.Dir(dst), newName, false)
	}
	newRel := newName
	if i := strings.LastIndex(rel, "/"); i >= 0 {
		newRel = rel[:i+1] + newName
	}
	m.rekey(fi.IsDir(), SavedPrefix+rel, SavedPrefix+newRel)
	if !fi.IsDir() {
		m.meta.clearTitle(SavedPrefix + newRel)
	}
	return newRel, nil
}

// RenameRecording renames a temporary recording (never overwrites).
func (m *Manager) RenameRecording(name, newName string) (string, error) {
	newName = strings.TrimSpace(newName)
	if !fsutil.SafeName(name) || fsutil.ValidName(newName) != nil || !fsutil.SafeName(newName) {
		return "", httpx.BadRequest("invalid name")
	}
	if newName == name {
		return name, nil
	}
	src, dst := filepath.Join(m.Config.RecDir, name), filepath.Join(m.Config.RecDir, newName)
	if !fsutil.Exists(src) {
		return "", httpx.NewError(404, "not found")
	}
	if err := m.BusyErr(name); err != nil {
		return "", err
	}
	if fsutil.Exists(dst) && !strings.EqualFold(name, newName) {
		return "", httpx.NewError(409, "a file or folder with this name already exists")
	}
	if err := os.Rename(src, dst); err != nil {
		return "", err
	}
	chat.Move(m.Config.RecDir, name, m.Config.RecDir, newName, false)
	m.meta.rekey(name, newName)
	m.meta.clearTitle(newName)
	return newName, nil
}

func (m *Manager) rekey(isDir bool, from, to string) {
	if isDir {
		m.meta.rekeyPrefix(from+"/", to+"/")
	} else {
		m.meta.rekey(from, to)
	}
}

// MoveSaved moves files and folders inside the Saved tree to the folder dest.
func (m *Manager) MoveSaved(paths []string, dest string) (*OpResult, error) {
	return m.transferSaved(paths, dest, false)
}

// CopySaved copies files and folders to the folder dest (names are made unique).
func (m *Manager) CopySaved(paths []string, dest string) (*OpResult, error) {
	return m.transferSaved(paths, dest, true)
}

func (m *Manager) transferSaved(paths []string, dest string, cp bool) (*OpResult, error) {
	dest, err := fsutil.CleanRel(dest)
	if err != nil {
		return nil, err
	}
	dstDir, err := m.SavedAbs(dest)
	if err != nil {
		return nil, err
	}
	if fi, err := os.Stat(dstDir); err != nil || !fi.IsDir() {
		return nil, httpx.NewError(404, "destination folder not found")
	}
	res := &OpResult{Done: []MoveResult{}, Failed: []FailResult{}}
	fail := func(p string, err error) { res.Failed = append(res.Failed, FailResult{p, err.Error()}) }
	for _, p := range paths {
		rel, err := fsutil.CleanRel(p)
		if err != nil || rel == "" {
			fail(p, httpx.BadRequest("invalid path"))
			continue
		}
		src, err := m.SavedAbs(rel)
		if err != nil {
			fail(p, err)
			continue
		}
		fi, err := os.Lstat(src)
		if err != nil {
			fail(p, errors.New("not found"))
			continue
		}
		if fi.Mode()&fs.ModeSymlink != 0 {
			fail(p, errors.New("not supported"))
			continue
		}
		if fi.IsDir() && fsutil.Within(src, dstDir) {
			fail(p, errors.New("cannot put a folder into itself"))
			continue
		}
		if !cp && filepath.Dir(src) == dstDir { // already there
			res.Done = append(res.Done, MoveResult{rel, rel})
			continue
		}
		if !cp {
			if err := m.BusyErr(SavedPrefix + rel); err != nil {
				fail(p, err)
				continue
			}
		}
		name := fsutil.UniqueTarget(dstDir, filepath.Base(src), fi.IsDir())
		dst := filepath.Join(dstDir, name)
		newRel := name
		if dest != "" {
			newRel = dest + "/" + name
		}
		if cp {
			if fi.IsDir() {
				err = fsutil.CopyTree(src, dst)
				if err != nil {
					_ = os.RemoveAll(dst)
				}
			} else {
				err = fsutil.CopyRegular(src, dst)
			}
			if err == nil {
				m.copyMeta(fi.IsDir(), SavedPrefix+rel, SavedPrefix+newRel)
				if !fi.IsDir() {
					chat.Move(filepath.Dir(src), filepath.Base(src), dstDir, name, true)
				}
			}
		} else {
			err = fsutil.MoveEntry(src, dst)
			if err == nil {
				m.rekey(fi.IsDir(), SavedPrefix+rel, SavedPrefix+newRel)
				if !fi.IsDir() {
					chat.Move(filepath.Dir(src), filepath.Base(src), dstDir, name, false)
				}
			}
		}
		if err != nil {
			fail(p, err)
			continue
		}
		res.Done = append(res.Done, MoveResult{rel, newRel})
	}
	return res, nil
}

func (m *Manager) copyMeta(isDir bool, from, to string) {
	if isDir {
		m.meta.copyPrefix(from+"/", to+"/")
	} else {
		m.meta.copy(from, to)
	}
}

// DeleteSaved removes files and folders (folders recursively).
func (m *Manager) DeleteSaved(paths []string) *OpResult {
	res := &OpResult{Done: []MoveResult{}, Failed: []FailResult{}}
	for _, p := range paths {
		rel, err := fsutil.CleanRel(p)
		var abs string
		if err == nil && rel != "" {
			abs, err = m.SavedAbs(rel)
		} else if err == nil {
			err = httpx.BadRequest("invalid path")
		}
		if err == nil {
			err = m.BusyErr(SavedPrefix + rel)
		}
		if err == nil {
			if fi, e := os.Lstat(abs); e == nil {
				err = os.RemoveAll(abs)
				if err == nil && !fi.IsDir() {
					chat.Remove(filepath.Dir(abs), filepath.Base(abs))
				}
			}
		}
		if err != nil {
			res.Failed = append(res.Failed, FailResult{p, err.Error()})
			continue
		}
		m.meta.removePrefix(SavedPrefix + rel)
		res.Done = append(res.Done, MoveResult{From: rel})
	}
	return res
}

// SaveRecordings moves recordings into the Saved tree (folder dest, "" = root).
func (m *Manager) SaveRecordings(names []string, dest string) (*OpResult, error) {
	dest, err := fsutil.CleanRel(dest)
	if err != nil {
		return nil, err
	}
	dstDir, err := m.SavedAbs(dest)
	if err != nil {
		return nil, err
	}
	if fi, err := os.Stat(dstDir); err != nil || !fi.IsDir() {
		return nil, httpx.NewError(404, "destination folder not found")
	}
	res := &OpResult{Done: []MoveResult{}, Failed: []FailResult{}}
	for _, n := range names {
		var err error
		if !fsutil.SafeName(n) {
			err = httpx.BadRequest("invalid file name")
		} else {
			err = m.BusyErr(n)
		}
		if err == nil {
			src := filepath.Join(m.Config.RecDir, n)
			if !fsutil.Exists(src) {
				err = httpx.NewError(404, "file not found")
			} else {
				name := fsutil.UniqueTarget(dstDir, n, false)
				rel := name
				if dest != "" {
					rel = dest + "/" + name
				}
				if err = fsutil.MoveEntry(src, filepath.Join(dstDir, name)); err == nil {
					chat.Move(m.Config.RecDir, n, dstDir, name, false)
					m.meta.rekey(n, SavedPrefix+rel)
					res.Done = append(res.Done, MoveResult{n, rel})
					continue
				}
			}
		}
		res.Failed = append(res.Failed, FailResult{n, err.Error()})
	}
	return res, nil
}

// RestoreRecordings moves files from the Saved tree back to the recordings list.
func (m *Manager) RestoreRecordings(paths []string) *OpResult {
	res := &OpResult{Done: []MoveResult{}, Failed: []FailResult{}}
	for _, p := range paths {
		rel, err := fsutil.CleanRel(p)
		var src string
		if err == nil {
			if rel == "" || !fsutil.IsMedia(rel) {
				err = httpx.BadRequest("only video files can go back to recordings")
			} else {
				src, err = m.SavedAbs(rel)
			}
		}
		if err == nil {
			if fi, e := os.Lstat(src); e != nil || !fi.Mode().IsRegular() {
				err = httpx.NewError(404, "file not found")
			}
		}
		if err == nil {
			err = m.BusyErr(SavedPrefix + rel)
		}
		if err == nil {
			name := fsutil.UniqueName(m.Config.RecDir, filepath.Base(src))
			if err = fsutil.MoveEntry(src, filepath.Join(m.Config.RecDir, name)); err == nil {
				chat.Move(filepath.Dir(src), filepath.Base(src), m.Config.RecDir, name, false)
				m.meta.rekey(SavedPrefix+rel, name)
				m.freshen(filepath.Join(m.Config.RecDir, name))
				res.Done = append(res.Done, MoveResult{rel, name})
				continue
			}
		}
		res.Failed = append(res.Failed, FailResult{p, err.Error()})
	}
	return res
}

// MigrateSaved moves the files of the old "saved" flag list (saved.json) into
// the Saved tree. It runs once; the list is renamed afterwards.
func (m *Manager) MigrateSaved(listPath string) {
	b, err := os.ReadFile(listPath)
	if err != nil {
		return
	}
	names := parseNameList(b)
	if err := fsutil.EnsureDir(m.Config.SavedDir); err != nil {
		return
	}
	for _, n := range names {
		if !fsutil.SafeName(n) {
			continue
		}
		src := filepath.Join(m.Config.RecDir, n)
		if !fsutil.Exists(src) {
			continue
		}
		name := fsutil.UniqueTarget(m.Config.SavedDir, n, false)
		if fsutil.MoveEntry(src, filepath.Join(m.Config.SavedDir, name)) == nil {
			m.meta.rekey(n, SavedPrefix+name)
		}
	}
	_ = os.Rename(listPath, listPath+".migrated")
}

// MoveRenameSaved moves / renames srcRel to dstRel (a full new path; the target must not exist).
func (m *Manager) MoveRenameSaved(srcRel, dstRel string) error {
	srcRel, err := fsutil.CleanRel(srcRel)
	if err != nil || srcRel == "" {
		return httpx.BadRequest("invalid path")
	}
	dstRel, err = fsutil.CleanRel(dstRel)
	if err != nil || dstRel == "" {
		return httpx.BadRequest("invalid path")
	}
	src, err := m.SavedAbs(srcRel)
	if err != nil {
		return err
	}
	dst, err := m.SavedAbs(dstRel)
	if err != nil {
		return err
	}
	fi, err := os.Lstat(src)
	if err != nil || fi.Mode()&fs.ModeSymlink != 0 {
		return httpx.NewError(404, "not found")
	}
	if src == dst {
		return nil
	}
	if pi, err := os.Stat(filepath.Dir(dst)); err != nil || !pi.IsDir() {
		return httpx.NewError(404, "destination folder not found")
	}
	if fsutil.Exists(dst) && !strings.EqualFold(src, dst) {
		return httpx.NewError(409, "target already exists")
	}
	if fi.IsDir() && fsutil.Within(src, dst) {
		return httpx.BadRequest("cannot put a folder into itself")
	}
	if err := m.BusyErr(SavedPrefix + srcRel); err != nil {
		return err
	}
	if err := fsutil.MoveEntry(src, dst); err != nil {
		return err
	}
	if !fi.IsDir() {
		chat.Move(filepath.Dir(src), filepath.Base(src), filepath.Dir(dst), filepath.Base(dst), false)
	}
	m.rekey(fi.IsDir(), SavedPrefix+srcRel, SavedPrefix+dstRel)
	if !fi.IsDir() && filepath.Base(src) != filepath.Base(dst) {
		m.meta.clearTitle(SavedPrefix + dstRel)
	}
	m.LibraryChanged()
	return nil
}
