#include "card.h"

#include <stdio.h>
#include <string.h>

#include "display.h"
#include "font.h"

#define BAND_H 11   // the band: rows 0 to 10
#define ICON 9      // symbols are 9 dots square
#define ICON_X 1
#define ICON_Y 1
#define TITLE_X 11
#define TITLE_Y 2
#define BODY_Y 13   // first of two rows of text
#define FOOT_Y 30

#define TEXT_R 235
#define TEXT_G 235
#define TEXT_B 240

struct rgb {
  uint8_t r, g, b;
};

// Each symbol: its name for the server, its colour, and its dots. '#' is
// lit; in the WiFi symbol the digits are the dot (0) and its three arcs.
static const struct {
  const char *name;
  struct rgb colour;
  const char *rows[ICON];
} ICONS[] = {
    [CARD_INFO] = {"info", {80, 200, 255},
                   {"..#####..", ".#######.", "####.####", "#########", "####.####",
                    "####.####", "####.####", ".#######.", "..#####.."}},
    [CARD_OK] = {"ok", {90, 225, 130},
                 {".........", "........#", ".......##", "......##.", "#....##..",
                  "##..##...", ".####....", "..##.....", "........."}},
    [CARD_WARN] = {"warn", {255, 110, 120},
                   {"....#....", "...###...", "...###...", "..##.##..", "..##.##..",
                    ".###.###.", ".#######.", "####.####", "#########"}},
    [CARD_WIFI] = {"wifi", {90, 165, 255},
                   {".........", ".3333333.", "3.......3", "..22222..", ".2.....2.",
                    "...111...", "..1...1..", ".........", "....0...."}},
    [CARD_PAUSE] = {"pause", {255, 176, 32},
                    {".........", ".###.###.", ".###.###.", ".###.###.", ".###.###.",
                     ".###.###.", ".###.###.", ".###.###.", "........."}},
    [CARD_PLAY] = {"play", {90, 225, 130},
                   {".##......", ".####....", ".######..", ".#######.", ".########",
                    ".#######.", ".######..", ".####....", ".##......"}},
    [CARD_BACK] = {"back", {255, 176, 32},
                   {".........", "##.....##", "##...####", "##.######", "#########",
                    "##.######", "##...####", "##.....##", "........."}},
    [CARD_LIST] = {"list", {185, 150, 255},
                   {".........", "#.######.", ".........", "#.######.", ".........",
                    "#.######.", ".........", "#.######.", "........."}},
    [CARD_SUN] = {"sun", {255, 210, 60},
                  {"....#....", ".#.....#.", "...###...", "..#####..", "#.#####.#",
                   "..#####..", "...###...", ".#.....#.", "....#...."}},
    [CARD_MOON] = {"moon", {150, 165, 255},
                   {"...####..", "..###....", ".###.....", ".###.....", ".###.....",
                    ".###.....", ".####...#", "..######.", "...####.."}},
    [CARD_TIMER] = {"timer", {255, 176, 32},
                    {"...###...", "....#....", "..#####..", ".#..#..#.", "#...#...#",
                     "#...##..#", "#.......#", ".#.....#.", "..#####.."}},
    [CARD_HEART] = {"heart", {255, 100, 150},
                    {".........", ".##...##.", "####.####", "#########", "#########",
                     ".#######.", "..#####..", "...###...", "....#...."}},
    [CARD_UPDATE] = {"update", {255, 200, 0},
                     {"....#....", "...###...", "..#####..", ".#######.", "#########",
                      "...###...", "...###...", "...###...", "...###..."}},
};

#define ICON_COUNT ((int)(sizeof(ICONS) / sizeof(ICONS[0])))

enum card_icon card_icon_named(const char *name) {
  if (name != NULL) {
    for (int i = 0; i < ICON_COUNT; i++) {
      if (strcmp(name, ICONS[i].name) == 0) return (enum card_icon)i;
    }
  }
  return CARD_INFO;
}

