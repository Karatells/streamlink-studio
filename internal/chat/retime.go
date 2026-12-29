package chat

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ------------------------------------------------------------------ merging

var (
	chatTxtLine = regexp.MustCompile(`(?m)^\[\d+:\d\d:\d\d\]`)
	chatTxtTime = regexp.MustCompile(`^\[(\d+):(\d\d):(\d\d)\]`)
	chatSrtTime = regexp.MustCompile(`^(\d+):(\d\d):(\d\d),(\d{3}) --> (\d+):(\d\d):(\d\d),(\d{3})\s*$`)
)

// Merge joins the chat files of merged videos into chat files for the
// result: times are shifted by where each video starts in it (seconds). A format
// is written when at least one source has it. Existing files are not replaced.
func Merge(videos []string, starts []float64, result string) error {
	for _, f := range Formats {
		var buf bytes.Buffer
		found, srtN := false, 0
		for i, v := range videos {
			b, err := os.ReadFile(filepath.Join(filepath.Dir(v), Name(Stem(filepath.Base(v)), f)))
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return err
			}
			switch f {
			case "txt":
				shiftChatTxt(&buf, b, later(starts[i]), !found)
			case "jsonl":
				shiftChatJSONL(&buf, b, later(starts[i]))
			case "srt":
				srtN = shiftChatSRT(&buf, b, later(starts[i]), srtN)
			}
			found = true
		}
		if !found {
			continue
		}
		dst := filepath.Join(filepath.Dir(result), Name(Stem(filepath.Base(result)), f))
		out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o640)
		if err != nil {
			return err
		}
		_, err = out.Write(buf.Bytes())
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			_ = os.Remove(dst)
			return err
		}
	}
	return nil
}

// Retime maps a time in the old video (seconds) to the time in the new one.
type Retime func(float64) float64

func later(by float64) Retime { return func(s float64) float64 { return s + by } }

// Rewrite rewrites the times of one chat file.
func Rewrite(format string, b []byte, at Retime) []byte {
	var buf bytes.Buffer
	switch format {
	case "txt":
		shiftChatTxt(&buf, b, at, true)
	case "jsonl":
		shiftChatJSONL(&buf, b, at)
	case "srt":
		shiftChatSRT(&buf, b, at, 0)
	}
	return buf.Bytes()
}

func atoiAll(parts []string) []int {
	out := make([]int, len(parts))
	for i, p := range parts {
		out[i], _ = strconv.Atoi(p)
	}
	return out
}

// shiftChatTxt keeps the "#" header of the first file only.
func shiftChatTxt(w *bytes.Buffer, b []byte, at Retime, header bool) {
	inHeader := true
	for _, l := range strings.SplitAfter(string(b), "\n") {
		if inHeader && (strings.HasPrefix(l, "#") || strings.TrimSpace(l) == "") {
			if header {
				w.WriteString(l)
			}
			continue
		}
		inHeader = false
		if m := chatTxtTime.FindStringSubmatch(l); m != nil {
			n := atoiAll(m[1:])
			l = "[" + fmtOffset(at(float64(n[0]*3600+n[1]*60+n[2]))) + "]" + l[len(m[0]):]
		}
		w.WriteString(l)
	}
	endLine(w)
}

func shiftChatJSONL(w *bytes.Buffer, b []byte, at Retime) {
	for _, l := range bytes.SplitAfter(b, []byte("\n")) {
		var c Message
		if json.Unmarshal(l, &c) != nil {
			w.Write(l)
			continue
		}
		c.Offset = at(c.Offset)
		if j, err := json.Marshal(c); err == nil {
			w.Write(append(j, '\n'))
		}
	}
	endLine(w)
}

// shiftChatSRT renumbers the subtitles after the n already written; returns the new count.
func shiftChatSRT(w *bytes.Buffer, b []byte, at Retime, n int) int {
	lines := strings.SplitAfter(string(b), "\n")
	for i, l := range lines {
		if m := chatSrtTime.FindStringSubmatch(l); m != nil {
			v := atoiAll(m[1:])
			sec := func(k int) float64 { return float64((v[k]*60+v[k+1])*60+v[k+2]) + float64(v[k+3])/1000 }
			from := at(sec(0))
			show := func(s float64) string { return srtTime(time.Duration(math.Round(s*1000)) * time.Millisecond) }
			w.WriteString(show(from) + " --> " + show(from+sec(4)-sec(0)) + "\n")
			continue
		}
		if i+1 < len(lines) && chatSrtTime.MatchString(lines[i+1]) { // the number above the times
			n++
			fmt.Fprintf(w, "%d\n", n)
			continue
		}
		w.WriteString(l)
	}
	endLine(w)
	return n
}

func endLine(w *bytes.Buffer) {
	if b := w.Bytes(); len(b) > 0 && b[len(b)-1] != '\n' {
		w.WriteByte('\n')
	}
}
