# ByteBoard

A Go API (stdlib only) that renders pixlet `.star` apps to 64×32 WebP for an LED matrix, plus a dashboard in `public/`
(plain HTML/CSS/JS modules, no build step). The matrix runs firmware based on Tidbyt's open-source hdk.

## Commands

- `go test -race ./...`: unit tests use a fake renderer. `TestPixletRenderer` also runs a real pixlet when `PIXLET_BIN` is set.
- `go vet ./...` and `gofmt -l .` must be clean.
- `node --check public/assets/*.js` for a quick syntax check of the dashboard.
- `docker buildx build --platform linux/amd64 -t matrix-api .` (or `linux/arm64` for a Pi).

## Licensing and naming: check on every change that touches these

The project depends on Apache-2.0 code from Tidbyt: pixlet (bundled in the image, from Tronbyt's maintained fork
`tronbyt/pixlet`; Tidbyt's original has had no release since 2024), and forks of
`tidbyt/hdk` and `tidbyt/community` (`verdantran/byteboard-hdk`, `verdantran/community`).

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
  copyleft (GPL/AGPL) code in the image without asking the user. The dashboard currently loads Geist, Geist Mono and
  Silkscreen (all SIL OFL) from Google Fonts; if they are ever self-hosted, ship their OFL licence files alongside.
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
  `DATA_DIR`, `DEVICE_ALLOW_HTTP`, `GITHUB_TOKEN`), the HTTP and HTTPS listeners, and the dashboard's security headers (CSP).
- `tls.go`: the server's self-signed certificate, created once in `DATA_DIR/tls/`. Devices pin it, so never
  regenerate or rotate it automatically.
- `devices.go`: paired devices (token hashes in `devices.json`), the `/api/device/events` long-poll and `/api/device/next`.
- `server.go` and `handlers.go`: rotation, previews and routes. `install.go`, `github.go` and `store.go` handle adding
  apps. All writes go through `os.Root` inside `DATA_DIR`.
- `auth.go`: admin password, session cookie and bearer token. Every state-changing endpoint goes through `auth.Require`.
- App ids are `local/…`, `github/<owner>/<repo>/…` or `upload/…`.
- `public/assets/led.js` draws frames on the real 64×32 grid. It splits animated WebPs itself, because `ImageDecoder`
  isn't available over plain HTTP on a LAN IP. Keep it that way.

## The firmware contract

The matrix runs ByteBoard's hdk firmware (`../hdk`). Changing anything below needs a matching firmware change.

- **Unpaired (legacy):** polls `/api/apps/execute` every ~10 s over HTTP. Besides the WebP body it reads
  `X-Brightness` (integer 0–100, a share of the panel's safe maximum; 0 is off), sent on every response including
  `204`. The firmware fades to it over 2 s. Keep this endpoint working.
- **Paired:** HTTPS to `TLS_PORT`, pinning the server's certificate, with `Authorization: Bearer bbd_…`,
  `X-Firmware-Version` and `X-Device-MAC` on every request.
  - `GET /api/device/events?v=<version>` (no `v` on first call): JSON `{"version", "brightness", "display":
    {"dwellSeconds", "maxHoldSeconds", "transition", "transitionMs", "splash"}, "advance"}`. Held up to 25 s when
    nothing has changed. A change in `advance` means fetch the next image now. Transition and splash names match the
    firmware's effects (`splashStyles` here, `effects_splash_from_name` there); adding one needs both sides.
  - `GET /api/device/next`: WebP (or `204`) plus `X-Brightness` and `X-App-Id`, like `/api/apps/execute`.
  - `401` means the token was revoked; `403` means the request wasn't over TLS.

## Conventions

- Commit or push only when asked. Work goes in PRs off `main` unless the user says otherwise.
- Keep the readme's endpoint and environment tables in step with the code.
