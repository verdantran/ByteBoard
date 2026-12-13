#pragma once

#include <stddef.h>
#include <stdint.h>

// A QR code a phone's camera reads as "join this WiFi network".
//
// The panel is 32 dots tall and a QR code needs one dot per module, so the
// largest that fits is version 3: 29 modules a side. At the lowest error
// correction that holds 53 bytes, which leaves about 35 characters for the
// network name and password together. Anything longer doesn't fit, and the
// caller shows the code as text instead.

#define WIFI_QR_MAX_SIZE 29   // modules a side (version 3)
#define WIFI_QR_MAX_TEXT 128  // room for the longest name and password, escaped

// Writes the text a WiFi QR code holds, e.g. "WIFI:T:WPA;S:Guests;P:secret;;"
// (an empty password means an open network). Returns its length, or -1 if
// out is too small.
int wifi_qr_text(const char *ssid, const char *password, char *out, size_t size);

// Encodes the network as a QR code. modules gets size*size bytes, row by
// row, 1 for a dark module. Returns the size (21, 25 or 29), or 0 if the
// name and password are too long for a code that fits the panel.
int wifi_qr_encode(const char *ssid, const char *password,
                   uint8_t modules[WIFI_QR_MAX_SIZE * WIFI_QR_MAX_SIZE]);
