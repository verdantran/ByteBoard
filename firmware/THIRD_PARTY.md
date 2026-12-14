# Third-party software in a firmware image

A built `firmware.bin` contains ByteBoard's own code (Apache License 2.0, a fork of
[tidbyt/hdk](https://github.com/tidbyt/hdk); see `LICENSE`) linked with the software below. Each keeps its own
licence. This file is published with every firmware release, next to `LICENSE` and libwebp's `COPYING` and `PATENTS`.

| Software | Used for | Licence |
|---|---|---|
| [ESP-IDF](https://github.com/espressif/esp-idf) | The board's system software, WiFi and updates | Apache-2.0 |
| [FreeRTOS](https://www.freertos.org/) (in ESP-IDF) | Tasks and timers | MIT |
| [lwIP](https://savannah.nongnu.org/projects/lwip/) (in ESP-IDF) | Networking | BSD-3-Clause |
| [Mbed TLS](https://github.com/Mbed-TLS/mbedtls) (in ESP-IDF) | HTTPS and signature checks | Apache-2.0 |
| [cJSON](https://github.com/DaveGamble/cJSON) (in ESP-IDF) | Reading the server's replies | MIT |
| [newlib](https://sourceware.org/newlib/) (in ESP-IDF) | The C library | BSD-style and similar permissive licences |
| [Arduino core for ESP32](https://github.com/espressif/arduino-esp32) | Needed by the panel driver | LGPL-2.1-or-later |
| [ESP32-HUB75-MatrixPanel-DMA](https://github.com/mrfaptastic/ESP32-HUB75-MatrixPanel-DMA) 3.0.10 | Driving the LED panel | MIT |
| [libwebp](https://chromium.googlesource.com/webm/libwebp) (`lib/webp/libwebp`) | Decoding images | BSD-3-Clause, with a patent grant (`COPYING`, `PATENTS`) |
| [QR Code generator](https://www.nayuki.io/page/qr-code-generator-library) (`lib/qrcodegen`) | The guest WiFi code | MIT |

## The LGPL part

The Arduino core is under the GNU Lesser General Public License. It is linked into the image, so anyone who receives
an image is entitled to change that library and build the firmware again with their version. Everything needed is in
this repository: the complete source of the firmware, the exact versions it is built against (`platformio.ini`,
`dependencies.lock`), and the build steps (`README.md`). The source for a release is the commit its tag points at.
