# ByteBoard

A 64×32 LED matrix display you build and run yourself: a server that renders apps for it, a dashboard to
control it, firmware for the board that drives the panel, and a printable enclosure.

![A ByteBoard on a shelf, showing the time in its printed case](docs/assets/byteboard.jpg)

| Folder | What it is |
|---|---|
| [`server/`](server) | The server and dashboard. A Go API that renders [pixlet](https://github.com/tronbyt/pixlet) apps (`.star` files) to WebP, and a Svelte dashboard for choosing what the matrix shows. Runs in Docker. |
| [`firmware/`](firmware) | Firmware for the [Adafruit MatrixPortal S3](https://www.adafruit.com/product/5778) driving a 64×32 HUB75 panel. A fork of [tidbyt/hdk](https://github.com/tidbyt/hdk). |
| [`enclosure/`](enclosure) | A one-piece case holding the panel and the board: [`byteboard_enclosure.stl`](enclosure/byteboard_enclosure.stl), ready to print, and the Python script that generates it. |

Each folder has its own readme with setup instructions. The usual order is:

1. Run the server ([`server/readme.md`](server/readme.md)).
2. Flash the firmware and point it at the server, or pair it from the dashboard's Settings page
   ([`firmware/README.md`](firmware/README.md)).
3. Print the enclosure: [`enclosure/byteboard_enclosure.stl`](enclosure/byteboard_enclosure.stl) is ready to slice.
   To change the case, `pip install numpy manifold3d`, edit `enclosure/enclosure.py` and run it.

## What you need

### Electronics

| Item | Qty | Notes |
|---|---|---|
| 64×32 RGB LED panel, 3 mm pitch (P3), HUB75 | 1 | 191.8 × 95.8 mm, about 15 mm deep, with four M3 threaded mounting posts on the back. The case is drawn from Adafruit's drawing for [product 2279](https://www.adafruit.com/product/2279); a generic panel should match it, but check the post positions (87 mm left and right of centre, 30 mm above and below). |
| [Adafruit MatrixPortal S3](https://www.adafruit.com/product/5778) | 1 | Plugs straight onto the panel's ribbon cable; no adapter needed. |
| 16-way HUB75 ribbon cable and the panel's power lead | 1 each | Usually included with the panel. The power lead goes to the board's two screw terminals. |
| USB-C cable | 1 | The plug's moulded body must be no bigger than about 12.5 × 7 mm to fit the cutout. |
| USB-C power supply, 5 V | 1 | A wall charger, not a computer's USB port. Everything is powered through the board's USB-C port. |

**Power.** The board passes USB-C power on to the panel through its screw terminals, and the case has a single
opening for that one cable. A panel showing a lot of bright white can draw several amps, so choose a supply
rated for 3 A at 5 V (a suggestion, not yet measured on a finished build). A computer's USB port provides much less: the panel may flicker,
or the board may not be recognised while the panel is lit, which matters when flashing the firmware.

### Fasteners

| Item | Qty | Notes |
|---|---|---|
| M3 × 20 mm screws, button head, hex socket | 4 | Hold the panel: pushed in from the back of the case into the panel's threaded posts. Head under 6.5 mm across. |
| M2.5 × 8 mm machine screws, button head, hex socket | 4 | Hold the board: through its mounting holes into the 12 mm printed posts. They cut their own thread in the 2.2 mm pilot holes, so drive them in gently the first time. |
| Wall screws and plugs | 2 | For the two keyhole slots, 80 mm apart. Head up to 7.5 mm across, shank up to 4 mm. |

No heat-set inserts, nuts or washers are needed.

### Printing and tools

| Item | Notes |
|---|---|
| 3D printer | Bed at least 200 × 105 mm; the case is 199.6 × 102.8 × 57.5 mm. |
| Filament | Roughly 150–200 g (an estimate; the case is 162 cm³ of plastic). PETG for the final case, as it copes better with heat and is less brittle around the screw posts; PLA is fine for test pieces. |
| Print settings | 0.4 mm nozzle, 0.2 mm layers, at least 4 walls, 15–20% infill, no supports, printed back-down. |
| 2 mm hex key | For the panel screws. Needs at least 30 mm of reach, as the heads sit in deep recesses. |
| 1.5 mm hex key | For the board screws. |
| Python with `numpy` and `manifold3d` | Only to change the case or make test pieces; the finished case is `enclosure/byteboard_enclosure.stl`. `python enclosure/enclosure.py --board` and `--test` make small pieces for checking the fit first. |

You also need somewhere to run the server: any computer that runs Docker, such as a Raspberry Pi.

## Built with AI

Most of ByteBoard was written with Claude, Anthropic's AI model. It's had security reviews and is in daily use,
but it hasn't had an independent audit, so do your own due diligence before relying on it;
[AI_DISCLOSURE.md](AI_DISCLOSURE.md) explains what was checked and what wasn't.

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
