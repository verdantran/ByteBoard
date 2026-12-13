// A small dot font for text the firmware draws itself (button feedback, the
// guest WiFi code, the timer). The glyphs come from tools/gen_font.py.

#pragma once

#include <stdint.h>

#define FONT_W 5
#define FONT_H 7
#define FONT_ADVANCE 6  // glyph plus one dot of space
#define FONT_LINE 8     // row height, with one dot between rows

#ifdef __cplusplus
extern "C" {
#endif

extern const uint8_t font_glyphs[95][FONT_H];

// Draws s onto a panel-sized RGB frame with its top-left corner at x, y.
// scale 2 doubles every dot. Characters outside printable ASCII show as "?".
// Dots that fall off the panel are skipped.
void font_draw(uint8_t *rgb, int x, int y, const char *s, int scale,
               uint8_t r, uint8_t g, uint8_t b);

// Like font_draw, for the first n characters of s only.
void font_draw_n(uint8_t *rgb, int x, int y, const char *s, int n, int scale,
                 uint8_t r, uint8_t g, uint8_t b);

// The width in dots of n characters at scale, without the trailing space.
int font_width(int n, int scale);

#ifdef __cplusplus
}
#endif
