// Package emotes keeps the pictures of chat emotes: those of Twitch and those of
// 7TV, BetterTTV and FrankerFaceZ. They are downloaded once into the data folder,
// so the browser never asks other sites, and a recording keeps its emotes after a
// channel has removed them.
package emotes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Karatells/streamlink-studio/internal/version"
)

const (
	maxImage   = 4 << 20
	maxList    = 16 << 20
	listsFresh = 6 * time.Hour    // how long the lists of a channel are used without asking again
	retryLists = 10 * time.Minute // after a service did not answer
	retryImage = 10 * time.Minute
	maxPending = 5000
	global     = "@global" // the lists for all channels; not a possible login
)

var (
	loginRe = regexp.MustCompile(`^[a-z0-9_]{1,40}$`)
	idRe    = regexp.MustCompile(`^[A-Za-z0-9_]{1,100}$`)
	roomRe  = regexp.MustCompile(`^[0-9]{1,20}$`)

	ErrNotFound = errors.New("no such emote")
)

// Where the lists come from, the later wins when two have the same name.
var sources = []string{"ffz", "bttv", "7tv"}

// list is everything known about one channel, in <dir>/sets/<login>.json.
type list struct {
	Room    string                       `json:"room,omitempty"` // the number of the channel on Twitch
	Updated time.Time                    `json:"updated"`
	Names   map[string]map[string]string `json:"names"` // source -> name -> id. Removed emotes stay: old recordings need them

	tried time.Time
	dirty bool
}

type Store struct {
	Base   string                                                  // tests: this address instead of all services
	RoomID func(ctx context.Context, login string) (string, error) // finds the number of a channel

	dir    string
	on     func() bool
	client *http.Client

	mu      sync.Mutex
	lists   map[string]*list
	loading map[string]chan struct{} // lists and pictures being fetched
	bad     map[string]time.Time     // pictures that could not be fetched
	have    map[string]bool          // pictures that are on the disk
	pending []string
	working bool
	saving  bool
	slots   chan struct{}
}

// Open uses dir for the pictures; on tells whether the user wants them.
func Open(dir string, on func() bool) *Store {
	return &Store{dir: dir, on: on,
		client: &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		lists:  map[string]*list{}, loading: map[string]chan struct{}{}, bad: map[string]time.Time{}, have: map[string]bool{}, slots: make(chan struct{}, 6)}
}

// ------------------------------------------------------------- pictures

func imageURLs(src, id string) []string {
	switch src {
	case "twitch":
		return []string{"https://static-cdn.jtvnw.net/emoticons/v2/" + id + "/default/dark/2.0"}
	case "7tv":
		return []string{"https://cdn.7tv.app/emote/" + id + "/2x.webp"}
	case "bttv":
		return []string{"https://cdn.betterttv.net/emote/" + id + "/2x.webp", "https://cdn.betterttv.net/emote/" + id + "/2x"}
	case "ffz":
		if n, ok := strings.CutSuffix(id, "a"); ok { // moving
			return []string{"https://cdn.frankerfacez.com/emote/" + n + "/animated/2", "https://cdn.frankerfacez.com/emote/" + n + "/animated/1"}
		}
		return []string{"https://cdn.frankerfacez.com/emote/" + id + "/2", "https://cdn.frankerfacez.com/emote/" + id + "/1"}
	}
	return nil
}

func imageType(b []byte) string {
	switch t := http.DetectContentType(b); t {
	case "image/png", "image/gif", "image/webp", "image/jpeg":
		return t
	}
	return ""
}

// Image returns a picture and its type, downloading it the first time.
func (s *Store) Image(ctx context.Context, src, id string) ([]byte, string, error) {
	urls := imageURLs(src, id)
	if urls == nil || !idRe.MatchString(id) {
		return nil, "", ErrNotFound
	}
	key, path := src+"/"+id, filepath.Join(s.dir, src, id)
	for {
		if b, err := os.ReadFile(path); err == nil {
			if t := imageType(b); t != "" {
				return b, t, nil
			}
		}
		s.mu.Lock()
		if !s.on() || time.Since(s.bad[key]) < retryImage {
			s.mu.Unlock()
			return nil, "", ErrNotFound
		}
		wait, busy := s.loading[key]
		if !busy {
			wait = make(chan struct{})
			s.loading[key] = wait
		}
		s.mu.Unlock()
		if busy {
			select {
			case <-wait:
				continue
			case <-ctx.Done():
				return nil, "", ctx.Err()
			}
		}
		b, err := s.download(ctx, urls, path)
		s.mu.Lock()
		delete(s.loading, key)
		if err == nil {
			s.have[key] = true
		} else if ctx.Err() == nil { // a closed page says nothing about the picture
			if len(s.bad) > 20000 {
				s.bad = map[string]time.Time{}
			}
			s.bad[key] = time.Now()
		}
		s.mu.Unlock()
		close(wait)
		if err != nil {
			return nil, "", err
		}
		return b, imageType(b), nil
	}
}

