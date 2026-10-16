# Jellyfin Share

A secure, self-hosted solution for creating temporary, shareable links to your Jellyfin media content. Share movies, TV episodes, and full seasons with friends and family without giving them access to your Jellyfin server.

## Features

- **Temporary Share Links** — time-limited links that automatically expire
- **Password Protection** — optionally protect shares with a bcrypt-hashed password
- **Play Limits** — cap maximum total plays and concurrent viewers per share
- **No Account Required** — recipients don't need a Jellyfin account
- **Secure Streaming** — media is proxied through the backend; Jellyfin is never exposed
- **HLS Streaming** — adaptive bitrate playback with selectable quality (Auto / 1080p / 720p / 480p)
- **Direct Play** — pass-through "Original" quality with no transcoding for bandwidth-friendly remuxing
- **Series & Season Support** — share a whole season or series; recipients pick episodes from a list
- **Audio Track Selection** — switch language / codec / channel layout from the share player
- **Rich Metadata** — poster, backdrop, ratings, cast, genres, studios surfaced in the share view
- **Admin Dashboard** — web UI to create, list, revoke, and update shares
- **Per-Share Analytics** — daily views, unique viewers, watch time
- **Audit Logging** — every share access, password attempt, and playback event is recorded
- **Session Tracking** — heartbeats keep concurrent-viewer counts honest and time out idle players
- **Jellyfin Session Reporting** — viewers show up in Jellyfin's dashboard and in tools like Tracearr, optionally as a dedicated Jellyfin user
- **Multi-Platform Docker Images** — built for `linux/amd64` and `linux/arm64`

## Architecture

```
┌─────────────┐     ┌─────────────────┐     ┌─────────────┐
│   Viewer    │────▶│  JF Share API   │────▶│  Jellyfin   │
│  (Browser)  │◀────│   (Go + Svelte) │◀────│   Server    │
└─────────────┘     └─────────────────┘     └─────────────┘
                            │
                            ▼
                    ┌─────────────┐
                    │  PostgreSQL │
                    └─────────────┘
```

## Quick Start

### Prerequisites

- Docker and Docker Compose
- Jellyfin 10.11 or later with an API key (authenticates with the `MediaBrowser` Authorization header; legacy `X-Emby-Token`/`api_key` auth was removed in 10.11)
- PostgreSQL (included in `docker-compose.yml`)

### 1. Clone and Configure

```bash
git clone https://github.com/volkovskiyda/jellyfin-share-backend.git
cd jellyfin-share-backend

cp .env.example .env
```

### 2. Edit `.env`

```env
# Your Jellyfin server URL
JELLYFIN_URL=http://your-jellyfin-server:8096

# Jellyfin API key (Dashboard → API Keys → Create)
JELLYFIN_API_KEY=your-jellyfin-api-key

# Backend API key for admin access (generate with: openssl rand -hex 32)
BACKEND_API_KEY=your-secure-backend-key

# Public URL where share links will be accessible
PUBLIC_BASE_URL=https://share.yourdomain.com

# Database password
POSTGRES_PASSWORD=your-secure-db-password
```

`make generate-keys` will print fresh values for `BACKEND_API_KEY` and `POSTGRES_PASSWORD`.

### 3. Start the Server

```bash
docker-compose up -d
# or:
make prod-up
```

The server will be available at `http://localhost:8097`.

### 4. Access the Admin Dashboard

Navigate to `http://localhost:8097/admin` and enter your `BACKEND_API_KEY`.

## Configuration

All environment variables use the `JFSHARE_` prefix and are read at startup.

| Variable | Description | Default |
|---|---|---|
| `JFSHARE_PORT` | Server port | `8097` |
| `JFSHARE_JELLYFIN_BASE_URL` | Jellyfin server URL | `http://localhost:8096` |
| `JFSHARE_JELLYFIN_API_KEY` | Jellyfin API key | **required** |
| `JFSHARE_BACKEND_API_KEY` | Admin API key | **required** |
| `JFSHARE_PUBLIC_BASE_URL` | Public URL used in share links | `http://localhost:8097` |
| `JFSHARE_DB_DSN` | PostgreSQL connection string | `postgres://jfshare:jfshare@localhost:5432/jfshare?sslmode=disable` |
| `JFSHARE_SESSION_HEARTBEAT_TIMEOUT_SECONDS` | Idle session timeout | `120` |
| `JFSHARE_LOG_LEVEL` | Log level: `debug`, `info`, `warn`, `error` | `info` |
| `JFSHARE_RATE_LIMIT_REQUESTS` | Requests per window for share-token endpoints (streaming and session heartbeats are exempt) | `100` |
| `JFSHARE_RATE_LIMIT_WINDOW_SECONDS` | Rate-limit window length | `60` |
| `JFSHARE_REPORT_SESSIONS` | Mirror share viewers into Jellyfin's session list (see below) | `true` |
| `JFSHARE_JELLYFIN_USERNAME` | Dedicated Jellyfin user that share sessions are reported as | *(none: API key, no user)* |
| `JFSHARE_JELLYFIN_PASSWORD` | Password of that user | *(none)* |
| `JFSHARE_FORWARD_VIEWER_IP` | Send the viewer's IP to Jellyfin via `X-Forwarded-For` | `true` |
| `JFSHARE_SESSION_IDLE_STOP_SECONDS` | Silence after which a viewer is reported as stopped | `60` |

