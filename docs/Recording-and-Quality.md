# Recording and quality

## How a recording goes

1. The panel asks streamlink whether the channel is live.
2. If it is, streamlink writes the stream to a `.ts` file. This format survives an interruption.
3. When the stream ends or you press **Stop**, ffmpeg puts the same picture and sound into MP4. Nothing is re-encoded and no quality is lost. The `.ts` file is then removed.

Step 3 can be switched off in **Settings → Recording → Convert finished recordings to MP4**. Browsers usually cannot play `.ts`.

## Choosing the quality

A stream is called `720p` when it has up to 30 frames per second and `720p60` when it has more, so a broadcast usually offers only one of them. The panel looks at what the channel offers and picks a fitting stream:

| Setting | The channel offers 720p60 | The channel offers 720p |
|---|---|---|
| `720p` | `720p60` | `720p` |
| `720p60` | `720p60` | `720p` |
| `720p30` | `720p60` | `720p` |

- `best` is the largest picture, `worst` the smallest one. `best` is the default.
- If the height is not offered, the nearest lower one is taken, and if there is none, the nearest higher one.
- If both frame rates are offered, the higher one is taken. Ask for `720p30` to get the lower one.
- Several values may be separated by commas: `1080p,720p,best`. The first one on offer is used.
- `audio_only` records only the sound, if the site offers it.

## File names

The template is in **Settings → Recording** and can be replaced for a channel. The default is `{streamer}_{date}_{time}.mp4`.

| Placeholder | Example |
|---|---|
| `{streamer}` | `bob` |
| `{date}` | `2026-12-29` |
| `{time}` | `20-15-00` |
| `{platform}` | `twitch` |
| `{title}` | title of the stream |

Characters that are not allowed in file names become `_`, and long names are shortened. A name that is taken gets `_2`, `_3` and so on. The ending of the template chooses the container: `.mp4` or, for example, `.mkv`.

The streamer, the title and the start time are stored separately, so changing the template does not break the library.

## Restarts

If the panel restarts because of an update, a failure or a reboot of the server, a running recording goes on **in the same file** when all of this is true:

- the same stream is still on
- it is offered in the same quality
- no more than 5 minutes have passed (**Settings → Recording**, 0 to 60, 0 turns it off)

The part missed during the restart is fetched again as far as the site still offers it. The finished video has one continuous timeline, and the chat follows it. In any other case the old recording is finished as usual, and a new one gets its own file.
