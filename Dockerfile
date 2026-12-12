FROM --platform=$BUILDPLATFORM golang:1.27 AS build
WORKDIR /src
ARG TARGETOS TARGETARCH
COPY go.mod ./
RUN go mod download
COPY *.go ./
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/matrix-api .

RUN case "${TARGETARCH}" in \
        amd64|arm64) ;; \
        *) echo "Unsupported arch: ${TARGETARCH}" && exit 1 ;; \
    esac && \
    curl -fsSL "https://github.com/tidbyt/pixlet/releases/download/v0.29.1/pixlet_0.29.1_linux_${TARGETARCH}.tar.gz" \
      | tar -xz -C /out pixlet LICENSE.txt

# The data volume holds saved config and added apps; it must belong to the runtime user.
RUN mkdir -p /out/data

# distroless/base (not static): the arm64 pixlet release is dynamically linked against glibc.
FROM gcr.io/distroless/base-debian12:nonroot
WORKDIR /usr/src/app
COPY --from=build /out/pixlet /usr/local/bin/pixlet
# pixlet is Apache-2.0; ship its licence with the binary.
COPY --from=build /out/LICENSE.txt /usr/share/doc/pixlet/LICENSE.txt
COPY --from=build /out/matrix-api /usr/local/bin/matrix-api
COPY --from=build --chown=65532:65532 /out/data /data
COPY public ./public
ENV DATA_DIR=/data
VOLUME /data
EXPOSE 3000 3443
ENTRYPOINT ["/usr/local/bin/matrix-api"]
