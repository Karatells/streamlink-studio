package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Karatells/streamlink-studio/internal/backup"
	"github.com/Karatells/streamlink-studio/internal/eventlog"
	"github.com/Karatells/streamlink-studio/internal/fsutil"
	"github.com/Karatells/streamlink-studio/internal/httpx"
	"github.com/Karatells/streamlink-studio/internal/store"
	"github.com/Karatells/streamlink-studio/internal/streamlink"
	"github.com/Karatells/streamlink-studio/internal/studio"
	"github.com/Karatells/streamlink-studio/internal/version"
)

// A backup holds the settings and the channels in the form in which the page sends
// them, so that restoring checks everything and older or newer files still fit.

const (
	maxBackup  = 64 << 20
	maxCookies = 2 << 20
)

type backupData struct {
	Settings map[string]any  `json:"settings"`
	Cookies  string          `json:"cookies,omitempty"`
	Missing  []string        `json:"missing,omitempty"` // secrets that were set and are not in the file
	Channels []backupChannel `json:"channels"`
	People   any             `json:"telegram_people,omitempty"`
}

type backupChannel struct {
	studio.ChannelInput
	Created time.Time `json:"created_at"`
	Cookies string    `json:"cookies,omitempty"`
	Missing []string  `json:"missing,omitempty"`
}

// What belongs to one server and not to the panel: another server has its own.
var serverOnly = []string{"streamlink_bin", "ffmpeg_bin", "ftp_public_ip"}

var (
	secretArgRe = regexp.MustCompile(`(?i)token|key|auth|cookie|header|pass|user|mail|secret|session|proxy|param|@`)
	channelIDRe = regexp.MustCompile(`^[a-f0-9]{12}$`)
)

func withUser(raw string) bool {
	u, err := url.Parse(raw)
	return raw != "" && (err != nil || u.User != nil || strings.Contains(raw, "@"))
}

// publicURL is an address without a password or a token in it.
func publicURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	u.User = nil
	if q := u.Query(); len(q) > 0 {
		for k := range q {
			if p := k + "=" + "xxxxxxxx"; eventlog.Redact(p) != p {
				q.Del(k)
			}
		}
		if len(q) != len(u.Query()) {
			u.RawQuery = q.Encode()
		}
	}
	return u.String()
}

func (a *API) collect(secrets bool) (backupData, error) {
	s := a.m.Store.Settings()
	d := backupData{Settings: map[string]any{}, Channels: []backupChannel{}, People: a.tg.People()}
	b, err := json.Marshal(settingsView(s))
	if err == nil {
		err = json.Unmarshal(b, &d.Settings)
	}
	if err != nil {
		return d, err
	}
	for k := range d.Settings {
		if strings.HasPrefix(k, "has_") {
			delete(d.Settings, k)
		}
	}
	for _, k := range serverOnly {
		delete(d.Settings, k)
	}
	if s.GotifyTypes == nil { // all of them, those of later versions too
		delete(d.Settings, "gotify_types")
	}
	if s.TelegramTypes == nil {
		delete(d.Settings, "telegram_types")
	}
	for k, v := range map[string]string{"twitch_token": s.TwitchToken, "patreon_session": s.PatreonSession, "gotify_token": s.GotifyToken, "telegram_token": s.TelegramToken, "ftp_pass": s.FTPPass} {
		if secrets {
			d.Settings[k] = v
		} else if v != "" {
			d.Missing = append(d.Missing, k)
		}
	}
	if !secrets {
		if withUser(s.Proxy) {
			delete(d.Settings, "proxy")
			d.Missing = append(d.Missing, "proxy")
		}
		if u := publicURL(s.GotifyURL); u != s.GotifyURL {
			d.Settings["gotify_url"] = u
			d.Missing = append(d.Missing, "gotify_url")
		}
	}
	if d.Cookies, err = a.backupCookies("global", s.HasCookies, secrets, &d.Missing); err != nil {
		return d, err
	}
	for _, c := range a.m.Store.Channels() {
		x := backupChannel{Created: c.CreatedAt, ChannelInput: studio.ChannelInput{ID: c.ID, URL: &c.URL, Name: &c.Name, Quality: &c.Quality, AutoRecord: &c.AutoRecord,
			CheckInterval: &c.CheckInterval, FilenameTemplate: &c.FilenameTemplate, AuthMode: &c.AuthMode, DisableAds: &c.DisableAds, LowLatency: &c.LowLatency, Chat: &c.Chat}}
		for _, f := range []struct {
			name   string
			value  string
			dst    **string
			secret bool
		}{
			{"oauth_token", c.OAuthToken, &x.OAuthToken, true}, {"patreon_session", c.PatreonSession, &x.PatreonSession, true},
			{"email", c.Email, &x.Email, true}, {"password", c.Password, &x.Password, true}, {"headers", c.Headers, &x.Headers, true},
			{"proxy", c.Proxy, &x.Proxy, withUser(c.Proxy)}, {"extra_args", c.ExtraArgs, &x.ExtraArgs, secretArgRe.MatchString(c.ExtraArgs)},
		} {
			switch {
			case secrets || !f.secret:
				*f.dst = &f.value
			case f.value != "":
				x.Missing = append(x.Missing, f.name)
			}
		}
		if u := publicURL(c.URL); !secrets && u != c.URL {
			x.URL = &u
			x.Missing = append(x.Missing, "url")
		}
		if x.Cookies, err = a.backupCookies(c.ID, c.HasCookies, secrets, &x.Missing); err != nil {
			return d, err
		}
		d.Channels = append(d.Channels, x)
	}
	return d, nil
}

