package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Karatells/streamlink-studio/internal/auth"
	"github.com/Karatells/streamlink-studio/internal/chat"
	"github.com/Karatells/streamlink-studio/internal/fsutil"
	"github.com/Karatells/streamlink-studio/internal/store"
	"github.com/Karatells/streamlink-studio/internal/testkit"
)

// resumeSite is a site with a stream that goes on while the panel restarts. The
// fake streamlink hands out $DIR/part.ts and answers the check with $DIR/check.
type resumeSite struct {
	t       *testing.T
	dir     string
	site    string
	a       *API
	started []*API
}

const resumeStreamlink = `#!/bin/sh
D="$(dirname "$0")"
for a in "$@"; do [ "$a" = "--json" ] && { cat "$D/check"; exit 0; }; done
echo "$@" >> "$D/calls"
[ -f "$D/broken" ] && { rm "$D/broken"; echo "error: no data" >&2; exit 1; }
out=/dev/stdout
while [ $# -gt 0 ]; do [ "$1" = "-o" ] && { out="$2"; : > "$out"; }; shift; done
trap 'exit 130' INT TERM
if [ "$out" = /dev/stdout ]; then cat "$D/part.ts"; else cat "$D/part.ts" >> "$out"; fi
echo x >> "$D/written"
sleep 30 >/dev/null 2>&1 &
wait
`

func (s *resumeSite) file(name string) string { return filepath.Join(s.site, name) }

func (s *resumeSite) live(id string, streams ...string) {
	m := map[string]any{"plugin": "twitch", "streams": map[string]any{}, "metadata": map[string]any{"title": "T", "id": id}}
	for _, n := range streams {
		m["streams"].(map[string]any)[n] = map[string]any{}
	}
	b, _ := json.Marshal(m)
	testkit.WriteFile(s.t, s.file("check"), string(b))
}

func (s *resumeSite) offline() {
	testkit.WriteFile(s.t, s.file("check"), `{"error":"No playable streams found on this URL"}`)
}

// clip puts seconds from..to of the endless test stream into the next part.
func (s *resumeSite) clip(from, length float64) {
	s.t.Helper()
	out, err := exec.Command("ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", fmt.Sprintf("testsrc=s=160x120:r=25:d=%g", length),
		"-f", "lavfi", "-i", fmt.Sprintf("sine=d=%g", length), "-c:v", "libx264", "-g", "25", "-pix_fmt", "yuv420p", "-c:a", "aac",
		"-output_ts_offset", fmt.Sprint(from), "-f", "mpegts", s.file("part.ts")).CombinedOutput()
	if err != nil {
		s.t.Skipf("ffmpeg unavailable: %v %s", err, out)
	}
}

// start runs a panel on the same data, as after a restart.
func (s *resumeSite) start() {
	s.t.Helper()
	st, err := store.Open(filepath.Join(s.dir, "studio.json"))
	if err != nil {
		s.t.Fatal(err)
	}
	m := NewManager(Config{DataDir: s.dir, RecDir: filepath.Join(s.dir, "rec"), SavedDir: filepath.Join(s.dir, "saved")}, st)
	s.a = &API{m: m, auth: auth.New("", "", s.dir), upd: NewUpdater(st, m.notes)}
	s.a.tg = NewTelegram(m, s.a.upd)
	s.t.Cleanup(func() { m.Shutdown(5 * time.Second) })
}

func (s *resumeSite) tick() { s.a.m.tick(context.Background(), make(chan struct{}, 4)) }

func (s *resumeSite) rec(id string) (name string, chat int64) {
	s.a.m.mu.Lock()
	defer s.a.m.mu.Unlock()
	if rt := s.a.m.rt[id]; rt != nil && rt.rec != nil {
		return rt.rec.TmpName, rt.rec.chat.Count()
	}
	return "", 0
}

func (s *resumeSite) sessions() int { b, _ := os.ReadFile(s.file("written")); return len(b) / 2 }

