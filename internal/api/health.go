package api

import (
	"net/http"

	"github.com/Karatells/streamlink-studio/internal/httpx"
)

func (a *API) ftpStatus(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, 200, a.ftp.Status())
}

func (a *API) health(w http.ResponseWriter, r *http.Request) { httpx.WriteJSON(w, 200, a.m.Health()) }

// healthz is the public liveness probe: it only fails when the poller stalls.
func (a *API) healthz(w http.ResponseWriter, r *http.Request) {
	if a.m.Stalled() {
		http.Error(w, "stalled", http.StatusServiceUnavailable)
		return
	}
	_, _ = w.Write([]byte("ok"))
}

func (a *API) stats(w http.ResponseWriter, r *http.Request) { httpx.WriteJSON(w, 200, a.m.Stats()) }
