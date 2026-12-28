package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

type Config struct {
	Addr     string
	DataDir  string
	RecDir   string
	SavedDir string // the "Saved" file manager root
}

const (
	StatusOffline   = "offline"
	StatusChecking  = "checking"
	StatusLive      = "live"      // live, but not recording
	StatusRecording = "recording" // live and recording
	StatusAuthError = "auth_error"
	StatusError     = "error"
)

// Rec describes a running recording.
type Rec struct {
	ChannelID string
	TmpName   string // file being written (always .ts)
	Final     string // final file name after remux
	Started   time.Time
	Quality   string
	cancel    context.CancelFunc
	done      chan struct{}
	stopped   bool
	chat      *chatRecorder
}

type Runtime struct {
	Status    string
	Error     string
	LastCheck time.Time
	Title     string
	Streams   []string // stream names offered at the last successful live check
	StreamsAt time.Time
	checking  bool
	suppress  bool // manually stopped: do not auto-restart until the stream goes offline
	seen      bool // at least one check finished (no "live" notification for streams that were already running at startup)
	wasLive   bool
	rec       *Rec
}

type CheckResult struct {
	Live      bool     `json:"live"`
	Plugin    string   `json:"plugin"`
	Streams   []string `json:"streams"`
	Title     string   `json:"title"`
	Error     string   `json:"error"`
	AuthError bool     `json:"auth_error"`
	Requested string   `json:"requested,omitempty"` // quality setting of the channel
	Resolved  string   `json:"resolved,omitempty"`  // stream that would actually be recorded
}

type Manager struct {
	cfg       Config
	st        *Store
	mu        sync.Mutex
	rt        map[string]*Runtime
	jobs      []*Job
	meta      *metaStore
	notes     *Notifier
	gotify    *Gotify
	enc       chan struct{} // one compression at a time
	elog      *EventLog
	cnt       *Counters
	extraSink func(Notification) // Telegram; set once before Run
	lib       libCache
	thumbs    *thumbCache
	lastTick  atomic.Int64 // unix nanos of the last poller tick (health)
	wg        sync.WaitGroup
	ctx       context.Context
}

func NewManager(cfg Config, st *Store) *Manager {
	ms := openMeta(filepath.Join(cfg.DataDir, "recordings.json"))
	m := &Manager{cfg: cfg, st: st, rt: map[string]*Runtime{}, meta: ms, thumbs: newThumbCache()}
	if cfg.SavedDir != "" {
		_ = ensureDir(cfg.SavedDir)
		m.MigrateSaved(filepath.Join(cfg.DataDir, "saved.json"))
	}
	ms.pruneMissing(func(key string) bool {
		p := filepath.Join(cfg.RecDir, key)
		if rel, ok := strings.CutPrefix(key, savedPrefix); ok {
			p = filepath.Join(cfg.SavedDir, filepath.FromSlash(rel))
		}
		return exists(p)
	})
	m.notes = OpenNotifier(filepath.Join(cfg.DataDir, "notifications.json"), func() []string { return st.Settings().NotifyOff })
	m.enc = make(chan struct{}, 1)
	m.elog = OpenEventLog(filepath.Join(cfg.DataDir, "events.json"))
	if err := m.installPlugins(); err != nil {
		log.Printf("cannot install streamlink plugins: %v", err)
		m.elog.Add(Channel{}, "system", "error", "cannot install streamlink plugins (Patreon will not work)", err.Error())
	}
	m.cnt = NewCounters()
	m.gotify = NewGotify(st.Settings)
	m.notes.sink = func(n Notification) {
		m.cnt.Inc("streamlink_studio_notifications_total", "type", n.Type)
		m.gotify.Enqueue(n)
		if f := m.extraSink; f != nil {
			f(n)
		}
	}
	return m
}

func (m *Manager) streamlinkBin() string {
	if s := m.st.Settings().StreamlinkBin; s != "" {
		return s
	}
	if e := os.Getenv("STREAMLINK_BIN"); e != "" {
		return e
	}
	return "streamlink"
}

func (m *Manager) ffmpegBin() string {
	if s := m.st.Settings().FFmpegBin; s != "" {
		return s
	}
	if e := os.Getenv("FFMPEG_BIN"); e != "" {
		return e
	}
	return "ffmpeg"
}

