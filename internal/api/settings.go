package api

import (
	"net"
	"net/http"
	"strings"

	"github.com/Karatells/streamlink-studio/internal/chat"
	"github.com/Karatells/streamlink-studio/internal/ftp"
	"github.com/Karatells/streamlink-studio/internal/httpx"
	"github.com/Karatells/streamlink-studio/internal/i18n"
	"github.com/Karatells/streamlink-studio/internal/notify"
	"github.com/Karatells/streamlink-studio/internal/store"
	"github.com/Karatells/streamlink-studio/internal/streamlink"
	"github.com/Karatells/streamlink-studio/internal/studio"
	"github.com/Karatells/streamlink-studio/internal/telegram"
	"github.com/Karatells/streamlink-studio/internal/update"
	"github.com/Karatells/streamlink-studio/internal/util"
)

type SettingsView struct {
	HasTwitchToken  bool     `json:"has_twitch_token"`
	HasPatreon      bool     `json:"has_patreon_session"`
	HasCookies      bool     `json:"has_cookies"`
	Proxy           string   `json:"proxy"`
	DefaultQuality  string   `json:"default_quality"`
	DefaultInterval int      `json:"default_interval"`
	DefaultTemplate string   `json:"default_template"`
	RemuxAfter      bool     `json:"remux_after"`
	WatchHistory    bool     `json:"watch_history"`
	ResumeMinutes   int      `json:"resume_minutes"`
	StreamlinkBin   string   `json:"streamlink_bin"`
	FFmpegBin       string   `json:"ffmpeg_bin"`
	UpdateChannel   string   `json:"update_channel"` // "" = installed channel
	UpdateAuto      bool     `json:"update_auto"`
	NotifyOff       []string `json:"notify_off"`
	GotifyOn        bool     `json:"gotify_on"`
	GotifyURL       string   `json:"gotify_url"`
	HasGotifyToken  bool     `json:"has_gotify_token"`
	GotifyTypes     []string `json:"gotify_types"`
	GotifyLang      string   `json:"gotify_lang"`

	TelegramOn       bool     `json:"telegram_on"`
	HasTelegramToken bool     `json:"has_telegram_token"`
	TelegramUsers    []int64  `json:"telegram_users"`
	TelegramControl  bool     `json:"telegram_control"`
	TelegramTypes    []string `json:"telegram_types"`
	TelegramLang     string   `json:"telegram_lang"`
	TelegramAppURL   string   `json:"telegram_app_url"`

	ChatAll     bool     `json:"chat_all"`
	ChatFormats []string `json:"chat_formats"`
	ChatEmotes  bool     `json:"chat_emotes"`

	RetainDays    int    `json:"retain_days"`
	RetainMaxGB   int    `json:"retain_max_gb"`
	MinFreeGB     int    `json:"min_free_gb"`
	MinFreeAction string `json:"min_free_action"`
	RetainAuto    bool   `json:"retain_auto"`
	TrashDays     int    `json:"trash_days"`
	DeleteMode    string `json:"delete_mode"` // ask | trash | purge

	FTPOn         bool   `json:"ftp_on"`
	FTPPort       int    `json:"ftp_port"`
	FTPUser       string `json:"ftp_user"`
	HasFTPPass    bool   `json:"has_ftp_pass"`
	FTPReadOnly   bool   `json:"ftp_readonly"`
	FTPRequireTLS bool   `json:"ftp_require_tls"`
	FTPPassive    string `json:"ftp_passive"`
	FTPPublicIP   string `json:"ftp_public_ip"`

	CompressCodec    string `json:"compress_codec"`
	CompressLevel    string `json:"compress_level"`
	CompressHeight   int    `json:"compress_height"`
	CompressAutoDays int    `json:"compress_auto_days"`
}

