// Package studio is the core: it watches the channels, records them, continues
// recordings after a restart, processes the videos and manages the files.
package studio

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/Karatells/streamlink-studio/internal/chat"
	"github.com/Karatells/streamlink-studio/internal/emotes"
	"github.com/Karatells/streamlink-studio/internal/eventlog"
	"github.com/Karatells/streamlink-studio/internal/fsutil"
	"github.com/Karatells/streamlink-studio/internal/httpx"
	"github.com/Karatells/streamlink-studio/internal/metrics"
	"github.com/Karatells/streamlink-studio/internal/notify"
	"github.com/Karatells/streamlink-studio/internal/store"
	"github.com/Karatells/streamlink-studio/internal/streamlink"
	"github.com/Karatells/streamlink-studio/internal/util"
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
	chat      *chat.Recorder
	act       activeRec // what is remembered for the next start
	resumed   bool      // continues a recording of the previous run
}

type Runtime struct {
	Status    string
	Error     string
	LastCheck time.Time
	Title     string
	StreamID  string   // the site's own id of the stream, "" = unknown
	Streams   []string // stream names offered at the last successful live check
	StreamsAt time.Time
	checking  bool
	starting  bool // a recording is being started right now
	suppress  bool // manually stopped: do not auto-restart until the stream goes offline
	seen      bool // at least one check finished (no "live" notification for streams that were already running at startup)
	wasLive   bool
	rec       *Rec
}

type Manager struct {
	Config     Config
	Store      *store.Store
	Streamlink *streamlink.Client
	mu         sync.Mutex
	rt         map[string]*Runtime
	jobs       []*Job
	meta       *metaStore
	Notes      *notify.Center
	Gotify     *notify.Gotify
	enc        chan struct{} // one compression at a time
	Log        *eventlog.Log
	Emotes     *emotes.Store
	Counters   *metrics.Counters
	ExtraSink  func(notify.Notification) // Telegram; set once before Run
	// OnRecorded is told that a recording is over and its file is ready. ref is
	// empty when nothing was recorded. Set once before Run, it must not block.
	OnRecorded func(channelID, ref string)
	lib        libCache
	thumbs     *thumbCache
	lastTick   atomic.Int64 // unix nanos of the last poller tick (health)
	wg         sync.WaitGroup
	ctx        context.Context

	active     *activeStore
	waiting    map[string]*activeRec // recordings of the previous run that may be continued, by channel
	unfinished []activeRec           // recordings of the previous run that only need processing
	quit       chan struct{}         // closed when the panel is shutting down
	quitOnce   sync.Once
	players    atomic.Int32 // running ffmpeg of Play
	codecs     sync.Map     // path -> playCodecs
}

func New(cfg Config, st *store.Store) *Manager {
	ms := openMeta(filepath.Join(cfg.DataDir, "recordings.json"))
	m := &Manager{Config: cfg, Store: st, Streamlink: streamlink.New(st, cfg.DataDir), rt: map[string]*Runtime{}, meta: ms, thumbs: newThumbCache(),
		active: openActive(filepath.Join(cfg.DataDir, "active.json")), waiting: map[string]*activeRec{}, quit: make(chan struct{})}
	if cfg.SavedDir != "" {
		_ = fsutil.EnsureDir(cfg.SavedDir)
		m.MigrateSaved(filepath.Join(cfg.DataDir, "saved.json"))
	}
	ms.pruneMissing(func(key string) bool {
		p := filepath.Join(cfg.RecDir, key)
		if rel, ok := strings.CutPrefix(key, SavedPrefix); ok {
			p = filepath.Join(cfg.SavedDir, filepath.FromSlash(rel))
		}
		return fsutil.Exists(p)
	})
	m.Notes = notify.Open(filepath.Join(cfg.DataDir, "notifications.json"), func() []string { return st.Settings().NotifyOff })
	m.enc = make(chan struct{}, 1)
	m.Log = eventlog.Open(filepath.Join(cfg.DataDir, "events.json"))
	m.Emotes = emotes.Open(filepath.Join(cfg.DataDir, "emotes"), func() bool { return !st.Settings().ChatEmotesOff })
	m.Emotes.RoomID = chat.RoomID
	if err := m.Streamlink.InstallPlugins(); err != nil {
		log.Printf("cannot install streamlink plugins: %v", err)
		m.Log.Add(store.Channel{}, "system", "error", "cannot install streamlink plugins (Patreon will not work)", err.Error())
	}
	m.Counters = metrics.NewCounters()
	m.Gotify = notify.NewGotify(st.Settings)
	m.loadActive()
	m.Notes.Sink = func(n notify.Notification) {
		m.Counters.Inc("streamlink_studio_notifications_total", "type", n.Type)
		m.Gotify.Enqueue(n)
		if f := m.ExtraSink; f != nil {
			f(n)
		}
	}
	return m
}

