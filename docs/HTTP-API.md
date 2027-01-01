# HTTP API

The web page uses this interface, and your scripts can use it too. It may change between versions.

## Basics

- If the panel has a password, use HTTP Basic: `curl -u admin:password …`
- Requests and answers are JSON
- An error has a status of 400 or higher and the body `{"error": "text"}`
- Long operations answer 202 with a job. Its state is in `GET /api/jobs`
- **ref** is the address of a video: `name.mp4` for a temporary one, `saved/Folder/name.mp4` for a kept one
- **dest** is a folder inside *kept*, `""` is its root. Without it the result is placed next to the source

## Examples

What is being recorded now:

```bash
curl -s -u admin:password http://localhost:8080/api/state | jq '.active[] | {name, title, recording_since}'
```

Add a channel:

```bash
curl -s -u admin:password -X POST http://localhost:8080/api/channels -H 'Content-Type: application/json' -d '{"url": "https://www.twitch.tv/name", "quality": "720p"}'
```

Start a recording:

```bash
curl -s -u admin:password -X POST http://localhost:8080/api/channels/CHANNEL_ID/record
```

Cut 30 seconds out of a video:

```bash
curl -s -u admin:password -X POST http://localhost:8080/api/recordings/VIDEO.mp4/trim -H 'Content-Type: application/json' -d '{"start": 60, "end": 90, "mode": "fast", "dest": "Clips"}'
```

## State

| Request | Meaning |
|---|---|
| `GET /api/state` | channels, running recordings, jobs, counters |
| `GET /api/version` | versions of the panel, streamlink and ffmpeg |
| `GET /api/stats` | statistics |
| `GET /api/health` | health checks |
| `GET /healthz` | 200 or 503, without a sign-in |
| `GET /metrics` | Prometheus |
| `GET /api/jobs` | processing |

## Channels

| Request | Body |
|---|---|
| `POST /api/channels` | `url` and any fields below |
| `PUT /api/channels/{id}` | only the fields to change |
| `DELETE /api/channels/{id}` | |
| `POST /api/channels/{id}/record`, `/stop`, `/check` | |
| `POST /api/channels/test` | fields of a channel, or `id` of an existing one |
| `PUT /api/channels/{id}/cookies` | the content of `cookies.txt`, not JSON |
| `DELETE /api/channels/{id}/cookies` | |

Fields: `url`, `name`, `quality`, `auto_record`, `check_interval`, `filename_template`, `auth_mode` (`global`, `custom`), `oauth_token`, `patreon_session`, `disable_ads`, `low_latency`, `proxy`, `headers`, `email`, `password`, `extra_args`, `chat` (`""`, `on`, `off`). An empty secret deletes it. Secrets are never returned, only whether they are set.

## Library

| Request | Parameters or body |
|---|---|
| `GET /api/library` | all videos, folders, size of the trash, disk |
| `POST /api/library/rename` | `ref`, `name` |
| `POST /api/library/delete` | `refs`, `permanent`: `true` skips the trash |
| `GET /api/trash` | |
| `POST /api/trash/restore` | `ids` |
| `POST /api/trash/delete` | `ids`, or `all: true` |
| `GET /api/thumb?ref=` | JPEG strip of 8 frames |
| `GET /api/activity?ref=&bins=96` | chat messages per part of the video |
| `GET /api/play/info?ref=` | length of a `.ts` file, its codecs and whether it is still being recorded |
| `GET /api/play?ref=&from=` | a `.ts` file as fragmented MP4 from that second |
| `GET /api/emotes?ref=` | emotes that may be in the chat of a video: name → `source/id` |
| `GET /api/emote/{source}/{id}` | picture of an emote. `source`: `twitch`, `7tv`, `bttv`, `ffz` |
| `PUT /api/watched` | `ref`, `pos`, `dur` in seconds: where watching stopped |
| `DELETE /api/watched?ref=` | forget it. Without `ref`: for all videos |
| `GET /api/moments?ref=&sens=&n=8` | moments. `sens`: `low`, `normal`, `high` |
| `POST /api/moments/clip` | `ref`, `clips` (`start`, `end` in seconds), `mode`, `dest` |
| `GET /api/cleanup` | what cleaning would delete |
| `POST /api/cleanup/run` | clean now, **past the trash** |

