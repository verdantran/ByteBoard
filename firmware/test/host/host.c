#include "host.h"

#include <stdarg.h>
#include <time.h>
#include <unistd.h>

#include "display.h"

static uint64_t now_us(void) {
  struct timespec t;
  clock_gettime(CLOCK_MONOTONIC, &t);
  return (uint64_t)t.tv_sec * 1000000 + t.tv_nsec / 1000;
}
TickType_t xTaskGetTickCount(void) {
  static uint64_t start;
  if (start == 0) start = now_us();  // first called before there are threads
  return (TickType_t)((now_us() - start) * HOST_SPEED / 1000);
}
void vTaskDelay(TickType_t ticks) { usleep(ticks * 1000 / HOST_SPEED); }
BaseType_t xTaskDelayUntil(TickType_t *last, TickType_t ticks) {
  *last += ticks;
  int32_t left = (int32_t)(*last - xTaskGetTickCount());
  if (left <= 0) return pdFALSE;
  vTaskDelay(left);
  return pdTRUE;
}
struct start { void (*fn)(void *); void *arg; };
static void *run(void *p) {
  struct start s = *(struct start *)p;
  free(p);
  s.fn(s.arg);
  return NULL;
}
BaseType_t xTaskCreatePinnedToCore(void (*fn)(void *), const char *name, int stack, void *arg,
                                   int prio, TaskHandle_t *task, int core) {
  struct start *s = malloc(sizeof(*s));
  *s = (struct start){fn, arg};
  pthread_t t;
  if (pthread_create(&t, NULL, run, s) != 0) return pdFALSE;
  pthread_detach(t);
  return pdPASS;
}
int xPortGetCoreID(void) { return 1; }
SemaphoreHandle_t xSemaphoreCreateMutex(void) {
  SemaphoreHandle_t m = malloc(sizeof(*m));
  pthread_mutex_init(m, NULL);
  return m;
}

void host_log(char level, const char *tag, const char *fmt, ...) {
  static int verbose = -1;
  if (verbose < 0) verbose = getenv("VERBOSE") != NULL;
  if (!verbose) return;
  va_list a;
  va_start(a, fmt);
  fprintf(stderr, "%c %s: ", level, tag);
  vfprintf(stderr, fmt, a);
  fputc('\n', stderr);
  va_end(a);
}
uint32_t esp_random(void) {
  static uint32_t x = 2463534242u;
  uint32_t v = __atomic_load_n(&x, __ATOMIC_RELAXED);
  v ^= v << 13; v ^= v >> 17; v ^= v << 5;
  __atomic_store_n(&x, v, __ATOMIC_RELAXED);
  return v;
}

size_t host_free = 2000 * 1024;
void *heap_caps_malloc(size_t len, int caps) { return len <= host_free ? malloc(len) : NULL; }
void *heap_caps_realloc(void *p, size_t len, int caps) { return len <= host_free ? realloc(p, len) : NULL; }
size_t heap_caps_get_free_size(int caps) { return host_free; }
size_t heap_caps_get_largest_free_block(int caps) { return host_free; }
size_t heap_caps_get_minimum_free_size(int caps) { return host_free; }
int esp_get_free_heap_size(void) { return (int)host_free; }

struct host_reply host_reply;
const char *esp_err_to_name(esp_err_t err) { return err == ESP_OK ? "ok" : "failed"; }
esp_err_t esp_crt_bundle_attach(void *conf) { return ESP_OK; }
esp_http_client_handle_t esp_http_client_init(const esp_http_client_config_t *config) {
  esp_http_client_handle_t h = malloc(sizeof(*h));
  *h = *config;
  return h;
}
esp_err_t esp_http_client_perform(esp_http_client_handle_t http) {
  esp_http_client_event_t e = {.user_data = http->user_data};
  char value[24];
  if (host_reply.says_length) {
    snprintf(value, sizeof(value), "%zu", host_reply.len);
    e.event_id = HTTP_EVENT_ON_HEADER;
    e.header_key = "content-length";
    e.header_value = value;
    http->event_handler(&e);
  }
  size_t end = host_reply.breaks ? host_reply.len / 2 : host_reply.len;
  for (size_t at = 0; at < end;) {
    size_t n = end - at < 1437 ? end - at : 1437;
    e.event_id = HTTP_EVENT_ON_DATA;
    e.data = (void *)(host_reply.body + at);
    e.data_len = (int)n;
    http->event_handler(&e);
    at += n;
  }
  return host_reply.breaks ? 1 : ESP_OK;
}
int esp_http_client_get_status_code(esp_http_client_handle_t http) { return 200; }
esp_err_t esp_http_client_cleanup(esp_http_client_handle_t http) { free(http); return ESP_OK; }
esp_err_t esp_tls_get_and_clear_last_error(void *h, int *code, int *flags) { return ESP_OK; }
esp_err_t esp_wifi_sta_get_ap_info(wifi_ap_record_t *ap) { return 1; }

// The panel: reads every byte it is given, so a frame that has been freed is noticed.
static volatile unsigned s_sum;
static int s_flip;
int display_initialize() { return 0; }
void display_shutdown() {}
void display_draw(const uint8_t *pix, int w, int h, int channels, int r, int g, int b) {
  unsigned sum = 0;
  for (int i = 0; i < w * h * channels; i++) sum += pix[i];
  s_sum = sum;
}
void display_show_for(uint32_t ms) {}
void display_set_flip(int flip) { s_flip = flip; }
int display_get_flip() { return s_flip; }