func (m *Manager) FFmpegBin() string {
	if s := m.Store.Settings().FFmpegBin; s != "" {
		return s
	}
	if e := os.Getenv("FFMPEG_BIN"); e != "" {
		return e
	}
	return "ffmpeg"
}

func (m *Manager) ffprobeBin() string {
	b := m.FFmpegBin()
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
	m.finishLeftovers()
	def := m.Store.Settings().DefaultInterval
	for _, ch := range m.Store.Channels() {
		iv := ch.CheckInterval
		if iv <= 0 {
			iv = def
		}
		if iv < 15 {
			iv = 15
		}
		m.mu.Lock()
		if m.waiting[ch.ID] != nil {
			iv = int(resumeCheckEvery / time.Second)
		}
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
		go func(ch store.Channel) {
			defer m.wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			res := m.Streamlink.Check(ctx, ch)
			m.applyCheck(ch, res)
		}(ch)
	}
}

func (m *Manager) applyCheck(ch store.Channel, res streamlink.CheckResult) {
	switch {
	case res.Live:
		m.Counters.Inc("streamlink_studio_checks_total", "result", "live")
	case res.AuthError:
		m.Counters.Inc("streamlink_studio_checks_total", "result", "auth_error")
	case res.Error != "":
		m.Counters.Inc("streamlink_studio_checks_total", "result", "error")
	default:
		m.Counters.Inc("streamlink_studio_checks_total", "result", "offline")
	}
	// remember the detected plugin
	if res.Plugin != "" {
		if cur, ok := m.Store.Channel(ch.ID); ok && cur.Plugin != res.Plugin {
			cur.Plugin = res.Plugin
			_ = m.Store.PutChannel(cur)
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
	var over *activeRec // a recording of the previous run that cannot be continued
	why := ""
	if a := m.waiting[ch.ID]; a != nil && (res.Live || res.Error == "") {
		switch {
		case !res.Live:
			over, why = a, "the stream has ended"
		case !ch.AutoRecord && !sameStream(a.StreamID, res.StreamID):
			over, why = a, "this is another stream"
		}
		if over != nil {
			delete(m.waiting, ch.ID)
		}
	}
	defer m.finishWaiting(over, why)
	var after func() // notifications are sent after the lock is released
	platform := ch.Plugin
	if platform == "" {
		platform = store.DetectPlatform(ch.URL)
	}
	evt := func(typ string, extra map[string]string, dedupe string) func() {
		p := map[string]string{"channel": store.StreamerName(ch), "channel_id": ch.ID}
		for k, v := range extra {
			p[k] = v
		}
		return func() { m.Notes.Notify(typ, platform, p, dedupe) }
	}
	switch {
	case res.Live:
		rt.Title, rt.StreamID = res.Title, res.StreamID
		rt.Streams, rt.StreamsAt = res.Streams, time.Now()
		rt.Status = StatusLive
		start := (ch.AutoRecord || m.waiting[ch.ID] != nil) && !rt.suppress
		if rt.seen && !rt.wasLive {
			after = evt("stream_live", map[string]string{"title": res.Title, "recording": boolStr(start)}, "")
		}
		if !rt.wasLive {
			m.Log.Add(ch, "check", "info", "stream is live", "title: "+res.Title+"\nqualities: "+strings.Join(res.Streams, ", "))
		}
		rt.seen, rt.wasLive = true, true
		m.mu.Unlock()
		if after != nil {
			after()
		}
		if start {
			if err := m.StartRecording(ch.ID); err != nil {
				log.Printf("[%s] auto-record: %v", store.StreamerName(ch), err)
			}
		}
		return
	case res.AuthError:
		if rt.Status != StatusAuthError {
			after = evt("auth_error", map[string]string{"error": res.Error}, ch.ID)
		}
		rt.Status = StatusAuthError
		rt.Error = res.Error
		m.Log.Add(ch, "check", "error", "authorization problem", res.Error)
	case res.Error != "":
		rt.Status = StatusError
		rt.Error = res.Error
		m.Log.Add(ch, "check", "warn", "check failed", res.Error)
	default:
		rt.Status = StatusOffline
		rt.Title = ""
		rt.suppress = false
		if rt.seen && rt.wasLive {
			after = evt("stream_ended", nil, "")
		}
		if rt.wasLive {
			m.Log.Add(ch, "check", "info", "stream went offline", "")
		}
		rt.seen, rt.wasLive = true, false
	}
	m.mu.Unlock()
	if after != nil {
		after()
	}
}

func (m *Manager) recorded(channelID, ref string) {
	if f := m.OnRecorded; f != nil {
		f(channelID, ref)
	}
}

func boolStr(b bool) string {
	if b {
		return "1"
	}
	return ""
}

// ChannelState is what the poller knows about a channel right now.
type ChannelState struct {
	Status    string
	LastCheck time.Time
	Since     time.Time // start of the running recording (zero = none)
}

// States returns the state of every channel that was seen by the poller, by ID.
func (m *Manager) States() map[string]ChannelState {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[string]ChannelState, len(m.rt))
	for id, rt := range m.rt {
		st := ChannelState{Status: rt.Status, LastCheck: rt.LastCheck}
		if rt.rec != nil {
			st.Since = rt.rec.Started
		}
		out[id] = st
	}
	return out
}

// ForceCheck makes the poller re-check the channel on its next tick.
func (m *Manager) ForceCheck(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if rt := m.rt[id]; rt != nil && !rt.checking {
		rt.LastCheck = time.Time{}
	}
}

// -------------------------------------------------------------- recording

func (m *Manager) EffectiveQuality(ch store.Channel) string {
	if ch.Quality != "" {
		return ch.Quality
	}
	if q := m.Store.Settings().DefaultQuality; q != "" {
		return q
	}
	return "best"
}

// StartRecording starts recording a channel (it must be live).
func (m *Manager) StartRecording(id string) error {
	ch, ok := m.Store.Channel(id)
	if !ok {
		return httpx.NewError(404, "channel not found")
	}
	m.mu.Lock()
	rt := m.rtLocked(id)
	if rt.rec != nil || rt.starting {
		m.mu.Unlock()
		return httpx.NewError(409, "already recording")
	}
	if m.quitting() {
		m.mu.Unlock()
		return httpx.NewError(503, "the panel is restarting")
	}
	rt.starting = true
	defer func() {
		m.mu.Lock()
		rt.starting = false
		m.mu.Unlock()
	}()
	rt.suppress = false
	rt.seen, rt.wasLive = true, true
	title, streamID := rt.Title, rt.StreamID
	streams, streamsAt := rt.Streams, rt.StreamsAt
	m.mu.Unlock()

	// Stream names (and therefore the frame rate) come from the last live check;
	// if that is stale, ask streamlink again so "720p" maps to 720p or 720p60.
	if len(streams) == 0 || time.Since(streamsAt) > 2*time.Minute {
		cctx, ccancel := context.WithTimeout(context.Background(), 45*time.Second)
		if res := m.Streamlink.Check(cctx, ch); res.Live {
			streams, streamID = res.Streams, res.StreamID
			if res.Title != "" {
				title = res.Title
			}
		}
		ccancel()
	}
	spec := m.EffectiveQuality(ch)
	choice := streamlink.ResolveQuality(spec, streams)
	log.Printf("[%s] quality %q -> %q (offered: %s)", store.StreamerName(ch), spec, choice.Arg, strings.Join(streams, ", "))
	m.Log.Add(ch, "record", "info", fmt.Sprintf("quality %q -> %q", spec, choice.Arg), "offered: "+strings.Join(streams, ", "))

	if err := fsutil.EnsureDir(m.Config.RecDir); err != nil {
		return err
	}
	quality := choice.Name
	if quality == "" {
		quality = spec
	}
	plugin := ch.Plugin
	if plugin == "" {
		plugin = store.DetectPlatform(ch.URL)
	}

	stream := choice.Name // "best" may be another picture size than before
	if stream == "best" || stream == "worst" {
		stream = streamlink.ExtremeStream(streams, stream == "best")
	}

	// The recording of the previous run goes on in the same file.
	old := m.takeWaiting(id)
	if old != nil {
		why := ""
		switch {
		case !sameStream(old.StreamID, streamID):
			why = "this is another stream"
		case old.Meta.Quality != quality || !sameStream(old.Stream, stream):
			why = fmt.Sprintf("the quality is different now (%s, was %s)", util.OrDefault(stream, quality), util.OrDefault(old.Stream, old.Meta.Quality))
		case !m.inTime(old):
			why = "too much time has passed since the restart"
		}
		if why != "" {
			m.finishWaiting(old, why)
			old = nil
		}
	}
	var act activeRec
	var out *os.File
	var gap time.Duration
	discard := func() { // nothing was started
		if old == nil {
			_ = os.Remove(filepath.Join(m.Config.RecDir, act.Tmp))
			return
		}
		out.Close()
		m.mu.Lock()
		m.waiting[id] = old
		m.mu.Unlock()
	}
	if old != nil {
		act = *old
		gap = max(time.Since(m.lastWrite(old)), 0)
		f, err := os.OpenFile(filepath.Join(m.Config.RecDir, act.Tmp), os.O_APPEND|os.O_WRONLY, 0o640)
		if err != nil {
			m.finishWaiting(old, err.Error())
			return err
		}
		out = f
	} else {
		tpl := ch.FilenameTemplate
		if tpl == "" {
			tpl = m.Store.Settings().DefaultTemplate
		}
		final, err := fsutil.ReserveName(m.Config.RecDir, expandTemplate(tpl, ch, title, time.Now()), ".ts")
		if err != nil {
			return err
		}
		act = activeRec{ID: ch.ID, URL: ch.URL, Stream: stream, Final: final, Tmp: strings.TrimSuffix(final, filepath.Ext(final)) + ".ts",
			Meta: RecMeta{ChannelID: ch.ID, Streamer: store.StreamerName(ch), Platform: plugin, Title: title, Quality: quality}}
	}
	act.Channel = ch
	if streamID != "" {
		act.StreamID = streamID
	}
	tmp, final := act.Tmp, act.Final

	args, cleanup, err := m.Streamlink.Args(ch)
	if err != nil {
		discard()
		return err
	}
	if old != nil {
		args = append(append(args, catchUp(ch, plugin, gap)...), "--stdout", ch.URL, choice.Arg)
	} else {
		args = append(args, "--force", "-o", filepath.Join(m.Config.RecDir, tmp), ch.URL, choice.Arg)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, m.Streamlink.Bin(), args...)
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGINT) }
	cmd.WaitDelay = 15 * time.Second
	tail := &util.TailBuf{}
	cmd.Stdout, cmd.Stderr = tail, tail
	part := recPart{Time: time.Now()}
	if old != nil {
		cmd.Stdout = out // the recorder appends by itself
		if fi, err := out.Stat(); err == nil {
			part.At = fi.Size()
		}
	}
	if err := cmd.Start(); err != nil {
		cancel()
		cleanup()
		discard()
		m.Log.Add(ch, "record", "error", "could not start streamlink", err.Error())
		return err
	}
	verb := "started"
	if old != nil {
		out.Close()
		verb = "continued"
		m.Log.Add(ch, "record", "info", "recording continued after a restart -> "+tmp, "interruption: "+gap.Round(time.Second).String())
	} else {
		act.Meta.Started = part.Time
		m.Counters.Inc("streamlink_studio_recordings_started_total")
		m.Log.Add(ch, "record", "info", "recording started -> "+tmp, "")
	}
	act.Parts = append(slices.Clone(act.Parts), part)
	act.PID = cmd.Process.Pid
	m.active.put(act)
	rec := &Rec{ChannelID: id, TmpName: tmp, Final: final, Started: act.Meta.Started, Quality: quality,
		cancel: cancel, done: make(chan struct{}), act: act, resumed: old != nil}
	m.meta.set([]string{tmp, final}, act.Meta)

	rec.chat = m.startChat(ch, rec)
	m.mu.Lock()
	rt = m.rtLocked(id)
	rt.rec = rec
	rt.Status = StatusRecording
	rt.Error = ""
	m.mu.Unlock()
	log.Printf("[%s] recording %s -> %s (%s)", store.StreamerName(ch), verb, tmp, quality)

	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		defer close(rec.done)
		werr := cmd.Wait()
		cleanup()
		cancel()
		m.awaitQuit(rec)
		m.finishRecording(ch, rec, werr, tail.String())
	}()
	return nil
}

