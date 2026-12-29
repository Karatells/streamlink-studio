package api

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Karatells/streamlink-studio/internal/fsutil"
	"github.com/Karatells/streamlink-studio/internal/httpx"
	"github.com/Karatells/streamlink-studio/internal/studio"
)

func (a *API) recordings(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, 200, a.m.ListRecordings())
}

func (a *API) recPath(w http.ResponseWriter, r *http.Request) (string, bool) {
	name := r.PathValue("name")
	if !fsutil.SafeName(name) {
		httpx.WriteErr(w, httpx.BadRequest("invalid file name"))
		return "", false
	}
	p := filepath.Join(a.m.Config.RecDir, name)
	if fi, err := os.Stat(p); err != nil || fi.IsDir() {
		httpx.WriteErr(w, httpx.NewError(404, "file not found"))
		return "", false
	}
	return p, true
}

func (a *API) streamRec(download bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, ok := a.recPath(w, r)
		if !ok {
			return
		}
		if download {
			w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(filepath.Base(p)))
		}
		http.ServeFile(w, r, p) // supports Range requests (seeking)
	}
}

func (a *API) deleteRec(w http.ResponseWriter, r *http.Request) {
	p, ok := a.recPath(w, r)
	if !ok {
		return
	}
	if err := a.m.BusyErr(filepath.Base(p)); err != nil {
		httpx.WriteErr(w, err)
		return
	}
	if err := a.m.RemoveRecording(filepath.Base(p)); err != nil {
		httpx.WriteErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// recNames validates a list of file names coming from the client.
func (a *API) recNames(names []string) ([]string, error) {
	if len(names) == 0 {
		return nil, httpx.BadRequest("no files selected")
	}
	if len(names) > 200 {
		return nil, httpx.BadRequest("too many files selected")
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(names))
	for _, n := range names {
		if studio.IsSavedRef(n) {
			if rel, err := fsutil.CleanRel(strings.TrimPrefix(n, studio.SavedPrefix)); err != nil || rel == "" {
				return nil, httpx.BadRequest("invalid file name")
			}
		} else if !fsutil.SafeName(n) {
			return nil, httpx.BadRequest("invalid file name")
		}
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	return out, nil
}

// bulkDeleteRecs deletes several recordings; files that are being recorded or processed are skipped.
func (a *API) bulkDeleteRecs(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Names []string `json:"names"`
	}
	if err := httpx.ReadJSON(r, &in); err != nil {
		httpx.WriteErr(w, err)
		return
	}
	names, err := a.recNames(in.Names)
	if err != nil {
		httpx.WriteErr(w, err)
		return
	}
	deleted, failed := []string{}, []string{}
	for _, n := range names {
		if a.m.BusyFile(n) {
			failed = append(failed, n)
			continue
		}
		if err := a.m.RemoveRecording(n); err != nil {
			failed = append(failed, n)
			continue
		}
		deleted = append(deleted, n)
	}
	httpx.WriteJSON(w, 200, map[string]any{"deleted": deleted, "failed": failed})
}

// saveRecs moves recordings into the Saved file manager (optionally into a folder).
func (a *API) saveRecs(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Names []string `json:"names"`
		Dest  string   `json:"dest"`
	}
	if err := httpx.ReadJSON(r, &in); err != nil {
		httpx.WriteErr(w, err)
		return
	}
	names, err := a.recNames(in.Names)
	if err != nil {
		httpx.WriteErr(w, err)
		return
	}
	res, err := a.m.SaveRecordings(names, in.Dest)
	if err != nil {
		httpx.WriteErr(w, err)
		return
	}
	a.m.LibraryChanged()
	httpx.WriteJSON(w, 200, res)
}

// mergeRecs joins several files (recordings or Saved files) into one, oldest
// first, without re-encoding. dest (optional) is a Saved folder for the result.
func (a *API) mergeRecs(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Names         []string `json:"names"`
		DeleteSources bool     `json:"delete_sources"`
		Dest          *string  `json:"dest"`
	}
	if err := httpx.ReadJSON(r, &in); err != nil {
		httpx.WriteErr(w, err)
		return
	}
	names, err := a.recNames(in.Names)
	if err != nil {
		httpx.WriteErr(w, err)
		return
	}
	if len(names) < 2 {
		httpx.WriteErr(w, httpx.BadRequest("select at least two files to merge"))
		return
	}
	items := make([]studio.RecInfo, 0, len(names))
	for _, n := range names {
		ri, err := a.m.InfoFor(n)
		if err != nil {
			httpx.WriteErr(w, err)
			return
		}
		items = append(items, ri)
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].Started.Before(items[j].Started) }) // oldest first
	j, err := a.m.Merge(items, in.DeleteSources, in.Dest)
	if err != nil {
		httpx.WriteErr(w, err)
		return
	}
	httpx.WriteJSON(w, 202, j)
}

// compressRecs queues re-encode jobs (x264/x265) for the selected recordings.
func (a *API) compressRecs(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Names []string `json:"names"`
		studio.CompressOpts
	}
	if err := httpx.ReadJSON(r, &in); err != nil {
		httpx.WriteErr(w, err)
		return
	}
	names, err := a.recNames(in.Names)
	if err != nil {
		httpx.WriteErr(w, err)
		return
	}
	jobs, err := a.m.Compress(names, in.CompressOpts)
	if err != nil {
		httpx.WriteErr(w, err)
		return
	}
	httpx.WriteJSON(w, 202, jobs)
}

func (a *API) convertRec(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.recPath(w, r); !ok {
		return
	}
	j, err := a.m.Convert(r.PathValue("name"))
	if err != nil {
		httpx.WriteErr(w, err)
		return
	}
	httpx.WriteJSON(w, 202, j)
}

func (a *API) trimRec(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.recPath(w, r); !ok {
		return
	}
	var in struct {
		Start float64 `json:"start"`
		End   float64 `json:"end"`
		Mode  string  `json:"mode"`
		Dest  *string `json:"dest"`
	}
	if err := httpx.ReadJSON(r, &in); err != nil {
		httpx.WriteErr(w, err)
		return
	}
	j, err := a.m.Trim(r.PathValue("name"), in.Start, in.End, in.Mode, in.Dest)
	if err != nil {
		httpx.WriteErr(w, err)
		return
	}
	httpx.WriteJSON(w, 202, j)
}
