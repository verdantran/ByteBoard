// Modified by ByteBoard contributors, 2026: brightness fading; panel size constants; 1% is the dimmest visible level
// Modified by ByteBoard contributors, 2026: blanking the panel from a button
// Modified by ByteBoard contributors, 2026: draw the picture upside down on request
// Modified by ByteBoard contributors, 2026: display_is_dark; display_light_for; display_show_for

#pragma once

#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>

// Panel size in pixels.
#define DISPLAY_WIDTH 64
#define DISPLAY_HEIGHT 32

// Brightness levels are the HUB75 library's 0-255 scale. The library turns a
// level into how many pixel clocks each row is lit for, per colour bit; on
// this 64-wide panel (colour depth 7, latch blanking 4) levels 1-2 light
// nothing and 3-4 miss a bit, so 5 is the dimmest that shows every colour.
#define DISPLAY_MAX_BRIGHTNESS 100
#define DISPLAY_MIN_BRIGHTNESS 5
#define DISPLAY_DEFAULT_BRIGHTNESS 30

// How long a brightness change takes to fade in.
#define DISPLAY_FADE_MS 2000

#ifdef __cplusplus
extern "C" {
#endif

int display_initialize();

void display_shutdown();

void display_draw(const uint8_t *pix, int width, int height, int channels,
                  int ixR, int ixG, int ixB);

void display_clear();

// Fades the panel to pct percent (0-100) over DISPLAY_FADE_MS. 1-100 spread
// evenly from DISPLAY_MIN_BRIGHTNESS to DISPLAY_MAX_BRIGHTNESS; 0 turns the
// panel off. Safe to call from any task.
void display_set_brightness(int pct);

// How long turning the panel off or back on from a button takes to fade.
#define DISPLAY_BLANK_FADE_MS 400

// Turns the panel off (blank != 0) or back on, whatever brightness is asked
// for meanwhile: display_set_brightness still records the level, and it
// applies again once the panel is back on. Safe to call from any task.
void display_set_blank(int blank);

// Whether nothing can be seen on the panel: it is turned off from a button,
// or its brightness is 0. Safe to call from any task.
bool display_is_dark(void);

// Lights the panel for the next ms milliseconds whatever it is set to: on
// if it was turned off, and at least the default brightness. For what must
// be seen, like a firmware update. Afterwards the panel goes back to what
// was asked for. Safe to call from any task.
void display_light_for(uint32_t ms);

// The gentler kind, for what the user asked to see (the card after a button
// press, the start-up animation): for the next ms milliseconds a panel set
// to 0% shows at the dimmest level that lights it. A panel turned off from
// its button stays off. Meant to be called again with every frame drawn.
// Safe to call from any task.
void display_show_for(uint32_t ms);

// Draws every following frame turned half way round (upside down), or the
// usual way up again. Safe to call from any task.
void display_set_flip(int flip);
int display_get_flip();

#ifdef __cplusplus
}
#endif
