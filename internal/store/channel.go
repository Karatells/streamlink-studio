package store

import (
	"net/url"
	"strings"

	"github.com/Karatells/streamlink-studio/internal/httpx"
)

// patreonCreator extracts the creator from a patreon.com URL ("" = not in the URL).
func patreonCreator(u *url.URL) string {
	segs := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(segs) > 1 && (segs[0] == "c" || segs[0] == "cw") {
		segs = segs[1:]
	}
	if segs[0] == "posts" { // /posts/<title>-<id> does not name the creator
		return ""
	}
	return segs[0]
}

// NormalizeURL makes sure the URL has a scheme and a host.
func NormalizeURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", httpx.BadRequest("url is required")
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", httpx.BadRequest("invalid url")
	}
	return u.String(), nil
}

// DetectPlatform guesses the streamlink plugin name from the URL host.
func DetectPlatform(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	h := strings.ToLower(strings.TrimPrefix(u.Hostname(), "www."))
	switch {
	case h == "twitch.tv" || strings.HasSuffix(h, ".twitch.tv"):
		return "twitch"
	case h == "youtube.com" || strings.HasSuffix(h, ".youtube.com") || h == "youtu.be":
		return "youtube"
	case h == "kick.com":
		return "kick"
	case h == "nicovideo.jp" || h == "live.nicovideo.jp":
		return "niconico"
	}
	parts := strings.Split(h, ".")
	if len(parts) >= 2 {
		return parts[len(parts)-2]
	}
	return h
}

// StreamerFromURL derives a display name from the URL path.
func StreamerFromURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "stream"
	}
	if DetectPlatform(raw) == "patreon" {
		if c := patreonCreator(u); c != "" {
			return c
		}
	}
	segs := strings.Split(strings.Trim(u.Path, "/"), "/")
	for i := len(segs) - 1; i >= 0; i-- {
		s := strings.TrimPrefix(segs[i], "@")
		switch strings.ToLower(s) {
		case "", "live", "streams", "videos", "featured":
			continue
		}
		return s
	}
	return strings.TrimPrefix(u.Hostname(), "www.")
}

func StreamerName(ch Channel) string {
	if strings.TrimSpace(ch.Name) != "" {
		return strings.TrimSpace(ch.Name)
	}
	return StreamerFromURL(ch.URL)
}
