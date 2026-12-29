package main

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"

	"github.com/Karatells/streamlink-studio/internal/chat"
	"github.com/Karatells/streamlink-studio/internal/httpx"
)

// GET /api/moments?ref=<name | saved/path>&n=8&sens=low|normal|high
func (a *API) moments(w http.ResponseWriter, r *http.Request) {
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
	dur := a.m.probeDuration(p)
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
	jobs := []*Job{}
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
