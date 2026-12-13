# ByteBoard

A 64×32 LED matrix display you build and run yourself: a server that renders apps for it, a dashboard to
control it, firmware for the board that drives the panel, and a printable enclosure.

| Folder | What it is |
|---|---|
| [`server/`](server) | The server and dashboard. A Go API that renders [pixlet](https://github.com/tronbyt/pixlet) apps (`.star` files) to WebP, and a Svelte dashboard for choosing what the matrix shows. Runs in Docker. |
| [`firmware/`](firmware) | Firmware for the [Adafruit MatrixPortal S3](https://www.adafruit.com/product/5778) driving a 64×32 HUB75 panel. A fork of [tidbyt/hdk](https://github.com/tidbyt/hdk). |
| [`enclosure/`](enclosure) | A Python script that generates the STL for a one-piece case holding the panel and the board. |

Each folder has its own readme with setup instructions. The usual order is:

1. Run the server ([`server/readme.md`](server/readme.md)).
2. Flash the firmware and point it at the server, or pair it from the dashboard's Settings page
   ([`firmware/README.md`](firmware/README.md)).
3. Print the enclosure: `pip install numpy manifold3d`, then `python enclosure/enclosure.py`.

## Licence

ByteBoard is licensed under the [Apache License 2.0](LICENSE).

- The firmware is a fork of [tidbyt/hdk](https://github.com/tidbyt/hdk), also Apache 2.0. Files changed from the
  original carry a "Modified by ByteBoard contributors" notice. It includes libwebp under its own BSD-style
  licence (`firmware/lib/webp/libwebp/COPYING` and `PATENTS`).
- The server's Docker image bundles other software under its own licences; see "Third-party software" in
  [`server/readme.md`](server/readme.md).

ByteBoard is an independent project. It is not made by, affiliated with or endorsed by Tidbyt. "Tidbyt" and
"pixlet" are used here only to describe compatibility and where code comes from.

## Contributing

See [`docs/CONTRIBUTING.md`](docs/CONTRIBUTING.md), [`docs/SUPPORT.md`](docs/SUPPORT.md) and, for security
problems, [`docs/SECURITY.md`](docs/SECURITY.md).

This repository combines two earlier ones, `verdantran/ByteBoardAPI` (now `server/`) and
`verdantran/byteboard-hdk` (now `firmware/`), with their histories.
