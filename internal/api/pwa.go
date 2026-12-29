package api

import (
	"mime"
	"net/http"
	"strings"

	"github.com/Karatells/streamlink-studio/web"
)

func init() {
	_ = mime.AddExtensionType(".webmanifest", "application/manifest+json")
}

// Static serves the web interface. The browser re-checks the service worker and
// manifest on every load so a self-update is picked up at once.
func Static() http.Handler {
	next := http.FileServer(http.FS(web.Files))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/sw.js", r.URL.Path == "/manifest.webmanifest":
			w.Header().Set("Cache-Control", "no-cache")
		case strings.HasPrefix(r.URL.Path, "/pwa/"):
			w.Header().Set("Cache-Control", "public, max-age=86400")
		}
		next.ServeHTTP(w, r)
	})
}