func settingsView(s store.Settings) SettingsView {
	gt := append([]string{}, s.GotifyTypes...)
	if s.GotifyTypes == nil {
		gt = append([]string{}, notify.Types...)
	}
	tt := append([]string{}, s.TelegramTypes...)
	if s.TelegramTypes == nil {
		tt = append([]string{}, notify.Types...)
	}
	port := s.FTPPort
	if port == 0 {
		port = 2121
	}
	cf := append([]string{}, s.ChatFormats...)
	if s.ChatFormats == nil {
		cf = []string{"txt"}
	}
	return SettingsView{TrashDays: studio.TrashDays(s), DeleteMode: util.OrDefault(s.DeleteMode, "ask"), RetainDays: s.RetainDays, RetainMaxGB: s.RetainMaxGB, MinFreeGB: s.MinFreeGB, MinFreeAction: studio.RulesFrom(s).Action, RetainAuto: s.RetainAuto, ChatAll: s.ChatAll, ChatFormats: cf, ChatEmotes: !s.ChatEmotesOff, FTPOn: s.FTPOn, FTPPort: port, FTPUser: s.FTPUser, HasFTPPass: s.FTPPass != "", FTPReadOnly: s.FTPReadOnly,
		FTPRequireTLS: s.FTPRequireTLS, FTPPassive: s.FTPPassive, FTPPublicIP: s.FTPPublicIP, TelegramOn: s.TelegramOn, HasTelegramToken: s.TelegramToken != "", TelegramUsers: append([]int64{}, s.TelegramUsers...),
		TelegramControl: s.TelegramControl, TelegramTypes: tt, TelegramLang: s.TelegramLang, TelegramAppURL: s.TelegramAppURL, HasTwitchToken: s.TwitchToken != "", HasPatreon: s.PatreonSession != "", HasCookies: s.HasCookies, Proxy: s.Proxy,
		DefaultQuality: s.DefaultQuality, DefaultInterval: s.DefaultInterval, DefaultTemplate: s.DefaultTemplate,
		RemuxAfter: s.RemuxAfter, WatchHistory: !s.WatchHistoryOff, ResumeMinutes: studio.ResumeMinutes(s), StreamlinkBin: s.StreamlinkBin, FFmpegBin: s.FFmpegBin, UpdateChannel: s.UpdateChannel,
		UpdateAuto: !s.UpdateCheckOff, NotifyOff: append([]string{}, s.NotifyOff...),
		GotifyOn: s.GotifyOn, GotifyURL: s.GotifyURL, HasGotifyToken: s.GotifyToken != "", GotifyTypes: gt, GotifyLang: s.GotifyLang,
		CompressCodec: util.OrDefault(s.CompressCodec, "h264"), CompressLevel: util.OrDefault(s.CompressLevel, "balanced"),
		CompressHeight: s.CompressHeight, CompressAutoDays: s.CompressAutoDays}
}

func (a *API) getSettings(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, 200, settingsView(a.m.Store.Settings()))
}

