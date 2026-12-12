# matrix-api

Renders [pixlet](https://github.com/tidbyt/pixlet) apps (`.star` files) to WebP for an LED matrix,
cycling through every app under `star_modules/`. A `config.json` next to a `.star` file
(an array, or object, of `{"id": ..., "value": ...}` entries) is passed to `pixlet render` as `id=value`.

## Endpoints

| Method | Path | Returns |
|---|---|---|
| GET | `/api/apps/execute` | Next app in the rotation as `image/webp` (`204` if none can run). Apps that fail are moved to the failed list. |
| GET | `/api/apps` | JSON list of apps in the rotation |
| GET | `/api/apps/failed` | JSON list of failed apps and their errors |
| GET | `/api/rescan` | Rescans `star_modules` and clears the failed list |
| GET | `/api/apps/{name}/schema` | Placeholder |
| POST | `/api/apps/{name}/config` | Placeholder |

## Configuration (environment)

| Variable | Default |
|---|---|
| `PORT` | `3000` |
| `STAR_MODULES_DIR` | `star_modules` |
| `PIXLET_BIN` | `pixlet` |
| `RENDER_TIMEOUT` | `30s` |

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
docker run -d -p 3000:3000 -v ./star_modules:/usr/src/app/star_modules matrix-api
```

The container runs as a non-root user (UID 65532), so the mounted `star_modules` files must be readable by that user.

### Publishing to a registry

To build both architectures and push them to your own registry in one step, replace `<registry>` with its address (for example `registry.example.com:5000`):
```
docker buildx build --platform linux/amd64,linux/arm64 -t <registry>/matrix-api:latest --push .
```
