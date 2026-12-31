package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Karatells/streamlink-studio/internal/fsutil"
	"github.com/Karatells/streamlink-studio/internal/i18n"
	"github.com/Karatells/streamlink-studio/internal/store"
	"github.com/Karatells/streamlink-studio/internal/studio"
)

// Telegram widgets (https://core.telegram.org/bots/widgets): /dashboard sends a
// small live panel into the private chat - channel states with Record / Stop
// buttons, disk space and jobs. The HTML is fixed; the bot keeps the widget's
// chat state up to date with editMessageWidgetData and answers its requests
// (widget_query). Everything in a widget is visible to Telegram, so no secrets
// ever go into the HTML or the state - only names, states and counters.

const (
	widgetStateMax  = 900 // bytes; Telegram allows 1024 for the state and for an answer
	widgetHeartbeat = 5 * time.Minute
	widgetTick      = 5 * time.Second
	widgetMaxTrack  = 20
)

// widgetState is the compact chat_data of a dashboard widget:
// c rows are [id, name, state(0 off,1 live,2 recording,3 problem), recording-start unix],
// d is [free GB, total GB], j is [running, queued], x counts channels that did not fit.
type widgetStateT struct {
	V  int        `json:"v"`
	TS int64      `json:"ts,omitempty"`
	C  [][]any    `json:"c"`
	X  int        `json:"x,omitempty"`
	D  [2]float64 `json:"d"`
	J  [2]int     `json:"j"`
	W  [][]any    `json:"w,omitempty"` // jobs: type, file, percent (-1 waits, -2 failed)
	G  []float64  `json:"g,omitempty"` // GB recorded on each of the last 7 days
	RO int        `json:"ro,omitempty"`
	NQ int        `json:"nq,omitempty"` // the widget cannot send requests: no buttons
	M  string     `json:"m,omitempty"`  // one-off note for the widget that asked
}

func jsonCompact(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	return strings.TrimSpace(b.String())
}

func clipRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n-1]) + "…"
}

func round1(f float64) float64 { return float64(int(f*10+0.5)) / 10 }

// widgetData returns the state; ts and note are left out when zero/empty (change detection).
func (t *Bot) widgetData(s store.Settings, note string, ts int64, noQ bool) (string, int, int) {
	type row struct {
		id, name string
		st       int
		since    int64
	}
	var rows []row
	live, rec := 0, 0
	for _, ch := range t.m.Store.Channels() {
		v := t.m.View(ch)
		r := row{id: ch.ID, name: clipRunes(v.DisplayName, 14)}
		switch v.Status {
		case studio.StatusRecording:
			r.st, live, rec = 2, live+1, rec+1
			if v.RecordingSince != nil {
				r.since = v.RecordingSince.Unix()
			}
		case studio.StatusLive:
			r.st, live = 1, live+1
		case studio.StatusAuthError, studio.StatusError:
			r.st = 3
		}
		rows = append(rows, r)
	}
	rank := map[int]int{2: 0, 1: 1, 3: 2, 0: 3}
	sort.SliceStable(rows, func(i, j int) bool { return rank[rows[i].st] < rank[rows[j].st] })

	st := widgetStateT{V: 1, TS: ts, M: clipRunes(note, 60), C: [][]any{}}
	if !s.TelegramControl {
		st.RO = 1
	}
	if noQ {
		st.NQ = 1
	}
	if d := fsutil.Disk(t.m.Config.RecDir); d != nil && d.Total > 0 {
		st.D = [2]float64{round1(float64(d.Free) / (1 << 30)), round1(float64(d.Total) / (1 << 30))}
	}
	for _, j := range t.m.Jobs() {
		switch j.Status {
		case "running":
			st.J[0]++
		case "queued":
			st.J[1]++
		}
		if len(st.W) < 4 {
			st.W = append(st.W, []any{j.Type, clipRunes(filepath.Base(j.Input), 22), jobPercent(j)})
		}
	}
	st.G = t.weekSizes()
	for _, r := range rows {
		st.C = append(st.C, []any{r.id, r.name, r.st, r.since})
	}
	out := jsonCompact(st)
	for len(out) > widgetStateMax && len(st.C) > 0 { // drop the quietest channels until it fits
		st.C = st.C[:len(st.C)-1]
		st.X++
		out = jsonCompact(st)
	}
	return out, live, rec
}

// jobPercent moves in steps of 5: every change is an edit of all the dashboards.
func jobPercent(j studio.Job) int {
	switch j.Status {
	case "queued":
		return -1
	case "error":
		return -2
	case "done":
		return 100
	}
	return max(0, min(95, int(j.Progress*20)*5))
}

// weekSizes counts what was recorded on each of the last 7 days. It reads the
// whole library, so the answer is kept for a while.
func (t *Bot) weekSizes() []float64 {
	t.mu.Lock()
	week, at := t.week, t.weekAt
	t.mu.Unlock()
	if week != nil && time.Since(at) < widgetHeartbeat {
		return week
	}
	now := time.Now()
	idx := map[string]int{}
	for i := range 7 {
		idx[now.AddDate(0, 0, i-6).Format(time.DateOnly)] = i
	}
	out := make([]float64, 7)
	for _, it := range t.videos() {
		if i, ok := idx[it.Started.Local().Format(time.DateOnly)]; ok {
			out[i] += float64(it.Size) / (1 << 30)
		}
	}
	for i := range out {
		out[i] = round1(out[i])
	}
	t.mu.Lock()
	t.week, t.weekAt = out, now
	t.mu.Unlock()
	return out
}

