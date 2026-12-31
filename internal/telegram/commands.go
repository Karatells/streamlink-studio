package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"strconv"
	"strings"
	"time"

	"github.com/Karatells/streamlink-studio/internal/fsutil"
	"github.com/Karatells/streamlink-studio/internal/i18n"
	"github.com/Karatells/streamlink-studio/internal/store"
	"github.com/Karatells/streamlink-studio/internal/studio"
	"github.com/Karatells/streamlink-studio/internal/util"
)

var tgMenu = []string{"menu", "dashboard", "channels", "recordings", "trash", "jobs", "disk", "settings", "add", "stats", "log", "notifications", "health", "help"}

func esc(s string) string { return html.EscapeString(s) }

func (t *Bot) tr(s store.Settings, key string, kv ...string) string {
	vars := map[string]string{}
	for i := 0; i+1 < len(kv); i += 2 {
		vars[kv[i]] = kv[i+1]
	}
	return i18n.Default.Fill(s.TelegramLang, key, vars)
}

func tgTime(ts time.Time) string { return ts.Local().Format("02 Jan 15:04") }

func (t *Bot) allowed(s store.Settings, uid int64) bool {
	for _, u := range s.TelegramUsers {
		if u == uid {
			return true
		}
	}
	return false
}

func (t *Bot) handle(u tgUpdate) {
	s := t.m.Store.Settings()
	if !s.TelegramOn || s.TelegramToken == "" {
		return
	}
	if u.Message != nil {
		t.onMessage(s, u.Message)
	}
	if u.Callback != nil {
		t.onCallback(s, u.Callback)
	}
	if u.Widget != nil {
		t.onWidgetQuery(s, u.Widget)
	}
}

func splitCmd(text string) (cmd, arg string) {
	text = strings.TrimSpace(text)
	head, rest, _ := strings.Cut(text, " ")
	head = strings.TrimPrefix(head, "/")
	head, _, _ = strings.Cut(head, "@") // /status@MyBot
	return strings.ToLower(head), strings.TrimSpace(rest)
}

func (t *Bot) onMessage(s store.Settings, m *tgMessage) {
	if m.From == nil || m.Chat.Type != "private" || m.Chat.ID != m.From.ID {
		return // groups and channels are never served
	}
	uid := m.From.ID
	if !t.allowed(s, uid) {
		t.m.Log.Add(store.Channel{}, "system", "warn", fmt.Sprintf("telegram: access denied for user ID %d", uid), "")
		cmd, _ := splitCmd(m.Text)
		if cmd != "start" && cmd != "whoami" {
			return
		}
		t.mu.Lock()
		recent := time.Since(t.denied[uid]) < time.Minute
		if !recent {
			t.denied[uid] = time.Now()
		}
		t.mu.Unlock()
		if !recent {
			_, _ = t.put(uid, 0, text(t.tr(s, "tg_denied", "id", strconv.FormatInt(uid, 10)), nil), false)
		}
		return
	}
	s = t.as(s, uid)
	sc := screen{}
	if strings.HasPrefix(strings.TrimSpace(m.Text), "/") {
		cmd, arg := splitCmd(m.Text)
		sc = t.run(s, uid, cmd, arg)
	} else {
		sc = t.onText(s, uid, m.Text)
	}
	if !sc.empty() {
		_, _ = t.put(uid, 0, sc, false)
	}
}

func text(raw string, k kbd) screen { return screen{raw: raw, kbd: k} }

