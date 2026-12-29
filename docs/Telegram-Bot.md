# Telegram bot

The bot sends notifications and controls the panel from a phone. It connects to Telegram by itself, so the panel does not have to be reachable from the internet.

## Setting it up

1. Write to [@BotFather](https://t.me/BotFather), send `/newbot` and copy the token it gives you.
2. Open **Settings → Notifications → Telegram**, paste the token, turn the bot on and save.
3. Open your bot in Telegram and send `/start`. It answers with your numeric ID.
4. Put the ID into **Who may write to the bot** and save. Several IDs are separated by commas, up to 50.
5. Press **Send a test**.

The bot answers only the people on the list and only in private chats. Everyone else just learns their own ID.

**Allow control from Telegram** decides whether the bot may change anything. When it is off, the bot only shows information.

## Commands

| Command | What it does |
|---|---|
| `/status` | overview |
| `/dashboard` | live dashboard, see below |
| `/channels` | channels; press one to record, stop or check it |
| `/recording` | what is being recorded now |
| `/recordings`, `/recordings name` | videos, of one streamer if you add the name; they can be kept or deleted |
| `/stats` | statistics |
| `/jobs` | processing |
| `/log`, `/log all` | problems from the event log, or all entries |
| `/notifications` | recent notifications |
| `/health` | health checks |
| `/notify` | choose which notifications the bot sends |
| `/add <address>` | add a channel |
| `/whoami` | your ID |
| `/help` | list of commands |

> [!WARNING]
> Videos deleted from Telegram do not go to the trash. The bot asks for a confirmation.

A message about a stream has buttons to record it and to open it.

## Dashboard

`/dashboard` sends a [Telegram widget](https://core.telegram.org/bots/widgets) with the state of the channels, buttons to record and stop, free disk space and running jobs. It updates by itself when something changes. A new `/dashboard` replaces the old one. If your Telegram does not support widgets, the bot sends the ordinary status and says why.

## Good to know

- The token is never shown again and is masked in errors.
- Commands sent while the panel was off are skipped, not carried out later.
