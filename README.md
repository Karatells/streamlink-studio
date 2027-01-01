<div align="center">

<img src="web/pwa/icon-192.png" width="88" alt="">

# Streamlink Studio

**Records live streams by itself and keeps them in a library you can watch, cut and share from any device.**

[![Release](https://img.shields.io/github/v/release/Karatells/streamlink-studio?label=release)](https://github.com/Karatells/streamlink-studio/releases/latest)
[![Build](https://img.shields.io/github/actions/workflow/status/Karatells/streamlink-studio/release.yml?branch=main&label=build)](https://github.com/Karatells/streamlink-studio/actions/workflows/release.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue)](LICENSE)

[Website](https://karatells.github.io/streamlink-studio/) · [Install](#install) · [Features](#features) · [Documentation](docs/Home.md) · [Changelog](CHANGELOG.md)

<img src="docs/images/library.jpg" width="900" alt="Library: recordings with previews, folders on the left">

</div>

Add a channel once. The panel checks it, starts recording when the stream goes live and turns the result into an ordinary
video file. It is one small program for a Linux server that works on top of [streamlink](https://streamlink.github.io/)
and [ffmpeg](https://ffmpeg.org/), so it can record the sites streamlink supports: Twitch, YouTube, Kick and many others, plus Patreon livestreams.

## Install

A Linux server with systemd, x86-64 or ARM64. The script installs everything that is needed, including streamlink and ffmpeg.

**[Put your command together on the website](https://karatells.github.io/streamlink-studio/#install)**: script or Docker, password, port, and who can open the panel, for example only those connected to your WireGuard.

**With questions** (install, update, change or remove):

```bash
curl -fsSL https://raw.githubusercontent.com/Karatells/streamlink-studio/main/install.sh | sudo bash
```

**Without questions**, on port 8080 and with a password. Change the name and the password first:

```bash
curl -fsSL https://raw.githubusercontent.com/Karatells/streamlink-studio/main/install.sh | sudo bash -s -- --install --channel=stable --port=8080 --user=admin --password='change-me'
```

Then open `http://<server address>:8080` and press **Add channel**.

> [!IMPORTANT]
> Without `--user` and `--password` the panel is open to everyone who can reach it. For access from the internet put it
> behind HTTPS, or open it only through a VPN with `--listen=wg0`, see [Security and HTTPS](docs/Security-and-HTTPS.md).

<details>
<summary><b>Docker</b></summary>

One image for x86-64 and ARM64. Change the password in the file before the last command:

```bash
mkdir streamlink-studio && cd streamlink-studio
curl -fsSLO https://raw.githubusercontent.com/Karatells/streamlink-studio/main/docker-compose.yml
nano docker-compose.yml
docker compose up -d
```

Update:

```bash
docker compose pull && docker compose up -d
```

More in [Docker](docs/Docker.md).

</details>

<details>
<summary><b>Update</b></summary>

Press the button in **Settings → Updates**, or run:

```bash
curl -fsSL https://raw.githubusercontent.com/Karatells/streamlink-studio/main/install.sh | sudo bash -s -- --update
```

Videos and settings stay, and a running recording goes on in the same file.

</details>

<details>
<summary><b>Beta and nightly versions</b></summary>

Beta, a preview of the next release:

```bash
curl -fsSL https://raw.githubusercontent.com/Karatells/streamlink-studio/main/install.sh | sudo bash -s -- --update --channel=beta
```

Nightly, built from every change:

```bash
curl -fsSL https://raw.githubusercontent.com/Karatells/streamlink-studio/main/install.sh | sudo bash -s -- --update --channel=nightly
```

Back to the stable version:

```bash
curl -fsSL https://raw.githubusercontent.com/Karatells/streamlink-studio/main/install.sh | sudo bash -s -- --update --channel=stable
```

</details>

<details>
<summary><b>Remove</b></summary>

The program only, videos and settings stay:

```bash
curl -fsSL https://raw.githubusercontent.com/Karatells/streamlink-studio/main/install.sh | sudo bash -s -- --uninstall
```

Everything, **with all videos and settings**:

```bash
curl -fsSL https://raw.githubusercontent.com/Karatells/streamlink-studio/main/install.sh | sudo bash -s -- --uninstall --purge
```

</details>

<details>
<summary><b>Build from source</b></summary>

Needs Go 1.24 or newer, and `streamlink` and `ffmpeg` in `PATH` to run it:

```bash
git clone https://github.com/Karatells/streamlink-studio.git
cd streamlink-studio
make build
STUDIO_DATA=./data ./streamlink-studio
```

More in [Build from source](docs/Build-from-Source.md).

</details>

## Features

**Recording**
- Watches channels and records them automatically, in the quality you choose
- Survives a restart: after an update or a crash the recording goes on in the same file
- Twitch token, `cookies.txt`, Patreon `session_id` and proxy, for all channels or for one

**Library**
- Previews, search, folders, uploads and a trash
- Temporary recordings are cleaned up by your rules, the ones you keep are never touched
- Built-in FTP and FTPS server for the kept videos

**Video**
- Player with the Twitch chat replayed next to it, also for a recording that is still running
- Remembers where you stopped watching
- Finds lively moments by the chat and cuts them into clips
- Cutting, joining, conversion to MP4, compression to H.264 or H.265

**Control**
- Telegram bot: one message that follows each stream, a menu, the library, a live dashboard and the panel itself inside Telegram, Gotify, notifications in the panel
- Health checks, event log, Prometheus metrics and a ready Grafana dashboard
- Works on a phone and installs as an app; English, Ukrainian and Russian; eight themes

## Screenshots

<table>
<tr>
<td width="50%"><img src="docs/images/video.jpg" alt="Video page with the chat"><br><sub>A video with its chat and chat activity</sub></td>
<td width="50%"><img src="docs/images/moments.jpg" alt="Moments found by the chat"><br><sub>Moments found by the chat</sub></td>
</tr>
<tr>
<td><img src="docs/images/channels.jpg" alt="Channels"><br><sub>Channels: what is recorded and what needs attention</sub></td>
<td><img src="docs/images/library-light.jpg" alt="Library in a light theme"><br><sub>One of the light themes</sub></td>
</tr>
</table>

<p align="center">
<img src="docs/images/phone-library.jpg" width="260" alt="Library on a phone">
&nbsp;&nbsp;
<img src="docs/images/phone-channels.jpg" width="260" alt="Channels on a phone">
</p>

## Documentation

| Start | Use | Run and develop |
|---|---|---|
| [Installation](docs/Installation.md) | [Channels](docs/Channels.md) | [Configuration](docs/Configuration.md) |
| [Docker](docs/Docker.md) | [Library](docs/Library.md) | [Security and HTTPS](docs/Security-and-HTTPS.md) |
| [First steps](docs/First-Steps.md) | [Videos and clips](docs/Videos-and-Clips.md) | [Updates and backup](docs/Updates-and-Backup.md) |
| [Accounts and access](docs/Accounts-and-Access.md) | [Telegram bot](docs/Telegram-Bot.md) | [Build from source](docs/Build-from-Source.md) |
| [All settings](docs/Settings.md) | [Storage and cleaning](docs/Storage-and-Cleaning.md) | [HTTP API](docs/HTTP-API.md) |
| [Troubleshooting](docs/Troubleshooting.md) | [Notifications](docs/Notifications.md) | [Monitoring](docs/Monitoring.md) |

The full list is on the [documentation home page](docs/Home.md). Notes for AI coding agents are in [AGENTS.md](AGENTS.md).

## Roadmap

- Twitch token validation
- Discord, browser and desktop notifications
- Upload to Google Drive and S3

## License

[MIT](LICENSE). The icons are [Phosphor Icons](https://phosphoricons.com), also [MIT](web/ui/icons.LICENSE.txt).

Record only what you are allowed to record, and respect the authors and the rules of the site.
