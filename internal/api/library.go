package api

import (
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Karatells/streamlink-studio/internal/chat"
	"github.com/Karatells/streamlink-studio/internal/fsutil"
	"github.com/Karatells/streamlink-studio/internal/httpx"
	"github.com/Karatells/streamlink-studio/internal/studio"
)

// GET /api/library
func (a *API) library(w http.ResponseWriter, r *http.Request) {
	trash := a.m.Trash()
	var tsize int64
	for _, t := range trash {
		tsize += t.Size
	}
	httpx.WriteJSON(w, 200, map[string]any{"items": a.m.Library(), "folders": a.m.SavedTree(),
		"trash": map[string]any{"count": len(trash), "size": tsize}, "disk": fsutil.Disk(a.m.Config.RecDir)})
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
	if rel, ok := strings.CutPrefix(in.Ref, studio.SavedPrefix); ok {
		if ref, err = a.m.RenameSaved(rel, in.Name); err == nil {
			ref = studio.SavedPrefix + ref
		}
	} else {
		ref, err = a.m.RenameRecording(in.Ref, in.Name)
	}
	if err != nil {
		httpx.WriteErr(w, err)
		return
	}
	a.m.LibraryChanged()
	httpx.WriteJSON(w, 200, map[string]string{"ref": ref})
}

// GET /api/activity?ref=<name | saved/path>&bins=96: chat messages per time slice.
func (a *API) activity(w http.ResponseWriter, r *http.Request) {
	ref := r.URL.Query().Get("ref")
	p, err := a.m.RefPath(ref)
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
		dur = a.m.ProbeDuration(p)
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

func queryInt(r *http.Request, k string, def int) int {
	if v := r.URL.Query().Get(k); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 && n <= 1_000_000 {
			return n
		}
	}
	return def
}

// GET /api/cleanup[?days=&max_gb=&min_free_gb=&min_free_action=] previews the rules
// (the saved ones, or those passed in the query).
func (a *API) cleanupPreview(w http.ResponseWriter, r *http.Request) {
	rules := studio.RulesFrom(a.m.Store.Settings())
	rules.Days = queryInt(r, "days", rules.Days)
	rules.MaxGB = queryInt(r, "max_gb", rules.MaxGB)
	rules.MinFreeGB = queryInt(r, "min_free_gb", rules.MinFreeGB)
	if v := r.URL.Query().Get("min_free_action"); v == "warn" || v == "clean" {
		rules.Action = v
	}
	plan := a.m.PlanCleanup(rules, time.Now())
	lib := a.m.LibrarySize()
	httpx.WriteJSON(w, 200, map[string]any{"plan": plan, "rules": rules, "disk": fsutil.Disk(a.m.Config.RecDir), "saved_size": lib.SavedBytes, "saved_count": lib.Saved})
}

// POST /api/cleanup/run applies the saved rules now.
func (a *API) cleanupRun(w http.ResponseWriter, r *http.Request) {
	rules := studio.RulesFrom(a.m.Store.Settings())
	if !rules.Any() {
		httpx.WriteErr(w, httpx.BadRequest("no cleanup rule is set"))
		return
	}
	n, size := a.m.RunCleanup(rules)
	httpx.WriteJSON(w, 200, map[string]any{"deleted": n, "freed": size})
}

// GET /api/thumb?ref=<name | saved/path>
func (a *API) thumb(w http.ResponseWriter, r *http.Request) {
	p, err := a.m.Thumb(r.Context(), r.URL.Query().Get("ref"))
	if err != nil {
		if r.Context().Err() == nil {
			httpx.WriteErr(w, err)
		}
		return
	}
	if fi, err := os.Stat(p); err == nil && time.Since(fi.ModTime()) > 24*time.Hour {
		now := time.Now()
		_ = os.Chtimes(p, now, now) // "used recently" for pruning
	}
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Header().Set("Content-Type", "image/jpeg")
	http.ServeFile(w, r, p)
}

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
	done, ids, failed := []string{}, []string{}, []studio.FailResult{}
	for _, ref := range refs {
		var err error
		if in.Permanent {
			err = a.m.DeleteForever(ref)
		} else {
			var it *studio.TrashItem
			if it, err = a.m.MoveToTrash(ref); err == nil {
				ids = append(ids, it.ID)
			}
		}
		if err != nil {
			failed = append(failed, studio.FailResult{Path: ref, Error: err.Error()})
			continue
		}
		done = append(done, ref)
	}
	a.m.LibraryChanged()
	httpx.WriteJSON(w, 200, map[string]any{"done": done, "trash": ids, "failed": failed})
}

func (a *API) trashList(w http.ResponseWriter, r *http.Request) {
	items := a.m.Trash()
	var size int64
	for i := range items {
		size += items[i].Size
		items[i].Meta = nil
	}
	httpx.WriteJSON(w, 200, map[string]any{"items": items, "size": size, "days": studio.TrashDays(a.m.Store.Settings())})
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
		done, failed := []string{}, []studio.FailResult{}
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
				failed = append(failed, studio.FailResult{Path: id, Error: err.Error()})
				continue
			}
			done = append(done, res)
		}
		a.m.LibraryChanged()
		httpx.WriteJSON(w, 200, map[string]any{"done": done, "failed": failed, "freed": freed})
	}
}
