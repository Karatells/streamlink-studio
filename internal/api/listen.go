package api

import (
	"net/http"
	"os"

	"github.com/Karatells/streamlink-studio/internal/httpx"
	"github.com/Karatells/streamlink-studio/internal/listen"
)

// containerNet reports whether Docker and not the panel decides who can reach it.
func containerNet() bool { return os.Getenv("STUDIO_DOCKER") != "" && listen.Bridged() }

func (a *API) listenStatus(w http.ResponseWriter, r *http.Request) {
	if a.Listen == nil {
		httpx.WriteErr(w, httpx.NewError(http.StatusNotFound, "not available"))
		return
	}
	httpx.WriteJSON(w, 200, struct {
		listen.Status
		Docker bool `json:"docker"`
	}{a.Listen.Status(), containerNet()})
}

// listenSet changes where the panel can be reached. The answer has "trial" when the
// old address stays until the panel is opened at the new one.
func (a *API) listenSet(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Hosts *[]string `json:"hosts"` // null = every network
		Port  int       `json:"port"`
	}
	if err := httpx.ReadJSON(r, &in); err != nil {
		httpx.WriteErr(w, err)
		return
	}
	if a.Listen == nil || containerNet() {
		httpx.WriteErr(w, httpx.NewError(http.StatusConflict, "listen_docker"))
		return
	}
	c := listen.Config{Port: in.Port}
	if in.Hosts != nil {
		c.Hosts = append([]string{}, *in.Hosts...)
	}
	if err := a.Listen.Set(c, listen.Local(r)); err != nil {
		httpx.WriteErr(w, httpx.BadRequest(err.Error()))
		return
	}
	a.listenStatus(w, r)
}

func (a *API) listenCancel(w http.ResponseWriter, r *http.Request) {
	if a.Listen != nil {
		a.Listen.Cancel()
	}
	a.listenStatus(w, r)
}
