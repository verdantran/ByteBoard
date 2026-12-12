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
  github/<owner>/<repo>/...  apps added from GitHub (.star files, manifest.yaml, and the images or data files the code loads)
  uploads/<name>-<id>/...    uploaded apps
```

Each app has an id made of where it came from and its path: `local/clock/clock.star`, `github/owner/repo/apps/x/x.star`
or `upload/my_app-1a2b3c/my_app.star`. An app is only added once a test render passes. Apps run on the server and
can reach the internet and your network, so only add code you trust.

## Playlists, schedules, brightness and quiet hours

Every app you have added is in your **library**, and by default the matrix plays all of it. A **playlist** is a set
of apps picked from the library: play one from the dashboard and the matrix shows only its apps until you stop it.

A playlist can also play on a **schedule**, e.g. tube status and train times on weekdays 05:00–06:00: open the
settings on its row in the dashboard and choose the days and times. While a schedule is on, the matrix shows only
that playlist's apps, then goes back to what it was playing. A schedule can keep its apps out of normal play the
rest of the time, and can set its own brightness. Times can run past midnight (23:00–01:00 belongs to the day it
starts). The API calls a schedule a routine (`/api/routines`); one made there for hand-picked apps still runs, and
the dashboard lists it so it can be removed.

**Settings** hold the normal brightness and **quiet hours**: a nightly window with its own brightness (0 turns the
display off). A schedule's own brightness wins over quiet hours. Brightness is a percentage of the panel's safe maximum.

The matrix learns its brightness from the `X-Brightness` header on every image response, and the ByteBoard hdk
firmware fades to it over two seconds. Set `TZ` so the times match your clock.

Settings also hold **playback**: how long each app stays on the matrix (an animation always plays through once
first), the longest an animation's first loop may hold it, the transition between apps, and the **start-up
animation** (plasma, greyscale plasma, ripples, starfield, fire or random). The start-up animation ends with a
padlock showing whether the matrix's connection is secure; a paired matrix keeps the choice for its next start and
plays a preview when it changes.

## Devices

A matrix can be **paired** (Settings → Devices). Pairing gives it its own token, shown once and stored only as a
hash, and has it talk to the server over HTTPS on `TLS_PORT`. The server creates a self-signed certificate in the
data folder on first start and logs its SHA-256 fingerprint. The firmware's `configure.py` fetches the certificate,
shows the fingerprint for you to compare with the dashboard's, and the matrix then pins that exact certificate. Browsers
will warn about it, since no authority signed it; that's expected.

A paired matrix keeps one request open to `/api/device/events`. The server answers it as soon as brightness,
playback settings or the schedule change, or when you skip or show an app, so changes reach the matrix within a
second or two. It fetches images from `/api/device/next` when it's ready for the next one. Removing a device revokes
its token at once.

Unpaired matrices keep working through `/api/apps/execute` over plain HTTP.

## Endpoints

Reads are open, so the matrix can poll without credentials. Endpoints that change state need the admin password.
Device endpoints need a device token and HTTPS. Apps are named by `?id=`.

| Method | Path | Auth | Returns |
|---|---|---|---|
| GET | `/api/apps/execute` | | Next app in the rotation as `image/webp` (`204` if none can run). Apps that fail are moved to the failed list. The `X-Brightness` header (0–100) says how bright the matrix should be. |
| GET | `/api/apps/current` | | The last image sent to the matrix, without advancing (`204` if nothing yet) |
| GET | `/api/apps` | | JSON list of apps in the rotation. `config` is only included when signed in; `hasConfig` says whether there is one. Apps added from GitHub have `codeUrl`, their source at the commit installed. |
| GET | `/api/apps/failed` | | JSON list of failed apps and their errors (config hidden as above), with `attempts` and `nextRetry`. Failed apps are tried again after 5 min, 15 min, 45 min, about 2 h, then every 6 h, and rejoin the rotation once they render. Saving an app's config retries it within a minute. |
| GET | `/api/status` | | Rotation size, failed count, the current app, the next ones, and what the server allows. `schedule` includes the brightness, the chosen playlist's name and the `display` playback settings, so the dashboard's matrix transitions as the real one does. |
| GET | `/api/apps/preview?id=` | | Renders an app without touching the rotation (cached for a minute) |
| GET | `/api/apps/schema?id=` | | The app's settings schema from pixlet, as JSON |
| POST | `/api/apps/preview?id=` | ✓ | Renders an app with the config in the body, without saving it |
| GET / PUT | `/api/apps/config?id=` | ✓ | Reads or saves an app's config (saved to the data folder) |
| POST | `/api/apps/skip` | ✓ | Moves the matrix on to the next app |
| POST | `/api/apps/show?id=` | ✓ | Puts an app on the matrix now; the rotation carries on from it |
| POST | `/api/message` | ✓ | `{"text", "color": "#RRGGBB"}` (text up to 200 characters, one line) → shows the message on the matrix now, scrolling if it's long; then the rotation carries on |
| DELETE | `/api/apps?id=` | ✓ | Removes an app you added (apps in `star_modules` can't be removed) |
| POST | `/api/rescan` | ✓ | Rescans the apps and clears the failed list |
| POST | `/api/sources/browse` | ✓ | `{"repo": "owner/repo", "ref": "main"}` → the apps in a GitHub repository |
| GET | `/api/sources/preview?repo=&commit=&dir=` | ✓ | Renders an app from a repository without adding it |
| GET | `/api/sources/manifest?repo=&commit=&dir=` | ✓ | An app's name, summary, description and author from its `manifest.yaml` (runs nothing) |
| GET | `/api/sources/traits?repo=&commit=&dir=` | ✓ | What an app does, read from its `.star` files as text (runs nothing): `network` and the `hosts` named in its code, `sends` (POST/PUT/PATCH/DELETE), `settings` count, `location`, `account` (asks for a key, token or sign-in), `secret` (uses a bundled encrypted key), `animated` |
| POST | `/api/sources/install` | ✓ | `{"repo", "ref", "commit", "apps": [dirs]}` → adds apps, each after a test render of its main file, copying the images and data files its code loads |
| GET | `/api/sources` | ✓ | Repositories apps were added from |
| POST | `/api/sources/update` | ✓ | `{"repo"}` → updates a repository's apps to the latest commit of its branch |
| POST | `/api/uploads` | ✓ | Multipart `star` (and optional `config`) → adds an uploaded app |
| GET | `/api/routines` | | Routines: when they run and which apps they show |
| POST | `/api/routines` | ✓ | Creates a routine: `{"name", "enabled", "days": [0-6, Sunday is 0], "start": "05:00", "end": "06:00", "apps": [ids], "hideOutside", "brightness"}`. Give `"playlist": id` in place of `apps` to play a playlist, following changes to it. |
| PUT / DELETE | `/api/routines/{id}` | ✓ | Changes or deletes a routine |
| GET | `/api/playlists` | | `{"active": id or "", "playlists": [{"id", "name", "apps": [ids]}]}` |
| POST | `/api/playlists` | ✓ | Creates a playlist: `{"name", "apps": [ids]}` |
| PUT / DELETE | `/api/playlists/{id}` | ✓ | Changes or deletes a playlist. One a routine plays can't be deleted. |
| PUT | `/api/playlists/active` | ✓ | `{"id": id or ""}` chooses which apps the rotation plays ("" for all). A running routine still takes over; the matrix moves on at once. |
| GET | `/api/settings` | | Brightness, quiet hours and playback |
| PUT | `/api/settings` | ✓ | `{"brightness": 0-100, "quietHours": {"enabled", "start", "end", "brightness"}, "display": {"dwellSeconds": 3-600, "maxHoldSeconds": 10-900, "transition": "random"\|"crossfade"\|"push"\|"slide"\|"dissolve"\|"none", "transitionMs": 0-3000, "splash": "plasma"\|"greyscale"\|"ripples"\|"starfield"\|"fire"\|"random"}}`. Sections left out keep their saved values. |
| GET | `/api/devices` | ✓ | Paired devices: name, online, last seen, address, firmware, MAC and whether it has the latest settings |
| POST | `/api/devices` | ✓ | `{"name"}` → pairs a device; the response holds its token, which is never shown again |
| DELETE | `/api/devices/{id}` | ✓ | Removes a device and revokes its token |
| GET | `/api/device/tls` | ✓ | `{"port", "fingerprint", "certificate"}`: what pairing needs |
| GET | `/api/device/events?v=` | device | The device's state as JSON: `{"version", "brightness", "display", "advance"}`. Answers at once if `v` isn't the current version, otherwise waits up to 25 s for a change |
| GET | `/api/device/next` | device | The next image, like `/api/apps/execute`, or the one a skip or show just put up |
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
another site are rejected. Sessions are held in memory, so a restart signs everyone out. Over plain HTTP the password
travels unencrypted: use the dashboard on `https://…:3443` (accepting the certificate warning once), keep the API on
your LAN, or put it behind an HTTPS proxy such as Caddy or Tailscale.

