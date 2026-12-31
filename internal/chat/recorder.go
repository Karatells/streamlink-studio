package chat

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Karatells/streamlink-studio/internal/util"
)

// ------------------------------------------------------------------ recorder

// Options describe one capture.
type Options struct {
	Login     string // Twitch login
	Streamer  string
	Start     time.Time // message times are relative to it
	Formats   []string
	Dir, Stem string // the files are <dir>/<stem>.chat.<format>
	Append    bool   // go on in the files of an interrupted recording
	OnMessage func()
	OnChat    func(room string, m Message) // may be nil. An empty message: only the number of the channel is known
	Log       func(level, msg, detail string)
}

type Recorder struct {
	o       Options
	formats map[string]bool

	cancel context.CancelFunc
	done   chan struct{}

	mu     sync.Mutex
	txt    *os.File
	jsonl  *bufio.Writer
	jf     *os.File
	sf     *os.File
	srt    srtWriter
	count  atomic.Int64
	lastAt atomic.Int64
	err    string
}

func ircAddr() (addr string, useTLS bool) {
	if v := os.Getenv("STUDIO_TWITCH_IRC"); v != "" { // tests / self-hosted relay: host:port, plain text
		return v, false
	}
	return "irc.chat.twitch.tv:6697", true
}

func Start(o Options) *Recorder {
	cr := &Recorder{o: o, formats: map[string]bool{}, done: make(chan struct{})}
	for _, f := range o.Formats {
		if ValidFormat(f) {
			cr.formats[f] = true
		}
	}
	// after a restart the chat goes on in the same files
	open := func(format, unit string) (*os.File, []byte) {
		if !cr.formats[format] {
			return nil, nil
		}
		f, old, err := openChat(filepath.Join(o.Dir, Name(o.Stem, format)), unit, o.Append)
		if err != nil {
			o.Log("warn", "cannot write the chat file", err.Error())
			return nil, nil
		}
		return f, old
	}
	have := 0
	var old []byte
	if cr.txt, old = open("txt", "\n"); cr.txt != nil {
		have = max(have, len(chatTxtLine.FindAllIndex(old, -1)))
		if len(old) == 0 {
			fmt.Fprintf(cr.txt, "# Chat of %s (twitch.tv/%s), recording started %s\n# Times are relative to the start of the recording.\n\n",
				o.Streamer, o.Login, o.Start.Format(time.RFC3339))
		}
	}
	if cr.jf, old = open("jsonl", "\n"); cr.jf != nil {
		have = max(have, bytes.Count(old, []byte("\n")))
		cr.jsonl = bufio.NewWriter(cr.jf)
	}
	if cr.sf, old = open("srt", "\n\n"); cr.sf != nil {
		cr.srt.n = bytes.Count(old, []byte("\n\n"))
		have = max(have, cr.srt.n)
	}
	cr.count.Store(int64(have))
	ctx, cancel := context.WithCancel(context.Background())
	cr.cancel = cancel
	go func() {
		defer close(cr.done)
		cr.run(ctx)
	}()
	o.Log("info", "chat capture started: #"+o.Login, "")
	return cr
}

// openChat opens a chat file for writing. keep = append to what is there: a last
// entry cut off by a crash is dropped (every entry ends with unit).
func openChat(path, unit string, keep bool) (*os.File, []byte, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0o640)
	if err != nil {
		return nil, nil, err
	}
	var old []byte
	if keep {
		old, err = io.ReadAll(f)
		if i := bytes.LastIndex(old, []byte(unit)); i >= 0 {
			old = old[:i+len(unit)]
		} else {
			old = nil
		}
	}
	if err == nil {
		err = f.Truncate(int64(len(old)))
	}
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	return f, old, nil
}

func (cr *Recorder) add(msg Message) {
	cr.mu.Lock()
	defer cr.mu.Unlock()
	if cr.txt != nil {
		_, _ = cr.txt.WriteString(msg.TxtLine())
	}
	if cr.jsonl != nil {
		if b, err := json.Marshal(msg); err == nil {
			cr.jsonl.Write(b)
			cr.jsonl.WriteByte('\n')
		}
	}
	if cr.sf != nil {
		_ = cr.srt.add(cr.sf, msg)
	}
	cr.count.Add(1)
	cr.lastAt.Store(time.Now().Unix())
	cr.o.OnMessage()
}