func (s *resumeSite) videos() []string {
	var out []string
	es, _ := os.ReadDir(filepath.Join(s.dir, "rec"))
	for _, e := range es {
		if fsutil.IsMedia(e.Name()) || strings.HasSuffix(e.Name(), ".part") {
			out = append(out, e.Name())
		}
	}
	return out
}

func (s *resumeSite) path(name string) string { return filepath.Join(s.dir, "rec", name) }

func (s *resumeSite) unfinished() string {
	b, _ := os.ReadFile(filepath.Join(s.dir, "active.json"))
	return string(b)
}

// waitDone waits until nothing is recorded or processed.
func (s *resumeSite) waitDone() {
	s.t.Helper()
	testkit.WaitFor(s.t, "recordings to be finished", func() bool { return s.unfinished() == "{}" })
}

// newResumeSite has one channel that is being recorded.
func newResumeSite(t *testing.T, set func(*store.Settings), auto bool) (*resumeSite, string) {
	t.Helper()
	s := &resumeSite{t: t, dir: t.TempDir(), site: t.TempDir()}
	os.MkdirAll(filepath.Join(s.dir, "rec"), 0o755)
	os.WriteFile(s.file("streamlink"), []byte(resumeStreamlink), 0o755)
	s.live("77", "720p", "best")
	s.clip(100, 4)
	s.start()
	st := s.a.m.st.Settings()
	st.StreamlinkBin, st.RemuxAfter = s.file("streamlink"), true
	if set != nil {
		set(&st)
	}
	s.a.m.st.SetSettings(st)
	c, raw := call(t, s.a, "POST", "/api/channels", map[string]any{"url": "https://twitch.tv/bob", "auto_record": auto})
	if c != 200 && c != 201 {
		t.Fatal(c, string(raw))
	}
	var ch ChannelView
	jsonOf(t, raw, &ch)
	if err := s.a.m.StartRecording(ch.ID); err != nil {
		t.Fatal(err)
	}
	testkit.WaitFor(t, "the first part", func() bool { return s.sessions() == 1 })
	return s, ch.ID
}

func seconds(t *testing.T, m *Manager, path string, want float64) {
	t.Helper()
	if d := m.probeDuration(path); math.Abs(d-want) > 0.3 {
		t.Fatalf("%s: %.2f s, want %.2f", filepath.Base(path), d, want)
	}
}