// run executes a command and returns the reply.
func (t *Bot) run(s store.Settings, chat int64, cmd, arg string) screen {
	switch cmd {
	case "start", "menu", "status":
		if cmd == "start" && t.appOn(s) { // the button could not be set before the first message
			_ = t.appButton(context.Background(), s, chat)
		}
		return t.homeScreen(s)
	case "help":
		return text(t.viewHelp(s))
	case "whoami":
		return text(t.tr(s, "tg_whoami", "id", strconv.FormatInt(chat, 10)), nil)
	case "dashboard", "widget":
		t.cmdDashboard(s, chat)
		return screen{}
	case "channels", "recording":
		return t.channelsScreen(s, 0)
	case "recordings":
		if arg == "" {
			return t.libraryScreen(s, chat, 0, "")
		}
		t.mu.Lock()
		t.found[chat] = arg
		t.mu.Unlock()
		return t.libraryScreen(s, chat, 0, filterFound)
	case "trash":
		return t.trashScreen(s, 0, "")
	case "stats":
		return text(t.viewStats(s))
	case "jobs":
		return t.jobsScreen(s)
	case "disk":
		return t.diskScreen(s)
	case "log":
		return text(t.viewLog(s, arg))
	case "notifications":
		return text(t.viewNotifications(s))
	case "health":
		return text(t.viewHealth(s))
	case "settings", "notify":
		return t.settingsScreen(s, chat)
	case "add":
		switch {
		case !s.TelegramControl:
			return text(t.tr(s, "tg_ro"), nil)
		case arg == "":
			return text(esc(t.tr(s, "tg_add_usage")), nil)
		}
		if sc := t.offer(s, chat, arg); sc.list != nil || len(sc.kbd) == 0 || !strings.HasPrefix(sc.kbd[0][0].D, "a:r:") {
			return sc // a bad link, or a channel that is there already
		}
		t.mu.Lock()
		key := hashRef(t.links[chat])
		t.mu.Unlock()
		return t.addLink(s, chat, "r", key)
	}
	return text(t.tr(s, "tg_unknown"), nil)
}

// ------------------------------------------------------------ buttons

// slow screens and those without a note stop the waiting mark of the button first.
var answerFirst = map[string]bool{"h": true, "c": true, "chl": true, "ch": true, "l": true, "rp": true, "f": true, "i": true, "b": true, "j": true, "dk": true, "st": true, "w": true, "r": true}

func (t *Bot) onCallback(s store.Settings, cb *tgCallback) {
	if cb.Message == nil || cb.Message.Chat.Type != "private" || cb.Message.Chat.ID != cb.From.ID {
		return
	}
	if !t.allowed(s, cb.From.ID) {
		t.answer(cb.ID, "")
		return
	}
	uid, msg := cb.From.ID, cb.Message.MessageID
	s = t.as(s, uid)
	data, fresh := strings.CutPrefix(cb.Data, "+")
	verb, _, _ := strings.Cut(data, ":")
	if answerFirst[verb] {
		t.answer(cb.ID, "")
	}
	var sc screen
	var note string
	if clipVerbs[verb] {
		if fresh {
			msg = 0
		}
		sc, note = t.pressClip(s, uid, msg, data)
	} else {
		sc, note = t.press(s, uid, data)
	}
	if !answerFirst[verb] {
		t.answer(cb.ID, note)
	}
	if sc.empty() {
		return
	}
	if !fresh && verb != "m" { // the menu stays above
		if _, err := t.put(uid, msg, sc, true); !errors.Is(err, errGone) {
			return
		}
	}
	_, _ = t.put(uid, 0, sc, true)
}

func (t *Bot) channelAction(s store.Settings, verb, id string) string {
	ch, ok := t.m.Store.Channel(id)
	if !ok {
		return t.tr(s, "tg_not_found")
	}
	name := store.StreamerName(ch)
	var err error
	switch verb {
	case "rec":
		if err = t.m.StartRecording(id); err == nil {
			t.m.Log.Add(ch, "system", "info", "recording started from Telegram", "")
			return t.tr(s, "tg_started", "name", name)
		}
	case "stop":
		if err = t.m.StopRecording(id); err == nil {
			return t.tr(s, "tg_stopped", "name", name)
		}
	case "chk":
		t.m.ForceCheck(id)
		return t.tr(s, "tg_checking", "name", name)
	}
	return t.tr(s, "tg_err", "error", err.Error())
}

// ------------------------------------------------------------ views

func (t *Bot) viewHelp(s store.Settings) (string, kbd) {
	var b strings.Builder
	b.WriteString("<b>Streamlink Studio</b>\n")
	for _, c := range tgMenu {
		if c == "help" {
			continue
		}
		fmt.Fprintf(&b, "/%s — %s\n", c, esc(t.tr(s, "tg_cmd_"+c)))
	}
	if !s.TelegramControl {
		b.WriteString("\n" + esc(t.tr(s, "tg_ro")))
	}
	return b.String(), nil
}

