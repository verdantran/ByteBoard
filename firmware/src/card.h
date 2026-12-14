#pragma once

#include <stdbool.h>
#include <stdint.h>

// The firmware's own screens: what a button did, a notice, the status pages,
// the timer. Each is a card: a tinted band across the top with a small
// symbol and a title, one or two rows of text under it, and at the foot
// either a bar that runs down while the card is up or a dot for each page.
// The symbol decides the card's colour.

enum card_icon {
  CARD_INFO,
  CARD_OK,
  CARD_WARN,
  CARD_WIFI,
  CARD_PAUSE,
  CARD_PLAY,
  CARD_BACK,
  CARD_LIST,
  CARD_SUN,
  CARD_MOON,
  CARD_TIMER,
  CARD_HEART,
  CARD_UPDATE,
};

#define CARD_COLS 10       // characters in a row of text
#define CARD_ROWS 2        // rows of text under the band
#define CARD_TITLE_MAX 9   // characters that fit beside the symbol
#define CARD_TEXT_MAX (CARD_COLS * CARD_ROWS)

struct card {
  enum card_icon icon;
  char title[CARD_TITLE_MAX + 1];
  char text[CARD_TEXT_MAX + 1];
  bool wrap_words;  // break at spaces and centre; otherwise fill rows from the left
  int level;        // 0 to 100 draws a meter under one row of text; -1: none
};

// The symbol the server names in its answer to a button press ("pause",
// "sun"...). An unknown or missing name is CARD_INFO.
enum card_icon card_icon_named(const char *name);

// Draws a card onto a cleared panel-sized RGB frame, ms after it appeared.
// With pages > 1 the foot shows which page this is; otherwise, with
// total_ms > 0, a bar that runs down over total_ms.
void card_draw(uint8_t *rgb, const struct card *c, uint32_t ms, uint32_t total_ms,
               int page, int pages);

// The timer: the time left in large figures over a bar that empties.
void card_draw_timer(uint8_t *rgb, uint32_t left_ms, uint32_t total_ms, uint32_t ms);

// The timer when its time is up.
void card_draw_time_up(uint8_t *rgb, uint32_t ms);
