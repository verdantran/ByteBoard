// Runs the firmware's real display and download code hard on a computer,
// built with AddressSanitizer: reading a picture that has been freed, freeing
// one twice or writing out of bounds ends the test at once with a report.
//
//   test/host/run.sh [seconds]

#include <unistd.h>
#include <webp/encode.h>
#include <webp/mux.h>

#include "effects.h"
#include "gfx.h"
#include "host.h"
#include "image.h"
#include "remote.h"

#define CHECK(what) do { if (!(what)) { fprintf(stderr, "FAILED at line %d: %s\n", __LINE__, #what); exit(1); } } while (0)

static int below(int n) { return (int)(esp_random() % (unsigned)n); }

// An animation of noise, so no two are the same.
static WebPData animation(int frames, int ms, int w, int h) {
  WebPAnimEncoderOptions o;
  CHECK(WebPAnimEncoderOptionsInit(&o));
  WebPAnimEncoder *enc = WebPAnimEncoderNew(w, h, &o);
  WebPConfig c;
  CHECK(WebPConfigInit(&c));
  c.lossless = 1;
  c.method = 0;
  c.quality = 0;
  uint32_t *px = malloc((size_t)w * h * 4);
  for (int f = 0; f < frames; f++) {
    for (int i = 0; i < w * h; i++) px[i] = 0xff000000u | (esp_random() & 0xffffff);
    WebPPicture p;
    CHECK(WebPPictureInit(&p));
    p.use_argb = 1;
    p.width = w;
    p.height = h;
    CHECK(WebPPictureImportBGRA(&p, (uint8_t *)px, w * 4));
    CHECK(WebPAnimEncoderAdd(enc, &p, f * ms, &c));
    WebPPictureFree(&p);
  }
  CHECK(WebPAnimEncoderAdd(enc, NULL, frames * ms, NULL));
  WebPData out;
  WebPDataInit(&out);
  CHECK(WebPAnimEncoderAssemble(enc, &out));
  WebPAnimEncoderDelete(enc);
  free(px);
  return out;
}

static void *copy(const void *p, size_t len) {
  void *c = malloc(len);
  memcpy(c, p, len);
  return c;
}

static void card(uint8_t *rgb, uint32_t ms) { memset(rgb, (int)ms, EFFECTS_FRAME_BYTES); }

static void wait_ready(void) {
  TickType_t start = xTaskGetTickCount();
  while (!gfx_ready_for_next(0)) {
    CHECK(xTaskGetTickCount() - start < 120000);  // the display has stopped
    vTaskDelay(20);
  }
}

// --- downloads

static int fetch(struct remote_session *s, const WebPData *w, bool says_length, bool breaks,
                 struct remote_response *r) {
  host_reply = (struct host_reply){w->bytes, w->size, says_length, breaks};
  struct remote_request req = {.url = "https://server/next", .token = "t", .cert_pem = "c"};
  return s != NULL ? remote_session_request(s, &req, r) : remote_request(&req, r);
}

static void test_downloads(void) {
  uint8_t *bytes = malloc(600 * 1024);
  for (int i = 0; i < 600 * 1024; i++) bytes[i] = (uint8_t)esp_random();
  struct remote_session *session = remote_session_new();
  struct remote_response r;
  const size_t sizes[] = {1, 100, 32 * 1024, 32 * 1024 + 1, 300000, 460000, 512 * 1024};
  for (int kept = 0; kept < 2; kept++) {
    struct remote_session *s = kept ? session : NULL;
    for (int says = 0; says < 2; says++) {
      for (size_t i = 0; i < sizeof(sizes) / sizeof(*sizes); i++) {
        WebPData w = {bytes, sizes[i]};
        host_free = 2000 * 1024;
        CHECK(fetch(s, &w, says, false, &r) == 0 && r.len == w.size && memcmp(r.body, bytes, w.size) == 0);
        free(r.body);
        CHECK(fetch(s, &w, says, true, &r) == 1 && r.body == NULL);  // drops half way
        if (sizes[i] <= 32 * 1024) continue;
        // Would fit, but leave less than the reserve.
        host_free = w.size + 100 * 1024;
        CHECK(fetch(s, &w, says, false, &r) == 1 && r.body == NULL);
        host_free = 0;
        CHECK(fetch(s, &w, says, false, &r) == 1 && r.body == NULL);
      }
      WebPData big = {bytes, 512 * 1024 + 1};
      host_free = 2000 * 1024;
      CHECK(fetch(s, &big, says, false, &r) == 1 && r.body == NULL);
      // And the next one is fine.
      WebPData w = {bytes, 460000};
      CHECK(fetch(s, &w, says, false, &r) == 0 && r.len == w.size);
      free(r.body);
    }
  }
  free(bytes);
  printf("downloads: ok\n");
}

