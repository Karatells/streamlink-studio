package studio

import (
	"path/filepath"
	"strings"
	"time"

	"github.com/Karatells/streamlink-studio/internal/fsutil"
	"github.com/Karatells/streamlink-studio/internal/store"
)

func expandTemplate(tpl string, ch store.Channel, title string, now time.Time) string {
	if strings.TrimSpace(tpl) == "" {
		tpl = "{streamer}_{date}_{time}.mp4"
	}
	plugin := ch.Plugin
	if plugin == "" {
		plugin = store.DetectPlatform(ch.URL)
	}
	r := strings.NewReplacer(
		"{streamer}", store.StreamerName(ch),
		"{date}", now.Format("2006-01-02"),
		"{time}", now.Format("15-04-05"),
		"{platform}", plugin,
		"{title}", title,
	)
	name := fsutil.Sanitize(r.Replace(tpl))
	if filepath.Ext(name) == "" {
		name += ".mp4"
	}
	return name
}
