package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Karatells/streamlink-studio/internal/store"
)

// A screen is one message of the bot. It is sent as a rich message (Bot API
// 10.1); a server that does not know them gets the same screen as ordinary text
// without pictures.
type screen struct {
	pics  []string // files on disk
	title string
	icon  string // only for ordinary text, where nothing else sets messages apart
	sub   string
	rows  []row
	list  []item
	fold  string // heading of the hidden part
	lines []string
	note  string
	raw   string // ready HTML of an ordinary message instead of all the above
	kbd   kbd
}

type row struct {
	k, v string
	at   time.Time // v is this moment: Telegram shows it in the time zone of the reader
	f    string    // its format, see "Date-time entity formatting" of the Bot API
}

// item is a line of a list that opens something.
type item struct{ t, d, v string }

func (sc screen) empty() bool { return sc.raw == "" && sc.title == "" }

func (sc screen) rich(ids []string) string {
	var b strings.Builder
	if len(ids) > 1 {
		b.WriteString("<tg-collage>")
	}
	for i := range ids {
		fmt.Fprintf(&b, `<img src="tg://photo?id=p%d"/>`, i)
	}
	if len(ids) > 1 {
		b.WriteString("</tg-collage>")
	}
	fmt.Fprintf(&b, "<h3>%s</h3>", esc(sc.title))
	if sc.sub != "" {
		fmt.Fprintf(&b, "<p>%s</p>", lines(sc.sub))
	}
	if len(sc.rows)+len(sc.list) > 0 {
		b.WriteString("<table bordered compact>")
		for _, r := range sc.rows {
			v := esc(r.v)
			if !r.at.IsZero() {
				v = fmt.Sprintf(`<tg-time unix="%d" format="%s">%s</tg-time>`, r.at.Unix(), r.f, v)
			}
			fmt.Fprintf(&b, `<tr><td>%s</td><td align="right">%s</td></tr>`, esc(r.k), v)
		}
		for _, r := range sc.list {
			fmt.Fprintf(&b, `<tr><td><tg-button type="callback_data" style="link" data="%s">%s</tg-button></td><td align="right">%s</td></tr>`, esc(r.d), esc(r.t), esc(r.v))
		}
		b.WriteString("</table>")
	}
	if len(sc.lines) > 0 {
		fmt.Fprintf(&b, "<details><summary>%s</summary><p>%s</p></details>", esc(sc.fold), lines(strings.Join(sc.lines, "\n")))
	}
	if sc.note != "" {
		fmt.Fprintf(&b, "<p><i>%s</i></p>", lines(sc.note))
	}
	return b.String()
}

func lines(s string) string { return strings.ReplaceAll(esc(s), "\n", "<br>") }

// plain is the screen for servers without rich messages.
func (sc screen) plain() (string, kbd) {
	if sc.raw != "" {
		return sc.raw, sc.kbd
	}
	var b strings.Builder
	if sc.icon != "" {
		b.WriteString(sc.icon + " ")
	}
	fmt.Fprintf(&b, "<b>%s</b>\n", esc(sc.title))
	if sc.sub != "" {
		b.WriteString(esc(sc.sub) + "\n")
	}
	if len(sc.rows)+len(sc.list) > 0 {
		b.WriteString("\n")
	}
	for _, r := range sc.rows {
		fmt.Fprintf(&b, "%s: <b>%s</b>\n", esc(r.k), esc(r.v))
	}
	var k kbd
	for _, r := range sc.list {
		fmt.Fprintf(&b, "• %s, %s\n", esc(r.t), esc(r.v))
		k = append(k, []tgBtn{{T: r.t, D: r.d}})
	}
	if len(sc.lines) > 0 {
		fmt.Fprintf(&b, "\n<b>%s</b>\n%s\n", esc(sc.fold), esc(strings.Join(sc.lines, "\n")))
	}
	if sc.note != "" {
		fmt.Fprintf(&b, "\n<i>%s</i>\n", esc(sc.note))
	}
	return strings.TrimSpace(b.String()), append(k, sc.kbd...)
}

