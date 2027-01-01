package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/Karatells/streamlink-studio/internal/fsutil"
	"github.com/Karatells/streamlink-studio/internal/store"
)

// What everybody on the list chooses for themselves. The settings of the panel
// say what the bot may send at all, a person can only take less of it.

const (
	modeSound  = "sound"
	modeSilent = "silent"
	modeOff    = "off"
)

type person struct {
	Lang  string            `json:"lang,omitempty"`  // "" = the language of the settings
	Quiet string            `json:"quiet,omitempty"` // "23-8", in the time of the server
	Modes map[string]string `json:"modes,omitempty"` // by group; missing = its default
}

type noteGroup struct {
	id, def string
	types   []string
}

var noteGroups = []noteGroup{
	{"live", modeSound, []string{"stream_live"}},
	{"ready", modeSound, []string{"stream_ended"}},
	{"errors", modeSound, []string{"rec_failed", "auth_error", "job_failed"}},
	{"jobs", modeSilent, []string{"job_started", "job_done"}},
	{"space", modeSound, []string{"disk_low", "cleanup_done"}},
	{"update", modeSilent, []string{"update_available"}},
}

var quietChoices = []string{"", "22-7", "23-8", "0-9"}

func groupOf(typ string) *noteGroup {
	for i := range noteGroups {
		if slices.Contains(noteGroups[i].types, typ) || noteGroups[i].id == typ {
			return &noteGroups[i]
		}
	}
	return nil
}

type people struct {
	mu   sync.Mutex
	path string
	data map[string]person
}

func openPeople(dir string) *people {
	p := &people{path: filepath.Join(dir, "telegram_people.json"), data: map[string]person{}}
	if b, err := os.ReadFile(p.path); err == nil {
		_ = json.Unmarshal(b, &p.data)
	}
	if p.data == nil {
		p.data = map[string]person{}
	}
	return p
}

func (p *people) get(uid int64) person {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.data[strconv.FormatInt(uid, 10)]
}

func (p *people) change(uid int64, f func(*person)) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	k := strconv.FormatInt(uid, 10)
	x := p.data[k]
	m := map[string]string{}
	for a, b := range x.Modes {
		m[a] = b
	}
	x.Modes = m
	f(&x)
	p.data[k] = x
	b, err := json.Marshal(p.data)
	if err != nil {
		return err
	}
	return fsutil.WriteAtomic(p.path, b)
}

// mode is what a person gets of a group: the settings of the panel come first.
func (t *Bot) mode(s store.Settings, uid int64, g *noteGroup) string {
	if g == nil || !slices.ContainsFunc(g.types, func(ty string) bool { return tgTypeOn(s, ty) }) {
		return modeOff
	}
	switch m := t.who.get(uid).Modes[g.id]; m {
	case modeSound, modeSilent, modeOff:
		return m
	}
	return g.def
}

// silent reports whether a message of this mode comes without a sound right now.
func (t *Bot) silent(uid int64, mode string) bool {
	return mode != modeSound || quietAt(t.who.get(uid).Quiet, time.Now())
}

func quietAt(spec string, now time.Time) bool {
	var from, to int
	if n, _ := fmt.Sscanf(spec, "%d-%d", &from, &to); n != 2 {
		return false
	}
	h := now.Hour()
	if from <= to {
		return h >= from && h < to
	}
	return h >= from || h < to
}

// as returns the settings in the language of a person.
func (t *Bot) as(s store.Settings, uid int64) store.Settings {
	if l := t.who.get(uid).Lang; l != "" {
		s.TelegramLang = l
	}
	return s
}

// setChatCommands shows the menu of commands to one person in their language.
func (t *Bot) setChatCommands(ctx context.Context, s store.Settings, uid int64) {
	_ = t.call(ctx, s.TelegramToken, "setMyCommands", map[string]any{"commands": t.commandList(s),
		"scope": map[string]any{"type": "chat", "chat_id": uid}}, nil, 15*time.Second)
}

// People returns what everybody has chosen, for a backup.
func (t *Bot) People() map[string]person {
	t.who.mu.Lock()
	defer t.who.mu.Unlock()
	out := map[string]person{}
	for k, p := range t.who.data {
		out[k] = p
	}
	return out
}

// SetPeople puts the choices from a backup in place of those of the same people.
func (t *Bot) SetPeople(raw json.RawMessage) error {
	in := map[string]person{}
	if err := json.Unmarshal(raw, &in); err != nil {
		return err
	}
	for k, x := range in {
		uid, err := strconv.ParseInt(k, 10, 64)
		if err != nil || uid <= 0 {
			continue
		}
		if x.Lang != "" && !slices.Contains(languages, x.Lang) {
			x.Lang = ""
		}
		if !slices.Contains(quietChoices, x.Quiet) {
			x.Quiet = ""
		}
		if err := t.who.change(uid, func(p *person) { *p = x }); err != nil {
			return err
		}
	}
	return nil
}
