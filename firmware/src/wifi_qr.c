#include "wifi_qr.h"

#include <stdbool.h>
#include <string.h>

#include "qrcodegen.h"

#define MAX_VERSION 3

// Appends s to out, putting a backslash before the characters that mean
// something in the WiFi format. Returns the new length, or -1 if it's full.
static int append_escaped(char *out, size_t size, int at, const char *s) {
  for (; *s; s++) {
    if (strchr("\\;,:\"", *s) != NULL) {
      if ((size_t)at + 1 >= size) return -1;
      out[at++] = '\\';
    }
    if ((size_t)at + 1 >= size) return -1;
    out[at++] = *s;
  }
  out[at] = '\0';
  return at;
}

static int append(char *out, size_t size, int at, const char *s) {
  size_t n = strlen(s);
  if (at < 0 || (size_t)at + n >= size) return -1;
  memcpy(out + at, s, n + 1);
  return at + (int)n;
}

int wifi_qr_text(const char *ssid, const char *password, char *out, size_t size) {
  int at = 0;
  if (size == 0) return -1;
  out[0] = '\0';
  bool open = password[0] == '\0';
  at = append(out, size, at, open ? "WIFI:T:nopass;S:" : "WIFI:T:WPA;S:");
  if (at >= 0) at = append_escaped(out, size, at, ssid);
  if (at >= 0 && !open) {
    at = append(out, size, at, ";P:");
    if (at >= 0) at = append_escaped(out, size, at, password);
  }
  if (at >= 0) at = append(out, size, at, ";;");
  return at;
}

int wifi_qr_encode(const char *ssid, const char *password,
                   uint8_t modules[WIFI_QR_MAX_SIZE * WIFI_QR_MAX_SIZE]) {
  char text[WIFI_QR_MAX_TEXT];
  uint8_t code[qrcodegen_BUFFER_LEN_FOR_VERSION(MAX_VERSION)];
  uint8_t temp[qrcodegen_BUFFER_LEN_FOR_VERSION(MAX_VERSION)];
  int size = 0;
  // The lowest error correction holds the most; the encoder raises it by
  // itself when the text leaves room.
  if (wifi_qr_text(ssid, password, text, sizeof(text)) > 0 &&
      qrcodegen_encodeText(text, temp, code, qrcodegen_Ecc_LOW, 1, MAX_VERSION,
                           qrcodegen_Mask_AUTO, true)) {
    size = qrcodegen_getSize(code);
    for (int y = 0; y < size; y++) {
      for (int x = 0; x < size; x++) {
        modules[y * size + x] = qrcodegen_getModule(code, x, y) ? 1 : 0;
      }
    }
  }
  // Working copies of the network's details are not left on the stack.
  memset(text, 0, sizeof(text));
  memset(code, 0, sizeof(code));
  memset(temp, 0, sizeof(temp));
  return size;
}
