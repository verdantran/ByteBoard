#!/bin/sh
# Builds stress.c with the firmware's own sources and runs it. Needs a C
# compiler; e.g. docker run --rm -v "$PWD":/fw:ro gcc:14 /fw/test/host/run.sh
set -e
fw=$(cd "$(dirname "$0")/../.." && pwd)
out=$(mktemp -d)
trap 'rm -rf "$out"' EXIT
mkdir -p "$out/inc/freertos"
for h in esp_heap_caps esp_log esp_random esp_crt_bundle esp_http_client esp_netif esp_system esp_tls \
  esp_wifi freertos/FreeRTOS freertos/semphr freertos/task; do
  echo '#include "host.h"' > "$out/inc/$h.h"
done
webp="$fw/lib/webp/libwebp"
mkdir "$out/webp"
(cd "$out/webp" && find "$webp/src" "$webp/sharpyuv" -name '*.c' | xargs -P 4 -n 8 ${CC:-cc} -c -O2 -w -I"$webp")
${CC:-cc} -g -O1 -fsanitize=address,undefined -fno-sanitize-recover=all -Wall -Wno-format -Wno-unused-parameter \
  -I"$out/inc" -I"$fw/test/host" -I"$fw/src" -I"$webp/src" -I"$webp" -o "$out/stress" \
  "$fw"/test/host/*.c "$fw/src/gfx.c" "$fw/src/image.c" "$fw/src/remote.c" "$fw/src/effects.c" "$out"/webp/*.o -lm -lpthread
"$out/stress" "$@"
