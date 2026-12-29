package main

import (
	"net/http"
	"strings"

	"github.com/Karatells/streamlink-studio/internal/httpx"
	"github.com/Karatells/streamlink-studio/internal/notify"
)

// ------------------------------------------------------------ HTTP

func (a *API) gotifyStatus(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, 200, a.m.gotify.Status())
}

// gotifyTest sends a test message using the posted values, falling back to the
// saved ones (so the stored token never has to travel to the browser).
func (a *API) gotifyTest(w http.ResponseWriter, r *http.Request) {
	var in struct {
		URL   *string `json:"url"`
		Token *string `json:"token"`
		Lang  *string `json:"lang"`
	}
	if err := httpx.ReadJSON(r, &in); err != nil {
		httpx.WriteErr(w, err)
		return
	}
	s := a.m.st.Settings()
	if in.URL != nil {
		s.GotifyURL = strings.TrimSpace(*in.URL)
	}
	if in.Token != nil && strings.TrimSpace(*in.Token) != "" {
		s.GotifyToken = strings.TrimSpace(*in.Token)
	}
	if in.Lang != nil {
		s.GotifyLang = *in.Lang
	}
	if _, err := notify.CleanGotifyURL(s.GotifyURL); err != nil {
		httpx.WriteErr(w, httpx.BadRequest(err.Error()))
		return
	}
	if s.GotifyToken == "" {
		httpx.WriteErr(w, httpx.BadRequest("Gotify application token is empty"))
		return
	}
	if err := a.m.gotify.Test(s); err != nil {
		httpx.WriteErr(w, httpx.NewError(502, err.Error()))
		return
	}
	httpx.WriteJSON(w, 200, map[string]bool{"ok": true})
}

// ------------------------------------------------------------- HTTP

func (a *API) listNotifications(w http.ResponseWriter, r *http.Request) {
	items, lastRead := a.m.notes.List()
	httpx.WriteJSON(w, 200, map[string]any{"items": items, "last_read": lastRead, "types": notify.Types})
}

func (a *API) readNotifications(w http.ResponseWriter, r *http.Request) {
	a.m.notes.MarkAllRead()
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) clearNotifications(w http.ResponseWriter, r *http.Request) {
	a.m.notes.Clear()
	w.WriteHeader(http.StatusNoContent)
}
