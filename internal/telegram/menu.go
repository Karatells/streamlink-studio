package telegram

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Karatells/streamlink-studio/internal/chat"
	"github.com/Karatells/streamlink-studio/internal/fsutil"
	"github.com/Karatells/streamlink-studio/internal/i18n"
	"github.com/Karatells/streamlink-studio/internal/notify"
	"github.com/Karatells/streamlink-studio/internal/store"
	"github.com/Karatells/streamlink-studio/internal/studio"
	"github.com/Karatells/streamlink-studio/internal/version"
)

// The menu: every section is a screen in the same message. Buttons carry all
// they need, so they keep working after a restart of the panel. Videos are named
// by a hash of their ref, because a button holds 64 bytes at most.

const (
	pageVideos   = 4
	pageChannels = 10
	pageTrash    = 6
	inCard       = "-" // the screen of a video stands alone, not in the library

	filterFound = "s" // what the person searched for
	filterBig   = "b" // the largest first
)

var platformNames = map[string]string{"twitch": "Twitch", "youtube": "YouTube", "kick": "Kick", "patreon": "Patreon", "niconico": "Niconico"}

func platform(p string) string { return orText(platformNames[p], p) }

func orText(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func hashRef(ref string) string {
	h := sha1.Sum([]byte(ref))
	return hex.EncodeToString(h[:8])
}

func (t *Bot) size(s store.Settings, n int64) string {
	keys, v, i := []string{"u_b", "u_kb", "u_mb", "u_gb", "u_tb"}, float64(n), 0
	for v >= 1024 && i < len(keys)-1 {
		v, i = v/1024, i+1
	}
	num := strconv.FormatFloat(v, 'f', 1, 64)
	if v >= 100 || i == 0 {
		num = strconv.FormatFloat(v, 'f', 0, 64)
	}
	num = strings.TrimSuffix(num, ".0")
	if s.TelegramLang != "en" {
		num = strings.Replace(num, ".", ",", 1)
	}
	return num + " " + t.tr(s, keys[i])
}

func clock(d time.Duration) string {
	n := int(d.Seconds())
	return fmt.Sprintf("%d:%02d:%02d", n/3600, n/60%60, n%60)
}

func num(n int) string { return strconv.Itoa(n) }

func clip(s string, n int) string { return clipRunes(strings.Join(strings.Fields(s), " "), n) }

// ------------------------------------------------------------ videos

func (t *Bot) videos() []studio.LibItem {
	return slices.DeleteFunc(t.m.Library(), func(it studio.LibItem) bool { return !it.Media })
}

func (t *Bot) itemByRef(ref string) (studio.LibItem, bool) {
	for _, it := range t.videos() {
		if it.Ref == ref {
			return it, true
		}
	}
	return studio.LibItem{}, false
}

func (t *Bot) itemByHash(h string) (studio.LibItem, bool) {
	for _, it := range t.videos() {
		if hashRef(it.Ref) == h {
			return it, true
		}
	}
	return studio.LibItem{}, false
}

func itemName(it studio.LibItem) string { return orText(it.Title, stem(it.Name)) }

// frames returns pictures of the videos. Those that take too long are left out.
func (t *Bot) frames(items []studio.LibItem) []string {
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	got := make([]string, len(items))
	done := make(chan struct{})
	for i, it := range items {
		go func() {
			if p, err := t.m.Frame(ctx, it.Ref); err == nil {
				got[i] = p
			}
			done <- struct{}{}
		}()
	}
	for range items {
		<-done
	}
	return slices.DeleteFunc(got, func(p string) bool { return p == "" })
}

func (t *Bot) search(chat int64) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.found[chat]
}

func (t *Bot) libraryScreen(s store.Settings, chat int64, page int, filter string) screen {
	items := t.videos()
	sort.SliceStable(items, func(i, j int) bool { return items[i].Started.After(items[j].Started) })
	title := t.tr(s, "tgm_lib")
	keep := func(f func(studio.LibItem) bool) {
		items = slices.DeleteFunc(items, func(it studio.LibItem) bool { return !f(it) })
	}
	switch filter {
	case "":
	case filterBig:
		sort.SliceStable(items, func(i, j int) bool { return items[i].Size > items[j].Size })
		title = t.tr(s, "tgm_lib_big")
	case filterFound:
		q := strings.ToLower(t.search(chat))
		title = t.tr(s, "tgm_lib_found", "text", clip(t.search(chat), 40))
		keep(func(it studio.LibItem) bool {
			return strings.Contains(strings.ToLower(it.Title+"\n"+it.Name+"\n"+it.Streamer+"\n"+it.Started.Local().Format("2006-01-02 02.01.2006")), q)
		})
	default:
		ch, _ := t.m.Store.Channel(filter)
		name := store.StreamerName(ch)
		title = t.tr(s, "tgm_lib_of", "name", name)
		keep(func(it studio.LibItem) bool { return it.Streamer == name })
	}
	sc := screen{title: title, icon: "🎞"}
	if len(items) == 0 {
		sc.sub = t.tr(s, "tgm_lib_none")
		if filter == filterFound {
			sc.sub = t.tr(s, "tgm_lib_nothing")
		}
		sc.kbd = kbd{{{T: t.tr(s, "tgm_find"), D: "f"}, {T: t.tr(s, "tgm_trash"), D: "b:0"}}, {{T: t.tr(s, "tgm_home"), D: "h"}}}
		return sc
	}
	var total int64
	for _, it := range items {
		total += it.Size
	}
	count := len(items)
	pages := (count + pageVideos - 1) / pageVideos
	page = max(0, min(page, pages-1))
	items = items[page*pageVideos : min(len(items), (page+1)*pageVideos)]
	sc.sub = t.tr(s, "tgm_lib_sub", "count", num(count), "size", t.size(s, total))
	if pages > 1 {
		sc.sub += " " + t.tr(s, "tgm_page", "page", num(page+1), "pages", num(pages))
	}
	sc.pics = t.frames(items)
	for _, it := range items {
		v := t.size(s, it.Size)
		if it.Recording {
			v = t.tr(s, "tgm_st_recording")
		}
		sc.list = append(sc.list, item{clip(itemName(it), 40), "i:" + hashRef(it.Ref) + ":" + num(page) + "." + filter, clip(it.Streamer, 20) + ", " + v})
	}
	prev, next := "tgm_newer", "tgm_older"
	if filter == filterBig {
		prev, next = "tgm_prev", "tgm_next"
	}
	sc.kbd = t.pager(s, page, pages, "l:%d:"+filter, prev, next)
	last := []tgBtn{{T: t.tr(s, "tgm_home"), D: "h"}}
	if filter != "" {
		last = append([]tgBtn{{T: t.tr(s, "tgm_lib_all"), D: "l:0:"}}, last...)
	}
	sc.kbd = append(sc.kbd, []tgBtn{{T: t.tr(s, "tgm_find"), D: "f"}, {T: t.tr(s, "tgm_trash"), D: "b:0"}}, last)
	return sc
}

