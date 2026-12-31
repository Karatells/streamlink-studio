package studio

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Karatells/streamlink-studio/internal/httpx"
	"github.com/Karatells/streamlink-studio/internal/util"
)

// Playing what browsers cannot open: .ts (also while it is being recorded), .mkv
// and .flv. ffmpeg only repacks the streams into fragmented MP4, nothing is
// encoded again and the file itself is never touched.
//
// A .ts is read here and handed to ffmpeg through a pipe. ffmpeg cannot wait for a
// growing file and seek in it at the same time, and a recording that was continued
// after a restart is several streams in one file.

const (
	playMax  = 8   // ffmpeg processes for watching at the same time
	playLead = 6.0 // seconds read before the wanted moment: the picture begins at a key frame
)

// Playback is what the page has to know before it asks for the video.
type Playback struct {
	Duration float64 `json:"duration"`
	Live     bool    `json:"live"` // the file still grows
	Mime     string  `json:"mime"` // for the MediaSource of the browser, "" = cannot be played
}

type playCodecs struct{ video, audio, mime string }

// playParts are the sessions of a .ts on one timeline; nil for other files.
func (m *Manager) playParts(ref, path string) []tsPart {
	if !strings.EqualFold(filepath.Ext(path), ".ts") {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil
	}
	m.active.mu.Lock()
	rec := slices.Clone(m.active.data[ref].Parts)
	m.active.mu.Unlock()
	if len(rec) == 0 {
		rec = []recPart{{}}
	}
	var infos []partInfo
	for i, p := range rec {
		pi := partInfo{recPart: p, end: fi.Size()}
		if i+1 < len(rec) {
			pi.end = min(rec[i+1].At, fi.Size())
		}
		first, last, ok := tsRange(f, pi.At, pi.end)
		if !ok {
			continue
		}
		pi.start, pi.dur = float64(first)/tsClock, float64(tsDiff(last, first))/tsClock
		infos = append(infos, pi)
	}
	arrange(infos, rec[0].Time)
	var out []tsPart
	pos := 0.0
	for _, p := range infos { // the same places as in the finished video, see joinParts
		out = append(out, tsPart{at: p.At, end: p.end, first: int64(math.Round(p.start * tsClock)), pos: pos, dur: p.dur})
		if p.keep > 0 {
			pos += p.keep
		} else {
			pos += p.dur
		}
	}
	return out
}

// Playback describes a video for the player of the page.
func (m *Manager) Playback(ref string) (*Playback, error) {
	path, err := m.playFile(ref)
	if err != nil {
		return nil, err
	}
	p := &Playback{Live: m.ActiveFile(ref)}
	if parts := m.playParts(ref, path); len(parts) > 0 {
		last := parts[len(parts)-1]
		p.Duration = last.pos + last.dur
	} else {
		p.Duration = m.ProbeDuration(path)
	}
	p.Mime = m.playCodecs(path).mime
	return p, nil
}

func (m *Manager) playFile(ref string) (string, error) {
	path, err := m.RefPath(ref)
	if err != nil {
		return "", err
	}
	if fi, err := os.Lstat(path); err != nil || !fi.Mode().IsRegular() {
		return "", httpx.NewError(404, "file not found")
	}
	return path, nil
}

