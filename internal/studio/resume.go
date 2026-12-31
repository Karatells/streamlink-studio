package studio

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Karatells/streamlink-studio/internal/chat"
	"github.com/Karatells/streamlink-studio/internal/fsutil"
	"github.com/Karatells/streamlink-studio/internal/store"
	"github.com/Karatells/streamlink-studio/internal/util"
)

// Continuing a recording after a restart of the panel.
//
// Every running recording is described in <data>/active.json. When the panel
// stops (an update, a crash, a reboot) the entry stays there and the .ts file is
// left as it is. After the start the channel is checked first: the same stream in
// the same quality is appended to the same file, anything else ends the old
// recording the usual way. Where each session begins in the file is remembered
// ("parts"), so that the finished video gets one clean timeline.

const (
	defaultResumeMinutes = 5
	MaxResumeMinutes     = 60
	resumeCheckEvery     = 15 * time.Second // how often a channel with a waiting recording is checked
)

func ResumeMinutes(s store.Settings) int {
	if s.ResumeMinutes == nil {
		return defaultResumeMinutes
	}
	return *s.ResumeMinutes
}

func (m *Manager) resumeLimit() time.Duration {
	return time.Duration(ResumeMinutes(m.Store.Settings())) * time.Minute
}

// recPart is where one session of the recorder begins in the file.
type recPart struct {
	At   int64     `json:"at"`   // byte offset
	Time time.Time `json:"time"` // when the recorder was started
}

// activeRec is a recording that is not finished yet.
type activeRec struct {
	Channel  store.Channel `json:"-"`
	ID       string        `json:"channel_id"`
	URL      string        `json:"url"`
	Tmp      string        `json:"file"`
	Final    string        `json:"final"`
	StreamID string        `json:"stream_id,omitempty"`
	Stream   string        `json:"stream,omitempty"` // the real stream behind "best"
	PID      int           `json:"pid,omitempty"`
	Meta     RecMeta       `json:"meta"`
	Parts    []recPart     `json:"parts"`
	Ended    bool          `json:"ended,omitempty"`     // recorded completely, only the processing is left
	ChatDone bool          `json:"chat_done,omitempty"` // chat times already follow the joined video
}

// activeStore keeps the unfinished recordings on disk, by file name.
type activeStore struct {
	mu   sync.Mutex
	path string
	data map[string]activeRec
}

func openActive(path string) *activeStore {
	s := &activeStore{path: path, data: map[string]activeRec{}}
	if b, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(b, &s.data); err != nil {
			log.Printf("unfinished recordings: cannot read %s: %v", path, err)
		}
	}
	return s
}

func (s *activeStore) saveLocked() {
	b, err := json.Marshal(s.data)
	if err != nil {
		return
	}
	// synced: this file matters most after a power cut
	tmp := s.path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o640)
	if err == nil {
		_, err = f.Write(b)
		err = errors.Join(err, f.Sync(), f.Close())
	}
	if err == nil {
		err = os.Rename(tmp, s.path)
	}
	if err != nil {
		log.Printf("unfinished recordings: cannot save: %v", err)
	}
}

func (s *activeStore) put(a activeRec) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data[a.Tmp] = a
	s.saveLocked()
}

func (s *activeStore) has(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.data[name]
	return ok
}

func (s *activeStore) remove(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.data[name]; ok {
		delete(s.data, name)
		s.saveLocked()
	}
}

// ------------------------------------------------------------------ start

// loadActive picks up what the previous run left behind.
func (m *Manager) loadActive() {
	for name, a := range m.active.data {
		if a.Tmp != name || !fsutil.SafeName(name) || len(a.Parts) == 0 {
			m.active.remove(name)
			continue
		}
		stopOrphan(a)
		fi, err := os.Stat(filepath.Join(m.Config.RecDir, name))
		if err != nil || fi.Size() == 0 {
			if err == nil {
				_ = os.Remove(filepath.Join(m.Config.RecDir, name))
			}
			m.active.remove(name)
			continue
		}
		ch, ok := m.Store.Channel(a.ID)
		if !ok {
			ch = store.Channel{ID: a.ID, URL: a.URL, Name: a.Meta.Streamer}
		}
		a.Channel = ch
		m.meta.set([]string{a.Tmp, a.Final}, a.Meta) // the entry of the final name is dropped while that file does not exist
		if _, dup := m.waiting[a.ID]; a.Ended || !ok || dup {
			m.unfinished = append(m.unfinished, a)
		} else {
			m.waiting[a.ID] = &a
		}
	}
}