func (s *Store) download(ctx context.Context, urls []string, path string) (b []byte, err error) {
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	for _, u := range urls {
		if b, err = s.get(ctx, u, maxImage); err == nil {
			if imageType(b) == "" {
				err = ErrNotFound
				continue
			}
			break
		}
	}
	if err != nil {
		return nil, err
	}
	return b, writeFile(path, b)
}

// writeFile never leaves half a file under the name.
func writeFile(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return err
}

func (s *Store) get(ctx context.Context, u string, limit int64) ([]byte, error) {
	base := s.Base
	if base == "" {
		base = os.Getenv("STUDIO_EMOTES_API") // for tests
	}
	if base != "" {
		u = base + "/" + strings.TrimPrefix(u, "https://")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "streamlink-studio/"+version.Version)
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, ErrNotFound
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err == nil && int64(len(b)) > limit {
		err = errors.New("the answer is too large")
	}
	return b, err
}

// ------------------------------------------------------------- lists

func (s *Store) listPath(login string) string { return filepath.Join(s.dir, "sets", login+".json") }

func (s *Store) listLocked(login string) *list {
	l := s.lists[login]
	if l == nil {
		l = &list{}
		if b, err := os.ReadFile(s.listPath(login)); err == nil {
			_ = json.Unmarshal(b, l)
		}
		if l.Names == nil {
			l.Names = map[string]map[string]string{}
		}
		s.lists[login] = l
	}
	return l
}

func (l *list) put(src string, names map[string]string) {
	if l.Names[src] == nil {
		l.Names[src] = map[string]string{}
	}
	for n, id := range names {
		if n != "" && idRe.MatchString(id) && l.Names[src][n] != id {
			l.Names[src][n] = id
			l.dirty = true
		}
	}
}

// Names returns name -> "source/id" for the chat of a channel, asking the services when the lists are old.
func (s *Store) Names(ctx context.Context, login string) map[string]string {
	out := map[string]string{}
	if !loginRe.MatchString(login) || !s.on() {
		return out
	}
	var wg sync.WaitGroup
	for _, l := range []string{global, login} {
		wg.Add(1)
		go func() { defer wg.Done(); s.refresh(ctx, l) }()
	}
	wg.Wait()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, l := range []*list{s.listLocked(global), s.listLocked(login)} {
		for _, src := range append(append([]string{}, sources...), "twitch") {
			for n, id := range l.Names[src] {
				out[n] = src + "/" + id
			}
		}
	}
	return out
}

func (s *Store) staleLocked(login string) bool {
	l := s.listLocked(login)
	return time.Since(l.Updated) > listsFresh && time.Since(l.tried) > retryLists
}

func (s *Store) refresh(ctx context.Context, login string) {
	s.mu.Lock()
	if wait, busy := s.loading[login]; busy {
		s.mu.Unlock()
		select {
		case <-wait:
		case <-ctx.Done():
		}
		return
	}
	if !s.staleLocked(login) {
		s.mu.Unlock()
		return
	}
	done := make(chan struct{})
	s.loading[login] = done
	l := s.listLocked(login)
	l.tried = time.Now()
	room := l.Room
	s.mu.Unlock()

	// a page that was closed meanwhile must not spoil the answer for the next one
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 25*time.Second)
	defer cancel()
	if login != global && room == "" && s.RoomID != nil {
		if id, err := s.RoomID(ctx, login); err == nil && roomRe.MatchString(id) {
			room = id
		}
	}
	type answer struct {
		src   string
		names map[string]string
		err   error
	}
	ch := make(chan answer, len(sources))
	for _, src := range sources {
		go func() {
			n, err := s.fetchList(ctx, src, login, room)
			ch <- answer{src, n, err}
		}()
	}
	var got []answer
	ok := true
	for range sources {
		a := <-ch
		ok = ok && (a.err == nil || errors.Is(a.err, ErrNotFound)) // not found: the channel does not use the service
		got = append(got, a)
	}
	s.mu.Lock()
	for _, a := range got {
		l.put(a.src, a.names)
	}
	if l.Room == "" && room != "" {
		l.Room = room
	}
	if ok && (login == global || room != "") {
		l.Updated = time.Now()
	}
	l.dirty = true
	delete(s.loading, login)
	s.mu.Unlock()
	close(done)
	s.save()
}

