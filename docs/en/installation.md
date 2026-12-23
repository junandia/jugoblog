[Bahasa Indonesia](../instalasi.md) | **English**

# Installing JuGoBlog

The official ways to install JuGoBlog:

1. **Direct binary** from [GitHub Releases](https://github.com/junandia/jugoblog/releases)
   (Linux/Windows x64), with no PHP/Node involved.
2. **npm**: `npx jugoblog` or `npm install -g jugoblog`
   (the official [`jugoblog`](https://www.npmjs.com/package/jugoblog)
   package; needs Node.js 18+ only for the launcher that downloads the
   official binary and verifies its sha256).
3. **Composer**: `composer global require junandia/jugoblog`, then
   `jugoblog` (the official
   [`junandia/jugoblog`](https://packagist.org/packages/junandia/jugoblog)
   package; needs PHP 8.0+ only for the same launcher).
4. **Docker**: build the image locally from the official
   `Dockerfile` (the publish workflow for
   `ghcr.io/junandia/jugoblog` is prepared, the image is not
   published yet)
   (multi-arch linux/amd64 + linux/arm64; see the Docker section
   below).
5. **From source** with Go 1.26+: `go run ./cmd/jugoblog`.

Once the binary is running, there are two ways to configure it:

1. **The web wizard at `/install/`** (like WordPress's wp-install) —
   for a fresh install from zero, without touching a config file by
   hand.
2. **Manually via environment/CLI** — for operator-managed servers.

Both produce the same installation: migrations run, the generic
**Umum** category and settings are seeded, an admin account exists,
and an initial API token is created. The seed is bilingual: a fresh
install also gets a paired set of welcome articles, "Halo dari
JuGoBlog" at the root URL and "Hello from JuGoBlog" under `/en/`, so
the ID | EN switcher and the `hreflang` alternates work from the very
first page load.

## Requirements

- The JuGoBlog binary (built with Go 1.26+) or Docker.
- MariaDB 11 / MySQL 8 reachable by the application, plus one database
  user. For the wizard, that user needs `CREATE` rights if the
  database does not exist yet, and full rights on the JuGoBlog
  database (migrations create tables).
- The data and uploads folders writable by the application user. In the
  official Docker image that user is non-root, uid 10001, and the data
  folder is `/data`.
- The application port (default 8080) behind Nginx/HTTPS for public
  use. Do not expose the database port to the internet.

## Fresh install via the wizard

1. Run the binary with no database configuration at all:

   ```bash
   ./jugoblog            # or: go run ./cmd/jugoblog
   ```

   In Docker:

   ```bash
   docker build -t jugoblog .
   docker run -d --name jugoblog -p 127.0.0.1:8080:8080 \
     -v jugoblog-data:/data jugoblog
   ```

2. Open `http://localhost:8080/`. Because nothing is installed yet,
   every page is redirected to the wizard at `/install/`:

   ![The JuGoBlog installer wizard](../assets/installer.png)

3. **Step 1 — Welcome.** The wizard checks the requirements: the
   binary's Go version, the MySQL driver, that the config and uploads
   folders are writable, and time zone data. Everything must pass
   before you can continue.
4. **Step 2 — Database.** Enter the host, port, database name, user,
   and password. Tick "Create the database if it does not exist" if
   the user has `CREATE` rights. Click **Test Connection** first; the
   error messages are written to be friendly (wrong user/password,
   host unreachable, database does not exist yet). The JuGoBlog schema
   uses fixed table names, so there is no table-prefix field. A
   database that already contains another JuGoBlog installation is
   rejected — the installer will not overwrite data.
5. **Step 3 — Site Information.** Title, description, site URL (for
   canonicals/sitemap/RSS), time zone (default Asia/Jakarta), and
   language.
6. **Step 4 — Admin Account.** Username, display name, email, and a
   password of at least 10 characters, with a strength meter and a
   **Generate Strong Password** button. Avoid the username `admin` if
   you can.
7. **Step 5 — Summary, then Install.** The installer writes the config
   file `data/config.env` (permissions 600, folder 700), runs the
   migrations, seeds the category/settings, creates the admin
   (bcrypt), the initial API token, and the bilingual pair of first
   articles, "Halo dari JuGoBlog" and "Hello from JuGoBlog".
8. The success page shows the **API token exactly once** — save it in
   a password manager right then. Click **Go to Admin** to log in at
   `/admin/login`.

Once installed, `/install/` locks permanently: opening it redirects to
the homepage, and a repeat install POST is rejected with 403.
Restarting the application stays installed, because the config is read
from `data/config.env` and the "an admin exists" status is checked in
the database.

### Where the config is stored

| Item | Value |
|---|---|
| Config file | `$JUGOBLOG_CONFIG`, or `$DATA_DIR/config.env`, default `data/config.env` |
| File/folder permissions | 600 / 700 |
| Contents | DB host/port/name/user/password, site title/URL, `INSTALLED=1` |
| Priority | **Environment variables win over the config file.** Changing the env always overrides the file. |

The config file must never be committed (the `data/` folder is blocked
by `.gitignore`) and never shared: it contains the database password.

## Manual install via env/CLI

For operator-managed servers:

```bash
export APP_PORT=8080
export SITE_URL=https://blog.example.com
export DB_HOST=127.0.0.1 DB_PORT=3306 DB_NAME=jugoblog
export DB_USER=jugoblog DB_PASSWORD='...'
./jugoblog -migrate   # migrations only, then exit
ADMIN_USERNAME=admin ADMIN_PASSWORD='...' API_TOKEN='...' ./jugoblog -seed
./jugoblog            # run as a server
```

- `-migrate` runs the versioned migrations, then exits.
- `-seed` creates the admin from `ADMIN_USERNAME`/`ADMIN_PASSWORD`,
  the API token from `API_TOKEN`, the generic **Umum** category, and
  the bilingual pair of first articles ("Halo dari JuGoBlog" and
  "Hello from JuGoBlog"). A fresh install carries no site-specific
  categories or pages; other categories and pages are created by the
  admin or arrive via the importer.
- As soon as an admin user exists in the database, the application
  counts as installed and the wizard locks — an env-based installation
  will never suddenly drop into installer mode.
- A complete example of the variables is in `.env.example`. The env
  wins over the installer's config file, so an env-managed
  installation is unaffected by any config file.
- For a test environment that must not be indexed by search engines,
  set `APP_ENV=staging` and/or `NOINDEX=1`: robots.txt, the
  `X-Robots-Tag` header, and the robots meta force noindex.

## Docker / Compose

The workflow to publish the official image to GitHub Packages (GHCR)
is prepared (`.github/workflows/docker.yml`): every release will
publish **`ghcr.io/junandia/jugoblog`** with a version tag (e.g.
`1.1.0`), a `1.0` tag, and `latest` for stable releases; multi-arch
linux/amd64 and linux/arm64. The image is not published yet, so for
now build it locally from the official `Dockerfile` as shown below.
The image runs non-root (uid 10001), on
port 8080, with a `/data` volume, a `/healthz` healthcheck, and no
credentials baked in — configuration comes from the wizard (stored in
the volume) or from env vars when the container starts.

The fastest path, with an existing external database:

```bash
docker build -t jugoblog .
docker run -d --name jugoblog --restart unless-stopped \
  -p 127.0.0.1:8080:8080 \
  -v jugoblog-data:/data \
  jugoblog
```

Then open http://localhost:8080 and finish the `/install/` wizard.
Mind the database host in step 2: from inside the container,
`127.0.0.1` is the container itself — use the database container/host
name that the Docker network can reach.

A complete compose example with a separate database in one file (the
example password must be changed; keep it in a `.env` file next to the
compose file, and do not commit it):

```yaml
services:
  app:
    build: .
    image: jugoblog:local
    restart: unless-stopped
    ports:
      - "127.0.0.1:8080:8080"
    volumes:
      - jugoblog-data:/data
    depends_on:
      - db
  db:
    image: mariadb:11
    restart: unless-stopped
    environment:
      MARIADB_DATABASE: jugoblog
      MARIADB_USER: jugoblog
      MARIADB_PASSWORD: ${DB_PASSWORD:?set it in the .env file}
      MARIADB_RANDOM_ROOT_PASSWORD: "1"
    volumes:
      - jugoblog-db:/var/lib/mysql
volumes:
  jugoblog-data:
  jugoblog-db:
```

With the compose file above, the wizard's step 2 entries are: host
`db`, port `3306`, database/user `jugoblog`, and the password from your
`.env`. The database is not exposed to the internet; the application
is bound to localhost and placed behind Nginx/HTTPS (next section).

The `/data` volume must be persistent: that is where `config.env`,
uploads, backups, and the persistent `/data/bin/jugoblog` binary from
the one-click upgrade live (the image entrypoint manages it; see
Updating below). Updating the image: rebuild from the latest source
(`docker build -t jugoblog .`; once the official image is published
to GHCR, `docker pull ghcr.io/junandia/jugoblog:latest` will do),
then recreate the container; a
newer image binary is installed by the entrypoint and the data in the
volume is untouched.

More compose + Nginx examples are in `deploy/`, for bind-mount and
`env_file` patterns with a server env file outside the repo.

## Nginx + HTTPS

The general pattern: Nginx reverse-proxies to the application port on
localhost, with a Let's Encrypt certificate, and the
`X-Robots-Tag: noindex` header only for test environments. An example
config is in `deploy/nginx.example.conf`. Make sure the public site's
vhost carries no noindex header. If you use Cloudflare, adjust the
proxy mode and origin firewall to your server's needs.

## Security after install: no folder to delete

Unlike WordPress/PHP, the JuGoBlog installer is embedded in the binary
— **there is no physical `install/` folder that needs to (or can) be
deleted**. As soon as installation finishes, the installer route is
disabled entirely, automatically:

- `GET /install/` redirects to the homepage.
- `POST`/`PUT`/`DELETE` and every `/install/*` subpath are rejected
  with 403, except `GET /install/status`, which only reports the
  installed status.
- Every attempt to reach the installer after installation is recorded
  in the server log (method, path, IP) for auditing.
- The installed marker is doubled: the admin user + `installed_at` in
  the database settings, and the `data/installed.lock` file in the
  data folder.
- The only way to open the wizard again is a **clean reinstall** from
  the admin System menu by a logged-in admin (automatic backup +
  typing `REINSTALL` to confirm + the admin password), or a manual
  operator reset as in the dev reset section below.

## Updating

The installed version shows in the admin footer and on the **System**
page (`./jugoblog -version` prints it too). The same page has a
**Check for Updates** button that checks the latest release on GitHub
(`junandia/jugoblog`): results are cached for 6 hours, and the button
always forces a fresh check. The repo is public, so checking for
updates needs no token; an optional `GITHUB_TOKEN` can be set in the
server config to avoid GitHub API rate limits, and it is never shown
in the admin. If no release has been published yet, the page says so
honestly: the latest version cannot be confirmed yet.

### One-click upgrade from the admin

When the update check finds a newer version, the **System** page shows
an **Upgrade to vX** form (admins only): ticking the confirmation,
re-entering the admin password, and passing CSRF are all required.
Then, in order:

1. The official release asset is downloaded from GitHub:
   `jugoblog-linux-amd64` or `jugoblog-windows-amd64.exe`, matching the
   platform, plus `checksums.txt` from the same release. Asset URLs
   are validated strictly (https, host `github.com`, path
   `/junandia/jugoblog/releases/download/`; redirects only to
   `*.githubusercontent.com`). Download limit: 100 MB. Other platforms
   (e.g. linux/arm64, macOS) are not supported by the one-click
   upgrade, and the System page says so plainly — use the manual
   update below.
2. The binary's sha256 is verified against `checksums.txt`. No asset
   or checksum, or a hash mismatch, means the upgrade is cancelled,
   the version does not change, and the failure is recorded in the
   audit log.
3. A mandatory backup: a database dump into `data/backups/`
   (permissions 600) and a copy of the old binary into
   `data/backups/`. If either fails, the upgrade is cancelled.
4. A `data/upgrade-pending.json` marker is written, the binary is
   replaced atomically (temp file in the same folder as the
   executable, chmod +x, fsync, rename; on Windows the running binary
   is first renamed to `.old`), and the application restarts itself
   (Unix `exec`; Windows spawns a new process).
5. The new binary runs migrations, then a `/healthz` self health check
   (60-second limit). Healthy: the marker is removed and
   `system.upgrade_success` is audited. Failed start/migration/health:
   automatic rollback to the old binary from the backup, audited as
   `system.upgrade_rollback`. A new binary that crashes repeatedly is
   also rolled back (anti-loop). Every stage is recorded in the audit
   log (`system.upgrade_started/success/failed/rollback`) with no
   secrets.

Requirement: **the binary's folder must be writable** by the
application user (in Docker the entrypoint arranges this; see below).
If it is not, the upgrade form refuses with an honest message before
downloading anything.

In Docker, the image carries the binary at `/app/jugoblog`, but the
entrypoint (`scripts/docker-entrypoint.sh`) copies it to the
persistent `/data/bin/jugoblog` binary only when that does not exist
yet or the image version is newer (compared via `-version`), then runs
the persistent binary. A one-click upgrade replaces
`/data/bin/jugoblog`, so the upgraded version survives recreating the
container with an older image; conversely, deploying a newer image
still wins. The entrypoint also acts as a supervisor: if the new
binary exits or hangs past the watchdog limit (default 120 seconds,
`UPGRADE_ENTRYPOINT_TIMEOUT_SECONDS`) while the pending marker is
still present, the old binary is restored from the backup and run
again — including a new binary that cannot even start. The `/data`
volume must therefore be persistent and writable by uid 10001.

Honest limitations:

- Windows under a service manager (NSSM/Task Scheduler): the upgrade
  restart spawns a new process as a child of the old one, not as the
  service itself; the service manager may consider the service stopped
  and/or start the binary again, leaving two processes fighting over
  the port. For production Windows, schedule a manual service restart
  after upgrading, or run without a service manager. The `.old` file
  is cleaned up automatically on the next healthy start.
- Outside Docker, a new binary that hangs without ever exiting and
  without answering the health check is not rolled back automatically
  (there is no supervisor); what is rolled back automatically is a
  failed start/migration/health check from a process that actually
  runs, repeated crashes, and every case in Docker via the entrypoint.
- Rollback restores the binary, not the database. JuGoBlog migrations
  are additive; the pre-upgrade database backup remains in
  `data/backups/` if the operator needs a manual restore.
- `GITHUB_API_URL`/`GITHUB_REPO` can be overridden in the server
  config (mirror/test). When the API is overridden, the asset host may
  be the same as that API host — that is deliberate, for a local mock
  server during tests; do not override it in production except for a
  trusted mirror.

### Manual update (operator)

1. Back up first (`scripts/backup.sh`; see [Architecture](architecture.md)).
2. Pull the new code and build a new binary/image. In Docker, a newer
   image automatically replaces the persistent binary when the
   container starts; a persistent binary newer than the image is kept,
   so downgrading via an older image alone is not enough — delete
   `/data/bin/jugoblog` in the volume if you really want to go back to
   the image binary.
3. Restart the application. New migrations run automatically at start
   and are recorded in the `schema_migrations` table; old migrations
   are not run again.
4. Check `/healthz`, the homepage, and `/admin/login`.

## Resetting an install for development

Only for dev/test environments, and done deliberately:

1. Stop the application.
2. Delete the config file and marker: `rm data/config.env
   data/installed.lock` (or the `$JUGOBLOG_CONFIG` path).
3. Delete/empty that dev JuGoBlog database, **or** delete every admin
   user in it. As long as an admin exists, the installer stays locked
   even if the config is deleted — that is the safeguard working as
   intended.
4. Run the application again; the `/install/` wizard reappears.

Do not do this on a server whose data is in use.

## Troubleshooting

| Symptom | Cause & fix |
|---|---|
| Always redirected to `/install/` | No admin in the database yet, or the database config was not read. Finish the wizard, or check the env/config file. |
| Connection test: "wrong user or password" | The DB credentials are wrong, or the user has no rights on that database. |
| Connection test: "cannot reach the server" | Wrong host/port, MariaDB is down, or a firewall is in the way. In Docker, the host is the database container's name, not 127.0.0.1. |
| Connection test: "database does not exist yet" | Tick "Create the database if it does not exist" (needs CREATE rights) or create it manually. |
| A step 1 check fails | The data/uploads folder is not writable by the application user. Fix the folder ownership (Docker: uid 10001). |
| `/install/` redirects to the homepage | Already installed. That is the correct behaviour; the installer is locked. |
| The app stops with "database: ..." at start | The env points at an unreachable database. This is deliberate: fix the env/database; the installer is not opened for env-managed installations. |
| Forgot the admin password | There is no email reset feature yet. Reset the hash through database access as the operator, or re-seed the admin in dev. |
| Lost the API token | The token is shown only once. Create a new one with the seed CLI (`API_TOKEN=... ./jugoblog -seed`) as the server operator. |
