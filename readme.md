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

### x64
`docker buildx build --platform linux/amd64 -t matrix-api .`
### ARM
`docker buildx build --platform linux/arm64 -t matrix-api .`

### Run it
```
docker buildx build --platform linux/amd64 -t hal9000:5001/matrix-api:latest .
docker run -p 3000:3000 -v ./star_modules:/usr/src/app/star_modules -d hal9000:5001/matrix-api
```
