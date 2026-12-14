# mayergo

Sync one Komga user's reading progress to AniList. Komga is read-only. By default, mayergo previews changes without writing to AniList.

## Quick start

1. Copy `config.example.json` to `config.json` and configure the account and series below.
2. Create an API key in the reader's Komga profile under **API Keys**.
3. Register a client in [AniList Developer settings](https://anilist.co/settings/developer). Use `http://localhost:8080/oauth/callback` as the redirect URL. If you change `PORT`, update this URL too.
4. Create `.env` next to `compose.yaml` with your own values:

```dotenv
PORT=8080
ANILIST_CLIENT_ID=123
ANILIST_CLIENT_SECRET=your-client-secret
KOMGA_API_KEY=your-api-key
```

```sh
docker compose up -d --build
```

Open [the dashboard](http://localhost:8080) and sign in with AniList. Only the configured account can sign in. The first sync starts after sign-in. The dashboard automatically refreshes and shows the latest 20 of 100 stored runs.

### Environment and secret files

You can mix environment variables and files. A non-empty direct value takes precedence over its file. Compose mounts `./secrets` read-only at `/run/secrets`. For file-based deployments, make sure container UID 65532 can traverse the directory and read the files, including when upgrading from a `0700` directory.

| Direct value | File variable | Compose host file |
| --- | --- | --- |
| `KOMGA_API_KEY` | `KOMGA_API_KEY_FILE` | `./secrets/komga` |
| `ANILIST_CLIENT_SECRET` | `ANILIST_CLIENT_SECRET_FILE` | `./secrets/anilist_client` |
| `ANILIST_TOKEN` | `ANILIST_TOKEN_FILE` | Optional: set `ANILIST_TOKEN_FILE=/run/secrets/anilist` for `./secrets/anilist` |

Setting an AniList access token directly or by file selects **headless mode** and disables the dashboard. For OAuth, leave both token variables empty. To rotate a secret, replace the value or file and recreate the container.

`PORT` (default `8080`) sets the listener port, Compose host port and default public URL. Compose publishes on loopback. Behind a reverse proxy, set `PUBLIC_URL=https://mayergo.example.org`, forward the original Host header and register `https://mayergo.example.org/oauth/callback` with AniList.

Sessions expire after 12 hours, a restart, a new sign-in or sign-out. Background syncs continue using the saved token. Sign in again when it expires or revoke access on AniList. Protect the `data` volume and its backups: it holds each account's SQLite history and a separate `0600` access-token file.

## Account and series configuration

- `anilist_user_id`: numeric account ID, distinct from the OAuth client ID. Query `query { User(name: "YOUR_NAME") { id } }` at `https://graphql.anilist.co`. Each run checks the authenticated account.
- `komga_url`: include any path prefix. `http://komga:25600` works when both services share a network. Across Compose projects, use a shared external network or a reachable HTTPS address. Inside the container, `localhost` refers to mayergo itself.
- `series`: copy `komga_id` from each Komga series URL. Add a series metadata link labeled `anilist` pointing to `https://anilist.co/manga/123/Title`. The optional `anilist_id` checks the linked ID. Missing, conflicting or duplicate targets cause series errors.
- `unit`: each book must correspond to one identically numbered chapter (`chapter` → `progress`) or volume (`volume` → `progressVolumes`). Exclude multi-unit collections. Only consecutive completed books starting at the next number count. Duplicate, missing or non-integer metadata numbers prevent updates. Resetting progress in Komga never lowers AniList progress.

## Running syncs

Check `old`, `new`, manga ID and unit for a known series in preview. Stop the scheduled service before running a one-off sync to avoid concurrent writes:

```sh
docker compose stop mayergo
docker compose run --rm mayergo sync --full
docker compose run --rm mayergo sync --apply
```

Verify both progress fields on AniList. Repeating the same run should report `changed=0`. Only `CURRENT` entries are updated. `create_missing: true` allows new `CURRENT` entries with positive progress. Finishing a series does not automatically change its status.

`docker compose up -d` resumes scheduled previews. Set `command: ["serve", "--apply"]` on the service for scheduled writes. `serve` waits `interval` (e.g. `30m`) after each run. Run only one instance per account: external changes are possible between the final check and a write. `sync` exits nonzero on errors.

Each run checks the account, series links, Komga counters and modification times. Cached series skip book pages and AniList details. Errors are retried on the next run. Missing required counters or timestamps, switching modes and entries older than 24 hours trigger a fresh check. AniList-only changes or changes with identical counters may go unnoticed until then. Use `--full` to bypass the cache.

## Local development

Use Go 1.26 or later. Export the environment variables above before running `go run ./cmd/mayergo serve`. The local listener defaults to `127.0.0.1:8080`. `LISTEN_ADDR` sets the bind address; `PORT` overrides its port. Run `go test -race ./...` and `go vet ./...` without live credentials.