// playCodecs asks ffprobe once per file; the codecs of a file do not change while it grows.
func (m *Manager) playCodecs(path string) playCodecs {
	if c, ok := m.codecs.Load(path); ok {
		return c.(playCodecs)
	}
	var r struct {
		Streams []struct {
			Type    string `json:"codec_type"`
			Name    string `json:"codec_name"`
			Profile string `json:"profile"`
			Level   int    `json:"level"`
		} `json:"streams"`
	}
	b, err := exec.Command(m.ffprobeBin(), "-v", "error", "-show_entries", "stream=codec_type,codec_name,profile,level", "-of", "json", path).Output()
	if err != nil || json.Unmarshal(b, &r) != nil {
		return playCodecs{}
	}
	var c playCodecs
	var names []string
	for _, s := range r.Streams {
		id := ""
		switch s.Name {
		case "h264":
			p := map[string]string{"Constrained Baseline": "42E0", "Baseline": "4200", "Main": "4D40", "High": "6400", "High 10": "6E00"}[s.Profile]
			if p == "" || s.Level <= 0 {
				continue // no picture data yet
			}
			id = fmt.Sprintf("avc1.%s%02X", p, s.Level)
		case "hevc":
			id = fmt.Sprintf("hvc1.1.6.L%d.B0", max(s.Level, 93))
			if strings.Contains(s.Profile, "10") {
				id = fmt.Sprintf("hvc1.2.4.L%d.B0", max(s.Level, 93))
			}
		case "av1":
			id = "av01.0.08M.08"
		case "vp9":
			id = "vp09.00.40.08"
		case "aac":
			id = "mp4a.40.2"
		case "mp3":
			id = "mp4a.6B"
		case "opus", "flac", "ac-3":
			id = s.Name
		default:
			continue
		}
		if s.Type == "video" && c.video == "" {
			c.video = s.Name
			names = append(names, id)
		} else if s.Type == "audio" && c.audio == "" {
			c.audio = s.Name
			names = append(names, id)
		}
	}
	if len(names) == 0 {
		return playCodecs{}
	}
	kind := "video"
	if c.video == "" {
		kind = "audio"
	}
	c.mime = kind + `/mp4; codecs="` + strings.Join(names, ",") + `"`
	if c.video != "" && c.audio != "" { // the first seconds of a recording may still lack one of them
		m.codecs.Store(path, c)
	}
	return c
}

