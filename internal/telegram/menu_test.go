package telegram

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Karatells/streamlink-studio/internal/fsutil"
	"github.com/Karatells/streamlink-studio/internal/notify"
	"github.com/Karatells/streamlink-studio/internal/store"
	"github.com/Karatells/streamlink-studio/internal/testkit"
)

func (f *fakeTG) lastSent() tgCall {
	s := f.sent()
	if len(s) == 0 {
		return tgCall{}
	}
	return s[len(s)-1]
}

func (f *fakeTG) lastAnswer() string {
	c := f.last("answerCallbackQuery")
	if c == nil {
		return ""
	}
	return c.text()
}

var dataRe = regexp.MustCompile(`data="([^"]*)"|"callback_data":"([^"]*)"`)

// data lists what the buttons of the last message send, in the text and below it.
func (c tgCall) data() (out []string) {
	for _, m := range dataRe.FindAllStringSubmatch(c.text()+c.buttons(), -1) {
		out = append(out, m[1]+m[2])
	}
	return out
}

// tap presses the button of the last message that begins like this.
func (f *fakeTG) tap(t *testing.T, tg *Bot, prefix string) {
	t.Helper()
	d := f.lastSent().data()
	i := slices.IndexFunc(d, func(x string) bool { return strings.HasPrefix(x, prefix) })
	if i < 0 {
		t.Fatalf("no button %q in %q\n%s", prefix, d, f.lastText())
	}
	tg.handle(cbq(111, d[i]))
}

func readOnly(p *panel) {
	s := p.m.Store.Settings()
	s.TelegramControl = false
	_ = p.m.Store.SetSettings(s)
}

func TestTelegramRecordingsFlow(t *testing.T) {
	p, f := setupTG(t, true, 111)
	rec, saved := p.m.Config.RecDir, p.m.Config.SavedDir
	for _, n := range []string{"bob_a", "bob_b", "al_c", "al_d", "al_e"} {
		testkit.WriteFile(t, filepath.Join(rec, n+".mp4"), n)
	}
	testkit.WriteFile(t, filepath.Join(rec, "bob_a.chat.txt"), "c")

	p.tg.handle(msg(111, 111, "private", "/recordings"))
	if !strings.Contains(f.lastText(), "5") || !slices.Contains(f.lastSent().data(), "l:1:") {
		t.Fatalf("five videos on two pages: %s %q", f.lastText(), f.lastSent().data())
	}
	f.tap(t, p.tg, "l:1:")
	if c := f.lastSent(); c.Method != "editMessageText" || c.ID != 9 || !slices.Contains(c.data(), "l:0:") {
		t.Fatalf("the page turns in the same message: %+v", c)
	}
	p.tg.handle(msg(111, 111, "private", "zzz"))
	if strings.Contains(f.lastText(), "bob") {
		t.Fatalf("nothing is called so: %q", f.lastText())
	}
	p.tg.handle(msg(111, 111, "private", "bob_A"))
	f.tap(t, p.tg, "i:")
	if !strings.Contains(f.lastText(), "bob_a") {
		t.Fatalf("a text searches: %q", f.lastText())
	}

	// keep and give back
	f.tap(t, p.tg, "k:")
	if !fsutil.Exists(filepath.Join(saved, "bob_a.mp4")) || !fsutil.Exists(filepath.Join(saved, "bob_a.chat.txt")) {
		t.Fatal("not kept")
	}
	f.tap(t, p.tg, "u:")
	if !fsutil.Exists(filepath.Join(rec, "bob_a.mp4")) {
		t.Fatal("not given back")
	}

	// one press moves to the trash together with the chat, the next brings back
	f.tap(t, p.tg, "t:")
	if fsutil.Exists(filepath.Join(rec, "bob_a.mp4")) || fsutil.Exists(filepath.Join(rec, "bob_a.chat.txt")) || len(p.m.Trash()) != 1 {
		t.Fatal("not in the trash")
	}
	f.tap(t, p.tg, "rt:")
	if testkit.ReadFile(t, filepath.Join(rec, "bob_a.mp4")) != "bob_a" || !fsutil.Exists(filepath.Join(rec, "bob_a.chat.txt")) || len(p.m.Trash()) != 0 {
		t.Fatal("not restored")
	}

	// emptying asks first and takes only what was there at the question
	f.tap(t, p.tg, "t:")
	p.tg.handle(msg(111, 111, "private", "/trash"))
	f.tap(t, p.tg, "bq")
	if len(p.m.Trash()) != 1 {
		t.Fatal("deleted without an answer")
	}
	yes := f.lastSent().data()[0]
	if _, err := p.tg.trash("al_c.mp4"); err != nil {
		t.Fatal(err)
	}
	p.tg.handle(cbq(111, yes))
	if left := p.m.Trash(); len(left) != 1 || left[0].Name != "al_c.mp4" {
		t.Fatalf("%+v", left)
	}
	p.tg.handle(cbq(111, "rt:"+p.m.Trash()[0].ID+":-"))
	if len(p.m.ListRecordings()) != 4 {
		t.Fatal("al_c must be back")
	}
}

