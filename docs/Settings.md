# Settings

The settings are divided into sections. If you leave a section with unsaved changes, the panel offers to save or discard them.

## Recording

| Setting | At first | Meaning |
|---|---|---|
| Quality | `best` | for channels without their own, see [Recording and quality](Recording-and-Quality.md) |
| Check every, seconds | 60 | at least 15. A small value may make a site block your address |
| File name template | `{streamer}_{date}_{time}.mp4` | placeholders are in [Recording and quality](Recording-and-Quality.md) |
| Convert finished recordings to MP4 | on | without quality loss |
| Continue a recording after a restart, minutes | 5 | 0 to 60, 0: off |
| Twitch chat | off | save the chat of all Twitch channels, and in which formats. See [Twitch chat](Twitch-Chat.md) |
| Emotes as pictures | on | in the chat on the video page, see [Emotes](Twitch-Chat.md#emotes) |
| Codec, Strength, Frame height | H.264, balanced, no change | what the compression window offers at first |
| Compress by itself after, days | 0 | 0: off. Only temporary videos |

## Accounts

Twitch token, Patreon `session_id`, `cookies.txt` and a proxy for all channels. See [Accounts and access](Accounts-and-Access.md).

## Storage

| Setting | At first | Meaning |
|---|---|---|
| Delete temporary videos | off | automatic cleaning |
| Older than, days | 0 | 0: off |
| If recordings exceed, GB | 0 | 0: off |
| Keep free, GB | 0 | 0: off |
| When space is low | only warn | or delete the oldest temporary videos |
| Keep deleted, days | 3 | 1 to 365 |
| When deleting | ask | or always to the trash, or always forever |

See [Storage and cleaning](Storage-and-Cleaning.md).

## Notifications

Which events go to the panel, to Telegram and to Gotify. See [Notifications](Notifications.md) and [Telegram bot](Telegram-Bot.md).

**Address of the panel** in the Telegram part, empty at first, opens the panel [inside Telegram](Telegram-Bot.md#the-panel-inside-telegram). It must begin with `https://`.

## FTP access

See [FTP access](FTP-Access.md).

## Look and app

- **Panel language**: English, Ukrainian, Russian
- **Theme**: Night, Graphite, Forest, Black, Day, Paper, Mint, Sky. *As in the system* switches between a dark and a light one of your choice together with the device
- **Watch history**: remember where a video was stopped and show it in the library. On at first. **Clear the history** forgets all positions
- **App**: installs the panel as an app

The language and the theme belong to the browser, so each device may have its own. The watch history is common to all devices.

## Access to the panel

Where the panel opens and on which port. **From every network** is on at first. Switch it off to choose the networks, for example only WireGuard.

If you would lose the connection by the change, the panel first asks you to open the new address. The old one works for 10 more minutes. When you have signed in at the new one, the change is saved and the old address is closed. Otherwise nothing changes.

Keep **This server itself** on if the panel stands behind a reverse proxy or is opened through an SSH tunnel. FTP is separate and not affected. In Docker the address is set in `docker-compose.yml`, see [Docker](Docker.md#address-and-port).

## Backup

Saves the channels and the settings to a file, with or without passwords and keys, and restores them from it, on another server too. See [Backup](Updates-and-Backup.md#backup).

## System

Health checks, disk space, statistics, paths to streamlink and ffmpeg, and the address and settings for Prometheus. Leave the paths empty to use the programs from `PATH`. See [Monitoring](Monitoring.md).

## Log

What happened during work: checks, recordings, errors with the output of streamlink. The last 1000 entries are kept. It can be filtered by channel and level.

## Updates

The current version, the update channel, what is new in the build and the update button. New versions are looked for every 6 hours; this can be switched off. See [Updates and backup](Updates-and-Backup.md).
