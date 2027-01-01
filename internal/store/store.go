// Package store keeps the channels and settings in studio.json.
package store

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Channel is a monitored stream source. Secrets are persisted here but are
// never sent to the browser (see studio.ChannelView).
type Channel struct {
	ID               string    `json:"id"`
	URL              string    `json:"url"`
	Name             string    `json:"name"`
	Plugin           string    `json:"plugin"`
	Quality          string    `json:"quality"`
	AutoRecord       bool      `json:"auto_record"`
	CheckInterval    int       `json:"check_interval"` // seconds, 0 = default
	FilenameTemplate string    `json:"filename_template"`
	AuthMode         string    `json:"auth_mode"` // "global" | "custom"
	OAuthToken       string    `json:"oauth_token"`
	PatreonSession   string    `json:"patreon_session"` // own session_id; empty = the one from Settings
	DisableAds       bool      `json:"disable_ads"`
	LowLatency       bool      `json:"low_latency"`
	HasCookies       bool      `json:"has_cookies"`
	Proxy            string    `json:"proxy"`
	Headers          string    `json:"headers"`
	Email            string    `json:"email"`
	Password         string    `json:"password"`
	ExtraArgs        string    `json:"extra_args"`
	Chat             string    `json:"chat"` // "" = global default, "on", "off" (Twitch only)
	CreatedAt        time.Time `json:"created_at"`
}

// Settings holds global defaults and global credentials.
type Settings struct {
	TwitchToken     string   `json:"twitch_token"`
	PatreonSession  string   `json:"patreon_session"` // session_id cookie of patreon.com
	HasCookies      bool     `json:"has_cookies"`
	Proxy           string   `json:"proxy"`
	DefaultQuality  string   `json:"default_quality"`
	DefaultInterval int      `json:"default_interval"`
	DefaultTemplate string   `json:"default_template"`
	RemuxAfter      bool     `json:"remux_after"`
	ResumeMinutes   *int     `json:"resume_minutes,omitempty"` // continue a recording this long after a restart (nil = default, 0 = off)
	StreamlinkBin   string   `json:"streamlink_bin"`
	FFmpegBin       string   `json:"ffmpeg_bin"`
	UpdateChannel   string   `json:"update_channel"`   // "" = the channel the program was installed from
	UpdateCheckOff  bool     `json:"update_check_off"` // automatic checks disabled
	NotifyOff       []string `json:"notify_off"`       // muted notification types
	GotifyOn        bool     `json:"gotify_on"`
	GotifyURL       string   `json:"gotify_url"`
	GotifyToken     string   `json:"gotify_token"`
	GotifyTypes     []string `json:"gotify_types"` // nil = all types
	GotifyLang      string   `json:"gotify_lang"`
	// Telegram bot: notifications and remote control for the listed users only.
	TelegramOn      bool     `json:"telegram_on"`
	TelegramToken   string   `json:"telegram_token"`
	TelegramUsers   []int64  `json:"telegram_users"`   // allowed Telegram user IDs
	TelegramControl bool     `json:"telegram_control"` // false = read-only bot
	TelegramTypes   []string `json:"telegram_types"`   // nil = all notification types
	TelegramLang    string   `json:"telegram_lang"`
	TelegramAppURL  string   `json:"telegram_app_url"` // HTTPS address of the panel for the Mini App, "" = no Mini App

	// Storage rules for the Recordings list (0 = off).
	RetainDays    int    `json:"retain_days"`     // delete recordings older than this
	RetainMaxGB   int    `json:"retain_max_gb"`   // keep the folder below this size, oldest first
	MinFreeGB     int    `json:"min_free_gb"`     // warn (or clean) when free space is lower
	MinFreeAction string `json:"min_free_action"` // "warn" | "clean"
	RetainAuto    bool   `json:"retain_auto"`     // apply the rules automatically
	TrashDays     int    `json:"trash_days"`      // how long deleted videos can be restored (0 = default)
	DeleteMode    string `json:"delete_mode"`     // what the UI does on delete: "" = ask, "trash", "purge"

	WatchHistoryOff bool `json:"watch_history_off"` // do not remember where watching stopped

	// Chat capture while recording (Twitch).
	ChatAll     bool     `json:"chat_all"`     // capture chat of every Twitch channel by default
	ChatFormats []string `json:"chat_formats"` // txt, jsonl, srt; nil = ["txt"]
	// ChatEmotesOff: do not download the pictures of emotes, show their names
	ChatEmotesOff bool `json:"chat_emotes_off"`

	// FTP / FTPS server for the Saved file manager.
	FTPOn         bool   `json:"ftp_on"`
	FTPPort       int    `json:"ftp_port"`
	FTPUser       string `json:"ftp_user"`
	FTPPass       string `json:"ftp_pass"`
	FTPReadOnly   bool   `json:"ftp_readonly"`
	FTPRequireTLS bool   `json:"ftp_require_tls"`
	FTPPassive    string `json:"ftp_passive"`   // "50000-50100"; empty = any port
	FTPPublicIP   string `json:"ftp_public_ip"` // announced in PASV replies (NAT)
	// Compression defaults (manual dialog) and the automatic rule.
	CompressCodec    string `json:"compress_codec"`     // h264 | h265
	CompressLevel    string `json:"compress_level"`     // light | balanced | strong
	CompressHeight   int    `json:"compress_height"`    // 0 = keep resolution
	CompressAutoDays int    `json:"compress_auto_days"` // 0 = off; otherwise compress files older than N days
}