func TestTelegramOldButtonsDoNothing(t *testing.T) {
	p, f := setupTG(t, true, 111)
	testkit.WriteFile(t, filepath.Join(p.m.Config.RecDir, "a.mp4"), "v")
	// "fy" deleted and "fs" kept in the older versions; the rest is broken or about what is gone
	for _, d := range []string{"fy:0", "fd:0", "fs:0", "t:0000000000000000:-", "k:nope:0.", "u:", "rt:../../x:-", "bi:zz", "by:", "by:0", "by:x", "ch:none", "rec:none", "stop:", "ar:none:1", "a:r:123", "sm:bogus", "i:", "l:-5:", "l:99:none", "b:x", "", "+", ":::", "r:bogus"} {
		n := len(f.sent())
		p.tg.handle(cbq(111, d))
		if len(f.sent()) > n+1 {
			t.Fatalf("%q: too many answers", d)
		}
		if len(p.m.ListRecordings()) != 1 || len(p.m.Trash()) != 0 || len(p.m.Store.Channels()) != 0 {
			t.Fatalf("%q changed something", d)
		}
	}
}

func TestTelegramReadOnly(t *testing.T) {
	p, f := setupTG(t, true, 111)
	rec := p.m.Config.RecDir
	testkit.WriteFile(t, filepath.Join(rec, "a.mp4"), "v")
	testkit.WriteFile(t, filepath.Join(rec, "b.mp4"), "v")
	tr, err := p.tg.trash("b.mp4")
	if err != nil {
		t.Fatal(err)
	}
	_ = p.m.Store.PutChannel(store.Channel{ID: "c1", URL: "https://twitch.tv/bob", AuthMode: "global"})
	p.tg.handle(msg(111, 111, "private", "https://twitch.tv/new"))
	add := f.lastSent().data()[0]
	readOnly(p)
	h := hashRef("a.mp4")
	for _, d := range []string{"rec:c1", "stop:c1", "chk:c1", "cr:c1", "cs:c1", "ar:c1:1", "k:" + h + ":0.", "u:" + h + ":0.", "t:" + h + ":0.", "rt:" + tr.ID + ":-", "bq", fmt.Sprintf("by:%d", time.Now().UnixNano()), add, "+chk:c1"} {
		n := len(f.sent())
		p.tg.handle(cbq(111, d))
		if len(f.sent()) != n || !strings.Contains(f.lastAnswer(), "read-only") {
			t.Fatalf("%q was not refused", d)
		}
	}
	ch, _ := p.m.Store.Channel("c1")
	if len(p.m.ListRecordings()) != 1 || len(p.m.Trash()) != 1 || len(p.m.Store.Channels()) != 1 || ch.AutoRecord {
		t.Fatal("something changed")
	}
	for _, d := range []string{"i:" + h + ":0.", "b:0", "bi:" + tr.ID, "ch:c1", "l:0:"} {
		p.tg.handle(cbq(111, d))
		for _, b := range f.lastSent().data() {
			switch strings.Split(b, ":")[0] {
			case "rec", "stop", "chk", "ar", "k", "u", "t", "rt", "bq", "by":
				t.Fatalf("%q offers %q", d, b)
			}
		}
	}
}

func TestTelegramAddByLink(t *testing.T) {
	p, f := setupTG(t, true, 111)
	p.tg.handle(msg(111, 111, "private", "look https://www.twitch.tv/Bob."))
	if len(p.m.Store.Channels()) != 0 {
		t.Fatal("added without asking")
	}
	yes := f.lastSent()
	f.tap(t, p.tg, "a:n:")
	chs := p.m.Store.Channels()
	if len(chs) != 1 || chs[0].AutoRecord {
		t.Fatalf("%+v", chs)
	}
	p.tg.handle(cbq(111, yes.data()[0])) // the question has been answered already
	p.tg.handle(msg(111, 111, "private", "twitch.tv/bob"))
	if len(p.m.Store.Channels()) != 1 || !strings.Contains(strings.Join(f.lastSent().data(), " "), "ch:"+chs[0].ID) {
		t.Fatalf("the channel is there already: %s", f.lastText())
	}
	p.tg.handle(msg(111, 111, "private", "https://kick.com/al"))
	f.tap(t, p.tg, "a:x:")
	if len(p.m.Store.Channels()) != 1 {
		t.Fatal("cancelled")
	}
	p.tg.handle(cbq(111, "ar:"+chs[0].ID+":1"))
	p.tg.handle(cbq(111, "ar:"+chs[0].ID+":1")) // pressed twice: still on
	if ch, _ := p.m.Store.Channel(chs[0].ID); !ch.AutoRecord {
		t.Fatal("recording by itself must be on")
	}
}