// pager is the row that turns the pages, if there are any to turn.
func (t *Bot) pager(s store.Settings, page, pages int, data, prev, next string) kbd {
	var nav []tgBtn
	if page > 0 {
		nav = append(nav, tgBtn{T: t.tr(s, prev), D: fmt.Sprintf(data, page-1)})
	}
	if page < pages-1 {
		nav = append(nav, tgBtn{T: t.tr(s, next), D: fmt.Sprintf(data, page+1)})
	}
	if nav == nil {
		return nil
	}
	return kbd{nav}
}

// itemScreen is a video. ctx is "page.filter" of the library or inCard.
func (t *Bot) itemScreen(s store.Settings, it studio.LibItem, ctx, note string) screen {
	sc := screen{title: clip(itemName(it), 120), icon: "🎞", note: note, pics: t.frames([]studio.LibItem{it})}
	sc.sub = it.Streamer
	if it.Platform != "" {
		sc.sub = strings.TrimPrefix(sc.sub+", "+platform(it.Platform), ", ")
	}
	if ctx == inCard && it.Streamer != "" {
		sc.title, sc.sub = t.tr(s, "tgm_card_done", "name", it.Streamer), clip(it.Title, 200)
	}
	sc.rows = append(sc.rows, row{k: t.tr(s, "tgm_started"), v: it.Started.Local().Format("02.01.2006 15:04"), at: it.Started, f: "dt"})
	path, err := t.m.RefPath(it.Ref)
	var dur float64
	if err == nil && !it.Recording {
		if dur = t.m.ProbeDuration(path); dur > 0 {
			sc.rows = append(sc.rows, row{k: t.tr(s, "tgm_length"), v: clock(time.Duration(dur * float64(time.Second)))})
		}
	}
	sc.rows = append(sc.rows, row{k: t.tr(s, "tgm_size"), v: t.size(s, it.Size)})
	if it.Quality != "" {
		sc.rows = append(sc.rows, row{k: t.tr(s, "tgm_quality"), v: t.quality(s, it.Quality)})
	}
	if err == nil && slices.Contains(it.Chat, "jsonl") {
		if msgs, err := chat.ReadJSONL(filepath.Join(filepath.Dir(path), chat.Name(chat.Stem(it.Name), "jsonl"))); err == nil && len(msgs) > 0 {
			sc.rows = append(sc.rows, row{k: t.tr(s, "tgm_chat"), v: num(len(msgs))})
			for _, m := range chat.Detect(msgs, dur, 5, "") {
				sc.lines = append(sc.lines, strings.TrimSpace(clock(time.Duration(m.Start)*time.Second)+"  "+strings.Join(m.Top, " ")))
			}
			sc.fold = t.tr(s, "tgm_moments")
		}
	}
	switch {
	case it.Kept:
		sc.rows = append(sc.rows, row{k: t.tr(s, "tgm_folder"), v: orText(it.Folder, t.tr(s, "tgm_kept"))})
	case it.Expires != nil:
		sc.rows = append(sc.rows, row{k: t.tr(s, "tgm_expires"), v: t.inDays(s, time.Until(*it.Expires))})
	}
	h := hashRef(it.Ref) + ":" + ctx
	switch {
	case it.Recording:
		sc.note = orText(note, t.tr(s, "tg_file_busy"))
	case s.TelegramControl:
		k := tgBtn{T: t.tr(s, "tgm_keep"), D: "k:" + h, S: "primary"}
		if it.Kept {
			k = tgBtn{T: t.tr(s, "tgm_unkeep"), D: "u:" + h}
		}
		sc.kbd = append(sc.kbd, []tgBtn{k, {T: t.tr(s, "tgm_to_trash"), D: "t:" + h}}, []tgBtn{{T: t.tr(s, "tgm_clip"), D: "m:" + hashRef(it.Ref)}})
	}
	if !it.Recording && it.Size <= t.videoLimit() {
		b := tgBtn{T: t.tr(s, "tgm_send"), D: "vd:" + hashRef(it.Ref)}
		if n := len(sc.kbd); n > 0 {
			sc.kbd[n-1] = append(sc.kbd[n-1], b)
		} else {
			sc.kbd = kbd{{b}}
		}
	}
	if u := t.appVideo(s, it.Ref); u != "" {
		sc.kbd = append(kbd{{{T: t.tr(s, "tgm_app_watch"), W: u}}}, sc.kbd...)
	}
	return t.back(s, sc, ctx)
}