Logs are emitted as structured JSON via `log/slog`.

### Jellyfin session reporting

Share viewers never talk to Jellyfin directly, so by default Jellyfin has no idea they exist:
the dashboard, the Activity log and tools that watch Jellyfin sessions (Tracearr, Jellystat,
Playback Reporting, ...) stay empty. With `JFSHARE_REPORT_SESSIONS=true` the backend reports
each share session to Jellyfin exactly like a regular client does (`/Sessions/Playing`,
`/Sessions/Playing/Progress`, `/Sessions/Playing/Stopped`):

- Every viewer is its own Jellyfin session. The device id is the share session UUID (the same
  id the stream uses as `PlaySessionId`), so Jellyfin's transcoding info attaches to it. The
  device name describes the player and the share, e.g. `Chrome on macOS (7abcfa1f)`.
- Position and pause state come from the player heartbeat; segment fetches keep sessions
  alive for players that never heartbeat (VLC, mpv, ...). Progress is sent at most every 10 s.
- A viewer is reported as stopped when the player finishes (including on tab close via
  `sendBeacon`), when the share is revoked or expires, or after
  `JFSHARE_SESSION_IDLE_STOP_SECONDS` of silence. Activity after an idle stop reports a
  fresh start.
- **Identity.** Set `JFSHARE_JELLYFIN_USERNAME` / `JFSHARE_JELLYFIN_PASSWORD` to a dedicated
  Jellyfin user (e.g. `jfshare`, hidden from the login screen) and sessions are attributed to
  it: the backend logs in once per viewer and logs out when the viewer stops. Without a user,
  reports are sent with the API key and Jellyfin lists the session without a user name
  (Tracearr shows it as "Unknown"). Note that in user mode Jellyfin records watch progress
  and played state for that user.
- **Viewer IP.** With `JFSHARE_FORWARD_VIEWER_IP=true` the viewer's address is sent as
  `X-Forwarded-For`. Jellyfin only honours it when the backend's address is listed under
  *Dashboard → Networking → Known proxies*; otherwise the session shows the backend's IP.
- Reporting is best-effort: Jellyfin errors are logged and never affect playback.

## API Reference

### Admin Endpoints

All admin endpoints require the `X-Backend-Key` header (or `Authorization: Bearer <key>`) with your `BACKEND_API_KEY`.

#### Create Share
```http
POST /api/admin/shares
Content-Type: application/json
X-Backend-Key: your-api-key

{
  "jellyfinItemId": "abc123",
  "jellyfinUserId": "user123",
  "expiresInMinutes": 1440,
  "password": "optional-password",
  "maxTotalPlays": 5,
  "maxConcurrentViewers": 2
}
```

#### List Shares
```http
GET /api/admin/shares
GET /api/admin/shares?jellyfinUserId=user123
X-Backend-Key: your-api-key
```

#### Get Share Details
```http
GET /api/admin/shares/{id}
X-Backend-Key: your-api-key
```
Returns the share plus its sessions.

#### Update Share
```http
PATCH /api/admin/shares/{id}
Content-Type: application/json
X-Backend-Key: your-api-key

{
  "maxTotalPlays": 10,
  "maxConcurrentViewers": 3,
  "extendMinutes": 1440,
  "password": "new-password",
  "removePassword": false
}
```
All fields are optional. `extendMinutes` adds to the current `expiresAt`. Set `removePassword: true` to clear an existing password.

#### Revoke Share
```http
POST /api/admin/shares/{id}/revoke
X-Backend-Key: your-api-key
```
Marks the share revoked and terminates all active sessions.

#### Share Analytics
```http
GET /api/admin/shares/{id}/analytics
X-Backend-Key: your-api-key
```
Returns total views, unique viewer count, total/average watch time, and a 30-day daily breakdown.

#### Stats
```http
GET /api/admin/stats
X-Backend-Key: your-api-key
```
Returns the count of currently active (non-expired, non-revoked) shares.

### Public Endpoints

The public API is rate-limited per IP (defaults: 100 requests / 60 seconds).

#### Get Share Info
```http
GET /api/public/shares/{token}
```
Metadata for the share (title, overview, ratings, cast, available audio tracks, etc.).

