package store

import "testing"

func TestPatreonNames(t *testing.T) {
	for u, want := range map[string]string{
		"https://www.patreon.com/CheAnD":            "CheAnD",
		"https://www.patreon.com/cw/CheAnD/home":    "CheAnD",
		"https://patreon.com/c/CheAnD/posts":        "CheAnD",
		"https://www.patreon.com/CheAnD/events/123": "CheAnD",
		"https://www.patreon.com/posts/title-123":   "title-123",
	} {
		if got := StreamerFromURL(u); got != want {
			t.Errorf("%s: %q, want %q", u, got, want)
		}
	}
}