// back adds the way to the library to a screen that was opened from it.
func (t *Bot) back(s store.Settings, sc screen, ctx string) screen {
	if page, filter, ok := strings.Cut(ctx, "."); ok {
		sc.kbd = append(sc.kbd, []tgBtn{{T: t.tr(s, "tgm_back_lib"), D: "l:" + page + ":" + filter}})
	}
	return sc
}

func (t *Bot) quality(s store.Settings, q string) string {
	switch q {
	case "", "best":
		return t.tr(s, "q_best")
	case "audio_only":
		return t.tr(s, "q_audio")
	}
	return q
}

func (t *Bot) inDays(s store.Settings, d time.Duration) string {
	n := int(math.Ceil(d.Hours() / 24))
	if n <= 0 {
		return t.tr(s, "tgm_soon")
	}
	return t.tr(s, "tgm_in_days", "days", num(n))
}

// ------------------------------------------------------------ trash

func (t *Bot) trashScreen(s store.Settings, page int, note string) screen {
	items := t.m.Trash()
	sc := screen{title: t.tr(s, "tgm_trash"), icon: "🗑", note: note}
	lib := []tgBtn{{T: t.tr(s, "tgm_back_lib"), D: "l:0:"}}
	if len(items) == 0 {
		sc.sub, sc.kbd = t.tr(s, "trash_none"), kbd{lib}
		return sc
	}
	var total int64
	for _, it := range items {
		total += it.Size
	}
	pages := (len(items) + pageTrash - 1) / pageTrash
	page = max(0, min(page, pages-1))
	sc.sub = t.tr(s, "tgm_lib_sub", "count", num(len(items)), "size", t.size(s, total))
	if pages > 1 {
		sc.sub += " " + t.tr(s, "tgm_page", "page", num(page+1), "pages", num(pages))
	}
	for _, it := range items[page*pageTrash : min(len(items), (page+1)*pageTrash)] {
		sc.list = append(sc.list, item{clip(orText(it.Title, stem(it.Name)), 40), "bi:" + it.ID, t.inDays(s, t.trashLeft(s, it))})
	}
	sc.kbd = t.pager(s, page, pages, "b:%d", "tgm_prev", "tgm_next")
	if s.TelegramControl {
		sc.kbd = append(sc.kbd, []tgBtn{{T: t.tr(s, "trash_empty"), D: "bq", S: "danger"}})
	}
	sc.kbd = append(sc.kbd, lib)
	return sc
}

func (t *Bot) trashLeft(s store.Settings, it studio.TrashItem) time.Duration {
	return time.Until(it.Deleted.AddDate(0, 0, studio.TrashDays(s)))
}

func (t *Bot) trashItem(s store.Settings, id, ctx string) (screen, bool) {
	for _, it := range t.m.Trash() {
		if it.ID != id {
			continue
		}
		sc := screen{title: clip(orText(it.Title, stem(it.Name)), 120), icon: "🗑", sub: t.tr(s, "tgm_in_trash"), rows: []row{
			{k: t.tr(s, "tgm_streamer"), v: orText(it.Streamer, "—")},
			{k: t.tr(s, "tgm_size"), v: t.size(s, it.Size)},
			{k: t.tr(s, "tgm_expires"), v: t.inDays(s, t.trashLeft(s, it))}}}
		if s.TelegramControl {
			sc.kbd = kbd{{{T: t.tr(s, "trash_back"), D: "rt:" + id + ":" + ctx, S: "primary"}}}
		}
		if ctx != inCard {
			sc.kbd = append(sc.kbd, []tgBtn{{T: t.tr(s, "tgm_trash"), D: "b:0"}, {T: t.tr(s, "tgm_back_lib"), D: "l:0:"}})
		}
		return sc, true
	}
	return screen{}, false
}

// ------------------------------------------------------------ sections

func (t *Bot) homeScreen(s store.Settings) screen {
	chs := t.m.Store.Channels()
	live, rec := 0, 0
	for _, ch := range chs {
		switch t.m.View(ch).Status {
		case studio.StatusRecording:
			live, rec = live+1, rec+1
		case studio.StatusLive:
			live++
		}
	}
	var size int64
	vs := t.videos()
	for _, it := range vs {
		size += it.Size
	}
	run, wait := t.jobCount()
	sc := screen{title: "Streamlink Studio", icon: "📺", sub: t.tr(s, "tgm_home_sub", "live", num(live), "rec", num(rec)), rows: []row{
		{k: t.tr(s, "tg_channels_title"), v: num(len(chs))},
		{k: t.tr(s, "tgm_lib"), v: num(len(vs)) + ", " + t.size(s, size)}}}
	if run+wait > 0 {
		sc.rows = append(sc.rows, row{k: t.tr(s, "tgm_jobs"), v: num(run + wait)})
	}
	if d := fsutil.Disk(t.m.Config.RecDir); d != nil {
		sc.rows = append(sc.rows, row{k: t.tr(s, "tgm_free"), v: t.size(s, int64(d.Free))})
	}
	sc.rows = append(sc.rows, row{k: t.tr(s, "tgm_version"), v: version.Version})
	b := func(key, d string) tgBtn { return tgBtn{T: t.tr(s, key), D: d} }
	sc.kbd = kbd{{b("tg_channels_title", "c:0"), b("tgm_lib", "l:0:")}, {b("tgm_jobs", "j"), b("tgm_disk", "dk")}, {b("tgm_panel", "w"), b("tgm_settings", "st")}}
	if u := t.app(s, ""); u != "" {
		sc.kbd = append(kbd{{{T: t.tr(s, "tgm_app"), W: u, S: "primary"}}}, sc.kbd...)
	}
	var notes []string
	if h := t.m.Health(); h.Status != "ok" {
		notes = append(notes, t.tr(s, "hc_overall_"+h.Status))
		sc.kbd = append(sc.kbd, []tgBtn{b("tgm_health", "r:health")})
	}
	if t.upd != nil && t.upd.Available() {
		notes = append(notes, t.tr(s, "tgm_update"))
	}
	sc.note = strings.Join(notes, "\n")
	return sc
}

