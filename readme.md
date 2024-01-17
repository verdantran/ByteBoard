## Building and Running in Docker

docker build -t matrix-api .

docker run -p 3000:3000 -v /path/to/local/star_modules:/usr/src/app/star_modules -d matrix-api