func (m *Manager) ffprobeBin() string {
	b := m.ffmpegBin()
	base := filepath.Base(b)
	if strings.Contains(base, "ffmpeg") {
		return filepath.Join(filepath.Dir(b), strings.Replace(base, "ffmpeg", "ffprobe", 1))
	}
	return "ffprobe"
}

// rtLocked returns (creating if needed) the runtime of a channel. m.mu must be held.
func (m *Manager) rtLocked(id string) *Runtime {
	r := m.rt[id]
	if r == nil {
		r = &Runtime{Status: StatusOffline}
		m.rt[id] = r
	}
	return r
}

// ---------------------------------------------------------------- poller

// Run is the channel poller: every couple of seconds it starts checks for
// channels whose interval has elapsed. It blocks until ctx is cancelled.
func (m *Manager) Run(ctx context.Context) {
	m.ctx = ctx
	sem := make(chan struct{}, 4)
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for {
		m.lastTick.Store(time.Now().UnixNano())
		m.tick(ctx, sem)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (m *Manager) tick(ctx context.Context, sem chan struct{}) {
	def := m.st.Settings().DefaultInterval
	for _, ch := range m.st.Channels() {
		iv := ch.CheckInterval
		if iv <= 0 {
			iv = def
		}
		if iv < 15 {
			iv = 15
		}
		m.mu.Lock()
		rt := m.rtLocked(ch.ID)
		skip := rt.rec != nil || rt.checking ||
			(!rt.LastCheck.IsZero() && time.Since(rt.LastCheck) < time.Duration(iv)*time.Second)
		if !skip {
			rt.checking = true
			rt.Status = StatusChecking
		}
		m.mu.Unlock()
		if skip {
			continue
		}
		m.wg.Add(1)
		go func(ch Channel) {
			defer m.wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			res := m.check(ctx, ch)
			m.applyCheck(ch, res)
		}(ch)
	}
}

func (m *Manager) applyCheck(ch Channel, res CheckResult) {
	switch {
	case res.Live:
		m.cnt.Inc("streamlink_studio_checks_total", "result", "live")
	case res.AuthError:
		m.cnt.Inc("streamlink_studio_checks_total", "result", "auth_error")
	case res.Error != "":
		m.cnt.Inc("streamlink_studio_checks_total", "result", "error")
	default:
		m.cnt.Inc("streamlink_studio_checks_total", "result", "offline")
	}
	// remember the detected plugin
	if res.Plugin != "" {
		if cur, ok := m.st.Channel(ch.ID); ok && cur.Plugin != res.Plugin {
			cur.Plugin = res.Plugin
			_ = m.st.PutChannel(cur)
		}
	}
	m.mu.Lock()
	rt := m.rtLocked(ch.ID)
	rt.checking = false
	rt.LastCheck = time.Now()
	rt.Error = ""
	if rt.rec != nil { // recording started manually while the check was running
		m.mu.Unlock()
		return
	}
	var after func() // notifications are sent after the lock is released
	platform := ch.Plugin
	if platform == "" {
		platform = detectPlatform(ch.URL)
	}
	evt := func(typ string, extra map[string]string, dedupe string) func() {
		p := map[string]string{"channel": streamerName(ch), "channel_id": ch.ID}
		for k, v := range extra {
			p[k] = v
		}
		return func() { m.notes.Notify(typ, platform, p, dedupe) }
	}
	switch {
	case res.Live:
		rt.Title = res.Title
		rt.Streams, rt.StreamsAt = res.Streams, time.Now()
		rt.Status = StatusLive
		start := ch.AutoRecord && !rt.suppress
		if rt.seen && !rt.wasLive {
			after = evt("stream_live", map[string]string{"title": res.Title, "recording": boolStr(start)}, "")
		}
		if !rt.wasLive {
			m.elog.Add(ch, "check", "info", "stream is live", "title: "+res.Title+"\nqualities: "+strings.Join(res.Streams, ", "))
		}
		rt.seen, rt.wasLive = true, true
		m.mu.Unlock()
		if after != nil {
			after()
		}
		if start {
			if err := m.StartRecording(ch.ID); err != nil {
				log.Printf("[%s] auto-record: %v", streamerName(ch), err)
			}
		}
		return
	case res.AuthError:
		if rt.Status != StatusAuthError {
			after = evt("auth_error", map[string]string{"error": res.Error}, ch.ID)
		}
		rt.Status = StatusAuthError
		rt.Error = res.Error
		m.elog.Add(ch, "check", "error", "authorization problem", res.Error)
	case res.Error != "":
		rt.Status = StatusError
		rt.Error = res.Error
		m.elog.Add(ch, "check", "warn", "check failed", res.Error)
	default:
		rt.Status = StatusOffline
		rt.Title = ""
		rt.suppress = false
		if rt.seen && rt.wasLive {
			after = evt("stream_ended", nil, "")
		}
		if rt.wasLive {
			m.elog.Add(ch, "check", "info", "stream went offline", "")
		}
		rt.seen, rt.wasLive = true, false
	}
	m.mu.Unlock()
	if after != nil {
		after()
	}
}

func boolStr(b bool) string {
	if b {
		return "1"
	}
	return ""
}

// ForceCheck makes the poller re-check the channel on its next tick.
func (m *Manager) ForceCheck(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if rt := m.rt[id]; rt != nil && !rt.checking {
		rt.LastCheck = time.Time{}
	}
}

// -------------------------------------------------------- streamlink args

var authHints = []string{"401", "403", "unauthorized", "forbidden", "login", "log in", "sign in",
	"authenticat", "oauth", "token", "members-only", "members only", "subscriber", "age-restricted", "age restricted", "no access"}

func looksLikeAuthError(s string) bool {
	s = strings.ToLower(s)
	for _, h := range authHints {
		if strings.Contains(s, h) {
			return true
		}
	}
	return false
}

func oneLine(s string) string {
	return strings.NewReplacer("\r", "", "\n", "").Replace(s)
}

// authActive reports whether any credential will be used for the channel.
func (m *Manager) authActive(ch Channel) bool {
	st := m.st.Settings()
	plugin := ch.Plugin
	if plugin == "" {
		plugin = detectPlatform(ch.URL)
	}
	if plugin == "patreon" {
		return m.patreonSession(ch) != ""
	}
	if ch.HasCookies || st.HasCookies || ch.Email != "" {
		return true
	}
	if plugin == "twitch" {
		return ch.OAuthToken != "" && ch.AuthMode == "custom" || st.TwitchToken != "" && ch.AuthMode != "custom"
	}
	return false
}

// buildArgs returns the streamlink options for a channel. Secrets (tokens,
// cookies, passwords, proxy credentials) go into a private temporary config
// file passed with --config so they do not show up in the process list.
func (m *Manager) buildArgs(ch Channel) ([]string, func(), error) {
	st := m.st.Settings()
	noop := func() {}
	plugin := ch.Plugin
	if plugin == "" {
		plugin = detectPlatform(ch.URL)
	}
	var args, secret []string

	proxy := ch.Proxy
	if proxy == "" {
		proxy = st.Proxy
	}
	if proxy != "" {
		secret = append(secret, "http-proxy="+proxy)
	}
	for _, line := range strings.Split(ch.Headers, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if !strings.Contains(line, "=") { // allow "Name: value"
			if i := strings.Index(line, ":"); i > 0 {
				line = strings.TrimSpace(line[:i]) + "=" + strings.TrimSpace(line[i+1:])
			} else {
				continue
			}
		}
		secret = append(secret, "http-header="+line)
	}

	if plugin == "twitch" {
		tok := st.TwitchToken
		if ch.AuthMode == "custom" {
			tok = ch.OAuthToken
		}
		if tok != "" {
			secret = append(secret, "twitch-api-header=Authorization=OAuth "+tok)
		}
		if ch.DisableAds {
			args = append(args, "--twitch-disable-ads")
		}
		if ch.LowLatency {
			args = append(args, "--twitch-low-latency")
		}
	}

	if plugin == "patreon" { // our own plugin, see plugins.go
		args = append(args, "--plugin-dir", m.pluginDir())
		if sid := m.patreonSession(ch); sid != "" {
			secret = append(secret, "patreon-session-id="+sid)
		}
	}

	// Cookies: streamlink has no cookies.txt option, so the Netscape file is
	// converted to --http-cookie entries (only those matching the host).
	// Not for Patreon: these cookies go to every host, and session_id must not
	// reach the video CDN (the plugin sends it to patreon.com only).
	cpath := ""
	if plugin == "patreon" {
		// handled above
	} else if ch.HasCookies {
		cpath = cookiePath(m.cfg.DataDir, ch.ID)
	} else if st.HasCookies {
		cpath = cookiePath(m.cfg.DataDir, "global")
	}
	if cpath != "" {
		host := ""
		if u, err := url.Parse(ch.URL); err == nil {
			host = u.Hostname()
		}
		if cs, err := parseNetscapeCookies(cpath, host); err == nil {
			for _, c := range cs {
				secret = append(secret, "http-cookie="+c.Name+"="+c.Value)
			}
		}
	}

	if ch.Email != "" && plugin != "" && plugin != "patreon" { // the Patreon plugin has no such options
		secret = append(secret, plugin+"-email="+ch.Email)
		if ch.Password != "" {
			secret = append(secret, plugin+"-password="+ch.Password)
		}
	}
	args = append(args, strings.Fields(ch.ExtraArgs)...)

	if len(secret) == 0 {
		return args, noop, nil
	}
	tmpDir := filepath.Join(m.cfg.DataDir, "tmp")
	if err := ensureDir(tmpDir); err != nil {
		return nil, noop, err
	}
	f, err := os.CreateTemp(tmpDir, "run-*.conf")
	if err != nil {
		return nil, noop, err
	}
	_ = f.Chmod(0o600)
	for _, l := range secret {
		fmt.Fprintln(f, oneLine(l))
	}
	f.Close()
	cleanup := func() { _ = os.Remove(f.Name()) }
	return append([]string{"--config", f.Name()}, args...), cleanup, nil
}

// ------------------------------------------------------------------ check

// check asks streamlink whether the channel is live (streamlink --json).
func (m *Manager) check(ctx context.Context, ch Channel) CheckResult {
	args, cleanup, err := m.buildArgs(ch)
	defer cleanup()
	if err != nil {
		return CheckResult{Error: err.Error()}
	}
	cctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	full := append([]string{"--json"}, args...)
	full = append(full, ch.URL)
	cmd := exec.CommandContext(cctx, m.streamlinkBin(), full...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	runErr := cmd.Run()
	if errors.Is(runErr, exec.ErrNotFound) {
		return CheckResult{Error: "streamlink not found (install it or set STREAMLINK_BIN)"}
	}
	var j struct {
		Plugin   string                     `json:"plugin"`
		Error    string                     `json:"error"`
		Streams  map[string]json.RawMessage `json:"streams"`
		Metadata struct {
			Title  string `json:"title"`
			Author string `json:"author"`
		} `json:"metadata"`
	}
	if err := json.Unmarshal(out.Bytes(), &j); err != nil {
		msg := lastLine(errb.String())
		if msg == "" && runErr != nil {
			msg = runErr.Error()
		}
		if msg == "" {
			msg = "unexpected streamlink output"
		}
		msg = redactSecrets(msg) // argument errors quote the options, secrets included
		return CheckResult{Error: msg, AuthError: looksLikeAuthError(msg)}
	}
	res := CheckResult{Plugin: j.Plugin, Title: j.Metadata.Title}
	for name := range j.Streams {
		switch name {
		case "best", "worst", "best-unfiltered", "worst-unfiltered":
		default:
			res.Streams = append(res.Streams, name)
		}
	}
	sortQualities(res.Streams)
	if len(j.Streams) > 0 {
		res.Live = true
		return res
	}
	if j.Error != "" {
		low := strings.ToLower(j.Error)
		if strings.Contains(low, "no playable streams") {
			return res // simply offline
		}
		res.Error = j.Error
		res.AuthError = looksLikeAuthError(j.Error)
	}
	return res
}

// -------------------------------------------------------------- recording

func (m *Manager) effectiveQuality(ch Channel) string {
	if ch.Quality != "" {
		return ch.Quality
	}
	if q := m.st.Settings().DefaultQuality; q != "" {
		return q
	}
	return "best"
}

// StartRecording starts recording a channel (it must be live).
func (m *Manager) StartRecording(id string) error {
	ch, ok := m.st.Channel(id)
	if !ok {
		return &httpError{404, "channel not found"}
	}
	m.mu.Lock()
	rt := m.rtLocked(id)
	if rt.rec != nil {
		m.mu.Unlock()
		return &httpError{409, "already recording"}
	}
	rt.suppress = false
	rt.seen, rt.wasLive = true, true
	title := rt.Title
	streams, streamsAt := rt.Streams, rt.StreamsAt
	m.mu.Unlock()

	// Stream names (and therefore the frame rate) come from the last live check;
	// if that is stale, ask streamlink again so "720p" maps to 720p or 720p60.
	if len(streams) == 0 || time.Since(streamsAt) > 2*time.Minute {
		cctx, ccancel := context.WithTimeout(context.Background(), 45*time.Second)
		if res := m.check(cctx, ch); res.Live {
			streams = res.Streams
			if res.Title != "" {
				title = res.Title
			}
		}
		ccancel()
	}
	spec := m.effectiveQuality(ch)
	choice := resolveQuality(spec, streams)
	log.Printf("[%s] quality %q -> %q (offered: %s)", streamerName(ch), spec, choice.Arg, strings.Join(streams, ", "))
	m.elog.Add(ch, "record", "info", fmt.Sprintf("quality %q -> %q", spec, choice.Arg), "offered: "+strings.Join(streams, ", "))

	if err := ensureDir(m.cfg.RecDir); err != nil {
		return err
	}
	tpl := ch.FilenameTemplate
	if tpl == "" {
		tpl = m.st.Settings().DefaultTemplate
	}
	final, err := reserveName(m.cfg.RecDir, expandTemplate(tpl, ch, title, time.Now()), ".ts")
	if err != nil {
		return err
	}
	tmp := strings.TrimSuffix(final, filepath.Ext(final)) + ".ts"
	quality := choice.Name
	if quality == "" {
		quality = spec
	}

	args, cleanup, err := m.buildArgs(ch)
	if err != nil {
		_ = os.Remove(filepath.Join(m.cfg.RecDir, tmp))
		return err
	}
	args = append(args, "--force", "-o", filepath.Join(m.cfg.RecDir, tmp), ch.URL, choice.Arg)

	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, m.streamlinkBin(), args...)
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGINT) }
	cmd.WaitDelay = 15 * time.Second
	tail := &tailBuf{}
	cmd.Stdout, cmd.Stderr = tail, tail
	if err := cmd.Start(); err != nil {
		cancel()
		cleanup()
		_ = os.Remove(filepath.Join(m.cfg.RecDir, tmp))
		m.elog.Add(ch, "record", "error", "could not start streamlink", err.Error())
		return err
	}
	m.cnt.Inc("streamlink_studio_recordings_started_total")
	m.elog.Add(ch, "record", "info", "recording started -> "+tmp, "")
	rec := &Rec{ChannelID: id, TmpName: tmp, Final: final, Started: time.Now(), Quality: quality,
		cancel: cancel, done: make(chan struct{})}

	plugin := ch.Plugin
	if plugin == "" {
		plugin = detectPlatform(ch.URL)
	}
	m.meta.set([]string{tmp, final}, RecMeta{ChannelID: ch.ID, Streamer: streamerName(ch), Platform: plugin,
		Title: title, Quality: quality, Started: rec.Started})

	rec.chat = m.startChat(ch, rec)
	m.mu.Lock()
	rt = m.rtLocked(id)
	rt.rec = rec
	rt.Status = StatusRecording
	rt.Error = ""
	m.mu.Unlock()
	log.Printf("[%s] recording started -> %s (%s)", streamerName(ch), tmp, quality)

	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		defer close(rec.done)
		werr := cmd.Wait()
		cleanup()
		cancel()
		m.finishRecording(ch, rec, werr, tail.String())
	}()
	return nil
}

