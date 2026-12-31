package studio_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Karatells/streamlink-studio/internal/api/apitest"
	"github.com/Karatells/streamlink-studio/internal/chat"
	"github.com/Karatells/streamlink-studio/internal/fsutil"
	"github.com/Karatells/streamlink-studio/internal/store"
	"github.com/Karatells/streamlink-studio/internal/studio"
	"github.com/Karatells/streamlink-studio/internal/testkit"
)

const fakeStreamlink = `#!/bin/sh
for a in "$@"; do
  if [ "$a" = "--json" ]; then echo '{"plugin":"twitch","streams":{"best":{},"720p":{}},"metadata":{"title":"T","author":"bob"}}'; exit 0; fi
done
out=""
while [ $# -gt 0 ]; do if [ "$1" = "-o" ]; then out="$2"; fi; shift; done
head -c 5000 /dev/zero > "$out"
trap 'exit 0' INT TERM
sleep 30 >/dev/null 2>&1 &
wait
`

func TestChatCapturedDuringRecording(t *testing.T) {
	a, rec := apitest.New(t)
	sl := filepath.Join(t.TempDir(), "streamlink")
	os.WriteFile(sl, []byte(fakeStreamlink), 0o755)
	now := time.Now().UnixMilli()
	t.Setenv("STUDIO_EMOTES_API", "http://127.0.0.1:1") // nobody there: no requests to the real services
	t.Setenv("STUDIO_TWITCH_IRC", testkit.FakeIRC(t, []string{
		fmt.Sprintf("@display-name=Ann;color=#00FF00;tmi-sent-ts=%d :ann!ann@ann PRIVMSG #bob :hello chat", now+1000),
		fmt.Sprintf("@display-name=Ben;badges=moderator/1;tmi-sent-ts=%d :ben!ben@ben PRIVMSG #bob :\x01ACTION cheers\x01", now+2000),
		":tmi.twitch.tv 001 x :Welcome",
		fmt.Sprintf(`@system-msg=Cy\sgifted\sa\ssub;tmi-sent-ts=%d :tmi.twitch.tv USERNOTICE #bob`, now+3000),
	}))
	s := a.M.Store.Settings()
	s.StreamlinkBin = sl
	s.ChatFormats = []string{"txt", "jsonl", "srt"}
	s.RemuxAfter = false
	a.M.Store.SetSettings(s)

	c, raw := apitest.Call(t, a, "POST", "/api/channels", map[string]any{"url": "https://twitch.tv/bob", "chat": "on"})
	if c != 201 && c != 200 {
		t.Fatal(c, string(raw))
	}
	var ch studio.ChannelView
	jsonOf(t, raw, &ch)
	if ch.Chat != "on" {
		t.Fatalf("%+v", ch)
	}
	if c, raw := apitest.Call(t, a, "POST", "/api/channels/"+ch.ID+"/record", nil); c >= 300 {
		t.Fatal(c, string(raw))
	}
	testkit.WaitFor(t, "3 messages", func() bool {
		_, n := a.M.Recording(ch.ID)
		return n >= 3
	})
	// the channel card shows the live counter
	_, raw = apitest.Call(t, a, "GET", "/api/state", nil)
	if !strings.Contains(string(raw), `"chat_messages":3`) {
		t.Fatalf("state lacks the chat counter: %s", raw)
	}
	if c, _ := apitest.Call(t, a, "POST", "/api/channels/"+ch.ID+"/stop", nil); c >= 300 {
		t.Fatal(c)
	}
	testkit.WaitFor(t, "recording to finish", func() bool {
		name, _ := a.M.Recording(ch.ID)
		return name == ""
	})
	if got := chatFilesIn(rec); len(got) != 3 {
		es, _ := os.ReadDir(rec)
		t.Fatalf("chat files: %v (dir: %v)", got, es)
	}

	var video string
	es, _ := os.ReadDir(rec)
	for _, e := range es {
		if fsutil.IsMedia(e.Name()) {
			video = e.Name()
		}
	}
	if video == "" {
		t.Fatal("no video")
	}
	stem := chat.Stem(video)
	txt, _ := os.ReadFile(filepath.Join(rec, stem+".chat.txt"))
	for _, want := range []string{"Ann: hello chat", "* Ben cheers", "* Cy gifted a sub"} {
		if !strings.Contains(string(txt), want) {
			t.Errorf("txt lacks %q:\n%s", want, txt)
		}
	}
	jl, _ := os.ReadFile(filepath.Join(rec, stem+".chat.jsonl"))
	if n := strings.Count(string(jl), "\n"); n != 3 || !strings.Contains(string(jl), `"badges":["moderator"]`) {
		t.Fatalf("jsonl: %s", jl)
	}
	srt, _ := os.ReadFile(filepath.Join(rec, stem+".chat.srt"))
	if !strings.Contains(string(srt), "Ann: hello chat") {
		t.Fatalf("srt: %s", srt)
	}

	// the listing reports the chat, the download works, and chat files follow the video
	_, raw = apitest.Call(t, a, "GET", "/api/recordings", nil)
	if !strings.Contains(string(raw), `"chat":["txt","jsonl","srt"]`) {
		t.Fatalf("listing: %s", raw)
	}
	w := apitest.Raw(a, "GET", "/api/recordings/"+video+"/chat/txt?dl=1", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "hello chat") || !strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("%d %v", w.Code, w.Header())
	}
	if w := apitest.Raw(a, "GET", "/api/recordings/"+video+"/chat/exe", nil); w.Code != 400 {
		t.Fatal(w.Code)
	}

	apitest.Call(t, a, "POST", "/api/files/mkdir", map[string]string{"path": "", "name": "Best"})
	apitest.Call(t, a, "POST", "/api/recordings/save", map[string]any{"names": []string{video}, "dest": "Best"})
	if len(chatFilesIn(rec)) != 0 {
		t.Fatal("chat files must move with the video")
	}
	_, raw = apitest.Call(t, a, "GET", "/api/files?path=Best", nil)
	if strings.Contains(string(raw), ".chat.txt") || !strings.Contains(string(raw), `"chat":["txt","jsonl","srt"]`) {
		t.Fatalf("saved listing must hide chat files and report them: %s", raw)
	}
	if w := apitest.Raw(a, "GET", "/api/files/chat/txt/Best/"+video, nil); w.Code != 200 || !strings.Contains(w.Body.String(), "hello chat") {
		t.Fatalf("saved chat: %d", w.Code)
	}
	// rename + move + copy carry the chat along
	apitest.Call(t, a, "POST", "/api/files/rename", map[string]string{"path": "Best/" + video, "name": "renamed.ts"})
	apitest.Call(t, a, "POST", "/api/files/mkdir", map[string]string{"path": "", "name": "Other"})
	apitest.Call(t, a, "POST", "/api/files/copy", map[string]any{"paths": []string{"Best/renamed.ts"}, "dest": "Other"})
	apitest.Call(t, a, "POST", "/api/files/move", map[string]any{"paths": []string{"Best/renamed.ts"}, "dest": ""})
	for _, p := range []string{"renamed.chat.txt", "Other/renamed.chat.srt"} {
		if _, err := os.Stat(filepath.Join(a.M.Config.SavedDir, p)); err != nil {
			t.Errorf("%s missing", p)
		}
	}
	// deleting the video deletes its chat
	apitest.Call(t, a, "POST", "/api/files/delete", map[string]any{"paths": []string{"renamed.ts"}})
	if _, err := os.Stat(filepath.Join(a.M.Config.SavedDir, "renamed.chat.txt")); err == nil {
		t.Fatal("orphan chat file left behind")
	}
	// and back in Recordings: delete cascades too
	os.WriteFile(filepath.Join(rec, "x.mp4"), []byte("v"), 0o644)
	os.WriteFile(filepath.Join(rec, "x.chat.txt"), []byte("c"), 0o644)
	apitest.Call(t, a, "POST", "/api/recordings/delete", map[string]any{"names": []string{"x.mp4"}})
	if fsutil.Exists(filepath.Join(rec, "x.chat.txt")) {
		t.Fatal("chat not deleted with the recording")
	}
}

