# Updates and backup

## Update channels

| Channel | What it is |
|---|---|
| Stable | finished releases |
| Beta | the newest numbered version, previews of the next release included |
| Nightly | built from every change, may break |

The channel is remembered from the installation. Another one can be chosen in **Settings → Updates**.

## Updating

In Docker: `docker compose pull && docker compose up -d`, see [Docker](Docker.md#update).

**In the panel.** Open **Settings → Updates** and press **Update**. The panel downloads the new version, compares the checksum, tries to start it, replaces the program and restarts.

**With the script.** It also updates streamlink:

```bash
curl -fsSL https://raw.githubusercontent.com/Karatells/streamlink-studio/main/install.sh | sudo bash -s -- --update
```

A running recording goes on in the same file, see [Recording and quality](Recording-and-Quality.md#restarts).

> [!TIP]
> Sites change often. If recordings of one site stop working, update streamlink with the script: the button in the panel updates only the panel.

## Returning to the previous version

The previous program is kept next to the new one:

```bash
sudo systemctl stop streamlink-studio
sudo mv /opt/streamlink-studio/streamlink-studio.prev /opt/streamlink-studio/streamlink-studio
sudo systemctl start streamlink-studio
```

## Backup

Settings without videos:

```bash
sudo tar -czf studio-settings.tar.gz --exclude=recordings --exclude=saved --exclude=thumbs --exclude=tmp -C /var/lib streamlink-studio -C /etc streamlink-studio.env
sudo chmod 600 studio-settings.tar.gz
```

The archive contains tokens and passwords. Keep it in a safe place. Copy the videos separately, for example `/var/lib/streamlink-studio/saved`.

## Moving to another server

1. Install the panel on the new server and stop it there:

   ```bash
   sudo systemctl stop streamlink-studio
   ```

2. Stop the old one in the same way.
3. Copy `/var/lib/streamlink-studio` and `/etc/streamlink-studio.env` to the same places:

   ```bash
   sudo rsync -a /var/lib/streamlink-studio/ root@new-server:/var/lib/streamlink-studio/
   sudo rsync -a /etc/streamlink-studio.env root@new-server:/etc/
   ```

4. On the new server give the files to the service and start it:

   ```bash
   sudo chown -R streamlink-studio:streamlink-studio /var/lib/streamlink-studio
   sudo chown root:streamlink-studio /etc/streamlink-studio.env
   sudo systemctl start streamlink-studio
   ```