func (m *Manager) finishRecording(ch Channel, rec *Rec, werr error, output string) {
	tmpPath := filepath.Join(m.cfg.RecDir, rec.TmpName)
	size := int64(0)
	if fi, err := os.Stat(tmpPath); err == nil {
		size = fi.Size()
	}
	log.Printf("[%s] recording finished (%d bytes, err=%v)", streamerName(ch), size, werr)
	if rec.chat != nil {
		rec.chat.stop(ch, size > 0)
	}
	switch {
	case rec.stopped:
		m.cnt.Inc("streamlink_studio_recordings_finished_total", "result", "stopped")
		m.elog.Add(ch, "record", "info", fmt.Sprintf("recording stopped (%s)", fmtBytes(size)), output)
	case size == 0 && werr != nil:
		m.cnt.Inc("streamlink_studio_recordings_finished_total", "result", "failed")
		m.elog.Add(ch, "record", "error", "recording failed: "+werr.Error(), output)
	case werr != nil:
		m.cnt.Inc("streamlink_studio_recordings_finished_total", "result", "interrupted")
		m.elog.Add(ch, "record", "warn", fmt.Sprintf("streamlink exited with an error, %s kept: %v", fmtBytes(size), werr), output)
	default:
		m.cnt.Inc("streamlink_studio_recordings_finished_total", "result", "ok")
		m.elog.Add(ch, "record", "info", fmt.Sprintf("recording finished (%s)", fmtBytes(size)), output)
	}
	failMsg := ""

	m.mu.Lock()
	rt := m.rtLocked(ch.ID)
	rt.rec = nil
	rt.LastCheck = time.Time{} // re-check right away
	switch {
	case rec.stopped:
		rt.Status = StatusOffline
		rt.suppress = true
	case size == 0 && werr != nil:
		msg := lastLine(output)
		if msg == "" {
			msg = werr.Error()
		}
		msg = redactSecrets(msg)
		rt.Error = msg
		rt.Status = StatusError
		if looksLikeAuthError(msg) {
			rt.Status = StatusAuthError
		}
		failMsg = msg
		rt.LastCheck = time.Now() // do not hammer a failing channel
	default:
		rt.Status = StatusOffline
	}
	m.mu.Unlock()

	if failMsg != "" {
		platform := ch.Plugin
		if platform == "" {
			platform = detectPlatform(ch.URL)
		}
		m.notes.Notify("rec_failed", platform, map[string]string{"channel": streamerName(ch), "channel_id": ch.ID, "error": failMsg}, ch.ID+"|"+failMsg)
	}
	if size == 0 {
		_ = os.Remove(tmpPath)
		m.meta.remove(rec.TmpName, rec.Final)
		return
	}
	if filepath.Ext(rec.Final) == ".ts" || !m.st.Settings().RemuxAfter {
		if rec.Final != rec.TmpName {
			m.meta.remove(rec.Final) // the file stays a .ts
		}
		return // remux disabled (or .ts requested): keep the raw .ts file
	}
	// remux .ts -> final container, then drop the .ts
	j := m.newJob("remux", rec.TmpName, rec.Final)
	if err := m.runFFmpeg(j, remuxArgs(tmpPath, filepath.Join(m.cfg.RecDir, rec.Final)), tmpPath, 0); err == nil {
		_ = os.Remove(tmpPath)
		m.meta.remove(rec.TmpName)
	} else {
		m.meta.remove(rec.Final)
		log.Printf("[%s] remux failed, keeping %s: %v", streamerName(ch), rec.TmpName, err)
		m.elog.Add(ch, "job", "warn", "remux failed, raw .ts kept: "+rec.TmpName, err.Error())
	}
}