// stopOrphan ends a recorder that outlived a crashed panel: two programs must
// not write to one file. (systemd ends it by itself.)
func stopOrphan(a activeRec) {
	if a.PID <= 1 || a.Ended {
		return
	}
	ours := func() bool {
		b, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", a.PID))
		return err == nil && a.URL != "" && strings.Contains(string(b), "\x00"+a.URL+"\x00")
	}
	if !ours() {
		return
	}
	log.Printf("stopping the recorder of the previous run (pid %d)", a.PID)
	_ = syscall.Kill(a.PID, syscall.SIGINT)
	for i := 0; i < 20 && ours(); i++ {
		time.Sleep(100 * time.Millisecond)
	}
	if ours() {
		_ = syscall.Kill(a.PID, syscall.SIGKILL)
	}
}

// lastWrite is when the recording got its last data.
func (m *Manager) lastWrite(a *activeRec) time.Time {
	if fi, err := os.Stat(filepath.Join(m.Config.RecDir, a.Tmp)); err == nil {
		return fi.ModTime()
	}
	return time.Time{}
}

// inTime reports whether a waiting recording may still be continued.
func (m *Manager) inTime(a *activeRec) bool {
	limit := m.resumeLimit()
	return limit > 0 && time.Since(m.lastWrite(a)) <= limit
}

// finishLeftovers ends what cannot be continued any more. Called by the poller.
func (m *Manager) finishLeftovers() {
	m.mu.Lock()
	left := m.unfinished
	m.unfinished = nil
	var late []*activeRec
	for id, a := range m.waiting {
		if !m.rtLocked(id).checking && !m.inTime(a) {
			late = append(late, a)
			delete(m.waiting, id)
		}
	}
	m.mu.Unlock()
	for i := range left {
		m.finishWaiting(&left[i], "its processing was interrupted by a restart")
	}
	for _, a := range late {
		m.finishWaiting(a, "too much time has passed since the restart")
	}
}

// takeWaiting returns the waiting recording of a channel and forgets it.
func (m *Manager) takeWaiting(id string) *activeRec {
	m.mu.Lock()
	defer m.mu.Unlock()
	a := m.waiting[id]
	delete(m.waiting, id)
	return a
}

func (m *Manager) finishWaiting(a *activeRec, why string) {
	if a == nil {
		return
	}
	log.Printf("[%s] %s is not continued: %s", store.StreamerName(a.Channel), a.Tmp, why)
	if !a.Ended {
		m.Counters.Inc("streamlink_studio_recordings_finished_total", "result", "ok")
		m.Log.Add(a.Channel, "record", "info", "recording finished after a restart -> "+a.Tmp, why)
	}
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		m.finalize(*a)
	}()
}

func sameStream(a, b string) bool { return a == "" || b == "" || a == b }

// catchUp asks for the seconds missed during the restart: sites keep the last
// part of a stream in the playlist. A little too much is fine, the overlap is cut
// when the parts are joined.
func catchUp(ch store.Channel, plugin string, gap time.Duration) []string {
	if strings.Contains(ch.ExtraArgs, "--hls-live-edge") {
		return nil
	}
	seg := 5.0
	if plugin == "twitch" {
		seg = 2
	}
	n := int(max(gap.Seconds(), 0)/seg) + 1
	return []string{"--hls-live-edge", strconv.Itoa(min(n, 60))}
}

// ----------------------------------------------------------------- finish

