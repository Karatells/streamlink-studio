# Changelog

Versions that can be installed are on the [releases page](https://github.com/Karatells/streamlink-studio/releases).

## Unreleased

- **Backup and restore** in *Settings → Backup*: all channels and settings in one file, to move to another server without the videos. With tokens, passwords and cookies the file is encrypted with your password; without them it is readable, and the panel says what to enter again. Before restoring you see what will change
- **Choose where the panel opens**: in every network, only through a VPN such as WireGuard, or only on the server itself, and on which port. *Settings → Access to the panel* changes it without a restart, and the old address works until you have opened the new one. If the VPN starts later than the panel, the panel waits for it
- **The installer asks** about the network, the port and the password, and can change them later: `--configure`, `--listen=wg0`, `--port=9000`
- **Docker**: the address, the port and the password can be set in a file `.env`, and the port can be opened for one network only
- **The website puts the installation command together** for the script and for Docker

## v1.3.0 (2027-01-01)

- **Telegram: the whole panel inside Telegram**, with the player and the chat, without a password. Enter the HTTPS address of the panel in *Settings → Notifications → Telegram*; without it nothing changes
- **Telegram: clips.** *Cut a clip* under a recording opens a widget with the chat activity and the best moments: choose the place and the length, and the clip comes to the chat. A video larger than 50 MB can be compressed and sent, the original stays in the panel
- **Telegram: the dashboard has tabs**: channels, processing with progress, and the disk with what was recorded in the last 7 days
- **Telegram: one message for a stream.** It appears when the stream starts, shows the recording with a fresh picture and ends as the finished video with its length, size and best moments
- **Telegram: a menu in one message** with channels, recordings with pictures, processing, disk space and settings. Send a link to add a channel, or any text to search the recordings
- **Telegram: deleted videos go to the trash** and can be put back with one press. The trash can be opened and emptied from the bot
- **Telegram: own settings for everybody on the list**: which notifications come with a sound, silently or not at all, quiet hours and the language

## v1.2.1 (2026-12-31)

- **New player**: the timeline is the line of chat activity, and the chat is beside the video or over its darkened part, in full screen too. Moments and cutting are below the video
- **Watch while it records**: a running recording can be watched from the beginning, with a button to go to live. `.ts` files play in the browser without converting
- **Watch history**: a video goes on from the place where you stopped, and the library shows how much has been watched. It can be switched off or cleared in *Settings → Look and app*
- **Emotes in the chat** are pictures: those of Twitch, the streamer's own ones too, and those of 7TV, BetterTTV and FrankerFaceZ. Old recordings get them as well. It can be switched off in *Settings → Recording*
- **Replies in the chat** show who is answered and the message; press it to go to the original. For chats recorded by this version or a newer one
- **Links in the chat** are small buttons with the name of the site, they open in a new tab
- **What is new** is shown before an update for every build: nightly, beta and stable
- *Sign out* asks before it signs you out
- The time in the chat is on the same line as the name and the text

## v1.2.0 (2026-12-29)

- **Docker image** for x86-64 and ARM64: `ghcr.io/karatells/streamlink-studio`, also on Docker Hub. In Docker the panel shows the command to update instead of the button
- New [website](https://karatells.github.io/streamlink-studio/)
- New [documentation](https://github.com/Karatells/streamlink-studio/blob/main/docs/Home.md): every feature and setting, installation, building from source and the HTTP API. The README is shorter
- The project has a license: MIT
- The program code is split into packages. Nothing changes in use: the same settings, files, addresses and installation

## v1.1.0 (2026-12-29)

A new panel: every screen was redesigned for phones, tablets and computers.

- **Library** replaces *Recordings* and *Saved*: all videos in one place, large previews, folders on the left. Recordings are temporary until you press *Keep*
- **Trash**: deleting asks "to the trash or forever"; the trash keeps videos for 3 days (adjustable) and deletion can be undone
- **Video page**: player, chat that follows the video, chat activity on the timeline, moments and cutting together
- **Channels**: what is recording now, what needs attention and why, with the button that fixes it
- **Activity**: processing and events on one page, with progress and time left
- **Recordings survive a restart**: after an update, a crash or a reboot a recording goes on in the same file, together with its chat, if the stream is still on (within 5 minutes, adjustable)
- **Settings**: 9 sections instead of 11 tabs, one bar for unsaved changes, one table for all notifications
- **Themes**: four dark and four light ones; "As in the system" uses the dark and the light theme you choose
- New icons everywhere: [Phosphor Icons](https://phosphoricons.com)
- A separate Patreon `session_id` can be set for a channel
- Any video can be renamed
- Fixed: an FTP client could run one more command right after FTP was switched off
- Links to the old pages lead to the new ones. Existing files, folders and settings stay as they are

## v1.0.0 (2026-12-29)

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
