# Telegram bot

The bot sends notifications and controls the panel from a phone. It connects to Telegram by itself, so the panel does not have to be reachable from the internet. Only [the panel inside Telegram](#the-panel-inside-telegram) needs an address.

## Setting it up

1. Write to [@BotFather](https://t.me/BotFather), send `/newbot` and copy the token it gives you.
2. Open **Settings → Notifications → Telegram**, paste the token, turn the bot on and save.
3. Open your bot in Telegram and send `/start`. It answers with your numeric ID.
4. Put the ID into **Who may write to the bot** and save. Several IDs are separated by commas, up to 50.
5. Press **Send a test**.

The bot answers only the people on the list and only in private chats. Everyone else just learns their own ID.

**Allow control from Telegram** decides whether the bot may change anything. When it is off, the bot only shows information.

## A stream is one message

When a stream starts, the bot sends a card, and the same message follows the stream:

1. **Live**: the title and a button to record, or a note that the recording starts by itself.
2. **Recording**: how long, how big, the quality, the free space and a fresh picture, with a button to stop. It is updated about once a minute, without a sound.
3. **Being prepared**: the video is converted.
4. **Ready**: the finished video with a picture, its length, size and best moments, and the buttons *Keep* and *To the trash*. This one comes as a new message with a sound, and the old card disappears.

A recording that was started by hand gets a silent card. A card that you delete does not come back. After a restart of the panel the cards go on.

## Menu

`/menu` opens a menu that stays in one message: channels, recordings, processing, disk and your settings.

- **Send a link** to a channel, and the bot asks whether to add it, with recording or only with notifications.
- **Send any other text**, and the bot looks for it in the recordings: a title, a name or a date.
- **To the trash** works at once, and *Bring back* is right there. The trash can be opened and emptied, the bot asks before it deletes anything for good. How long videos stay in the trash is set in [Storage](Storage-and-Cleaning.md).

| Command | What it does |
|---|---|
| `/menu` | the menu |
| `/dashboard` | live dashboard, see below |
| `/channels` | channels; press one to record, stop or check it |
| `/recordings`, `/recordings name` | videos, or a search |
| `/trash` | the trash |
| `/jobs` | processing |
| `/disk` | free space and what takes it |
| `/settings` | your notifications, quiet hours and language |
| `/add <address>` | add a channel that is recorded |
| `/stats` | statistics |
| `/log`, `/log all` | problems from the event log, or all entries |
| `/notifications` | recent notifications |
| `/health` | health checks |
| `/whoami` | your ID |
| `/help` | list of commands |

## Settings of each person

Everybody on the list has their own `/settings`:

- each group of notifications comes with a sound, without it or not at all
- in quiet hours everything comes without a sound. The hours are those of the server, and the bot shows its time
- the language of the bot

The table in **Settings → Notifications** comes first: what is switched off for Telegram there cannot be switched on in the bot.

## Clips

*Cut a clip* on the screen of a recording sends a widget with the line of chat activity. Press a moment or any place of the line, choose the length (15 seconds to 2 minutes) and press **Cut and send**. The clip comes to the chat and is kept in the panel, in the folder `Clips` of the kept videos. It is cut without re-encoding, so it may begin a few seconds earlier.

*Send here* sends a whole video. Telegram takes files of up to 50 MB from bots. For a larger one the bot asks whether to compress a copy, the original does not change. With your own Bot API server (`STUDIO_TELEGRAM_API`) the limit is 2000 MB.

If your Telegram does not support widgets, the place is chosen with buttons.

## Dashboard

`/dashboard` sends a [Telegram widget](https://core.telegram.org/bots/widgets) with three tabs:

- **Channels**: who is live or recorded, with buttons to record and stop
- **Processing**: the last jobs and their progress
- **Disk**: free space and how much was recorded on each of the last 7 days

It updates by itself when something changes. A new `/dashboard` replaces the old one. If your Telegram does not support widgets, the bot sends the menu and says why.

## The panel inside Telegram

The whole panel can open in a window of Telegram, with the player, the chat and the settings. It signs you in by your Telegram account, without a password.

1. The panel needs an address with HTTPS and a valid certificate, for example `https://studio.example.com`. How to get one: [Security and HTTPS](Security-and-HTTPS.md). The address has to open on the device where you use Telegram. It may be reachable only in your home network or VPN.
2. Enter it in **Settings → Notifications → Telegram → Address of the panel** and save.
3. In a minute the button **Panel** appears beside the text field of the bot. If it does not, send `/start`. The menu gets **Open the panel**, and recordings get **Watch**.

- **Everybody on the list gets the whole panel**, with its settings and accounts. When **Allow control from Telegram** is off, they can look and watch but change nothing.
- Somebody taken off the list loses access at once, also when their window is still open. The same happens when the bot is switched off or the address is cleared.
- The panel is light or dark like Telegram until you choose a theme.
- **Download** opens the browser, where you sign in with the password. To get a video in the chat, use *Send here* in the bot.
- In Telegram Web some browsers do not let the panel remember the sign-in. The apps for phones and computers do not have this limit.

Without an address everything else in the bot works as before.

## Good to know

- The token is never shown again and is masked in errors.
- Pictures and tables need a recent Telegram. If your own Bot API server is too old for them, the bot sends ordinary text.
- Commands sent while the panel was off are skipped, not carried out later.