func (t *Bot) jobCount() (run, wait int) {
	for _, j := range t.m.Jobs() {
		switch j.Status {
		case "running":
			run++
		case "queued":
			wait++
		}
	}
	return
}

func (t *Bot) channelsScreen(s store.Settings, page int) screen {
	type line struct {
		v    studio.ChannelView
		rank int
	}
	rank := map[string]int{studio.StatusRecording: 0, studio.StatusLive: 1, studio.StatusAuthError: 2, studio.StatusError: 2}
	var all []line
	for _, ch := range t.m.Store.Channels() {
		v := t.m.View(ch)
		r, ok := rank[v.Status]
		if !ok {
			r = 3
		}
		all = append(all, line{v, r})
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].rank < all[j].rank })
	sc := screen{title: t.tr(s, "tg_channels_title"), icon: "📡", sub: t.tr(s, "tgm_add_hint")}
	if len(all) == 0 {
		sc.sub = t.tr(s, "tgm_no_channels")
	}
	pages := max(1, (len(all)+pageChannels-1)/pageChannels)
	page = max(0, min(page, pages-1))
	for _, l := range all[min(len(all), page*pageChannels):min(len(all), (page+1)*pageChannels)] {
		sc.list = append(sc.list, item{clip(l.v.DisplayName, 30), "ch:" + l.v.ID, t.tr(s, "tgm_st_"+l.v.Status)})
	}
	sc.kbd = t.pager(s, page, pages, "c:%d", "tgm_prev", "tgm_next")
	sc.kbd = append(sc.kbd, []tgBtn{{T: t.tr(s, "tg_btn_refresh"), D: "c:" + num(page)}, {T: t.tr(s, "tgm_home"), D: "h"}})
	return sc
}

func (t *Bot) channelScreen(s store.Settings, id, note string) screen {
	ch, ok := t.m.Store.Channel(id)
	if !ok {
		return screen{title: t.tr(s, "tg_not_found"), icon: "📡", kbd: kbd{{{T: t.tr(s, "tgm_back_ch"), D: "c:0"}}}}
	}
	v := t.m.View(ch)
	sc := screen{title: v.DisplayName, icon: "📡", sub: platform(v.Plugin) + ", " + t.tr(s, "tgm_st_"+v.Status), note: note}
	if v.Title != "" {
		sc.rows = append(sc.rows, row{k: t.tr(s, "tgm_stream"), v: clip(v.Title, 120)})
	}
	if v.RecordingSince != nil {
		sc.rows = append(sc.rows, row{k: t.tr(s, "tgm_lasts"), v: clock(time.Since(*v.RecordingSince))}, row{k: t.tr(s, "tgm_size"), v: t.size(s, v.RecordingSize)})
	}
	q := orText(v.RecordingQuality, t.m.EffectiveQuality(ch))
	sc.rows = append(sc.rows, row{k: t.tr(s, "tgm_quality"), v: t.quality(s, q)}, row{k: t.tr(s, "auto_rec"), v: t.onOff(s, v.AutoRecord)})
	count, size := 0, int64(0)
	for _, it := range t.videos() {
		if it.Streamer == v.DisplayName {
			count, size = count+1, size+it.Size
		}
	}
	if count > 0 {
		sc.rows = append(sc.rows, row{k: t.tr(s, "tgm_lib"), v: num(count) + ", " + t.size(s, size)})
	}
	if v.LastCheck != nil && v.Status != studio.StatusRecording {
		sc.rows = append(sc.rows, row{k: t.tr(s, "tgm_checked"), v: v.LastCheck.Local().Format("15:04"), at: *v.LastCheck, f: "t"})
	}
	if v.Error != "" {
		sc.fold, sc.lines = t.tr(s, "tgm_error"), []string{clip(v.Error, 500)}
	}
	if s.TelegramControl {
		first := []tgBtn{}
		switch v.Status {
		case studio.StatusRecording:
			first = append(first, tgBtn{T: t.tr(s, "tgm_stop"), D: "stop:" + id, S: "danger"})
		case studio.StatusLive:
			first = append(first, tgBtn{T: t.tr(s, "tgm_record"), D: "rec:" + id, S: "success"})
		default:
			first = append(first, tgBtn{T: t.tr(s, "tgm_check"), D: "chk:" + id})
		}
		sc.kbd = append(sc.kbd, first, []tgBtn{{T: t.tr(s, "tgm_auto_"+map[bool]string{true: "off", false: "on"}[v.AutoRecord]), D: "ar:" + id + ":" + map[bool]string{true: "0", false: "1"}[v.AutoRecord]}})
	}
	var more []tgBtn
	if count > 0 {
		more = append(more, tgBtn{T: t.tr(s, "tgm_ch_videos"), D: "l:0:" + id})
	}
	if strings.HasPrefix(ch.URL, "http") {
		more = append(more, tgBtn{T: t.tr(s, "tgm_open"), U: ch.URL})
	}
	if len(more) > 0 {
		sc.kbd = append(sc.kbd, more)
	}
	sc.kbd = append(sc.kbd, []tgBtn{{T: t.tr(s, "tg_btn_refresh"), D: "ch:" + id}, {T: t.tr(s, "tgm_back_ch"), D: "c:0"}})
	return sc
}

