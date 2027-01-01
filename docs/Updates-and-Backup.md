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

**Settings → Backup** saves the channels and the settings to one file. Videos are not in it.

| Backup | What is inside |
|---|---|
| Without passwords | all channels and settings. Tokens, passwords, `cookies.txt`, account e-mails, HTTP headers, and proxies, links and streamlink arguments with a password or a key in them are left out |
| With passwords and keys | everything above, the secrets too. The file is encrypted with a password that you choose |

> [!WARNING]
> Nobody can open the encrypted file without its password, and the password cannot be recovered. Keep both in safe places.

For the backup with passwords the panel also asks for the password that you sign in with.

Neither file contains what belongs to one server: the sign-in and the address of the panel, the paths of streamlink and ffmpeg, the public address of FTP, the folders of the videos. The watch history is not included either.

### Restoring

1. Open **Settings → Backup → Restore** and choose the file.
2. Look at what it changes: new channels, channels that will be updated, secrets that have to be entered by hand.
3. Press **Restore**.

- Channels that are here but not in the file stay, unless you switch on **Delete channels that are not in the file**.
- A file without passwords does not touch the tokens and passwords that are already in this panel.
- A file with passwords replaces them.
- Telegram, Gotify and FTP stay off until they have their token or password.
- The settings from before are kept in the data folder, in `studio.json.before-restore`. The next restore replaces that copy.

A file of an older version fits a newer panel. If the file is from a newer version, update the panel first.

### Everything as an archive

The whole data folder without videos, from the command line:

```bash
sudo tar -czf studio-settings.tar.gz --exclude=recordings --exclude=saved --exclude=thumbs --exclude=tmp -C /var/lib streamlink-studio -C /etc streamlink-studio.env
sudo chmod 600 studio-settings.tar.gz
```

The archive is not encrypted and contains tokens and passwords. Keep it in a safe place. Copy the videos separately, for example `/var/lib/streamlink-studio/saved`.

## Moving to another server

### Without the videos

1. In the old panel open **Settings → Backup** and download the backup with passwords and keys.
2. Stop the old panel: `sudo systemctl disable --now streamlink-studio`. Two panels would record the same streams twice, and a Telegram bot works with only one of them.
3. [Install](Installation.md) the panel on the new server and restore the file there.

If the panel opens inside Telegram and its address has changed, enter the new one in **Settings → Notifications → Telegram**.

### With the videos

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
