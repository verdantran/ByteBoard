# matrix-api

Renders [pixlet](https://github.com/tidbyt/pixlet) apps (`.star` files) to WebP for an LED matrix,
cycling through every app under `star_modules/`. A `config.json` next to a `.star` file
(an array, or object, of `{"id": ..., "value": ...}` entries) is passed to `pixlet render` as `id=value`.

## Endpoints

Reads are open, so the matrix can poll without credentials. Endpoints that change state need the admin password.

| Method | Path | Auth | Returns |
|---|---|---|---|
| GET | `/api/apps/execute` | | Next app in the rotation as `image/webp` (`204` if none can run). Apps that fail are moved to the failed list. |
| GET | `/api/apps` | | JSON list of apps in the rotation. `config` is only included when signed in; `hasConfig` says whether there is one. |
| GET | `/api/apps/failed` | | JSON list of failed apps and their errors (config hidden as above) |
| POST | `/api/rescan` | ✓ | Rescans `star_modules` and clears the failed list |
| GET | `/api/apps/{name}/schema` | | Placeholder |
| POST | `/api/apps/{name}/config` | ✓ | Placeholder |
| POST | `/api/login` | | `{"password": "..."}` → sets a 30-day session cookie |
| POST | `/api/logout` | | Ends the session |
| GET | `/api/session` | | `{"enabled": bool, "authenticated": bool}` |

## Authentication

Set `ADMIN_PASSWORD` to enable the admin endpoints; without it they return `403`. Browsers sign in through `/api/login`
and get an `HttpOnly`, `SameSite=Strict` session cookie. Scripts can send the password as a bearer token instead:

```
curl -X POST -H "Authorization: Bearer $ADMIN_PASSWORD" http://localhost:3000/api/rescan
```

Wrong passwords are answered after a one-second delay, one at a time. State-changing requests sent by a browser from
another site are rejected. Sessions are held in memory, so a restart signs everyone out. Without HTTPS the password
travels unencrypted, so keep the API on your LAN or behind an HTTPS proxy such as Caddy or Tailscale.

## Configuration (environment)

| Variable | Default |
|---|---|
| `PORT` | `3000` |
| `STAR_MODULES_DIR` | `star_modules` |
| `PIXLET_BIN` | `pixlet` |
| `RENDER_TIMEOUT` | `30s` |
| `ADMIN_PASSWORD` | unset (admin endpoints disabled) |

## Running locally

```
go test ./...
go run .
```

## Building and Running in Docker

Build an image for the machine you're on:
```
docker buildx build --platform linux/amd64 -t matrix-api .   # x64
docker buildx build --platform linux/arm64 -t matrix-api .   # ARM (e.g. Raspberry Pi)
```

Run it, mounting your apps folder:
```
docker run -d -p 3000:3000 -e ADMIN_PASSWORD=change-me -v ./star_modules:/usr/src/app/star_modules matrix-api
```

The container runs as a non-root user (UID 65532), so the mounted `star_modules` files must be readable by that user.

### Publishing to a registry

To build both architectures and push them to your own registry in one step, replace `<registry>` with its address (for example `registry.example.com:5000`):
```
docker buildx build --platform linux/amd64,linux/arm64 -t <registry>/matrix-api:latest --push .
```