func TestTelegramKeepsBusyFiles(t *testing.T) {
	var file string
	p := newPanel(t, func(dir string) {
		file = filepath.Join(dir, "rec", "a.ts")
		testkit.WriteFile(t, file, "v")
		testkit.WriteFile(t, filepath.Join(dir, "active.json"), `{"a.ts":{"channel_id":"gone","file":"a.ts","final":"a.mp4","parts":[{"time":"2026-12-01T10:00:00Z","at":0}]}}`) // still to be finished
	})
	s := p.m.Store.Settings()
	s.TelegramControl, s.TelegramLang = true, "en"
	h := hashRef("a.ts")
	if _, note := p.tg.press(s, 111, "t:"+h+":-"); note == "" || !fsutil.Exists(file) {
		t.Fatal("Telegram deleted a file in use")
	}
	if _, note := p.tg.press(s, 111, "k:"+h+":-"); note == "" || !fsutil.Exists(file) {
		t.Fatal("Telegram moved a file in use")
	}
}

var tagRe = regexp.MustCompile(`</?(b|i|br|h3|p|table|tr|td|details|summary|tg-collage|tg-button|tg-time|img)( [^<>]*)?/?>`)

// checkText looks for keys without a text, unfilled places and unescaped HTML.
func checkText(t *testing.T, where string, c tgCall) {
	t.Helper()
	plain := tagRe.ReplaceAllString(c.text(), "") + c.buttons()
	for _, bad := range []string{"tgm_", "tg_", "hc_", "ntf_", "job_", "trash_", "u_", "q_"} {
		if strings.Contains(plain, bad) {
			t.Fatalf("%s: a key without a text (%s):\n%s", where, bad, plain)
		}
	}
	if s := tagRe.ReplaceAllString(c.text(), ""); strings.ContainsAny(s, "<>{}") {
		t.Fatalf("%s: HTML or a placeholder is left:\n%s", where, c.text())
	}
	for _, d := range c.data() {
		if len(d) > 64 {
			t.Fatalf("%s: button data is too long: %q", where, d)
		}
	}
	var m struct {
		K [][]map[string]string `json:"inline_keyboard"`
	}
	_ = json.Unmarshal([]byte(c.buttons()), &m)
	for _, r := range m.K {
		for _, b := range r {
			if b["text"] == "" || b["callback_data"] == "" && b["url"] == "" {
				t.Fatalf("%s: a broken button %v", where, b)
			}
		}
	}
}

