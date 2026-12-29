package main

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// ------------------------------------------------------------- platform icons

var iconFileRe = regexp.MustCompile(`^[a-z0-9_-]{1,40}\.(svg|png|webp)$`)

// customIcons lists platform icons the user dropped into <data>/icons
// (e.g. twitch.svg); the UI falls back to a monogram badge for the rest.
func (a *API) customIcons() map[string]string {
	out := map[string]string{}
	es, err := os.ReadDir(filepath.Join(a.m.cfg.DataDir, "icons"))
	if err != nil {
		return out
	}
	for _, e := range es {
		if !e.IsDir() && iconFileRe.MatchString(e.Name()) {
			out[strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))] = e.Name()
		}
	}
	return out
}

func (a *API) serveIcon(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("file")
	if !iconFileRe.MatchString(name) {
		http.NotFound(w, r)
		return
	}
	if strings.HasSuffix(name, ".svg") { // never let an SVG run script in our origin
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src data:")
	}
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeFile(w, r, filepath.Join(a.m.cfg.DataDir, "icons", name))
}
