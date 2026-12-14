# PaymentsBot operations

## Incoming payment webhooks

The app writes accepted incoming payment events to the `payment_webhook_queue`
Docker volume before returning HTTP 200 to a bank. A background worker saves
them to MySQL and retries failures; processed events are retained for 90 days
for webhook deduplication. Events still waiting for processing remain in the
volume across app container restarts.

Queue retry logs include the bank source and external payment ID. If the queue
volume cannot be written (for example, the host disk is full), the webhook
returns HTTP 500 so the bank can retry delivery. The queue is local to the VPS,
so it does not protect against loss of the VPS or its Docker volumes; reconcile
payments with bank statements for that failure case.

## External logs with Grafana Cloud

The optional Alloy service forwards logs from the `app` container to Grafana Cloud Logs. It reads the current app log from the beginning when its source is first initialized, then keeps its read positions in a named volume so it can resume after a restart. Reinitializing the source can replay the current log file.

1. Create a Grafana Cloud stack and a token with permission to write logs.
2. Add these values to the server's `.env` file (see `.env.example`):
   - `GRAFANA_CLOUD_LOKI_URL`: the full Loki push URL ending in `/loki/api/v1/push`.
   - `GRAFANA_CLOUD_LOKI_USER`: the Loki instance ID / Basic Auth username.
   - `GRAFANA_CLOUD_LOKI_TOKEN`: the token used as the Basic Auth password.
3. Start Alloy from the project directory:

   ```sh
   docker compose --profile observability up -d alloy
   ```

The Alloy service reads Docker metadata through `/var/run/docker.sock` and tails the Snap Docker log directory mounted read-only. Treat access to the Docker socket as privileged. Logs are sent to Grafana Cloud, so avoid logging credentials, webhook request bodies, or full payment objects.

vps ssh root@144.31.188.194

## App health alerts

The app container exposes `/health`, and Docker marks it unhealthy if it stops
responding. A host systemd timer checks that health state once a minute and sends
a Telegram alert after a sustained failure, then a recovery message when the app
is healthy again. Install or refresh the monitor on the VPS after pulling changes:

```sh
install -m 0644 ops/paymentsbot-watchdog.service /etc/systemd/system/
install -m 0644 ops/paymentsbot-watchdog.timer /etc/systemd/system/
systemctl daemon-reload
systemctl enable --now paymentsbot-watchdog.timer
```

The watchdog uses the app's `BOT_TOKEN` and alerts chat `877804669` by default.
Set `SERVER_ALERT_CHAT_ID` in the VPS `.env` to override the destination. Since
the watchdog runs on the VPS, an external uptime monitor is still needed to alert
while the whole VPS is powered off or unreachable.

## Private Codex assistant in MAX

The VPS has the optional project administration assistant enabled for the configured owner.
Deploy the app using the Codex overlay so its private runtime settings are retained:

```sh
docker compose -f docker-compose.yml -f docker-compose.codex.yml up -d --build app codex-agent
```

See [Codex operations](ops/CODEX.md) for login, permissions, limits, and rollback.
