// Package web holds the user interface: static files, translations and the
// Grafana dashboard, built into the program.
package web

import "embed"

//go:embed *.html *.js *.css *.webmanifest grafana locales pwa ui
var Files embed.FS
