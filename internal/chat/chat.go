// Package chat records Twitch chat next to a recording and works with its
// files: messages, subtitles, text, and the moments chat reacted to.
package chat

import (
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/Karatells/streamlink-studio/internal/fsutil"
)

// Chat capture: while a Twitch stream is being recorded, its chat is read over
// the public IRC interface (anonymous, read-only) and written next to the video:
//
//	<name>.chat.txt    readable log with times relative to the recording start
//	<name>.chat.jsonl  every message with all details (badges, colour, emotes)
//	<name>.chat.srt    subtitles, so players show the chat over the video
//
// Other platforms have no stable public chat interface, so they are not captured.

var Formats = []string{"txt", "jsonl", "srt"}

const (
	srtShowFor  = 6 * time.Second
	srtMaxLines = 4
)

var twitchLoginRe = regexp.MustCompile(`^[a-z0-9_]{1,25}$`)

func ValidFormat(f string) bool {
	for _, x := range Formats {
		if x == f {
			return true
		}
	}
	return false
}

// TwitchLogin extracts the channel login from a twitch.tv URL.
func TwitchLogin(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	seg := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(seg) == 0 {
		return ""
	}
	l := strings.ToLower(seg[0])
	if l == "popout" && len(seg) > 1 {
		l = strings.ToLower(seg[1])
	}
	if !twitchLoginRe.MatchString(l) {
		return ""
	}
	return l
}

// Stem is the file name without its extension; sidecars are "<stem>.chat.<fmt>".
func Stem(name string) string { return strings.TrimSuffix(name, filepath.Ext(name)) }

func Name(stem, format string) string { return stem + ".chat." + format }

func IsSidecar(name string) bool {
	for _, f := range Formats {
		if strings.HasSuffix(name, ".chat."+f) {
			return true
		}
	}
	return false
}

// FormatsOf lists the formats of the chat files that exist for a video.
func FormatsOf(dir, videoName string) []string {
	stem := Stem(videoName)
	var out []string
	for _, f := range Formats {
		if fi, err := os.Stat(filepath.Join(dir, Name(stem, f))); err == nil && fi.Mode().IsRegular() {
			out = append(out, f)
		}
	}
	return out
}

// hasSiblingVideo reports whether another media file with the same stem is in dir.
func hasSiblingVideo(dir, videoName string) bool {
	stem := Stem(videoName)
	es, _ := os.ReadDir(dir)
	for _, e := range es {
		if e.Name() != videoName && fsutil.IsMedia(e.Name()) && Stem(e.Name()) == stem {
			return true
		}
	}
	return false
}

// Move moves (or copies) a video's chat files next to its new location.
// They are copied anyway while another video in srcDir still uses them.
func Move(srcDir, srcName, dstDir, dstName string, cp bool) {
	if !fsutil.IsMedia(srcName) {
		return
	}
	cp = cp || hasSiblingVideo(srcDir, srcName)
	for _, f := range FormatsOf(srcDir, srcName) {
		src := filepath.Join(srcDir, Name(Stem(srcName), f))
		dst := filepath.Join(dstDir, Name(Stem(dstName), f))
		if src == dst || fsutil.Exists(dst) {
			continue
		}
		if cp {
			_ = fsutil.CopyRegular(src, dst)
		} else {
			_ = fsutil.MoveEntry(src, dst)
		}
	}
}

// Remove deletes a video's chat files unless another video still uses them.
func Remove(dir, videoName string) {
	if !fsutil.IsMedia(videoName) || hasSiblingVideo(dir, videoName) {
		return
	}
	for _, f := range FormatsOf(dir, videoName) {
		_ = os.Remove(filepath.Join(dir, Name(Stem(videoName), f)))
	}
}

// ------------------------------------------------------------------ messages

type Message struct {
	T      time.Time `json:"t"`
	Offset float64   `json:"offset"` // seconds since the recording started
	Kind   string    `json:"kind"`   // msg | action | event
	User   string    `json:"user,omitempty"`
	Name   string    `json:"name,omitempty"`
	Color  string    `json:"color,omitempty"`
	Badges []string  `json:"badges,omitempty"`
	Text   string    `json:"text"`
	Emotes string    `json:"emotes,omitempty"`
	ID     string    `json:"id,omitempty"`
	Reply  *Reply    `json:"reply,omitempty"`
}

// Reply is the message that is answered. Its text is kept: it may be older than the recording.
type Reply struct {
	ID   string `json:"id"`
	User string `json:"user,omitempty"`
	Name string `json:"name,omitempty"`
	Text string `json:"text"`
}

func fmtOffset(sec float64) string {
	s := int(sec)
	return fmt.Sprintf("%02d:%02d:%02d", s/3600, s/60%60, s%60)
}

func (c Message) TxtLine() string {
	switch c.Kind {
	case "event":
		return fmt.Sprintf("[%s] * %s\n", fmtOffset(c.Offset), c.Text)
	case "action":
		return fmt.Sprintf("[%s] * %s %s\n", fmtOffset(c.Offset), c.Name, c.Text)
	}
	return fmt.Sprintf("[%s] %s: %s\n", fmtOffset(c.Offset), c.Name, c.Text)
}

func srtTime(d time.Duration) string {
	ms := d.Milliseconds()
	return fmt.Sprintf("%02d:%02d:%02d,%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
}

// srtWriter turns messages into subtitles: each shows for a few seconds, and
// messages arriving close together are stacked (newest at the bottom).
type srtWriter struct {
	n    int       // subtitles written
	last []Message // the latest messages, oldest first
}

func (s *srtWriter) add(w io.Writer, m Message) error {
	if s.last = append(s.last, m); len(s.last) > srtMaxLines {
		s.last = s.last[1:]
	}
	start := time.Duration(m.Offset * float64(time.Second))
	var lines []string
	for _, x := range s.last {
		if start-time.Duration(x.Offset*float64(time.Second)) >= srtShowFor { // off the screen already
			continue
		}
		l := x.Name + ": " + x.Text
		if x.Kind == "event" {
			l = "★ " + x.Text
		}
		lines = append(lines, l)
	}
	s.n++
	_, err := fmt.Fprintf(w, "%d\n%s --> %s\n%s\n\n", s.n, srtTime(start), srtTime(start+srtShowFor), strings.Join(lines, "\n"))
	return err
}
