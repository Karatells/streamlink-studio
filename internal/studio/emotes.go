package studio

import (
	"context"

	"github.com/Karatells/streamlink-studio/internal/chat"
)

// EmoteNames returns the emotes that may be in the chat of a video, name -> "source/id".
func (m *Manager) EmoteNames(ctx context.Context, ref string) (map[string]string, error) {
	if _, err := m.RefPath(ref); err != nil {
		return nil, err
	}
	meta, login := m.meta.snapshot()[ref], ""
	if ch, ok := m.Store.Channel(meta.ChannelID); ok {
		login = chat.TwitchLogin(ch.URL)
	} else if meta.Platform == "twitch" { // the channel was removed from the panel, its name is usually the login
		login = chat.TwitchLogin("https://www.twitch.tv/" + meta.Streamer)
	}
	return m.Emotes.Names(ctx, login), nil
}
