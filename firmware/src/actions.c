#include "actions.h"

#include <cJSON.h>
#include <esp_log.h>
#include <esp_netif.h>
#include <esp_wifi.h>
#include <freertos/FreeRTOS.h>
#include <freertos/queue.h>
#include <freertos/task.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "buttons.h"
#include "card.h"
#include "display.h"
#include "gfx.h"
#include "remote.h"
#include "ota.h"
#include "version.h"
#include "wifi_page.h"

static const char *TAG = "actions";

#define TASK_STACK 8192  // TLS, when a press goes to the server
#define TASK_PRIO 1
#define TASK_CORE 0      // with the other network work, away from the graphics

#define POST_TIMEOUT_MS 4000
#define POST_ATTEMPTS 2
#define REPLY_MAX_LEN 512

#define LABEL_MS 1500
#define WIFI_MS 30000
#define WIFI_PAGE_MS 5000
#define STATUS_PAGE_MS 3000
#define TIMER_DONE_MS 10000
#define TIMER_DEFAULT_MIN 5
#define TIMER_MAX_MIN 180

static const struct device_config *s_cfg;
static QueueHandle_t s_queue;
static struct remote_session *s_session;
static void (*s_on_skip)(void);

// The DOWN button's actions. Written by the events task, read by ours.
static portMUX_TYPE s_lock = portMUX_INITIALIZER_UNLOCKED;
static struct button_config s_buttons;

static volatile bool s_screen_off;
static volatile bool s_wake_pending;
static volatile int s_guest_note;  // 1: a code was just saved, 2: removed
static volatile bool s_buttons_note;  // new button settings just arrived

// --- what the overlays draw. Filled in by our task before the overlay is
// shown, and only read by the graphics task after that.

#define PAGES_MAX 6

static struct card s_pages[PAGES_MAX];
static int s_page_count;
static uint32_t s_page_ms;
static uint32_t s_pages_total_ms;

// The guest WiFi page, when the network fits a QR code. Filled by our task
// before the page is shown and wiped once it has gone.
static struct wifi_page s_wifi_page;
static volatile bool s_wifi_page_used;

static void draw_wifi(uint8_t *rgb, uint32_t ms) {
  wifi_page_draw(rgb, &s_wifi_page, ms);
}

static TickType_t s_timer_end;  // 0: no timer running
static uint32_t s_timer_total_ms;
static volatile bool s_timer_on;

static void draw_pages(uint8_t *rgb, uint32_t ms) {
  int count = s_page_count;
  if (count <= 0) return;
  int i = (int)((ms / s_page_ms) % count);
  // One card counts down its own time; several show which page is up.
  card_draw(rgb, &s_pages[i], ms, s_pages_total_ms, i, count);
}

static void set_page(int i, enum card_icon icon, const char *title, const char *text,
                     bool wrap_words) {
  s_pages[i].icon = icon;
  snprintf(s_pages[i].title, sizeof(s_pages[i].title), "%s", title ? title : "");
  snprintf(s_pages[i].text, sizeof(s_pages[i].text), "%s", text ? text : "");
  s_pages[i].wrap_words = wrap_words;
  s_pages[i].level = -1;
}

// Shows the pages set, each for page_ms, for total_ms altogether. They
// arrive through the transition set for images.
static void show_pages(int count, uint32_t page_ms, uint32_t total_ms) {
  s_page_count = count;
  s_page_ms = page_ms;
  s_pages_total_ms = total_ms;
  gfx_overlay_show_fx(draw_pages, total_ms);
}

// Takes the pages down so the graphics task isn't reading them while they
// are changed. Call before set_page.
static void clear_pages(void) {
  gfx_overlay_clear(draw_pages);
  vTaskDelay(pdMS_TO_TICKS(60));
}

// One card for a moment: what a press did, or a notice. level 0 to 100
// adds a meter; -1 for none.
static void notice(enum card_icon icon, const char *title, const char *text, int level,
                   uint32_t ms) {
  clear_pages();
  set_page(0, icon, title, text, true);
  s_pages[0].level = level;
  show_pages(1, ms ? ms : LABEL_MS, ms ? ms : LABEL_MS);
}

// --- timer

static void draw_timer(uint8_t *rgb, uint32_t ms) {
  TickType_t now = xTaskGetTickCount();
  int32_t left = (int32_t)(s_timer_end - now);
  if (left > 0) {
    card_draw_timer(rgb, (uint32_t)left * portTICK_PERIOD_MS, s_timer_total_ms, ms);
  } else {
    card_draw_time_up(rgb, (uint32_t)(-left) * portTICK_PERIOD_MS);
  }
}

