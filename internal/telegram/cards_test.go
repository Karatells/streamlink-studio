package telegram

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Karatells/streamlink-studio/internal/fsutil"
	"github.com/Karatells/streamlink-studio/internal/notify"
	"github.com/Karatells/streamlink-studio/internal/store"
	"github.com/Karatells/streamlink-studio/internal/studio"
	"github.com/Karatells/streamlink-studio/internal/testkit"
)

// A site whose stream is $DIR/part.ts; the check answers with $DIR/check.
const siteScript = `#!/bin/sh
D="$(dirname "$0")"
for a in "$@"; do [ "$a" = "--json" ] && { cat "$D/check"; exit 0; }; done
out=/dev/stdout
while [ $# -gt 0 ]; do [ "$1" = "-o" ] && { out="$2"; : > "$out"; }; shift; done
trap 'exit 130' INT TERM
if [ "$out" = /dev/stdout ]; then cat "$D/part.ts"; else cat "$D/part.ts" >> "$out"; fi
sleep 30 >/dev/null 2>&1 &
wait
`

const siteLive = `{"plugin":"twitch","streams":{"720p":{},"best":{}},"metadata":{"title":"Morning","id":"7"}}`

// cardSite has the channel c1 and no worker: the test does its work step by step.
type cardSite struct {
	*testing.T
	*panel
	f   *fakeTG
	dir string
}

func newCardSite(t *testing.T, users ...int64) *cardSite {
	t.Helper()
	p, f := setupTG(t, true, users...)
	c := &cardSite{t, p, f, t.TempDir()}
	testkit.WriteFile(t, filepath.Join(c.dir, "check"), siteLive)
	testkit.WriteFile(t, filepath.Join(c.dir, "streamlink"), siteScript)
	os.Chmod(filepath.Join(c.dir, "streamlink"), 0o755)
	out, err := exec.Command("ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", "testsrc=s=160x120:r=25:d=4", "-f", "lavfi", "-i", "sine=d=4",
		"-c:v", "libx264", "-g", "25", "-pix_fmt", "yuv420p", "-c:a", "aac", "-f", "mpegts", filepath.Join(c.dir, "part.ts")).CombinedOutput()
	if err != nil {
		t.Skipf("ffmpeg unavailable: %v %s", err, out)
	}
	s := p.m.Store.Settings()
	s.StreamlinkBin, s.RemuxAfter = filepath.Join(c.dir, "streamlink"), true
	if err := p.m.Store.SetSettings(s); err != nil {
		t.Fatal(err)
	}
	if err := p.m.Store.PutChannel(store.Channel{ID: "c1", URL: "https://twitch.tv/bob", Plugin: "twitch", AuthMode: "global"}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.m.Shutdown(5 * time.Second) })
	c.byHand(p.tg)
	return c
}

func (c *cardSite) byHand(b *Bot) {
	b.once.Do(func() {})
	b.cardsLoad()
	b.base = c.f.srv.URL
	c.tg = b
	c.m.ExtraSink, c.m.OnRecorded = b.Enqueue, b.Recorded
}

func (c *cardSite) live(params ...string) {
	p := map[string]string{"channel": "bob", "channel_id": "c1", "title": "Morning"}
	for i := 0; i+1 < len(params); i += 2 {
		p[params[i]] = params[i+1]
	}
	c.tg.notice(notify.Notification{Type: "stream_live", Time: time.Now(), Params: p})
}

func (c *cardSite) record() (file string) {
	c.Helper()
	if err := c.m.StartRecording("c1"); err != nil {
		c.Fatal(err)
	}
	return c.recording()
}

func (c *cardSite) recording() (file string) {
	c.Helper()
	testkit.WaitFor(c.T, "data", func() bool {
		ch, _ := c.m.Store.Channel("c1")
		v := c.m.View(ch)
		file = v.RecordingFile
		return v.RecordingSize > 1000
	})
	return
}

// stop ends the recording and returns what the core told about it.
func (c *cardSite) stop() recorded {
	c.Helper()
	if err := c.m.StopRecording("c1"); err != nil {
		c.Fatal(err)
	}
	select {
	case d := <-c.tg.done:
		return d
	case <-time.After(15 * time.Second):
		c.Fatal("the core did not tell that the recording is over")
	}
	return recorded{}
}

// drain hands over the notifications that wait for the worker.
func (c *cardSite) drain() {
	for {
		select {
		case n := <-c.tg.q:
			c.tg.notice(n)
		default:
			return
		}
	}
}