// ------------------------------------------------------------ delivery

var cutTag = regexp.MustCompile(`<[^>]*>|<[^>]*$|&[^;\s]*$`)

const richRetry = 6 * time.Hour // how long a server without rich messages is not asked again

var errGone = errors.New("the message does not exist any more")

func (t *Bot) richOff() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return time.Now().Before(t.noRich)
}

// put sends a screen (msg 0) or shows it in an existing message and returns the
// id of the message. An edited message that is gone gives errGone.
func (t *Bot) put(chat, msg int64, sc screen, silent bool) (int64, error) {
	if sc.raw == "" && !t.richOff() {
		id, err := t.putRich(chat, msg, sc, silent)
		var te *tgError
		if !errors.As(err, &te) {
			return id, err
		}
		switch {
		case te.Code == 404 || te.Code == 400 && strings.Contains(te.Desc, "text is empty"): // an older API server
			t.mu.Lock()
			t.noRich = time.Now().Add(richRetry)
			t.mu.Unlock()
		case te.Code == 400 && !strings.Contains(te.Desc, "chat not found"):
			t.m.Log.Add(store.Channel{}, "system", "warn", "telegram: rich message refused, sending ordinary text", te.Desc)
		default:
			return 0, err
		}
	}
	text, k := sc.plain()
	if r := []rune(text); len(r) > 3500 { // without tags: some would stay open
		text = cutTag.ReplaceAllString(string(r[:3500]), "") + "…"
	}
	p := map[string]any{"chat_id": chat, "text": text, "parse_mode": "HTML", "disable_web_page_preview": true}
	return t.deliver("sendMessage", msg, p, k, silent, nil, nil)
}

func (t *Bot) putRich(chat, msg int64, sc screen, silent bool) (int64, error) {
	for {
		files, media, ids, cached := map[string]string{}, []any{}, []string{}, false
		keys := []string{}
		for _, f := range sc.pics {
			fi, err := os.Stat(f)
			if err != nil {
				continue
			}
			id, key := "p"+strconv.Itoa(len(ids)), fmt.Sprintf("%s|%d|%d", f, fi.Size(), fi.ModTime().UnixNano())
			src := t.fileID(key)
			if src == "" {
				files[id], src = f, "attach://"+id
			} else {
				cached = true
			}
			ids, keys = append(ids, id), append(keys, key)
			media = append(media, map[string]any{"id": id, "media": map[string]string{"type": "photo", "media": src}})
		}
		rm := map[string]any{"html": sc.rich(ids), "skip_entity_detection": true}
		if len(media) > 0 {
			rm["media"] = media
		}
		id, err := t.deliver("sendRichMessage", msg, map[string]any{"chat_id": chat, "rich_message": rm}, sc.kbd, silent, files, keys)
		var te *tgError
		if len(ids) > 0 && errors.As(err, &te) && te.Code == 400 {
			if cached { // Telegram forgot a picture: upload them again
				t.mu.Lock()
				t.fileIDs = map[string]string{}
				t.mu.Unlock()
			} else {
				sc.pics = nil // better without pictures than not at all
			}
			continue
		}
		return id, err
	}
}