func (m *Manager) finishRecording(ch store.Channel, rec *Rec, werr error, output string) {
	tmpPath := filepath.Join(m.Config.RecDir, rec.TmpName)
	size := int64(0)
	if fi, err := os.Stat(tmpPath); err == nil {
		size = fi.Size()
	}
	log.Printf("[%s] recording finished (%d bytes, err=%v)", store.StreamerName(ch), size, werr)
	if rec.chat != nil {
		rec.chat.Stop(size > 0)
	}
	if m.keepWaiting(ch, rec, size, output) {
		return
	}
	switch {
	case rec.stopped:
		m.Counters.Inc("streamlink_studio_recordings_finished_total", "result", "stopped")
		m.Log.Add(ch, "record", "info", fmt.Sprintf("recording stopped (%s)", util.FormatBytes(size)), output)
	case size == 0 && werr != nil:
		m.Counters.Inc("streamlink_studio_recordings_finished_total", "result", "failed")
		m.Log.Add(ch, "record", "error", "recording failed: "+werr.Error(), output)
	case werr != nil:
		m.Counters.Inc("streamlink_studio_recordings_finished_total", "result", "interrupted")
		m.Log.Add(ch, "record", "warn", fmt.Sprintf("streamlink exited with an error, %s kept: %v", util.FormatBytes(size), werr), output)
	default:
		m.Counters.Inc("streamlink_studio_recordings_finished_total", "result", "ok")
		m.Log.Add(ch, "record", "info", fmt.Sprintf("recording finished (%s)", util.FormatBytes(size)), output)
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
		msg := util.LastLine(output)
		if msg == "" {
			msg = werr.Error()
		}
		msg = eventlog.Redact(msg)
		rt.Error = msg
		rt.Status = StatusError
		if streamlink.LooksLikeAuthError(msg) {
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
			platform = store.DetectPlatform(ch.URL)
		}
		m.Notes.Notify("rec_failed", platform, map[string]string{"channel": store.StreamerName(ch), "channel_id": ch.ID, "error": failMsg}, ch.ID+"|"+failMsg)
	}
	if size == 0 {
		_ = os.Remove(tmpPath)
		m.meta.remove(rec.TmpName, rec.Final)
		m.active.remove(rec.TmpName)
		m.recorded(ch.ID, "")
		return
	}
	m.finalize(rec.act)
}

