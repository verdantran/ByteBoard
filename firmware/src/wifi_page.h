#pragma once

#include <stdint.h>

#include "wifi_qr.h"

// The guest WiFi page: a QR code to scan on the left; on the right a WiFi
// symbol, the network's name, and a bar that runs down while the page is up.

struct wifi_page {
  uint8_t modules[WIFI_QR_MAX_SIZE * WIFI_QR_MAX_SIZE];  // from wifi_qr_encode
  int size;           // modules a side
  char ssid[33];
  uint32_t total_ms;  // how long the page stays up
};

// Draws the page onto a cleared panel-sized RGB frame, ms after it appeared.
void wifi_page_draw(uint8_t *rgb, const struct wifi_page *p, uint32_t ms);