static void timer_show(void) {
  TickType_t now = xTaskGetTickCount();
  int32_t left = (int32_t)(s_timer_end + pdMS_TO_TICKS(TIMER_DONE_MS) - now);
  if (left <= 0) {
    s_timer_on = false;
    return;
  }
  gfx_overlay_show_fx(draw_timer, left * portTICK_PERIOD_MS);
}

static void timer_toggle(int minutes) {
  if (s_timer_on) {
    s_timer_on = false;
    gfx_overlay_clear(draw_timer);
    notice(CARD_TIMER, "TIMER", "cancelled", -1, 0);
    return;
  }
  if (minutes < 1 || minutes > TIMER_MAX_MIN) minutes = TIMER_DEFAULT_MIN;
  s_timer_total_ms = (uint32_t)minutes * 60000;
  s_timer_end = xTaskGetTickCount() + pdMS_TO_TICKS(s_timer_total_ms);
  s_timer_on = true;
  timer_show();
}

// --- status headers and the screen

static void report_status(void) {
  static struct guest_wifi guest;  // only our task and the events task, in turn
  config_load_guest(&guest);
  remote_set_status(s_screen_off ? "off" : "on",
                    guest.ssid[0] ? (guest.id[0] ? guest.id : "usb") : "none");
  memset(&guest, 0, sizeof(guest));
}

static void set_screen(bool off) {
  s_screen_off = off;
  display_set_blank(off);
  report_status();
}

// --- the guest WiFi code

static void show_wifi(void) {
  static struct guest_wifi guest;
  if (config_load_guest(&guest) || guest.ssid[0] == '\0') {
    notice(CARD_WIFI, "WIFI", "no code set", -1, 2500);
    return;
  }
  // A code to scan, if the name and password are short enough to fit one
  // on the panel; otherwise they are spelt out, a page at a time.
  gfx_overlay_clear(draw_wifi);  // the graphics task must not read half a change
  vTaskDelay(pdMS_TO_TICKS(60));
  s_wifi_page.size = wifi_qr_encode(guest.ssid, guest.password, s_wifi_page.modules);
  if (s_wifi_page.size > 0) {
    snprintf(s_wifi_page.name, sizeof(s_wifi_page.name), "%s",
             guest.name[0] ? guest.name : "Guest WiFi");
    s_wifi_page.total_ms = WIFI_MS;
    s_wifi_page_used = true;
    memset(&guest, 0, sizeof(guest));
    gfx_overlay_show_fx(draw_wifi, WIFI_MS);
    return;
  }

  // Spelt out: the name, then the password, twenty characters to a page.
  clear_pages();
  int n = 0;
  const struct {
    const char *what, *value;
  } parts[] = {{"WIFI", guest.ssid}, {"PASS", guest.password}};
  for (int k = 0; k < 2; k++) {
    int len = (int)strlen(parts[k].value);
    int count = (len + CARD_TEXT_MAX - 1) / CARD_TEXT_MAX;
    if (k == 1 && len == 0) {
      set_page(n++, CARD_WIFI, "PASSWORD", "none: open network", true);
    }
    for (int i = 0; i < count && n < PAGES_MAX; i++) {
      char title[16], part[CARD_TEXT_MAX + 1];
      if (count > 1) {
        snprintf(title, sizeof(title), "%s %d/%d", parts[k].what, i + 1, count);
      } else {
        snprintf(title, sizeof(title), "%s", k == 0 ? "WIFI" : "PASSWORD");
      }
      snprintf(part, sizeof(part), "%.*s", CARD_TEXT_MAX, parts[k].value + i * CARD_TEXT_MAX);
      set_page(n++, CARD_WIFI, title, part, false);
    }
  }
  // The password is copied into the pages; don't keep a second copy around.
  memset(&guest, 0, sizeof(guest));
  show_pages(n, WIFI_PAGE_MS, WIFI_MS);
}

// --- device status