static void dot(uint8_t *rgb, int x, int y, struct rgb c) {
  if (x < 0 || y < 0 || x >= DISPLAY_WIDTH || y >= DISPLAY_HEIGHT) return;
  uint8_t *o = &rgb[(y * DISPLAY_WIDTH + x) * 3];
  o[0] = c.r;
  o[1] = c.g;
  o[2] = c.b;
}

// c at num/den of its brightness.
static struct rgb shade(struct rgb c, int num, int den) {
  return (struct rgb){(uint8_t)(c.r * num / den), (uint8_t)(c.g * num / den),
                      (uint8_t)(c.b * num / den)};
}

// c part of the way (0 to 255) towards white.
static struct rgb lift(struct rgb c, int amount) {
  return (struct rgb){(uint8_t)(c.r + (255 - c.r) * amount / 255),
                      (uint8_t)(c.g + (255 - c.g) * amount / 255),
                      (uint8_t)(c.b + (255 - c.b) * amount / 255)};
}

static void draw_icon(uint8_t *rgb, enum card_icon icon, uint32_t ms) {
  struct rgb colour = ICONS[icon].colour;
  // A glint crosses the symbol corner to corner every couple of seconds.
  // The WiFi symbol's arcs light one after another instead.
  int glint = (int)((ms / 60) % 36) - 2;
  int lit = (int)((ms / 320) % 6);
  if (lit > 3) lit = 3;
  for (int y = 0; y < ICON; y++) {
    for (int x = 0; x < ICON; x++) {
      char c = ICONS[icon].rows[y][x];
      if (c == '.') continue;
      struct rgb out = colour;
      if (c != '#') {
        if (c - '0' > lit) out = shade(colour, 1, 3);
      } else {
        int d = x + y - glint;
        if (d == 0) out = lift(colour, 200);
        else if (d == 1 || d == -1) out = lift(colour, 90);
      }
      dot(rgb, ICON_X + x, ICON_Y + y, out);
    }
  }
}

// Splits text into rows of at most CARD_COLS characters. Returns the row
// count; starts[i] and lens[i] describe row i.
static int layout(const char *text, bool wrap_words, int max_rows, int starts[],
                  int lens[]) {
  int n = (int)strlen(text), rows = 0, i = 0;
  while (i < n && rows < max_rows) {
    if (wrap_words) {
      while (text[i] == ' ') i++;
      if (i >= n) break;
    }
    int len = n - i < CARD_COLS ? n - i : CARD_COLS;
    if (wrap_words && i + len < n && text[i + len] != ' ') {
      int back = len;
      while (back > 0 && text[i + back - 1] != ' ') back--;
      if (back > 0) len = back;  // break after the last space that fits
    }
    starts[rows] = i;
    lens[rows] = len;
    if (wrap_words) {
      while (lens[rows] > 0 && text[i + lens[rows] - 1] == ' ') lens[rows]--;
    }
    rows++;
    i += len;
  }
  return rows;
}

// A bar from x0, w dots wide and h tall, with filled of its dots lit.
static void bar(uint8_t *rgb, int x0, int y0, int w, int h, int filled,
                struct rgb on, struct rgb off) {
  for (int y = 0; y < h; y++) {
    for (int x = 0; x < w; x++) {
      // A bar more than a dot tall has its corners taken off.
      if (h > 2 && (x == 0 || x == w - 1) && (y == 0 || y == h - 1)) continue;
      dot(rgb, x0 + x, y0 + y, x < filled ? on : off);
    }
  }
}

