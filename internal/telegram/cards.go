package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Karatells/streamlink-studio/internal/fsutil"
	"github.com/Karatells/streamlink-studio/internal/notify"
	"github.com/Karatells/streamlink-studio/internal/store"
	"github.com/Karatells/streamlink-studio/internal/studio"
)

// Stream cards. A stream has one message: it appears when the stream begins,
// follows the recording and ends as the finished video. An edited message makes
// no sound, so the finished card is sent anew and the old one goes away.
//
// Only the worker goroutine touches the cards. They are kept on disk, because a
// recording goes on after a restart of the panel and its card has to as well.

const (
	cardTick    = 5 * time.Second
	cardRefresh = time.Minute
	cardPicture = 10 * time.Minute // how often the picture of a running recording changes
	cardForget  = 12 * time.Hour   // processing never takes that long
	cardQuiet   = 15 * time.Minute // no separate "stream ended" this long after a card was closed
)

const (
	cardLive = "live"
	cardRec  = "rec"
	cardWork = "work"
	cardOver = "over"
)

type card struct {
	State    string           `json:"state"`
	Since    time.Time        `json:"since"` // of the state
	Began    time.Time        `json:"began"`
	Name     string           `json:"name"`
	Title    string           `json:"title,omitempty"`
	Platform string           `json:"platform,omitempty"`
	URL      string           `json:"url,omitempty"`
	File     string           `json:"file,omitempty"`
	Size     int64            `json:"size,omitempty"`
	Auto     bool             `json:"auto,omitempty"` // the recording starts by itself
	Pic      string           `json:"pic,omitempty"`
	PicAt    time.Time        `json:"pic_at"`
	Chats    map[string]int64 `json:"chats"`

	shown time.Time
}

type recorded struct{ channel, ref string }

func (t *Bot) cardsPath() string { return filepath.Join(t.m.Config.DataDir, "telegram_cards.json") }

func (t *Bot) cardsLoad() {
	t.cards, t.closed = map[string]*card{}, map[string]time.Time{}
	if b, err := os.ReadFile(t.cardsPath()); err == nil {
		_ = json.Unmarshal(b, &t.cards)
	}
	if t.cards == nil {
		t.cards = map[string]*card{}
	}
	for id, c := range t.cards {
		if c == nil || c.Chats == nil {
			delete(t.cards, id)
		}
	}
}

func (t *Bot) cardsSave() {
	b, err := json.Marshal(t.cards)
	if err == nil {
		err = fsutil.WriteAtomic(t.cardsPath(), b)
	}
	if err != nil {
		t.m.Log.Add(store.Channel{}, "system", "warn", "telegram: cannot save the stream cards", err.Error())
	}
}

func (t *Bot) closeCard(id string) {
	delete(t.cards, id)
	t.closed[id] = time.Now()
	t.cardsSave()
}

// Recorded is told by the core that a recording is over; it never blocks.
func (t *Bot) Recorded(channel, ref string) {
	s := t.m.Store.Settings()
	if !s.TelegramOn || s.TelegramToken == "" {
		return
	}
	t.startWorker()
	select {
	case t.done <- recorded{channel, ref}:
	default:
	}
}

func (t *Bot) pokeCards() {
	select {
	case t.poke <- struct{}{}:
	default:
	}
}

func (t *Bot) worker() {
	t.cardsLoad()
	tick := time.NewTicker(cardTick)
	defer tick.Stop()
	for {
		// A stream announces itself before its recording starts: in that order here too.
		select {
		case n := <-t.q:
			t.notice(n)
			continue
		default:
		}
		select {
		case n := <-t.q:
			t.notice(n)
		case d := <-t.done:
			t.finished(d)
		case <-t.poke:
			t.cardsSync(true)
		case <-tick.C:
			t.cardsSync(false)
		}
	}
}

func (t *Bot) ready() (store.Settings, bool) {
	s := t.m.Store.Settings()
	return s, s.TelegramOn && s.TelegramToken != ""
}

