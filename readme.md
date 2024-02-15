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
