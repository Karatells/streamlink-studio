# FTP access

The panel has its own FTP server. It opens the folders with **kept** videos to programs such as FileZilla, WinSCP or a file manager on a phone.

## Turning it on

Open **Settings → FTP access**, enter a name and a password of at least 8 characters, turn FTP on and save.

| Setting | Meaning |
|---|---|
| Port | 2121 at first |
| Read-only | watch and download, change nothing |
| Only with encryption (FTPS) | refuses connections without encryption |
| Data ports | a range such as `50000-50100`, needed behind a router, a firewall or in a container |
| Public IP | the outer IPv4 address, needed behind a router |

Settings of the client: the address of the server, port 2121, **explicit FTP over TLS**, **passive mode**. Active mode is not supported.

The certificate is created by the panel, so the client warns about it at the first connection. Compare the fingerprint with the one in the settings.

> [!CAUTION]
> Plain FTP sends the password openly. Outside of your home network turn on **Only with encryption**.

## Access from outside

Open the port of the server and the range of data ports on the router and in the firewall, and enter both the range and the public IP. For example with `ufw`:

```bash
sudo ufw allow 2121/tcp
sudo ufw allow 50000:50100/tcp
```

## Good to know

- A file appears under its name only when it is uploaded completely. An interrupted download can be resumed.
- Renaming and moving keeps the streamer and the date of a video, and takes its chat along.
- Files deleted over FTP do not go to the trash.
- Five wrong passwords block an address for 10 minutes.