void card_draw(uint8_t *rgb, const struct card *c, uint32_t ms, uint32_t total_ms,
               int page, int pages) {
  enum card_icon icon = (int)c->icon >= 0 && (int)c->icon < ICON_COUNT ? c->icon : CARD_INFO;
  struct rgb colour = ICONS[icon].colour;

  // The band, with its top corners taken off.
  struct rgb band = shade(colour, 1, 7);
  for (int y = 0; y < BAND_H; y++) {
    for (int x = 0; x < DISPLAY_WIDTH; x++) {
      if (y == 0 && (x == 0 || x == DISPLAY_WIDTH - 1)) continue;
      dot(rgb, x, y, band);
    }
  }
  draw_icon(rgb, icon, ms);
  struct rgb title = lift(colour, 60);
  font_draw_n(rgb, TITLE_X, TITLE_Y, c->title, CARD_TITLE_MAX, 1, title.r, title.g, title.b);

  // The text: two rows, or one sitting in the middle, or one over a meter.
  bool meter = c->level >= 0;
  int starts[CARD_ROWS], lens[CARD_ROWS];
  int rows = layout(c->text, c->wrap_words, meter ? 1 : CARD_ROWS, starts, lens);
  int y = meter ? BODY_Y - 1 : rows == 1 && c->wrap_words ? BODY_Y + FONT_LINE / 2 : BODY_Y;
  for (int r = 0; r < rows; r++) {
    int w = font_width(lens[r], 1);
    font_draw_n(rgb, c->wrap_words ? (DISPLAY_WIDTH - w) / 2 : 2, y, c->text + starts[r],
                lens[r], 1, TEXT_R, TEXT_G, TEXT_B);
    y += FONT_LINE;
  }
  if (meter) {
    int level = c->level > 100 ? 100 : c->level;
    int w = DISPLAY_WIDTH - 12;
    bar(rgb, 6, 22, w, 4, (level * w + 50) / 100, colour, shade(colour, 1, 6));
  }

  // The foot.
  if (pages > 1) {
    int w = pages * 2 + (pages - 1) * 2;
    int x = (DISPLAY_WIDTH - w) / 2;
    for (int i = 0; i < pages; i++, x += 4) {
      struct rgb d = i == page ? colour : shade(colour, 1, 5);
      dot(rgb, x, FOOT_Y, d);
      dot(rgb, x + 1, FOOT_Y, d);
    }
  } else if (total_ms > 0) {
    int full = DISPLAY_WIDTH - 4;
    uint32_t left = ms < total_ms ? total_ms - ms : 0;
    int len = (int)(((uint64_t)left * full + total_ms - 1) / total_ms);
    bar(rgb, 2, FOOT_Y, full, 1, len, shade(colour, 3, 5), shade(colour, 1, 9));
  }
}

void card_draw_timer(uint8_t *rgb, uint32_t left_ms, uint32_t total_ms, uint32_t ms) {
  (void)ms;
  uint32_t left = (left_ms + 999) / 1000;
  // Amber while there is time; coral for the last ten seconds.
  struct rgb colour = left <= 10 ? ICONS[CARD_WARN].colour : ICONS[CARD_TIMER].colour;
  char text[8];
  // The colon blinks with the seconds.
  snprintf(text, sizeof(text), "%02u%c%02u", (unsigned)(left / 60) % 1000,
           left_ms % 1000 >= 500 || left_ms == 0 ? ':' : ' ', (unsigned)(left % 60));
  int w = font_width((int)strlen(text), 2);
  font_draw(rgb, (DISPLAY_WIDTH - w) / 2, 5, text, 2, TEXT_R, TEXT_G, TEXT_B);
  int full = DISPLAY_WIDTH - 8;
  int len = total_ms > 0 ? (int)(((uint64_t)left_ms * full + total_ms - 1) / total_ms) : 0;
  if (len > full) len = full;
  bar(rgb, 4, 24, full, 3, len, colour, shade(colour, 1, 7));
}

void card_draw_time_up(uint8_t *rgb, uint32_t ms) {
  // Breathes, about once a second, instead of flashing.
  int phase = (int)(ms % 1000);
  int tri = phase < 500 ? phase : 1000 - phase;  // 0 to 500 and back
  int level = 90 + tri * 165 / 500;              // 90 to 255
  struct rgb colour = shade(ICONS[CARD_WARN].colour, level, 255);
  const char *text = "TIME'S UP";
  int w = font_width((int)strlen(text), 1);
  struct rgb t = shade((struct rgb){TEXT_R, TEXT_G, TEXT_B}, level, 255);
  font_draw(rgb, (DISPLAY_WIDTH - w) / 2, 8, text, 1, t.r, t.g, t.b);
  bar(rgb, 4, 24, DISPLAY_WIDTH - 8, 3, DISPLAY_WIDTH - 8, colour, colour);
}
