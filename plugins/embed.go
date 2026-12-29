// Package plugins holds our own streamlink plugins, built into the program.
package plugins

import "embed"

//go:embed *.py
var Files embed.FS
