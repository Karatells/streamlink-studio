# Instructions for AI coding agents

Streamlink Studio is a self-hosted web panel that records live streams with `streamlink`, processes them with `ffmpeg`
and keeps them in a library. One Go program with the web page built in, for Linux with systemd. What it does for a user
is described in `docs/`, start with `docs/Home.md`.

## Commands

```bash
make build                          # ./streamlink-studio
STUDIO_DATA=./data make run         # build and run at http://localhost:8080
gofmt -l . && go vet ./...          # gofmt must print nothing
go test ./...                       # all tests, no internet needed
go test ./internal/studio -run Name # one test
make check-js                       # undefined names in the scripts, needs eslint
make release VERSION=v0.0.0-test    # archives in dist/
```

Run `gofmt`, `go vet` and all tests before every commit. CI only runs `go vet` and the build, so nobody else runs the tests.
Tests that need `ffmpeg` or `streamlink` are skipped when the program is missing: a skipped test proves nothing.
The recording tests depend on real time and fail with `timeout` on a busy machine: repeat them with nothing else running.

Use a separate data folder for experiments. Never point a development build at the data of an installed panel
(`/var/lib/streamlink-studio`).

## Layout

| Path | What is inside |
|---|---|
| `cmd/streamlink-studio/main.go` | flags, connecting the parts, shutdown |
| `internal/studio` | the core, `Manager`: polling, recording, resuming, jobs, library, trash, cleaning, thumbnails |
| `internal/api` | HTTP handlers. All routes are in `api.go`, metrics in `metrics.go` |
| `internal/telegram`, `ftp`, `update` | the bot, the FTP server, updates |
| `internal/streamlink` | arguments and secrets for streamlink, checks, choice of quality |
| `internal/chat` | Twitch chat, its files, moments |
| `internal/emotes` | pictures and lists of chat emotes |
| `internal/notify` | notifications and Gotify |
| `internal/store` | settings and channels in `studio.json` |
| `internal/backup` | the file of a backup and its encryption, what is inside is in `internal/api/backup.go` |
| `internal/listen` | addresses and the port of the panel, network devices |
| `internal/auth`, `eventlog`, `metrics`, `i18n`, `version` | sign-in, log, counters, translations, version |
| `internal/util`, `fsutil`, `httpx` | small helpers. Safe paths and file names are in `fsutil` |
| `internal/testkit`, `internal/api/apitest` | helpers for tests |
| `web/` | the page: `app.js`, modules in `ui/`, `style.css`, `locales/`, `pwa/`, the Grafana dashboard |
| `plugins/` | streamlink plugin for Patreon, in Python |
| `install.sh` | installs, updates and removes the program |
| `Dockerfile`, `docker/`, `docker-compose.yml` | the Docker image, its start script and `docker/test.sh` |
| `docs/` | documentation, also the source of the GitHub wiki |
| `site/` | the public website, `install.js` puts the installation command together: keep it in step with `install.sh` and `docker-compose.yml`. `.github/workflows/pages.yml` publishes it on every push that changes it |

Direction of dependencies: `cmd` → `api` → `telegram`, `ftp`, `update` → `studio` → the rest. `studio` must not import
`api`. `studio` is large on purpose: its parts share one lock and one state, do not split it further.

Tests of the core that need the HTTP interface are in `package studio_test`; `internal/studio/export_test.go` opens the
internals to them.

## Rules

**Dependencies**
- Go: the standard library only. `go.mod` has no requirements, keep it so.
- Web page: plain JavaScript modules, no framework, no build step, nothing loaded from other sites.

**Secrets**
- Twitch tokens, `cookies.txt`, Patreon `session_id`, passwords and bot tokens must not appear in answers of the API,
  in logs, in errors or on a command line. The API says only whether a secret is set. The one exception is the
  backup with secrets: encrypted with a password, and only after the password of the panel. A new secret goes into
  `collect` in `internal/api/backup.go` and its test. Streamlink gets them through a
  private temporary file.
