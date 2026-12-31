package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Karatells/streamlink-studio/internal/store"
	"github.com/Karatells/streamlink-studio/internal/studio"
	"github.com/Karatells/streamlink-studio/internal/update"
)

const tgTestToken = "123456:ABCdefGhIJKlmnoPQRstuVWxyz0123456789"

type tgCall struct {
	Method string
	P      map[string]any
	ID     int64 // of the sent or edited message
}

func asList(v any) []any { l, _ := v.([]any); return l }

func (c tgCall) text() string { s, _ := c.P["text"].(string); return s }

func (c tgCall) silent() bool { return c.P["disable_notification"] == true }

func (c tgCall) buttons() string {
	b, _ := json.Marshal(c.P["reply_markup"])
	return string(b)
}

type fakeTG struct {
	mu      sync.Mutex
	calls   []tgCall
	backlog []tgUpdate
	batches [][]tgUpdate
	srv     *httptest.Server
	reject  func(method string, p map[string]any) string // non-empty: answer with this 400 error
	old     bool                                         // an API server that does not know rich messages
	nextID  int64
	upload  map[string]int64 // sizes of the last files
}

// params reads a request. The text of a rich message is put where an ordinary one
// has it, and uploaded files are listed under "files".
func params(r *http.Request) map[string]any {
	p := map[string]any{}
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
		if r.ParseMultipartForm(32<<20) != nil {
			return p
		}
		for k, v := range r.MultipartForm.Value {
			var x any
			if json.Unmarshal([]byte(v[0]), &x) != nil {
				x = v[0]
			}
			p[k] = x
		}
		files := []string{}
		for k := range r.MultipartForm.File {
			files = append(files, k)
		}
		p["files"] = files
	} else {
		_ = json.NewDecoder(r.Body).Decode(&p)
	}
	if rm, ok := p["rich_message"].(map[string]any); ok {
		p["text"] = rm["html"]
	}
	return p
}

func newFakeTG(t *testing.T) *fakeTG {
	f := &fakeTG{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		if !strings.Contains(r.URL.Path, "/bot"+tgTestToken+"/") {
			json.NewEncoder(w).Encode(map[string]any{"ok": false, "error_code": 401, "description": "Unauthorized"})
			return
		}
		p := params(r)
		f.mu.Lock()
		if r.MultipartForm != nil {
			f.upload = map[string]int64{}
			for k, v := range r.MultipartForm.File {
				f.upload[k] = v[0].Size
			}
		}
		f.calls = append(f.calls, tgCall{Method: method, P: p})
		if f.reject != nil {
			if d := f.reject(method, p); d != "" {
				f.mu.Unlock()
				json.NewEncoder(w).Encode(map[string]any{"ok": false, "error_code": 400, "description": d})
				return
			}
		}
		if f.old && p["rich_message"] != nil {
			f.mu.Unlock()
			code, desc := 404, "Not Found"
			if method == "editMessageText" {
				code, desc = 400, "Bad Request: message text is empty"
			}
			json.NewEncoder(w).Encode(map[string]any{"ok": false, "error_code": code, "description": desc})
			return
		}
		var result any = true
		switch method {
		case "sendMessage", "sendRichMessage", "editMessageText":
			id, _ := p["message_id"].(float64)
			if id == 0 {
				f.nextID++
				id = float64(100 + f.nextID)
			}
			f.calls[len(f.calls)-1].ID = int64(id)
			blocks := []any{}
			if rm, ok := p["rich_message"].(map[string]any); ok {
				for i := range asList(rm["media"]) {
					blocks = append(blocks, map[string]any{"type": "photo", "photo": []any{map[string]any{"file_id": "small"}, map[string]any{"file_id": fmt.Sprintf("F%d", i)}}})
				}
			}
			result = map[string]any{"message_id": id, "rich_message": map[string]any{"blocks": blocks}}
		case "sendWidget":
			result = map[string]any{"message_id": 4242, "chat": map[string]any{"id": p["chat_id"]}}
		case "getMe":
			result = map[string]any{"username": "studio_bot"}
		case "getUpdates":
			result = []tgUpdate{}
			if off, _ := p["offset"].(float64); off == -1 {
				result = f.backlog
			} else if len(f.batches) > 0 {
				result, f.batches = f.batches[0], f.batches[1:]
			}
		}
		f.mu.Unlock()
		json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": result})
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeTG) sent() []tgCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []tgCall
	for _, c := range f.calls {
		if c.ID != 0 { // accepted

			out = append(out, c)
		}
	}
	return out
}

func (f *fakeTG) count(method string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if c.Method == method {
			n++
		}
	}
	return n
}