// chatWanted decides whether a recording of this channel captures chat.
func (m *Manager) chatWanted(ch store.Channel) (login string, formats []string) {
	plugin := ch.Plugin
	if plugin == "" {
		plugin = store.DetectPlatform(ch.URL)
	}
	if plugin != "twitch" {
		return "", nil
	}
	s := m.Store.Settings()
	switch ch.Chat {
	case "off":
		return "", nil
	case "on":
	default:
		if !s.ChatAll {
			return "", nil
		}
	}
	formats = s.ChatFormats
	if formats == nil {
		formats = []string{"txt"}
	}
	if len(formats) == 0 {
		return "", nil
	}
	return chat.TwitchLogin(ch.URL), formats
}

// startChat captures the chat next to the recording (nil = not wanted).
func (m *Manager) startChat(ch store.Channel, rec *Rec) *chat.Recorder {
	login, formats := m.chatWanted(ch)
	if login == "" {
		return nil
	}
	return chat.Start(chat.Options{Login: login, Streamer: store.StreamerName(ch), Start: rec.Started, Formats: formats,
		Dir: m.Config.RecDir, Stem: chat.Stem(rec.Final), Append: rec.resumed,
		OnChat:    func(room string, msg chat.Message) { m.Emotes.Seen(login, room, msg.Text, msg.TwitchEmotes()) },
		OnMessage: func() { m.Counters.Inc("streamlink_studio_chat_messages_total") },
		Log:       func(level, msg, detail string) { m.Log.Add(ch, "chat", level, msg, detail) }})
}