#### Validate Password
```http
POST /api/public/shares/{token}/password
Content-Type: application/json

{ "password": "share-password" }
```
On success, sets an HMAC-signed `jfshare_session` cookie.

#### Start Playback
```http
POST /api/public/shares/{token}/play
```
Returns `sessionId` and the HLS `playbackURL`.

#### List Episodes (Season/Series shares)
```http
GET /api/public/shares/{token}/episodes
GET /api/public/shares/{token}/episodes?seasonId=...   # for Series shares
```

#### Start Episode Playback (Season/Series shares)
```http
POST /api/public/shares/{token}/episodes/{episodeId}/play
```

#### Heartbeat
```http
POST /api/public/sessions/{sessionId}/heartbeat
Content-Type: application/json

{ "positionSeconds": 120 }
```
Keeps the session alive and stores resume position. Sessions without a heartbeat for `JFSHARE_SESSION_HEARTBEAT_TIMEOUT_SECONDS` are terminated.

#### Finish Playback
```http
POST /api/public/sessions/{sessionId}/finish
```
Explicitly ends a session and decrements the concurrent-viewer count.

#### Image Proxy
```http
GET /api/public/images/{token}/{type}
```
`type` is `poster`, `backdrop`, `logo`, or `episode/{episodeId}`.

#### HLS Stream Proxy
```http
GET /api/public/stream/{sessionId}/master.m3u8
GET /api/public/stream/{sessionId}/{segment}
```
Proxies HLS playlists and segments from Jellyfin. Used by the player; not normally called directly.

#### Health
```http
GET /health
```
Returns `{"status":"ok"}` — used by the Docker `HEALTHCHECK`.

## Development

### Prerequisites

- Go 1.23+
- Node.js 20+
- Docker and Docker Compose

### Setup

The Makefile is the canonical way to run things:

```bash
make dev-up        # docker-compose dev stack: backend (air hot-reload), frontend (vite), postgres
make dev-logs      # tail the dev container
make dev-shell     # shell into the dev container
make dev-rebuild   # rebuild the dev image
make dev-pgadmin   # start pgAdmin on http://localhost:5050

make prod-up       # production docker-compose stack
make prod-down     # stop production
make prod-logs     # tail production
make prod-rebuild  # rebuild production image

make build-multiplatform        # docker buildx for amd64 + arm64
make push REGISTRY=ghcr.io/...  # push tagged images to a registry

make generate-keys # print a fresh BACKEND_API_KEY and POSTGRES_PASSWORD
make clean         # tear down dev + prod containers and volumes
```

In the dev stack the backend listens on `http://localhost:8097` and the Vite dev server runs on `http://localhost:5173`.

If you have Go and Node installed locally, you can also run components directly:

```bash
make local-backend   # go run ./cmd/server
make local-frontend  # cd web && npm install && npm run dev
make local-build     # build binary + frontend
make test            # go test ./...
```

### Project Structure

```
.
├── cmd/server/          # Application entrypoint
├── internal/
│   ├── config/          # Environment configuration
│   ├── database/        # PostgreSQL operations & migrations
│   ├── handlers/        # HTTP handlers (admin & public)
│   ├── jellyfin/        # Jellyfin API client
│   ├── middleware/      # Auth, rate limiting, sessions, IP hashing
│   ├── models/          # Data models
│   └── proxy/           # Stream & image proxy
├── migrations/          # SQL migrations
├── web/
│   └── src/
│       └── components/  # Svelte components
├── Dockerfile           # Production multi-stage build (amd64 + arm64)
├── Dockerfile.dev       # Development container (Go + Node + air)
└── docker-compose.yml   # Production compose
```

### Building

```bash
# Production Docker image (current arch)
docker build -t jellyfin-share-backend .

# Multi-platform image (amd64 + arm64) via buildx
make build-multiplatform

# Push tagged images to a registry
make push REGISTRY=ghcr.io/volkovskiyda

# Frontend only
cd web && npm run build
```

## Security Considerations

- **Jellyfin is never exposed** — all media requests are proxied through the backend
- **HMAC-signed session cookies** — password sessions use cryptographically signed tokens
- **Bcrypt password hashing** — share passwords are hashed (cost 10)
- **Constant-time API key comparison** — admin auth uses `crypto/subtle.ConstantTimeCompare`
- **Rate limiting** — public endpoints are rate-limited per IP
- **IP hashing** — client IPs are SHA-256 hashed (first 8 bytes) before storage in sessions and audit logs
- **Automatic session cleanup** — stale sessions (no heartbeat past timeout) are terminated and old session rows are pruned every 5 minutes

## Companion Plugin

For seamless integration, install the [Jellyfin Share Plugin](https://github.com/monxas/jellyfin-share-plugin) to create share links directly from the Jellyfin UI.

## License

MIT.

## Contributing

Contributions are welcome. Please open an issue or submit a pull request.