// notice delivers a notification.
func (t *Bot) notice(n notify.Notification) {
	s, ok := t.ready()
	if !ok || n.Params["auto"] != "" && n.Type != "job_failed" { // the card shows the end of a recording
		return
	}
	id := n.Params["channel_id"]
	switch n.Type {
	case "stream_live":
		if ch, ok := t.m.Store.Channel(id); ok {
			c := t.newCard(ch, n.Params["title"], n.Time)
			c.Auto = n.Params["recording"] != ""
			t.openCard(s, id, c, false)
			return
		}
	case "stream_ended":
		if c := t.cards[id]; c != nil {
			if c.State == cardLive {
				t.setState(s, id, c, cardOver)
				t.closeCard(id)
			}
			return
		}
		if time.Since(t.closed[id]) < cardQuiet {
			return
		}
	}
	g := groupOf(n.Type)
	for _, uid := range s.TelegramUsers {
		if m := t.mode(s, uid, g); m != modeOff {
			_, _ = t.put(uid, 0, t.alert(t.as(s, uid), n), t.silent(uid, m))
		}
	}
}

func (t *Bot) newCard(ch store.Channel, title string, began time.Time) *card {
	c := &card{State: cardLive, Since: time.Now(), Began: began, Name: store.StreamerName(ch), Title: title, Platform: ch.Plugin, Chats: map[string]int64{}}
	if c.Platform == "" {
		c.Platform = store.DetectPlatform(ch.URL)
	}
	if strings.HasPrefix(ch.URL, "http") {
		c.URL = ch.URL
	}
	return c
}

// openCard sends a new card to everybody who wants to know about streams.
func (t *Bot) openCard(s store.Settings, id string, c *card, silent bool) {
	if old := t.cards[id]; old != nil && old.File != "" { // two streams in a row: the old video is still being processed
		t.cards[id+"/"+old.File] = old
	}
	g := groupOf("stream_live")
	for _, uid := range s.TelegramUsers {
		m := t.mode(s, uid, g)
		if m == modeOff {
			continue
		}
		if msg, err := t.put(uid, 0, t.cardScreen(t.as(s, uid), id, c), silent || t.silent(uid, m)); err == nil {
			c.Chats[strconv.FormatInt(uid, 10)] = msg
		}
	}
	c.shown = time.Now()
	t.cards[id] = c
	t.cardsSave()
}

// showCard brings the messages of a card up to date.
func (t *Bot) showCard(s store.Settings, id string, c *card) {
	c.shown = time.Now()
	for k, msg := range c.Chats {
		uid, _ := strconv.ParseInt(k, 10, 64)
		if !t.allowed(s, uid) {
			delete(c.Chats, k)
			continue
		}
		if _, err := t.put(uid, msg, t.cardScreen(t.as(s, uid), id, c), true); errors.Is(err, errGone) {
			delete(c.Chats, k) // deleted by the person: do not bring it back
		}
	}
}

func (t *Bot) setState(s store.Settings, id string, c *card, state string) {
	c.State, c.Since = state, time.Now()
	t.showCard(s, id, c)
	t.cardsSave()
}