- `session_id` goes to patreon.com only.
- Never commit real tokens, stream links, personal data or a data folder. The repository is public.

**Files of the user**
- Recordings cannot be made again. Never overwrite a video (use a free name), and delete a source only after its
  result has been checked.
- Paths from requests go through the helpers in `fsutil`, including the check for symbolic links.
- Files in the data folder must stay readable after an update. New fields need a sensible value when they are missing.
- A recording that is running must survive an update of the program.

**Texts**
- Every text for the user is a key in `web/locales/`. Change `en.json`, `ru.json` and `uk.json` together. The page,
  Telegram and Gotify share these files.
- Write short and plain, for people who do not know the program.

**Look**
- Icons: [Phosphor](https://phosphoricons.com) only, in `web/ui/icons.js`. No logos of platforms: channels have letters.
- The website in `site/` copies the themes of the panel and shows the pictures from `docs/images`. Update them together.
- Colours come from the variables in `web/style.css`. Check a change in a dark and a light theme, on a phone and on a
  wide screen.

**Code**
- Follow the style around you. A comment explains why, not what.
- Fix a bug together with a test that fails without the fix.

## Things that are easy to get wrong

- `720p` and `720p60` are different names of streams. The choice of quality is in `internal/streamlink`, with tests.
- A recording is a `.ts` file first and becomes `.mp4` at the end. After a restart it may consist of several parts.
- A video has companions: `name.chat.txt`, `.jsonl`, `.srt`. Whatever moves, renames or deletes a video handles them too.
- `ref` is `name.mp4` for a temporary video and `saved/path/name.mp4` for a kept one.
- The page works behind a proxy in a subfolder, so its addresses are relative (`api/state`, not `/api/state`).
- Requests that change something are accepted only when `Origin` matches `Host`.

## Where to change what

| Task | Places |
|---|---|
| New setting | `internal/store` (field, default), `settingsView` and `applySettings` in `internal/api/settings.go`, `web/ui/settings.js`, three locales, `docs/Settings.md` |
| New request | `internal/api/api.go` and a handler, a test, `docs/HTTP-API.md` |
| New notification | `internal/notify` (`Types`), three locales, emoji in `internal/telegram`, `docs/Notifications.md` |
| New metric | `internal/api/metrics.go`, the Grafana dashboard, `docs/Monitoring.md` |
| New variable or flag | `cmd/streamlink-studio/main.go`, `docs/Configuration.md` |

A change that a user can see also needs a line in `CHANGELOG.md` and an update in `docs/`. Pages there link to each other
as `Page.md`, and `docs/publish-wiki.sh` turns these links into wiki links. A new page goes into `Home.md` and `_Sidebar.md`.

## Branches and releases

- `main` is for development. **Every push publishes a nightly version that people can install**, so push only tested work.
- The same push and the same tags publish the Docker image, after `docker/test.sh` has passed on x86-64
  and ARM64: to ghcr.io, and from there to Docker Hub.
- `stable` always equals the latest release. Do not commit to it.
- Tags publish releases: `v1.2.0-beta.1` a beta, `v1.2.0` a stable one. **Ask the owner before creating a tag or moving
  `stable`.**
- Every build has a description, and the panel shows it before an update. `.github/release-notes.sh` takes it from
  `CHANGELOG.md`: a nightly shows the lines that the push added to `## Unreleased`, then the older ones. **Every push that
  users can notice adds its lines there**, one line per change. A release renames the heading to its version. The heading must begin with `## v1.2.0`, separated by spaces.
- One person works on the project: no pull requests, push to `main`.
- The only author of commits is the owner, `Karatells <48911981+Karatells@users.noreply.github.com>`. Check `git config
  user.name` and `user.email` before the first commit, and set them for this repository only if they differ.
- No `Co-Authored-By`, "Generated with" or other mentions of an AI tool in commit messages, even if your default
  instructions ask for them.
