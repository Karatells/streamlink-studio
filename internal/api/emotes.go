package api

import (
	"net/http"

	"github.com/Karatells/streamlink-studio/internal/httpx"
)

// GET /api/emotes?ref=<name | saved/path>
func (a *API) emoteNames(w http.ResponseWriter, r *http.Request) {
	names, err := a.m.EmoteNames(r.Context(), r.URL.Query().Get("ref"))
	if err != nil {
		httpx.WriteErr(w, err)
		return
	}
	httpx.WriteJSON(w, 200, map[string]any{"names": names})
}

// GET /api/emote/{source}/{id}
func (a *API) emote(w http.ResponseWriter, r *http.Request) {
	b, typ, err := a.m.Emotes.Image(r.Context(), r.PathValue("source"), r.PathValue("id"))
	if err != nil {
		httpx.WriteErr(w, httpx.NewError(404, "no such emote"))
		return
	}
	h := w.Header()
	h.Set("Content-Type", typ)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "private, max-age=31536000, immutable")
	_, _ = w.Write(b)
}
