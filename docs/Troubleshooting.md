# Troubleshooting

Look at two places first: **Settings → System** (health) and **Settings → Log**, where every error has details with the output of streamlink.

## The panel does not open

```bash
sudo systemctl status streamlink-studio
sudo journalctl -u streamlink-studio -e
```

- `address already in use`: another program uses the port. Choose another one: `--configure --port=9000` of [the script](Installation.md#who-can-open-the-panel).
- It works on the server but not from another computer: open the port in the firewall, for example `sudo ufw allow 8080/tcp`.
- `permission denied` for a folder: see [Videos on another disk](Installation.md#videos-on-another-disk).

## A live stream is not recorded

1. Open the channel and press **Check the channel**.
2. If the stream is visible, look whether **Record automatically** is on. After **Stop** automatic recording waits for the next stream; press **Record** to go on now.
3. If it is not visible, try streamlink itself:

   ```bash
   sudo -u streamlink-studio /opt/streamlink-studio/venv/bin/streamlink "https://www.twitch.tv/name"
   ```

4. If streamlink fails too, update it with the script, see [Updates and backup](Updates-and-Backup.md).

## The site asks to sign in

See [Accounts and access](Accounts-and-Access.md). A token, cookies and `session_id` become invalid when you sign out of the site in the browser or change the password. Copy them again.

## The quality is lower than expected

**Check the channel** shows what the site offers. Some sites give the best quality only to signed-in users.

## A video does not play in the browser

Convert it with **To MP4**. If it still does not play, the browser probably does not know the codec, for example H.265. Download the video and open it in VLC or mpv, or compress it with H.264.

## There is ad time or a gap in the recording

Twitch shows ads instead of the stream. A token of an account with Turbo or a subscription to the channel helps. **Skip Twitch ads** cuts the ads out, but the video then has a gap in their place.

## No moments are found

They are found by the chat. Turn on saving the chat with the format **All data, .jsonl**. It works for new Twitch recordings.

## The disk fills up

Automatic cleaning is off at first, see [Storage and cleaning](Storage-and-Cleaning.md). Remember that the trash takes up space too.

## FTP connects but shows no files

The data ports are closed. Set a range and the public IP, see [FTP access](FTP-Access.md), and choose passive mode in the client.

## Telegram is silent

Press **Send a test**. The bot can write to you only after you have sent it `/start`. Check that your ID is on the list and that no other program uses the same token.

## The update button is missing

The program has no right to replace itself. Run the script once:

```bash
curl -fsSL https://raw.githubusercontent.com/Karatells/streamlink-studio/main/install.sh | sudo bash -s -- --update
```

## I forgot the password

It is in `/etc/streamlink-studio.env`:

```bash
sudo grep STUDIO_ /etc/streamlink-studio.env
```

## Reporting a problem

[Open an issue](https://github.com/Karatells/streamlink-studio/issues) with the version (**Settings → Updates**), what you did, and the entry from the log. Look through the text first and remove anything private.
