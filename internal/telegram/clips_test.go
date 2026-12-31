package telegram

import (
	"bytes"
	"compress/zlib"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Karatells/streamlink-studio/internal/fsutil"
	"github.com/Karatells/streamlink-studio/internal/testkit"
)

func chatLines(t *testing.T, path string, peak float64) {
	t.Helper()
	type line struct {
		Offset float64 `json:"offset"`
		Kind   string  `json:"kind"`
		Name   string  `json:"name"`
		Text   string  `json:"text"`
	}
	var talk []line
	for i := range 40 {
		talk = append(talk, line{peak + float64(i)/20, "msg", "Ann", "WOW"})
	}
	testkit.WriteJSONL(t, path, talk)
}

func (f *fakeTG) wait(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 600 {
		if ok() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timeout: %s, last: %s", what, f.lastText())
}

// noise makes a video that does not compress well.
func noise(t *testing.T, path string) {
	t.Helper()
	out, err := exec.Command("ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", "testsrc=s=320x180:r=10:d=12,noise=alls=80:allf=t",
		"-c:v", "libx264", "-preset", "ultrafast", "-crf", "20", "-pix_fmt", "yuv420p", path).CombinedOutput()
	if err != nil {
		t.Skipf("ffmpeg unavailable: %v %s", err, out)
	}
}

func (b *Bot) idle(uid int64) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return !b.clipping[uid]
}

func TestClipFromTheWidget(t *testing.T) {
	p, f := setupTG(t, true, 111)
	rec := p.m.Config.RecDir
	testkit.MakeSilentVideo(t, filepath.Join(rec, "bob.mp4"), 600)
	chatLines(t, filepath.Join(rec, "bob.chat.jsonl"), 300)
	h := hashRef("bob.mp4")

	p.tg.handle(cbq(111, "m:"+h))
	w := f.last("sendWidget")
	if w == nil || w.P["allow_queries"] != true {
		t.Fatal("no widget")
	}
	var st momentsState
	data, _ := w.P["chat_data"].(string)
	if json.Unmarshal([]byte(data), &st) != nil || st.H != h || st.D != 600 || len(st.C) != curveBins || len(st.M) != 1 || len(data) > 1024 {
		t.Fatalf("%s", data)
	}

	p.tg.handle(wq(999, "clip:"+h+":10.15"))
	if len(p.m.Jobs()) != 0 {
		t.Fatal("a stranger made a clip")
	}
	p.tg.handle(wq(111, "clip:"+h+":10.15"))
	if a := f.last("answerWidgetQuery"); a.P["data"] == nil {
		t.Fatal("the widget must get an answer")
	}
	f.wait(t, "the clip", func() bool { return f.count("sendVideo") == 1 && p.tg.idle(111) })
	v := f.last("sendVideo")
	files, _ := v.P["files"].([]string)
	if !slices.Contains(files, "video") || !slices.Contains(files, "cover") || v.P["width"] != float64(160) || v.P["duration"] == nil {
		t.Fatalf("%+v", v.P)
	}
	es, _ := filepath.Glob(filepath.Join(p.m.Config.SavedDir, "Clips", "*.mp4"))
	if len(es) != 1 || !fsutil.Exists(filepath.Join(rec, "bob.mp4")) {
		t.Fatalf("%v", es)
	}
	if d := p.m.ProbeDuration(es[0]); d < 12 || d > 40 { // it begins at a key frame, and this video has few
		t.Fatalf("length %v", d)
	}
	if f.count("deleteMessage") != 1 {
		t.Fatal("the message about the work must go")
	}
	if n, _ := p.m.Notes.List(); len(n) != 0 {
		t.Fatalf("the person has the clip already: %+v", n)
	}

	// the button under the clip deletes it, message and file
	x := (tgCall{P: v.P}).data()
	i := slices.IndexFunc(x, func(d string) bool { return strings.HasPrefix(d, "x:") })
	p.tg.handle(cbq(111, x[i]))
	if fsutil.Exists(es[0]) || len(p.m.Trash()) != 1 || f.count("deleteMessage") != 2 {
		t.Fatal("not in the trash")
	}
	if i = slices.IndexFunc(x, func(d string) bool { return strings.HasPrefix(d, "+p:") }); i < 0 {
		t.Fatalf("no way to change the piece: %q", x)
	}
	p.tg.handle(cbq(111, x[i]))
	if c := f.lastSent(); c.Method != "sendRichMessage" || !strings.Contains(c.text(), "0:00:10") {
		t.Fatalf("%s", c.text())
	}
}

func TestClipWithButtonsWithoutWidgets(t *testing.T) {
	p, f := setupTG(t, true, 111)
	rec := p.m.Config.RecDir
	testkit.MakeSilentVideo(t, filepath.Join(rec, "bob.mp4"), 600)
	chatLines(t, filepath.Join(rec, "bob.chat.jsonl"), 300)
	f.reject = func(method string, _ map[string]any) string {
		if method == "sendWidget" {
			return "Bad Request: INPUT_MEDIA_WIDGET_NOT_ALLOWED"
		}
		return ""
	}
	h := hashRef("bob.mp4")
	p.tg.handle(cbq(111, "m:"+h))
	c := f.lastSent()
	checkText(t, "clip", c)
	if c.Method != "sendRichMessage" || !strings.Contains(c.text(), "WOW") {
		t.Fatalf("%s", c.text())
	}
	p.tg.handle(cbq(111, "p:"+h+":9999.60")) // past the end: the last minute
	if !strings.Contains(f.lastText(), "0:09:00") {
		t.Fatalf("%s", f.lastText())
	}
	f.tap(t, p.tg, "v:")
	p.tg.handle(cbq(111, "v:"+h+":0.15"))
	if f.count("sendVideo") == 0 && !strings.Contains(f.lastAnswer(), "previous") {
		t.Fatalf("one at a time: %q", f.lastAnswer())
	}
	f.wait(t, "the clip", func() bool { return f.count("sendVideo") >= 1 && p.tg.idle(111) })
	for _, d := range []string{"v:" + h + ":-5.x", "v:" + h + ":", "p:" + h, "v:nope:1.2", "x:nope", "z:", "vd:nope", "m:"} { // nothing breaks
		p.tg.handle(cbq(111, d))
		f.wait(t, "idle", func() bool { return p.tg.idle(111) })
	}
}

