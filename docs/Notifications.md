# Notifications

New events appear on the **Activity** page, where the number of unread ones is shown, and pop up in a corner of the panel. The last 300 are kept.

**Settings → Notifications** has one table: events in the rows, and the panel, Telegram and Gotify in the columns. Each can be switched separately, so an event may go to the phone without appearing in the panel.

| Event | When |
|---|---|
| Stream started | a channel went live |
| Stream ended | a stream is over |
| Recording failed | streamlink could not record |
| Access problem | the site asks to sign in or refuses the token |
| Processing started, finished, failed | conversion, cutting, joining, compression |
| Update available | there is a new version |
| Low disk space | less free space than set in [Storage](Storage-and-Cleaning.md) |
| Automatic cleaning | how many videos were deleted |

The same error is repeated at most once an hour. Streams that were already live when the panel started do not produce "Stream started".

Telegram has [its own page](Telegram-Bot.md).

## Gotify

[Gotify](https://gotify.net) is a server for push messages that you run yourself.

1. In Gotify open **Apps**, create an application and copy its token.
2. In the panel open **Settings → Notifications → Gotify** and enter the address of the server and the token.
3. Choose the language of the messages and press **Send a test**.
4. Turn Gotify on and save.

The priority is 4 for ordinary messages, 6 for warnings and 8 for errors. The result of the last delivery is shown next to the test button.