func (t *Bot) onOff(s store.Settings, on bool) string {
	return t.tr(s, map[bool]string{true: "tgm_on", false: "tgm_off"}[on])
}

func (t *Bot) jobsScreen(s store.Settings) screen {
	run, wait := t.jobCount()
	sc := screen{title: t.tr(s, "tgm_jobs"), icon: "⚙️", sub: t.tr(s, "tgm_jobs_sub", "running", num(run), "queued", num(wait)),
		kbd: kbd{{{T: t.tr(s, "tg_btn_refresh"), D: "j"}, {T: t.tr(s, "tgm_home"), D: "h"}}}}
	for i, j := range t.m.Jobs() {
		if i >= 8 {
			break
		}
		v := t.tr(s, "tgm_job_"+j.Status)
		if j.Status == "running" && j.Progress >= 0 {
			v = fmt.Sprintf("%.0f%%", j.Progress*100)
		}
		sc.rows = append(sc.rows, row{k: t.tr(s, "job_"+j.Type) + ": " + clip(filepath.Base(j.Input), 40), v: v})
	}
	if len(sc.rows) == 0 {
		sc.sub = t.tr(s, "tg_jobs_none")
	}
	return sc
}

func (t *Bot) diskScreen(s store.Settings) screen {
	var st tgStats
	raw, _ := json.Marshal(t.m.Stats())
	_ = json.Unmarshal(raw, &st)
	sc := screen{title: t.tr(s, "tgm_disk"), icon: "💾", kbd: kbd{
		{{T: t.tr(s, "tgm_lib_big"), D: "l:0:" + filterBig}, {T: t.tr(s, "tgm_trash"), D: "b:0"}}, {{T: t.tr(s, "tgm_home"), D: "h"}}}}
	if d := st.Disk; d != nil && d.Total > 0 {
		sc.sub = t.tr(s, "tgm_disk_sub", "free", t.size(s, int64(d.Free)), "total", t.size(s, int64(d.Total)))
		if st.DaysLeft > 365 {
			sc.sub += "\n" + t.tr(s, "tgm_disk_long")
		} else if st.DaysLeft > 0 {
			sc.sub += "\n" + t.tr(s, "tgm_disk_days", "days", fmt.Sprintf("%.0f", st.DaysLeft))
		}
	}
	by := map[string]int64{}
	for _, it := range t.videos() {
		by[orText(it.Streamer, "—")] += it.Size
	}
	names := make([]string, 0, len(by))
	for n := range by {
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool {
		return by[names[i]] > by[names[j]] || by[names[i]] == by[names[j]] && names[i] < names[j]
	})
	var rest int64
	for i, n := range names {
		if i < 6 {
			sc.rows = append(sc.rows, row{k: clip(n, 30), v: t.size(s, by[n])})
		} else {
			rest += by[n]
		}
	}
	if rest > 0 {
		sc.rows = append(sc.rows, row{k: t.tr(s, "tgm_others"), v: t.size(s, rest)})
	}
	return sc
}

var languages = []string{"en", "uk", "ru"}

var languageNames = map[string]string{"en": "English", "uk": "Українська", "ru": "Русский"}

func (t *Bot) settingsScreen(s store.Settings, uid int64) screen {
	p := t.who.get(uid)
	quiet := t.tr(s, "tgm_quiet_off")
	if a, b, ok := strings.Cut(p.Quiet, "-"); ok {
		quiet = t.tr(s, "tgm_quiet", "from", a+":00", "to", b+":00")
	}
	sc := screen{title: t.tr(s, "tgm_settings"), icon: "🔧", sub: t.tr(s, "tgm_set_sub"), note: t.tr(s, "tgm_quiet_note", "time", time.Now().Format("15:04"))}
	for i := range noteGroups {
		g := &noteGroups[i]
		v := t.tr(s, "tgm_mode_"+t.mode(s, uid, g))
		if !slices.ContainsFunc(g.types, func(ty string) bool { return tgTypeOn(s, ty) }) {
			v = t.tr(s, "tgm_mode_panel")
		}
		sc.list = append(sc.list, item{t.tr(s, "tgm_n_"+g.id), "sm:" + g.id, v})
	}
	sc.kbd = kbd{{{T: quiet, D: "sq"}}, {{T: t.tr(s, "tgm_lang", "lang", orText(languageNames[s.TelegramLang], s.TelegramLang)), D: "sl"}, {T: t.tr(s, "tgm_home"), D: "h"}}}
	return sc
}

// ------------------------------------------------------------ cards and alerts