type storeData struct {
	Channels []Channel `json:"channels"`
	Settings Settings  `json:"settings"`
}

// Store is a small JSON-file database (atomic writes, mutex-protected).
type Store struct {
	mu   sync.RWMutex
	path string
	data storeData
}

func defaultSettings() Settings {
	return Settings{
		DefaultQuality:  "best",
		DefaultInterval: 60,
		DefaultTemplate: "{streamer}_{date}_{time}.mp4",
		RemuxAfter:      true,
	}
}

func Open(path string) (*Store, error) {
	s := &Store{path: path}
	b, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		s.data.Settings = defaultSettings()
		return s, s.saveLocked()
	case err != nil:
		return nil, err
	}
	if err := json.Unmarshal(b, &s.data); err != nil {
		return nil, err
	}
	if s.data.Settings.DefaultQuality == "" {
		s.data.Settings.DefaultQuality = "best"
	}
	if s.data.Settings.DefaultInterval < 15 {
		s.data.Settings.DefaultInterval = 60
	}
	if s.data.Settings.DefaultTemplate == "" {
		s.data.Settings.DefaultTemplate = "{streamer}_{date}_{time}.mp4"
	}
	return s, nil
}

func (s *Store) saveLocked() error {
	b, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func NewID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (s *Store) Channels() []Channel {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]Channel(nil), s.data.Channels...)
}

func (s *Store) Channel(id string) (Channel, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, c := range s.data.Channels {
		if c.ID == id {
			return c, true
		}
	}
	return Channel{}, false
}

// PutChannel inserts or replaces a channel.
func (s *Store) PutChannel(c Channel) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Channels {
		if s.data.Channels[i].ID == c.ID {
			s.data.Channels[i] = c
			return s.saveLocked()
		}
	}
	s.data.Channels = append(s.data.Channels, c)
	return s.saveLocked()
}

func (s *Store) DeleteChannel(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.data.Channels[:0:0]
	for _, c := range s.data.Channels {
		if c.ID != id {
			out = append(out, c)
		}
	}
	s.data.Channels = out
	return s.saveLocked()
}

func (s *Store) Settings() Settings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.data.Settings
}

func (s *Store) SetSettings(st Settings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.Settings = st
	return s.saveLocked()
}

// Restore replaces the settings and puts all these channels in at once. The state
// before it stays in <file>.before-restore.
func (s *Store) Restore(st Settings, chs []Channel) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if b, err := os.ReadFile(s.path); err == nil {
		if err := os.WriteFile(s.path+".before-restore", b, 0o600); err != nil {
			return err
		}
	}
	old := s.data
	s.data.Settings = st
	s.data.Channels = append([]Channel(nil), old.Channels...)
next:
	for _, c := range chs {
		for i := range s.data.Channels {
			if s.data.Channels[i].ID == c.ID {
				s.data.Channels[i] = c
				continue next
			}
		}
		s.data.Channels = append(s.data.Channels, c)
	}
	if err := s.saveLocked(); err != nil {
		s.data = old
		return err
	}
	return nil
}

func CookiePath(dataDir, id string) string {
	return filepath.Join(dataDir, "cookies", id+".txt")
}