func (a *API) backupCookies(id string, has, secrets bool, missing *[]string) (string, error) {
	if !has {
		return "", nil
	}
	if !secrets {
		*missing = append(*missing, "cookies")
		return "", nil
	}
	b, err := os.ReadFile(store.CookiePath(a.m.Config.DataDir, id))
	if os.IsNotExist(err) {
		return "", nil
	}
	return string(b), err
}

// backupMake answers with the file.
func (a *API) backupMake(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Secrets  bool   `json:"secrets"`
		Password string `json:"password"` // for the file
		Panel    string `json:"panel_password"`
	}
	if err := httpx.ReadJSON(r, &in); err != nil {
		httpx.WriteErr(w, err)
		return
	}
	name := "streamlink-studio-" + time.Now().Format("2006-01-02")
	if !in.Secrets {
		in.Password = ""
	} else {
		name += "-secrets"
		if len([]rune(in.Password)) < backup.MinPassword {
			httpx.WriteErr(w, httpx.BadRequest(backup.ErrShort.Error()))
			return
		}
		// The secrets never leave the panel otherwise. An open page or a session
		// inside Telegram is not enough to take them away.
		ok, wait := a.auth.Confirm(r, in.Panel)
		if wait > 0 {
			w.Header().Set("Retry-After", fmt.Sprint(int(wait.Seconds())+1))
			httpx.WriteErr(w, httpx.NewError(http.StatusTooManyRequests, "backup_locked"))
			return
		}
		if !ok {
			httpx.WriteErr(w, httpx.NewError(http.StatusForbidden, "backup_panel"))
			return
		}
	}
	d, err := a.collect(in.Secrets)
	if err != nil {
		httpx.WriteErr(w, err)
		return
	}
	b, err := backup.Write(version.Version, d, in.Password)
	if err != nil {
		httpx.WriteErr(w, err)
		return
	}
	if in.Secrets {
		a.m.Log.Add(store.Channel{}, "system", "info", "a backup with secrets was downloaded", "")
	}
	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("Content-Disposition", `attachment; filename="`+name+`.json"`)
	h.Set("Cache-Control", "no-store")
	_, _ = w.Write(b)
}

// ------------------------------------------------------------ restoring

type backupMissing struct {
	Channel string   `json:"channel"` // "" = the settings
	What    []string `json:"what"`
}