// fetchList reads the emotes of a channel (or of all channels) from one service.
func (s *Store) fetchList(ctx context.Context, src, login, room string) (map[string]string, error) {
	all, out := login == global, map[string]string{}
	if !all && room == "" && src != "ffz" {
		return nil, errors.New("the channel is unknown")
	}
	read := func(u string, v any) error {
		b, err := s.get(ctx, u, maxList)
		if err != nil {
			return err
		}
		return json.Unmarshal(b, v)
	}
	switch src {
	case "7tv":
		type set struct {
			Emotes []struct{ ID, Name string }
		}
		var v struct {
			set
			Set *set `json:"emote_set"`
		}
		u := "https://7tv.io/v3/emote-sets/global"
		if !all {
			u = "https://7tv.io/v3/users/twitch/" + room
		}
		if err := read(u, &v); err != nil {
			return nil, err
		}
		if v.Set != nil {
			v.set = *v.Set
		}
		for _, e := range v.Emotes {
			out[e.Name] = e.ID
		}
	case "bttv":
		type emotes []struct{ ID, Code string }
		var lists []emotes
		if all {
			var v emotes
			if err := read("https://api.betterttv.net/3/cached/emotes/global", &v); err != nil {
				return nil, err
			}
			lists = append(lists, v)
		} else {
			var v struct{ ChannelEmotes, SharedEmotes emotes }
			if err := read("https://api.betterttv.net/3/cached/users/twitch/"+room, &v); err != nil {
				return nil, err
			}
			lists = append(lists, v.SharedEmotes, v.ChannelEmotes)
		}
		for _, l := range lists {
			for _, e := range l {
				out[e.Code] = e.ID
			}
		}
	case "ffz":
		var v struct {
			Default []int `json:"default_sets"`
			Sets    map[string]struct {
				Emoticons []struct {
					ID       int
					Name     string
					Animated map[string]any
				}
			}
		}
		u := "https://api.frankerfacez.com/v1/set/global"
		if !all {
			u = "https://api.frankerfacez.com/v1/room/" + login
		}
		if err := read(u, &v); err != nil {
			return nil, err
		}
		if all { // the answer also has sets that only some people may use
			def := map[string]bool{}
			for _, n := range v.Default {
				def[strconv.Itoa(n)] = true
			}
			for k := range v.Sets {
				if !def[k] {
					delete(v.Sets, k)
				}
			}
		}
		for _, set := range v.Sets {
			for _, e := range set.Emoticons {
				id := strconv.Itoa(e.ID)
				if len(e.Animated) > 0 {
					id += "a"
				}
				out[e.Name] = id
			}
		}
	}
	return out, nil
}

// save writes the changed lists.
func (s *Store) save() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for login, l := range s.lists {
		if !l.dirty {
			continue
		}
		if b, err := json.Marshal(l); err == nil && writeFile(s.listPath(login), b) == nil {
			l.dirty = false
		}
	}
}

// ------------------------------------------------------------- during a recording

// Seen is told about every message of a chat that is being recorded: the pictures are fetched
// while they surely exist. twitch has the emotes of Twitch in it, name -> id. It never waits.
func (s *Store) Seen(login, room, text string, twitch map[string]string) {
	if !loginRe.MatchString(login) || !s.on() {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	l, all := s.listLocked(login), s.listLocked(global)
	if l.Room == "" && roomRe.MatchString(room) {
		l.Room, l.tried = room, time.Time{}
	}
	for _, k := range []string{global, login} {
		if _, busy := s.loading[k]; !busy && s.staleLocked(k) {
			go s.refresh(context.Background(), k)
		}
	}
	l.put("twitch", twitch) // chats without the numbers of the emotes (.txt) use the names
	if l.dirty && !s.saving {
		s.saving = true
		time.AfterFunc(10*time.Second, func() {
			s.mu.Lock()
			s.saving = false
			s.mu.Unlock()
			s.save()
		})
	}
	for _, w := range strings.Fields(text) {
		if id := twitch[w]; id != "" {
			s.wantLocked("twitch/" + id)
			continue
		}
	found:
		for _, from := range []*list{l, all} {
			for i := len(sources) - 1; i >= 0; i-- {
				if id := from.Names[sources[i]][w]; id != "" {
					s.wantLocked(sources[i] + "/" + id)
					break found
				}
			}
		}
	}
}

func (s *Store) wantLocked(key string) {
	if s.have[key] || len(s.pending) >= maxPending || time.Since(s.bad[key]) < retryImage {
		return
	}
	s.have[key] = true // asked for; Image looks at the disk itself
	s.pending = append(s.pending, key)
	if !s.working {
		s.working = true
		go s.work()
	}
}

func (s *Store) work() {
	for {
		s.mu.Lock()
		if len(s.pending) == 0 {
			s.working, s.pending = false, nil
			s.mu.Unlock()
			return
		}
		key := s.pending[0]
		s.pending = s.pending[1:]
		s.mu.Unlock()
		src, id, _ := strings.Cut(key, "/")
		if _, _, err := s.Image(context.Background(), src, id); err != nil {
			s.mu.Lock()
			delete(s.have, key)
			s.mu.Unlock()
		}
	}
}
