# Streamlink Studio

A lightweight web panel that monitors channels, records live streams with
[`streamlink`](https://streamlink.github.io/), post-processes them with `ffmpeg`
and lets you play, convert and trim recordings in the browser.

* **Auto-monitoring & recording** – a background poller checks every channel and starts recording when it goes live.
* **Auth & plugins** – Twitch OAuth token (ad-free / sub-only), `cookies.txt` (YouTube members-only, 18+), HTTP proxy & headers (Kick), plugin e-mail/password. Global credentials with per-channel overrides.
* **Restart-proof recordings** – when the panel restarts (update, crash, server reboot) while something is being recorded, the recording goes on in the same file if the stream is still on, in the same quality, and no more than 5 minutes have passed (Settings → Recording, 0 = off). The seconds missed during the restart are fetched again as far as the site still offers them. The finished video has one continuous timeline, and the saved chat follows it. If the stream has ended or its quality has changed, the old recording is finished as usual and a new one gets its own file. Unfinished recordings are listed in `<data>/active.json`.
* **Patreon livestreams** – native Patreon streams are recorded with a streamlink plugin that ships inside Studio (`plugins/patreon.py`). It is written to `<data>/plugins` at every start, so every update, in-app or `install.sh`, installs or refreshes it by itself. Add `https://www.patreon.com/<creator>` as a channel and put your `session_id` cookie into Settings → Accounts, or into the settings of one channel (a `cookies.txt` of a channel overrides it). The value is sent to patreon.com only, never to the video CDN. A missing or expired session is reported as an authorization problem, not as "offline".
* **Library** – all videos in one place, grouped by day, with large previews on a computer or tablet and a compact list on a phone. New recordings are *temporary* and are removed by the cleanup rules; press **Keep** (or put a video into a folder) and the cleanup never touches it. Search, filter by streamer and date, drag videos onto a folder, select several for bulk actions.
* **Trash** – deleting asks whether to move the video to the trash (3 days by default, Settings → Storage) or to delete it forever; moving to the trash can be undone right away. When the disk runs low and the cleanup may delete, the trash is emptied first. The automatic cleanup and deletions made over FTP or from Telegram are permanent.
* **Video page** – player, chat replayed along with the video, chat activity on the timeline, smart moments and cutting on one page.
* **Activity** – running and queued jobs with progress on one side, everything that happened (streams, processing, problems) on the other. A running job is also shown in the header.
* **Notifications** – the *Activity* page (with an unread counter) lists streamer went live / ended the stream, recording or authorization problems, processing started / finished / failed, update available. New events also pop up as toasts. What to notify about can be switched per type in Settings → Notifications; the log keeps the last 300 events in `<data>/notifications.json`. Repeated identical errors are collapsed (1 h), and streams that are already live when Studio starts do not produce a "went live" event.
* **Gotify** – Settings → Notifications can forward events to a [Gotify](https://gotify.net) server (push to phone/desktop): server URL, application token (kept on the server, never sent back to the browser), message language and a table of which event types to send. Delivery is independent of the in-app mute list, retried once on transient errors, and the last success/error is shown next to the **Send a test** button. Priority follows severity (info/success 4, warning 6, error 8).
* **Compression** – **Compress** re-encodes them to MP4 (H.264 or H.265, light / balanced / strong, optional height cap that never upscales). Files are processed one at a time in the background (Activity shows queued / running). *Replace the original* deletes the source only if the result is really smaller, otherwise it is kept. Settings → Recording can also enable an automatic rule ("compress recordings older than N days", kept videos are never touched).
* **Monitoring** – `GET /metrics` serves Prometheus metrics (channels live/recording per channel, recording duration, disk and library size, jobs running/queued, counters for checks, recordings, jobs and notifications, Gotify deliveries, health). Auth: your panel login via HTTP basic auth, or set `STUDIO_METRICS_TOKEN` to allow `Authorization: Bearer <token>` on `/metrics` only. A ready-made Grafana dashboard (`web/grafana/streamlink-studio-dashboard.json`, also downloadable from Settings → System) covers all of it including a disk-full forecast: Grafana → Dashboards → Import → pick your Prometheus data source.
* **Health** – Settings → System shows live checks (channel checker alive, data/recordings folders writable, free disk space, streamlink/ffmpeg found, channels with errors, Gotify). `GET /healthz` is a public liveness probe that returns 503 if the checker stalls (usable as a Docker/systemd health check).
* **Event log** – Settings → Log keeps the last 1000 troubleshooting entries in `<data>/events.json`: state changes of checks, recording start/stop with the tail of streamlink's own output, failures. Filter by channel and severity; identical consecutive messages collapse to ×N; credentials in tool output are masked.
* **Telegram bot** – Settings → Notifications: paste a bot token from @BotFather, list the Telegram user IDs that may use it, pick the language and which notification types to push. The bot uses long polling (no public URL needed) and **ignores everyone who is not in the allow-list** (only private chats are served; a stranger who sends `/start` just learns their own ID so you know what to enter). Commands: `/status`, `/channels` (tap a channel to record / stop / check it), `/recording`, `/recordings [nick]` (paged, save / delete with confirmation), `/stats` (library, disk, 7-day growth, top streamers, session counters, server load), `/jobs`, `/log`, `/notifications`, `/health`, `/notify` (toggle notification types), `/add <url>`. Live notifications carry **Record** and **Open stream** buttons. **`/dashboard` sends a live [Telegram widget](https://core.telegram.org/bots/widgets)**: channel states (live / recording with a running timer / problem), **● Record / ■ Stop** buttons, free disk space with a bar, running and queued jobs and a refresh button. The bot updates the widget's state by itself when something changes (checked every 5 s, plus a heartbeat every 5 min so the "updated" time shows it is alive), and keeps it across restarts (`telegram_widgets.json`); a new `/dashboard` replaces the old one. Widget taps go through the same allow-list and *control* switch as the buttons. The widget carries no secrets, only names, states and counters, and renders every text via `textContent`. Telegram currently offers widgets in private chats only, which is where the bot works anyway; if the Bot API refuses `sendWidget` with `INPUT_MEDIA_WIDGET_NOT_ALLOWED`, the bot retries once as a display-only widget (no `allow_queries`, so no buttons), and if that is refused too it shows Telegram's reason together with the usual `/status` text. A *control* switch makes the bot read-only. The token is stored on the server only and masked in errors; commands queued while Studio was offline are skipped, never replayed. `STUDIO_TELEGRAM_API` overrides the API base (tests, self-hosted Bot API).
* **Browser app (PWA)** – Studio can be installed as an app with its own window and home-screen icon (Chrome/Edge/Android: install prompt or banner, Safari: Share → Add to Home Screen; status in Settings → Look and app). Browsers only allow installation over **HTTPS** (or `localhost`), so put Studio behind a reverse proxy with TLS (Caddy, nginx, Traefik, a Cloudflare tunnel…). The service worker keeps only the app shell for a quick start / offline splash; `/api`, `/metrics`, video streams and downloads are never cached, and signing out clears the cache. The manifest, service worker and icons are public (no secrets); the app itself stays behind the login. All paths are relative, so a sub-path reverse proxy works.
* **Platform icons** – channels, recordings, statistics and notifications show a platform badge. Official logos are trademarks, so Studio ships neutral letter badges; to use real logos put files named after the platform into `<data>/icons/` (e.g. `twitch.svg`, `kick.png`, `youtube.webp`) – they are picked up without a restart.
* **Folders** – kept videos live in a real folder tree (`<data>/saved`, change with `-saved` / `STUDIO_SAVED`). Create folders, upload files (button or drag & drop with progress), rename, **move** (picker or drag & drop), **copy**, delete (folders recursively), download (folders as ZIP), play, trim, merge, compress and make videos temporary again. **Clips can be written straight into any folder**. Metadata (streamer, date) follows files when they are renamed or moved. Paths are validated (no `..`, no hidden names, symlinks are ignored); names are never overwritten but get `_2`, `_3`… suffixes. Files marked "saved" by older versions are moved into the tree automatically on the first start.
* **Chat capture (Twitch)** – while a Twitch stream is recorded, its chat is read anonymously over Twitch's public IRC interface (nothing is ever posted) and saved next to the video as `<name>.chat.txt` (readable log, times relative to the recording start), `<name>.chat.jsonl` (every message with badges, colour, emotes, absolute time) and/or `<name>.chat.srt` (subtitles – players such as VLC / mpv show the chat over the video). Turn it on for all Twitch channels in Settings → Recording, or per channel (default / always / never); pick the formats there too. Subs, gifts and raids are included as events. A live message counter is shown on the active recording, and the video page replays the chat, searches it and offers downloads. Chat files move, rename, copy and delete together with their video (also via FTP and bulk actions) and are not listed as separate files. The connection is re-established automatically if it drops. Other platforms (YouTube, Kick, …) have no stable public chat interface and are not captured yet. `STUDIO_TWITCH_IRC=host:port` points the reader at a different (plain-text) IRC server, e.g. for testing.
* **FTP / FTPS server** – Settings → FTP exposes the folders of kept videos to any FTP client (FileZilla, WinSCP, lftp, curl, phone apps): upload, download, resume downloads, rename, move, delete, create folders. Needs a user name and a password (8+ characters), default port 2121, optional read-only mode. **Explicit FTPS** (`AUTH TLS`) works out of the box with an auto-generated self-signed certificate (`ftp-cert.pem` in the data directory, fingerprint shown in the settings); "Require FTPS" refuses plain-text logins. Only passive mode is supported (no FTP-bounce); behind a firewall / NAT / Docker open the control port plus the configured passive range and set the public IP. Uploads are written to a temporary hidden file and swapped in when complete, hidden files and symlinks are never exposed, `..` cannot leave the root folder, renames keep the video metadata, and 5 failed logins lock an address out for 10 minutes. Logins are recorded in the event log.
* **Storage quotas & auto-cleanup** – Settings → Storage keeps the disk from filling up: delete recordings older than N days, keep the library under N GB (oldest first), and react when free space drops below N GB (only notify, or delete the oldest). **What will be deleted** lists exactly what would go and why and can apply it, and *Delete temporary videos* runs the rules every 15 minutes. Only temporary videos are touched, kept ones never are. Files being recorded or processed are skipped, chat files and metadata go together with their video. Low-disk warnings (once per 6 h) and cleanup summaries are notifications (in-app, Gotify, Telegram) and Prometheus counters (`streamlink_studio_cleanup_files_total`, `_bytes_total`). API: `GET /api/cleanup`, `POST /api/cleanup/run`.
* **Preview thumbnails** – every video in the library shows a preview; **move the mouse over it to scrub** through 8 frames of the video. One JPEG strip per file is rendered with ffmpeg on demand (two at a time, only for visible rows), cached in `<data>/thumbs/` and refreshed automatically when the file changes; unused strips are removed after 30 days. Files that are still being recorded and files without a video stream get no preview. API: `GET /api/thumb?ref=<name | saved/path>`.
* **Smart moments** – for videos with a saved chat (enable the JSONL format) the *Moments* tab of the video page finds the bursts of chat activity (laughter, hype, raids and subs weigh more) and suggests them as clips. Pick sensitivity, preview a moment with ▶, switch on the ones you want and cut them in one go – next to the original or straight into a folder (Fast or Accurate cut; files are named `<name>_moment_<hh-mm-ss>.mp4`). The detector sums chat over a sliding 20-second window and takes the strongest, well-separated peaks above the average (a few messages are never a "moment"). API: `GET /api/moments?ref=…&sens=low|normal|high&n=8`, `POST /api/moments/clip`.
* **Bulk actions** – press **Select** in the library to keep, move, **merge**, compress or delete several videos at once. Merging joins the files from the oldest to the newest start time with ffmpeg's concat demuxer and stream copy (no re-encoding; all files must share one format, optionally delete the originals afterwards).
* **Converter & trim editor** – lossless TS/MKV/FLV → MP4 remux; visual IN/OUT timeline with *Fast Cut* (lossless) or *Accurate Cut* (re-encode).
* **UI** – works on phones, tablets and computers; English / Українська / Русский (add more by dropping a JSON file), four dark and four light themes (night, graphite, forest, black / day, paper, mint, sky; colours in `web/style.css`, names in `web/theme.js`), optionally following the system. Icons: [Phosphor](https://phosphoricons.com) (MIT), built in, nothing is loaded from other sites.
* **Single static binary** – the UI is embedded with `go:embed`; state lives in one JSON file.

## Install (Linux, systemd)

```bash
curl -fsSL https://raw.githubusercontent.com/Karatells/streamlink-studio/main/install.sh | sudo bash
# non-interactive:
... | sudo bash -s -- --install --channel=stable --port=8080 --user=admin --password=change-me
... | sudo bash -s -- --update  --channel=beta
```

Channels: `stable` (latest release), `beta` (latest pre-release), `nightly` (built from `main`).
The script installs `ffmpeg`/`python3`, installs & upgrades `streamlink` in `/opt/streamlink-studio/venv`,
verifies the download checksum, swaps the binary atomically (keeping `.prev` for rollback) and
restarts the service. Updates never touch `/var/lib/streamlink-studio` (database, cookies, recordings).
`--uninstall [--purge]` removes it.

## Settings & updates

Settings have nine sections (`#/settings/recording|accounts|storage|notifications|ftp|app|system|log|updates`): **Recording** (defaults for new channels, chat, compression),
**Accounts** (Twitch token, Patreon `session_id`, cookies, proxy), **Storage** (cleanup rules, trash), **Notifications** (panel, Telegram, Gotify), **FTP access**, **Look and app** (language, theme, installation),
**System** (health, disk usage by streamer, forecast, statistics, tool paths, Prometheus), **Log** and **Updates**. Unsaved changes are never lost silently: a bar offers to save or discard them. Addresses of version 1.0 keep working.

* **Update check** looks at the channel the program was installed from (`STUDIO_CHANNEL`, written by `install.sh`;
  inferred from the version if absent). You can pick another channel in Settings → Updates.
  `stable` = latest release, `beta` = newest version incl. pre-releases, `nightly` = rolling build of `main` (compared by commit).
  Checks run automatically every 6 hours (can be switched off) and manually with a button; a dot on *Settings* and a banner
  show when an update is available.
* **One-button update** downloads `streamlink-studio_linux_<arch>.tar.gz`, **refuses to continue without a matching
  `checksums.txt` entry**, test-runs the new binary, keeps the old one as `streamlink-studio.prev`, swaps the file and
  restarts (active recordings go on in the same files afterwards, see *Restart-proof recordings*; the page reloads when the new version is up).
  The restart needs systemd (`install.sh` sets `Restart=always` and gives the service user write access to the install
  directory). Older installs or other setups see the manual `install.sh --update` command instead – run it once to enable the button.
* `STUDIO_UPDATE_REPO` / `STUDIO_UPDATE_API` override the GitHub repository / API base (forks, tests).

## Run from source

```bash
make build && STUDIO_DATA=./data ./streamlink-studio     # http://localhost:8080
```

Requires Go ≥ 1.24, plus `streamlink` and `ffmpeg`/`ffprobe` on `PATH`. **No third-party Go modules.**

How the code is laid out:

| Folder | What is inside |
|---|---|
| `cmd/streamlink-studio` | start of the program: flags, wiring, shutdown |
| `internal/studio` | the core: watching channels, recording, continuing after a restart, processing, library, trash, storage rules |
| `internal/api` | HTTP requests of the web page, metrics, health |
| `internal/telegram`, `internal/ftp`, `internal/update` | the bot, the FTP server, self-update; they know nothing about the API |
| `internal/streamlink`, `internal/chat`, `internal/notify` | calls of streamlink and the choice of quality; Twitch chat and its files; notifications and Gotify |
| `internal/store`, `auth`, `eventlog`, `metrics`, `i18n`, `version` | settings and channels, login, journal, counters, translations, build version |
| `internal/util`, `fsutil`, `httpx` | small helpers |
| `internal/api/apitest`, `internal/testkit` | helpers for tests |
| `web`, `plugins` | the web page and the streamlink plugin, both built into the binary |

`make vet` checks the code, `go test ./...` runs all tests (some need `ffmpeg` and `streamlink`).

| Env var | Flag | Default |
|---|---|---|
| `STUDIO_ADDR` | `-addr` | `:8080` |
| `STUDIO_DATA` | `-data` | `./data` |
| `STUDIO_RECORDINGS` | `-rec` | `<data>/recordings` |
| `STUDIO_USER` / `STUDIO_PASS` | – | enables the login page; unset = **no password** |
| `STUDIO_CHANNEL` | – | `stable`/`beta`/`nightly`: installed channel (set by `install.sh`) |
| `STREAMLINK_BIN` / `FFMPEG_BIN` | – | from `PATH` (also settable in the UI) |

> The panel stores tokens and cookies. Set `STUDIO_USER`/`STUDIO_PASS` and put it behind a TLS reverse proxy.

## Sign-in

With `STUDIO_USER`/`STUDIO_PASS` set, the panel shows a login page (en/uk/ru, dark/light).

* **Remembered login:** "Remember me" (on by default) keeps you signed in for 30 days (sliding renewal); without it the
  session lasts until the browser is closed (max 12 h). Sessions are stored server-side in `<data>/sessions.json`
  (token hashes only, mode `0600`), so they **survive restarts and updates**. The cookie is `HttpOnly`, `SameSite=Lax`
  and `Secure` behind HTTPS (`X-Forwarded-Proto`).
* **Brute-force protection:** 5 wrong attempts lock the client IP for 5 minutes (behind a local reverse proxy the
  `X-Forwarded-For` / `X-Real-IP` header is used). Cross-origin state-changing requests are rejected.
* **Scripts:** HTTP Basic (`curl -u user:pass ...`) is still accepted by the API.
* To change the password edit `/etc/streamlink-studio.env` and `systemctl restart streamlink-studio`.

## Quality selection (frame-rate aware)

Streamlink names streams `720p` up to 30 fps and `720p60` above that, so a broadcast offers *either* one.
Studio asks streamlink which streams the channel really offers and resolves your setting against that list
when the recording starts:

| Setting | 60 fps stream | 30 fps stream |
|---|---|---|
| `720p` | `720p60` | `720p` |
| `720p60` | `720p60` | `720p` (same height) |
| `720p30` | `720p60` (only variant) | `720p` |
| `900p` (not offered) | nearest lower height | nearest lower height |
| `1080p,720p,best` | first height that exists | first height that exists |

* If both variants of a height exist, the higher fps wins unless you ask for `720p30`; `_alt` duplicates are never preferred.
* If the requested height is missing, the nearest **lower** one is used (then the nearest higher), so "720p" works as a cap.
* `best`, `worst` and plain names (`audio_only`, `source`, …) work as before; `best` is always appended as a safety net.
* **Test Stream** shows the offered streams and which one will be recorded; running recordings show the actual stream.

## Notes

* **Cookies:** streamlink has no `--http-cookies-file`; Studio converts the uploaded Netscape `cookies.txt`
  into `http-cookie=` entries (only cookies matching the channel's host).
* **Secrets stay off the command line:** tokens, cookies, passwords and proxy credentials are written to a
  private (`0600`) temporary `--config` file for each run and deleted afterwards, so they don't show up in `ps`.
* **Recording flow:** streamlink writes `.ts`; when the stream ends it is remuxed to the container from the
  file-name template (default `.mp4`) and the `.ts` is removed. Stopping uses SIGINT so the file is closed cleanly.
* **Fast Cut** cuts on keyframes (lossless, may include a little extra before IN); **Accurate Cut** re-encodes.

## Add a language

Copy `web/locales/en.json` to `web/locales/es.json`, translate it, and register it in
`web/languages.config.js`. Missing keys fall back to English.

## Branches and releases

* `main` – all development. Every push builds the `nightly` pre-release.
* Tag `vX.Y.Z-beta.N` on `main` – published to the *beta* channel.
* Tag `vX.Y.Z` – published to the *stable* channel. Afterwards the `stable` branch is moved to that tag, so it always holds the latest release.
* Urgent fixes of a release are made on `stable`, tagged there with the next patch version and merged back into `main`.

## API (used by the UI)

`GET /api/state` · `GET /api/library` · `POST /api/library/{delete|rename}` · `GET /api/trash` · `POST /api/trash/{restore|delete}` · `GET /api/activity` · `GET /api/stats` · `GET|DELETE /api/notifications` · `POST /api/notifications/read` · `GET /metrics` · `GET /api/health` · `GET|DELETE /api/events` · `POST /api/recordings/compress` · `GET /api/telegram` · `POST /api/telegram/test` · `GET /api/gotify` · `POST /api/gotify/test` · `GET /icons/{file}` · `GET|PUT /api/settings` · `POST /api/channels` · `PUT|DELETE /api/channels/{id}` ·
`POST /api/channels/{id}/{record|stop|check}` · `POST /api/channels/test` · `PUT|DELETE /api/channels/{id}/cookies` ·
`GET /api/recordings` · `GET /api/recordings/{name}/{stream|download}` · `DELETE /api/recordings/{name}` ·
`POST /api/recordings/{name}/{convert|trim}` · `POST /api/recordings/{delete|save|merge}` · `GET /api/jobs` · `GET /healthz`

## Roadmap

Twitch token validation, Discord and browser/desktop notifications, upload to Google Drive / S3, Docker image.
