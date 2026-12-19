[Bahasa Indonesia](../monitoring.md) | **English**

# Monitoring & Alerts

Internal monitoring, webhook alerts, health checks, and noindex mode
for test environments.

## Internal monitoring

- Every request is recorded lightly in memory (per-minute buckets, the
  last 24 hours): total requests, 5xx errors, average latency, and a
  latency histogram for an approximate p95 (bin boundaries, not exact).
- Hourly aggregates are flushed every minute to the `monitor_hourly`
  table (migration `0008`), so the 24-hour numbers survive a restart.
  Aggregates older than 90 days are cleaned up automatically.
- The admin **Monitoring / Alert** page (`/admin/monitoring`, admins
  only): database status, version, environment, process uptime, 1-hour
  and 24-hour error rates, average + p95 latency, and the most recent
  5xx requests (paths without query strings, so tokens in a query are
  never recorded). Indonesian and English (`/en/`) pages are monitored
  the same way; there is nothing language-specific to configure.
- `GET /healthz` stays lightweight (`OK`) for load balancers and
  external monitors. `GET /healthz/detail` returns detailed JSON and
  can only be opened by a logged-in admin or by an external monitor
  presenting the `HEALTH_TOKEN` env value (header
  `Authorization: Bearer <token>` or `X-Health-Token`). With neither,
  it answers `401` with no detail.

## Webhook alerts

Configured on the Monitoring page (admins only):

- A generic webhook URL: alerts are sent as a `POST` with JSON
  (`event`, `site`, `env`, `version`, `time`, `message`, `details`)
  only to the URL the admin entered. Timeout: 5 seconds.
- An optional secret is sent as the `X-JuGoBlog-Alert-Secret` header,
  stored in the database, and **never shown again**; leaving the secret
  field empty means "unchanged", and ticking "Delete secret" clears
  it.
- Automatic triggers: 5xx errors reaching the threshold (default
  **5 errors within 5 minutes**), or the internal database health
  check failing (pinged every minute; an alert on the healthy→failed
  transition and one recovery alert). A default 30-minute cooldown per
  alert type prevents spam.
- The **Test Alert** button sends one test alert (it works even while
  automatic alerts are disabled) so the webhook can be proven before
  being switched on.
- Every delivery and failure is recorded in the Audit Log
  (`monitoring.alert`, `monitoring.alert_test`) — only the webhook
  host, never the full URL or the secret.

### An honest limitation: "the blog is completely down"

Alerts from inside the application can only be sent while the
application process is alive. If the server or process dies entirely,
there is nothing left to send an alert. For down detection, set up an
**external monitor** (an uptime service outside the server) that hits
`/healthz` regularly; use `/healthz/detail` + `HEALTH_TOKEN` if that
monitor needs to tell "process alive but database dead" apart (status
`degraded`, HTTP 503).

## One-command test-environment deploy + noindex

For operators using the example deploy setup in this repo, from the
repo root:

```bash
./scripts/deploy-staging.sh            # backup -> build -> up -> health -> verify noindex
./scripts/deploy-staging.sh --no-backup
DRY_RUN=1 ./scripts/deploy-staging.sh  # print the commands only
```

The script fails hard if the test environment's env file is missing,
`/healthz` is not healthy within 60 seconds, `robots.txt` does not
contain `Disallow: /`, or the `X-Robots-Tag: noindex` header is
absent.

Noindex is layered:

1. A staging environment (`APP_ENV=staging` / `NOINDEX=1`) **forces**
   noindex: robots.txt disallow, the `X-Robots-Tag` header, and the
   robots meta. This cannot be switched off from the admin (a staging
   safeguard).
2. In a non-staging environment, an admin can switch noindex on with
   the **site_noindex** toggle on the Monitoring page (with a warning:
   switching it on for a live site removes the site from search).
3. The test environment's Nginx can add the `X-Robots-Tag` header as
   an outer layer.

Note: this script deploys code to an existing test environment; it
does not copy the public site's data. The test environment is a
separate installation that is always noindex.