var healthIcon = map[string]string{"ok": "🟢", "warn": "🟡", "error": "🔴"}

type tgStats struct {
	Disk    *fsutil.DiskStat `json:"disk"`
	Library struct {
		Count, SavedCount, RecordingNow int
		Size, SavedSize                 int64
	} `json:"library"`
	Streamers []studio.GroupStat `json:"streamers"`
	Platforms []studio.GroupStat `json:"platforms"`
	Largest   []struct {
		Name, Streamer string
		Size           int64
	} `json:"largest"`
	DaysLeft float64 `json:"days_left"`
	WeekSize int64   `json:"week_size"`
	Days     []studio.DayStat
	System   struct {
		UptimeHost int64   `json:"uptime_host"`
		Load1      float64 `json:"load1"`
		CPUs       int     `json:"cpus"`
		MemTotal   uint64  `json:"mem_total"`
		MemAvail   uint64  `json:"mem_avail"`
		AppMem     uint64  `json:"app_mem"`
	} `json:"system"`
}

func (t *Bot) viewStats(s store.Settings) (string, kbd) {
	var st tgStats
	raw, _ := json.Marshal(t.m.Stats())
	_ = json.Unmarshal(raw, &st)
	var b strings.Builder
	line := func(key string, kv ...string) { b.WriteString(esc(t.tr(s, key, kv...)) + "\n") }
	b.WriteString("<b>📊 " + esc(t.tr(s, "tg_stats_title")) + "</b>\n\n")
	line("tg_stats_library", "count", strconv.Itoa(st.Library.Count), "size", util.FormatBytes(st.Library.Size))
	line("tg_stats_saved", "count", strconv.Itoa(st.Library.SavedCount), "size", util.FormatBytes(st.Library.SavedSize))
	line("tg_stats_week", "size", util.FormatBytes(st.WeekSize))
	if d := st.Disk; d != nil && d.Total > 0 {
		line("tg_stats_disk", "used", util.FormatBytes(int64(d.Used)), "total", util.FormatBytes(int64(d.Total)), "free", util.FormatBytes(int64(d.Free)))
		switch {
		case st.DaysLeft <= 0:
		case st.DaysLeft > 365:
			line("st_days_left_many")
		default:
			line("st_days_left", "days", fmt.Sprintf("%.0f", st.DaysLeft))
		}
	}
	list := func(titleKey string, gs []studio.GroupStat, n int) {
		if len(gs) == 0 {
			return
		}
		b.WriteString("\n<b>" + esc(t.tr(s, titleKey)) + "</b>\n")
		for i, g := range gs {
			if i >= n {
				break
			}
			fmt.Fprintf(&b, "• %s — %s (%d)\n", esc(g.Name), esc(util.FormatBytes(g.Size)), g.Count)
		}
	}
	list("st_by_streamer", st.Streamers, 5)
	list("st_by_platform", st.Platforms, 4)
	if len(st.Largest) > 0 {
		b.WriteString("\n<b>" + esc(t.tr(s, "st_largest")) + "</b>\n")
		for i, r := range st.Largest {
			if i >= 3 {
				break
			}
			fmt.Fprintf(&b, "• %s — %s\n", esc(r.Name), esc(util.FormatBytes(r.Size)))
		}
	}
	cnt := t.m.Counters
	b.WriteString("\n<b>" + esc(t.tr(s, "tg_stats_session")) + "</b>\n")
	line("tg_stats_recs", "started", strconv.Itoa(int(cnt.Sum("streamlink_studio_recordings_started_total", ""))),
		"ok", strconv.Itoa(int(cnt.Sum("streamlink_studio_recordings_finished_total", `"ok"`)+cnt.Sum("streamlink_studio_recordings_finished_total", `"stopped"`))),
		"failed", strconv.Itoa(int(cnt.Sum("streamlink_studio_recordings_finished_total", `"failed"`))))
	line("tg_stats_checks", "total", strconv.Itoa(int(cnt.Sum("streamlink_studio_checks_total", ""))), "errors", strconv.Itoa(int(cnt.Sum("streamlink_studio_checks_total", `"error"`)+cnt.Sum("streamlink_studio_checks_total", `"auth_error"`))))
	line("tg_stats_jobs", "done", strconv.Itoa(int(cnt.Sum("streamlink_studio_jobs_total", `"done"`))), "failed", strconv.Itoa(int(cnt.Sum("streamlink_studio_jobs_total", `"error"`))))
	if st.System.MemTotal > 0 {
		b.WriteString("\n<b>" + esc(t.tr(s, "st_system")) + "</b>\n")
		line("tg_stats_server", "load", fmt.Sprintf("%.2f", st.System.Load1), "cpus", strconv.Itoa(st.System.CPUs),
			"mem", util.FormatBytes(int64(st.System.MemTotal-st.System.MemAvail)), "memtotal", util.FormatBytes(int64(st.System.MemTotal)), "app", util.FormatBytes(int64(st.System.AppMem)))
	}
	return b.String(), kbd{{{T: t.tr(s, "tg_btn_refresh"), D: "r:stats"}, {T: t.tr(s, "tgm_home"), D: "h"}}}
}