// backupPlan is a checked backup: nothing has been written yet.
type backupPlan struct {
	Version  string          `json:"version"`
	Created  time.Time       `json:"created"`
	Secrets  bool            `json:"secrets"`
	New      []string        `json:"new"`     // channels that will be added
	Changed  []string        `json:"changed"` // channels that are here already
	Extra    []string        `json:"extra"`   // channels that are not in the file
	Missing  []backupMissing `json:"missing"` // what has to be entered by hand
	settings store.Settings
	channels []store.Channel
	remove   []string
	cookies  map[string]string // by id; "" = none. Without secrets in the file: empty
	people   json.RawMessage
}

func (a *API) plan(file []byte, password string) (*backupPlan, error) {
	f, raw, err := backup.Read(file, password)
	if err != nil {
		code := http.StatusBadRequest
		if err == backup.ErrPassword {
			code = http.StatusForbidden
		}
		return nil, httpx.NewError(code, err.Error())
	}
	var d struct {
		Settings settingsInput   `json:"settings"`
		Cookies  string          `json:"cookies"`
		Missing  []string        `json:"missing"`
		Channels []backupChannel `json:"channels"`
		People   json.RawMessage `json:"telegram_people"`
	}
	if json.Unmarshal(raw, &d) != nil {
		return nil, httpx.BadRequest(backup.ErrFile.Error())
	}
	p := &backupPlan{Version: f.Version, Created: f.Created, Secrets: f.Secrets, New: []string{}, Changed: []string{}, Extra: []string{}, Missing: []backupMissing{},
		settings: a.m.Store.Settings(), cookies: map[string]string{}, people: d.People}

	in, s := d.Settings, &p.settings
	in.StreamlinkBin, in.FFmpegBin, in.FTPPublicIP = nil, nil, nil
	s.GotifyTypes, s.TelegramTypes = nil, nil
	// A switch needs its secret: from the file or the one that is here.
	has := func(v *string, now string) bool { return v != nil && *v != "" || v == nil && now != "" }
	off := false
	if !has(in.TelegramToken, s.TelegramToken) {
		in.TelegramOn = &off
	}
	if !has(in.GotifyToken, s.GotifyToken) {
		in.GotifyOn = &off
	}
	if !has(in.FTPPass, s.FTPPass) {
		in.FTPOn = &off
	}
	if in.GotifyURL != nil && *in.GotifyURL == publicURL(s.GotifyURL) {
		in.GotifyURL = &s.GotifyURL
	}
	if err := applySettings(s, in); err != nil {
		return nil, err
	}
	if err := p.cookie("global", d.Cookies, &s.HasCookies); err != nil {
		return nil, err
	}
	here := map[string]bool{"twitch_token": s.TwitchToken != "", "patreon_session": s.PatreonSession != "", "gotify_token": s.GotifyToken != "", "telegram_token": s.TelegramToken != "",
		"ftp_pass": s.FTPPass != "", "proxy": s.Proxy != "", "cookies": s.HasCookies, "gotify_url": publicURL(s.GotifyURL) != s.GotifyURL}
	p.miss("", d.Missing, here)

	old := a.m.Store.Channels()
	byID, byURL, used := map[string]store.Channel{}, map[string]store.Channel{}, map[string]bool{}
	for _, c := range old {
		byID[c.ID], byURL[c.URL] = c, c
	}
	for _, x := range d.Channels {
		if x.URL == nil {
			return nil, httpx.BadRequest(backup.ErrFile.Error())
		}
		c, found := byID[x.ID]
		if !found {
			c, found = byURL[*x.URL]
		}
		if !found || used[c.ID] {
			found = false
			c = store.Channel{ID: x.ID, AuthMode: "global", CreatedAt: x.Created}
			if !channelIDRe.MatchString(c.ID) || used[c.ID] || byID[c.ID].ID != "" { // the ID is the name of a file
				c.ID = store.NewID()
			}
		}
		used[c.ID] = true
		if found && *x.URL == publicURL(c.URL) {
			x.URL = &c.URL // the file has it without the password or token
		}
		if err := studio.ApplyInput(&c, x.ChannelInput); err != nil {
			return nil, httpx.BadRequest(publicURL(*x.URL) + ": " + err.Error())
		}
		if c.Plugin == "" {
			c.Plugin = store.DetectPlatform(c.URL)
		}
		if err := p.cookie(c.ID, x.Cookies, &c.HasCookies); err != nil {
			return nil, err
		}
		name := store.StreamerName(c)
		p.miss(name, x.Missing, map[string]bool{"oauth_token": c.OAuthToken != "", "patreon_session": c.PatreonSession != "", "email": c.Email != "", "password": c.Password != "",
			"headers": c.Headers != "", "proxy": c.Proxy != "", "extra_args": c.ExtraArgs != "", "cookies": c.HasCookies, "url": publicURL(c.URL) != c.URL})
		p.channels = append(p.channels, c)
		if found {
			p.Changed = append(p.Changed, name)
		} else {
			p.New = append(p.New, name)
		}
	}
	for _, c := range old {
		if !used[c.ID] {
			p.remove = append(p.remove, c.ID)
			p.Extra = append(p.Extra, store.StreamerName(c))
		}
	}
	return p, nil
}