func (t *Bot) deliver(method string, msg int64, p map[string]any, k kbd, silent bool, files map[string]string, keys []string) (int64, error) {
	if m := k.markup(); m != nil {
		p["reply_markup"] = m
	}
	if msg != 0 {
		method, p["message_id"] = "editMessageText", msg
	} else if silent {
		p["disable_notification"] = true
	}
	var raw json.RawMessage
	err := t.callRetry(method, p, files, &raw)
	var te *tgError
	if errors.As(err, &te) && te.Code == 400 && msg != 0 {
		d := strings.ToLower(te.Desc)
		switch {
		case strings.Contains(d, "not modified"):
			return msg, nil
		case strings.Contains(d, "message to edit not found"), strings.Contains(d, "can't be edited"), strings.Contains(d, "message_id_invalid"):
			return 0, errGone
		}
	}
	if err != nil {
		return 0, err
	}
	var res struct {
		ID   int64           `json:"message_id"`
		Rich json.RawMessage `json:"rich_message"`
	}
	_ = json.Unmarshal(raw, &res) // a bare true is fine too
	if ph := photoIDs(res.Rich); len(ph) == len(keys) && len(keys) > 0 {
		t.mu.Lock()
		if len(t.fileIDs) > 500 {
			t.fileIDs = map[string]string{}
		}
		for i, key := range keys {
			t.fileIDs[key] = ph[i]
		}
		t.mu.Unlock()
	}
	if res.ID == 0 {
		res.ID = msg
	}
	return res.ID, nil
}

func (t *Bot) fileID(key string) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.fileIDs[key]
}

// photoIDs finds the pictures of a sent rich message, in their order.
func photoIDs(raw json.RawMessage) (out []string) {
	type block struct {
		Photo []struct {
			ID string `json:"file_id"`
		} `json:"photo"`
		Blocks []json.RawMessage `json:"blocks"`
	}
	var b block
	if len(raw) == 0 || json.Unmarshal(raw, &b) != nil {
		return nil
	}
	if n := len(b.Photo); n > 0 {
		out = append(out, b.Photo[n-1].ID) // the largest size
	}
	for _, x := range b.Blocks {
		out = append(out, photoIDs(x)...)
	}
	return out
}

// upload is the body of a request with files. They are read while they are
// sent: a video does not have to fit into the memory.
type upload struct {
	io.Reader
	files []*os.File
	size  int64
	kind  string
}

func (u *upload) Close() error {
	for _, f := range u.files {
		f.Close()
	}
	return nil
}

// newUpload packs a request with files: everything that is not text goes as JSON.
func newUpload(params map[string]any, files map[string]string) (*upload, error) {
	var b bytes.Buffer
	var parts []io.Reader
	u := &upload{}
	w := multipart.NewWriter(&b)
	flush := func() {
		parts, u.size = append(parts, strings.NewReader(b.String())), u.size+int64(b.Len())
		b.Reset()
	}
	for k, v := range params {
		s, ok := v.(string)
		if !ok {
			j, err := json.Marshal(v)
			if err != nil {
				return nil, err
			}
			s = string(j)
		}
		if err := w.WriteField(k, s); err != nil {
			return nil, err
		}
	}
	for name, path := range files {
		f, err := os.Open(path)
		if err != nil {
			u.Close()
			return nil, err
		}
		u.files = append(u.files, f)
		fi, err := f.Stat()
		if err == nil {
			_, err = w.CreateFormFile(name, name+filepath.Ext(path))
		}
		if err != nil {
			u.Close()
			return nil, err
		}
		flush()
		parts, u.size = append(parts, io.LimitReader(f, fi.Size())), u.size+fi.Size()
	}
	if err := w.Close(); err != nil {
		u.Close()
		return nil, err
	}
	flush()
	u.Reader, u.kind = io.MultiReader(parts...), w.FormDataContentType()
	return u, nil
}

func (t *Bot) request(ctx context.Context, url string, params map[string]any, files map[string]string) (*http.Request, error) {
	var body io.Reader
	kind, size := "application/json", int64(0)
	if len(files) > 0 {
		u, err := newUpload(params, files)
		if err != nil {
			return nil, err
		}
		body, kind, size = u, u.kind, u.size
	} else {
		j, _ := json.Marshal(params)
		body = bytes.NewReader(j)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, body)
	if err != nil {
		return nil, errors.New("bad request") // the address holds the token
	}
	if size > 0 {
		req.ContentLength = size
	}
	req.Header.Set("Content-Type", kind)
	return req, nil
}
