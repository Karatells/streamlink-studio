package studio

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Karatells/streamlink-studio/internal/httpx"
	"github.com/Karatells/streamlink-studio/internal/store"
	"github.com/Karatells/streamlink-studio/internal/streamlink"
)

// ChannelView is a channel as the panel shows it: its settings without secrets and its state.
type ChannelView struct {
	ID               string `json:"id"`
	URL              string `json:"url"`
	Name             string `json:"name"`
	DisplayName      string `json:"display_name"`
	Plugin           string `json:"plugin"`
	Quality          string `json:"quality"`
	AutoRecord       bool   `json:"auto_record"`
	CheckInterval    int    `json:"check_interval"`
	FilenameTemplate string `json:"filename_template"`
	AuthMode         string `json:"auth_mode"`
	DisableAds       bool   `json:"disable_ads"`
	LowLatency       bool   `json:"low_latency"`
	Proxy            string `json:"proxy"`
	Headers          string `json:"headers"`
	Email            string `json:"email"`
	ExtraArgs        string `json:"extra_args"`
	HasToken         bool   `json:"has_token"`
	HasPatreon       bool   `json:"has_patreon_session"`
	HasPassword      bool   `json:"has_password"`
	HasCookies       bool   `json:"has_cookies"`
	AuthActive       bool   `json:"auth_active"`
	Chat             string `json:"chat"`

	Status           string     `json:"status"`
	Error            string     `json:"error,omitempty"`
	Title            string     `json:"title,omitempty"`
	LastCheck        *time.Time `json:"last_check,omitempty"`
	RecordingSince   *time.Time `json:"recording_since,omitempty"`
	RecordingQuality string     `json:"recording_quality,omitempty"`
	RecordingFile    string     `json:"recording_file,omitempty"`
	RecordingSize    int64      `json:"recording_size,omitempty"`
	ChatMessages     *int64     `json:"chat_messages,omitempty"` // set while chat is being captured
}

// View describes a channel and what happens with it right now.
func (m *Manager) View(ch store.Channel) ChannelView {
	v := ChannelView{
		ID: ch.ID, URL: ch.URL, Name: ch.Name, DisplayName: store.StreamerName(ch), Plugin: ch.Plugin,
		Quality: ch.Quality, AutoRecord: ch.AutoRecord, CheckInterval: ch.CheckInterval,
		FilenameTemplate: ch.FilenameTemplate, AuthMode: ch.AuthMode, DisableAds: ch.DisableAds,
		LowLatency: ch.LowLatency, Proxy: ch.Proxy, Headers: ch.Headers, Email: ch.Email,
		ExtraArgs: ch.ExtraArgs, HasToken: ch.OAuthToken != "", HasPatreon: ch.PatreonSession != "", HasPassword: ch.Password != "",
		HasCookies: ch.HasCookies, AuthActive: m.Streamlink.AuthActive(ch), Status: StatusOffline, Chat: ch.Chat,
	}
	if v.Plugin == "" {
		v.Plugin = store.DetectPlatform(ch.URL)
	}
	m.mu.Lock()
	if rt := m.rt[ch.ID]; rt != nil {
		v.Status, v.Error, v.Title = rt.Status, rt.Error, rt.Title
		if !rt.LastCheck.IsZero() {
			t := rt.LastCheck
			v.LastCheck = &t
		}
		if rt.rec != nil {
			t := rt.rec.Started
			v.RecordingSince = &t
			v.RecordingFile = rt.rec.TmpName
			v.RecordingQuality = rt.rec.Quality
			if rt.rec.chat != nil {
				n := rt.rec.chat.Count()
				v.ChatMessages = &n
			}
		}
	}
	m.mu.Unlock()
	if v.RecordingFile != "" {
		if fi, err := os.Stat(filepath.Join(m.Config.RecDir, v.RecordingFile)); err == nil {
			v.RecordingSize = fi.Size()
		}
	}
	return v
}

// ChannelInput holds the fields of a channel that a request changes (nil = keep).
type ChannelInput struct {
	ID               string  `json:"id"`
	URL              *string `json:"url"`
	Name             *string `json:"name"`
	Quality          *string `json:"quality"`
	AutoRecord       *bool   `json:"auto_record"`
	CheckInterval    *int    `json:"check_interval"`
	FilenameTemplate *string `json:"filename_template"`
	AuthMode         *string `json:"auth_mode"`
	OAuthToken       *string `json:"oauth_token"`     // nil = keep, "" = clear
	PatreonSession   *string `json:"patreon_session"` // nil = keep, "" = clear
	DisableAds       *bool   `json:"disable_ads"`
	LowLatency       *bool   `json:"low_latency"`
	Proxy            *string `json:"proxy"`
	Headers          *string `json:"headers"`
	Email            *string `json:"email"`
	Password         *string `json:"password"` // nil = keep, "" = clear
	ExtraArgs        *string `json:"extra_args"`
	Chat             *string `json:"chat"`
}

// ApplyInput checks the input and puts it into the channel.
func ApplyInput(ch *store.Channel, in ChannelInput) error {
	if in.URL != nil {
		u, err := store.NormalizeURL(*in.URL)
		if err != nil {
			return err
		}
		if u != ch.URL {
			ch.Plugin = "" // re-detected on next check
		}
		ch.URL = u
	}
	str := func(dst *string, src *string) {
		if src != nil {
			*dst = strings.TrimSpace(*src)
		}
	}
	flag := func(dst *bool, src *bool) {
		if src != nil {
			*dst = *src
		}
	}
	str(&ch.Name, in.Name)
	str(&ch.Quality, in.Quality)
	str(&ch.FilenameTemplate, in.FilenameTemplate)
	str(&ch.Proxy, in.Proxy)
	str(&ch.Email, in.Email)
	str(&ch.ExtraArgs, in.ExtraArgs)
	if in.Chat != nil {
		switch *in.Chat {
		case "", "on", "off":
			ch.Chat = *in.Chat
		default:
			return httpx.BadRequest("chat must be empty, \"on\" or \"off\"")
		}
	}
	if in.Headers != nil {
		ch.Headers = strings.TrimSpace(*in.Headers)
	}
	if in.OAuthToken != nil {
		ch.OAuthToken = strings.TrimSpace(*in.OAuthToken)
	}
	if in.PatreonSession != nil {
		v, err := streamlink.CleanPatreonSession(*in.PatreonSession)
		if err != nil {
			return err
		}
		ch.PatreonSession = v
	}
	if in.Password != nil {
		ch.Password = *in.Password
	}
	flag(&ch.AutoRecord, in.AutoRecord)
	flag(&ch.DisableAds, in.DisableAds)
	flag(&ch.LowLatency, in.LowLatency)
	if in.AuthMode != nil {
		if *in.AuthMode != "global" && *in.AuthMode != "custom" {
			return httpx.BadRequest("auth_mode must be global or custom")
		}
		ch.AuthMode = *in.AuthMode
	}
	if in.CheckInterval != nil {
		if *in.CheckInterval != 0 && *in.CheckInterval < 15 {
			return httpx.BadRequest("check interval must be at least 15 seconds")
		}
		ch.CheckInterval = *in.CheckInterval
	}
	if ch.AuthMode == "" {
		ch.AuthMode = "global"
	}
	return nil
}