func (p *backupPlan) cookie(id, text string, flag *bool) error {
	if !p.Secrets {
		return nil // what is here stays
	}
	if text != "" && (len(text) > maxCookies || !streamlink.ValidCookiesFile([]byte(text))) {
		return httpx.BadRequest(backup.ErrFile.Error())
	}
	p.cookies[id], *flag = text, text != ""
	return nil
}

func (p *backupPlan) miss(channel string, what []string, here map[string]bool) {
	var out []string
	for _, k := range what {
		if !here[k] {
			out = append(out, k)
		}
	}
	if len(out) > 0 {
		p.Missing = append(p.Missing, backupMissing{channel, out})
	}
}

type backupRequest struct {
	File     string `json:"file"` // the text of the file
	Password string `json:"password"`
	Remove   bool   `json:"remove"` // delete the channels that are not in the file
}

func readBackup(w http.ResponseWriter, r *http.Request) (in backupRequest, ok bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBackup)
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		httpx.WriteErr(w, httpx.BadRequest(backup.ErrFile.Error()))
		return in, false
	}
	return in, true
}

// backupCheck says what a file would change.
func (a *API) backupCheck(w http.ResponseWriter, r *http.Request) {
	in, ok := readBackup(w, r)
	if !ok {
		return
	}
	p, err := a.plan([]byte(in.File), in.Password)
	if err != nil {
		httpx.WriteErr(w, err)
		return
	}
	httpx.WriteJSON(w, 200, p)
}

var restoring sync.Mutex

func (a *API) backupRestore(w http.ResponseWriter, r *http.Request) {
	in, ok := readBackup(w, r)
	if !ok {
		return
	}
	restoring.Lock()
	defer restoring.Unlock()
	p, err := a.plan([]byte(in.File), in.Password)
	if err == nil {
		err = a.restore(p, in.Remove)
	}
	if err != nil {
		httpx.WriteErr(w, err)
		return
	}
	a.m.Log.Add(store.Channel{}, "system", "info", fmt.Sprintf("restored from a backup of %s: %d channels", p.Created.Local().Format("2006-01-02 15:04"), len(p.channels)), "")
	httpx.WriteJSON(w, 200, p)
}

func (a *API) restore(p *backupPlan, remove bool) error {
	dir := a.m.Config.DataDir
	if err := fsutil.EnsureDir(filepath.Join(dir, "cookies")); err != nil {
		return err
	}
	for id, text := range p.cookies {
		if text != "" {
			if err := os.WriteFile(store.CookiePath(dir, id), []byte(text), 0o600); err != nil {
				return err
			}
		}
	}
	if err := a.m.Store.Restore(p.settings, p.channels); err != nil {
		return err
	}
	a.upd.Invalidate()
	for id, text := range p.cookies {
		if text == "" {
			_ = os.Remove(store.CookiePath(dir, id))
		}
	}
	if remove {
		for _, id := range p.remove {
			if err := a.m.DeleteChannel(id); err != nil {
				return err
			}
		}
	}
	for _, c := range p.channels {
		a.m.ForceCheck(c.ID)
	}
	if len(p.people) > 0 {
		return a.tg.SetPeople(p.people)
	}
	return nil
}