// finalize turns a completely recorded .ts into the final file.
func (m *Manager) finalize(a activeRec) {
	ch, who := a.Channel, store.StreamerName(a.Channel)
	a.Ended = true
	a.PID = 0
	m.active.put(a)
	tmpPath := filepath.Join(m.Config.RecDir, a.Tmp)
	keepTS := filepath.Ext(a.Final) == ".ts" || !m.Store.Settings().RemuxAfter
	done := func() {
		if keepTS && a.Final != a.Tmp {
			m.meta.remove(a.Final) // the file stays a .ts
		}
		m.active.remove(a.Tmp)
		m.recorded(a.ID, a.Tmp)
	}
	if keepTS && len(a.Parts) == 1 {
		done()
		return
	}
	out := a.Final
	if keepTS {
		out = a.Tmp
	}
	j := m.newJob("remux", a.Tmp, out)
	var err error
	if parts := m.probeParts(tmpPath, a.Parts); len(parts) > 1 {
		dst := filepath.Join(m.Config.RecDir, out)
		if keepTS { // not over the source
			dst = filepath.Join(m.Config.RecDir, "."+a.Tmp+".part")
		}
		if err = m.joinParts(j, tmpPath, parts, dst); err == nil {
			if !a.ChatDone {
				a.ChatDone = true
				m.active.put(a)
				m.alignChat(a, parts)
			}
			if keepTS {
				a.Parts = a.Parts[:1]
				m.active.put(a)
				err = os.Rename(dst, tmpPath)
			}
		}
	} else if keepTS { // nothing to join after all
		m.setJob(j, func(j *Job) { j.Status, j.Progress = "done", 1 })
	} else {
		err = m.runFFmpeg(j, remuxArgs(tmpPath, filepath.Join(m.Config.RecDir, out)), tmpPath, 0)
	}
	switch {
	case err != nil && m.quitting():
		// ffmpeg was ended together with the panel: the next start repeats it
	case err != nil:
		m.meta.remove(a.Final)
		m.active.remove(a.Tmp)
		log.Printf("[%s] remux failed, keeping %s: %v", who, a.Tmp, err)
		m.Log.Add(ch, "job", "warn", "remux failed, raw .ts kept: "+a.Tmp, err.Error())
		m.recorded(a.ID, a.Tmp)
	case keepTS:
		done()
	default:
		if w := m.meta.watched(a.Tmp); w != nil { // watched while it was recorded: the video is longer now
			w := *w
			w.Dur = max(m.ProbeDuration(filepath.Join(m.Config.RecDir, out)), w.Pos)
			m.meta.setWatched(a.Final, &w)
		}
		_ = os.Remove(tmpPath)
		m.meta.remove(a.Tmp)
		m.active.remove(a.Tmp)
		m.recorded(a.ID, a.Final)
	}
}

// partInfo is a part with what ffprobe knows about it.
type partInfo struct {
	recPart
	end        int64
	start, dur float64 // timestamps of the stream, seconds
	keep       float64 // seconds to take (0 = all): the rest is repeated by the next part
	content    float64 // where its content belongs, in seconds since the recording started
	pos        float64 // where it begins in the joined video
}

// source is the part as an ffmpeg input.
func (p partInfo) source(path string) string {
	return fmt.Sprintf("subfile,,start,%d,end,%d,,:%s", p.At, p.end, path)
}

// probeParts drops parts without video and finds out how the rest fit together.
func (m *Manager) probeParts(path string, parts []recPart) []partInfo {
	if len(parts) < 2 {
		return nil
	}
	fi, err := os.Stat(path)
	if err != nil {
		return nil
	}
	var out []partInfo
	for i, p := range parts {
		pi := partInfo{recPart: p, end: fi.Size()}
		if i+1 < len(parts) {
			pi.end = min(parts[i+1].At, fi.Size())
		}
		if pi.end <= pi.At {
			continue
		}
		b, err := exec.Command(m.ffprobeBin(), "-v", "error", "-show_entries", "format=start_time,duration",
			"-of", "json", pi.source(path)).Output()
		var r struct {
			Format struct {
				Start string `json:"start_time"`
				Dur   string `json:"duration"`
			} `json:"format"`
		}
		if err != nil || json.Unmarshal(b, &r) != nil {
			continue
		}
		pi.start, _ = strconv.ParseFloat(r.Format.Start, 64)
		pi.dur, _ = strconv.ParseFloat(r.Format.Dur, 64)
		out = append(out, pi)
	}
	arrange(out, parts[0].Time)
	return out
}

