# First steps

## 1. Open the panel

The address is `http://<server address>:8080`. If you set a name and a password, a sign-in page appears first. "Remember me" keeps you signed in for 30 days.

The language follows the browser. It can be changed in **Settings → Look and app**.

## 2. Add a channel

Open **Channels → Add channel** and paste the address, for example `https://www.twitch.tv/name`. Press **Check the channel**: the panel shows whether it sees the stream and which quality it would record.

Leave **Record automatically** on and save.

![Channels](images/channels.jpg)

## 3. Wait for the stream

The panel checks each channel once a minute. When the stream starts, the channel moves to **Recording now**. You can also start a recording by hand with **Record** and end it with **Stop**.

If a stream is live but there is a yellow line under **Needs your attention**, the site wants an account. The button next to it leads to the right setting, details are in [Accounts and access](Accounts-and-Access.md).

## 4. Watch it

When the stream ends, the recording is converted to MP4 without quality loss and appears in the **Library**. Press the picture to open it.

New videos are **temporary**. Press **Keep** on those you want: automatic cleaning never touches them.

## 5. What to set up next

- [Automatic cleaning](Storage-and-Cleaning.md), so that the disk does not fill up. It is **off** at first
- [Twitch chat](Twitch-Chat.md), needed to find moments
- [Telegram bot](Telegram-Bot.md) or [Gotify](Notifications.md), to know about streams and problems
- [HTTPS](Security-and-HTTPS.md), if the panel is opened from the internet

## The panel as an app

Over HTTPS the panel can be installed as an app with its own window and icon: **Settings → Look and app**, or the menu of the browser. On an iPhone or iPad open it in Safari, press Share and choose *Add to Home Screen*.
