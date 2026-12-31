// Package telegram is the Telegram bot: notifications, commands and the live
// dashboard.
package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Karatells/streamlink-studio/internal/i18n"
	"github.com/Karatells/streamlink-studio/internal/notify"
	"github.com/Karatells/streamlink-studio/internal/store"
	"github.com/Karatells/streamlink-studio/internal/studio"
	"github.com/Karatells/streamlink-studio/internal/update"
	"github.com/Karatells/streamlink-studio/internal/util"
)

// Telegram bot: long-polling client (no webhook, so it works behind NAT).
// Only the Telegram user IDs listed in the settings may talk to it; everybody
// else gets nothing (except their own ID in answer to /start, so the owner can
// find out what to enter in the allow-list).

var TokenRe = regexp.MustCompile(`^\d{5,}:[A-Za-z0-9_-]{30,}$`)

type tgError struct {
	Code       int
	Desc       string
	RetryAfter int
}

func (e *tgError) Error() string { return fmt.Sprintf("telegram %d: %s", e.Code, e.Desc) }

type tgUser struct {
	ID        int64  `json:"id"`
	Username  string `json:"username"`
	FirstName string `json:"first_name"`
}

type tgChat struct {
	ID   int64  `json:"id"`
	Type string `json:"type"`
}

type tgMessage struct {
	MessageID int64   `json:"message_id"`
	From      *tgUser `json:"from"`
	Chat      tgChat  `json:"chat"`
	Text      string  `json:"text"`
}

type tgCallback struct {
	ID      string     `json:"id"`
	From    tgUser     `json:"from"`
	Message *tgMessage `json:"message"`
	Data    string     `json:"data"`
}

type tgUpdate struct {
	UpdateID int64          `json:"update_id"`
	Message  *tgMessage     `json:"message"`
	Callback *tgCallback    `json:"callback_query"`
	Widget   *tgWidgetQuery `json:"widget_query"`
}

// tgBtn is a button: its text, what it sends (D) or opens (U a site, W the Mini
// App), and its style (danger, success or primary; servers that do not know
// styles ignore them).
type tgBtn struct{ T, D, U, W, S string }

type kbd [][]tgBtn

func (k kbd) markup() any {
	if len(k) == 0 {
		return nil
	}
	rows := make([][]map[string]any, 0, len(k))
	for _, r := range k {
		row := []map[string]any{}
		for _, b := range r {
			m := map[string]any{"text": b.T}
			switch {
			case b.W != "":
				m["web_app"] = map[string]string{"url": b.W}
			case b.U != "":
				m["url"] = b.U
			default:
				m["callback_data"] = b.D
			}
			if b.S != "" {
				m["style"] = b.S
			}
			row = append(row, m)
		}
		rows = append(rows, row)
	}
	return map[string]any{"inline_keyboard": rows}
}

type Bot struct {
	m        *studio.Manager
	upd      *update.Updater
	client   *http.Client
	base     string
	pollWait int   // long-poll seconds
	limit    int64 // largest video in tests, 0 = that of the server
	q        chan notify.Notification
	once     sync.Once

	mu        sync.Mutex
	username  string
	cmdLang   string
	lastOK    time.Time
	lastErr   string
	lastErrAt time.Time
	sent      uint64
	failed    uint64
	noRich    time.Time         // no rich messages until then
	fileIDs   map[string]string // pictures Telegram already has
	found     map[int64]string  // what a person searched for
	links     map[int64]string  // the link a person has to decide about
	clipping  map[int64]bool    // a clip is being made for this person
	week      []float64         // recorded per day, for the dashboard
	weekAt    time.Time
	denied    map[int64]time.Time
	wmu       sync.Mutex
	wr        *widgetRegistry
	appBad    string // the address of the panel Telegram did not accept
	noWidget  bool   // the API rejected widget_query in allowed_updates

	appKey   string  // what the buttons of the Mini App were set for; Run's
	appUsers []int64 // who has them; Run's

	who    *people
	done   chan recorded
	poke   chan struct{}
	cards  map[string]*card     // by channel; the worker's
	closed map[string]time.Time // when a card of a channel was closed; the worker's
}

func New(m *studio.Manager, upd *update.Updater) *Bot {
	base := os.Getenv("STUDIO_TELEGRAM_API")
	if base == "" {
		base = "https://api.telegram.org"
	}
	return &Bot{m: m, upd: upd, client: &http.Client{}, base: strings.TrimRight(base, "/"), pollWait: 25,
		q: make(chan notify.Notification, 64), denied: map[int64]time.Time{},
		fileIDs: map[string]string{}, found: map[int64]string{}, links: map[int64]string{}, clipping: map[int64]bool{}, who: openPeople(m.Config.DataDir),
		done: make(chan recorded, 64), poke: make(chan struct{}, 1)}
}

// ------------------------------------------------------------ transport

func (t *Bot) call(ctx context.Context, token, method string, params map[string]any, out any, timeout time.Duration) error {
	return t.callFiles(ctx, token, method, params, nil, out, timeout)
}