// arrange compares the clocks of neighbouring parts. When the stream clock went
// on, it tells exactly how much is missing or repeated; when it started again,
// the time of day has to do.
func arrange(ps []partInfo, began time.Time) {
	for i := range ps {
		p := &ps[i]
		p.content = p.Time.Sub(began).Seconds()
		if i == 0 {
			continue
		}
		q := &ps[i-1]
		gap := max(p.Time.Sub(q.Time).Seconds()-q.dur, 0)
		missing := p.start - (q.start + q.dur) // negative: repeated
		if q.dur > 0 && missing <= gap+30 && -missing <= min(gap+60, q.dur/2) {
			p.content = q.content + p.start - q.start
			if missing < 0 {
				q.keep = p.start - q.start
			}
		}
	}
}

// joinParts writes all parts one after another as one video. Each part goes
// through its own ffmpeg first, which evens out clock jumps inside the part;
// everything flows through pipes, so no extra disk space is needed.
func (m *Manager) joinParts(j *Job, path string, parts []partInfo, dst string) error {
	fail := func(err error) error {
		m.setJob(j, func(j *Job) { j.Status, j.Error = "error", err.Error() })
		m.jobEvent(j, "job_failed")
		return err
	}
	var readers []*os.File
	closeAll := func() {
		for _, r := range readers {
			r.Close()
		}
	}
	var cmds []*exec.Cmd
	var wg sync.WaitGroup // progress readers
	tails := make([]*util.TailBuf, len(parts))
	took := make([]float64, len(parts))
	stopAll := func() {
		closeAll()
		for _, c := range cmds {
			_ = c.Process.Kill()
		}
		wg.Wait()
		for _, c := range cmds {
			_ = c.Wait()
		}
	}
	list, total := "ffconcat version 1.0\n", 0.0
	for i, p := range parts {
		r, w, err := os.Pipe()
		if err != nil {
			stopAll()
			return fail(err)
		}
		readers = append(readers, r)
		args := []string{"-hide_banner", "-nostdin", "-v", "error", "-nostats", "-progress", "pipe:2", "-i", p.source(path),
			"-map", "0:v?", "-map", "0:a?", "-c", "copy"}
		length := p.dur
		if p.keep > 0 {
			args = append(args, "-t", strconv.FormatFloat(p.keep, 'f', 3, 64))
			length = p.keep
		}
		c := exec.Command(m.FFmpegBin(), append(args, "-f", "nut", "pipe:1")...)
		c.Stdout = w
		stderr, err := c.StderrPipe()
		if err == nil {
			err = c.Start()
		}
		w.Close()
		if err != nil {
			stopAll()
			return fail(err)
		}
		cmds = append(cmds, c)
		tails[i] = &util.TailBuf{}
		wg.Add(1)
		go func() { // messages and progress share one pipe
			defer wg.Done()
			sc := bufio.NewScanner(stderr)
			for sc.Scan() {
				if v, ok := strings.CutPrefix(sc.Text(), "out_time_us="); ok {
					if us, err := strconv.ParseFloat(v, 64); err == nil {
						took[i] = us / 1e6
					}
				} else if k, _, ok := strings.Cut(sc.Text(), "="); !ok || strings.Contains(k, " ") {
					_, _ = io.WriteString(tails[i], sc.Text()+"\n")
				}
			}
			_, _ = io.Copy(io.Discard, stderr)
		}()
		list += fmt.Sprintf("file 'pipe:%d'\n", 3+i) // ExtraFiles start at 3
		total += length
	}
	dir := filepath.Join(m.Config.DataDir, "tmp")
	err := fsutil.EnsureDir(dir)
	var lf *os.File
	if err == nil {
		lf, err = os.CreateTemp(dir, "join-*.txt")
	}
	if err != nil {
		stopAll()
		return fail(err)
	}
	defer os.Remove(lf.Name())
	_, err = lf.WriteString(list)
	if err = errors.Join(err, lf.Close()); err != nil {
		stopAll()
		return fail(err)
	}
	args := []string{"-protocol_whitelist", "file,pipe", "-f", "concat", "-safe", "0", "-i", lf.Name(),
		"-map", "0:v?", "-map", "0:a?", "-c", "copy"}
	if filepath.Ext(dst) == ".part" {
		args = append(args, "-f", "mpegts")
	} else {
		args = append(args, "-movflags", "+faststart")
	}
	return m.runFFmpegWith(j, append(args, dst), path, max(total, 1), readers, func() error {
		closeAll()
		wg.Wait()
		var bad error
		for i, c := range cmds {
			if err := c.Wait(); err != nil && bad == nil {
				bad = fmt.Errorf("part %d: %s", i+1, util.OrDefault(util.LastLine(tails[i].String()), err.Error()))
			}
		}
		pos := 0.0
		for i := range parts {
			parts[i].pos = pos
			pos += took[i]
		}
		return bad
	})
}

