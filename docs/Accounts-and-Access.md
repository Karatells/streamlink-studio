# Accounts and access

Many streams are open to everyone and need nothing. An account is needed for subscriber and member streams, for age-restricted videos, and to get rid of Twitch ads if you have Turbo or a subscription.

Common values are in **Settings → Accounts**. Almost all of them can be replaced for one channel in its own settings.

> [!CAUTION]
> A token, `cookies.txt` and `session_id` give access to your account. Never show them to anyone. Protect the panel with a password, see [Security and HTTPS](Security-and-HTTPS.md).

## Twitch token

1. Sign in to Twitch in a browser.
2. Press F12 and open **Application** (Chrome, Edge) or **Storage** (Firefox).
3. Open **Cookies → https://www.twitch.tv** and copy the value of `auth-token`.
4. Paste it into **Settings → Accounts → Twitch**.

Signing out of Twitch or changing the password makes the token invalid. The panel then shows that Twitch does not accept it.

## Patreon session_id

Needed to record Patreon livestreams of the creators you support.

1. Sign in to Patreon in a browser.
2. Press F12 and open **Application** or **Storage**.
3. Open **Cookies → https://www.patreon.com** and copy the value of `session_id`.
4. Paste it into **Settings → Accounts → Patreon**, or into the settings of one channel.

The address of the channel is `https://www.patreon.com/<creator>`. The value is sent to patreon.com only. A missing or outdated `session_id` is shown as an access problem, not as "not live". A `cookies.txt` of the channel that contains `session_id` is used before the common value.

The Patreon plugin is part of the program and is written to the `plugins` folder of the data at every start.

## cookies.txt

For sites where you have to be signed in, for example YouTube members-only and age-restricted streams.

1. Sign in to the site in a browser.
2. Save the cookies with an extension that exports the Netscape format, such as *Get cookies.txt LOCALLY*.
3. Upload the file in **Settings → Accounts**, or in the settings of one channel.

Only the cookies that belong to the site of the channel are used. The file may be up to 2 MB.

## Proxy and headers

**Proxy** is an address such as `http://user:password@host:3128` or `socks5://host:1080`. A channel may have its own.

**HTTP headers** exist only in the settings of a channel, one per line: `Name=Value`. `Name: Value` works too.

## E-mail and password

Some streamlink plugins sign in with an e-mail and a password. The panel passes them to the plugin of the channel as `--<plugin>-email` and `--<plugin>-password`. If the plugin has no such options, the check of the channel reports an error; leave the fields empty then.

## Where the secrets are kept

In `studio.json` and the `cookies` folder of the data folder, readable only by the user of the service. The panel never shows them again. They are passed to streamlink through a temporary private file, so they do not appear in the list of processes, and they are masked in the event log.
