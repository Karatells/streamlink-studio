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

Fields without a value are left out.
