FROM node:16.15.0-alpine as build
WORKDIR /usr/src/app
RUN apk --no-cache add curl tar
RUN curl -L https://github.com/tidbyt/pixlet/releases/download/v0.29.1/pixlet_0.29.1_linux_amd64.tar.gz | tar -xz -C /usr/src/app
COPY package*.json ./
RUN npm ci --only=production
COPY . .

FROM node:16.15.0-alpine as final

# required for clocks
RUN apk add --no-cache tzdata

WORKDIR /usr/src/app
COPY --from=build /usr/src/app .

RUN chmod +x pixlet && mv pixlet /usr/local/bin/
RUN addgroup -S appgroup && adduser -S appuser -G appgroup
# create the output directory and make sure we can write to it 
RUN mkdir /usr/src/app/output & \
    chown -R appuser:appgroup /usr/src/app && \
    chmod -R u+rwx /usr/src/app

# switch to non-root user
USER appuser

EXPOSE 3000
CMD [ "node", "app.js" ]