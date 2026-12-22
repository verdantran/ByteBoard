#pragma once

#include <stdbool.h>

#include "config.h"

// Firmware updates over the air, from the paired server.
//
// The server says when a newer version is waiting (device.c); the panel then
// shows a prompt in its corner (gfx_set_badge). Nothing installs until
// someone asks for it in the dashboard. The image is downloaded over the
// paired connection into the spare app partition, checked against the
// SHA-256 the server gave and the release's signature, and the board
// restarts into it.
//
// A new version is on trial after that restart. It must hear from the server
// within OTA_TRIAL_MS, and then keep running until OTA_PROVE_MS after it
// started. If it doesn't, or restarts for any reason before then (a crash, or
// the power going), the board goes back to the version before.

#define OTA_TRIAL_MS (5 * 60 * 1000)
#define OTA_PROVE_MS (15 * 60 * 1000)  // time for most apps to have played

// Call once at start-up. If this is the first start of an updated firmware,
// starts its trial.
void ota_boot_check(void);

// The paired server accepted a request from this firmware. Call it each time:
// a version on trial is kept once it has also run for long enough.
void ota_confirm(void);

// True while an update is downloading or about to restart the board.
bool ota_busy(void);

// Starts installing the server's firmware in the background. sha256 is 64
// hex digits. sig is the release key's signature of the image in base64, or
// NULL or "" if it has none: a signature that is there must be good, and a
// release build (BYTEBOARD_SIGNED_ONLY) installs nothing without one. Does
// nothing if an install is already running.
void ota_start(const struct device_config *cfg, const char *version, int size,
               const char *sha256, const char *sig);
