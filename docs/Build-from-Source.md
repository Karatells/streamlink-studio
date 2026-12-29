# Build from source

## What you need

- [Go](https://go.dev/dl/) 1.24 or newer, `git` and `make`
- To run it: `streamlink`, `ffmpeg` and `ffprobe` in `PATH`

There are no other dependencies: the program uses only the standard library of Go, and the web page needs no build step.

## Build and run

```bash
git clone https://github.com/Karatells/streamlink-studio.git
cd streamlink-studio
make build
STUDIO_DATA=./data ./streamlink-studio
```

Open `http://localhost:8080`. The web page is inside the program, so build again after changing it.

A certain release:

```bash
git checkout v1.1.0
make build
```

| Command | What it does |
|---|---|
| `make build` | builds `./streamlink-studio` |
| `make run` | builds and runs with the data in `./data` |
| `make release` | archives for amd64 and arm64 with checksums in `dist/` |
| `make test` | all tests |
| `make vet` | formatting and static checks |
| `make check-js` | looks for undefined names in the scripts, needs `eslint` |
| `make clean` | removes the results of the build |

Without `make`:

```bash
CGO_ENABLED=0 go build -trimpath -o streamlink-studio ./cmd/streamlink-studio
```

For another processor, for example ARM64:

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -o streamlink-studio ./cmd/streamlink-studio
```

## Installing your own build

If the panel is already installed by the script:

```bash
sudo systemctl stop streamlink-studio
sudo install -o streamlink-studio -g streamlink-studio -m 755 streamlink-studio /opt/streamlink-studio/streamlink-studio
sudo systemctl start streamlink-studio
```

The next update from the panel or the script replaces it with a released version.

## Tests

```bash
go test ./...
```

The tests need no internet connection. Those that need `ffmpeg` or `streamlink` are skipped if the program is missing.

## Layout of the code

| Folder | What is inside |
|---|---|
| `cmd/streamlink-studio` | start of the program: flags, connecting the parts, shutdown |
| `internal/studio` | the core: checking channels, recording, continuing after a restart, processing, library, trash, cleaning |
| `internal/api` | HTTP requests of the web page, metrics, health |
| `internal/telegram`, `internal/ftp`, `internal/update` | the bot, the FTP server, updates |
| `internal/streamlink` | running streamlink, access, choice of quality |
| `internal/chat` | Twitch chat, its files, moments |
| `internal/notify` | notifications and Gotify |
| `internal/store`, `auth`, `eventlog`, `metrics`, `i18n`, `version` | settings and channels, sign-in, log, counters, translations, version |
| `internal/util`, `fsutil`, `httpx` | small helpers |
| `internal/api/apitest`, `internal/testkit` | helpers for tests |
| `web` | the web page: plain JavaScript modules, styles, translations |
| `plugins` | the Patreon plugin for streamlink |

`api` depends on the other parts, and none of them depends on `api`. `web` and `plugins` are built into the program.

## Adding a language

1. Copy `web/locales/en.json` to a file with the code of the language, for example `es.json`, and translate the values. Leave the keys and everything in `{braces}` as they are.
2. Add the language to `web/languages.config.js`.
3. Build and look at the panel.

Missing texts are shown in English. The same files are used by the Telegram bot and Gotify.

## Branches and releases

- `main`: development. Every push publishes the *nightly* version
- a tag such as `v1.2.0-beta.1` publishes a *beta*
- a tag such as `v1.2.0` publishes a *stable* release. The notes are taken from the section of the same name in `CHANGELOG.md`
- `stable`: always the latest release

## This documentation

The pages are in the `docs` folder. `docs/publish-wiki.sh` copies them to the wiki of the repository.
