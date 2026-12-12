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
      | tar -xz -C /out pixlet

# distroless/base (not static): the arm64 pixlet release is dynamically linked against glibc.
FROM gcr.io/distroless/base-debian12:nonroot
WORKDIR /usr/src/app
COPY --from=build /out/pixlet /usr/local/bin/pixlet
COPY --from=build /out/matrix-api /usr/local/bin/matrix-api
EXPOSE 3000
ENTRYPOINT ["/usr/local/bin/matrix-api"]
