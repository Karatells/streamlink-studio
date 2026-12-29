package main

import (
	"net/http"
	"strconv"

	"github.com/Karatells/streamlink-studio/internal/eventlog"
	"github.com/Karatells/streamlink-studio/internal/httpx"
	"github.com/Karatells/streamlink-studio/internal/store"
)

func (a *API) listEvents(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > eventlog.MaxLogEntries {
		limit = 300
	}
	level := r.URL.Query().Get("level")
	if level != "warn" && level != "error" {
		level = "info"
	}
	chans := []map[string]string{}
	for _, c := range a.m.st.Channels() {
		chans = append(chans, map[string]string{"id": c.ID, "name": store.StreamerName(c)})
	}
	httpx.WriteJSON(w, 200, map[string]any{"items": a.m.elog.List(r.URL.Query().Get("channel"), level, limit), "channels": chans})
}

func (a *API) clearEvents(w http.ResponseWriter, r *http.Request) {
	a.m.elog.Clear()
	w.WriteHeader(http.StatusNoContent)
}
