package listen

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Karatells/streamlink-studio/internal/fsutil"
)

const (
	tick      = 5 * time.Second
	trialTime = 10 * time.Minute
)

// Errors of a change, as codes that the page translates.
var (
	ErrPort    = errors.New("listen_port")
	ErrHost    = errors.New("listen_host")
	ErrBusy    = errors.New("listen_busy")
	ErrDenied  = errors.New("listen_denied")
	ErrMissing = errors.New("listen_missing")
	ErrFailed  = errors.New("listen_failed")
)

// Server serves the panel on the chosen addresses.
type Server struct {
	srv     *http.Server
	file    string
	env     string
	log     func(level, msg string)
	timeout time.Duration // of a trial

	mu        sync.Mutex
	cur       Config
	fromPanel bool
	trial     *Config // waits until somebody opens the panel there
	until     time.Time
	open      map[string]*listener
	problems  map[string]error
	missing   []string
	closed    bool
}

// New prepares the server; env is STUDIO_ADDR.
func New(h http.Handler, dataDir, env string, log func(level, msg string)) (*Server, error) {
	c, panel, err := Load(dataDir, env)
	if err != nil {
		return nil, err
	}
	return &Server{srv: &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second}, file: filepath.Join(dataDir, fileName), env: env, log: log,
		timeout: trialTime, cur: c, fromPanel: panel, open: map[string]*listener{}, problems: map[string]error{}}, nil
}

// Start opens the addresses. It fails only if nothing can be opened and waiting
// will not help; a device that is not there yet is waited for.
func (s *Server) Start(ctx context.Context) error {
	s.mu.Lock()
	s.sync()
	n := len(s.open)
	var bad error
	for a, err := range s.problems {
		if !errors.Is(err, syscall.EADDRNOTAVAIL) {
			bad = errors.New(a + ": " + err.Error())
		}
	}
	s.mu.Unlock()
	if n == 0 && bad != nil {
		return bad
	}
	go func() {
		t := time.NewTicker(tick)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				s.mu.Lock()
				s.sync()
				s.mu.Unlock()
			}
		}
	}()
	return nil
}

// Shutdown closes everything and waits for the requests that are being answered.
func (s *Server) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	return s.srv.Shutdown(ctx)
}

// sync opens what is wanted and closes the rest.
func (s *Server) sync() {
	if s.closed {
		return
	}
	if s.trial != nil && time.Now().After(s.until) {
		s.trial = nil
		s.log("info", "the new address of the panel was not opened in time, the old one stays")
	}
	want, missing := s.cur.targets()
	if s.trial != nil {
		more, _ := s.trial.targets()
		want = append(want, more...)
	}
	// An address is part of "every network" on the same port and cannot be opened beside it.
	want = slices.DeleteFunc(want, func(a string) bool {
		_, port, _ := net.SplitHostPort(a)
		return !strings.HasPrefix(a, ":") && slices.Contains(want, ":"+port)
	})
	problems := map[string]error{}
	try := func(last bool) {
		for _, a := range want {
			if s.open[a] != nil || !last && s.blocked(a) {
				continue
			}
			ln, err := net.Listen("tcp", a)
			if err != nil {
				problems[a] = err
				continue
			}
			delete(problems, a)
			l := &listener{Listener: ln, conns: map[net.Conn]bool{}}
			s.open[a] = l
			go s.serve(a, l)
			s.log("info", "the panel is open at "+a)
		}
	}
	try(false)
	for a, l := range s.open {
		if !slices.Contains(want, a) {
			delete(s.open, a)
			l.stop()
			s.log("info", "the panel is closed at "+a)
		}
	}
	try(true)
	for a, err := range problems {
		if s.problems[a] == nil {
			s.log("warn", "the panel cannot be opened at "+a+": "+err.Error())
		}
	}
	for _, h := range missing {
		if !slices.Contains(s.missing, h) {
			s.log("warn", "no address on "+h+", the panel waits for it")
		}
	}
	s.problems, s.missing = problems, missing
}

// blocked: an open listener on the same port has to be closed before this one.
func (s *Server) blocked(addr string) bool {
	host, port, _ := net.SplitHostPort(addr)
	for a := range s.open {
		h, p, _ := net.SplitHostPort(a)
		if p == port && (h == anyHost || host == anyHost) {
			return true
		}
	}
	return false
}

func (s *Server) serve(addr string, l *listener) {
	_ = s.srv.Serve(l)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.open[addr] == l { // it broke by itself: the next sync opens it again
		delete(s.open, addr)
		l.stop()
	}
}