func TestRecordingContinuesAfterRestart(t *testing.T) {
	s, id := newResumeSite(t, func(st *store.Settings) {
		st.ChatAll, st.ChatFormats = true, []string{"txt", "jsonl", "srt"}
	}, true)
	name, _ := s.rec(id)
	began := s.a.m.active.data[name].Meta.Started
	say := func(who string, at time.Time) []string {
		return []string{fmt.Sprintf("@display-name=%s;tmi-sent-ts=%d :x!x@x PRIVMSG #bob :hi", who, at.UnixMilli())}
	}
	s.a.m.Shutdown(10 * time.Second)
	if got := s.videos(); !slices.Equal(got, []string{name}) || !strings.Contains(s.unfinished(), name) {
		t.Fatalf("the file must stay as it is: %v %s", got, s.unfinished())
	}
	size := func() int64 { fi, _ := os.Stat(s.path(name)); return fi.Size() }
	first := size()

	// 60 seconds later the same stream is still on
	old := began.Add(-60 * time.Second)
	e := s.a.m.active.data[name]
	e.Meta.Started, e.Parts[0].Time = old, old
	s.a.m.active.put(e)
	os.Chtimes(s.path(name), time.Now(), old.Add(4*time.Second))
	testkit.WriteFile(t, s.path(chat.Stem(name)+".chat.txt"), "# head\n\n[00:00:02] Ann: before\n[00:0")
	testkit.WriteFile(t, s.path(chat.Stem(name)+".chat.jsonl"), `{"offset":2,"kind":"msg","name":"Ann","text":"before"}`+"\n"+`{"offs`)
	testkit.WriteFile(t, s.path(chat.Stem(name)+".chat.srt"), "1\n00:00:02,000 --> 00:00:08,000\nAnn: before\n\n2\n00:")
	t.Setenv("STUDIO_TWITCH_IRC", testkit.FakeIRC(t, say("Ben", time.Now().Add(2*time.Second))))
	s.clip(162, 4) // 58 seconds are missing
	s.start()
	if !s.a.m.ActiveFile(name) {
		t.Fatal("a waiting recording must not be touched by others")
	}
	if _, raw := call(t, s.a, "GET", "/api/recordings", nil); !strings.Contains(string(raw), `"recording":true`) {
		t.Fatalf("%s", raw)
	}
	s.tick()
	testkit.WaitFor(t, "the second part and its chat", func() bool { _, n := s.rec(id); return s.sessions() == 2 && n == 2 })
	if n, _ := s.rec(id); n != name || size() <= first {
		t.Fatalf("not the same file: %q %d", n, size())
	}
	if b := testkit.ReadFile(t, s.file("calls")); !strings.Contains(b, "--hls-live-edge 2") || !strings.Contains(b, "--stdout") {
		t.Fatalf("the missed seconds were not asked for: %s", b)
	}
	if err := s.a.m.StopRecording(id); err != nil {
		t.Fatal(err)
	}
	s.waitDone()
	mp4 := chat.Stem(name) + ".mp4"
	if got := s.videos(); !slices.Equal(got, []string{mp4}) {
		t.Fatalf("files: %v", got)
	}
	seconds(t, s.a.m, s.path(mp4), 8)
	if md := s.a.m.meta.snapshot()[mp4]; !md.Started.Equal(old) || md.Streamer != "bob" {
		t.Fatalf("metadata: %+v", md)
	}
	// Ben wrote about 62 s after the start; the video has that moment 58 s earlier
	msgs, err := chat.ReadJSONL(s.path(chat.Stem(name) + ".chat.jsonl"))
	if err != nil || len(msgs) != 2 || msgs[0].Offset != 2 || msgs[1].Offset < 4 || msgs[1].Offset > 9 {
		t.Fatalf("%v %+v", err, msgs)
	}
	txt, srt := testkit.ReadFile(t, s.path(chat.Stem(name)+".chat.txt")), testkit.ReadFile(t, s.path(chat.Stem(name)+".chat.srt"))
	if !strings.HasPrefix(txt, "# head\n\n[00:00:02] Ann: before\n[00:00:0") || strings.Count(txt, "\n") != 4 {
		t.Fatalf("txt: %q", txt)
	}
	if !strings.HasPrefix(srt, "1\n00:00:02,000 --> 00:00:08,000\nAnn: before\n\n2\n00:00:0") || strings.Count(srt, "-->") != 2 {
		t.Fatalf("srt: %q", srt)
	}
}

func TestRepeatedSecondsAreCutAndTSStaysTS(t *testing.T) {
	s, id := newResumeSite(t, func(st *store.Settings) { st.RemuxAfter = false }, false) // started by hand
	name, _ := s.rec(id)
	s.a.m.Shutdown(10 * time.Second)
	s.clip(103, 4) // the last second once more
	s.start()
	s.tick()
	testkit.WaitFor(t, "the second part", func() bool { return s.sessions() == 2 })
	// and one more restart; the site has started its clock anew
	s.a.m.Shutdown(10 * time.Second)
	s.clip(0, 4)
	s.start()
	s.tick()
	testkit.WaitFor(t, "the third part", func() bool { return s.sessions() == 3 })
	s.a.m.StopRecording(id)
	s.waitDone()
	if got := s.videos(); !slices.Equal(got, []string{name}) {
		t.Fatalf("files: %v", got)
	}
	seconds(t, s.a.m, s.path(name), 3+4+4)
}

