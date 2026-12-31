package telegram

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Karatells/streamlink-studio/internal/store"
)

// The Mini App is the panel itself, opened inside Telegram. Telegram signs who
// opened it with the token of the bot, so the person needs no password.

const (
	appFresh = time.Hour       // how old the signed data may be
	appSkew  = 5 * time.Minute // how far the clocks may differ
)

var (
	errAppOff     = errors.New("app_off")
	errAppData    = errors.New("app_data")
	errAppExpired = errors.New("app_expired")
	errAppDenied  = errors.New("app_denied")
)

// CleanAppURL checks the address of the panel for the Mini App; "" switches it off.
func CleanAppURL(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil
	}
	u, err := url.Parse(s)
	if err != nil || !strings.EqualFold(u.Scheme, "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || len(s) > 300 {
		return "", errors.New("the address of the panel for Telegram must look like https://studio.example.com")
	}
	u.Scheme = "https"
	return strings.TrimRight(u.String(), "/"), nil
}

func (t *Bot) appOn(s store.Settings) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return s.TelegramOn && s.TelegramToken != "" && s.TelegramAppURL != "" && t.appBad != s.TelegramAppURL
}

// app returns the address of a page of the panel for a button, "" without a Mini App.
func (t *Bot) app(s store.Settings, page string) string {
	if !t.appOn(s) {
		return ""
	}
	u := s.TelegramAppURL + "/tg.html"
	if page != "" {
		u += "?to=" + url.QueryEscape(page)
	}
	return u
}

func (t *Bot) appVideo(s store.Settings, ref string) string {
	return t.app(s, "/video?ref="+strings.ReplaceAll(url.QueryEscape(ref), "+", "%20"))
}

// appButton sets the button beside the text field of one person.
func (t *Bot) appButton(ctx context.Context, s store.Settings, uid int64) error {
	b := map[string]any{"type": "default"}
	if u := t.app(s, ""); u != "" {
		b = map[string]any{"type": "web_app", "text": t.tr(t.as(s, uid), "tgm_app_short"), "web_app": map[string]string{"url": u}}
	}
	return t.call(ctx, s.TelegramToken, "setChatMenuButton", map[string]any{"chat_id": uid, "menu_button": b}, nil, 15*time.Second)
}

// appSync brings the buttons in line with the settings. Only Run calls it.
func (t *Bot) appSync(ctx context.Context, s store.Settings) {
	key := fmt.Sprint(s.TelegramToken, s.TelegramAppURL, s.TelegramLang, s.TelegramUsers)
	if key == t.appKey {
		return
	}
	t.appKey = key
	off := s
	off.TelegramAppURL = ""
	for _, uid := range t.appUsers {
		if !slices.Contains(s.TelegramUsers, uid) {
			_ = t.appButton(ctx, off, uid)
		}
	}
	t.appUsers = slices.Clone(s.TelegramUsers)
	t.mu.Lock()
	t.appBad = ""
	t.mu.Unlock()
	for _, uid := range s.TelegramUsers {
		err := t.appButton(ctx, s, uid)
		var te *tgError
		if s.TelegramAppURL != "" && errors.As(err, &te) && te.Code == 400 && strings.Contains(strings.ToLower(te.Desc), "url") {
			// A message with such a button would be refused too: go on without them.
			t.mu.Lock()
			t.appBad = s.TelegramAppURL
			t.mu.Unlock()
			t.m.Log.Add(store.Channel{}, "system", "warn", "telegram: the address of the panel was refused, the panel cannot be opened in Telegram", te.Desc)
			return
		}
	}
}

// AppAccess says whether a person may use the panel inside Telegram at this
// moment, and whether they may change anything.
func (t *Bot) AppAccess(uid int64) (ok, control bool) {
	s := t.m.Store.Settings()
	if !s.TelegramOn || s.TelegramToken == "" || s.TelegramAppURL == "" || !t.allowed(s, uid) {
		return false, false
	}
	return true, s.TelegramControl
}

// AppUser checks the data Telegram gave to the page and returns who opened it.
// https://core.telegram.org/bots/webapps#validating-data-received-via-the-mini-app
func (t *Bot) AppUser(data string, now time.Time) (int64, error) {
	s := t.m.Store.Settings()
	if !s.TelegramOn || s.TelegramToken == "" || s.TelegramAppURL == "" {
		return 0, errAppOff
	}
	q, err := url.ParseQuery(data)
	if err != nil {
		return 0, errAppData
	}
	var pairs []string
	for k, v := range q {
		if len(v) != 1 {
			return 0, errAppData
		}
		if k != "hash" {
			pairs = append(pairs, k+"="+v[0])
		}
	}
	slices.Sort(pairs)
	sum := func(key, text string) []byte {
		h := hmac.New(sha256.New, []byte(key))
		h.Write([]byte(text))
		return h.Sum(nil)
	}
	got, err := hex.DecodeString(q.Get("hash"))
	if err != nil || !hmac.Equal(got, sum(string(sum("WebAppData", s.TelegramToken)), strings.Join(pairs, "\n"))) {
		return 0, errAppData
	}
	sec, err := strconv.ParseInt(q.Get("auth_date"), 10, 64)
	if err != nil {
		return 0, errAppData
	}
	if age := now.Sub(time.Unix(sec, 0)); age > appFresh || age < -appSkew {
		return 0, errAppExpired
	}
	var u tgUser
	if json.Unmarshal([]byte(q.Get("user")), &u) != nil || u.ID <= 0 {
		return 0, errAppData
	}
	if !t.allowed(s, u.ID) {
		t.m.Log.Add(store.Channel{}, "system", "warn", fmt.Sprintf("telegram: access denied for user ID %d", u.ID), "")
		return 0, errAppDenied
	}
	return u.ID, nil
}