var widgetLabelKeys = []string{"rec", "stop", "none", "free", "upd", "err", "more", "ro", "chans", "jobs_tab", "disk", "wait", "done", "fail", "nojobs", "week", "live", "recs", "off", "prob"}

func (t *Bot) widgetHTML(s store.Settings) string {
	labels := map[string]string{"lang": s.TelegramLang}
	for _, k := range widgetLabelKeys {
		labels[k] = i18n.Default.Tr(s.TelegramLang, "tg_w_"+k)
	}
	for _, k := range []string{"remux", "trim", "merge", "compress"} {
		labels[k] = i18n.Default.Tr(s.TelegramLang, "job_"+k)
	}
	return strings.Replace(dashboardTemplate, "__L__", jsonCompact(labels), 1)
}

// ------------------------------------------------------------ tracking

type widgetRegistry struct {
	path string
	at   map[int64]int64 // chat -> message id of its live dashboard
	noq  map[int64]bool  // dashboards Telegram accepted only without allow_queries
	last string          // last pushed state (without ts)
	push time.Time
}

func (t *Bot) widgetsLoad() {
	t.wmu.Lock()
	defer t.wmu.Unlock()
	if t.wr != nil {
		return
	}
	t.wr = &widgetRegistry{path: filepath.Join(t.m.Config.DataDir, "telegram_widgets.json"), at: map[int64]int64{}, noq: map[int64]bool{}}
	if b, err := os.ReadFile(t.wr.path); err == nil {
		var f struct {
			At  map[string]int64 `json:"at"`
			NoQ map[string]bool  `json:"noq"`
		}
		if json.Unmarshal(b, &f) == nil {
			for k, v := range f.At {
				if id, err := strconv.ParseInt(k, 10, 64); err == nil {
					t.wr.at[id] = v
				}
			}
			for k, v := range f.NoQ {
				if id, err := strconv.ParseInt(k, 10, 64); err == nil && v {
					t.wr.noq[id] = true
				}
			}
		}
	}
}

func (t *Bot) widgetsSave() { // t.wmu held
	f := struct {
		At  map[string]int64 `json:"at"`
		NoQ map[string]bool  `json:"noq,omitempty"`
	}{map[string]int64{}, map[string]bool{}}
	for k, v := range t.wr.at {
		f.At[strconv.FormatInt(k, 10)] = v
		if t.wr.noq[k] {
			f.NoQ[strconv.FormatInt(k, 10)] = true
		}
	}
	b, _ := json.Marshal(f)
	tmp := t.wr.path + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, t.wr.path)
	}
}

func (t *Bot) widgetTrack(chat, msg int64, noQ bool) (old int64) {
	t.widgetsLoad()
	t.wmu.Lock()
	defer t.wmu.Unlock()
	old = t.wr.at[chat]
	t.wr.at[chat] = msg
	t.wr.noq[chat] = noQ
	for len(t.wr.at) > widgetMaxTrack { // forget somebody else's: the map is tiny, any entry will do
		for k := range t.wr.at {
			if k != chat {
				delete(t.wr.at, k)
				delete(t.wr.noq, k)
				break
			}
		}
	}
	t.wr.last = "" // push the first update soon
	t.widgetsSave()
	return old
}

func (t *Bot) widgetUntrack(chat, msg int64) {
	t.widgetsLoad()
	t.wmu.Lock()
	defer t.wmu.Unlock()
	if t.wr.at[chat] == msg {
		delete(t.wr.at, chat)
		delete(t.wr.noq, chat)
		t.widgetsSave()
	}
}

// widgetPushOne writes the state into one widget message.
func (t *Bot) widgetPushOne(chat, msg int64, data string) {
	err := t.call(context.Background(), t.token(), "editMessageWidgetData", map[string]any{"chat_id": chat, "message_id": msg, "chat_data": data}, nil, 15*time.Second)
	var te *tgError
	if errors.As(err, &te) && te.Code == 400 {
		d := strings.ToLower(te.Desc)
		if strings.Contains(d, "not modified") {
			return
		}
		if strings.Contains(d, "not found") || strings.Contains(d, "message_id_invalid") || strings.Contains(d, "can't be edited") {
			t.widgetUntrack(chat, msg) // deleted by the user
		}
	}
}

// RunWidgets keeps tracked dashboards fresh: on change, plus a heartbeat so the
// "updated at" time shows the bot is alive.
func (t *Bot) RunWidgets(ctx context.Context) {
	t.widgetsLoad()
	tick := time.NewTicker(widgetTick)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		s := t.m.Store.Settings()
		if !s.TelegramOn || s.TelegramToken == "" {
			continue
		}
		t.widgetsSync(s)
	}
}