func (f *fakeTG) lastText() string {
	s := f.sent()
	if len(s) == 0 {
		return ""
	}
	return s[len(s)-1].text()
}

func (f *fakeTG) waitSent(t *testing.T, n int) []tgCall {
	t.Helper()
	for i := 0; i < 150; i++ {
		if s := f.sent(); len(s) >= n {
			return s
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("expected %d telegram messages, got %d", n, len(f.sent()))
	return nil
}

type panel struct {
	m  *studio.Manager
	tg *Bot
}

// newPanel starts the core in a new folder; seed fills the folder first.
func newPanel(t *testing.T, seed ...func(dir string)) *panel {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "studio.json"))
	if err != nil {
		t.Fatal(err)
	}
	cfg := studio.Config{DataDir: dir, RecDir: filepath.Join(dir, "rec"), SavedDir: filepath.Join(dir, "saved")}
	os.MkdirAll(cfg.RecDir, 0o755)
	for _, f := range seed {
		f(dir)
	}
	m := studio.New(cfg, st)
	b := New(m, update.New(st, m.Notes))
	m.ExtraSink, m.OnRecorded = b.Enqueue, b.Recorded
	return &panel{m: m, tg: b}
}

func pollOnce(m *studio.Manager) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	m.Run(ctx)
}

func setupTG(t *testing.T, control bool, users ...int64) (*panel, *fakeTG) {
	t.Helper()
	f := newFakeTG(t)
	api := newPanel(t)
	api.tg.base = f.srv.URL
	api.tg.pollWait = 0
	s := api.m.Store.Settings()
	s.TelegramOn, s.TelegramToken, s.TelegramUsers, s.TelegramControl, s.TelegramLang = true, tgTestToken, users, control, "en"
	if err := api.m.Store.SetSettings(s); err != nil {
		t.Fatal(err)
	}
	return api, f
}

func msg(from, chat int64, typ, text string) tgUpdate {
	return tgUpdate{UpdateID: 1, Message: &tgMessage{MessageID: 7, From: &tgUser{ID: from}, Chat: tgChat{ID: chat, Type: typ}, Text: text}}
}

func cbq(from int64, data string) tgUpdate {
	return tgUpdate{UpdateID: 2, Callback: &tgCallback{ID: "cb1", From: tgUser{ID: from},
		Message: &tgMessage{MessageID: 9, Chat: tgChat{ID: from, Type: "private"}}, Data: data}}
}

func TestTelegramAccessControl(t *testing.T) {
	api, f := setupTG(t, true, 111)
	tg := api.tg

	tg.handle(msg(999, 999, "private", "/status"))
	if len(f.sent()) != 0 {
		t.Fatal("a stranger must get no answer to commands")
	}
	tg.handle(msg(999, 999, "private", "/start"))
	if got := f.lastText(); !strings.Contains(got, "999") || strings.Contains(got, "Streamlink Studio v") {
		t.Fatalf("stranger should only learn their own ID: %q", got)
	}
	n := len(f.sent())
	tg.handle(msg(999, 999, "private", "/start"))
	if len(f.sent()) != n {
		t.Fatal("repeated /start must be rate limited")
	}
	tg.handle(tgUpdate{Callback: &tgCallback{ID: "x", From: tgUser{ID: 999}, Data: "chl:", Message: &tgMessage{MessageID: 1, Chat: tgChat{ID: 999, Type: "private"}}}})
	if len(f.sent()) != n {
		t.Fatal("stranger callbacks must be ignored")
	}
	// allowed user in a group chat is ignored too
	tg.handle(msg(111, -100123, "supergroup", "/status"))
	if len(f.sent()) != n {
		t.Fatal("groups must never be served")
	}
	tg.handle(msg(111, 111, "private", "/status"))
	if !strings.Contains(f.lastText(), "Streamlink Studio") {
		t.Fatalf("allowed user must get the status: %q", f.lastText())
	}
	logs := api.m.Log.List("", "warn", 10)
	if len(logs) == 0 || !strings.Contains(logs[0].Msg, "access denied") {
		t.Fatalf("denied attempts must be logged: %+v", logs)
	}
	// disabled bot answers nobody
	s := api.m.Store.Settings()
	s.TelegramOn = false
	_ = api.m.Store.SetSettings(s)
	n = len(f.sent())
	tg.handle(msg(111, 111, "private", "/status"))
	if len(f.sent()) != n {
		t.Fatal("disabled bot must stay silent")
	}
}