func TestTelegramViewsAreComplete(t *testing.T) {
	for _, lang := range []string{"en", "ru", "uk"} {
		for _, old := range []bool{false, true} {
			p, f := setupTG(t, true, 111)
			f.old = old
			s := p.m.Store.Settings()
			s.TelegramLang, s.TelegramTypes = lang, []string{"job_done"} // keep async notifications out of the reply count
			_ = p.m.Store.SetSettings(s)
			pollOnce(p.m) // the health report wants a running poller
			p.m.Counters.Inc("streamlink_studio_checks_total", "result", "live")
			ch := store.Channel{ID: store.NewID(), Name: "Bob <b> & {co}", URL: "https://twitch.tv/bob", AuthMode: "global", AutoRecord: true}
			_ = p.m.Store.PutChannel(ch)
			rec := p.m.Config.RecDir
			for _, n := range []string{"a", "b", "c", "d", "e", "f"} {
				testkit.WriteFile(t, filepath.Join(rec, n+".mp4"), "v")
			}
			type line struct {
				Offset float64 `json:"offset"`
				Kind   string  `json:"kind"`
				Name   string  `json:"name"`
				Text   string  `json:"text"`
			}
			var talk []line
			for i := range 300 {
				talk = append(talk, line{float64(i * 4), "msg", "Ann", "quiet"})
			}
			for i := range 200 {
				talk = append(talk, line{600 + float64(i)/10, "msg", "Ann", "WOW<i>"})
			}
			testkit.WriteJSONL(t, filepath.Join(rec, "a.chat.jsonl"), talk)
			tr, err := p.tg.trash("f.mp4")
			if err != nil {
				t.Fatal(err)
			}
			p.m.Notes.Notify("stream_live", "twitch", map[string]string{"channel": "bob"}, "")
			p.m.Log.Add(ch, "check", "warn", "a <script> & b", "")

			for _, cmd := range []string{"/start", "/menu", "/status", "/channels", "/recording", "/recordings", "/recordings a", "/recordings zzz", "/trash", "/stats", "/jobs", "/disk", "/log all", "/notifications", "/health", "/settings", "/notify", "/add", "/add bad", "/whoami", "/help", "/bogus", "https://kick.com/al", "https://twitch.tv/bob", "search me"} {
				n := len(f.sent())
				p.tg.handle(msg(111, 111, "private", cmd))
				if len(f.sent()) != n+1 {
					t.Fatalf("[%s] %s: no reply", lang, cmd)
				}
				if strings.Contains(f.lastText(), "{co}") || strings.Contains(f.lastSent().buttons(), "{co}") {
					continue // the name of the channel
				}
				checkText(t, lang+" "+cmd, f.lastSent())
			}
			h := hashRef("a.mp4")
			for _, d := range []string{"h", "c:0", "l:1:", "l:0:b", "l:0:s", "l:0:" + ch.ID, "f", "i:" + h + ":0.", "i:" + h + ":-", "k:" + h + ":0.", "b:0", "bi:" + tr.ID, "bq", "j", "dk", "st", "sm:jobs", "sq", "r:health"} {
				n := len(f.sent())
				p.tg.handle(cbq(111, d))
				if len(f.sent()) != n+1 {
					t.Fatalf("[%s] %s: no answer", lang, d)
				}
				if !strings.Contains(f.lastText()+f.lastSent().buttons(), "{co}") {
					checkText(t, lang+" "+d, f.lastSent())
				}
			}
			p.tg.handle(cbq(111, "ch:"+ch.ID))
			if got := f.lastText(); !strings.Contains(got, "Bob &lt;b&gt; &amp; {co}") {
				t.Fatalf("%s", got)
			}
			p.tg.handle(cbq(111, "i:"+hashRef("saved/a.mp4")+":0."))
			if got := f.lastText(); !strings.Contains(got, "500") || !strings.Contains(got, "0:09:") {
				t.Fatalf("the best moments are missing: %s", got)
			}
			if old != (f.lastSent().P["rich_message"] == nil) {
				t.Fatal("the wrong kind of message")
			}
			if n := f.count("sendRichMessage"); old && n != 1 {
				t.Fatalf("an old server is asked once, not %d times", n)
			}

			as := p.tg.as(p.m.Store.Settings(), 111)
			since := time.Now().Add(-time.Hour)
			for _, st := range []string{cardLive, cardRec, cardWork, cardOver} {
				c := &card{State: st, Began: since, Name: "Bob", Title: "T", Platform: "twitch", URL: "https://twitch.tv/bob", File: "a.ts"}
				_, _ = p.tg.put(111, 0, p.tg.cardScreen(as, "c", c), true)
				checkText(t, lang+" card "+st, f.lastSent())
			}
			for _, ty := range []string{"rec_failed", "auth_error", "job_failed", "job_started", "job_done", "update_available", "disk_low", "cleanup_done"} {
				n := notify.Notification{Type: ty, Params: map[string]string{"channel": "Bob", "channel_id": ch.ID, "error": "x", "channel_type": "beta", "kind": "remux", "input": "a.ts", "output": "b.mp4", "version": "v2", "current": "v1", "free": "1 GB", "limit": "2 GB", "count": "3", "size": "4 GB", "min": "5"}}
				_, _ = p.tg.put(111, 0, p.tg.alert(as, n), true)
				checkText(t, lang+" "+ty, f.lastSent())
				for _, d := range f.lastSent().data() {
					if !strings.HasPrefix(d, "+") {
						t.Fatalf("%s: %q would replace the notification", ty, d)
					}
				}
			}
		}
	}
}

func TestTelegramAlertButtonsAnswerBelow(t *testing.T) {
	p, f := setupTG(t, true, 111)
	p.tg.handle(cbq(111, "+dk"))
	if c := f.lastSent(); c.Method != "sendRichMessage" {
		t.Fatalf("the notification must stay: %s", c.Method)
	}
	// a menu message that was deleted meanwhile is sent again
	f.reject = func(method string, _ map[string]any) string {
		if method == "editMessageText" {
			return "Bad Request: message to edit not found"
		}
		return ""
	}
	n := len(f.sent())
	p.tg.handle(cbq(111, "h"))
	if len(f.sent()) != n+1 {
		t.Fatal("no answer")
	}
}