// StopRecording gracefully stops a recording (SIGINT, then kill after 15s).
func (m *Manager) StopRecording(id string) error {
	m.mu.Lock()
	rt := m.rt[id]
	if rt == nil || rt.rec == nil {
		m.mu.Unlock()
		return &httpError{409, "not recording"}
	}
	rec := rt.rec
	rec.stopped = true
	m.mu.Unlock()
	rec.cancel()
	return nil
}

// ActiveFile reports whether a file name belongs to a running recording.
func (m *Manager) ActiveFile(name string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, rt := range m.rt {
		if rt.rec != nil && (rt.rec.TmpName == name || rt.rec.Final == name) {
			return true
		}
	}
	return false
}

// Shutdown stops all recordings and waits for background work.
func (m *Manager) Shutdown(timeout time.Duration) {
	m.mu.Lock()
	for _, rt := range m.rt {
		if rt.rec != nil {
			rt.rec.stopped = true
			rt.rec.cancel()
		}
	}
	m.mu.Unlock()
	done := make(chan struct{})
	go func() { m.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(timeout):
		log.Println("shutdown: timed out waiting for background tasks")
	}
}

// DeleteChannel stops its recording and removes it with its cookies.
func (m *Manager) DeleteChannel(id string) error {
	_ = m.StopRecording(id)
	m.mu.Lock()
	delete(m.rt, id)
	m.mu.Unlock()
	_ = os.Remove(cookiePath(m.cfg.DataDir, id))
	return m.st.DeleteChannel(id)
}
