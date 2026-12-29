// Package notify keeps the notifications of the bell menu and sends them to
// Gotify.
package notify

import (
	"encoding/json"
	"os"
	"sync"
	"time"

	"github.com/Karatells/streamlink-studio/internal/i18n"
)

// Notification types. The UI builds the (translated) text from the type and params.
var Types = []string{"stream_live", "stream_ended", "rec_failed", "auth_error", "job_started", "job_done", "job_failed", "update_available", "disk_low", "cleanup_done"}

const (
	maxNotifications = 300
	dedupeWindow     = time.Hour
)

type Notification struct {
	ID       int64             `json:"id"`
	Time     time.Time         `json:"time"`
	Type     string            `json:"type"`
	Level    string            `json:"level"` // info | success | warn | error
	Platform string            `json:"platform,omitempty"`
	Params   map[string]string `json:"params,omitempty"`
}

type notifyFile struct {
	Next     int64          `json:"next"`
	LastRead int64          `json:"last_read"`
	Items    []Notification `json:"items"` // oldest first
}

// Center keeps the event log shown on the Notifications page.
type Center struct {
	mu    sync.Mutex
	path  string
	d     notifyFile
	muted func() []string
	seen  map[string]time.Time // dedupe key -> last time
	Sink  func(Notification)   // external delivery (Gotify); runs for muted types too
}

func Open(path string, muted func() []string) *Center {
	n := &Center{path: path, muted: muted, seen: map[string]time.Time{}}
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &n.d)
	}
	if n.d.Next < 1 {
		n.d.Next = 1
	}
	for _, it := range n.d.Items {
		if it.ID >= n.d.Next {
			n.d.Next = it.ID + 1
		}
	}
	return n
}

func (n *Center) saveLocked() {
	b, err := json.Marshal(n.d)
	if err != nil {
		return
	}
	tmp := n.path + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, n.path)
	}
}

func levelFor(typ string) string {
	switch typ {
	case "job_done":
		return "success"
	case "rec_failed", "job_failed":
		return "error"
	case "auth_error", "disk_low":
		return "warn"
	}
	return "info"
}

// Notify records an event unless its type is muted or it repeats within an hour.
// dedupe may be empty (never deduplicated).
func (n *Center) Notify(typ, platform string, params map[string]string, dedupe string) {
	if n == nil {
		return
	}
	isMuted := false
	if n.muted != nil {
		for _, t := range n.muted() {
			if t == typ {
				isMuted = true
			}
		}
	}
	n.mu.Lock()
	if dedupe != "" {
		key := typ + "|" + dedupe
		if t, ok := n.seen[key]; ok && time.Since(t) < dedupeWindow {
			n.mu.Unlock()
			return
		}
		n.seen[key] = time.Now()
	}
	it := Notification{ID: n.d.Next, Time: time.Now(), Type: typ, Level: levelFor(typ), Platform: platform, Params: params}
	if !isMuted {
		n.d.Items = append(n.d.Items, it)
		n.d.Next++
		if len(n.d.Items) > maxNotifications {
			n.d.Items = n.d.Items[len(n.d.Items)-maxNotifications:]
		}
		n.saveLocked()
	}
	sink := n.Sink
	n.mu.Unlock()
	if sink != nil {
		sink(it)
	}
}

// Has reports whether an event of this type with params[key]==val is already logged.
func (n *Center) Has(typ, key, val string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, it := range n.d.Items {
		if it.Type == typ && it.Params[key] == val {
			return true
		}
	}
	return false
}

// Summary is what /api/state carries.
func (n *Center) Summary() map[string]int64 {
	n.mu.Lock()
	defer n.mu.Unlock()
	var unread, last int64
	for _, it := range n.d.Items {
		if it.ID > n.d.LastRead {
			unread++
		}
		last = it.ID
	}
	return map[string]int64{"unread": unread, "last_id": last}
}

// List returns the log newest first plus the read watermark.
func (n *Center) List() ([]Notification, int64) {
	n.mu.Lock()
	defer n.mu.Unlock()
	out := make([]Notification, 0, len(n.d.Items))
	for i := len(n.d.Items) - 1; i >= 0; i-- {
		out = append(out, n.d.Items[i])
	}
	return out, n.d.LastRead
}

func (n *Center) MarkAllRead() {
	n.mu.Lock()
	defer n.mu.Unlock()
	if len(n.d.Items) > 0 {
		n.d.LastRead = n.d.Items[len(n.d.Items)-1].ID
	}
	n.saveLocked()
}

func (n *Center) Clear() {
	n.mu.Lock()
	defer n.mu.Unlock()
	if len(n.d.Items) > 0 {
		n.d.LastRead = n.d.Items[len(n.d.Items)-1].ID
	}
	n.d.Items = nil
	n.saveLocked()
}

// Text is the title and the message of a notification in one language; it mirrors notifText()/ntf_type_* in the web UI.
func (n Notification) Text(lang string) (title, msg string) {
	p := n.Params
	vars := map[string]string{"channel": p["channel"], "title": p["title"], "error": p["error"],
		"input": p["input"], "output": p["output"], "version": p["version"],
		"count": p["count"], "size": p["size"], "free": p["free"], "limit": p["limit"]}
	if p["kind"] != "" {
		vars["kind"] = i18n.Default.Tr(lang, "job_"+p["kind"])
	}
	if p["channel"] != "" && n.Type == "update_available" {
		vars["channel_type"] = i18n.Default.Tr(lang, "upd_ch_"+p["channel"])
		vars["channel"] = ""
	}
	msg = i18n.Default.Fill(lang, "ntf_"+n.Type, vars)
	if n.Type == "stream_live" && p["recording"] != "" {
		msg += " · " + i18n.Default.Tr(lang, "ntf_recording_started")
	}
	if n.Platform != "" {
		msg += " [" + n.Platform + "]"
	}
	return i18n.Default.Tr(lang, "ntf_type_"+n.Type), msg
}

func ValidType(t string) bool {
	for _, x := range Types {
		if x == t {
			return true
		}
	}
	return false
}
