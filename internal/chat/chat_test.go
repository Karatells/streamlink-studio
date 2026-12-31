package chat

import (
	"io"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestParseIRCAndMessages(t *testing.T) {
	line := `@badges=moderator/1,subscriber/12;color=#FF0000;display-name=Cool\sGuy;emotes=25:0-4;id=abc;tmi-sent-ts=1700000005000 :coolguy!coolguy@coolguy.tmi.twitch.tv PRIVMSG #bob :Kappa hello: world` + "\r\n"
	tags, prefix, cmd, params := parseIRC(line)
	start := time.UnixMilli(1700000000000)
	m, ok := toMsg(tags, prefix, cmd, params, start)
	if !ok || m.Name != "Cool Guy" || m.User != "coolguy" || m.Text != "Kappa hello: world" || m.Color != "#FF0000" ||
		m.Offset != 5 || len(m.Badges) != 2 || m.Badges[0] != "moderator" || m.Emotes != "25:0-4" || m.Kind != "msg" {
		t.Fatalf("%+v", m)
	}
	// /me and control characters
	tags, prefix, cmd, params = parseIRC("@display-name=A :a!a@a PRIVMSG #bob :\x01ACTION waves\x01\r\n")
	if m, _ := toMsg(tags, prefix, cmd, params, start); m.Kind != "action" || m.Text != "waves" {
		t.Fatalf("%+v", m)
	}
	tags, prefix, cmd, params = parseIRC("@display-name=A :a!a@a PRIVMSG #bob :one\x07two\r\n")
	if m, _ := toMsg(tags, prefix, cmd, params, start); strings.ContainsRune(m.Text, 7) {
		t.Fatalf("control characters kept: %q", m.Text)
	}
	// sub events
	tags, prefix, cmd, params = parseIRC(`@msg-id=sub;system-msg=Neo\ssubscribed\sat\sTier\s1. :tmi.twitch.tv USERNOTICE #bob :thanks!` + "\r\n")
	if m, ok := toMsg(tags, prefix, cmd, params, start); !ok || m.Kind != "event" || !strings.Contains(m.Text, "Neo subscribed at Tier 1.") {
		t.Fatalf("%+v %v", m, ok)
	}
	// not chat
	_, _, cmd, _ = parseIRC(":tmi.twitch.tv 001 justinfan1 :Welcome, GLHF!\r\n")
	if cmd != "001" {
		t.Fatal(cmd)
	}
	for in, want := range map[string]string{"https://www.twitch.tv/Bob_1": "bob_1", "https://twitch.tv/popout/zed/chat": "zed", "https://twitch.tv/": "", "https://twitch.tv/../x y": ""} {
		if got := TwitchLogin(in); got != want {
			t.Errorf("twitchLogin(%q)=%q want %q", in, got, want)
		}
	}
}

func writeSRT(t *testing.T, w io.Writer, msgs []Message) {
	t.Helper()
	var s srtWriter
	for _, m := range msgs {
		if err := s.add(w, m); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSRT(t *testing.T) {
	msgs := []Message{{Offset: 1, Name: "a", Text: "hi"}, {Offset: 2.5, Name: "b", Text: "yo"}, {Offset: 30, Name: "c", Text: "later"}}
	var b strings.Builder
	writeSRT(t, &b, msgs)
	out := b.String()
	if !strings.Contains(out, "1\n00:00:01,000 --> 00:00:07,000\na: hi\n\n") ||
		!strings.Contains(out, "2\n00:00:02,500 --> 00:00:08,500\na: hi\nb: yo\n\n") ||
		!strings.Contains(out, "3\n00:00:30,000 --> 00:00:36,000\nc: later\n\n") {
		t.Fatalf("%s", out)
	}
}

func TestTwitchEmotes(t *testing.T) {
	for _, c := range []struct {
		m    Message
		want map[string]string
	}{
		{Message{Text: "Kappa hi Kappa LUL", Emotes: "25:0-4,9-13/emotesv2_ab:15-17"}, map[string]string{"Kappa": "25", "LUL": "emotesv2_ab"}},
		{Message{Text: "привет 😀 Kappa", Emotes: "25:9-13"}, map[string]string{"Kappa": "25"}},
		{Message{Kind: "event", Text: "Bob subscribed! — Kappa", Emotes: "25:0-4"}, map[string]string{"Kappa": "25"}},
		{Message{Text: "short", Emotes: "25:3-9/26:x-1/:0-1/27"}, map[string]string{}},
		{Message{Text: "Kappa"}, nil},
	} {
		if got := c.m.TwitchEmotes(); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q: %v, want %v", c.m.Text, got, c.want)
		}
	}
}

func TestReply(t *testing.T) {
	line := `@display-name=Ann;id=b;reply-parent-display-name=Cool\sGuy;reply-parent-msg-body=what\sa\stwist\:\s1;reply-parent-msg-id=a;reply-parent-user-login=coolguy;tmi-sent-ts=1700000005000 :ann!ann@ann PRIVMSG #bob :@coolguy yes`
	tags, prefix, cmd, params := parseIRC(line)
	m, ok := toMsg(tags, prefix, cmd, params, time.UnixMilli(1700000000000))
	if want := (Reply{ID: "a", User: "coolguy", Name: "Cool Guy", Text: "what a twist; 1"}); !ok || m.Reply == nil || *m.Reply != want {
		t.Fatalf("%+v", m.Reply)
	}
	tags, prefix, cmd, params = parseIRC(`@id=c :ann!ann@ann PRIVMSG #bob :@coolguy hi`)
	if m, _ = toMsg(tags, prefix, cmd, params, time.Now()); m.Reply != nil {
		t.Error("a mention is not a reply")
	}
}
