# matrix-api

Renders [pixlet](https://github.com/tidbyt/pixlet) apps (`.star` files) to WebP for an LED matrix,
cycling through every app under `star_modules/`. A `config.json` next to a `.star` file
(an array, or object, of `{"id": ..., "value": ...}` entries) is passed to `pixlet render` as `id=value`.

## Dashboard

Open `http://localhost:3000/` for the dashboard: what the matrix is showing right now, the rotation with a live
preview of every app, and the failed list. Signed in, you can skip ahead, put an app on the matrix, edit an app's
config with a live preview, rescan, and add apps from a GitHub repository or by uploading a `.star` file.

Apps you add and config you save live in the data folder (`DATA_DIR`), not in `star_modules`, which is only read:

```
data/
  config-overrides.json      saved config, by app id (wins over a config.json next to the app)
  sources.json               repositories apps were added from, pinned to a commit
  github/<owner>/<repo>/...  apps added from GitHub (.star files and manifest.yaml only)
  uploads/<name>-<id>/...    uploaded apps
```

Each app has an id made of where it came from and its path: `local/clock/clock.star`, `github/owner/repo/apps/x/x.star`
or `upload/my_app-1a2b3c/my_app.star`. An app is only added once a test render passes. Apps run on the server and
can reach the internet and your network, so only add code you trust.

## Routines, brightness and quiet hours

A **routine** shows chosen apps at chosen times, e.g. tube status and train times on weekdays 05:00–06:00. While a
routine runs, the matrix shows only its apps. A routine can keep its apps out of the normal rotation the rest of the
time, and can set its own brightness. Times can run past midnight (23:00–01:00 belongs to the day it starts).

**Settings** hold the normal brightness and **quiet hours**: a nightly window with its own brightness (0 turns the
display off). A routine's own brightness wins over quiet hours. Brightness is a percentage of the panel's safe maximum.

The matrix learns its brightness from the `X-Brightness` header on every `/api/apps/execute` response, and the
ByteBoard hdk firmware fades to it over two seconds. Set `TZ` so the times match your clock.

## Endpoints

Reads are open, so the matrix can poll without credentials. Endpoints that change state need the admin password.
Apps are named by `?id=`.

| Method | Path | Auth | Returns |
|---|---|---|---|
| GET | `/api/apps/execute` | | Next app in the rotation as `image/webp` (`204` if none can run). Apps that fail are moved to the failed list. The `X-Brightness` header (0–100) says how bright the matrix should be. |
| GET | `/api/apps/current` | | The last image sent to the matrix, without advancing (`204` if nothing yet) |
| GET | `/api/apps` | | JSON list of apps in the rotation. `config` is only included when signed in; `hasConfig` says whether there is one. |
| GET | `/api/apps/failed` | | JSON list of failed apps and their errors (config hidden as above) |
| GET | `/api/status` | | Rotation size, failed count, the current app, the next ones, and what the server allows |
| GET | `/api/apps/preview?id=` | | Renders an app without touching the rotation (cached for a minute) |
| GET | `/api/apps/schema?id=` | | The app's settings schema from pixlet, as JSON |
| POST | `/api/apps/preview?id=` | ✓ | Renders an app with the config in the body, without saving it |
| GET / PUT | `/api/apps/config?id=` | ✓ | Reads or saves an app's config (saved to the data folder) |
| POST | `/api/apps/skip` | ✓ | Moves the matrix on to the next app |
| POST | `/api/apps/show?id=` | ✓ | Puts an app on the matrix now; the rotation carries on from it |
| DELETE | `/api/apps?id=` | ✓ | Removes an app you added (apps in `star_modules` can't be removed) |
| POST | `/api/rescan` | ✓ | Rescans the apps and clears the failed list |
| POST | `/api/sources/browse` | ✓ | `{"repo": "owner/repo", "ref": "main"}` → the apps in a GitHub repository |
| GET | `/api/sources/preview?repo=&commit=&dir=` | ✓ | Renders an app from a repository without adding it |
| GET | `/api/sources/manifest?repo=&commit=&dir=` | ✓ | An app's name, summary, description and author from its `manifest.yaml` (runs nothing) |
| POST | `/api/sources/install` | ✓ | `{"repo", "ref", "commit", "apps": [dirs]}` → adds apps, each after a test render |
| GET | `/api/sources` | ✓ | Repositories apps were added from |
| POST | `/api/sources/update` | ✓ | `{"repo"}` → updates a repository's apps to the latest commit of its branch |
| POST | `/api/uploads` | ✓ | Multipart `star` (and optional `config`) → adds an uploaded app |
| GET | `/api/routines` | | Routines: when they run and which apps they show |
| POST | `/api/routines` | ✓ | Creates a routine: `{"name", "enabled", "days": [0-6, Sunday is 0], "start": "05:00", "end": "06:00", "apps": [ids], "hideOutside", "brightness"}` |
| PUT / DELETE | `/api/routines/{id}` | ✓ | Changes or deletes a routine |
| GET | `/api/settings` | | Brightness and quiet hours |
| PUT | `/api/settings` | ✓ | `{"brightness": 0-100, "quietHours": {"enabled", "start", "end", "brightness"}}` |
| GET | `/api/sources/catalog?repo=&commit=` | ✓ | Every app in a repository at a commit: its manifest text and a category guessed from it. Built once per commit (~15 s for ~900 apps) and kept in `data/catalogs/` |
| DELETE | `/api/sources/saved?repo=` | ✓ | Removes a repository from the saved list (its installed apps stay) |
| POST | `/api/login` | | `{"password": "...", "remember": true}` → sets a session cookie: 30 days with `remember`, otherwise until the browser closes (at most 12 hours) |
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
| `DATA_DIR` | `data` (`/data` in the image); `off` disables saving config and adding apps |
| `TZ` | the container's zone (UTC); routines and quiet hours use it, e.g. `Europe/London` |
| `GITHUB_TOKEN` | unset; a token raises GitHub's rate limit from 60 to 5,000 requests an hour |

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
docker run -d -p 3000:3000 -e ADMIN_PASSWORD=change-me -e TZ=Europe/London \
  -v ./star_modules:/usr/src/app/star_modules:ro \
  -v matrix-data:/data \
  matrix-api
```

The container runs as a non-root user (UID 65532), so the mounted `star_modules` files must be readable by that user.
A named volume for `/data` keeps saved config and added apps across upgrades; if you bind-mount a folder instead, it
must be writable by UID 65532.

### Publishing to a registry

To build both architectures and push them to your own registry in one step, replace `<registry>` with its address (for example `registry.example.com:5000`):
```
docker buildx build --platform linux/amd64,linux/arm64 -t <registry>/matrix-api:latest --push .
```

## Third-party software

| Software | Used for | Licence |
|---|---|---|
| [pixlet](https://github.com/tidbyt/pixlet) v0.29.1 | Renders `.star` apps; the binary is bundled in the Docker image | [Apache License 2.0](https://github.com/tidbyt/pixlet/blob/main/LICENSE.txt) |

The Docker image includes pixlet's licence at `/usr/share/doc/pixlet/LICENSE.txt`. Apps installed from a repository
keep that repository's licence; [tidbyt/community](https://github.com/tidbyt/community) is Apache 2.0.

ByteBoard is an independent project. It is not made by, affiliated with or endorsed by Tidbyt. "Tidbyt" and "pixlet" are
used here only to describe compatibility and where code comes from.

