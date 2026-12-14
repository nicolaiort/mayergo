# mayergo

Sync one Komga user's reading progress to AniList. Komga is read-only. By default, mayergo previews changes without writing to AniList.

## Quick start

1. Make sure mayergo can reach Komga. Use a shared container network or a reachable HTTPS URL, including any path prefix.
2. Create an API key in the reader's Komga profile under **API Keys**.
3. Register a client in [AniList Developer settings](https://anilist.co/settings/developer). Use `http://localhost:8080/oauth/callback` as the redirect URL. If you change `PORT`, update this URL too.
4. Create `.env` next to `compose.yaml` with your own values:

```dotenv
PORT=8080
PUID=65532
PGUID=65532
TZ=Europe/Berlin
KOMGA_URL=http://komga:25600
SYNC_INTERVAL=30m
SYNC_APPLY=false
SYNC_CREATE_MISSING=false
ANILIST_CLIENT_ID=123
ANILIST_CLIENT_SECRET=your-client-secret
KOMGA_API_KEY=your-api-key
```

```sh
docker compose up -d --build
```

Open [the dashboard](http://localhost:8080) and sign in with AniList. The first verified AniList account becomes the owner, so complete setup before exposing the dashboard. Subsequent logins and syncs must match that account. The first run discovers your library. Open **Series** to choose what to sync. The overview shows the latest 20 of 100 stored runs.

### Environment and secret files

`PUID` and `PGUID` set the numeric user and group IDs in Compose (default `65532:65532`). Use positive IDs. A one-shot service sets ownership of the `data` volume before mayergo starts. When changing IDs, stop the stack with `docker compose down` and restart with `docker compose up -d --build` to reuse the existing volume. If running the image directly, pass `--user UID:GID` and make `/data` writable by that user.

`TZ` accepts an IANA time zone such as `Europe/Berlin` (default `UTC`). Logs and dashboard history use local time including daylight saving changes. Stored timestamps remain in UTC.

You can mix environment variables and files. A non-empty direct value takes precedence over its file. Compose mounts `./secrets` read-only at `/run/secrets`. For file-based deployments, make sure the configured container user can traverse the directory and read the files.

| Direct value | File variable | Compose host file |
| --- | --- | --- |
| `KOMGA_API_KEY` | `KOMGA_API_KEY_FILE` | `./secrets/komga` |
| `ANILIST_CLIENT_SECRET` | `ANILIST_CLIENT_SECRET_FILE` | `./secrets/anilist_client` |
| `ANILIST_TOKEN` | `ANILIST_TOKEN_FILE` | Optional: set `ANILIST_TOKEN_FILE=/run/secrets/anilist` for `./secrets/anilist` |

Setting an AniList access token directly or by file selects **headless mode** and disables the dashboard. Configure series through OAuth first, then use the same data volume and account for headless runs. For OAuth, leave both token variables empty. To rotate a secret, replace the value or file and recreate the container.

`PORT` (default `8080`) sets the listener port, Compose host port and default public URL. Compose publishes on loopback. Behind a reverse proxy, set `PUBLIC_URL=https://mayergo.example.org`, forward the original Host header and register `https://mayergo.example.org/oauth/callback` with AniList.

For a trusted LAN, mayergo accepts a private IP such as `PUBLIC_URL=http://10.1.1.40:8099`. Register `http://10.1.1.40:8099/oauth/callback` as the exact AniList redirect URL and open the dashboard using that same IP and port. HTTP leaves the OAuth callback and session cookie unencrypted. Use HTTPS for public addresses and non-localhost DNS names.

Sessions expire after 12 hours, a restart, a new sign-in or sign-out. Background syncs continue using the saved token. Sign in again when it expires or revoke access on AniList. Protect the `data` volume and its backups: it holds each account's SQLite history and a separate `0600` access-token file.

## Series settings

Each run discovers accessible Komga series and reads their `anilist` metadata links (e.g. `https://anilist.co/manga/123/Title`). Missing or conflicting links are shown in **Series**. Enable only one series per AniList ID. Saving a setting queues a sync in the current mode.

| Mode | Behavior |
| --- | --- |
| Auto | Default for new linked series. Detects chapters and volumes separately from explicit titles matching the metadata number (e.g. `Chapter 1`, `Band 2`). If any book is ambiguous, the series is skipped. |
| Off | No book or AniList media requests. Changed targets and invalid links are switched off. |
| Chapters | Each book counts as one chapter (`progress`). |
| Volumes | Each book counts as one volume (`progressVolumes`). |
| Mixed | Chapters and volumes are counted separately, so chapter 1 and volume 1 can coexist. |

Existing settings, including **Off**, are preserved on upgrade. **Auto** evaluates the current metadata each time books are fetched. For ambiguous titles, choose **Chapters** or **Volumes** for the whole series, or use **Mixed**. In **Mixed**, open **Manage books** to assign remaining books, correct a unit or choose **Ignore** for extras and collections. Unassigned books pause the series. Only consecutive completed books count. Duplicate, missing or non-integer numbers block the affected unit. Resetting progress in Komga never lowers AniList progress.

### Upgrading from JSON

Keep the existing `data` volume. A single legacy account retains its owner, history and token. Move the Komga URL, interval and creation setting to the environment above. `config.json` is no longer read. Re-enable the desired series on the dashboard in preview mode.

## Running syncs

**Sync now** on the overview checks all enabled series immediately, bypassing the cache for one run. It respects `SYNC_APPLY` and is disabled during a sync.

Check `old`, `new`, manga ID and unit for a known series in preview. Stop the scheduled service before running a one-off sync to avoid concurrent writes:

```sh
docker compose stop mayergo
docker compose run --rm -e SYNC_APPLY=false mayergo sync --full
docker compose run --rm -e SYNC_APPLY=true mayergo sync
```

Verify both progress fields on AniList. Repeating the same run should report `changed=0`. Only `CURRENT` entries are updated. `SYNC_CREATE_MISSING=true` allows new `CURRENT` entries with positive progress. Finishing a series does not automatically change its status.

`SYNC_APPLY` controls all writes. Set it to `true` in `.env` and run `docker compose up -d --build --force-recreate` to enable writes. The default is `false` (preview), even with `SYNC_CREATE_MISSING=true`. Remove any old `--apply` flag from your startup command. `serve` waits `SYNC_INTERVAL` (default `30m`) after each run. Run only one instance per account: external changes are possible between the final check and a write. `sync` exits nonzero on errors.

Each run checks the account, series links, Komga counters and modification times. Cached series skip book pages and AniList details. Errors are retried on the next run. Missing required counters or timestamps, switching modes and entries older than 24 hours trigger a fresh check. AniList-only changes or changes with identical counters may go unnoticed until then. Use `--full` to bypass the cache.

## Local development

Use Go 1.26 or later. Export the environment variables above before running `go run ./cmd/mayergo serve`. The local listener defaults to `127.0.0.1:8080`. `LISTEN_ADDR` sets the bind address; `PORT` overrides its port. Run `go test -race ./...` and `go vet ./...` without live credentials.

## GitHub Actions

Pull requests to `main` and pushes to `main` run golangci-lint, race tests, vet, a static build and Compose validation. Stable version tags such as `1.0.0` or `v1.0.0` trigger a Trivy scan and a multi-platform image push to `ghcr.io/nicolaiort/mayergo` (amd64 and arm64). The Docker workflow uploads the scan report and CycloneDX SBOM.

Install a GitHub App on this repository with write access to contents, issues, pull requests and workflows. Add `RENOVATE_APP_CLIENT_ID` and `RENOVATE_APP_PRIVATE_KEY` as Actions secrets. Renovate runs weekdays at 04:00 UTC and enables rebase automerge for patch updates. Require the lint and test checks on `main` before enabling automerge.

Push the first stable version tag manually. On Mondays at 07:00 UTC, the patch workflow increments the latest stable tag reachable from `main` if `go.mod`, `go.sum` or `Dockerfile` changed. Both scheduled workflows also support manual runs.