// Local is the address of the panel that a request came to.
func Local(r *http.Request) netip.AddrPort {
	a, _ := r.Context().Value(http.LocalAddrContextKey).(net.Addr)
	if a == nil {
		return netip.AddrPort{}
	}
	p, _ := netip.ParseAddrPort(a.String())
	return p
}

// Set changes the addresses. If the person who asks would lose the connection,
// the old addresses stay until the panel is opened at a new one (see Seen).
func (s *Server) Set(c Config, from netip.AddrPort) error {
	if c.Port < 1 || c.Port > 65535 {
		return ErrPort
	}
	hosts, err := cleanHosts(c.Hosts)
	if err != nil || c.Hosts != nil && len(c.Hosts) == 0 {
		return ErrHost
	}
	c.Hosts = hosts
	s.mu.Lock()
	defer s.mu.Unlock()
	addrs, missing := c.targets()
	if len(addrs) == 0 && len(missing) > 0 {
		return ErrMissing
	}
	old, oldPanel, covered := s.cur, s.fromPanel, covers(addrs, from)
	s.trial = nil
	if covered {
		s.cur, s.fromPanel = c, true
	} else {
		s.trial, s.until = &c, time.Now().Add(s.timeout)
	}
	s.sync()
	err = nil
	for _, a := range addrs {
		if e := s.problems[a]; e != nil {
			err = code(e)
		}
	}
	if err == nil && covered {
		err = s.save()
	}
	if err != nil {
		s.cur, s.fromPanel, s.trial = old, oldPanel, nil
		s.sync()
	}
	return err
}

func code(err error) error {
	switch {
	case errors.Is(err, syscall.EADDRINUSE):
		return ErrBusy
	case errors.Is(err, syscall.EACCES):
		return ErrDenied
	case errors.Is(err, syscall.EADDRNOTAVAIL):
		return ErrMissing
	}
	return ErrFailed
}

func (s *Server) save() error {
	b, err := json.Marshal(saved{s.cur, s.env})
	if err != nil {
		return err
	}
	return fsutil.WriteAtomic(s.file, b)
}

// Seen is told about every signed-in request. The first one that comes to a new
// address proves that it works, and the old addresses are closed.
func (s *Server) Seen(from netip.AddrPort) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.trial == nil {
		return
	}
	if addrs, _ := s.trial.targets(); !covers(addrs, from) {
		return
	}
	old, oldPanel := s.cur, s.fromPanel
	s.cur, s.fromPanel, s.trial = *s.trial, true, nil
	if err := s.save(); err != nil {
		s.cur, s.fromPanel = old, oldPanel
		s.log("error", "cannot save the address of the panel: "+err.Error())
	}
	s.sync()
}

// Cancel drops a change that waits to be confirmed.
func (s *Server) Cancel() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.trial = nil
	s.sync()
}

// Trial describes a change that waits.
type Trial struct {
	Config
	Addrs []string  `json:"addrs"` // where the panel has to be opened
	Until time.Time `json:"until"`
}

// Status is the state for the settings page. Hosts is null for every network.
type Status struct {
	Config
	FromPanel bool     `json:"from_panel"` // otherwise from STUDIO_ADDR
	Open      []string `json:"open"`
	Missing   []string `json:"missing"` // chosen, but without an address now
	Devices   []Device `json:"devices"`
	Trial     *Trial   `json:"trial,omitempty"`
}

func (s *Server) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := Status{Config: s.cur, FromPanel: s.fromPanel, Open: []string{}, Missing: append([]string{}, s.missing...), Devices: Devices()}
	for a := range s.open {
		st.Open = append(st.Open, a)
	}
	sort.Strings(st.Open)
	if s.trial != nil {
		addrs, _ := s.trial.targets()
		st.Trial = &Trial{*s.trial, addrs, s.until}
	}
	return st
}

// listener remembers its connections: when an address is closed, those that are
// still open through it must not go on.
type listener struct {
	net.Listener
	mu    sync.Mutex
	conns map[net.Conn]bool
}

type conn struct {
	net.Conn
	l *listener
}

func (l *listener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	w := &conn{c, l}
	l.mu.Lock()
	l.conns[w] = true
	l.mu.Unlock()
	return w, nil
}

func (c *conn) Close() error {
	c.l.mu.Lock()
	delete(c.l.conns, c)
	c.l.mu.Unlock()
	return c.Conn.Close()
}

func (l *listener) stop() {
	_ = l.Listener.Close()
	time.AfterFunc(2*time.Second, func() { // the answer to the request that changed it gets through
		l.mu.Lock()
		cs := make([]net.Conn, 0, len(l.conns))
		for c := range l.conns {
			cs = append(cs, c)
		}
		l.mu.Unlock()
		for _, c := range cs {
			_ = c.Close()
		}
	})
}
