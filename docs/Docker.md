# Docker

One image for x86-64 and ARM64, Docker chooses the right one by itself. The panel, streamlink and ffmpeg are inside.

The image is published in two places, with the same content and the same tags:

- `ghcr.io/karatells/streamlink-studio`, used in the examples
- [`karatells/streamlink-studio`](https://hub.docker.com/r/karatells/streamlink-studio) on Docker Hub, which limits the number of downloads

## Docker Compose

[The website](https://karatells.github.io/streamlink-studio/#install) puts the file together with your password, port and network. Or download it:

```bash
mkdir streamlink-studio && cd streamlink-studio
curl -fsSLO https://raw.githubusercontent.com/Karatells/streamlink-studio/main/docker-compose.yml
```

Open `docker-compose.yml`, **change the password** in `STUDIO_PASS`, and start:

```bash
docker compose up -d
```

The panel is at `http://<server address>:8080`. Videos and settings are in the folder `data` next to the file.

## Without Compose

```bash
docker run -d --name streamlink-studio --restart unless-stopped --stop-timeout 60 -p 8080:8080 -v "$PWD/data:/data" -e STUDIO_USER=admin -e STUDIO_PASS='change-me' -e TZ=Etc/UTC ghcr.io/karatells/streamlink-studio:latest
```

## Address and port

`STUDIO_PUBLISH` in `docker-compose.yml` says where the panel opens:

| Value | The panel opens |
|---|---|
| `8080` | in every network |
| `127.0.0.1:8080` | only on the server itself, for a reverse proxy |
| `10.8.0.1:8080` | only through the network where the server has this address, such as WireGuard |

Change the file, or put your values into a file `.env` beside it. Then a new `docker-compose.yml` does not overwrite them:

```ini
STUDIO_PUBLISH=10.8.0.1:8080
STUDIO_USER=admin
STUDIO_PASS='a-long-password'
TZ=Europe/Kyiv
```

`STUDIO_VERSION` (`latest`, `beta`, `nightly`), `STUDIO_FOLDER`, `PUID` and `PGID` work there too. Apply with `docker compose up -d`.

With `docker run` the same is `-p 10.8.0.1:8080:8080`.

> [!NOTE]
> Docker opens its ports past `ufw` and `firewalld`. Publishing on one address is the simplest way to keep others out.

**If the VPN starts after Docker**, the container does not start, because the address does not exist yet. Then give the container the network of the server, and the panel waits for the VPN by itself. Replace `ports:` with `network_mode: host` and add to `environment:`

```yaml
      STUDIO_ADDR: wg0:8080
```

This way **Settings → Access to the panel** works too.

## Settings of the container

| Variable | Default | Meaning |
|---|---|---|
| `STUDIO_USER`, `STUDIO_PASS` | empty | name and password. Empty: no sign-in |
| `PUID`, `PGID` | `1000` | user and group that own the files. The command `id` shows yours |
| `TZ` | UTC | time zone for file names, for example `Europe/Kyiv` |

The other variables from [Configuration](Configuration.md) work too.

| Path | What is there |
|---|---|
| `/data` | settings and videos, see [the data folder](Configuration.md#the-data-folder) |
| `/data/recordings` | temporary recordings |
| `/data/saved` | kept videos |

**Videos on another disk.** Add the folders to `volumes`:

```yaml
    volumes:
      - ./data:/data
      - /mnt/media/recordings:/data/recordings
      - /mnt/media/saved:/data/saved
```

With separate folders **Keep** copies a video instead of moving it at once, even on the same disk.

> [!WARNING]
> If one of these folders belongs to another user, the container gives it with everything inside to `PUID:PGID` at the start. For a folder that other programs use, set `PUID` and `PGID` to its owner.

`user:` in Compose works as well. The folders must then already belong to this user.

## Update

```bash
docker compose pull && docker compose up -d
```

A running recording goes on in the same file. The button in the panel does not work in Docker, it shows this command instead.

| Tag | What it is |
|---|---|
| `latest` | the latest release, rebuilt every week with a fresh streamlink |
| `1.3.0`, `1.3` | a certain version |
| `beta` | the newest version, previews included |
| `nightly` | built from every change, may break |

If a site stops working, pull the image again: a fresh streamlink often helps.

## Log

```bash
docker compose logs -f
```

## FTP

Turn it on in **Settings → FTP access**, enter the data ports `50000-50100` and the IPv4 address of the server as the public IP, and open the ports by removing `#` in `docker-compose.yml`:

```yaml
      - "2121:2121"
      - "50000-50100:50000-50100"
```

## Moving from the script to Docker

1. Stop the service, so that both do not record at the same time:

   ```bash
   sudo systemctl disable --now streamlink-studio
   ```

2. Copy the data next to `docker-compose.yml`:

   ```bash
   sudo rsync -a /var/lib/streamlink-studio/ ./data/
   ```

3. Take the name and the password from `/etc/streamlink-studio.env` and start the container.

If the paths to streamlink or ffmpeg are set in **Settings → System**, clear them.

## Building the image yourself

```bash
git clone https://github.com/Karatells/streamlink-studio.git
cd streamlink-studio
docker build -t streamlink-studio .
```

`docker/test.sh streamlink-studio` records a test stream through a restart and a crash and checks the video. It needs `jq` and `sudo`. The same test runs on both processors before every publication.
