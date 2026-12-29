# Channels

![Channels](images/channels.jpg)

The page has three parts:

- **Recording now**: time, size, quality and the number of chat messages, with a **Stop** button
- **Needs your attention**: channels the panel cannot check, with the reason and a button that leads to the solution
- **Other channels**: live and not live

## What the buttons do

| Button | Effect |
|---|---|
| **Auto** | record automatically as soon as the stream is live |
| **Record** | start now, even when automatic recording is off |
| **Stop** | end the recording. The video goes to the library, and automatic recording waits for the next stream |
| **Check** | check now instead of waiting for the next turn |
| **Set up** | settings of the channel |

## Settings of a channel

| Setting | Meaning |
|---|---|
| Channel link | address of the stream. `https://` may be left out |
| Name in the panel | empty: taken from the address |
| Quality | empty: as in the common settings. See [Recording and quality](Recording-and-Quality.md) |
| Record automatically | on for new channels |
| Token | Twitch: the common token or a separate one |
| Skip Twitch ads | passes `--twitch-disable-ads` to streamlink |
| Low latency | passes `--twitch-low-latency`: closer to live, less tolerant of a weak connection |
| Access to Patreon | own `session_id`, empty: the common one |
| Sign-in with cookies | own `cookies.txt` |

Under **More**:

| Setting | Meaning |
|---|---|
| Chat | as in the common settings, always, or never. Twitch only |
| Check every, seconds | empty: as in the common settings. At least 15 |
| File name template | see [Recording and quality](Recording-and-Quality.md) |
| Proxy, HTTP headers | see [Accounts and access](Accounts-and-Access.md) |
| Account e-mail, Password | for streamlink plugins that sign in this way |
| Extra streamlink arguments | separated by spaces, for example `--hls-live-edge 6`. Quotes are not supported |

**Check the channel** tries the settings before you save them. It shows the available streams and the one that would be recorded.

Deleting a channel ends its recording and removes its cookies. Finished videos stay in the library.

## Which sites work

Everything [streamlink has a plugin for](https://streamlink.github.io/plugins.html), and direct links to HLS streams (`.m3u8`). Patreon works with a plugin that comes with the panel.

Channels have letter badges. To use your own pictures put files named after the platform into the `icons` folder of the data folder, for example `twitch.svg`, `kick.png` or `youtube.webp`. A restart is not needed.
