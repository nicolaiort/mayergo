## 0.2.3

- Trust the `PUBLIC_URL` origin for dashboard POST requests, fixing rejections behind proxies or alternate hostnames.
- Log SQLite owner binding errors and rejected cross-origin requests with method, host, origin and fetch metadata (no credentials).
- Show a helpful error page on CSRF rejection pointing at the configured dashboard URL.

## 0.2.2

- Distinguish AniList token exchange, account verification, owner mismatch and local storage failures during sign-in.
- Redirect failed callbacks to a clean error URL and log diagnostic categories without credentials or provider response bodies.

## 0.2.1

- Allow HTTP OAuth callbacks on private IP addresses in trusted LANs.
- Report invalid `PUBLIC_URL`, missing AniList client ID and missing client secret separately.

## 0.2.0

- Configure the Compose user and group with `PUID` and `PGUID`. The data volume is automatically assigned to the selected IDs before startup.
- Set `TZ` to an IANA time zone such as `Europe/Berlin` for logs and dashboard history, including daylight saving changes. Stored timestamps remain in UTC.
- Existing deployments default to `65532:65532` and `UTC`.

## 0.1.0

### feat

- link the GitHub repository in the dashboard footer
- detect chapters and volumes automatically for new linked series
- trigger a full sync from the authenticated dashboard
- control AniList writes exclusively through SYNC_APPLY
- replace JSON configuration with Komga discovery and per-series dashboard settings
- configure the dashboard port and secrets through environment variables
- add AniList OAuth login and a private sync dashboard
- persist sync history and skip unchanged series with SQLite checkpoints
- preview and apply progress from AniList links in Komga series metadata
- read paginated Komga books and authenticated AniList media with throttling
- validate mappings and calculate consecutive reading progress

### refactor

- address Go lint findings before enabling CI

### docs

- explain dashboard series modes and migration from JSON
- switch the dashboard and setup guide to English
- explain AniList sign-in and incremental sync behavior
- explain credentials, series links and preview workflow

### chore

- license mayergo under Apache 2.0
