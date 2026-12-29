package api

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Karatells/streamlink-studio/internal/fsutil"
	"github.com/Karatells/streamlink-studio/internal/httpx"
	"github.com/Karatells/streamlink-studio/internal/store"
	"github.com/Karatells/streamlink-studio/internal/streamlink"
	"github.com/Karatells/streamlink-studio/internal/studio"
)

func (a *API) createChannel(w http.ResponseWriter, r *http.Request) {
	var in studio.ChannelInput
	if err := httpx.ReadJSON(r, &in); err != nil {
		httpx.WriteErr(w, err)
		return
	}
	ch := store.Channel{ID: store.NewID(), AuthMode: "global", AutoRecord: true, CreatedAt: time.Now()}
	if in.URL == nil {
		httpx.WriteErr(w, httpx.BadRequest("url is required"))
		return
	}
	if err := studio.ApplyInput(&ch, in); err != nil {
		httpx.WriteErr(w, err)
		return
	}
	if ch.Plugin == "" {
		ch.Plugin = store.DetectPlatform(ch.URL)
	}
	if err := a.m.Store.PutChannel(ch); err != nil {
		httpx.WriteErr(w, err)
		return
	}
	httpx.WriteJSON(w, 201, a.m.View(ch))
}

func (a *API) updateChannel(w http.ResponseWriter, r *http.Request) {
	ch, ok := a.m.Store.Channel(r.PathValue("id"))
	if !ok {
		httpx.WriteErr(w, httpx.NewError(404, "channel not found"))
		return
	}
	var in studio.ChannelInput
	if err := httpx.ReadJSON(r, &in); err != nil {
		httpx.WriteErr(w, err)
		return
	}
	if err := studio.ApplyInput(&ch, in); err != nil {
		httpx.WriteErr(w, err)
		return
	}
	if ch.Plugin == "" {
		ch.Plugin = store.DetectPlatform(ch.URL)
	}
	if err := a.m.Store.PutChannel(ch); err != nil {
		httpx.WriteErr(w, err)
		return
	}
	a.m.ForceCheck(ch.ID)
	httpx.WriteJSON(w, 200, a.m.View(ch))
}

func (a *API) deleteChannel(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := a.m.Store.Channel(id); !ok {
		httpx.WriteErr(w, httpx.NewError(404, "channel not found"))
		return
	}
	if err := a.m.DeleteChannel(id); err != nil {
		httpx.WriteErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// testChannel checks a (possibly unsaved) channel configuration.
func (a *API) testChannel(w http.ResponseWriter, r *http.Request) {
	var in studio.ChannelInput
	if err := httpx.ReadJSON(r, &in); err != nil {
		httpx.WriteErr(w, err)
		return
	}
	ch := store.Channel{ID: "test", AuthMode: "global"}
	if in.ID != "" {
		stored, ok := a.m.Store.Channel(in.ID)
		if !ok {
			httpx.WriteErr(w, httpx.NewError(404, "channel not found"))
			return
		}
		ch = stored
	}
	if err := studio.ApplyInput(&ch, in); err != nil {
		httpx.WriteErr(w, err)
		return
	}
	if ch.URL == "" {
		httpx.WriteErr(w, httpx.BadRequest("url is required"))
		return
	}
	if ch.Plugin == "" {
		ch.Plugin = store.DetectPlatform(ch.URL)
	}
	ctx, cancel := context.WithTimeout(r.Context(), 100*time.Second)
	defer cancel()
	res := a.m.Streamlink.Check(ctx, ch)
	if res.Live { // show which stream would be recorded for the configured quality
		res.Requested = a.m.EffectiveQuality(ch)
		res.Resolved = streamlink.ResolveQuality(res.Requested, res.Streams).Name
	}
	httpx.WriteJSON(w, 200, res)
}

func (a *API) channelAction(act string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if _, ok := a.m.Store.Channel(id); !ok {
			httpx.WriteErr(w, httpx.NewError(404, "channel not found"))
			return
		}
		var err error
		switch act {
		case "record":
			err = a.m.StartRecording(id)
		case "stop":
			err = a.m.StopRecording(id)
		case "check":
			a.m.ForceCheck(id)
		}
		if err != nil {
			httpx.WriteErr(w, err)
			return
		}
		ch, _ := a.m.Store.Channel(id)
		httpx.WriteJSON(w, 200, a.m.View(ch))
	}
}

func (a *API) putCookies(global bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := "global"
		if !global {
			id = r.PathValue("id")
			if _, ok := a.m.Store.Channel(id); !ok {
				httpx.WriteErr(w, httpx.NewError(404, "channel not found"))
				return
			}
		}
		b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 2<<20))
		if err != nil {
			httpx.WriteErr(w, httpx.BadRequest("body too large"))
			return
		}
		if !streamlink.ValidCookiesFile(b) {
			httpx.WriteErr(w, httpx.BadRequest("not a Netscape cookies.txt file"))
			return
		}
		_ = fsutil.EnsureDir(filepath.Join(a.m.Config.DataDir, "cookies"))
		if err := os.WriteFile(store.CookiePath(a.m.Config.DataDir, id), b, 0o600); err != nil {
			httpx.WriteErr(w, err)
			return
		}
		a.setCookieFlag(id, true)
		a.cookiesResponse(w, id)
	}
}

func (a *API) deleteCookies(global bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := "global"
		if !global {
			id = r.PathValue("id")
			if _, ok := a.m.Store.Channel(id); !ok {
				httpx.WriteErr(w, httpx.NewError(404, "channel not found"))
				return
			}
		}
		_ = os.Remove(store.CookiePath(a.m.Config.DataDir, id))
		a.setCookieFlag(id, false)
		a.cookiesResponse(w, id)
	}
}

func (a *API) setCookieFlag(id string, v bool) {
	if id == "global" {
		s := a.m.Store.Settings()
		s.HasCookies = v
		_ = a.m.Store.SetSettings(s)
		return
	}
	if ch, ok := a.m.Store.Channel(id); ok {
		ch.HasCookies = v
		_ = a.m.Store.PutChannel(ch)
		a.m.ForceCheck(id)
	}
}

func (a *API) cookiesResponse(w http.ResponseWriter, id string) {
	if id == "global" {
		httpx.WriteJSON(w, 200, settingsView(a.m.Store.Settings()))
		return
	}
	ch, _ := a.m.Store.Channel(id)
	httpx.WriteJSON(w, 200, a.m.View(ch))
}

func lastLineFirst(s string) string {
	l, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return l
}