func (t *Bot) cardScreen(s store.Settings, id string, c *card) screen {
	sc := screen{title: t.tr(s, "tgm_card_"+c.State, "name", c.Name), sub: clip(c.Title, 200),
		icon: map[string]string{cardLive: "🟢", cardRec: "🔴", cardWork: "⚙️", cardOver: "⏹"}[c.State]}
	open := func(b ...tgBtn) {
		if c.URL != "" {
			b = append(b, tgBtn{T: t.tr(s, "tgm_open"), U: c.URL})
		}
		if len(b) > 0 {
			sc.kbd = kbd{b}
		}
	}
	if c.Pic != "" && fsutil.Exists(c.Pic) {
		sc.pics = []string{c.Pic}
	}
	began := row{k: t.tr(s, "tgm_started"), v: c.Began.Local().Format("15:04"), at: c.Began, f: "t"}
	switch c.State {
	case cardLive:
		sc.rows = []row{{k: t.tr(s, "tgm_platform"), v: platform(c.Platform)}, began}
		switch {
		case c.Auto:
			sc.note = t.tr(s, "tgm_card_auto")
			open()
		case s.TelegramControl:
			open(tgBtn{T: t.tr(s, "tgm_record"), D: "cr:" + id, S: "success"})
		default:
			open()
		}
	case cardRec:
		ch, _ := t.m.Store.Channel(id)
		v := t.m.View(ch)
		since, size := c.Began, c.Size // it may have ended a moment ago
		if v.RecordingSince != nil {
			since, size = *v.RecordingSince, v.RecordingSize
		}
		sc.rows = []row{{k: t.tr(s, "tgm_lasts"), v: clock(time.Since(since))}, {k: t.tr(s, "tgm_size"), v: t.size(s, size)},
			{k: t.tr(s, "tgm_quality"), v: t.quality(s, v.RecordingQuality)}}
		if d := fsutil.Disk(t.m.Config.RecDir); d != nil {
			sc.rows = append(sc.rows, row{k: t.tr(s, "tgm_free"), v: t.size(s, int64(d.Free))})
		}
		sc.fold, sc.lines = t.tr(s, "tgm_details"), []string{t.tr(s, "tgm_file", "name", c.File)}
		if v.ChatMessages != nil {
			sc.lines = append(sc.lines, t.tr(s, "tgm_chat_saved", "n", strconv.FormatInt(*v.ChatMessages, 10)))
		}
		if s.TelegramControl {
			open(tgBtn{T: t.tr(s, "tgm_stop"), D: "cs:" + id, S: "danger"})
		} else {
			open()
		}
		if u := t.appVideo(s, c.File); u != "" && c.File != "" {
			sc.kbd = append(sc.kbd, []tgBtn{{T: t.tr(s, "tgm_app_watch"), W: u}})
		}
	case cardOver:
		sc.rows = []row{{k: t.tr(s, "tgm_platform"), v: platform(c.Platform)}, began}
	}
	return sc
}

// alert is a notification that is not about a stream. Its buttons begin with
// "+": they answer with a new message and leave the notification as it is.
func (t *Bot) alert(s store.Settings, n notify.Notification) screen {
	title, msg := n.Text(s.TelegramLang)
	sc := screen{title: title, icon: notifEmoji[n.Type], sub: msg}
	b := func(key, d string) tgBtn { return tgBtn{T: t.tr(s, key), D: "+" + d} }
	id := n.Params["channel_id"]
	if _, ok := t.m.Store.Channel(id); !ok {
		id = ""
	}
	switch n.Type {
	case "auth_error", "rec_failed":
		if id == "" {
			break
		}
		var row []tgBtn
		if s.TelegramControl {
			row = append(row, b("tgm_check", "chk:"+id))
		}
		sc.kbd = kbd{append(row, b("tgm_to_channel", "ch:"+id))}
	case "stream_ended":
		if id != "" {
			sc.kbd = kbd{{b("tgm_to_channel", "ch:"+id)}}
		}
	case "job_failed", "job_started":
		sc.kbd = kbd{{b("tgm_jobs", "j")}}
	case "job_done":
		for _, it := range t.videos() {
			if it.Name == n.Params["output"] {
				sc.kbd = kbd{{b("tgm_to_video", "i:"+hashRef(it.Ref)+":0.")}}
				break
			}
		}
	case "disk_low":
		sc.kbd = kbd{{b("tgm_disk_what", "dk"), b("tgm_trash", "b:0")}}
	}
	return sc
}

// ------------------------------------------------------------ messages and buttons

var linkRe = regexp.MustCompile(`(?i)\bhttps?://\S+|^(?:[a-z0-9-]+\.)+[a-z]{2,}/\S+$`)

// onText takes everything that is not a command: a link adds a channel, the rest searches.
func (t *Bot) onText(s store.Settings, chat int64, text string) screen {
	text = strings.TrimSpace(text)
	if link := linkRe.FindString(text); link != "" {
		return t.offer(s, chat, strings.TrimRight(link, ".,;)"))
	}
	if text == "" || len(text) > 200 {
		return t.homeScreen(s)
	}
	t.mu.Lock()
	t.found[chat] = text
	t.mu.Unlock()
	return t.libraryScreen(s, chat, 0, filterFound)
}

// offer asks what to do with a link.
func (t *Bot) offer(s store.Settings, chat int64, link string) screen {
	if !s.TelegramControl {
		return screen{title: t.tr(s, "tg_ro"), icon: "🔒"}
	}
	var ch store.Channel
	if err := studio.ApplyInput(&ch, studio.ChannelInput{URL: &link}); err != nil {
		return screen{title: t.tr(s, "tgm_add_bad"), icon: "⚠️", sub: err.Error()}
	}
	for _, x := range t.m.Store.Channels() {
		if sameLink(x.URL, ch.URL) {
			return t.channelScreen(s, x.ID, t.tr(s, "tgm_add_have"))
		}
	}
	k := hashRef(ch.URL)
	t.mu.Lock()
	t.links[chat] = ch.URL
	t.mu.Unlock()
	return screen{title: t.tr(s, "tgm_add_q", "name", store.StreamerName(ch)), icon: "📡", sub: platform(store.DetectPlatform(ch.URL)), kbd: kbd{
		{{T: t.tr(s, "tgm_add_rec"), D: "a:r:" + k, S: "success"}},
		{{T: t.tr(s, "tgm_add_note"), D: "a:n:" + k}, {T: t.tr(s, "tg_btn_cancel"), D: "a:x:" + k}}}}
}

