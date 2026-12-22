# ByteBoard server

This folder of the ByteBoard repository holds a Go API (stdlib only) that renders pixlet `.star` apps to 64×32 WebP for an LED matrix, plus a dashboard in `web/`
(a Svelte 5 single-page app built with Vite into `public/`, which the Go server serves; `public/` is not in git). The matrix runs the firmware in `../firmware`, a fork of Tidbyt's open-source hdk.
The whole repository is under the Apache License 2.0 (`../LICENSE`).

## Commands

- `go test -race ./...`: unit tests use a fake renderer. `TestPixletRenderer` also runs a real pixlet when `PIXLET_BIN` is set.
- `go vet ./...` and `gofmt -l .` must be clean.
- `cd web && npm ci && npm run build` builds the dashboard into `public/`; it must finish with no warnings.
  `npm run dev` serves it with live reload and passes `/api` to `http://localhost:3000` (or `API=…`).
- `docker buildx build --platform linux/amd64 -t matrix-api .` (or `linux/arm64` for a Pi).

## Licensing and naming: check on every change that touches these

The project depends on Apache-2.0 code from Tidbyt: pixlet (bundled in the image, from Tronbyt's maintained fork
`tronbyt/pixlet`; Tidbyt's original has had no release since 2024), and forks of
`tidbyt/hdk` and `tidbyt/community` (`../firmware`, `verdantran/community`).

- **Trademarks:** Apache 2.0 grants no trademark rights (section 6). Never use "Tidbyt" in the product name, wordmark,
  page titles, image names, repo names or logos, and never imply ByteBoard is official or endorsed. Describing
  compatibility or origin is fine, e.g. "renders pixlet apps" or "based on Tidbyt's open-source hdk".
- **Bundled binaries:** anything shipped in the Docker image must ship with its licence. pixlet's release tarball holds only the
  binary, so the `Dockerfile` fetches `LICENSE.txt` from the same tag into `/usr/share/doc/pixlet/`. When you bump
  the pixlet version, update the version and all three SHA-256 checksums (both tarballs and the licence) in the
  `Dockerfile`, and the version in the readme's "Third-party software" table. pixlet's Linux release statically links
  libwebp (from the Ubuntu runner's `libwebp-dev`, 1.3.2 on 24.04) via `tronbyt/go-libwebp`; their notices live in
  `third_party/licenses/` and are copied into `/usr/share/doc/`. If a bump changes the build runner or bindings,
  refresh those files from the matching versions.
- **New dependencies:** if you add a Go module, bundled binary, font, image or vendored code, check its licence first,
  add it to the "Third-party software" table, and include its licence or notice file if it requires one. Avoid
  copyleft (GPL/AGPL) code in the image without asking the user. The dashboard serves Geist and Geist Mono
  itself (both SIL OFL, no reserved font name; from the `@fontsource-variable` packages), and the `Dockerfile`
  copies their licences into `/usr/share/doc/`. Nothing is loaded from a font service, and the CSP doesn't allow it. Its
  scripts include Svelte's runtime (MIT); the `Dockerfile` copies Svelte's licence into `/usr/share/doc/svelte/`.
  Anything added to `web/package.json` that ends up in the built scripts needs the same treatment.
- **Code copied from Tidbyt repos** must keep its Apache 2.0 header and copyright line, and gain a note that it was modified.
- **Previews run code:** a preview executes the app on the server, so on Add apps, previews of apps that aren't installed
  stay click-to-run. Running them automatically needs the per-browser opt-in, which shows the risks first. Don't
  make that the default.
- **Repo screenshots are images only:** the browser loads them straight from `raw.githubusercontent.com`, pinned
  to the listed commit (allowed in the CSP's `img-src`). They're never copied into the data folder or run.
- **Installed apps** keep their own repository's licence. They live in the user's data volume and aren't committed here.
- **The repo may go public:** don't commit personal emails, internal hostnames or secrets, and keep `star_modules/` and
  `data/` out of git.

## Layout

- `main.go`: env config (`PORT`, `TLS_PORT`, `STAR_MODULES_DIR`, `PIXLET_BIN`, `RENDER_TIMEOUT`, `ADMIN_PASSWORD`,
  `DATA_DIR`, `DEVICE_ALLOW_HTTP`, `GITHUB_TOKEN`, `FIRMWARE_REPO`), the HTTP and HTTPS listeners, and the dashboard's security headers (CSP).
- `tls.go`: the server's self-signed certificate, created once in `DATA_DIR/tls/`. Devices pin it, so never
  regenerate or rotate it automatically.
- `devices.go`: paired devices (token hashes in `devices.json`), the `/api/device/events` long-poll and `/api/device/next`.
- `boards.go`: which board something is for. Skip, "show now", messages and reactions take a `device` (one paired
  board's ID; empty or `all` for every board). A frame for one board waits in `deviceQueued` and reaches it as a
  change in its own `advance`; `queueLocked` and `fetchNow` are the only way to hand a frame over. The rotation,
  pause, playlists and brightness are still one for all boards. Also Identify (a board shows its own name).
- `reactions.go`: the `/react` page's tiles (`reactions.json`) and showing one on a single device. The built-in
  animations in `builtin/reactions/*.webp` are generated: change `tools/gen_reactions.py`, run it (it needs pixlet)
  and commit the WebP files. A reaction reaches its device as a change in the `advance` it is sent, which is why
  that value can differ between devices.
- `firmware.go`: the firmware image offered to paired devices (`firmware.json` and `firmware/firmware.bin`), which
  devices are behind it, the snoozed prompts and the install request. Version numbers are compared in
  `versionNewer`; a build whose version isn't `X.Y.Z` is never prompted. Automatic installs (`autoInstallDue`)
  are off unless turned on, and must stay limited to signed images, to devices on an older numbered release, and
  to one automatic try per version per device (`tried`), so a release that fails can't restart a board every night.
- `releases.go`: the daily check of the project's GitHub releases for signed firmware (`FIRMWARE_REPO`). The
  release key's public half is `builtin/firmware_release_key.pub`, and must be the same file as
  `../firmware/release_key.pub` (a test checks). Never store a release whose signature doesn't verify.
- `buttons.go`: what each device's Down button does, the press endpoint, pause, the brightness override, and the
  guest WiFi code relay. The WiFi code must never be written to disk, logged, or returned to the dashboard.
- `server.go` and `handlers.go`: rotation, previews and routes. `install.go`, `github.go` and `store.go` handle adding
  apps. All writes go through `os.Root` inside `DATA_DIR`.
- `rotation.go`: apps taken out of the rotation (`rotation.json`). They stay installed and can be shown on request;
  `eligibleLocked` in `server.go` is what keeps them from coming up.
- `playlists.go`: playlists, which one is chosen, and shuffle (per playlist, and `shuffleAll` for all apps). A shuffled
  order is dealt a round at a time in `nextShuffledLocked` (`server.go`), so "up next" is what will play.
- Pause (`s.paused`) keeps the current app but `RenderNext` renders it again on every request; don't hand back the
  cached picture, or a paused clock stops (a clip from `clips.go` is fine: those apps don't tell the time). A pause made by a button ends when no device has a pause button
  (`pausedByButton`); one made in the dashboard stays.
- `late.go`: a matrix gives up on a request after 10 s, so `RenderNext` answers with the current frame before then
  and lets a slow render finish by itself; the next request gets it. Never tie a rotation render to the request.
- `clips.go`: an app that takes 5 s or more to draw has a finished clip kept (`DATA_DIR/clips`), shown at once while
  the next is drawn. Only for apps whose code loads nothing tied to the moment (`timelessModules` is a list of what is
  allowed, so a new pixlet module doesn't qualify by itself). Renders bound for a matrix go through `renderToShow`.
  `maxFrameBytes` is the firmware's `HTTP_BUFFER_SIZE_MAX`; change them together.
- `auth.go`: admin password, session cookie and bearer token. Every state-changing endpoint goes through `auth.Require`.
- App ids are `local/…`, `github/<owner>/<repo>/…` or `upload/…`.
- `web/src`: `App.svelte` is the shell (particle field, header, toasts) and picks the page from the address;
  `pages/` holds one component per page, `components/` the shared pieces, `lib/` the plain modules (API calls, the
  router, session and toast state). `style.css` is one global stylesheet. `main.go`'s `dashboard` handler answers
  the page addresses (`/library`, `/app`, `/add`, `/settings`, `/react`, `/login`) with `index.html`; a new page needs adding there too.
- The CSP allows only the dashboard's own script files, so nothing may add an inline script.
- The dashboard installs as an app (`web/public/manifest.json`) and opens offline through a service worker
  (`web/src/sw.js`; `vite.config.js` fills in the list of built files). The worker must never keep or answer
  anything under `/api/`. A new file in `web/public/` is kept offline automatically.
- `web/src/lib/led.js` draws frames on the real 64×32 grid. It splits animated WebPs itself, because `ImageDecoder`
  isn't available over plain HTTP on a LAN IP. Keep it that way.

## The firmware contract

The matrix runs ByteBoard's hdk firmware (`../firmware`). Changing anything below needs a matching firmware change.

- **Unpaired (legacy):** polls `/api/apps/execute` every ~10 s over HTTP. Besides the WebP body it reads
  `X-Brightness` (integer 0–100, a share of the panel's safe maximum; 0 is off), sent on every response including
  `204`. The firmware fades to it over 2 s. Keep this endpoint working.
- **Paired:** HTTPS to `TLS_PORT`, pinning the server's certificate, with `Authorization: Bearer bbd_…`,
  `X-Firmware-Version` and `X-Device-MAC` on every request.
  - `GET /api/device/events?v=<version>` (no `v` on first call): JSON `{"version", "brightness", "display":
    {"dwellSeconds", "maxHoldSeconds", "transition", "transitionMs", "splash", "idleWhenDark"}, "advance"}`. Held up to 25 s when
    nothing has changed. A change in `advance` means fetch the next image now. Transition and splash names match the
    firmware's effects (`splashStyles` here, `effects_splash_from_name` there); adding one needs both sides.
  - `GET /api/device/next`: WebP (or `204`) plus `X-Brightness` and `X-App-Id`, like `/api/apps/execute`.
  - With `idleWhenDark`, the firmware stops asking for images while its panel is off or at brightness 0 (after its
    first image; a change in `advance` is still fetched) and asks at once when lit again. For firmware that doesn't
    know the setting, and for unpaired boards, the server answers with the current frame and runs nothing
    (`darkLocked`).
  - The events reply also carries, for that device: `"buttons": {"short": {"action", "minutes"}, "long": {…}}`
    (the firmware carries out `screen`, `wifi`, `status` and `timer` itself and reports every other action),
    `"wake"` (a change means turn the panel back on), `"wifiCode": "pending"` (collect it now) and
    `"orientation": "auto"|"normal"|"flipped"` (auto: the firmware follows its accelerometer).
  - `POST /api/device/button?press=up|short|long[&did=screen|wake]`: empty body; replies JSON
    `{"icon", "title", "text", "level", "ms"}` (all optional, ASCII) for the panel to show as a card: `icon` names one
    of the firmware's symbols (`firmware/src/card.c`), `title` is at most 9 characters, `text` at most 20, and
    `level` (0 to 100) adds a meter. `429` if presses come under 250 ms apart.
  - `GET /api/device/wifi-code`: one-time `{"id", "name", "ssid", "password"}` (`name`: up to 10 ASCII characters to show beside the QR code) or `{"id", "clear": true}`; `204` if none.
    The firmware asks over its open events connection (it lacks the memory for another TLS handshake), and
    deletes its stored code by itself when neither button action is `wifi`, then reports `none`.
  - The events reply carries `"update": {"version", "size", "sha256", "sig", "prompt", "install"}` while the stored
    firmware isn't the version the device reports. `prompt` shows or hides the corner prompt; a rise in `install`
    (the first value seen is a baseline) means download `GET /api/device/firmware` now, check it against `sha256`,
    and restart into it. `sig` (base64, absent if the image isn't signed) is the release key's ECDSA P-256
    signature of the image's SHA-256; release firmware refuses an image without a good one. The server finds the version in an uploaded image by the text
    `ByteBoard-firmware-version:` (`firmwareMarker` here, `s_version_marker` in `firmware/src/main.c`).
  - The device adds `X-Screen: on|off`, `X-Flipped: 0|1` and `X-Wifi-Code: <id>|usb|none` to every request; the dashboard's
    "saved" depends on seeing that id come back.
  - `401` means the token was revoked; `403` means the request wasn't over TLS.

## Conventions

- Commit or push only when asked. Work goes in PRs off `main` unless the user says otherwise.
- Keep the readme's endpoint and environment tables in step with the code.