func chatFilesIn(dir string) []string {
	var out []string
	es, _ := os.ReadDir(dir)
	for _, e := range es {
		if chat.IsSidecar(e.Name()) {
			out = append(out, e.Name())
		}
	}
	return out
}

func TestChatNotCapturedWhenOffOrOtherPlatform(t *testing.T) {
	a, _ := apitest.New(t)
	tw := store.Channel{URL: "https://twitch.tv/bob"}
	if l, _ := a.M.ChatWanted(tw); l != "" {
		t.Fatal("must be off by default")
	}
	s := a.M.Store.Settings()
	s.ChatAll = true
	a.M.Store.SetSettings(s)
	if l, f := a.M.ChatWanted(tw); l != "bob" || len(f) != 1 || f[0] != "txt" {
		t.Fatal(l, f)
	}
	tw.Chat = "off"
	if l, _ := a.M.ChatWanted(tw); l != "" {
		t.Fatal("per-channel off must win")
	}
	if l, _ := a.M.ChatWanted(store.Channel{URL: "https://youtube.com/@bob", Chat: "on"}); l != "" {
		t.Fatal("only Twitch is supported")
	}
	if c, _ := apitest.Call(t, a, "PUT", "/api/settings", map[string]any{"chat_formats": []string{"docx"}}); c != 400 {
		t.Fatal("bad format accepted", c)
	}
	if c, _ := apitest.Call(t, a, "POST", "/api/channels", map[string]any{"url": "https://twitch.tv/zed", "chat": "maybe"}); c != 400 {
		t.Fatal("bad chat mode accepted", c)
	}
}
