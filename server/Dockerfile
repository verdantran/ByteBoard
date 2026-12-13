# The dashboard is a Svelte app; Vite builds it to static files in /public.
FROM --platform=$BUILDPLATFORM node:24-slim AS web
WORKDIR /web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web ./
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.27 AS build
WORKDIR /src
ARG TARGETOS TARGETARCH
COPY go.mod ./
RUN go mod download
COPY *.go ./
COPY builtin ./builtin
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/matrix-api .

# pixlet from Tronbyt's maintained fork. The checksums pin the exact release files (they match GitHub's
# published digests); when bumping the version, update all three and check them against the release page.
# The release tarball holds only the binary, so the licence is fetched from the same tag.
RUN case "${TARGETARCH}" in \
        amd64) PIXLET_SHA256=cdba5b686d1c95e1b7b04d0a87fc6c6c587a812491ba951ed81d7fd618401df8 ;; \
        arm64) PIXLET_SHA256=750fc2828e992c47ffb897f9d21d213a93e6ae1487f8dacd3b68025f15665ded ;; \
        *) echo "Unsupported arch: ${TARGETARCH}" && exit 1 ;; \
    esac && \
    curl -fsSL -o /tmp/pixlet.tar.gz \
      "https://github.com/tronbyt/pixlet/releases/download/v0.55.1/pixlet_v0.55.1_linux-${TARGETARCH}.tar.gz" && \
    echo "${PIXLET_SHA256}  /tmp/pixlet.tar.gz" | sha256sum -c - && \
    tar -xzf /tmp/pixlet.tar.gz -C /out pixlet && \
    rm /tmp/pixlet.tar.gz && \
    curl -fsSL -o /out/LICENSE.txt "https://raw.githubusercontent.com/tronbyt/pixlet/v0.55.1/LICENSE.txt" && \
    echo "43070e2d4e532684de521b885f385d0841030efa2b1a20bafb76133a5e1379c1  /out/LICENSE.txt" | sha256sum -c -

# The data volume holds saved config and added apps; it must belong to the runtime user.
RUN mkdir -p /out/data

# distroless/base: the Tronbyt pixlet builds are statically linked, so distroless/static would also work;
# base is kept in case a future release links against glibc (the old Tidbyt arm64 build did).
FROM gcr.io/distroless/base-debian12:nonroot
WORKDIR /usr/src/app
COPY --from=build /out/pixlet /usr/local/bin/pixlet
# pixlet is Apache-2.0; ship its licence with the binary.
COPY --from=build /out/LICENSE.txt /usr/share/doc/pixlet/LICENSE.txt
# The pixlet binary statically links libwebp (BSD-3-Clause) through go-libwebp (BSD-2-Clause); ship their notices.
COPY third_party/licenses/libwebp /usr/share/doc/libwebp
COPY third_party/licenses/go-libwebp /usr/share/doc/go-libwebp
COPY --from=build /out/matrix-api /usr/local/bin/matrix-api
COPY --from=build --chown=65532:65532 /out/data /data
COPY --from=web /public ./public
# The dashboard's scripts include Svelte's runtime (MIT); ship its licence.
COPY --from=web /web/node_modules/svelte/LICENSE.md /usr/share/doc/svelte/LICENSE.md
# The dashboard serves the Geist and Geist Mono fonts (SIL OFL 1.1); ship their licences.
COPY --from=web /web/node_modules/@fontsource-variable/geist/LICENSE /usr/share/doc/geist-font/LICENSE
COPY --from=web /web/node_modules/@fontsource-variable/geist-mono/LICENSE /usr/share/doc/geist-mono-font/LICENSE
ENV DATA_DIR=/data
VOLUME /data
EXPOSE 3000 3443
ENTRYPOINT ["/usr/local/bin/matrix-api"]