func (t *Bot) widgetsSync(s store.Settings) {
	t.wmu.Lock()
	n := len(t.wr.at)
	t.wmu.Unlock()
	if n == 0 {
		return
	}
	plain, _, _ := t.widgetData(s, "", 0, false)
	t.wmu.Lock()
	if plain == t.wr.last && time.Since(t.wr.push) < widgetHeartbeat {
		t.wmu.Unlock()
		return
	}
	t.wr.last, t.wr.push = plain, time.Now()
	targets, noq := map[int64]int64{}, map[int64]bool{}
	for k, v := range t.wr.at {
		targets[k], noq[k] = v, t.wr.noq[k]
	}
	t.wmu.Unlock()
	now := time.Now().Unix()
	data, _, _ := t.widgetData(s, "", now, false)
	dataNQ, _, _ := t.widgetData(s, "", now, true)
	for chat, msg := range targets {
		if noq[chat] {
			t.widgetPushOne(chat, msg, dataNQ)
		} else {
			t.widgetPushOne(chat, msg, data)
		}
	}
}

// ------------------------------------------------------------ sending & requests

// widgetErrText turns Telegram's widget error codes into something readable.
func widgetErrText(err error) string {
	var te *tgError
	if errors.As(err, &te) {
		return te.Desc
	}
	return err.Error()
}

// cmdDashboard sends (or replaces) the dashboard widget of a chat. If Telegram
// refuses INPUT_MEDIA_WIDGET_NOT_ALLOWED, it is tried once more as a display-only
// widget (no allow_queries); if that fails too, the plain status is shown.
func (t *Bot) cmdDashboard(s store.Settings, chat int64) {
	send := func(noQ bool) (tgMessage, error) {
		data, live, rec := t.widgetData(s, "", time.Now().Unix(), noQ)
		var res tgMessage
		err := t.call(context.Background(), t.token(), "sendWidget", map[string]any{
			"chat_id": chat, "html": t.widgetHTML(s), "chat_data": data, "allow_queries": !noQ,
			"caption":      t.tr(s, "tg_w_caption", "live", strconv.Itoa(live), "rec", strconv.Itoa(rec)),
			"reply_markup": kbd{{{T: t.tr(s, "tgm_open_menu"), D: "+h"}}}.markup(),
		}, &res, 20*time.Second)
		return res, err
	}
	noQ := false
	res, err := send(false)
	var te *tgError
	if errors.As(err, &te) && te.Code == 400 && strings.Contains(te.Desc, "WIDGET_NOT_ALLOWED") {
		t.m.Log.Add(store.Channel{}, "system", "warn", "telegram: widget with requests refused, retrying display-only", te.Desc)
		noQ = true
		res, err = send(true)
	}
	if err != nil {
		t.m.Log.Add(store.Channel{}, "system", "warn", "telegram: sendWidget failed", err.Error())
		sc := t.homeScreen(s)
		sc.note = strings.TrimSpace(t.tr(s, "tg_w_unavail", "error", widgetErrText(err)) + "\n" + sc.note)
		_, _ = t.put(chat, 0, sc, false)
		return
	}
	if old := t.widgetTrack(chat, res.MessageID, noQ); old != 0 && old != res.MessageID {
		_ = t.call(context.Background(), t.token(), "deleteMessage", map[string]any{"chat_id": chat, "message_id": old}, nil, 10*time.Second)
	}
}

type tgWidgetQuery struct {
	ID        string `json:"id"`
	From      tgUser `json:"from"`
	Chat      tgChat `json:"chat"`
	MessageID int64  `json:"message_id"`
	Data      string `json:"data"`
}

// onWidgetQuery answers a tap in the widget (within Telegram's 15 s limit).
func (t *Bot) onWidgetQuery(s store.Settings, q *tgWidgetQuery) {
	answer := func(data string) {
		p := map[string]any{"widget_query_id": q.ID}
		if data != "" {
			p["data"] = data
		}
		_ = t.call(context.Background(), t.token(), "answerWidgetQuery", p, nil, 10*time.Second)
	}
	if q.Chat.Type != "private" || q.Chat.ID != q.From.ID || !t.allowed(s, q.From.ID) {
		answer("")
		return
	}
	s = t.as(s, q.From.ID)
	verb, arg, _ := strings.Cut(q.Data, ":")
	note := ""
	if verb == "clip" { // from the widget of moments, which shows only the note
		_, note = t.pressClip(s, q.From.ID, 0, "v:"+arg)
		answer(note)
		return
	}
	switch verb {
	case "r":
	case "rec", "stop", "chk":
		if !s.TelegramControl {
			note = t.tr(s, "tg_ro")
		} else {
			note = t.channelAction(s, verb, arg)
			time.Sleep(300 * time.Millisecond) // let the manager publish the new state
		}
	default:
		answer("")
		return
	}
	data, _, _ := t.widgetData(s, note, time.Now().Unix(), false)
	answer(data)
	if note != "" && q.MessageID != 0 { // the stored state too, so reopening the chat shows it
		plain, _, _ := t.widgetData(s, "", time.Now().Unix(), false)
		t.widgetPushOne(q.Chat.ID, q.MessageID, plain)
	}
}