// StopRecording gracefully stops a recording (SIGINT, then kill after 15s).
func (m *Manager) StopRecording(id string) error {
	m.mu.Lock()
	rt := m.rt[id]
	if a := m.waiting[id]; a != nil && (rt == nil || rt.rec == nil) { // not continued yet
		delete(m.waiting, id)
		m.rtLocked(id).suppress = true
		m.mu.Unlock()
		m.finishWaiting(a, "stopped by the user")
		return nil
	}
	if rt == nil || rt.rec == nil {
		m.mu.Unlock()
		return httpx.NewError(409, "not recording")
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
	for _, a := range m.waiting {
		if a.Tmp == name || a.Final == name {
			return true
		}
	}
	return slices.ContainsFunc(m.unfinished, func(a activeRec) bool { return a.Tmp == name || a.Final == name })
}

// Shutdown stops all recordings and waits for background work. The recordings
// stay unfinished, the next start continues them (unless that is switched off).
func (m *Manager) Shutdown(timeout time.Duration) {
	m.quitOnce.Do(func() { close(m.quit) })
	resume := m.resumeLimit() > 0
	m.mu.Lock()
	for _, rt := range m.rt {
		if rt.rec != nil {
			rt.rec.stopped = rt.rec.stopped || !resume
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
	_ = os.Remove(store.CookiePath(m.Config.DataDir, id))
	return m.Store.DeleteChannel(id)
}
