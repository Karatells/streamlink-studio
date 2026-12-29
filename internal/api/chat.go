package api

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"

	"github.com/Karatells/streamlink-studio/internal/chat"
	"github.com/Karatells/streamlink-studio/internal/fsutil"
	"github.com/Karatells/streamlink-studio/internal/httpx"
	"github.com/Karatells/streamlink-studio/internal/studio"
)

// serveChat sends one chat file of a video (inline text, or a download with ?dl=1).
func serveChat(w http.ResponseWriter, r *http.Request, dir, video, format string) {
	if !chat.ValidFormat(format) {
		httpx.WriteErr(w, httpx.BadRequest("unknown chat format"))
		return
	}
	p := filepath.Join(dir, chat.Name(chat.Stem(video), format))
	if fi, err := os.Lstat(p); err != nil || !fi.Mode().IsRegular() {
		httpx.WriteErr(w, httpx.NewError(404, "no chat saved for this video"))
		return
	}
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "sandbox")
	if format == "jsonl" {
		h.Set("Content-Type", "application/x-ndjson; charset=utf-8")
	} else {
		h.Set("Content-Type", "text/plain; charset=utf-8")
	}
	if r.URL.Query().Get("dl") == "1" {
		h.Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(filepath.Base(p)))
	}
	http.ServeFile(w, r, p)
}

func (a *API) recChat(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !fsutil.SafeName(name) {
		httpx.WriteErr(w, httpx.BadRequest("invalid file name"))
		return
	}
	serveChat(w, r, a.m.Config.RecDir, name, r.PathValue("fmt"))
}

func (a *API) savedChat(w http.ResponseWriter, r *http.Request) {
	p, ok := a.savedFile(w, r.PathValue("path"))
	if !ok {
		return
	}
	serveChat(w, r, filepath.Dir(p), filepath.Base(p), r.PathValue("fmt"))
}

// GET /api/moments?ref=<name | saved/path>&n=8&sens=low|normal|high
func (a *API) moments(w http.ResponseWriter, r *http.Request) {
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
	cp := filepath.Join(filepath.Dir(p), chat.Name(chat.Stem(filepath.Base(p)), "jsonl"))
	if fi, err := os.Lstat(cp); err != nil || !fi.Mode().IsRegular() {
		httpx.WriteErr(w, httpx.NewError(404, "no chat saved for this video (enable the JSONL format in the chat settings)"))
		return
	}
	msgs, err := chat.ReadJSONL(cp)
	if err != nil {
		httpx.WriteErr(w, err)
		return
	}
	dur := a.m.ProbeDuration(p)
	httpx.WriteJSON(w, 200, map[string]any{"moments": chat.Detect(msgs, dur, queryInt(r, "n", chat.MomentDefault), r.URL.Query().Get("sens")),
		"messages": len(msgs), "duration": dur})
}

// POST /api/moments/clip {ref, clips:[{start,end}], mode, dest}
func (a *API) momentClips(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Ref   string `json:"ref"`
		Clips []struct {
			Start float64 `json:"start"`
			End   float64 `json:"end"`
		} `json:"clips"`
		Mode string  `json:"mode"`
		Dest *string `json:"dest"`
	}
	if err := httpx.ReadJSON(r, &in); err != nil {
		httpx.WriteErr(w, err)
		return
	}
	if len(in.Clips) == 0 || len(in.Clips) > chat.MomentMaxN {
		httpx.WriteErr(w, httpx.BadRequest("choose 1-"+strconv.Itoa(chat.MomentMaxN)+" clips"))
		return
	}
	jobs := []*studio.Job{}
	for _, c := range in.Clips {
		label := "moment_" + clockLabel(c.Start)
		j, err := a.m.TrimNamed(in.Ref, c.Start, c.End, in.Mode, in.Dest, label)
		if err != nil {
			if len(jobs) == 0 {
				httpx.WriteErr(w, err)
				return
			}
			break
		}
		jobs = append(jobs, j)
	}
	httpx.WriteJSON(w, 202, jobs)
}

func clockLabel(sec float64) string {
	s := int(sec)
	return fmt.Sprintf("%02d-%02d-%02d", s/3600, s%3600/60, s%60)
}