// --- the display

#define KINDS 14
static WebPData s_clip[KINDS];

static void give(int kind, bool immediate) {
  WebPData *w = &s_clip[kind];
  size_t len = w->size;
  uint8_t *data = copy(w->bytes, len);
  if (below(12) == 0) len = 1 + below((int)len);                  // cut short
  if (below(12) == 0) data[below((int)len)] ^= (uint8_t)(1 + below(255));  // damaged
  gfx_give(data, len, immediate);
}

// Pictures in turn, each played through, as on an ordinary day.
static void test_turns(int n) {
  for (int i = 0; i < n; i++) {
    WebPData *w = &s_clip[below(KINDS)];
    gfx_give(copy(w->bytes, w->size), w->size, false);
    wait_ready();
    // Its transition is long over: only the one on the panel is left.
    CHECK(image_count() == 1);
    // The same again changes nothing.
    gfx_give(copy(w->bytes, w->size), w->size, false);
    CHECK(gfx_ready_for_next(0) && image_count() == 1);
  }
  printf("%d in turn: ok, one picture in memory after each\n", n);
}

// Everything at once: skips faster than transitions, cards over them, the
// picture turned over, settings changed.
static void test_chaos(int seconds) {
  int gave = 0, most = 0;
  TickType_t end = xTaskGetTickCount() + (TickType_t)seconds * 1000 * HOST_SPEED;
  while ((int32_t)(end - xTaskGetTickCount()) > 0) {
    switch (below(10)) {
      case 0: gfx_overlay_show(card, 1 + below(900)); break;
      case 1: gfx_overlay_show_fx(card, 1 + below(900)); break;
      case 2: gfx_overlay_clear(below(2) ? card : NULL); break;
      case 3: gfx_flip(below(2)); break;
      case 4: gfx_set_options(1 + below(3000), below(EFFECTS_TRANSITION_COUNT + 2) - 2, below(700)); break;
      case 5: gfx_set_badge(below(2)); break;
      default: give(below(KINDS), below(3) > 0); gave++; break;
    }
    int n = image_count();
    if (n > most) most = n;
    if (below(3)) vTaskDelay(below(below(4) ? 60 : 1500));
  }
  gfx_overlay_clear(NULL);
  gfx_set_options(60000, GFX_TRANSITION_RANDOM, 500);
  test_turns(3);  // and it still works
  // Waiting, playing and leaving, plus one being handed over.
  CHECK(most <= 4);
  printf("%d in a rush: ok, %d in memory at most\n", gave, most);
}

int main(int argc, char **argv) {
  setvbuf(stdout, NULL, _IOLBF, 0);
  xTaskGetTickCount();
  test_downloads();
  for (int i = 0; i < KINDS; i++) {
    int frames = i < 3 ? 1 : 2 + below(40);
    s_clip[i] = animation(frames, 10 + below(60), i == 5 ? 20 : 64, i == 6 ? 50 : 32);
  }
  CHECK(gfx_give(NULL, 0, true) == 1);
  CHECK(gfx_initialize() == 0);
  gfx_give(copy("not a picture", 13), 13, false);
  vTaskDelay(3000);  // until the first picture is up, it is always ready for the next
  wait_ready();
  test_turns(40);
  test_chaos(argc > 1 ? atoi(argv[1]) : 20);
  _exit(0);  // the display task never ends
}