// callFiles also uploads files: name in the request -> path.
func (t *Bot) callFiles(ctx context.Context, token, method string, params map[string]any, files map[string]string, out any, timeout time.Duration) error {
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := t.request(cctx, t.base+"/bot"+token+"/"+method, params, files)
	if err != nil {
		return err
	}
	resp, err := t.client.Do(req)
	if err != nil {
		return errors.New(strings.ReplaceAll(err.Error(), token, "***")) // the token is part of the URL
	}
	defer resp.Body.Close()
	var r struct {
		OK          bool            `json:"ok"`
		Result      json.RawMessage `json:"result"`
		Description string          `json:"description"`
		ErrorCode   int             `json:"error_code"`
		Parameters  struct {
			RetryAfter int `json:"retry_after"`
		} `json:"parameters"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(nil, resp.Body, 8<<20)).Decode(&r); err != nil {
		return &tgError{Code: resp.StatusCode, Desc: "unexpected response"}
	}
	if !r.OK {
		code := r.ErrorCode
		if code == 0 {
			code = resp.StatusCode
		}
		return &tgError{Code: code, Desc: strings.ReplaceAll(r.Description, token, "***"), RetryAfter: r.Parameters.RetryAfter}
	}
	if out != nil && len(r.Result) > 0 {
		return json.Unmarshal(r.Result, out)
	}
	return nil
}

func (t *Bot) record(err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err == nil {
		t.lastOK, t.lastErr = time.Now(), ""
		return
	}
	t.lastErr, t.lastErrAt = err.Error(), time.Now()
}

// me validates a token and returns the bot's username.
func (t *Bot) me(ctx context.Context, token string) (string, error) {
	var me struct {
		Username string `json:"username"`
	}
	if err := t.call(ctx, token, "getMe", map[string]any{}, &me, 15*time.Second); err != nil {
		return "", err
	}
	return me.Username, nil
}

func (t *Bot) setCommands(ctx context.Context, s store.Settings) {
	if err := t.call(ctx, s.TelegramToken, "setMyCommands", map[string]any{"commands": t.commandList(s)}, nil, 15*time.Second); err == nil {
		t.mu.Lock()
		t.cmdLang = s.TelegramLang
		t.mu.Unlock()
		for _, uid := range s.TelegramUsers {
			if l := t.who.get(uid).Lang; l != "" {
				t.setChatCommands(ctx, t.as(s, uid), uid)
			}
		}
	}
}

// Run polls Telegram while the bot is enabled.
func (t *Bot) Run(ctx context.Context) {
	t.startWorker()
	go t.RunWidgets(ctx)
	var offset int64
	synced := ""
	for ctx.Err() == nil {
		s := t.m.Store.Settings()
		if !s.TelegramOn || s.TelegramToken == "" {
			synced = ""
			util.Sleep(ctx, 3*time.Second)
			continue
		}
		if synced != s.TelegramToken {
			name, err := t.me(ctx, s.TelegramToken)
			if err != nil {
				t.record(err)
				util.Sleep(ctx, 15*time.Second)
				continue
			}
			t.mu.Lock()
			t.username = name
			t.mu.Unlock()
			t.setCommands(ctx, s)
			// skip whatever piled up while we were offline: replaying old
			// commands (/stop, delete confirmations) would be dangerous
			var ups []tgUpdate
			if t.call(ctx, s.TelegramToken, "getUpdates", map[string]any{"offset": -1, "timeout": 0}, &ups, 15*time.Second) == nil && len(ups) > 0 {
				offset = ups[len(ups)-1].UpdateID + 1
			}
			synced = s.TelegramToken
			t.record(nil)
		}
		t.mu.Lock()
		stale := t.cmdLang != s.TelegramLang
		t.mu.Unlock()
		if stale {
			t.setCommands(ctx, s)
		}
		t.appSync(ctx, s)
		var ups []tgUpdate
		err := t.call(ctx, s.TelegramToken, "getUpdates", map[string]any{"offset": offset, "timeout": t.pollWait,
			"allowed_updates": t.allowedUpdates()}, &ups, time.Duration(t.pollWait+15)*time.Second)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			t.record(err)
			var te *tgError
			switch {
			case errors.As(err, &te) && te.Code == 400 && strings.Contains(te.Desc, "allowed_updates") && !t.noWidget:
				t.mu.Lock()
				t.noWidget = true // an API without widgets: carry on without them
				t.mu.Unlock()
			case errors.As(err, &te) && te.Code == 401:
				synced = ""
				util.Sleep(ctx, 30*time.Second)
			case errors.As(err, &te) && te.Code == 409: // another process polls with the same token
				util.Sleep(ctx, 10*time.Second)
			default:
				util.Sleep(ctx, 5*time.Second)
			}
			continue
		}
		t.record(nil)
		for _, u := range ups { // in order, so replies keep the order of the commands
			offset = u.UpdateID + 1
			t.safeHandle(u)
		}
		if t.pollWait == 0 {
			util.Sleep(ctx, 200*time.Millisecond)
		}
	}
}

func (t *Bot) allowedUpdates() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.noWidget {
		return []string{"message", "callback_query"}
	}
	return []string{"message", "callback_query", "widget_query"}
}

func (t *Bot) safeHandle(u tgUpdate) {
	defer func() {
		if r := recover(); r != nil {
			t.m.Log.Add(store.Channel{}, "system", "error", "telegram handler crashed", fmt.Sprint(r))
		}
	}()
	t.handle(u)
}

// ------------------------------------------------------------ sending

func (t *Bot) token() string { return t.m.Store.Settings().TelegramToken }

func (t *Bot) answer(id, text string) {
	p := map[string]any{"callback_query_id": id}
	if text != "" {
		p["text"] = clipRunes(text, 190)
	}
	_ = t.call(context.Background(), t.token(), "answerCallbackQuery", p, nil, 10*time.Second)
}

// callRetry retries once after a flood-wait or a transient failure.
func (t *Bot) callRetry(method string, p map[string]any, files map[string]string, out any) error {
	tok, wait := t.token(), 15*time.Second
	if len(files) > 0 {
		wait = time.Minute
		for _, f := range files {
			if fi, err := os.Stat(f); err == nil {
				wait += time.Duration(fi.Size()/(100<<10)) * time.Second // a slow line
			}
		}
	}
	call := func() error { return t.callFiles(context.Background(), tok, method, p, files, out, wait) }
	err := call()
	var te *tgError
	switch {
	case err == nil:
	case errors.As(err, &te) && te.Code == 429:
		time.Sleep(time.Duration(min(max(te.RetryAfter, 1), 30)) * time.Second)
		err = call()
	case errors.As(err, &te) && te.Code >= 400 && te.Code < 500:
		// permanent (blocked bot, bad request): no retry
	default:
		time.Sleep(2 * time.Second)
		err = call()
	}
	if method == "editMessageText" { // "not modified" is no failure
		return err
	}
	t.mu.Lock()
	if err == nil {
		t.sent++
	} else {
		t.failed++
	}
	t.mu.Unlock()
	if te = nil; method == "sendRichMessage" && errors.As(err, &te) && te.Code < 429 {
		return err // the ordinary message that follows says how it went
	}
	t.record(err)
	return err
}

// ------------------------------------------------------------ notifications

func (t *Bot) startWorker() { t.once.Do(func() { go t.worker() }) }

func tgTypeOn(s store.Settings, typ string) bool {
	if s.TelegramTypes == nil {
		return true
	}
	for _, x := range s.TelegramTypes {
		if x == typ {
			return true
		}
	}
	return false
}

// Enqueue is a Notifier sink; it never blocks.
func (t *Bot) Enqueue(n notify.Notification) {
	s := t.m.Store.Settings()
	if !s.TelegramOn || s.TelegramToken == "" || len(s.TelegramUsers) == 0 || !tgTypeOn(s, n.Type) {
		return
	}
	t.startWorker()
	select {
	case t.q <- n:
	default:
	}
}

var notifEmoji = map[string]string{"stream_live": "🔴", "stream_ended": "⏹", "rec_failed": "⚠️", "auth_error": "🔑",
	"job_started": "⚙️", "job_done": "✅", "job_failed": "❌", "update_available": "⬆️", "disk_low": "💾", "cleanup_done": "🧹"}

// ------------------------------------------------------------ status / API

func (t *Bot) Status() map[string]any {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := map[string]any{"username": t.username, "last_error": t.lastErr, "sent": t.sent, "failed": t.failed, "app_refused": t.appBad != ""}
	if !t.lastOK.IsZero() {
		out["last_ok"] = t.lastOK
	}
	if t.lastErr != "" {
		out["last_error_at"] = t.lastErrAt
	}
	return out
}

// Test checks the token and greets every allowed user.
func (t *Bot) Test(ctx context.Context, s store.Settings) (map[string]any, error) {
	name, err := t.me(ctx, s.TelegramToken)
	if err != nil {
		t.record(err)
		return nil, err
	}
	t.mu.Lock()
	t.username = name
	t.mu.Unlock()
	t.record(nil)
	res := map[string]any{"ok": true, "username": name}
	sentTo, failedTo := []int64{}, []int64{}
	for _, uid := range s.TelegramUsers {
		p := map[string]any{"chat_id": uid, "parse_mode": "HTML", "text": "✅ " + html.EscapeString(i18n.Default.Tr(s.TelegramLang, "tg_test_msg"))}
		if t.call(ctx, s.TelegramToken, "sendMessage", p, nil, 15*time.Second) == nil {
			sentTo = append(sentTo, uid)
		} else {
			failedTo = append(failedTo, uid)
		}
	}
	res["sent_to"], res["failed_to"] = sentTo, failedTo
	return res, nil
}