func TestClipTooLargeIsCompressedWhenAsked(t *testing.T) {
	p, f := setupTG(t, true, 111)
	src := filepath.Join(p.m.Config.RecDir, "big.mp4")
	noise(t, src)
	fi, _ := os.Stat(src)
	p.tg.limit = 500 << 10
	if fi.Size() < 2*p.tg.limit {
		t.Fatalf("the test video is too small: %d", fi.Size())
	}
	h := hashRef("big.mp4")
	p.tg.handle(cbq(111, "vd:"+h))
	f.wait(t, "the question", func() bool { return strings.Contains(f.lastSent().buttons(), "z:"+h) && p.tg.idle(111) })
	checkText(t, "too big", f.lastSent())
	if f.count("sendVideo") != 0 {
		t.Fatal("sent anyway")
	}
	f.tap(t, p.tg, "z:")
	f.wait(t, "the small copy", func() bool { return p.tg.idle(111) })
	if f.count("sendVideo") != 1 {
		t.Fatalf("%s", f.lastText())
	}
	if n := f.upload["video"]; n == 0 || n > p.tg.limit {
		t.Fatalf("%d bytes were sent", n)
	}
	left, _ := filepath.Glob(filepath.Join(p.m.Config.DataDir, "tmp", "*.mp4"))
	if now, _ := os.Stat(src); len(left) != 0 || now.Size() != fi.Size() {
		t.Fatalf("the copy stayed or the video changed: %v", left)
	}

	p.tg.limit = 1000
	p.tg.handle(cbq(111, "z:"+h))
	f.wait(t, "the refusal", func() bool { return p.tg.idle(111) })
	if !strings.Contains(f.lastText(), "could not be sent") {
		t.Fatalf("%s", f.lastText())
	}
}

func TestClipsNeedControl(t *testing.T) {
	p, f := setupTG(t, true, 111)
	testkit.WriteFile(t, filepath.Join(p.m.Config.RecDir, "a.mp4"), "v")
	readOnly(p)
	h := hashRef("a.mp4")
	for _, d := range []string{"m:" + h, "p:" + h + ":0.30", "v:" + h + ":0.30", "x:" + h, "z:" + h} {
		p.tg.handle(cbq(111, d))
		if !strings.Contains(f.lastAnswer(), "read-only") {
			t.Fatalf("%q was not refused", d)
		}
	}
	p.tg.handle(wq(111, "clip:"+h+":0.30"))
	if len(p.m.Jobs()) != 0 || len(p.m.Trash()) != 0 || len(f.sent()) != 0 {
		t.Fatal("something happened")
	}
}

func TestMomentsWidgetLimits(t *testing.T) {
	p, f := setupTG(t, true, 111)
	testkit.MakeSilentVideo(t, filepath.Join(p.m.Config.RecDir, "a.mp4"), 5)
	for _, lang := range []string{"en", "uk", "ru"} {
		s := p.m.Store.Settings()
		s.TelegramLang = lang
		it, _ := p.tg.itemByRef("a.mp4")
		it.Title, it.Streamer = strings.Repeat("Ж", 300), strings.Repeat("Ж", 300)
		if !p.tg.sendMoments(s, 111, it) {
			t.Fatal("not sent")
		}
		w := f.last("sendWidget")
		h, _ := w.P["html"].(string)
		var z bytes.Buffer
		zw, _ := zlib.NewWriterLevel(&z, 9)
		zw.Write([]byte(h))
		zw.Close()
		if d, _ := w.P["chat_data"].(string); z.Len() > 4096 || len(d) > 1024 || strings.Contains(h, "__") || strings.Contains(h, "tgm_") || strings.Contains(h, "innerHTML") {
			t.Fatalf("%s: %d bytes compressed, %d of data", lang, z.Len(), len(d))
		}
	}
}

func TestDashboardShowsJobsAndDays(t *testing.T) {
	p, _ := setupTG(t, true, 111)
	testkit.MakeSilentVideo(t, filepath.Join(p.m.Config.RecDir, "a.mp4"), 5)
	j, err := p.m.Clip("a.mp4", 0, 3, "x")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.m.WaitJob(t.Context(), j.ID); err != nil {
		t.Fatal(err)
	}
	var st widgetStateT
	data, _, _ := p.tg.widgetData(p.m.Store.Settings(), "", 1, false)
	if json.Unmarshal([]byte(data), &st) != nil || len(st.G) != 7 || len(st.W) != 1 || fmt.Sprint(st.W[0]) != "[trim a.mp4 100]" {
		t.Fatalf("%s", data)
	}
}