static void show_status(void) {
  clear_pages();
  int n = 0;
  char text[48];

  esp_netif_ip_info_t ip;
  esp_netif_t *netif = esp_netif_get_handle_from_ifkey("WIFI_STA_DEF");
  wifi_ap_record_t ap;
  bool connected = esp_wifi_sta_get_ap_info(&ap) == ESP_OK;
  if (connected && netif != NULL && esp_netif_get_ip_info(netif, &ip) == ESP_OK) {
    // The address breaks in the middle: two numbers to a row.
    snprintf(text, sizeof(text), "%d.%d. %d.%d", esp_ip4_addr1_16(&ip.ip),
             esp_ip4_addr2_16(&ip.ip), esp_ip4_addr3_16(&ip.ip), esp_ip4_addr4_16(&ip.ip));
    set_page(n++, CARD_INFO, "ADDRESS", text, true);
    snprintf(text, sizeof(text), "%.10s %ddBm", (const char *)ap.ssid, ap.rssi);
    set_page(n++, CARD_WIFI, "WIFI", text, true);
  } else {
    set_page(n++, CARD_WARN, "WIFI", "not connected", true);
  }

  long since = remote_ms_since_ok();
  if (!config_is_paired(s_cfg)) {
    set_page(n++, CARD_INFO, "SERVER", "not paired", true);
  } else if (since >= 0 && since < 90000) {
    set_page(n++, CARD_OK, "SERVER", "paired, connected", true);
  } else {
    set_page(n++, CARD_WARN, "SERVER", since < 0 ? "no answer yet" : "not answering", true);
  }

  set_page(n++, CARD_INFO, "FIRMWARE", BYTEBOARD_VERSION, false);
  show_pages(n, STATUS_PAGE_MS, n * STATUS_PAGE_MS);
}

// --- presses the server acts on

// Reports a press to the server. note is "" for a press the server should
// act on, or what the device did by itself. Shows what the server answers.
static void post_press(const char *press, const char *note) {
  if (!config_is_paired(s_cfg)) return;
  static char url[CONFIG_SERVER_MAX_LEN + 64];
  snprintf(url, sizeof(url), "%s/api/device/button?press=%s%s%s", s_cfg->server,
           press, note[0] ? "&did=" : "", note);
  struct remote_request req = {
      .url = url,
      .cert_pem = s_cfg->cert,
      .token = s_cfg->token,
      .timeout_ms = POST_TIMEOUT_MS,
      .max_len = REPLY_MAX_LEN,
      .post = true,
  };
  struct remote_response resp = {0};
  int failed = 1;
  for (int i = 0; i < POST_ATTEMPTS && failed; i++) {
    failed = s_session ? remote_session_request(s_session, &req, &resp)
                       : remote_request(&req, &resp);
  }
  if (failed) {
    ESP_LOGW(TAG, "The server didn't answer the button press");
    if (!note[0]) notice(CARD_WARN, "SERVER", "not answering", -1, 2000);
    return;
  }
  if (resp.status == 200 && resp.body != NULL) {
    cJSON *root = cJSON_ParseWithLength((const char *)resp.body, resp.len);
    const cJSON *text = cJSON_GetObjectItemCaseSensitive(root, "text");
    const cJSON *title = cJSON_GetObjectItemCaseSensitive(root, "title");
    const cJSON *ms = cJSON_GetObjectItemCaseSensitive(root, "ms");
    if (cJSON_IsString(text) && text->valuestring[0]) {
      int show_ms = cJSON_IsNumber(ms) ? (int)ms->valuedouble : 0;
      if (show_ms < 0 || show_ms > 10000) show_ms = 0;
      const cJSON *icon = cJSON_GetObjectItemCaseSensitive(root, "icon");
      const cJSON *level = cJSON_GetObjectItemCaseSensitive(root, "level");
      int lv = cJSON_IsNumber(level) ? (int)level->valuedouble : -1;
      notice(card_icon_named(cJSON_IsString(icon) ? icon->valuestring : NULL),
             cJSON_IsString(title) ? title->valuestring : "", text->valuestring,
             lv < 0 || lv > 100 ? -1 : lv, (uint32_t)show_ms);
    }
    cJSON_Delete(root);
  } else if (resp.status == 401) {
    if (!note[0]) notice(CARD_WARN, "SERVER", "pair again", -1, 2000);
  } else if (resp.status != 200 && resp.status != 204 && resp.status != 429) {
    ESP_LOGW(TAG, "Button press: unexpected HTTP status %d", resp.status);
  }
  free(resp.body);
}

static void run(const char *press, const char *action, int minutes) {
  ESP_LOGI(TAG, "%s press: %s", press, action[0] ? action : "none");
  if (strcmp(action, "screen") == 0) {
    set_screen(true);
    post_press(press, "screen");
  } else if (strcmp(action, "wifi") == 0) {
    show_wifi();
  } else if (strcmp(action, "status") == 0) {
    show_status();
  } else if (strcmp(action, "timer") == 0) {
    timer_toggle(minutes);
  } else if (action[0] != '\0' && strcmp(action, "none") != 0) {
    post_press(press, "");
  }
}