func TestRecordingIsNotContinued(t *testing.T) {
	for what, c := range map[string]struct {
		auto   bool
		change func(s *resumeSite, name string)
		again  bool // a new recording starts
	}{
		"stream ended":     {true, func(s *resumeSite, _ string) { s.offline() }, false},
		"other quality":    {true, func(s *resumeSite, _ string) { s.live("77", "480p", "best") }, true},
		"other fps":        {true, func(s *resumeSite, _ string) { s.live("77", "720p60", "best") }, true},
		"other stream":     {true, func(s *resumeSite, _ string) { s.live("78", "720p", "best") }, true},
		"by hand, another": {false, func(s *resumeSite, _ string) { s.live("78", "720p", "best") }, false},
		"too late": {true, func(s *resumeSite, n string) {
			at := time.Now().Add(-6 * time.Minute)
			os.Chtimes(s.path(n), at, at)
		}, true},
		"channel deleted": {true, func(s *resumeSite, _ string) {
			for _, ch := range s.a.m.st.Channels() {
				s.a.m.st.DeleteChannel(ch.ID)
			}
		}, false},
		"processing interrupted": {true, func(s *resumeSite, n string) {
			e := s.a.m.active.data[n]
			e.Ended = true
			s.a.m.active.put(e)
			testkit.WriteFile(s.t, s.path(e.Final), "half a file")
			s.offline()
		}, false},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			s, id := newResumeSite(t, nil, c.auto)
			name, _ := s.rec(id)
			s.a.m.Shutdown(10 * time.Second)
			c.change(s, name)
			s.start()
			s.tick()
			mp4 := chat.Stem(name) + ".mp4"
			testkit.WaitFor(t, "the old recording to be finished", func() bool {
				return !strings.Contains(s.unfinished(), name) && fsutil.Exists(s.path(mp4))
			})
			seconds(t, s.a.m, s.path(mp4), 4)
			if c.again {
				testkit.WaitFor(t, "a new recording", func() bool { return s.sessions() == 2 })
				if n, _ := s.rec(id); n == name || n == "" {
					t.Fatalf("recording into %q", n)
				}
			} else {
				s.a.m.wg.Wait()
				if n, _ := s.rec(id); n != "" || s.sessions() != 1 {
					t.Fatalf("recording into %q", n)
				}
			}
		})
	}
}

func TestResumeOffFinishesAtShutdown(t *testing.T) {
	s, id := newResumeSite(t, func(st *store.Settings) { zero := 0; st.ResumeMinutes = &zero }, true)
	name, _ := s.rec(id)
	s.a.m.Shutdown(10 * time.Second)
	if got := s.videos(); !slices.Equal(got, []string{chat.Stem(name) + ".mp4"}) || s.unfinished() != "{}" {
		t.Fatalf("%v %s", got, s.unfinished())
	}
}

func TestResumeTriesAgainAndCanBeStopped(t *testing.T) {
	s, id := newResumeSite(t, nil, true)
	name, _ := s.rec(id)
	s.a.m.Shutdown(10 * time.Second)
	testkit.WriteFile(t, s.file("broken"), "") // the site answers the check, but gives no data yet
	s.start()
	s.tick()
	testkit.WaitFor(t, "the failed try", func() bool {
		s.a.m.mu.Lock()
		defer s.a.m.mu.Unlock()
		return !fsutil.Exists(s.file("broken")) && s.a.m.waiting[id] != nil
	})
	if !s.a.m.ActiveFile(name) {
		t.Fatal("the file must be kept for the next try")
	}
	s.a.m.ForceCheck(id)
	s.tick()
	testkit.WaitFor(t, "the second part", func() bool { return s.sessions() == 2 })
	if n, _ := s.rec(id); n != name || len(s.a.m.active.data[name].Parts) != 2 {
		t.Fatalf("%q %+v", n, s.a.m.active.data)
	}
	// stopped by hand before it could be continued
	s.a.m.Shutdown(10 * time.Second)
	s.start()
	if c, _ := call(t, s.a, "POST", "/api/channels/"+id+"/stop", nil); c >= 300 {
		t.Fatal(c)
	}
	s.waitDone()
	s.tick()
	s.a.m.wg.Wait()
	if n, _ := s.rec(id); n != "" || len(s.videos()) != 1 {
		t.Fatalf("%q %v", n, s.videos())
	}
}