func (a *API) putSettings(w http.ResponseWriter, r *http.Request) {
	var in struct {
		TwitchToken     *string   `json:"twitch_token"`    // nil = keep, "" = clear
		PatreonSession  *string   `json:"patreon_session"` // nil = keep, "" = clear
		Proxy           *string   `json:"proxy"`
		DefaultQuality  *string   `json:"default_quality"`
		DefaultInterval *int      `json:"default_interval"`
		DefaultTemplate *string   `json:"default_template"`
		RemuxAfter      *bool     `json:"remux_after"`
		WatchHistory    *bool     `json:"watch_history"`
		ResumeMinutes   *int      `json:"resume_minutes"`
		StreamlinkBin   *string   `json:"streamlink_bin"`
		FFmpegBin       *string   `json:"ffmpeg_bin"`
		UpdateChannel   *string   `json:"update_channel"`
		UpdateAuto      *bool     `json:"update_auto"`
		NotifyOff       *[]string `json:"notify_off"`
		GotifyOn        *bool     `json:"gotify_on"`
		GotifyURL       *string   `json:"gotify_url"`
		GotifyToken     *string   `json:"gotify_token"` // nil = keep, "" = clear
		GotifyTypes     *[]string `json:"gotify_types"`
		GotifyLang      *string   `json:"gotify_lang"`

		TelegramOn      *bool     `json:"telegram_on"`
		TelegramToken   *string   `json:"telegram_token"` // nil = keep, "" = clear
		TelegramUsers   *[]int64  `json:"telegram_users"`
		TelegramControl *bool     `json:"telegram_control"`
		TelegramTypes   *[]string `json:"telegram_types"`
		TelegramLang    *string   `json:"telegram_lang"`
		TelegramAppURL  *string   `json:"telegram_app_url"`
		RetainDays      *int      `json:"retain_days"`
		RetainMaxGB     *int      `json:"retain_max_gb"`
		MinFreeGB       *int      `json:"min_free_gb"`
		MinFreeAction   *string   `json:"min_free_action"`
		RetainAuto      *bool     `json:"retain_auto"`
		TrashDays       *int      `json:"trash_days"`
		DeleteMode      *string   `json:"delete_mode"`
		ChatAll         *bool     `json:"chat_all"`
		ChatFormats     *[]string `json:"chat_formats"`
		ChatEmotes      *bool     `json:"chat_emotes"`
		FTPOn           *bool     `json:"ftp_on"`
		FTPPort         *int      `json:"ftp_port"`
		FTPUser         *string   `json:"ftp_user"`
		FTPPass         *string   `json:"ftp_pass"` // nil = keep, "" = clear
		FTPReadOnly     *bool     `json:"ftp_readonly"`
		FTPRequireTLS   *bool     `json:"ftp_require_tls"`
		FTPPassive      *string   `json:"ftp_passive"`
		FTPPublicIP     *string   `json:"ftp_public_ip"`

		CompressCodec    *string `json:"compress_codec"`
		CompressLevel    *string `json:"compress_level"`
		CompressHeight   *int    `json:"compress_height"`
		CompressAutoDays *int    `json:"compress_auto_days"`
	}
	if err := httpx.ReadJSON(r, &in); err != nil {
		httpx.WriteErr(w, err)
		return
	}
	s := a.m.Store.Settings()
	if in.TwitchToken != nil {
		s.TwitchToken = strings.TrimSpace(*in.TwitchToken)
	}
	if in.PatreonSession != nil {
		v, err := streamlink.CleanPatreonSession(*in.PatreonSession)
		if err != nil {
			httpx.WriteErr(w, err)
			return
		}
		s.PatreonSession = v
	}
	if in.Proxy != nil {
		s.Proxy = strings.TrimSpace(*in.Proxy)
	}
	if in.DefaultQuality != nil && strings.TrimSpace(*in.DefaultQuality) != "" {
		s.DefaultQuality = strings.TrimSpace(*in.DefaultQuality)
	}
	if in.DefaultInterval != nil {
		if *in.DefaultInterval < 15 {
			httpx.WriteErr(w, httpx.BadRequest("check interval must be at least 15 seconds"))
			return
		}
		s.DefaultInterval = *in.DefaultInterval
	}
	if in.DefaultTemplate != nil && strings.TrimSpace(*in.DefaultTemplate) != "" {
		s.DefaultTemplate = strings.TrimSpace(*in.DefaultTemplate)
	}
	if in.WatchHistory != nil {
		s.WatchHistoryOff = !*in.WatchHistory
	}
	if in.ChatEmotes != nil {
		s.ChatEmotesOff = !*in.ChatEmotes
	}
	if in.RemuxAfter != nil {
		s.RemuxAfter = *in.RemuxAfter
	}
	if in.StreamlinkBin != nil {
		s.StreamlinkBin = strings.TrimSpace(*in.StreamlinkBin)
	}
	if in.FFmpegBin != nil {
		s.FFmpegBin = strings.TrimSpace(*in.FFmpegBin)
	}
	if in.UpdateChannel != nil {
		c := strings.ToLower(strings.TrimSpace(*in.UpdateChannel))
		if c != "" && !update.ValidChannel(c) {
			httpx.WriteErr(w, httpx.BadRequest("update channel must be stable, beta or nightly"))
			return
		}
		if c != s.UpdateChannel {
			s.UpdateChannel = c
			a.upd.Invalidate()
		}
	}
	if in.NotifyOff != nil {
		off := []string{}
		for _, t := range *in.NotifyOff {
			if !notify.ValidType(t) {
				httpx.WriteErr(w, httpx.BadRequest("unknown notification type: "+t))
				return
			}
			off = append(off, t)
		}
		s.NotifyOff = off
	}
	if in.GotifyURL != nil {
		u := strings.TrimSpace(*in.GotifyURL)
		if u != "" {
			c, err := notify.CleanGotifyURL(u)
			if err != nil {
				httpx.WriteErr(w, httpx.BadRequest(err.Error()))
				return
			}
			u = c
		}
		s.GotifyURL = u
	}
	if in.GotifyToken != nil {
		s.GotifyToken = strings.TrimSpace(*in.GotifyToken)
	}
	if in.GotifyLang != nil {
		l := strings.TrimSpace(*in.GotifyLang)
		if l != "" && !i18n.Default.Has(l) {
			httpx.WriteErr(w, httpx.BadRequest("unknown language: "+l))
			return
		}
		s.GotifyLang = l
	}
	if in.GotifyTypes != nil {
		gt := []string{}
		for _, t := range *in.GotifyTypes {
			if !notify.ValidType(t) {
				httpx.WriteErr(w, httpx.BadRequest("unknown notification type: "+t))
				return
			}
			gt = append(gt, t)
		}
		s.GotifyTypes = gt
	}
	if in.GotifyOn != nil {
		s.GotifyOn = *in.GotifyOn
	}
	if s.GotifyOn && (s.GotifyURL == "" || s.GotifyToken == "") {
		httpx.WriteErr(w, httpx.BadRequest("Gotify needs a server URL and an application token"))
		return
	}
	if in.TelegramToken != nil {
		tok := strings.TrimSpace(*in.TelegramToken)
		if tok != "" && !telegram.TokenRe.MatchString(tok) {
			httpx.WriteErr(w, httpx.BadRequest("that does not look like a Telegram bot token (123456:ABC...)"))
			return
		}
		s.TelegramToken = tok
	}
	if in.TelegramUsers != nil {
		seen := map[int64]bool{}
		users := []int64{}
		for _, id := range *in.TelegramUsers {
			if id <= 0 {
				httpx.WriteErr(w, httpx.BadRequest("Telegram user IDs are positive numbers"))
				return
			}
			if !seen[id] {
				seen[id] = true
				users = append(users, id)
			}
		}
		if len(users) > 50 {
			httpx.WriteErr(w, httpx.BadRequest("at most 50 Telegram users"))
			return
		}
		s.TelegramUsers = users
	}
	if in.TelegramTypes != nil {
		tt := []string{}
		for _, ty := range *in.TelegramTypes {
			if !notify.ValidType(ty) {
				httpx.WriteErr(w, httpx.BadRequest("unknown notification type: "+ty))
				return
			}
			tt = append(tt, ty)
		}
		s.TelegramTypes = tt
	}
	if in.TelegramLang != nil {
		l := strings.TrimSpace(*in.TelegramLang)
		if l != "" && !i18n.Default.Has(l) {
			httpx.WriteErr(w, httpx.BadRequest("unknown language: "+l))
			return
		}
		s.TelegramLang = l
	}
	if in.TelegramAppURL != nil {
		u, err := telegram.CleanAppURL(*in.TelegramAppURL)
		if err != nil {
			httpx.WriteErr(w, httpx.BadRequest(err.Error()))
			return
		}
		s.TelegramAppURL = u
	}
	if in.TelegramControl != nil {
		s.TelegramControl = *in.TelegramControl
	}
	if in.TelegramOn != nil {
		s.TelegramOn = *in.TelegramOn
	}
	if s.TelegramOn && s.TelegramToken == "" {
		httpx.WriteErr(w, httpx.BadRequest("the Telegram bot needs a token"))
		return
	}
	for _, f := range []struct {
		dst *int
		src *int
		max int
		nm  string
	}{{&s.RetainDays, in.RetainDays, 36500, "days"}, {&s.RetainMaxGB, in.RetainMaxGB, 1_000_000, "size limit"}, {&s.MinFreeGB, in.MinFreeGB, 1_000_000, "free space"}} {
		if f.src != nil {
			if *f.src < 0 || *f.src > f.max {
				httpx.WriteErr(w, httpx.BadRequest("invalid value: "+f.nm))
				return
			}
			*f.dst = *f.src
		}
	}
	if in.MinFreeAction != nil {
		if *in.MinFreeAction != "warn" && *in.MinFreeAction != "clean" {
			httpx.WriteErr(w, httpx.BadRequest("free space action must be warn or clean"))
			return
		}
		s.MinFreeAction = *in.MinFreeAction
	}
	if in.RetainAuto != nil {
		s.RetainAuto = *in.RetainAuto
	}
	if in.ResumeMinutes != nil {
		if *in.ResumeMinutes < 0 || *in.ResumeMinutes > studio.MaxResumeMinutes {
			httpx.WriteErr(w, httpx.BadRequest("continue after a restart: 0-60 minutes"))
			return
		}
		s.ResumeMinutes = in.ResumeMinutes
	}
	if in.TrashDays != nil {
		if *in.TrashDays < 1 || *in.TrashDays > studio.MaxTrashDays {
			httpx.WriteErr(w, httpx.BadRequest("trash: 1-365 days"))
			return
		}
		s.TrashDays = *in.TrashDays
	}
	if in.DeleteMode != nil {
		switch *in.DeleteMode {
		case "ask", "trash", "purge":
			s.DeleteMode = *in.DeleteMode
		default:
			httpx.WriteErr(w, httpx.BadRequest("delete mode must be ask, trash or purge"))
			return
		}
	}
	if in.ChatAll != nil {
		s.ChatAll = *in.ChatAll
	}
	if in.ChatFormats != nil {
		cf := []string{}
		for _, f := range *in.ChatFormats {
			if !chat.ValidFormat(f) {
				httpx.WriteErr(w, httpx.BadRequest("unknown chat format: "+f))
				return
			}
			cf = append(cf, f)
		}
		s.ChatFormats = cf
	}
	if in.FTPPort != nil {
		if *in.FTPPort < 1 || *in.FTPPort > 65535 {
			httpx.WriteErr(w, httpx.BadRequest("FTP port must be 1-65535"))
			return
		}
		s.FTPPort = *in.FTPPort
	}
	if in.FTPUser != nil {
		u := strings.TrimSpace(*in.FTPUser)
		if len(u) > 64 || strings.ContainsAny(u, " \t\r\n\x00") {
			httpx.WriteErr(w, httpx.BadRequest("FTP user name: up to 64 characters, no spaces"))
			return
		}
		s.FTPUser = u
	}
	if in.FTPPass != nil {
		if p := *in.FTPPass; p != "" && (len(p) < 8 || len(p) > 128 || strings.ContainsAny(p, "\r\n\x00")) {
			httpx.WriteErr(w, httpx.BadRequest("FTP password must be 8-128 characters"))
			return
		}
		s.FTPPass = *in.FTPPass
	}
	if in.FTPPassive != nil {
		if _, _, err := ftp.ParsePassiveRange(*in.FTPPassive); err != nil {
			httpx.WriteErr(w, httpx.BadRequest(err.Error()))
			return
		}
		s.FTPPassive = strings.TrimSpace(*in.FTPPassive)
	}
	if in.FTPPublicIP != nil {
		ip := strings.TrimSpace(*in.FTPPublicIP)
		if ip != "" && net.ParseIP(ip).To4() == nil {
			httpx.WriteErr(w, httpx.BadRequest("public IP must be an IPv4 address"))
			return
		}
		s.FTPPublicIP = ip
	}
	if in.FTPReadOnly != nil {
		s.FTPReadOnly = *in.FTPReadOnly
	}
	if in.FTPRequireTLS != nil {
		s.FTPRequireTLS = *in.FTPRequireTLS
	}
	if in.FTPOn != nil {
		s.FTPOn = *in.FTPOn
	}
	if s.FTPOn {
		if s.FTPPort == 0 {
			s.FTPPort = 2121
		}
		if s.FTPUser == "" || s.FTPPass == "" {
			httpx.WriteErr(w, httpx.BadRequest("the FTP server needs a user name and a password"))
			return
		}
	}
	if in.CompressCodec != nil {
		s.CompressCodec = *in.CompressCodec
	}
	if in.CompressLevel != nil {
		s.CompressLevel = *in.CompressLevel
	}
	if in.CompressHeight != nil {
		s.CompressHeight = *in.CompressHeight
	}
	if in.CompressAutoDays != nil {
		if *in.CompressAutoDays < 0 || *in.CompressAutoDays > 3650 {
			httpx.WriteErr(w, httpx.BadRequest("auto-compress age must be between 0 and 3650 days"))
			return
		}
		s.CompressAutoDays = *in.CompressAutoDays
	}
	if in.CompressCodec != nil || in.CompressLevel != nil || in.CompressHeight != nil {
		chk := studio.CompressOpts{Codec: s.CompressCodec, Level: s.CompressLevel, MaxHeight: s.CompressHeight}
		if err := chk.Normalize(); err != nil {
			httpx.WriteErr(w, err)
			return
		}
	}
	if in.UpdateAuto != nil {
		s.UpdateCheckOff = !*in.UpdateAuto
	}
	if err := a.m.Store.SetSettings(s); err != nil {
		httpx.WriteErr(w, err)
		return
	}
	httpx.WriteJSON(w, 200, settingsView(s))
}
