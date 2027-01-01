# Security and HTTPS

The panel stores access to your accounts. Set a password even at home, and open it to the internet only over HTTPS.

## Password

In `/etc/streamlink-studio.env`:

```ini
STUDIO_USER=admin
STUDIO_PASS=a-long-password
```

```bash
sudo systemctl restart streamlink-studio
```

- "Remember me" keeps a device signed in for 30 days and is renewed while you use the panel. Without it the sign-in ends with the browser, after 12 hours at the latest.
- Five wrong passwords block an address for 5 minutes.
- The panel [inside Telegram](Telegram-Bot.md#the-panel-inside-telegram) signs in the people on the list of the bot without the password, for 12 hours. It is off until you enter an address for it.
- Changing the password does not sign out devices that are already signed in. To sign out all of them:

```bash
sudo systemctl stop streamlink-studio
sudo rm /var/lib/streamlink-studio/sessions.json
sudo systemctl start streamlink-studio
```

## HTTPS with a reverse proxy

The panel itself speaks only HTTP. HTTPS is added by a web server in front of it. Let the panel listen only on this computer:

```ini
STUDIO_ADDR=127.0.0.1:8080
```

### Caddy

Gets a certificate by itself:

```caddy
studio.example.com {
    reverse_proxy 127.0.0.1:8080
}
```

### nginx

```nginx
server {
    listen 443 ssl;
    server_name studio.example.com;

    ssl_certificate     /etc/letsencrypt/live/studio.example.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/studio.example.com/privkey.pem;

    # large uploads, without a copy on the disk of nginx
    client_max_body_size 0;
    proxy_request_buffering off;
    proxy_buffering off;

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host $http_host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_read_timeout 1h;
    }
}
```

`Host` must be passed on: the panel compares it with the address of the page and refuses requests from other sites. `X-Real-IP` is needed so that a wrong password blocks the visitor and not the proxy.

## Without opening it to the internet

**A VPN** such as WireGuard or Tailscale. Let the panel open only through it: **Settings → Access to the panel**, or `--listen=wg0` of [the script](Installation.md#who-can-open-the-panel), or `STUDIO_PUBLISH` in [Docker](Docker.md#address-and-port). Then connect to the VPN and open the address that the server has there, for example `http://10.8.0.1:8080`. Keep the password: everybody in the VPN reaches the panel.

**An SSH tunnel**:

```bash
ssh -L 8080:127.0.0.1:8080 user@server
```

Then open `http://localhost:8080`.

## What is protected

- Tokens, passwords and `session_id` are never sent back to the browser. The files with them can be read only by the user of the service.
- They are not visible in the list of processes and are masked in the log.
- The service runs as its own user and can write only to its own folders.
- Updates are installed only if the checksum matches.
- Without a sign-in only the sign-in page, the files of the app and `/healthz` are available.

Do not publish `studio.json`, the `cookies` folder or a full backup.