// After a crash the recorder may still be running: it is stopped before the file goes on.
func TestResumeStopsOrphanedRecorder(t *testing.T) {
	s, _ := newResumeSite(t, nil, true)
	c := exec.Command(s.file("streamlink"), "-o", filepath.Join(t.TempDir(), "x.ts"), "https://twitch.tv/zed", "best")
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	gone := make(chan struct{})
	go func() { c.Wait(); close(gone) }()
	testkit.WaitFor(t, "the orphan", func() bool { return s.sessions() == 2 })
	stopOrphan(activeRec{URL: "https://twitch.tv/other", PID: c.Process.Pid})
	select {
	case <-gone:
		t.Fatal("a foreign process was stopped")
	default:
	}
	stopOrphan(activeRec{URL: "https://twitch.tv/zed", PID: c.Process.Pid})
	select {
	case <-gone:
	case <-time.After(3 * time.Second):
		t.Fatal("still running")
	}
}

func TestArrangeParts(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	mk := func(at, start, dur float64) partInfo {
		return partInfo{recPart: recPart{Time: t0.Add(time.Duration(at * float64(time.Second)))}, start: start, dur: dur}
	}
	for _, c := range []struct {
		name          string
		a, b          partInfo
		keep, content float64
	}{
		{"missing", mk(0, 1000, 600), mk(660, 1640, 60), 0, 640},
		{"repeated", mk(0, 1000, 600), mk(610, 1590, 60), 590, 590},
		{"clock restarted", mk(0, 0, 600), mk(660, 0, 60), 0, 660},
		{"short part, clock restarted", mk(0, 0, 10), mk(20, 0, 60), 0, 20},
		{"another clock", mk(0, 1000, 600), mk(660, 90000, 60), 0, 660},
	} {
		ps := []partInfo{c.a, c.b}
		arrange(ps, t0)
		if ps[0].keep != c.keep || ps[1].content != c.content {
			t.Errorf("%s: keep %v content %v", c.name, ps[0].keep, ps[1].content)
		}
	}
}

func TestResumeSettingAndCatchUp(t *testing.T) {
	a, _ := testAPI(t)
	get := func() string { _, raw := call(t, a, "GET", "/api/settings", nil); return string(raw) }
	if !strings.Contains(get(), `"resume_minutes":5`) {
		t.Fatal(get())
	}
	for _, v := range []int{-1, 61} {
		if c, _ := call(t, a, "PUT", "/api/settings", map[string]any{"resume_minutes": v}); c != 400 {
			t.Fatal(v, c)
		}
	}
	if c, _ := call(t, a, "PUT", "/api/settings", map[string]any{"resume_minutes": 0}); c != 200 || !strings.Contains(get(), `"resume_minutes":0`) {
		t.Fatal(c, get())
	}
	for _, c := range []struct {
		ch     store.Channel
		plugin string
		gap    time.Duration
		want   string
	}{
		{store.Channel{}, "twitch", 11 * time.Second, "--hls-live-edge 6"},
		{store.Channel{}, "kick", 11 * time.Second, "--hls-live-edge 3"},
		{store.Channel{}, "twitch", time.Hour, "--hls-live-edge 60"},
		{store.Channel{ExtraArgs: "--hls-live-edge 2"}, "twitch", time.Minute, ""},
	} {
		if got := strings.Join(catchUp(c.ch, c.plugin, c.gap), " "); got != c.want {
			t.Errorf("%v: %q", c, got)
		}
	}
}