// alignChat moves the messages that came after a restart to where the joined
// video shows that moment: the time nobody recorded is not in the video.
func (m *Manager) alignChat(a activeRec, parts []partInfo) {
	began := a.Parts[0].Time
	at := func(sec float64) float64 {
		res := sec
		for i, p := range parts {
			join := p.Time.Sub(began).Seconds()
			if i > 0 && sec < join-1 { // the text format has whole seconds only
				return min(res, max(join+p.pos-p.content, 0))
			}
			res = max(sec+p.pos-p.content, 0)
		}
		return res
	}
	for _, f := range chat.Formats {
		name := filepath.Join(m.Config.RecDir, chat.Name(chat.Stem(a.Final), f))
		b, err := os.ReadFile(name)
		if err != nil {
			continue
		}
		if err := fsutil.WriteAtomic(name, chat.Rewrite(f, b, at)); err != nil {
			m.Log.Add(a.Channel, "chat", "warn", "could not adjust the chat times", err.Error())
		}
	}
}

// ----------------------------------------------------------------- shutdown

func (m *Manager) quitting() bool {
	select {
	case <-m.quit:
		return true
	default:
		return false
	}
}

// awaitQuit runs when a recorder has ended by itself. A system shutdown stops the
// panel and its recorders at the same moment, so the recorder may be the first to
// go: a short wait tells that from the end of the stream.
func (m *Manager) awaitQuit(rec *Rec) {
	m.mu.Lock()
	stopped := rec.stopped
	m.mu.Unlock()
	if stopped || m.resumeLimit() <= 0 {
		return
	}
	select {
	case <-m.quit:
	case <-time.After(time.Second):
	}
}

// keepWaiting leaves a recording unfinished when it was interrupted by a restart,
// or when continuing it did not work at the first try.
func (m *Manager) keepWaiting(ch store.Channel, rec *Rec, size int64, output string) bool {
	m.mu.Lock()
	stopped := rec.stopped
	m.mu.Unlock()
	if stopped || size == 0 || m.resumeLimit() <= 0 {
		return false
	}
	a := rec.act
	a.PID = 0
	if m.quitting() {
		m.active.put(a)
		m.Log.Add(ch, "record", "info", fmt.Sprintf("recording interrupted by a restart (%s)", util.FormatBytes(size)), output)
		return true
	}
	last := len(a.Parts) - 1
	if !rec.resumed || size > a.Parts[last].At || !m.inTime(&a) {
		return false
	}
	a.Parts = a.Parts[:last]
	m.active.put(a)
	m.Log.Add(ch, "record", "warn", "could not continue the recording yet, trying again", output)
	m.mu.Lock()
	rt := m.rtLocked(ch.ID)
	rt.rec = nil
	rt.Status = StatusOffline
	rt.LastCheck = time.Now()
	m.waiting[ch.ID] = &a
	m.mu.Unlock()
	return true
}
