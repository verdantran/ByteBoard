# matrix-api

Renders [pixlet](https://github.com/tronbyt/pixlet) apps (`.star` files) to WebP for an LED matrix,
cycling through every app under `star_modules/`. A `config.json` next to a `.star` file
(an array, or object, of `{"id": ..., "value": ...}` entries) is passed to `pixlet render` as `id=value`.

## Dashboard

Open `http://localhost:3000/` to see what your matrix is showing right now, browse live previews of your library, and check any failed apps. Once signed in, you can skip apps, show an app immediately, send messages, edit app settings with a live preview, rescan, and add apps from GitHub or by uploading a `.star` file.

Apps you add and settings you save are stored in the data folder (`DATA_DIR`), leaving `star_modules` read-only:

```
data/
  config-overrides.json      saved app settings, by app ID (overrides any config.json next to the app)
  sources.json               GitHub repositories you've installed apps from, pinned to a commit
  github/<owner>/<repo>/...  apps installed from GitHub (.star files, manifest.yaml, and any assets they load)
  uploads/<name>-<id>/...    uploaded apps
```

Each app ID combines its source and path: `local/clock/clock.star`, `github/owner/repo/apps/x/x.star`, or `upload/my_app-1a2b3c/my_app.star`. Apps are test-rendered before being added. Because apps run on your server and can access the internet and your local network, only add apps you trust.

## Playlists, schedules, brightness and quiet hours

Every installed app lives in your **library**, and by default the matrix cycles through all of them. A **playlist** is a group of apps chosen from your library. Play a playlist from the dashboard and the matrix will only show those apps until you stop it.

You can also run a playlist on a **schedule** (for example, tube status and train times on weekdays from 05:00 to 06:00). Click **Edit** on a playlist and enable its schedule to pick days and times. While a schedule is active, the matrix switches to that playlist and returns to what was playing before once it ends. Schedules can also hide their apps from normal rotation outside scheduled hours and set a custom brightness. Times can cross midnight (23:00–01:00 belongs to the day it starts). In the API, schedules are called routines (`/api/routines`); routines created directly via the API with individual apps still run and appear in the dashboard so you can remove them.

To rest an app without losing it, open it and choose **Take out of rotation**. It stays installed with its settings, and you can still show it on request, but it no longer comes up by itself, in any playlist or schedule, until you put it back.

**Settings** let you configure normal brightness and **quiet hours** (a time window with its own brightness, where 0% turns the display off). The window can be the same every day, or each day of the week can have its own times or none; a day's window belongs to the day it starts on, so Friday 23:30–09:00 ends on Saturday morning. A schedule's custom brightness overrides quiet hours while it runs. Brightness is a percentage of the panel's safe maximum.

The matrix reads its brightness from the `X-Brightness` header on every image response, and the ByteBoard hdk firmware smoothly fades to it over two seconds. Set `TZ` so schedules and quiet hours match your local time.

Settings also control **playback**: how long each app stays on screen (animations always finish at least one full loop), the maximum time an animation can run before moving on, the transition effect between apps, and the **start-up animation** (plasma, greyscale plasma, ripples, starfield, fire, or random). The start-up animation ends with a padlock showing whether the matrix's connection is secure. Paired matrices remember this choice for the next boot and play a preview whenever you change it.

## Devices

You can **pair** a matrix under Settings → Devices. Pairing creates a unique device token (shown once and stored only as a hash) and connects the matrix over HTTPS on `TLS_PORT`. On first start, the server generates a self-signed certificate in the data folder and logs its SHA-256 fingerprint. When you run the firmware's `configure.py`, it fetches the certificate and displays the fingerprint so you can verify it against the dashboard; the matrix then pins that exact certificate. Browsers will show a warning because the certificate is self-signed, which is expected.

A paired matrix holds open a request to `/api/device/events`. Whenever you change brightness, playback settings, schedules, skip an app, or send a message, the server responds right away so updates reach the matrix within a couple of seconds. When it's ready for the next app, it fetches it from `/api/device/next`. Removing a device revokes its token immediately.

Unpaired matrices continue to work via `/api/apps/execute` over plain HTTP.

### More than one board

With two or more boards paired, a switcher appears beside the name in the dashboard's header: choose one board, or **All boards**. Skip, **Show on matrix**, messages and reactions then go to that board alone, and the Overview shows what that board has on it. The message box has its own **Send to** choice as well. The choice is kept in the browser.

All boards still share one rotation, so pause, playlists, schedules, brightness and quiet hours apply to every board whichever is chosen, and a board asking for its next app moves the rotation on for the others. To tell boards apart, **Identify** under Settings → Devices shows a board's name on its own panel for a few seconds.

### Orientation

Each paired matrix can be set, under Settings → Devices → Options, to **auto-rotate** (it reads its accelerometer and turns the picture the right way up when you turn it over) or to stay **locked** the usual way up or upside down. Only a half turn is possible, as apps are drawn 64 dots wide and 32 tall. The buttons keep their jobs whichever way up the picture is. Lying flat, the matrix keeps the way it last was.

### Firmware updates

A paired matrix can be updated over the air. The server keeps one firmware image, in `DATA_DIR/firmware/`, which arrives in one of two ways:

- **From GitHub, by itself.** About once a day the server looks at the releases of `verdantran/ByteBoard` (or `FIRMWARE_REPO`) for a newer firmware than it holds, checks the release's signature against ByteBoard's release key, and stores it. Settings → Devices → Firmware options has a switch for this and a **Check for updates now** button. An image you uploaded that isn't a numbered release is never replaced this way.
- **By upload.** Under Settings → Devices, upload a `firmware.bin` from a firmware build (see the firmware readme). The server reads the version out of the image and checks it is ByteBoard firmware for the right chip.

- A matrix running an older numbered release shows a prompt on its panel: a yellow corner with an up arrow. **Remind me tomorrow** hides it for 24 hours.
- Nothing installs by itself unless you turn that on (below). **Install update** makes the matrix download the image over its paired connection, check it against the SHA-256 the server gave, and restart into it. It takes about a minute.
- After the restart the new firmware must reach the server within five minutes and run for 15 without crashing, or the matrix goes back to the version it had. Unplugging it in that time also takes it back.
- A matrix on a development build (its version is a commit, not a number) is never prompted, but Install update is still there.
- Releases are signed, and the signature goes to the matrix with the image. A matrix running release firmware installs nothing without a good signature, so even its own server can't give it other code. A matrix running firmware you built yourself also takes unsigned images from the server it is paired with, so only upload firmware you built or trust.
- **Automatic updates** are off to begin with. Turn on **Install new releases automatically** under Settings → Devices → Firmware options and choose a time (in the server's time zone, `TZ`); 03:00 unless you change it. During the hour from that time, the server asks each online matrix on an older numbered release to install the stored firmware, as if you had pressed Install update. Only a signed image installs this way. A matrix that downloads a version and comes back still on its old one isn't sent that version automatically again; install it by hand, or wait for the next release. A matrix that was offline is asked on a later day.

The first firmware that can do this has to be flashed over USB once.

### Reactions

The **React** page (`/react`, signed in) is made for a phone: a grid of tiles, each of which flashes something up on a paired matrix for a few seconds. A reaction interrupts whatever is playing at once, and when its time is up the matrix goes back to what it was playing. If you have more than one matrix, reactions go to the board chosen in the header (or all of them).

There are six built-in animations to start with (thumbs up, clap, heart, laugh, party, fire), and any installed app can be a reaction too. **Edit** on the page adds, removes, relabels and reorders tiles, and sets how long each one shows (1 to 30 seconds). The built-in animations are drawn by `tools/gen_reactions.py` and stored already rendered in `builtin/reactions/`, so they appear without waiting for pixlet.

### Buttons

The matrix has two buttons next to its USB port. **Up** always skips to the next app. **Down** is assignable: under Settings → Devices → Options you choose what a short press and a long press do on each paired matrix.

| Action | What it does |
| --- | --- |
| Turn the screen off or on | Blanks the panel until any button is pressed (or it's turned on from the dashboard, or power-cycled) |
| Show the guest WiFi code | Shows a QR code guests scan to join, for 30 seconds (the name and password are spelt out if they're too long for a code) |
| Start or cancel a timer | Counts down the minutes you set, then pulses "TIME'S UP" |
| Show the matrix's status | Its address, WiFi signal, server connection and firmware version |
| Pause or resume | Holds the rotation on the current app |
| Go back | Shows the app before the current one |
| Show an app | Jumps to an app you choose |
| Start or stop a playlist / next playlist | Switches what's playing |
| Show the current app's name | Names what's on the panel |
| Step brightness / night mode | Changes brightness until your schedule next changes it; saved settings aren't touched |

The first four are carried out by the matrix itself and work when the server can't be reached. For the rest the matrix reports the press and the server acts on it; if the server doesn't answer, the panel says so and the press is dropped rather than replayed later. Only paired matrices have an assignable button. An unpaired matrix's Up button fetches the next app.

**The guest WiFi code** is set in the same dialog. It goes from your browser through the server straight to the matrix, which is the only place it's stored: the server holds it in memory for a few seconds while the matrix collects it, never writes it to disk or logs, and can't show it again. The matrix must be online, and the dashboard must be open over HTTPS (or on the server's own machine). Anyone who can press the button can scan or read the code off the panel, so use a guest network rather than your main WiFi password. The panel shows the QR code beside a short name you choose (up to 10 characters, "Guest WiFi" if you leave it empty); the real network name and password are only inside the code. A QR code fits when the network name and password together are 35 characters or fewer; longer ones are spelt out on the display instead. Assign the action before sending a code: when neither press shows the WiFi code any more, the matrix deletes it.

## Endpoints

Reads are open, so the matrix can poll without credentials. Endpoints that change state need the admin password.
Device endpoints need a device token and HTTPS. Apps are named by `?id=`.

| Method | Path | Auth | Returns |
|---|---|---|---|
| GET | `/api/apps/execute` | | Next app in the rotation as `image/webp` (`204` if none can run). Failing apps move to the failed list. Renders at most once every 2 s: asked sooner, it returns the current image again. The `X-Brightness` header (0–100) sets the matrix brightness. |
| GET | `/api/apps/current` | | Last image sent to the matrix, without advancing (`204` if none yet). `?device=<id>` gives what that paired board has on it, where the server knows |
| GET | `/api/apps` | | JSON list of active apps. `config` is only included when signed in; `hasConfig` indicates whether config exists. GitHub apps include `codeUrl` pointing to the installed commit. |
| GET | `/api/apps/failed` | | JSON list of failed apps and their errors (config hidden unless signed in), with `attempts` and `nextRetry`. Failed apps are retried after 5 min, 15 min, 45 min, ~2 h, then every 6 h, and rejoin rotation once they render. Saving an app's config retries it within a minute. |
| GET | `/api/status` | | Active app count, failed count, current app, upcoming apps, and server capabilities. `schedule` includes current brightness, active playlist name, and `display` playback settings so the dashboard mirrors transitions. |
| GET | `/api/apps/preview?id=` | | Renders an app without advancing the rotation (cached for 1 minute) |
| GET | `/api/apps/schema?id=` | | The app's settings schema from pixlet, as JSON |
| POST | `/api/apps/preview?id=` | ✓ | Renders an app with the config in the request body without saving it |
| GET / PUT | `/api/apps/config?id=` | ✓ | Reads or saves an app's config in the data folder |
| POST | `/api/apps/skip` | ✓ | Advances the matrix to the next app. `?device=<id>` hands it to one paired board only; without it (or `all`), to every board. `404` if that board isn't paired |
| POST | `/api/apps/show?id=` | ✓ | Shows an app on the matrix right away; rotation continues from there. `&device=<id>` shows it on one paired board and leaves the rotation and the other boards alone |
| PUT | `/api/apps/rotation?id=` | ✓ | `{"on": false}` takes an app out of the rotation: it stays installed and can still be shown on request, but never comes up by itself. `{"on": true}` puts it back. `/api/apps` marks such apps `"off": true` |
| POST | `/api/message` | ✓ | `{"text", "color": "#RRGGBB", "device"}` (up to 200 characters, single line) → displays the message immediately (scrolling if needed), then resumes rotation. `device` is one paired board's id; left out, empty or `all` sends it to every board |
| DELETE | `/api/apps?id=` | ✓ | Removes an app added via GitHub or upload (local apps in `star_modules` can't be removed here) |
| POST | `/api/rescan` | ✓ | Rescans apps and clears the failed list |
| POST | `/api/sources/browse` | ✓ | `{"repo": "owner/repo", "ref": "main"}` → lists apps in a GitHub repository |
| GET | `/api/sources/preview?repo=&commit=&dir=` | ✓ | Renders an app from a repository without installing it |
| GET | `/api/sources/manifest?repo=&commit=&dir=` | ✓ | Reads an app's name, summary, description, and author from `manifest.yaml` (runs no code) |
| GET | `/api/sources/traits?repo=&commit=&dir=` | ✓ | Inspects an app's `.star` files as text (runs no code): `network`, `hosts`, `sends` (POST/PUT/PATCH/DELETE), `settings` count, `location`, `account` (requires a key, token, or sign-in), `secret` (uses a bundled encrypted key), `animated` |
| POST | `/api/sources/install` | ✓ | `{"repo", "ref", "commit", "apps": [dirs]}` → test-renders and installs apps along with any images or data files they load |
| GET | `/api/sources` | ✓ | Lists repositories with installed apps, upload count, and saved repositories |
| POST | `/api/sources/update` | ✓ | `{"repo"}` → updates a repository's installed apps to the latest commit on its branch |
| POST | `/api/uploads` | ✓ | Multipart `star` (and optional `config`) → test-renders and adds an uploaded app |
| GET | `/api/routines` | | Lists schedules (routines): when they run and which apps or playlist they play |
| POST | `/api/routines` | ✓ | Creates a schedule: `{"name", "enabled", "days": [0-6, Sunday is 0], "start": "05:00", "end": "06:00", "apps": [ids], "hideOutside", "brightness"}`. Pass `"playlist": id` instead of `apps` to follow a playlist. |
| PUT / DELETE | `/api/routines/{id}` | ✓ | Updates or deletes a schedule |
| GET | `/api/playlists` | | `{"active": id or "", "shuffleAll", "playlists": [{"id", "name", "apps": [ids], "shuffle"}]}`. `shuffle` plays a playlist in a random order, every app once before any repeats; `shuffleAll` is the same for all apps. |
| POST | `/api/playlists` | ✓ | Creates a playlist: `{"name", "apps": [ids], "shuffle"}` |
| PUT / DELETE | `/api/playlists/{id}` | ✓ | Updates or deletes a playlist (playlists used by a schedule can't be deleted) |
| PUT | `/api/playlists/all` | ✓ | `{"shuffle": true or false}` sets shuffle for "all apps" |
| PUT | `/api/playlists/active` | ✓ | `{"id": id or ""}` selects the active playlist (`""` plays all apps). Active schedules still take priority; the matrix advances right away. |
| GET | `/api/settings` | | Returns brightness, quiet hours, and playback settings |
| PUT | `/api/settings` | ✓ | `{"brightness": 0-100, "quietHours": {"enabled", "start", "end", "brightness", "perDay", "days"}, "display": {"dwellSeconds": 3-600, "maxHoldSeconds": 10-900, "transition": "random"\|"crossfade"\|"push"\|"slide"\|"dissolve"\|"none", "transitionMs": 0-3000, "splash": "plasma"\|"greyscale"\|"ripples"\|"starfield"\|"fire"\|"random", "idleWhenDark": true or false}}`. Omitted sections keep their saved values. With `perDay`, quiet hours follow `days` in place of `start` and `end`: seven `{"enabled", "start", "end"}` entries, Sunday first, each the window that starts on that day. With `idleWhenDark`, a matrix whose panel is off or at 0% stops fetching apps and the server stops running them. |
| GET | `/api/devices` | ✓ | Lists paired devices with online status, last seen time, IP address, firmware, MAC, and sync status |
| POST | `/api/devices` | ✓ | `{"name"}` → pairs a device and returns its token once |
| DELETE | `/api/devices/{id}` | ✓ | Removes a device and revokes its token |
| GET | `/api/device/tls` | ✓ | `{"port", "fingerprint", "certificate"}` for device pairing |
| GET | `/api/device/events?v=` | device | Returns device state as JSON: `{"version", "brightness", "display", "advance"}`. Responds immediately if `v` differs from the current version, otherwise waits up to 25 s for changes. |
| GET | `/api/reactions` | ✓ | `{"tiles": [{"id", "kind": "preset"\|"app", "preset", "app", "label", "seconds"}], "presets": [{"id", "name", "v"}]}`: the reactions page's tiles and the built-in animations |
| PUT | `/api/reactions` | ✓ | `{"tiles": [...]}` replaces the tiles (up to 48; 1 to 30 seconds each) |
| POST | `/api/reactions/trigger` | ✓ | `{"tile": id, "device": id}` shows a reaction on one connected matrix, then puts back what it was playing. With `device` empty or `all` it goes to every connected matrix. `409` if none is connected |
| GET | `/api/reactions/presets/{id}` | | A built-in animation as WebP. `v` from the list above goes on the address as `?v=`, so a redrawn one is fetched afresh |
| PUT | `/api/devices/{id}/buttons` | ✓ | `{"short": {"action", "app", "playlist", "minutes"}, "long": {…}}` sets what the Down button does. Actions: `none`, `screen`, `wifi`, `timer`, `status`, `pause`, `back`, `favourite` (needs `app`), `playlist` (needs `playlist`), `nextPlaylist`, `name`, `brightness`, `night` |
| PUT / DELETE | `/api/devices/{id}/wifi-code` | ✓ | `{"name", "ssid", "password"}` (printable ASCII; `name` is the up-to-10-character label shown beside the QR code, default "Guest WiFi") sends a guest WiFi code to the matrix, or removes it. Needs HTTPS and the matrix online; answers `204` once the matrix confirms, `409` if it's offline, `504` if it doesn't confirm in 15 s. Never stored on the server |
| PUT | `/api/devices/{id}/orientation` | ✓ | `{"orientation": "auto"\|"normal"\|"flipped"}` sets which way up the matrix draws |
| POST | `/api/devices/{id}/wake` | ✓ | Turns the panel back on after it was turned off from its button |
| POST | `/api/devices/{id}/identify` | ✓ | Shows the board's name on its own panel for a few seconds, then puts back what it was playing. `409` if it isn't connected |
| POST | `/api/devices/{id}/update` | ✓ | `{"action": "install"\|"snooze"\|"remind"}`: install the stored firmware now, hide the matrix's update prompt for 24 hours, or bring it back. `409` if there is no update for it, or it is offline |
| GET | `/api/firmware` | ✓ | `{"firmware": {"version", "size", "sha256", "addedAt", "source", "signature"}, "releases": {"available", "repo", "auto", "checkedAt", "latest", "error"}, "autoInstall": {"enabled", "time"}}`; `firmware` is `null` if none is stored |
| PUT | `/api/firmware` | ✓ | Stores the firmware image in the request body (3 MB at most) as the one to offer. `?sig=<base64>` adds a release's signature, which must match |
| DELETE | `/api/firmware` | ✓ | Removes the stored firmware |
| POST | `/api/firmware/check` | ✓ | Looks for a newer firmware release on GitHub now and stores it if there is one; replies like `GET /api/firmware`. `502` with the reason if the check fails |
| PUT | `/api/firmware/releases` | ✓ | `{"auto": true\|false}` turns the daily check for releases on or off |
| PUT | `/api/firmware/auto-install` | ✓ | `{"enabled": true\|false, "time": "HH:MM"}` (either or both) turns automatic installs on or off and sets their time of day; replies like `GET /api/firmware` |
| PUT | `/api/playback` | ✓ | `{"paused": true or false}` holds the matrix on the current app, or lets it move on. A paused app is still rendered afresh each time the matrix asks, so a clock keeps the time. |
| DELETE | `/api/brightness/override` | ✓ | Ends a brightness change made from a button |
| POST | `/api/device/button?press=` | device | Reports a press (`up`, `short` or `long`); the server carries out the action and answers `{"icon", "title", "text", "level", "ms"}`, the card for the panel to show. `did=` marks a press the matrix handled itself |
| GET | `/api/device/firmware` | device | The stored firmware image, with `X-Firmware-Version` and `X-Firmware-Sha256`; `404` if none |
| GET | `/api/device/wifi-code` | device | Hands over a waiting guest WiFi code once: `{"id", "name", "ssid", "password"}` or `{"id", "clear": true}`; `204` if none |
| GET | `/api/device/next` | device | Returns the next image (like `/api/apps/execute`), or a frame queued by skip, show, or message |
| GET | `/api/sources/catalog?repo=&commit=` | ✓ | Manifest text and auto-categorised tags for every app at a commit. Built once per commit (~15 s for ~900 apps) and cached in `data/catalogs/`. |
| DELETE | `/api/sources/saved?repo=` | ✓ | Removes a repository from the saved list (installed apps remain) |
| POST | `/api/login` | | `{"password": "...", "remember": true}` → sets a session cookie (30 days with `remember`, otherwise until the browser closes, max 12 hours) |
| POST | `/api/logout` | | Signs out and clears the session |
| GET | `/api/session` | | `{"enabled": bool, "authenticated": bool}` |

## Authentication

Set `ADMIN_PASSWORD` to enable admin endpoints; without it they return `403`. Browsers sign in via `/api/login` and receive an `HttpOnly`, `SameSite=Strict` session cookie. Scripts can pass the password as a bearer token instead:

```
curl -X POST -H "Authorization: Bearer $ADMIN_PASSWORD" http://localhost:3000/api/rescan
```

Wrong passwords have a one-second delay, handled one at a time; a wrong password sent as a bearer token shuts that route for a second too, so neither can be used to guess quickly. Cross-site state-changing browser requests are rejected. Sessions live in memory, so restarting the server signs everyone out. Over plain HTTP the password is sent unencrypted: use `https://…:3443` (accepting the self-signed certificate warning once), keep the API on your LAN, or put it behind an HTTPS proxy such as Caddy or Tailscale.

Paired devices send `Authorization: Bearer <device token>`. Device tokens only work on device endpoints, and the admin password does not work there. Only set `DEVICE_ALLOW_HTTP=1` if a reverse proxy handles TLS in front of the server.

## Configuration (environment)

| Variable | Default |
|---|---|
| `PORT` | `3000` |
| `TLS_PORT` | `3443`; HTTPS with the server's own certificate (needs `DATA_DIR`); `off` disables it |
| `DEVICE_ALLOW_HTTP` | unset; `1` lets devices use plain HTTP, for a TLS-terminating proxy |
| `STAR_MODULES_DIR` | `star_modules` |
| `PIXLET_BIN` | `pixlet` |
| `RENDER_TIMEOUT` | `2m`; the longest an app may take to render, when it is added and when it plays. Slow apps don't hold up a matrix: it keeps its picture until they're ready. An app that takes 5 s or more and doesn't use the time or the internet has a finished clip kept in the data folder, so it plays at once while the next one is drawn. A picture over 512 KB is refused, as a matrix can't take it |
| `ADMIN_PASSWORD` | unset (admin endpoints disabled) |
| `DATA_DIR` | `data` (`/data` in the image); `off` disables saving config and adding apps |
| `TZ` | the container's zone (UTC); routines and quiet hours use it, e.g. `Europe/London` |
| `GITHUB_TOKEN` | unset; a token raises GitHub's rate limit from 60 to 5,000 requests an hour |
| `FIRMWARE_REPO` | `verdantran/ByteBoard`; the GitHub repository whose firmware releases are fetched. Its releases must be signed with the key in `builtin/firmware_release_key.pub` |

## Running locally

```
go test ./...
(cd web && npm ci && npm run build)   # builds the dashboard into public/
go run .
```

The dashboard can be installed to a phone's home screen as an app. Over trusted HTTPS (such as a reverse proxy or tailnet certificate), it caches its own files so it can still open when the server is unreachable and show an offline notice; live matrix status always comes fresh from the server.

The dashboard is a [Svelte](https://svelte.dev) app in `web/`. For development, run `npm run dev` there for a live-reloading copy that proxies API calls to `http://localhost:3000` (set `API=http://host:port` to point elsewhere). The Docker build compiles the dashboard automatically, so the final image doesn't need Node.js.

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

## Licence

The server and dashboard are part of [ByteBoard](../README.md) and licensed under the
[Apache License 2.0](../LICENSE).

## Third-party software

| Software | Used for | Licence |
|---|---|---|
| [pixlet](https://github.com/tronbyt/pixlet) v0.55.1 (Tronbyt's fork of [Tidbyt's pixlet](https://github.com/tidbyt/pixlet)) | Renders `.star` apps; the binary is bundled in the Docker image | [Apache License 2.0](https://github.com/tronbyt/pixlet/blob/v0.55.1/LICENSE.txt) |
| [golang/freetype](https://github.com/golang/freetype), compiled into pixlet | Font rendering | [FreeType License](https://github.com/golang/freetype/blob/master/LICENSE) (chosen from its FTL/GPLv2 dual licence) |
| [libwebp](https://chromium.googlesource.com/webm/libwebp) 1.3.2, statically linked into pixlet | WebP encoding | [BSD 3-Clause](third_party/licenses/libwebp/COPYING), plus Google's [patent grant](third_party/licenses/libwebp/PATENTS) |
| [go-libwebp](https://github.com/tronbyt/go-libwebp), compiled into pixlet | Go bindings for libwebp | [BSD 2-Clause](third_party/licenses/go-libwebp/LICENSE) |
| [Svelte](https://github.com/sveltejs/svelte) 5, its runtime compiled into the dashboard's scripts | The dashboard's interface | [MIT](https://github.com/sveltejs/svelte/blob/main/LICENSE.md) |
| [Geist and Geist Mono](https://github.com/vercel/geist-font), from the [Fontsource](https://fontsource.org) packages | The dashboard's typefaces, served by the server itself | [SIL Open Font License 1.1](https://github.com/vercel/geist-font/blob/main/OFL.txt) |
| [Vite](https://github.com/vitejs/vite) and [vite-plugin-svelte](https://github.com/sveltejs/vite-plugin-svelte) | Build the dashboard; not in the image | MIT |

The Docker image includes pixlet's licence at `/usr/share/doc/pixlet/LICENSE.txt`, and the libwebp and go-libwebp
notices (kept in `third_party/licenses/`) under `/usr/share/doc/libwebp/` and `/usr/share/doc/go-libwebp/`, and
Svelte's licence at `/usr/share/doc/svelte/LICENSE.md` and the fonts' licences under `/usr/share/doc/geist-font/` and
`/usr/share/doc/geist-mono-font/`. Portions of this software are
copyright © The FreeType Project (www.freetype.org). All rights reserved. Apps installed from a repository
keep that repository's licence; [tidbyt/community](https://github.com/tidbyt/community) is Apache 2.0.

ByteBoard is an independent project. It is not made by, affiliated with or endorsed by Tidbyt. "Tidbyt" and "pixlet" are
used here only to describe compatibility and where code comes from.

