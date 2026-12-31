# Twitch chat

While a Twitch stream is being recorded, the panel can save its chat next to the video. It reads the public chat without an account and never writes anything there.

Turn it on for all channels in **Settings → Recording → Twitch chat**, or for one channel in its settings.

Other sites are not supported: they have no stable public interface for the chat.

## File formats

| Format | File | For what |
|---|---|---|
| Text | `<name>.chat.txt` | easy to read. Times count from the start of the video |
| All data | `<name>.chat.jsonl` | one message per line with badges, colour, emotes and the exact time. **Needed for [moments](Videos-and-Clips.md) and chat activity** |
| Subtitles | `<name>.chat.srt` | VLC, mpv and other players show the chat over the video |

Text is chosen at first. Several formats can be on at once.

Subscriptions, gifts and raids are saved as events. If the connection breaks, the panel connects again by itself.

Chat files are moved, renamed, copied and deleted together with their video. When videos are joined, their chats are joined too.

## Replies

Above a reply the video page shows whom it answers and that message. Press it to see the original in the chat; **Back to the current messages** returns to the video. If the original was written before the recording began, a press shows its whole text.

This needs **All data, .jsonl** and works for chats recorded by a version newer than v1.2.0.

## Emotes

The video page shows emotes as pictures. The name appears when you point at one.

- **Twitch**: the common emotes and those that streamers upload to Twitch. A `.jsonl` file has their numbers, so they work in old recordings too. In a `.txt` file the panel knows only the emotes it has met in this channel while recording.
- **7TV, BetterTTV, FrankerFaceZ**: the panel takes the lists of the channel from these sites and finds the names in the text.

The panel downloads every picture once and keeps it in the folder `emotes` of the data folder; the browser asks only the panel. While a chat is being recorded the pictures are saved at once, so they stay even if the streamer removes an emote later. If there is no picture, the name stays as text.

**Settings → Recording → Emotes as pictures** switches this off. Then the panel does not contact these sites.

## Fields of a .jsonl line

| Field | Meaning |
|---|---|
| `t` | time of the message |
| `offset` | seconds from the start of the video |
| `kind` | `msg`, `action` (`/me`) or `event` |
| `user`, `name` | login and shown name |
| `color`, `badges` | colour of the name and badges |
| `text` | the message |
| `emotes` | positions of the emotes, as Twitch sends them |
| `id` | identifier of the message |
| `reply` | the message that is answered: `id`, `user`, `name`, `text` |

Fields without a value are left out.