func (c *cardSite) want(what string, ok bool) {
	c.Helper()
	if !ok {
		l := c.f.lastSent()
		c.Fatalf("%s\n%s %d silent=%v\n%s\n%s", what, l.Method, l.ID, l.silent(), l.text(), l.buttons())
	}
}

func TestCardFollowsTheStream(t *testing.T) {
	c := newCardSite(t, 111)
	c.live()
	first := c.f.lastSent()
	c.want("a card with a sound", first.Method == "sendRichMessage" && !first.silent() && strings.Contains(first.text(), "Morning"))
	c.live() // the title of the channel does not matter: a new stream has a new card
	first = c.f.lastSent()

	c.tg.handle(cbq(111, "cr:c1"))
	file := c.recording()
	c.tg.cardsSync(true)
	l := c.f.lastSent()
	c.want("the same message shows the recording", l.Method == "editMessageText" && l.ID == first.ID && strings.Contains(l.buttons(), "cs:c1") && strings.Contains(l.text(), file))

	n := len(c.f.sent())
	c.tg.cardsSync(false)
	c.want("nothing new for a minute", len(c.f.sent()) == n)
	c.tg.cards["c1"].shown = time.Now().Add(-2 * cardRefresh)
	c.tg.cardsSync(false)
	c.want("refreshed every minute", len(c.f.sent()) == n+1)

	k := *c.tg.cards["c1"]
	d := c.stop()
	k.Size = 5 << 20
	c.want("the size stays when the recording has just ended", strings.Contains(c.tg.cardScreen(c.m.Store.Settings(), "c1", &k).rich(nil), "5 MB"))
	c.want("a video", d.channel == "c1" && strings.HasSuffix(d.ref, ".mp4") && fsutil.Exists(filepath.Join(c.m.Config.RecDir, d.ref)))
	n = len(c.f.sent())
	c.drain()
	c.want("the end of a recording has no messages of its own", len(c.f.sent()) == n)
	c.tg.finished(d)
	l = c.f.lastSent()
	c.want("the video comes with a sound", l.Method == "sendRichMessage" && !l.silent() && strings.Contains(l.buttons(), "t:"+hashRef(d.ref)+":-"))
	del := c.f.last("deleteMessage")
	c.want("and the old card goes", del != nil && del.P["message_id"] == float64(first.ID))
	c.want("the card is closed", len(c.tg.cards) == 0)
	files, _ := l.P["files"].([]string)
	c.want("with a picture", len(files) == 1)

	n = len(c.f.sent())
	c.tg.notice(notify.Notification{Type: "stream_ended", Params: map[string]string{"channel": "bob", "channel_id": "c1"}})
	c.want("no second message about the end", len(c.f.sent()) == n)
}

func TestCardRespectsThePerson(t *testing.T) {
	c := newCardSite(t, 111, 222, 333)
	set := func(uid int64, live, ready string) {
		if err := c.tg.who.change(uid, func(p *person) { p.Modes["live"], p.Modes["ready"] = live, ready }); err != nil {
			t.Fatal(err)
		}
	}
	set(111, modeSilent, modeSilent)
	set(222, modeOff, modeSound)
	set(333, modeSound, modeOff)
	c.live()
	byChat := func(from int) map[float64][]tgCall {
		m := map[float64][]tgCall{}
		for _, x := range c.f.sent()[from:] {
			id, _ := x.P["chat_id"].(float64)
			m[id] = append(m[id], x)
		}
		return m
	}
	m := byChat(0)
	c.want("silent, nothing, sound", len(m[111]) == 1 && m[111][0].silent() && len(m[222]) == 0 && len(m[333]) == 1 && !m[333][0].silent())
	c.record()
	c.tg.cardsSync(true)
	d := c.stop()
	n := len(c.f.sent())
	c.tg.finished(d)
	m = byChat(n)
	c.want("silent: the card becomes the video", len(m[111]) == 1 && m[111][0].Method == "editMessageText" && strings.Contains(m[111][0].buttons(), "t:"))
	c.want("only the finished video", len(m[222]) == 1 && m[222][0].Method == "sendRichMessage")
	c.want("no message, but the card is brought to its end", len(m[333]) == 1 && m[333][0].Method == "editMessageText")
	c.want("nothing to delete", c.f.count("deleteMessage") == 0)
}