static void handle(enum button_event e) {
  if (ota_busy()) return;  // the update owns the panel until the restart
  // With the panel off, a press only brings it back.
  if (s_screen_off) {
    ESP_LOGI(TAG, "Press: panel back on");
    set_screen(false);
    post_press(e == BUTTON_UP ? "up" : e == BUTTON_DOWN_SHORT ? "short" : "long", "wake");
    return;
  }
  if (e == BUTTON_UP) {
    ESP_LOGI(TAG, "Up: next image");
    if (config_is_paired(s_cfg)) {
      post_press("up", "");
    } else if (s_on_skip != NULL) {
      s_on_skip();
    }
    return;
  }
  struct button_config b;
  portENTER_CRITICAL(&s_lock);
  b = s_buttons;
  portEXIT_CRITICAL(&s_lock);
  if (e == BUTTON_DOWN_SHORT) {
    run("short", b.short_press, b.short_minutes);
  } else {
    run("long", b.long_press, b.long_minutes);
  }
}

static void actions_task(void *arg) {
  for (;;) {
    int e;
    if (xQueueReceive(s_queue, &e, pdMS_TO_TICKS(250)) == pdTRUE) {
      handle((enum button_event)e);
    }
    int note = s_guest_note;
    if (note) {
      s_guest_note = 0;
      notice(CARD_OK, "WIFI", note == 1 ? "code saved" : "code removed", -1, 2500);
    }
    if (s_buttons_note) {
      s_buttons_note = false;
      notice(CARD_OK, "BUTTON", "settings saved", -1, 2000);
    }
    // The code on the WiFi page holds the password: wipe it once the page
    // has gone.
    if (s_wifi_page_used && gfx_overlay_current() != draw_wifi) {
      s_wifi_page_used = false;
      memset(&s_wifi_page, 0, sizeof(s_wifi_page));
    }
    if (s_wake_pending) {
      s_wake_pending = false;
      if (s_screen_off) {
        ESP_LOGI(TAG, "The dashboard turned the panel back on");
        set_screen(false);
      }
    }
    // The timer owns the panel while it runs: put it back after any other
    // overlay (a label, the WiFi code) has finished.
    if (s_timer_on && gfx_overlay_current() == NULL) {
      timer_show();
    }
  }
}

void actions_set_buttons(const struct button_config *buttons) {
  portENTER_CRITICAL(&s_lock);
  bool same = memcmp(&s_buttons, buttons, sizeof(s_buttons)) == 0;
  s_buttons = *buttons;
  portEXIT_CRITICAL(&s_lock);
  if (same) return;
  ESP_LOGI(TAG, "Button: short press %s, long press %s",
           buttons->short_press[0] ? buttons->short_press : "none",
           buttons->long_press[0] ? buttons->long_press : "none");
  if (config_save_buttons(buttons)) {
    ESP_LOGE(TAG, "Could not save the button actions");
  } else {
    s_buttons_note = true;  // shown by the actions task
  }
  // Once neither press shows the guest WiFi code there is no reason to keep
  // it: taking the action away removes the code from the device.
  if (strcmp(buttons->short_press, "wifi") != 0 &&
      strcmp(buttons->long_press, "wifi") != 0) {
    static struct guest_wifi guest;  // only the events task comes here
    bool stored = config_load_guest(&guest) == 0 && guest.ssid[0] != '\0';
    memset(&guest, 0, sizeof(guest));
    if (stored) {
      if (config_save_guest(&guest)) {
        ESP_LOGE(TAG, "Could not remove the guest WiFi code");
      } else {
        ESP_LOGI(TAG, "Guest WiFi code removed: no button shows it any more");
        gfx_overlay_clear(draw_wifi);
        actions_guest_changed(false);
      }
    }
  }
}

void actions_wake(void) { s_wake_pending = true; }

void actions_guest_changed(bool stored) {
  // Tell the server straight away; our task says so on the panel.
  static struct guest_wifi guest;
  config_load_guest(&guest);
  remote_set_status(s_screen_off ? "off" : "on",
                    guest.ssid[0] ? (guest.id[0] ? guest.id : "usb") : "none");
  memset(&guest, 0, sizeof(guest));
  s_guest_note = stored ? 1 : 2;
}

void actions_on_skip(void (*fn)(void)) { s_on_skip = fn; }

void actions_start(const struct device_config *cfg) {
  s_cfg = cfg;
  struct button_config b;
  memset(&b, 0, sizeof(b));  // also the padding: the copies are compared whole
  config_load_buttons(&b);
  s_buttons = b;
  report_status();

  s_session = remote_session_new();
  s_queue = xQueueCreate(4, sizeof(int));
  if (s_queue == NULL || buttons_start(s_queue)) {
    ESP_LOGE(TAG, "Buttons are unavailable");
    return;
  }
  if (xTaskCreatePinnedToCore(actions_task, "actions", TASK_STACK, NULL,
                              TASK_PRIO, NULL, TASK_CORE) != pdPASS) {
    ESP_LOGE(TAG, "Could not start the actions task");
  }
}