Paired devices send `Authorization: Bearer <device token>`. Device tokens only work on the device endpoints, and the
admin password doesn't work there. Set `DEVICE_ALLOW_HTTP=1` only if a proxy in front terminates TLS.

## Configuration (environment)

| Variable | Default |
|---|---|
| `PORT` | `3000` |
| `TLS_PORT` | `3443`; HTTPS with the server's own certificate (needs `DATA_DIR`); `off` disables it |
| `DEVICE_ALLOW_HTTP` | unset; `1` lets devices use plain HTTP, for a TLS-terminating proxy |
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
docker run -d -p 3000:3000 -p 3443:3443 -e ADMIN_PASSWORD=change-me -e TZ=Europe/London \
  -v ./star_modules:/usr/src/app/star_modules:ro \
  -v matrix-data:/data \
  matrix-api
```

The container runs as a non-root user (UID 65532), so the mounted `star_modules` files must be readable by that user.
A named volume for `/data` keeps saved config, added apps, paired devices and the TLS certificate across upgrades
(a new certificate would mean pairing every matrix again); if you bind-mount a folder instead, it
must be writable by UID 65532.

### Publishing to a registry

To build both architectures and push them to your own registry in one step, replace `<registry>` with its address (for example `registry.example.com:5000`):
```
docker buildx build --platform linux/amd64,linux/arm64 -t <registry>/matrix-api:latest --push .
```

## Third-party software

| Software | Used for | Licence |
|---|---|---|
| [pixlet](https://github.com/tronbyt/pixlet) v0.55.1 (Tronbyt's fork of [Tidbyt's pixlet](https://github.com/tidbyt/pixlet)) | Renders `.star` apps; the binary is bundled in the Docker image | [Apache License 2.0](https://github.com/tronbyt/pixlet/blob/v0.55.1/LICENSE.txt) |
| [golang/freetype](https://github.com/golang/freetype), compiled into pixlet | Font rendering | [FreeType License](https://github.com/golang/freetype/blob/master/LICENSE) (chosen from its FTL/GPLv2 dual licence) |
| [libwebp](https://chromium.googlesource.com/webm/libwebp) 1.3.2, statically linked into pixlet | WebP encoding | [BSD 3-Clause](third_party/licenses/libwebp/COPYING), plus Google's [patent grant](third_party/licenses/libwebp/PATENTS) |
| [go-libwebp](https://github.com/tronbyt/go-libwebp), compiled into pixlet | Go bindings for libwebp | [BSD 2-Clause](third_party/licenses/go-libwebp/LICENSE) |

The Docker image includes pixlet's licence at `/usr/share/doc/pixlet/LICENSE.txt`, and the libwebp and go-libwebp
notices (kept in `third_party/licenses/`) under `/usr/share/doc/libwebp/` and `/usr/share/doc/go-libwebp/`. Portions of this software are
copyright © The FreeType Project (www.freetype.org). All rights reserved. Apps installed from a repository
keep that repository's licence; [tidbyt/community](https://github.com/tidbyt/community) is Apache 2.0.

ByteBoard is an independent project. It is not made by, affiliated with or endorsed by Tidbyt. "Tidbyt" and "pixlet" are
used here only to describe compatibility and where code comes from.