// cardsSync compares the cards with what the channels are doing.
func (t *Bot) cardsSync(now bool) {
	s, ok := t.ready()
	if !ok {
		return
	}
	seen := map[string]bool{}
	for _, ch := range t.m.Store.Channels() {
		seen[ch.ID] = true
		v, c := t.m.View(ch), t.cards[ch.ID]
		switch {
		case v.Status == studio.StatusRecording && c == nil:
			if !tgTypeOn(s, "stream_live") || v.RecordingSince == nil {
				continue
			}
			c = t.newCard(ch, v.Title, *v.RecordingSince)
			c.State, c.File, c.Size = cardRec, v.RecordingFile, v.RecordingSize
			t.openCard(s, ch.ID, c, true) // nobody was told that the stream began: started by hand or before the panel
		case c == nil:
		case v.Status == studio.StatusRecording:
			if v.Title != "" {
				c.Title = v.Title
			}
			c.Size = v.RecordingSize
			fresh := c.State != cardRec || c.File != v.RecordingFile
			if fresh {
				c.File, c.Pic, c.PicAt = v.RecordingFile, "", time.Time{}
			}
			if fresh || now || time.Since(c.shown) >= cardRefresh {
				t.picture(c, v.RecordingSince)
				if fresh {
					t.setState(s, ch.ID, c, cardRec)
				} else {
					t.showCard(s, ch.ID, c)
				}
			}
		case c.State == cardRec:
			if !t.m.ActiveFile(c.File) { // otherwise it goes on in a moment, the panel has just started
				t.setState(s, ch.ID, c, cardWork)
			}
		case c.State == cardLive && v.Status == studio.StatusOffline && v.LastCheck != nil && v.LastCheck.After(c.Since):
			t.setState(s, ch.ID, c, cardOver)
			t.closeCard(ch.ID)
		case c.State == cardLive && c.Auto && time.Since(c.Since) > 2*time.Minute: // it should have started by now
			c.Auto = false
			t.showCard(s, ch.ID, c)
		case c.State == cardWork && time.Since(c.Since) > cardForget:
			t.closeCard(ch.ID)
		case c.State == cardWork && time.Since(c.Since) > cardRefresh: // the panel was restarted just as the video was ready
			if ref := t.readyFile(c.File); ref != "" {
				t.finished(recorded{ch.ID, ref})
			}
		}
	}
	for id, c := range t.cards {
		ch, _, old := strings.Cut(id, "/")
		if !seen[ch] || old && time.Since(c.Since) > cardForget { // the channel was deleted
			t.closeCard(id)
		}
	}
}

// readyFile finds the video a recording became, if nothing works on it.
func (t *Bot) readyFile(file string) string {
	if t.m.BusyErr(file) != nil {
		return ""
	}
	for _, ref := range []string{stem(file) + ".mp4", file} {
		if it, ok := t.itemByRef(ref); ok && !it.Recording && t.m.BusyErr(ref) == nil {
			return ref
		}
	}
	return ""
}

func (t *Bot) picture(c *card, since *time.Time) {
	if since == nil || time.Since(*since) < 20*time.Second || time.Since(c.PicAt) < cardPicture {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if p, err := t.m.Frame(ctx, c.File); err == nil {
		c.Pic, c.PicAt = p, time.Now()
	}
}

// finished turns the card into the finished video.
func (t *Bot) finished(d recorded) {
	s, ok := t.ready()
	if !ok {
		return
	}
	c := t.cards[d.channel]
	if d.ref == "" { // nothing was recorded; the channel may still be live
		if c != nil && c.State != cardLive {
			c.File, c.Auto = "", false
			t.setState(s, d.channel, c, cardLive)
		}
		return
	}
	key := d.channel
	if c == nil || stem(c.File) != stem(d.ref) { // the next stream of the channel may already have the card
		key += "/" + stem(d.ref) + ".ts"
		c = t.cards[key]
	}
	it, ok := t.itemByRef(d.ref)
	if !ok {
		if c != nil {
			t.closeCard(key)
		}
		return
	}
	g := groupOf("stream_ended")
	for _, uid := range s.TelegramUsers {
		var old int64
		if c != nil {
			old = c.Chats[strconv.FormatInt(uid, 10)]
		}
		m := t.mode(s, uid, g)
		sc := t.itemScreen(t.as(s, uid), it, inCard, "")
		switch {
		case old != 0 && t.silent(uid, m):
			if _, err := t.put(uid, old, sc, true); err == nil || m == modeOff {
				continue
			}
		case m == modeOff:
			continue
		}
		if _, err := t.put(uid, 0, sc, t.silent(uid, m)); err != nil || old == 0 {
			continue
		}
		if err := t.call(context.Background(), s.TelegramToken, "deleteMessage", map[string]any{"chat_id": uid, "message_id": old}, nil, 10*time.Second); err != nil {
			_, _ = t.put(uid, old, sc, true) // too old to be deleted
		}
	}
	if c != nil {
		t.closeCard(key)
	}
	t.closed[d.channel] = time.Now()
}

func stem(name string) string { return strings.TrimSuffix(name, filepath.Ext(name)) }
