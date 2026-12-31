package api

import (
	"net/http"
	"strings"
	"time"

	"github.com/Karatells/streamlink-studio/internal/httpx"
	"github.com/Karatells/streamlink-studio/internal/notify"
	"github.com/Karatells/streamlink-studio/internal/telegram"
)

func (a *API) gotifyStatus(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, 200, a.m.Gotify.Status())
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
	s := a.m.Store.Settings()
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
	if err := a.m.Gotify.Test(s); err != nil {
		httpx.WriteErr(w, httpx.NewError(502, err.Error()))
		return
	}
	httpx.WriteJSON(w, 200, map[string]bool{"ok": true})
}

func (a *API) listNotifications(w http.ResponseWriter, r *http.Request) {
	items, lastRead := a.m.Notes.List()
	httpx.WriteJSON(w, 200, map[string]any{"items": items, "last_read": lastRead, "types": notify.Types})
}

func (a *API) readNotifications(w http.ResponseWriter, r *http.Request) {
	a.m.Notes.MarkAllRead()
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) clearNotifications(w http.ResponseWriter, r *http.Request) {
	a.m.Notes.Clear()
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) telegramStatus(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, 200, a.tg.Status())
}

// telegramTest checks the token (posted or saved) and greets every allowed user.
func (a *API) telegramTest(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token *string `json:"token"`
		Lang  *string `json:"lang"`
	}
	if err := httpx.ReadJSON(r, &in); err != nil {
		httpx.WriteErr(w, err)
		return
	}
	s := a.m.Store.Settings()
	if in.Token != nil && strings.TrimSpace(*in.Token) != "" {
		s.TelegramToken = strings.TrimSpace(*in.Token)
	}
	if in.Lang != nil {
		s.TelegramLang = *in.Lang
	}
	if !telegram.TokenRe.MatchString(s.TelegramToken) {
		httpx.WriteErr(w, httpx.BadRequest("that does not look like a Telegram bot token (123456:ABC...)"))
		return
	}
	res, err := a.tg.Test(r.Context(), s)
	if err != nil {
		httpx.WriteErr(w, httpx.NewError(502, err.Error()))
		return
	}
	httpx.WriteJSON(w, 200, res)
}

// telegramLogin signs in somebody who opened the panel inside Telegram.
func (a *API) telegramLogin(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Data string `json:"data"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := httpx.ReadJSON(r, &in); err != nil {
		httpx.WriteErr(w, err)
		return
	}
	uid, err := a.tg.AppUser(in.Data, time.Now())
	if err != nil {
		httpx.WriteErr(w, httpx.NewError(http.StatusForbidden, err.Error()))
		return
	}
	a.auth.AppLogin(w, r, uid)
	httpx.WriteJSON(w, 200, map[string]bool{"ok": true})
}