func (cr *Recorder) flush() {
	cr.mu.Lock()
	defer cr.mu.Unlock()
	if cr.jsonl != nil {
		_ = cr.jsonl.Flush()
	}
}

func (cr *Recorder) run(ctx context.Context) {
	backoff := 2 * time.Second
	tick := time.NewTicker(5 * time.Second) // keep the jsonl reasonably fresh on disk
	defer tick.Stop()
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				cr.flush()
			}
		}
	}()
	for ctx.Err() == nil {
		began := time.Now()
		err := cr.session(ctx)
		if ctx.Err() != nil {
			return
		}
		cr.mu.Lock()
		if err != nil {
			cr.err = err.Error()
		}
		cr.mu.Unlock()
		if time.Since(began) > time.Minute {
			backoff = 2 * time.Second
		}
		util.Sleep(ctx, backoff+time.Duration(rand.Intn(1000))*time.Millisecond)
		if backoff < 30*time.Second {
			backoff *= 2
		}
	}
}

func dialIRC(ctx context.Context) (net.Conn, error) {
	addr, useTLS := ircAddr()
	d := net.Dialer{Timeout: 15 * time.Second}
	if useTLS {
		return (&tls.Dialer{NetDialer: &d, Config: &tls.Config{MinVersion: tls.VersionTLS12}}).DialContext(ctx, "tcp", addr)
	}
	return d.DialContext(ctx, "tcp", addr)
}

// session holds one IRC connection until it breaks.
func (cr *Recorder) session(ctx context.Context) error {
	conn, err := dialIRC(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	go func() { <-ctx.Done(); conn.Close() }()
	send := func(f string, a ...any) {
		_ = conn.SetWriteDeadline(time.Now().Add(15 * time.Second))
		fmt.Fprintf(conn, f+"\r\n", a...)
	}
	send("CAP REQ :twitch.tv/tags twitch.tv/commands")
	send("PASS SCHMOOPIIE") // anonymous, read-only
	send("NICK justinfan%d", 10000+rand.Intn(80000))
	send("JOIN #%s", cr.o.Login)
	r := bufio.NewReaderSize(conn, 16*1024)
	for {
		_ = conn.SetReadDeadline(time.Now().Add(10 * time.Minute)) // Twitch pings every few minutes
		line, err := r.ReadString('\n')
		if err != nil {
			return err
		}
		if len(line) > 8192 {
			continue
		}
		tags, prefix, cmd, params := parseIRC(line)
		switch cmd {
		case "PING":
			send("PONG :%s", strings.Join(params, " "))
		case "RECONNECT":
			return fmt.Errorf("server asked to reconnect")
		case "PRIVMSG", "USERNOTICE":
			if msg, ok := toMsg(tags, prefix, cmd, params, cr.o.Start); ok {
				cr.add(msg)
				if cr.o.OnChat != nil {
					cr.o.OnChat(tags["room-id"], msg)
				}
			}
		case "ROOMSTATE":
			if cr.o.OnChat != nil {
				cr.o.OnChat(tags["room-id"], Message{})
			}
		}
	}
}

// Count is the number of messages saved so far.
func (cr *Recorder) Count() int64 {
	if cr == nil {
		return 0
	}
	return cr.count.Load()
}

// Stop ends the capture and writes the final files. keep=false deletes them.
func (cr *Recorder) Stop(keep bool) {
	cr.cancel()
	<-cr.done
	cr.mu.Lock()
	defer cr.mu.Unlock()
	if cr.jsonl != nil {
		_ = cr.jsonl.Flush()
	}
	if cr.txt != nil {
		cr.txt.Close()
	}
	if cr.jf != nil {
		cr.jf.Close()
	}
	if cr.sf != nil {
		cr.sf.Close()
	}
	n := cr.count.Load()
	if !keep || n == 0 { // nothing worth keeping
		for _, f := range Formats {
			_ = os.Remove(filepath.Join(cr.o.Dir, Name(cr.o.Stem, f)))
		}
	}
	if keep && n > 0 {
		cr.o.Log("info", fmt.Sprintf("chat saved: %d messages", n), "")
	} else if keep && cr.err != "" {
		cr.o.Log("warn", "no chat messages were captured", cr.err)
	}
}
