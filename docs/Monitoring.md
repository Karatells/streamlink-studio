# Monitoring

## Health

**Settings → System** checks that channels are being checked, the folders can be written to, there is enough free space, and streamlink and ffmpeg are found.

For other programs there is `/healthz`. It needs no sign-in and answers 200, or 503 if the checking of channels has stopped:

```bash
curl -f http://localhost:8080/healthz
```

## Log

**Settings → Log** shows what the panel did, with the output of streamlink for errors. The log of the service:

```bash
sudo journalctl -u streamlink-studio -e
```

## Prometheus

The metrics are at `/metrics`. If the panel has a password, give Prometheus its own token. In `/etc/streamlink-studio.env`:

```ini
STUDIO_METRICS_TOKEN=a-long-random-string
```

Restart the panel and add this to `prometheus.yml`:

```yaml
scrape_configs:
  - job_name: streamlink-studio
    static_configs:
      - targets: ["server:8080"]
    authorization:
      credentials: a-long-random-string
```

The token opens nothing but the metrics. The name and the password of the panel work too (`basic_auth`).

### Metrics

All names begin with `streamlink_studio_`.

| Name | Meaning |
|---|---|
| `build_info`, `uptime_seconds`, `update_available` | version, time without a restart, 1 if there is an update |
| `health_status` | 0 fine, 1 warning, 2 error |
| `channels`, `channels_by_status` | number of channels, by state |
| `channel_live`, `channel_recording` | 1 while a channel is live or being recorded |
| `channel_recording_seconds`, `channel_last_check_timestamp_seconds` | length of the recording, time of the last check |
| `recordings_active` | recordings running now |
| `checks_total`, `recordings_started_total`, `recordings_finished_total` | counters, by result |
| `library_files`, `library_bytes` | temporary videos |
| `library_saved_files`, `library_saved_bytes` | kept videos |
| `disk_total_bytes`, `disk_free_bytes`, `disk_used_bytes` | the disk with the recordings |
| `jobs_running`, `jobs_queued`, `jobs_total` | processing |
| `notifications_total`, `notifications_unread` | notifications |
| `gotify_sent_total`, `gotify_failed_total` | deliveries to Gotify |
| `chat_messages_total` | saved chat messages |
| `cleanup_files_total`, `cleanup_bytes_total` | what automatic cleaning deleted |

Example of an alert:

```yaml
groups:
  - name: streamlink-studio
    rules:
      - alert: StudioUnhealthy
        expr: streamlink_studio_health_status == 2 or up{job="streamlink-studio"} == 0
        for: 5m
```

## Grafana

Download the dashboard in **Settings → System**, or take [the file from the repository](https://github.com/Karatells/streamlink-studio/blob/main/web/grafana/streamlink-studio-dashboard.json). In Grafana open **Dashboards → New → Import**, upload it and choose your Prometheus.