func sameLink(a, b string) bool {
	norm := func(s string) string {
		u, err := url.Parse(s)
		if err != nil {
			return s
		}
		return strings.TrimPrefix(strings.ToLower(u.Host), "www.") + strings.ToLower(strings.TrimRight(u.Path, "/")) + "?" + u.RawQuery
	}
	return norm(a) == norm(b)
}

func (t *Bot) addLink(s store.Settings, chat int64, how, key string) screen {
	t.mu.Lock()
	link := t.links[chat]
	if hashRef(link) == key {
		delete(t.links, chat)
	} else {
		link = ""
	}
	t.mu.Unlock()
	switch {
	case how == "x":
		return screen{title: t.tr(s, "tgm_add_no"), icon: "📡"}
	case link == "":
		return screen{title: t.tr(s, "tgm_add_again"), icon: "📡"}
	}
	ch := store.Channel{ID: store.NewID(), AuthMode: "global", AutoRecord: how == "r", CreatedAt: time.Now()}
	err := studio.ApplyInput(&ch, studio.ChannelInput{URL: &link})
	if ch.Plugin == "" {
		ch.Plugin = store.DetectPlatform(ch.URL)
	}
	if err == nil {
		err = t.m.Store.PutChannel(ch)
	}
	if err != nil {
		return screen{title: t.tr(s, "tgm_add_bad"), icon: "⚠️", sub: err.Error()}
	}
	t.m.Log.Add(ch, "system", "info", "channel added from Telegram", "")
	note := "tgm_add_ok_note"
	if ch.AutoRecord {
		note = "tgm_add_ok_rec"
	}
	return screen{title: t.tr(s, "tgm_add_ok", "name", store.StreamerName(ch)), icon: "✅", sub: t.tr(s, note),
		kbd: kbd{{{T: t.tr(s, "tgm_to_channel"), D: "ch:" + ch.ID}, {T: t.tr(s, "tg_channels_title"), D: "c:0"}}}}
}

