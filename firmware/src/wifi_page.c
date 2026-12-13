#include "wifi_page.h"

#include <stdbool.h>
#include <string.h>

#include "display.h"
#include "font.h"

// The code sits on a white tile filling the left half; the right half is
// 30 dots wide, which is five characters.
#define TILE 32
#define SIDE_X 34
#define SIDE_W (DISPLAY_WIDTH - SIDE_X)
#define SIDE_COLS 5

#define ICON_W 13
#define ICON_H 8
#define ICON_Y 1
#define BAR_Y 30

#define WAVE_STEP_MS 320  // one arc of the symbol lights per step
#define SCROLL_MS 110     // a long name moves one dot in this time
#define SCROLL_GAP 14     // dots between the end of the name and its repeat

static void dot(uint8_t *rgb, int x, int y, uint8_t r, uint8_t g, uint8_t b) {
  if (x < 0 || y < 0 || x >= DISPLAY_WIDTH || y >= DISPLAY_HEIGHT) return;
  uint8_t *o = &rgb[(y * DISPLAY_WIDTH + x) * 3];
  o[0] = r;
  o[1] = g;
  o[2] = b;
}

// The WiFi symbol: a dot (0) and three arcs (1 to 3, innermost first).
static const char *const ICON[ICON_H] = {
    "...3333333...",
    ".33.......33.",
    "....22222....",
    "..22.....22..",
    ".....111.....",
    "....1...1....",
    ".............",
    "......0......",
};

static void draw_icon(uint8_t *rgb, uint32_t ms) {
  // The arcs light one after another, hold, then start again.
  int lit = (int)((ms / WAVE_STEP_MS) % 6);
  if (lit > 3) lit = 3;
  int x0 = SIDE_X + (SIDE_W - 1 - ICON_W) / 2;
  for (int y = 0; y < ICON_H; y++) {
    for (int x = 0; x < ICON_W; x++) {
      char c = ICON[y][x];
      if (c == '.') continue;
      if (c - '0' <= lit) {
        dot(rgb, x0 + x, ICON_Y + y, 255, 176, 32);
      } else {
        dot(rgb, x0 + x, ICON_Y + y, 70, 46, 6);  // waiting its turn
      }
    }
  }
}

static void draw_name(uint8_t *rgb, const char *ssid, uint32_t ms) {
  int n = (int)strlen(ssid);
  if (n <= SIDE_COLS) {
    int w = font_width(n, 1);
    font_draw(rgb, SIDE_X + (SIDE_W - 1 - w) / 2, 16, ssid, 1, 235, 235, 240);
  } else if (n <= SIDE_COLS * 2) {
    // Two rows, the second centred under the first.
    int rest = n - SIDE_COLS;
    font_draw_n(rgb, SIDE_X, 12, ssid, SIDE_COLS, 1, 235, 235, 240);
    font_draw(rgb, SIDE_X + (SIDE_W - 1 - font_width(rest, 1)) / 2, 20,
              ssid + SIDE_COLS, 1, 235, 235, 240);
  } else {
    // Too long for two rows: it scrolls past, over and over. The tile and
    // the gap beside it are drawn afterwards and cover what runs off.
    int span = n * FONT_ADVANCE + SCROLL_GAP;
    int shift = (int)((ms / SCROLL_MS) % (uint32_t)span);
    font_draw(rgb, SIDE_X - shift, 16, ssid, 1, 235, 235, 240);
    font_draw(rgb, SIDE_X - shift + span, 16, ssid, 1, 235, 235, 240);
  }
}

static void draw_bar(uint8_t *rgb, const struct wifi_page *p, uint32_t ms) {
  int full = SIDE_W - 1;
  int len = full;
  if (p->total_ms > 0) {
    uint32_t left = ms < p->total_ms ? p->total_ms - ms : 0;
    len = (int)(((uint64_t)left * full + p->total_ms - 1) / p->total_ms);
  }
  for (int x = 0; x < full; x++) {
    if (x < len) {
      dot(rgb, SIDE_X + x, BAR_Y, 150, 104, 18);
    } else {
      dot(rgb, SIDE_X + x, BAR_Y, 26, 18, 3);  // the track
    }
  }
}

static void draw_code(uint8_t *rgb, const struct wifi_page *p) {
  // The tile, with its corners taken off, and a dark gap beside it.
  for (int y = 0; y < TILE; y++) {
    for (int x = 0; x < SIDE_X; x++) {
      bool corner = (x == 0 || x == TILE - 1) && (y == 0 || y == TILE - 1);
      if (x < TILE && !corner) {
        dot(rgb, x, y, 235, 235, 240);
      } else {
        dot(rgb, x, y, 0, 0, 0);
      }
    }
  }
  // The largest code leaves one clear module at the top and left and two at
  // the bottom and right; smaller ones sit in the middle.
  int at = (TILE - p->size) / 2;
  for (int y = 0; y < p->size; y++) {
    for (int x = 0; x < p->size; x++) {
      if (p->modules[y * p->size + x]) dot(rgb, at + x, at + y, 0, 0, 0);
    }
  }
}

void wifi_page_draw(uint8_t *rgb, const struct wifi_page *p, uint32_t ms) {
  draw_name(rgb, p->ssid, ms);
  draw_code(rgb, p);
  draw_icon(rgb, ms);
  draw_bar(rgb, p, ms);
}