func TestTelegramControlGating(t *testing.T) {
	api, f := setupTG(t, false, 111)
	tg := api.tg
	tg.handle(msg(111, 111, "private", "/add https://twitch.tv/newbie"))
	if !strings.Contains(f.lastText(), "read-only") || len(api.m.Store.Channels()) != 0 {
		t.Fatalf("read-only mode must refuse /add: %q", f.lastText())
	}
	ch := store.Channel{ID: "c1", URL: "https://twitch.tv/bob", AuthMode: "global", AutoRecord: true}
	_ = api.m.Store.PutChannel(ch)
	tg.handle(cbq(111, "rec:c1"))
	found := false
	for _, c := range f.calls {
		if c.Method == "answerCallbackQuery" && strings.Contains(c.P["text"].(string), "read-only") {
			found = true
		}
	}
	if !found {
		t.Fatal("record button must be refused in read-only mode")
	}

	s := api.m.Store.Settings()
	s.TelegramControl = true
	_ = api.m.Store.SetSettings(s)
	tg.handle(msg(111, 111, "private", "/add https://twitch.tv/newbie"))
	if len(api.m.Store.Channels()) != 2 || !strings.Contains(f.lastText(), "newbie") {
		t.Fatalf("/add should create the channel: %q", f.lastText())
	}
	tg.handle(msg(111, 111, "private", "/add javascript:alert(1)"))
	if len(api.m.Store.Channels()) != 2 {
		t.Fatal("invalid URLs must be rejected")
	}
}

func TestTelegramNotificationsFilteredAndLocalized(t *testing.T) {
	api, f := setupTG(t, true, 111, 222)
	s := api.m.Store.Settings()
	s.TelegramTypes, s.TelegramLang = []string{"stream_live"}, "ru"
	_ = api.m.Store.SetSettings(s)
	ch := store.Channel{ID: "c1", URL: "https://twitch.tv/bob", AuthMode: "global"}
	_ = api.m.Store.PutChannel(ch)

	api.m.Notes.Notify("rec_failed", "twitch", map[string]string{"channel": "bob", "error": "x"}, "")
	api.m.Notes.Notify("stream_live", "twitch", map[string]string{"channel": "bob", "channel_id": "c1", "title": "Hi"}, "")
	sent := f.waitSent(t, 2)
	time.Sleep(150 * time.Millisecond)
	sent = f.sent()
	if len(sent) != 2 {
		t.Fatalf("want one message per allowed user for the one selected type, got %d", len(sent))
	}
	ids := map[float64]bool{}
	for _, c := range sent {
		ids[c.P["chat_id"].(float64)] = true
	}
	if !ids[111] || !ids[222] {
		t.Fatalf("both users must be notified: %v", ids)
	}
	txt := sent[0].P["text"].(string)
	if !strings.Contains(txt, "bob") || !strings.Contains(txt, "в эфире") {
		t.Fatalf("expected a Russian message: %q", txt)
	}
	if kb := sent[0].buttons(); !strings.Contains(kb, "cr:c1") || !strings.Contains(kb, "https://twitch.tv/bob") {
		t.Fatalf("live notification needs record + open buttons: %s", kb)
	}
	// no users configured -> nothing is queued
	s.TelegramUsers = nil
	_ = api.m.Store.SetSettings(s)
	api.m.Notes.Notify("stream_live", "twitch", map[string]string{"channel": "al"}, "")
	time.Sleep(150 * time.Millisecond)
	if len(f.sent()) != 2 {
		t.Fatal("without allowed users nothing may be sent")
	}
}

func TestTelegramRunLoopSkipsBacklog(t *testing.T) {
	api, f := setupTG(t, true, 111)
	f.backlog = []tgUpdate{{UpdateID: 10, Message: msg(111, 111, "private", "/add https://twitch.tv/old").Message}}
	f.batches = [][]tgUpdate{{{UpdateID: 11, Message: msg(111, 111, "private", "/status").Message}}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { api.tg.Run(ctx); close(done) }()
	f.waitSent(t, 1)
	cancel()
	<-done
	if len(api.m.Store.Channels()) != 0 {
		t.Fatal("commands queued while offline must not be replayed")
	}
	if f.count("getMe") == 0 || f.count("setMyCommands") == 0 {
		t.Fatal("bot should verify the token and publish its command menu")
	}
	if st := api.tg.Status(); st["username"] != "studio_bot" {
		t.Fatalf("status: %v", st)
	}
	var offs []float64
	for _, c := range f.calls {
		if c.Method == "getUpdates" {
			offs = append(offs, c.P["offset"].(float64))
		}
	}
	if len(offs) < 2 || offs[0] != -1 || offs[1] != 11 {
		t.Fatalf("offset handling wrong: %v", offs)
	}
}
