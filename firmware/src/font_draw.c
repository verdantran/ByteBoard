// Drawing text with the dot font in font.c.

#include "display.h"
#include "font.h"

static void glyph(uint8_t *rgb, int x, int y, char c, int scale, uint8_t r,
                  uint8_t g, uint8_t b) {
  if (c < 32 || c > 126) c = '?';
  const uint8_t *rows = font_glyphs[c - 32];
  for (int gy = 0; gy < FONT_H; gy++) {
    for (int gx = 0; gx < FONT_W; gx++) {
      if (!(rows[gy] & (0x10 >> gx))) continue;
      for (int dy = 0; dy < scale; dy++) {
        for (int dx = 0; dx < scale; dx++) {
          int px = x + gx * scale + dx, py = y + gy * scale + dy;
          if (px < 0 || py < 0 || px >= DISPLAY_WIDTH || py >= DISPLAY_HEIGHT) {
            continue;
          }
          uint8_t *o = &rgb[(py * DISPLAY_WIDTH + px) * 3];
          o[0] = r;
          o[1] = g;
          o[2] = b;
        }
      }
    }
  }
}

void font_draw_n(uint8_t *rgb, int x, int y, const char *s, int n, int scale,
                 uint8_t r, uint8_t g, uint8_t b) {
  if (scale < 1) scale = 1;
  for (int i = 0; i < n && s[i] != '\0'; i++) {
    glyph(rgb, x + i * FONT_ADVANCE * scale, y, s[i], scale, r, g, b);
  }
}

void font_draw(uint8_t *rgb, int x, int y, const char *s, int scale,
               uint8_t r, uint8_t g, uint8_t b) {
  int n = 0;
  while (s[n] != '\0') n++;
  font_draw_n(rgb, x, y, s, n, scale, r, g, b);
}

int font_width(int n, int scale) {
  if (n <= 0) return 0;
  if (scale < 1) scale = 1;
  return (n * FONT_ADVANCE - 1) * scale;
}