func TestTelegramPicturesAreUploadedOnce(t *testing.T) {
	p, f := setupTG(t, true, 111)
	for _, n := range []string{"a", "b"} {
		testkit.MakeVideo(t, filepath.Join(p.m.Config.RecDir, n+".mp4"), "red")
	}
	p.tg.handle(msg(111, 111, "private", "/recordings"))
	c := f.lastSent()
	if files, _ := c.P["files"].([]string); len(files) != 2 || !strings.Contains(c.text(), "<tg-collage>") {
		t.Fatalf("%+v", c.P)
	}
	p.tg.handle(cbq(111, "l:0:"))
	c = f.lastSent()
	raw, _ := json.Marshal(c.P["rich_message"])
	if c.P["files"] != nil || !strings.Contains(string(raw), `"F1"`) || strings.Contains(string(raw), "small") {
		t.Fatalf("the pictures are at Telegram already: %s", raw)
	}
	// Telegram has forgotten them
	f.reject = func(_ string, p map[string]any) string {
		if p["rich_message"] != nil && p["files"] == nil {
			return "Bad Request: wrong file identifier"
		}
		return ""
	}
	p.tg.handle(cbq(111, "l:0:"))
	if files, _ := f.lastSent().P["files"].([]string); len(files) != 2 {
		t.Fatalf("not uploaded again: %+v", f.lastSent().P)
	}
	// it does not take pictures at all: the list comes without them
	f.reject = func(_ string, p map[string]any) string {
		if rm, _ := p["rich_message"].(map[string]any); rm["media"] != nil {
			return "Bad Request: PHOTO_INVALID"
		}
		return ""
	}
	p.tg.handle(cbq(111, "l:0:"))
	if c = f.lastSent(); strings.Contains(c.text(), "<img") || !strings.Contains(c.text(), "<table") {
		t.Fatalf("%s", c.text())
	}
}

func TestTelegramPersonalSettings(t *testing.T) {
	p, f := setupTG(t, true, 111, 222)
	s := p.m.Store.Settings()
	tg, live, jobs := p.tg, groupOf("stream_live"), groupOf("job_done")
	if tg.mode(s, 111, live) != modeSound || tg.mode(s, 111, jobs) != modeSilent {
		t.Fatal("defaults")
	}
	tg.handle(cbq(111, "sm:live"))
	tg.handle(cbq(111, "sm:live"))
	tg.handle(cbq(111, "sl"))
	if tg.mode(s, 111, live) != modeOff || tg.mode(s, 222, live) != modeSound {
		t.Fatal("everybody chooses for themselves")
	}
	if c := f.last("setMyCommands"); c == nil || c.P["scope"].(map[string]any)["chat_id"] != float64(111) {
		t.Fatal("the commands must follow the language of the person")
	}
	if tg.as(s, 111).TelegramLang == "en" || tg.as(s, 222).TelegramLang != "en" || p.m.Store.Settings().TelegramLang != "en" {
		t.Fatal("the language")
	}
	tg.handle(cbq(111, "sq"))
	if again := openPeople(p.m.Config.DataDir); again.get(111).Quiet != quietChoices[1] || again.get(111).Modes["live"] != modeOff {
		t.Fatalf("not saved: %+v", again.get(111))
	}

	// what the panel does not send cannot be switched on here
	s.TelegramTypes = []string{"stream_live"}
	_ = p.m.Store.SetSettings(s)
	n := len(f.sent())
	tg.handle(cbq(222, "sm:jobs"))
	if tg.mode(s, 222, jobs) != modeOff || len(f.sent()) != n || f.lastAnswer() == "" {
		t.Fatal("the settings of the panel come first")
	}
}

func TestTelegramQuietHours(t *testing.T) {
	at := func(h int) time.Time { return time.Date(2027, 1, 1, h, 30, 0, 0, time.Local) }
	for _, c := range []struct {
		spec string
		h    int
		want bool
	}{{"23-8", 23, true}, {"23-8", 3, true}, {"23-8", 8, false}, {"23-8", 22, false}, {"0-9", 0, true}, {"0-9", 9, false}, {"", 3, false}, {"x", 3, false}} {
		if quietAt(c.spec, at(c.h)) != c.want {
			t.Errorf("%q at %d", c.spec, c.h)
		}
	}
}
