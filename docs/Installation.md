# Installation

This page is about the installation script. There is also a [Docker image](Docker.md).

## What you need

- Linux with systemd
- A 64-bit processor: x86-64 (`amd64`) or ARM64 (`aarch64`), for example a Raspberry Pi with a 64-bit system
- Disk space for the videos. An hour of 1080p usually takes several gigabytes

The script supports `apt`, `dnf`, `yum`, `pacman` and `zypper`. With another package manager install `curl`, `python3` (with `venv` and `pip`) and `ffmpeg` yourself first.

## The script

It asks what to do:

```bash
curl -fsSL https://raw.githubusercontent.com/Karatells/streamlink-studio/main/install.sh | sudo bash
```

The same without questions:

```bash
curl -fsSL https://raw.githubusercontent.com/Karatells/streamlink-studio/main/install.sh | sudo bash -s -- --install --channel=stable --port=8080 --user=admin --password='change-me'
```

If you prefer to read the script before running it:

```bash
curl -fsSLO https://raw.githubusercontent.com/Karatells/streamlink-studio/main/install.sh
less install.sh
sudo bash install.sh
```

| Option | Meaning |
|---|---|
| `--install` | install |
| `--update` | update, videos and settings stay |
| `--uninstall` | remove the program, videos and settings stay |
| `--purge` | together with `--uninstall`: also delete **all videos and settings** |
| `--channel=stable` | `stable`, `beta` or `nightly`, see [Updates and backup](Updates-and-Backup.md) |
| `--port=8080` | port of the panel, only for the first installation |
| `--user=…` `--password=…` | name and password for the panel, only for the first installation |

The last two rows are written to `/etc/streamlink-studio.env` once. Later change them there, see [Configuration](Configuration.md).

### What the script does

1. Installs `curl`, `python3` and `ffmpeg` if they are missing.
2. Installs or updates streamlink in its own Python environment, so the streamlink of the system is not touched.
3. Downloads the program for your processor and compares its checksum.
4. Creates the user `streamlink-studio` and a systemd service of the same name.
5. Starts the service. If an update does not start, the previous version is put back.

| Path | What is there |
|---|---|
| `/opt/streamlink-studio` | the program and streamlink |
| `/var/lib/streamlink-studio` | settings, videos, cookies |
| `/etc/streamlink-studio.env` | port, folders, name and password |
| `/etc/systemd/system/streamlink-studio.service` | the service |

## The service

```bash
sudo systemctl status streamlink-studio
```

```bash
sudo systemctl restart streamlink-studio
```

```bash
sudo journalctl -u streamlink-studio -f
```

## Videos on another disk

The service may write only to its own folders, so another disk has to be allowed. For `/mnt/media`:

```bash
sudo mkdir -p /mnt/media/recordings /mnt/media/saved
sudo chown -R streamlink-studio:streamlink-studio /mnt/media/recordings /mnt/media/saved
sudo systemctl edit streamlink-studio
```

Put this into the editor that opens:

```ini
[Service]
ReadWritePaths=/mnt/media/recordings /mnt/media/saved
```

Set the folders in `/etc/streamlink-studio.env`. `STUDIO_RECORDINGS` is already there, change it instead of adding a second line:

```ini
STUDIO_RECORDINGS=/mnt/media/recordings
STUDIO_SAVED=/mnt/media/saved
```

Move the old videos if there are any, then restart:

```bash
sudo systemctl restart streamlink-studio
```

Keep both folders on the same disk: then pressing **Keep** moves a video at once instead of copying it. Folders under `/home` do not work, the service has no access to it.

## Without the script

Download the archive (`amd64` or `arm64`) and check it:

```bash
curl -fLO https://github.com/Karatells/streamlink-studio/releases/latest/download/streamlink-studio_linux_amd64.tar.gz
curl -fLO https://github.com/Karatells/streamlink-studio/releases/latest/download/checksums.txt
sha256sum -c --ignore-missing checksums.txt
tar -xzf streamlink-studio_linux_amd64.tar.gz
```

Run it. `streamlink`, `ffmpeg` and `ffprobe` must be in `PATH`:

```bash
STUDIO_DATA=./data STUDIO_USER=admin STUDIO_PASS='change-me' ./streamlink-studio
```

The panel opens at `http://localhost:8080`. The button in **Settings → Updates** restarts the program by itself only when it runs under systemd; otherwise start it again by hand.

## Removing

The program only:

```bash
curl -fsSL https://raw.githubusercontent.com/Karatells/streamlink-studio/main/install.sh | sudo bash -s -- --uninstall
```

With all videos and settings in `/var/lib/streamlink-studio`:

```bash
curl -fsSL https://raw.githubusercontent.com/Karatells/streamlink-studio/main/install.sh | sudo bash -s -- --uninstall --purge
```
