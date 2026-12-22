<!-- Modified by ByteBoard contributors, 2026: rewritten for the MatrixPortal S3 fork; pairing with a ByteBoard server; splash styles; pairing animation; now the firmware folder of the ByteBoard repository; power through USB-C -->
# Hardware Development Kit (ByteBoard fork)
[![Firmware](https://github.com/verdantran/ByteBoard/actions/workflows/firmware.yaml/badge.svg?branch=main)](https://github.com/verdantran/ByteBoard/actions/workflows/firmware.yaml)

> **This folder is an unofficial fork of [tidbyt/hdk](https://github.com/tidbyt/hdk)**
> for the Adafruit MatrixPortal S3. It is not affiliated with or endorsed by
> Tidbyt. Changes made in this fork are marked with a "Modified by ByteBoard
> contributors" notice at the top of each affected file.

Community firmware that shows animated WebP images, fetched from a URL, on a
64×32 LED matrix.

## Hardware
This fork targets the [Adafruit MatrixPortal S3][3] driving a 64×32 HUB75 LED
panel. It no longer supports Tidbyt devices: if you have a Tidbyt, use the
upstream [tidbyt/hdk](https://github.com/tidbyt/hdk) instead.

Power the board and the panel through the board's USB-C port, with the panel's
power lead on the board's screw terminals. Use a USB-C wall charger rated for
3 A at 5 V rather than a computer's USB port: a lit panel can draw more than a
computer's port provides, and the voltage drop can stop the board from being
recognised over USB. If that happens while flashing, unplug the panel's power
lead until you're done.

## Setup
This project uses PlatformIO to build, flash, and monitor the firmware.
To get started, you will need to download [PlatformIO Core][2] on your computer.

Additionally, this firmware is designed to work with [Pixlet][1]. Using
`pixlet serve`, you can serve a WebP on your local network. Take note of your
computer's IP address; you'll give the device this URL during setup below.
While we had pixlet in mind, you can point this firmware at any URL that hosts
a 64×32 WebP image.

## Getting Started
Test the display and download code on a computer, with no board (needs a C
compiler; the memory checker stops it at the first mistake):
```
test/host/run.sh
```

Flash the firmware (no WiFi details needed; the firmware contains no secrets):
```
pio run --environment adafruit_matrixportal_esp32s3 --target upload --upload-port /dev/ttyACM0
```
If the board stays in bootloader mode after flashing, press its RESET button.

Then set your WiFi network, password and image URL. They are stored on the
device and kept when you reflash, so this is only needed once:
```
~/.platformio/penv/bin/python tools/configure.py
```
The board is found automatically (pass `--port` if you have more than one).
The password is typed without being shown, and the device never prints it.
Use `--show` to see the current settings. You can also type `help` in a serial
monitor for the underlying commands.

### Pairing with a ByteBoard server
With a [ByteBoard server](../server), pair
the device instead of giving it an image URL. A paired device:
- talks to the server over HTTPS, trusting only that server's own certificate;
- identifies itself with its own token, which you can revoke from the dashboard;
- picks up brightness and playback changes, and skips or "show now" from the
  dashboard, within a second or two.

In the dashboard, open Settings → Devices, choose **Pair device**, then run:
```
~/.platformio/penv/bin/python tools/configure.py --server https://<server>:3443
```
It shows the fingerprint of the certificate the server presented. Check it
matches the one in the dashboard before you accept: that's what stops anything
else on your network from posing as the server. Then paste the token when
asked; it isn't shown. Use `--unpair` to go back to the image URL.

## Display behaviour
- From power-on until the first image arrives (or while the device isn't
  configured), an animated splash plays: plasma, greyscale plasma, ripples,
  starfield or fire, or a random one each start. A paired device takes the
  style from the server (Settings → Playback) and keeps it for its next start;
  you can also set it with `set splash <style>` in a serial monitor.
- Once the device knows how it's connected, a padlock surfaces through the
  splash. If the connection is secure (a paired server's pinned certificate,
  or a verified `https://` image URL) it snaps shut and turns green, with a
  green pulse; over plain `http://` it stays open and turns red. Then the first
  image comes in. Type `demo secure` or `demo insecure` in a serial monitor to
  see either again.
- The first start after pairing shows the pairing animation instead of the
  splash: hex digits churn across the panel while the device connects. Once
  the server has accepted the device's token over the pinned certificate, the
  digits settle, column by column, into that certificate's SHA-256
  fingerprint (the one you checked when pairing), then dissolve into a green
  padlock and "PAIRED" before the first image comes in. If the server can't be
  reached or rejects the token, the digits keep churning. Later starts show
  the usual splash. Type `demo pairing` in a serial monitor to see it again.
- Unpaired, the device downloads the image URL every 10 seconds. A different
  image replaces the current one only after the current one has played through
  at least once (so long animations aren't cut short), up to a limit of 60
  seconds. Identical downloads are ignored, so a repeating animation isn't
  restarted.
- Paired, it asks the server for the next app once the current one has shown
  for the server's "time per app" and played through at least once. The time
  per app, the 60-second limit and the transition are all set in the
  dashboard.
- Images change with a short transition, by default picked at random:
  crossfade, push left, slide up or dissolve.

## Orientation
The board's accelerometer (an LIS3DH) lets the display know which way up it
is. In the ByteBoard dashboard, under Settings → Devices → Options, a paired
device can be set to auto-rotate, or locked the usual way up or upside down.
With auto-rotate, turn the display over and the picture follows after about a
second; lying flat or on its side, it stays as it was. The buttons keep their
jobs whichever way up the picture is.

`accel` in a serial monitor prints the mode, which way up the picture is, and
a reading from the accelerometer.

## Buttons
The MatrixPortal S3 has three buttons beside its USB port.

- **RESET** restarts the board.
- **UP** skips to the next image.
- **DOWN** does whatever you assign to it, separately for a short press and
  for a long press (held for 0.6 seconds). You choose in the ByteBoard
  dashboard under Settings → Devices → Options; this needs a paired device.

Four of the things DOWN can do are handled by the board and work with no
network: turning the screen off and on, showing a guest WiFi code for 30
seconds, a countdown timer, and a status page (address, WiFi signal, server
connection, firmware version). The others (pause, back, show an app, switch
playlist, brightness, night mode, name of the current app) are carried out by
the server; if it can't be reached the panel says so.

Whatever a press does, the panel answers with a card: a symbol and a title on a
tinted band, a line or two of text, and a bar that runs down while the card is
up. Cards, the timer and the status pages arrive through the transition set
for images. When you save new button settings in the dashboard, the panel
shows a tick card to say they arrived.

While the screen is off, any button turns it back on, and so does restarting
the board. A scheduled brightness change does not.

The guest WiFi code is sent from the dashboard and stored only on the board,
in the same flash storage as its own WiFi settings. You can also set it over
USB in a serial monitor:
```
set guest_ssid Home-Guest
set guest_password the-guest-password
set guest_name Our WiFi
```
`guest_name` is optional: up to 10 characters to show beside the QR code
("Guest WiFi" if you leave it out).
`show` lists the network name but never the password. Anyone who can press the
button can scan or read the code off the panel, and the storage is not
encrypted, so use a guest network rather than your main WiFi password.

The code is shown as a QR code that a phone's camera reads as "join this
network", beside the short name you gave it. The network's real name and its
password are only inside the code. The panel is 32 dots tall, which limits
the code to 29 modules a side: the network name and password together can
be up to 35 characters. Longer ones are spelt out a page at a time instead.

When neither press of DOWN is set to show the WiFi code, the board deletes
the stored code.

The QR codes are made with Project Nayuki's QR Code generator
(`lib/qrcodegen`, MIT License; the licence is at the top of each file).

The text on these pages is drawn with a small built-in font. To change a
letter, edit `tools/gen_font.py` and run it to rewrite `src/font.c`.

## Updates over the air
A paired device can take new firmware from its ByteBoard server, with no USB
cable. The server fetches releases from GitHub by itself; you can also
upload a `firmware.bin` in the dashboard under Settings → Devices.

- When the server holds a newer release than the device runs, the panel shows
  a yellow corner with an up arrow at its top right. It can be hidden for a
  day from the dashboard.
- Nothing installs by itself unless you turn on automatic updates in the
  dashboard (Settings → Devices → Firmware options); otherwise, installing is
  started from the dashboard. The panel shows a progress card, the board writes
  the image to its spare app partition, checks it against the SHA-256 the
  server gave and its signature, and restarts. The buttons do nothing meanwhile.
- A power cut during the download does no harm: the running firmware is not
  touched until the new image is complete and checked.
- After the restart the new firmware is on trial for 15 minutes. If it doesn't
  hear from the server within five, or crashes, the board goes back to the
  version before. So does turning it off or pressing RESET in that time; the
  update can then be installed again.

The first firmware with this has to be flashed over USB, because going back
after a bad update needs a bootloader built for it, and the bootloader is not
updated over the air.

**Versions.** A build takes its version from git: a commit tagged
`firmware-v1.2.3` reports `1.2.3`, a later one `1.2.3-4-gabc1234`, and with no
such tag it is the commit alone. Only numbered releases are compared, so a
device on a development build is never prompted. `BYTEBOARD_VERSION=1.2.3 pio
run` sets the version by hand. The image to upload is
`.pio/build/adafruit_matrixportal_esp32s3/firmware.bin`.

**Releases.** Pushing a tag like `firmware-v1.2.3` makes GitHub build that
version, sign it, and publish it as a release
(`.github/workflows/firmware-release.yaml`). ByteBoard servers find releases
by themselves and offer them to their devices.

**Signatures.** A release is signed with the project's release key; the
public half is `release_key.pub` and is built into every firmware. Release
firmware installs only an image with a good signature, so nothing but a
ByteBoard release can replace it over the air. Firmware you build yourself
checks a signature when there is one, and also accepts unsigned images from
the server it is paired with. To publish releases from a fork, make your own
key (`openssl ecparam -name prime256v1 -genkey -noout`), put its public half
in `release_key.pub` and in the server's `builtin/firmware_release_key.pub`,
and its private half in the repository secret `FIRMWARE_SIGNING_KEY`.

What a release image contains, and under which licences, is in
`THIRD_PARTY.md`.

## Brightness
If the image URL's response includes an `X-Brightness` header (a whole number
from 0 to 100), the display fades to that brightness over two seconds: a
percentage of the panel's safe maximum, where 0 turns it off. The ByteBoard API
sends it on every response, following its brightness, quiet-hours and routine
settings. Without the header, the brightness stays at its default.

## Monitoring Logs
To check the output of your running firmware, run the following:
```
pio device monitor
```

## Contributing
See [CONTRIBUTING](../docs/CONTRIBUTING.md), [SUPPORT](../docs/SUPPORT.md) and
[SECURITY](../docs/SECURITY.md).

[1]: https://github.com/tidbyt/pixlet
[2]: https://docs.platformio.org/en/latest/core/installation/index.html
[3]: https://www.adafruit.com/product/5778
