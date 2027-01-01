# Configuration

Most things are set in the panel. The port, the folders and the password come from environment variables. After an installation by the script they are in `/etc/streamlink-studio.env`:

```bash
sudo nano /etc/streamlink-studio.env
sudo systemctl restart streamlink-studio
```

## Variables

| Variable | Flag | Default | Meaning |
|---|---|---|---|
| `STUDIO_ADDR` | `-addr` | `:8080` | address and port, see [below](#address-and-port) |
| `STUDIO_DATA` | `-data` | `./data` | data folder |
| `STUDIO_RECORDINGS` | `-rec` | `<data>/recordings` | temporary recordings |
| `STUDIO_SAVED` | `-saved` | `<data>/saved` | kept videos |
| `STUDIO_USER`, `STUDIO_PASS` | | empty | name and password. Empty: no sign-in |
| `STUDIO_METRICS_TOKEN` | | empty | token that opens only `/metrics` |
| `STUDIO_CHANNEL` | | from the version | `stable`, `beta` or `nightly`, written by the script |
| `STREAMLINK_BIN`, `FFMPEG_BIN` | | from `PATH` | paths to the programs. The paths in the settings come first |

A flag wins over its variable. `streamlink-studio -version` prints the version.

### Address and port

| `STUDIO_ADDR` | The panel opens |
|---|---|
| `:8080` | in every network |
| `127.0.0.1:8080` | only on this computer |
| `10.8.0.1:8080` | only at this address of the server |
| `wg0:8080` | only through this network device. The panel follows it when it is switched on later or gets another address |
| `wg0,localhost:8080` | at several, with one port |

**Settings → Access to the panel** changes the same without a restart and keeps the choice in `listen.json`. Whatever was changed last counts: after a change of `STUDIO_ADDR` the choice made in the panel is ignored. So if you cannot open the panel any more, set another address with [the script](Installation.md#who-can-open-the-panel), or delete `listen.json` from the data folder and restart.

Ports below 1024 need a right that the script gives to the service with `--port=80`.

In [Docker](Docker.md) set them in `docker-compose.yml`.

For tests and special installations:

| Variable | Meaning |
|---|---|
| `STUDIO_DOCKER` | set in our image: the panel does not replace itself |
| `STUDIO_UPDATE_REPO`, `STUDIO_UPDATE_API` | another repository or GitHub address for updates |
| `STUDIO_TELEGRAM_API` | address of your own Telegram Bot API server |
| `STUDIO_TWITCH_IRC` | `host:port` of another chat server, without encryption |
| `STUDIO_EMOTES_API` | address that is asked for emotes instead of all their sites |

Folders outside of `/var/lib/streamlink-studio` have to be allowed for the service, see [Installation](Installation.md#videos-on-another-disk).

## The data folder

| Path | What is there |
|---|---|
| `studio.json` | channels and settings, **with secrets** |
| `cookies/` | uploaded `cookies.txt` files, **secret** |
| `recordings/` | temporary recordings |
| `saved/` | kept videos and your folders |
| `recordings.json` | streamer, title and start time of the videos |
| `active.json` | recordings that are not finished yet |
| `notifications.json`, `events.json` | notifications and the event log |
| `listen.json` | address and port chosen in the panel |
| `sessions.json` | sign-ins, only hashes |
| `telegram_widgets.json` | dashboards sent by the bot |
| `telegram_cards.json` | messages about the streams that are on now |
| `telegram_people.json` | what each person chose in the bot |
| `ftp-cert.pem` | certificate of the FTP server |
| `thumbs/` | previews, created again when needed |
| `emotes/` | pictures of chat emotes, downloaded again when needed |
| `plugins/` | the Patreon plugin, written at every start |
| `icons/` | your own platform icons |
| `tmp/` | temporary files, emptied at every start |

The trash is a hidden folder `.trash` inside `recordings` and `saved`.