// Play writes the video from about the given second as fragmented MP4 with the
// times of the whole video. It ends at the end of a part (the page asks for the
// next one) and follows a running recording until that is over.
func (m *Manager) Play(ctx context.Context, ref string, from float64, w io.Writer) error {
	path, err := m.playFile(ref)
	if err != nil {
		return err
	}
	if m.players.Add(1) > playMax {
		m.players.Add(-1)
		return httpx.NewError(503, "too many videos are being watched")
	}
	defer m.players.Add(-1)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() { // the panel must not wait for viewers when it stops
		select {
		case <-m.quit:
			cancel()
		case <-ctx.Done():
		}
	}()

	codecs := m.playCodecs(path)
	args := []string{"-hide_banner", "-v", "error", "-copyts"}
	var in *tsReader
	if parts := m.playParts(ref, path); len(parts) > 0 {
		i := len(parts) - 1
		for i > 0 && from < parts[i].pos {
			i--
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		p := parts[i]
		in = &tsReader{ctx: ctx, f: f, pos: p.offset(f, from-p.pos-playLead), end: p.end}
		if i == len(parts)-1 {
			in.grows = func() bool { return m.ActiveFile(ref) }
		}
		clock := p.first
		tsScan(f, in.pos, min(in.pos+tsChunk, p.end), func(_ byte, pts int64) bool { clock = pts; return false })
		shift := p.pos + float64(tsDiff(clock, p.first)-clock)/tsClock
		if clock > tsWrap-60*tsClock { // so close to the overflow ffmpeg counts from below zero
			shift += float64(tsWrap) / tsClock
		}
		args = append(args, "-f", "mpegts", "-i", "pipe:0", "-output_ts_offset", strconv.FormatFloat(shift, 'f', 6, 64))
	} else {
		args = append(args, "-nostdin", "-ss", strconv.FormatFloat(max(from, 0), 'f', 3, 64), "-start_at_zero", "-i", path)
	}
	args = append(args, "-map", "0:v:0?", "-map", "0:a:0?", "-c", "copy")
	if codecs.audio == "aac" {
		args = append(args, "-bsf:a", "aac_adtstoasc")
	}
	if codecs.video == "hevc" {
		args = append(args, "-tag:v", "hvc1")
	}
	// delay_moov: with empty_moov the header is written before the sound is known, and browsers refuse it
	args = append(args, "-avoid_negative_ts", "disabled", "-movflags", "frag_keyframe+delay_moov+default_base_moof+frag_discont",
		"-flush_packets", "1", "-f", "mp4", "pipe:1")
	cmd := exec.CommandContext(ctx, m.FFmpegBin(), args...)
	cmd.WaitDelay = 2 * time.Second
	if in != nil {
		cmd.Stdin = in
	}
	tail := &util.TailBuf{}
	cmd.Stdout, cmd.Stderr = w, tail
	if err := cmd.Run(); err != nil && ctx.Err() == nil {
		return fmt.Errorf("ffmpeg: %s", util.OrDefault(util.LastLine(tail.String()), err.Error()))
	}
	return nil
}

// ------------------------------------------------------------ MPEG-TS

const (
	tsPacket = 188
	tsClock  = 90000.0
	tsWrap   = int64(1) << 33 // the clock starts again after 26.5 hours
	tsChunk  = 2 << 20        // enough to meet a time stamp
)

type tsPart struct {
	at, end  int64   // bytes
	first    int64   // time stamp of its beginning
	pos, dur float64 // place in the video, seconds
}

// tsReader reads a part of the file and waits for more while it is being recorded.
type tsReader struct {
	ctx      context.Context
	f        *os.File
	pos, end int64
	grows    func() bool // nil: end is final
}

func (r *tsReader) Read(b []byte) (int, error) {
	for {
		if r.grows == nil {
			b = b[:min(int64(len(b)), max(r.end-r.pos, 0))]
			if len(b) == 0 {
				return 0, io.EOF
			}
		}
		more := r.grows != nil && r.grows() // asked before reading, so the last bytes are not lost
		n, err := r.f.ReadAt(b, r.pos)
		r.pos += int64(n)
		if n > 0 {
			return n, nil
		}
		if err != io.EOF || !more {
			return 0, err
		}
		select {
		case <-r.ctx.Done():
			return 0, r.ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
	}
}

// offset finds where the given second of the part is stored.
func (p tsPart) offset(f io.ReaderAt, sec float64) int64 {
	if sec <= 0 {
		return p.at
	}
	lo, hi := p.at, p.end
	for hi-lo > 256<<10 {
		mid := lo + (hi-lo)/2
		first := int64(-1)
		tsScan(f, mid, min(mid+tsChunk, hi), func(_ byte, pts int64) bool { first = pts; return false })
		if first >= 0 && float64(tsDiff(first, p.first))/tsClock < sec {
			lo = mid
		} else {
			hi = mid
		}
	}
	return lo
}

// tsRange returns the first and the last time stamp between two offsets.
func tsRange(f io.ReaderAt, at, end int64) (first, last int64, ok bool) {
	seen := map[byte]bool{}
	tsScan(f, at, min(at+tsChunk, end), func(id byte, pts int64) bool {
		if !ok || !seen[id] && tsDiff(pts, first) < 0 { // sound and picture do not begin together
			first, ok = pts, true
		}
		seen[id] = true
		return true
	})
	if !ok {
		return 0, 0, false
	}
	last = first
	for size := int64(tsChunk); ; size *= 4 {
		from, found := max(end-size, at), false
		tsScan(f, from, end, func(_ byte, pts int64) bool {
			if !found || tsDiff(pts, last) > 0 {
				last, found = pts, true
			}
			return true
		})
		if found || from == at || size > 64<<20 {
			break
		}
	}
	if tsDiff(last, first) < 0 {
		last = first
	}
	return first, last, true
}

func tsDiff(a, b int64) int64 {
	d := (a - b) % tsWrap
	if d < -tsWrap/2 {
		d += tsWrap
	} else if d > tsWrap/2 {
		d -= tsWrap
	}
	return d
}

// tsScan calls fn for every sound or picture time stamp in a piece of the file.
func tsScan(f io.ReaderAt, at, end int64, fn func(id byte, pts int64) bool) {
	if end <= at {
		return
	}
	b := make([]byte, end-at)
	n, _ := f.ReadAt(b, at)
	b = b[:n]
	for i := 0; i+tsPacket <= len(b); {
		if b[i] != 0x47 || i+tsPacket < len(b) && b[i+tsPacket] != 0x47 { // a session may begin in the middle of a packet
			i++
			continue
		}
		if id, pts, ok := tsStamp(b[i : i+tsPacket]); ok && !fn(id, pts) {
			return
		}
		i += tsPacket
	}
}

// tsStamp reads the presentation time from a packet that begins a frame.
func tsStamp(p []byte) (id byte, pts int64, ok bool) {
	if p[1]&0x40 == 0 || p[3]&0x10 == 0 {
		return
	}
	i := 4
	if p[3]&0x20 != 0 {
		i += 1 + int(p[4])
	}
	if i+14 > len(p) || p[i] != 0 || p[i+1] != 0 || p[i+2] != 1 || p[i+7]&0x80 == 0 {
		return
	}
	if id = p[i+3]; id < 0xC0 || id > 0xEF {
		return
	}
	t := p[i+9:]
	return id, int64(t[0]>>1&7)<<30 | int64(t[1])<<22 | int64(t[2]>>1)<<15 | int64(t[3])<<7 | int64(t[4]>>1), true
}
