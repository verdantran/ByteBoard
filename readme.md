## Building and Running in Docker

### x64
`docker buildx build --platform linux/amd64 -t matrix-api .`
### ARM
`docker buildx build --platform linux/arm64 -t matrix-api .`

### Run it
```
docker run -p 3000:3000 -v /path/to/local/star_modules:/usr/src/app/star_modules -d matrix-api
```
