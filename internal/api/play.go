package api

import (
	"net/http"
	"strconv"

	"github.com/Karatells/streamlink-studio/internal/httpx"
)

// GET /api/play/info?ref=<name | saved/path>
func (a *API) playInfo(w http.ResponseWriter, r *http.Request) {
	p, err := a.m.Playback(r.URL.Query().Get("ref"))
	if err != nil {
		httpx.WriteErr(w, err)
		return
	}
	httpx.WriteJSON(w, 200, p)
}

// flushWriter passes every piece on at once and remembers whether there was any.
type flushWriter struct {
	w    http.ResponseWriter
	sent bool
}

func (f *flushWriter) Write(b []byte) (int, error) {
	if !f.sent {
		f.sent = true
		h := f.w.Header()
		h.Set("Content-Type", "video/mp4")
		h.Set("Cache-Control", "no-store")
		h.Set("X-Accel-Buffering", "no") // nginx would hold a running recording back
	}
	n, err := f.w.Write(b)
	if err == nil {
		_ = http.NewResponseController(f.w).Flush()
	}
	return n, err
}

// GET /api/play?ref=&from=<seconds> repacks a video for the player of the page.
func (a *API) play(w http.ResponseWriter, r *http.Request) {
	from, err := strconv.ParseFloat(r.URL.Query().Get("from"), 64)
	if err != nil || !(from >= 0 && from < 1e7) {
		from = 0
	}
	out := &flushWriter{w: w}
	if err := a.m.Play(r.Context(), r.URL.Query().Get("ref"), from, out); err != nil && !out.sent {
		httpx.WriteErr(w, err)
	}
}

// PUT /api/watched {ref, pos, dur}
func (a *API) putWatched(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Ref string  `json:"ref"`
		Pos float64 `json:"pos"`
		Dur float64 `json:"dur"`
	}
	err := httpx.ReadJSON(r, &in)
	if err == nil {
		err = a.m.SetWatched(in.Ref, in.Pos, in.Dur)
	}
	if err != nil {
		httpx.WriteErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// DELETE /api/watched[?ref=] forgets one video or the whole history.
func (a *API) deleteWatched(w http.ResponseWriter, r *http.Request) {
	a.m.ForgetWatched(r.URL.Query().Get("ref"))
	w.WriteHeader(http.StatusNoContent)
}
