package studio_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Karatells/streamlink-studio/internal/api/apitest"
	"github.com/Karatells/streamlink-studio/internal/studio"
	"github.com/Karatells/streamlink-studio/internal/testkit"
)

// makeTS renders a stream whose clock begins at the given second.
func makeTS(t *testing.T, path string, clock, secs int) []byte {
	t.Helper()
	out, err := exec.Command("ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", fmt.Sprintf("testsrc2=s=320x180:r=25:d=%d", secs),
		"-f", "lavfi", "-i", fmt.Sprintf("sine=d=%d", secs), "-c:v", "libx264", "-preset", "ultrafast", "-b:v", "1500k", "-g", "50", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-output_ts_offset", fmt.Sprint(clock), "-f", "mpegts", path).CombinedOutput()
	if err != nil {
		t.Skipf("ffmpeg unavailable: %v %s", err, out)
	}
	return []byte(testkit.ReadFile(t, path))
}

// pictures returns the times of the first and the last picture of an MP4.
func pictures(t *testing.T, mp4 []byte) (first, last float64) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "x.mp4")
	if err := os.WriteFile(p, mp4, 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("ffprobe", "-v", "error", "-select_streams", "v", "-show_entries", "packet=pts_time", "-of", "csv=p=0", p).Output()
	if err != nil {
		t.Fatal("not a video", err, len(mp4))
	}
	first = math.Inf(1)
	for _, l := range strings.Fields(string(out)) {
		s, _ := strconv.ParseFloat(strings.Trim(l, ","), 64)
		first, last = min(first, s), max(last, s)
	}
	return
}

func playInfo(t *testing.T, a *apitest.Panel, ref string) (p studio.Playback) {
	t.Helper()
	c, raw := apitest.Call(t, a, "GET", "/api/play/info?ref="+ref, nil)
	if c != 200 {
		t.Fatal(c, string(raw))
	}
	_ = json.Unmarshal(raw, &p)
	return
}

func TestPlayTS(t *testing.T) {
	a, rec := apitest.New(t)
	makeTS(t, filepath.Join(rec, "a.ts"), 95440, 40) // the 33-bit clock overflows inside
	p := playInfo(t, a, "a.ts")
	if math.Abs(p.Duration-40) > 0.3 || p.Live || !strings.HasPrefix(p.Mime, `video/mp4; codecs="avc1.`) || !strings.Contains(p.Mime, "mp4a.40.2") {
		t.Fatalf("%+v", p)
	}
	for _, from := range []float64{0, 9, 14, 33} {
		w := apitest.Raw(a, "GET", fmt.Sprintf("/api/play?ref=a.ts&from=%g", from), nil)
		first, last := pictures(t, w.Body.Bytes())
		if i := bytes.Index(w.Body.Bytes(), []byte("esds")); i < 4 || w.Body.Bytes()[i-1] <= 44 { // 44 bytes: no description of the sound
			t.Error("browsers cannot play this sound")
		}
		if first > from+0.1 || first < from-10 || math.Abs(last-40) > 0.3 {
			t.Errorf("from %g: pictures %g to %g", from, first, last)
		}
	}
	for _, ref := range []string{"../studio.json", "none.ts", "saved/../../studio.json"} {
		if w := apitest.Raw(a, "GET", "/api/play?ref="+ref, nil); w.Code < 400 {
			t.Error(ref, w.Code)
		}
	}
}

func TestPlayMKV(t *testing.T) {
	a, rec := apitest.New(t)
	src := filepath.Join(t.TempDir(), "a.ts")
	makeTS(t, src, 0, 10)
	if out, err := exec.Command("ffmpeg", "-v", "error", "-i", src, "-c", "copy", filepath.Join(rec, "a.mkv")).CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	if p := playInfo(t, a, "a.mkv"); math.Abs(p.Duration-10) > 0.6 || p.Mime == "" {
		t.Fatalf("%+v", p)
	}
	if first, last := pictures(t, apitest.Raw(a, "GET", "/api/play?ref=a.mkv&from=0", nil).Body.Bytes()); first > 0.2 || last < 9 {
		t.Fatal(first, last)
	}
}

// A recording is watched while it grows: new seconds arrive in the same answer,
// which ends together with the recording.
func TestPlayGrowingRecording(t *testing.T) {
	a, rec := apitest.New(t)
	all := makeTS(t, filepath.Join(t.TempDir(), "all.ts"), 50, 30)
	path, half := filepath.Join(rec, "r.ts"), len(all)/2
	if err := os.WriteFile(path, all[:half], 0o644); err != nil {
		t.Fatal(err)
	}
	a.M.PretendRecording("x", "r.ts", "r.mp4")
	p := playInfo(t, a, "r.ts")
	if !p.Live || p.Duration < 10 || p.Duration > 20 {
		t.Fatalf("%+v", p)
	}
	srv := httptest.NewServer(a.Routes(http.NotFoundHandler()))
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/api/play?ref=r.ts&from=8")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var got bytes.Buffer
	done := make(chan struct{})
	go func() { _, _ = got.ReadFrom(resp.Body); close(done) }()
	time.Sleep(700 * time.Millisecond)
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.Write(all[half:])
	f.Close()
	select {
	case <-done:
		t.Fatal("ended before the recording")
	case <-time.After(700 * time.Millisecond):
	}
	a.M.PretendRecording("x", "", "")
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("goes on after the recording")
	}
	if first, last := pictures(t, got.Bytes()); first > 8.1 || math.Abs(last-30) > 0.3 {
		t.Fatal(first, last)
	}
}

// A viewer who leaves takes ffmpeg along.
func TestPlayEndsWithViewer(t *testing.T) {
	a, rec := apitest.New(t)
	makeTS(t, filepath.Join(rec, "r.ts"), 0, 5)
	a.M.PretendRecording("x", "r.ts", "r.mp4")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- a.M.Play(ctx, "r.ts", 0, &bytes.Buffer{}) }()
	time.Sleep(300 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(4 * time.Second):
		t.Fatal("still running")
	}
}

// After a restart of the panel a recording is two streams in one file.
func TestPlayParts(t *testing.T) {
	a, rec := apitest.New(t)
	dir := t.TempDir()
	one, two := makeTS(t, filepath.Join(dir, "1.ts"), 5000, 20), makeTS(t, filepath.Join(dir, "2.ts"), 90, 20)
	if err := os.WriteFile(filepath.Join(rec, "r.ts"), append(append([]byte{}, one...), two...), 0o644); err != nil {
		t.Fatal(err)
	}
	began := time.Now().Add(-time.Hour)
	act := studio.ActiveRec{Tmp: "r.ts", Final: "r.mp4"}
	act.AddPart(0, began)
	act.AddPart(int64(len(one)), began.Add(2*time.Minute))
	a.M.PutActive(act)
	if p := playInfo(t, a, "r.ts"); math.Abs(p.Duration-40) > 0.5 {
		t.Fatalf("%+v", p)
	}
	first, last := pictures(t, apitest.Raw(a, "GET", "/api/play?ref=r.ts&from=12", nil).Body.Bytes())
	if first > 12.1 || math.Abs(last-20) > 0.3 {
		t.Fatal("first part", first, last)
	}
	first, last = pictures(t, apitest.Raw(a, "GET", "/api/play?ref=r.ts&from=20.5", nil).Body.Bytes())
	if first < 19.7 || first > 20.5 || math.Abs(last-40) > 0.5 {
		t.Fatal("second part", first, last)
	}
}