func TestCardSurvivesARestart(t *testing.T) {
	c := newCardSite(t, 111)
	c.live()
	id := c.f.lastSent().ID
	c.record()
	c.tg.cardsSync(true)
	file := c.tg.cards["c1"].File
	c.byHand(New(c.m, nil))
	c.want("read from the disk", c.tg.cards["c1"] != nil && c.tg.cards["c1"].File == file)
	c.tg.cardsSync(true)
	c.want("the same message", c.f.lastSent().ID == id && c.f.lastSent().Method == "editMessageText")

	// the panel was stopped after the video was ready and before the bot heard of it
	d := c.stop()
	c.tg.cardsSync(false)
	c.want("being processed", c.tg.cards["c1"].State == cardWork)
	c.byHand(New(c.m, nil))
	c.tg.cardsSync(false)
	c.want("not at once", len(c.tg.cards) == 1)
	c.tg.cards["c1"].Since = time.Now().Add(-2 * cardRefresh)
	c.tg.cardsSync(false)
	c.want("the video is found", len(c.tg.cards) == 0 && strings.Contains(c.f.lastSent().buttons(), hashRef(d.ref)))
}

func TestCardStartedByHand(t *testing.T) {
	c := newCardSite(t, 111)
	c.record()
	c.tg.cardsSync(false)
	l := c.f.lastSent()
	c.want("a silent card", l.Method == "sendRichMessage" && l.silent() && strings.Contains(l.buttons(), "cs:c1"))
	c.f.reject = func(method string, _ map[string]any) string {
		if method == "editMessageText" {
			return "Bad Request: message to edit not found"
		}
		return ""
	}
	n := len(c.f.sent())
	c.tg.cardsSync(true)
	c.tg.cardsSync(true)
	c.want("a card the person deleted stays deleted", len(c.f.sent()) == n && len(c.tg.cards["c1"].Chats) == 0)
}

func TestCardWithoutARecording(t *testing.T) {
	c := newCardSite(t, 111)
	c.live("recording", "1")
	c.want("it starts by itself: no button", !strings.Contains(c.f.lastSent().buttons(), "cr:"))
	c.tg.cards["c1"].Since = time.Now().Add(-3 * time.Minute)
	c.tg.cardsSync(false)
	c.want("it did not start: a button", strings.Contains(c.f.lastSent().buttons(), "cr:c1"))
	c.tg.cards["c1"].State = cardRec
	c.tg.finished(recorded{"c1", ""})
	c.want("nothing was recorded: live again", c.tg.cards["c1"].State == cardLive && strings.Contains(c.f.lastSent().buttons(), "cr:c1"))

	testkit.WriteFile(t, filepath.Join(c.dir, "check"), `{"error":"No playable streams found on this URL"}`)
	c.m.ForceCheck("c1")
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { c.m.Run(ctx); close(done) }()
	testkit.WaitFor(t, "offline", func() bool {
		ch, _ := c.m.Store.Channel("c1")
		v := c.m.View(ch)
		return v.Status == studio.StatusOffline && v.LastCheck != nil
	})
	stop()
	<-done
	c.drain()
	c.tg.cardsSync(false)
	l := c.f.lastSent()
	c.want("the stream is over", l.Method == "editMessageText" && len(c.tg.cards) == 0 && !strings.Contains(l.buttons(), "cr:"))
}

func TestCardsOfTwoStreamsInARow(t *testing.T) {
	c := newCardSite(t, 111)
	rec := c.m.Config.RecDir
	c.live()
	one := c.f.lastSent().ID
	k := c.tg.cards["c1"]
	k.State, k.File = cardWork, "bob_1.ts"
	c.live()
	two := c.f.lastSent().ID
	c.want("two cards", len(c.tg.cards) == 2 && one != two)
	testkit.MakeVideo(t, filepath.Join(rec, "bob_1.mp4"), "red")
	c.tg.finished(recorded{"c1", "bob_1.mp4"})
	del := c.f.last("deleteMessage")
	c.want("the first one is finished", del != nil && del.P["message_id"] == float64(one) && len(c.tg.cards) == 1 && c.tg.cards["c1"].State == cardLive)
	if err := c.m.Store.DeleteChannel("c1"); err != nil {
		t.Fatal(err)
	}
	c.tg.cardsSync(false)
	c.want("the card of a deleted channel is forgotten", len(c.tg.cards) == 0)
}