## Temporary recordings

| Request | Body |
|---|---|
| `GET /api/recordings` | |
| `GET /api/recordings/{name}/stream`, `/download` | |
| `GET /api/recordings/{name}/chat/{format}` | `txt`, `jsonl` or `srt`; `?dl=1` downloads |
| `POST /api/recordings/save` | `names`, `dest`: keep |
| `POST /api/recordings/{name}/convert` | |
| `POST /api/recordings/{name}/trim` | `start`, `end`, `mode` (`fast`, `accurate`), `dest` |
| `POST /api/recordings/merge` | `names` (refs), `delete_sources`, `dest` |
| `POST /api/recordings/compress` | `names` (refs), `codec` (`h264`, `h265`), `level` (`light`, `balanced`, `strong`), `max_height` (0, 480, 540, 720, 1080), `replace` |
| `DELETE /api/recordings/{name}` | **past the trash** |
| `POST /api/recordings/delete` | `names`, **past the trash** |

## Kept files

Paths are relative to the root of the kept files, without `saved/`.

| Request | Parameters or body |
|---|---|
| `GET /api/files?path=` | content of a folder |
| `GET /api/files/tree` | all folders |
| `GET /api/files/stream/{path}`, `/download/{path}` | |
| `GET /api/files/chat/{format}/{path}` | chat of a video |
| `GET /api/files/zip?path=&path=` | ZIP archive |
| `POST /api/files/upload?path=&name=` | the file itself, not JSON |
| `POST /api/files/mkdir` | `path`, `name` |
| `POST /api/files/rename` | `path`, `name` |
| `POST /api/files/move`, `/copy` | `paths`, `dest` |
| `POST /api/files/restore` | `paths`: make temporary again |
| `POST /api/files/trim` | `path`, `start`, `end`, `mode`, `dest` |
| `POST /api/files/convert` | `path` |
| `POST /api/files/delete` | `paths`, **past the trash** |

Upload a file:

```bash
curl -u admin:password --data-binary @video.mp4 "http://localhost:8080/api/files/upload?path=Clips&name=video.mp4"
```

## Settings and messages

| Request | Meaning |
|---|---|
| `GET /api/settings`, `PUT /api/settings` | settings. Send only the fields to change |
| `GET /api/listen`, `PUT`, `DELETE` | where the panel opens. `PUT` takes `{"hosts": ["wg0"], "port": 8080}`, `null` is every network. If the answer has `trial`, the old address stays until a signed-in request comes to a new one; `DELETE` cancels that |
| `POST /api/backup` | the backup as a file. `{"secrets": true, "password": "…", "panel_password": "…"}` adds the secrets and encrypts the file with `password`, at least 8 characters; `panel_password` is that of the sign-in |
| `POST /api/backup/check` | what a backup would change, without changing it. `file` is the text of the file, `password` is for an encrypted one |
| `POST /api/backup/restore` | restore. The same fields, and `remove: true` deletes the channels that are not in the file |
| `PUT /api/settings/cookies`, `DELETE` | common `cookies.txt` |
| `GET /api/notifications`, `DELETE` | notifications |
| `POST /api/notifications/read` | mark as read |
| `GET /api/events?channel=&level=&limit=`, `DELETE` | event log. `level`: `info`, `warn`, `error` |
| `GET /api/telegram`, `POST /api/telegram/test` | state of the bot, test message |
| `GET /api/gotify`, `POST /api/gotify/test` | state of Gotify, test message |
| `GET /api/ftp` | state of the FTP server |
| `GET /api/update`, `POST /api/update/check`, `/apply` | updates |

## Sign-in

`POST /api/login`, `POST /api/logout` and `GET /api/auth/status` belong to the sign-in page. `POST /api/telegram/login` with `{"data": "…"}` signs in the panel opened inside Telegram: `data` is the `initData` that Telegram has signed. Such a session answers 403 `view_only` to changes when control from Telegram is off. HTTP Basic is simpler for scripts.