func (t *Bot) viewLog(s store.Settings, arg string) (string, kbd) {
	level := "warn"
	if strings.EqualFold(arg, "all") {
		level = "info"
	}
	items := t.m.Log.List("", level, 10)
	if len(items) == 0 {
		return t.tr(s, "tg_log_none"), nil
	}
	var b strings.Builder
	b.WriteString("<b>🧾 " + esc(t.tr(s, "tg_log_title")) + "</b>\n")
	for _, e := range items {
		who := e.Channel
		if who == "" {
			who = t.tr(s, "log_system")
		}
		rep := ""
		if e.Count > 1 {
			rep = fmt.Sprintf(" ×%d", e.Count)
		}
		fmt.Fprintf(&b, "%s %s <b>%s</b>%s\n    %s\n", map[string]string{"info": "ℹ️", "warn": "⚠️", "error": "❌"}[e.Level], esc(tgTime(e.Last)), esc(who), rep, esc(e.Msg))
	}
	return b.String(), kbd{{{T: t.tr(s, "tg_btn_refresh"), D: "r:log"}, {T: t.tr(s, "tgm_home"), D: "h"}}}
}

func (t *Bot) viewNotifications(s store.Settings) (string, kbd) {
	items, _ := t.m.Notes.List()
	if len(items) == 0 {
		return t.tr(s, "tg_notif_none"), nil
	}
	var b strings.Builder
	b.WriteString("<b>🔔 " + esc(t.tr(s, "tg_notif_title")) + "</b>\n")
	for i, n := range items {
		if i >= 10 {
			break
		}
		_, msg := n.Text(s.TelegramLang)
		fmt.Fprintf(&b, "%s %s\n    %s\n", notifEmoji[n.Type], esc(tgTime(n.Time)), esc(msg))
	}
	return b.String(), kbd{{{T: t.tr(s, "tg_btn_refresh"), D: "r:notifications"}, {T: t.tr(s, "tgm_home"), D: "h"}}}
}

func (t *Bot) viewHealth(s store.Settings) (string, kbd) {
	h := t.m.Health()
	var b strings.Builder
	fmt.Fprintf(&b, "%s <b>%s</b>\n", healthIcon[h.Status], esc(t.tr(s, "hc_overall_"+h.Status)))
	for _, c := range h.Checks {
		label := t.tr(s, "hc_"+c.ID)
		if label == "hc_"+c.ID {
			label = c.ID
		}
		fmt.Fprintf(&b, "%s %s", healthIcon[c.Status], esc(label))
		if c.Detail != "" {
			fmt.Fprintf(&b, " — <i>%s</i>", esc(c.Detail))
		}
		b.WriteString("\n")
	}
	return b.String(), kbd{{{T: t.tr(s, "tg_btn_refresh"), D: "r:health"}, {T: t.tr(s, "tgm_home"), D: "h"}}}
}