// press answers a button: the screen to show and a short note for the person.
func (t *Bot) press(s store.Settings, chat int64, data string) (sc screen, note string) {
	part := strings.SplitN(data, ":", 3)
	arg := func(i int) string {
		if i < len(part) {
			return part[i]
		}
		return ""
	}
	page := func(i int) int { n, _ := strconv.Atoi(arg(i)); return n }
	switch part[0] { // what changes something
	case "rec", "stop", "chk", "ar", "cr", "cs", "k", "u", "t", "rt", "bq", "by", "a":
		if !s.TelegramControl {
			return screen{}, t.tr(s, "tg_ro")
		}
	}
	gone := func() screen { return t.back(s, screen{title: t.tr(s, "tgm_gone"), icon: "🎞"}, arg(2)) }
	switch part[0] {
	case "c", "chl":
		return t.channelsScreen(s, page(1)), ""
	case "ch":
		return t.channelScreen(s, arg(1), ""), ""
	case "rec", "stop", "chk":
		note = t.channelAction(s, part[0], arg(1))
		return t.channelScreen(s, arg(1), note), note
	case "ar":
		on := arg(2) == "1"
		if ch, ok := t.m.Store.Channel(arg(1)); ok && ch.AutoRecord != on {
			if err := studio.ApplyInput(&ch, studio.ChannelInput{AutoRecord: &on}); err == nil {
				err = t.m.Store.PutChannel(ch)
				if err != nil {
					note = err.Error()
				}
			}
		}
		return t.channelScreen(s, arg(1), ""), note
	case "cr", "cs": // on a card: it is redrawn as soon as the core has done it
		note = t.channelAction(s, map[string]string{"cr": "rec", "cs": "stop"}[part[0]], arg(1))
		t.pokeCards()
		return screen{}, note
	case "l", "rp":
		return t.libraryScreen(s, chat, page(1), arg(2)), ""
	case "f":
		return screen{title: t.tr(s, "tgm_find"), icon: "🔎", sub: t.tr(s, "tgm_find_hint"), kbd: kbd{{{T: t.tr(s, "tgm_back_lib"), D: "l:0:"}}}}, ""
	case "i":
		if it, ok := t.itemByHash(arg(1)); ok {
			return t.itemScreen(s, it, arg(2), ""), ""
		}
		return gone(), ""
	case "k", "u":
		it, ok := t.itemByHash(arg(1))
		if !ok {
			return gone(), ""
		}
		ref, err := t.keep(it, part[0] == "k")
		if err != nil {
			return screen{}, err.Error()
		}
		if it, ok = t.itemByRef(ref); !ok {
			return gone(), ""
		}
		note = t.tr(s, map[bool]string{true: "tg_file_saved", false: "tgm_unkept"}[it.Kept])
		return t.itemScreen(s, it, arg(2), ""), note
	case "t":
		it, ok := t.itemByHash(arg(1))
		if !ok {
			return gone(), ""
		}
		tr, err := t.trash(it.Ref)
		if err != nil {
			return screen{}, err.Error()
		}
		sc, _ = t.trashItem(s, tr.ID, arg(2))
		return sc, t.tr(s, "tgm_trashed")
	case "b":
		return t.trashScreen(s, page(1), ""), ""
	case "bi":
		if sc, ok := t.trashItem(s, arg(1), "0."); ok {
			return sc, ""
		}
		return t.trashScreen(s, 0, ""), t.tr(s, "tgm_gone")
	case "rt":
		ref, err := t.m.RestoreTrash(arg(1))
		if err != nil {
			if _, ok := t.trashItem(s, arg(1), arg(2)); ok { // still there, the disk is at fault
				return screen{}, err.Error()
			}
			return gone(), ""
		}
		t.m.LibraryChanged()
		if it, ok := t.itemByRef(ref); ok {
			return t.itemScreen(s, it, arg(2), ""), t.tr(s, "trash_restored")
		}
		return t.trashScreen(s, 0, ""), t.tr(s, "trash_restored") // a folder or a file of another kind
	case "bq":
		items := t.m.Trash()
		if len(items) == 0 {
			return t.trashScreen(s, 0, ""), ""
		}
		var size int64
		for _, it := range items {
			size += it.Size
		}
		// only what is there now: something deleted after the question stays
		return screen{title: t.tr(s, "trash_empty_q"), icon: "🗑", sub: t.tr(s, "tgm_empty_text", "count", num(len(items)), "size", t.size(s, size)), kbd: kbd{{
			{T: t.tr(s, "tgm_empty_yes"), D: "by:" + strconv.FormatInt(items[0].Deleted.UnixNano(), 10), S: "danger"}, {T: t.tr(s, "tg_btn_cancel"), D: "b:0"}}}}, ""
	case "by":
		until, err := strconv.ParseInt(arg(1), 10, 64)
		if err != nil {
			return t.trashScreen(s, 0, ""), ""
		}
		var freed int64
		n := 0
		for _, it := range t.m.Trash() {
			if it.Deleted.UnixNano() <= until {
				if size, err := t.m.PurgeTrash(it.ID); err == nil {
					freed, n = freed+size, n+1
				}
			}
		}
		t.m.LibraryChanged()
		t.m.Log.Add(store.Channel{}, "system", "info", fmt.Sprintf("trash emptied from Telegram: %d", n), "")
		note = t.tr(s, "trash_freed", "size", t.size(s, freed))
		return t.trashScreen(s, 0, ""), note
	case "a":
		return t.addLink(s, chat, arg(1), arg(2)), ""
	case "j":
		return t.jobsScreen(s), ""
	case "dk":
		return t.diskScreen(s), ""
	case "st":
		return t.settingsScreen(s, chat), ""
	case "sm":
		g := groupOf(arg(1))
		if g == nil {
			return t.settingsScreen(s, chat), ""
		}
		if !slices.ContainsFunc(g.types, func(ty string) bool { return tgTypeOn(s, ty) }) {
			return screen{}, t.tr(s, "tgm_mode_locked")
		}
		next := map[string]string{modeSound: modeSilent, modeSilent: modeOff, modeOff: modeSound}[t.mode(s, chat, g)]
		note = t.saved(t.who.change(chat, func(p *person) { p.Modes[g.id] = next }))
		return t.settingsScreen(s, chat), note
	case "sq":
		note = t.saved(t.who.change(chat, func(p *person) {
			p.Quiet = quietChoices[(slices.Index(quietChoices, p.Quiet)+1)%len(quietChoices)]
		}))
		return t.settingsScreen(s, chat), note
	case "sl":
		next := languages[(slices.Index(languages, s.TelegramLang)+1)%len(languages)]
		note = t.saved(t.who.change(chat, func(p *person) { p.Lang = next }))
		s.TelegramLang = next
		t.setChatCommands(context.Background(), s, chat)
		if t.appOn(s) {
			_ = t.appButton(context.Background(), s, chat)
		}
		return t.settingsScreen(s, chat), note
	case "w":
		t.cmdDashboard(s, chat)
		return screen{}, ""
	case "r": // the pages that are still ordinary text
		return t.run(s, chat, arg(1), ""), ""
	}
	return t.homeScreen(s), "" // "h" and the buttons of older versions
}

func (t *Bot) saved(err error) string {
	if err != nil {
		return err.Error()
	}
	return ""
}

func (t *Bot) keep(it studio.LibItem, on bool) (string, error) {
	if it.Kept == on {
		return it.Ref, nil
	}
	defer t.m.LibraryChanged()
	var res *studio.OpResult
	var err error
	if on {
		res, err = t.m.SaveRecordings([]string{it.Ref}, "")
	} else {
		res = t.m.RestoreRecordings([]string{strings.TrimPrefix(it.Ref, studio.SavedPrefix)})
	}
	switch {
	case err != nil:
		return "", err
	case len(res.Failed) > 0:
		return "", fmt.Errorf("%s", res.Failed[0].Error)
	case len(res.Done) == 0:
		return "", fmt.Errorf("nothing was moved")
	case on:
		return studio.SavedPrefix + res.Done[0].To, nil
	}
	return res.Done[0].To, nil
}

func (t *Bot) trash(ref string) (*studio.TrashItem, error) {
	it, err := t.m.MoveToTrash(ref)
	if err == nil {
		t.m.LibraryChanged()
		t.m.Log.Add(store.Channel{}, "system", "info", "moved to the trash from Telegram: "+ref, "")
	}
	return it, err
}

func (t *Bot) commandList(s store.Settings) []map[string]string {
	cmds := []map[string]string{}
	for _, c := range tgMenu {
		cmds = append(cmds, map[string]string{"command": c, "description": i18n.Default.Tr(s.TelegramLang, "tg_cmd_"+c)})
	}
	return cmds
}
