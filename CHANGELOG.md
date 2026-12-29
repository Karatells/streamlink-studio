# Changelog

## v1.0.0

First stable release.

### Recording
- Automatic monitoring and recording of channels supported by streamlink, with frame-rate aware quality selection
- Patreon livestreams with a bundled streamlink plugin (needs your `session_id`, Settings → Authorization)
- Twitch chat capture next to the video (txt, jsonl, srt)
- Global and per-channel authorization: Twitch token, cookies.txt, proxy, headers

### Library
- Recordings grouped by day or streamer, in-browser player, preview thumbnails, bulk actions
- Saved: a file manager with folders, upload, move, copy and ZIP download, also available over FTP / FTPS
- Trim, merge, convert to MP4 and compress (H.264 / H.265); merged and compressed videos keep their chat
- Smart moments: clip suggestions from chat activity
- Storage quotas and automatic cleanup

### Notifications and monitoring
- In-app notifications, Gotify, and a Telegram bot with remote control and a live dashboard
- Statistics, health checks, event log, Prometheus metrics and a Grafana dashboard

### Installation and updates
- `install.sh` for Linux (amd64, arm64) and one-button updates with checksum verification
- Login page, installable browser app (PWA), English / Ukrainian / Russian interface
