// A paired device: talks to the server's device endpoints over HTTPS,
// trusting only the certificate set at pairing.
//
// Two tasks:
//  - events: keeps one request open to /api/device/events. The server
//    answers when anything changes (brightness, playback settings, a skip or
//    show in the dashboard) or after ~25 s with nothing new.
//  - fetch (the caller of device_run): asks /api/device/next for an image
//    whenever the one on the panel has had its turn, or at once when the
//    server says so.
//
// The state from the events channel also carries what this device's
// assignable button does, a request to turn the panel back on, and word that
// a guest WiFi code is waiting to be collected (/api/device/wifi-code), and
// which way up to draw the picture (orientation.h), and word of a firmware
// update (ota.h): whether to show the prompt, and when to install it.

#include "device.h"

#include <cJSON.h>
#include <esp_random.h>
#include <esp_heap_caps.h>
#include <esp_log.h>
#include <freertos/FreeRTOS.h>
#include <freertos/event_groups.h>
#include <freertos/task.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "actions.h"
#include "display.h"
#include "orientation.h"
#include "ota.h"
#include "effects.h"
#include "gfx.h"
#include "remote.h"

static const char *TAG = "device";

#define EVENTS_TIMEOUT_MS 40000   // the server holds a request up to 25 s
#define EVENTS_MAX_LEN 4096
#define EVENTS_TASK_STACK 8192
// Network work (TLS handshakes especially) stays on core 0, below the
// graphics task, so it never steals time from animations on core 1.
#define EVENTS_TASK_PRIO 1
#define EVENTS_TASK_CORE 0
#define RETRY_MIN_MS 2000
#define RETRY_MAX_MS 60000
#define REJECTED_RETRY_MS 60000   // token revoked or wrong: try now and then
#define READY_CHECK_MS 250

#define DEFAULT_DWELL_MS 10000

#define BIT_ADVANCE BIT0
#define BIT_FIRST_STATE BIT1  // the first events attempt has finished
#define FIRST_STATE_WAIT_MS 20000

static const struct device_config *s_cfg;
static EventGroupHandle_t s_events;
static char s_url_events[CONFIG_SERVER_MAX_LEN + 64];
static char s_url_next[CONFIG_SERVER_MAX_LEN + 32];

// True from the first start after pairing until the server accepts this
// device's token. The pairing animation is on the panel meanwhile.
static volatile bool s_fresh;

// The first response from the server proves TLS against the pinned
// certificate worked: close the padlock on the splash. A freshly paired
// device waits for more than that: see accepted().
static void secured(void) {
  if (!s_fresh) gfx_set_lock(EFFECTS_LOCK_SECURE);
}

// The server answered a request made with this device's token, so the
// pairing works end to end. On a freshly paired device this is what lets the
// pairing animation finish, and it's remembered so later starts show the
// usual splash.
static void accepted(void) {
  gfx_set_lock(EFFECTS_LOCK_SECURE);
  ota_confirm();
  if (!s_fresh) return;
  s_fresh = false;
  ESP_LOGI(TAG, "The server accepted this device: paired");
  if (config_confirm_pairing()) {
    ESP_LOGE(TAG, "Could not record that pairing succeeded");
  }
}

// The splash style the server last asked for ("" until it says).
static char s_splash[CONFIG_SPLASH_MAX_LEN + 1];

// Saves a new splash style from the server and, unless this is the first
// state after boot (when the splash has only just played), previews it.
static void apply_splash(const char *name, bool preview) {
  if (name == NULL || strcmp(name, s_splash) == 0) return;
  bool is_random = strcmp(name, "random") == 0;
  int kind = is_random ? (int)(esp_random() % EFFECTS_SPLASH_COUNT)
                       : effects_splash_from_name(name);
  if (kind < 0) {
    ESP_LOGW(TAG, "Unknown splash '%s'", name);
    return;
  }
  bool stored = strcmp(name, s_cfg->splash) == 0;
  snprintf(s_splash, sizeof(s_splash), "%s", name);
  if (stored && !preview) return;  // already what this boot showed
  if (config_save_splash(name)) {
    ESP_LOGE(TAG, "Could not save the splash style");
  }
  ESP_LOGI(TAG, "Splash style: %s", name);
  gfx_set_splash(kind);
  if (preview) gfx_demo_lock(EFFECTS_LOCK_SECURE);
}

// Set from the events task, read by the fetch loop.
static volatile int s_dwell_ms = DEFAULT_DWELL_MS;
// The server's "idleWhenDark": stop asking for images while the panel
// shows nothing (turned off, or brightness 0).
static volatile bool s_idle_when_dark = false;

// The last "wake" counter seen; a change means turn the panel back on.
static double s_wake;
static bool s_have_wake;
static double s_install;
static bool s_have_install;

static void json_action(const cJSON *buttons, const char *key, char *out,
                        size_t size, int *minutes) {
  out[0] = '\0';
  *minutes = 0;
  const cJSON *b = cJSON_GetObjectItemCaseSensitive(buttons, key);
  if (!cJSON_IsObject(b)) return;
  const cJSON *a = cJSON_GetObjectItemCaseSensitive(b, "action");
  if (cJSON_IsString(a) && strcmp(a->valuestring, "none") != 0) {
    snprintf(out, size, "%s", a->valuestring);
  }
  const cJSON *m = cJSON_GetObjectItemCaseSensitive(b, "minutes");
  if (cJSON_IsNumber(m)) *minutes = (int)m->valuedouble;
}

// Collects a guest WiFi code the dashboard has just sent for this device
// and stores it. The server hands it over once and keeps no copy.
//
// It asks over the events connection that is already open. A new connection
// would need another TLS handshake, and with the connections the device
// keeps open there may not be the internal memory left for one.
static void collect_wifi_code(struct remote_session *session) {
  static char url[CONFIG_SERVER_MAX_LEN + 32];
  snprintf(url, sizeof(url), "%s/api/device/wifi-code", s_cfg->server);
  struct remote_request req = {
      .url = url,
      .cert_pem = s_cfg->cert,
      .token = s_cfg->token,
      .max_len = 1024,
  };
  struct remote_response resp;
  int failed = session ? remote_session_request(session, &req, &resp)
                       : remote_request(&req, &resp);
  if (failed || resp.status != 200 || resp.body == NULL) {
    ESP_LOGW(TAG, "Could not collect the WiFi code (HTTP %d)", resp.status);
    free(resp.body);
    return;
  }
  cJSON *root = cJSON_ParseWithLength((const char *)resp.body, resp.len);
  memset(resp.body, 0, resp.len);  // it held the password
  free(resp.body);
  if (root == NULL) {
    ESP_LOGE(TAG, "The WiFi code wasn't valid JSON");
    return;
  }
  static struct guest_wifi guest;
  memset(&guest, 0, sizeof(guest));
  const cJSON *id = cJSON_GetObjectItemCaseSensitive(root, "id");
  const cJSON *ssid = cJSON_GetObjectItemCaseSensitive(root, "ssid");
  const cJSON *password = cJSON_GetObjectItemCaseSensitive(root, "password");
  bool clear = cJSON_IsTrue(cJSON_GetObjectItemCaseSensitive(root, "clear"));
  bool ok = clear;
  if (!clear && cJSON_IsString(id) && cJSON_IsString(ssid) &&
      cJSON_IsString(password) && ssid->valuestring[0] != '\0' &&
      strlen(ssid->valuestring) <= CONFIG_SSID_MAX_LEN &&
      strlen(password->valuestring) < CONFIG_PASSWORD_MAX_LEN &&
      strlen(id->valuestring) <= CONFIG_GUEST_ID_MAX_LEN) {
    snprintf(guest.id, sizeof(guest.id), "%s", id->valuestring);
    snprintf(guest.ssid, sizeof(guest.ssid), "%s", ssid->valuestring);
    snprintf(guest.password, sizeof(guest.password), "%s", password->valuestring);
    // What the panel calls the network; cut to what fits if it's too long.
    const cJSON *name = cJSON_GetObjectItemCaseSensitive(root, "name");
    if (cJSON_IsString(name)) {
      snprintf(guest.name, sizeof(guest.name), "%s", name->valuestring);
    }
    ok = true;
  }
  cJSON_Delete(root);
  if (!ok) {
    ESP_LOGE(TAG, "The WiFi code from the server was incomplete");
  } else if (config_save_guest(&guest)) {
    ESP_LOGE(TAG, "Could not save the WiFi code");
  } else {
    ESP_LOGI(TAG, "Guest WiFi code %s", clear ? "removed" : "saved");
    actions_guest_changed(!clear);
  }
  memset(&guest, 0, sizeof(guest));
}

static int transition_from_name(const char *name) {
  if (name == NULL || strcmp(name, "random") == 0) return GFX_TRANSITION_RANDOM;
  if (strcmp(name, "none") == 0) return GFX_TRANSITION_NONE;
  if (strcmp(name, "crossfade") == 0) return EFFECTS_CROSSFADE;
  if (strcmp(name, "push") == 0) return EFFECTS_PUSH_LEFT;
  if (strcmp(name, "slide") == 0) return EFFECTS_SLIDE_UP;
  if (strcmp(name, "dissolve") == 0) return EFFECTS_DISSOLVE;
  ESP_LOGW(TAG, "Unknown transition '%s', using random", name);
  return GFX_TRANSITION_RANDOM;
}

static int json_int(const cJSON *obj, const char *key, int fallback, int lo,
                    int hi) {
  const cJSON *v = cJSON_GetObjectItemCaseSensitive(obj, key);
  if (!cJSON_IsNumber(v)) return fallback;
  double d = v->valuedouble;
  if (d < lo) return lo;
  if (d > hi) return hi;
  return (int)d;
}

// Applies a state from the server. Returns 0 on success.
static int apply_state(struct remote_session *session, const char *body,
                       size_t len, double *version, double *advance,
                       bool *have_advance) {
  cJSON *root = cJSON_ParseWithLength(body, len);
  if (root == NULL) {
    ESP_LOGE(TAG, "Server sent invalid JSON");
    return 1;
  }
  const cJSON *v = cJSON_GetObjectItemCaseSensitive(root, "version");
  if (!cJSON_IsNumber(v)) {
    ESP_LOGE(TAG, "Server state has no version");
    cJSON_Delete(root);
    return 1;
  }
  bool first = *version < 0;  // the first state since boot
  bool changed = v->valuedouble != *version;
  *version = v->valuedouble;

  if (changed) {
    int brightness = json_int(root, "brightness", -1, 0, 100);
    if (brightness >= 0) {
      display_set_brightness(brightness);
    }
    const cJSON *d = cJSON_GetObjectItemCaseSensitive(root, "display");
    if (cJSON_IsObject(d)) {
      s_dwell_ms = json_int(d, "dwellSeconds", 10, 1, 3600) * 1000;
      int hold_ms = json_int(d, "maxHoldSeconds", 60, 1, 3600) * 1000;
      s_idle_when_dark =
          cJSON_IsTrue(cJSON_GetObjectItemCaseSensitive(d, "idleWhenDark"));
      const cJSON *t = cJSON_GetObjectItemCaseSensitive(d, "transition");
      int transition =
          transition_from_name(cJSON_IsString(t) ? t->valuestring : NULL);
      int transition_ms = json_int(d, "transitionMs", 500, 0, 5000);
      gfx_set_options(hold_ms, transition, transition_ms);
      const cJSON *sp = cJSON_GetObjectItemCaseSensitive(d, "splash");
      if (cJSON_IsString(sp)) {
        apply_splash(sp->valuestring, !first);
      }
      ESP_LOGI(TAG,
               "Settings v%.0f: brightness %d%%, %d s per app, hold %d s, "
               "transition %s %d ms",
               *version, brightness, s_dwell_ms / 1000, hold_ms / 1000,
               cJSON_IsString(t) ? t->valuestring : "random", transition_ms);
    }
  }

  const cJSON *buttons = cJSON_GetObjectItemCaseSensitive(root, "buttons");
  if (cJSON_IsObject(buttons)) {
    struct button_config b;
    memset(&b, 0, sizeof(b));  // also the padding: copies are compared whole
    json_action(buttons, "short", b.short_press, sizeof(b.short_press), &b.short_minutes);
    json_action(buttons, "long", b.long_press, sizeof(b.long_press), &b.long_minutes);
    actions_set_buttons(&b);
  }

  const cJSON *orient = cJSON_GetObjectItemCaseSensitive(root, "orientation");
  if (cJSON_IsString(orient)) orientation_set_mode(orient->valuestring);

  // A change in "wake" means the dashboard turned the panel back on.
  const cJSON *w = cJSON_GetObjectItemCaseSensitive(root, "wake");
  if (cJSON_IsNumber(w)) {
    if (s_have_wake && w->valuedouble != s_wake) actions_wake();
    s_wake = w->valuedouble;
    s_have_wake = true;
  }

  // A firmware update: the prompt comes and goes as the server says, and a
  // rise in "install" means install it now. The first value seen is a
  // baseline; a fall (the server restarted) is only a new baseline.
  const cJSON *up = cJSON_GetObjectItemCaseSensitive(root, "update");
  if (cJSON_IsObject(up)) {
    const cJSON *prompt = cJSON_GetObjectItemCaseSensitive(up, "prompt");
    const cJSON *install = cJSON_GetObjectItemCaseSensitive(up, "install");
    if (!ota_busy()) gfx_set_badge(cJSON_IsTrue(prompt));
    if (cJSON_IsNumber(install)) {
      if (s_have_install && install->valuedouble > s_install) {
        const cJSON *ver = cJSON_GetObjectItemCaseSensitive(up, "version");
        const cJSON *sha = cJSON_GetObjectItemCaseSensitive(up, "sha256");
        const cJSON *sig = cJSON_GetObjectItemCaseSensitive(up, "sig");
        ota_start(s_cfg, cJSON_IsString(ver) ? ver->valuestring : NULL,
                  json_int(up, "size", 0, 0, 16 << 20),
                  cJSON_IsString(sha) ? sha->valuestring : NULL,
                  cJSON_IsString(sig) ? sig->valuestring : NULL);
      }
      s_install = install->valuedouble;
      s_have_install = true;
    }
  } else {
    if (!ota_busy()) gfx_set_badge(false);
    // No update on offer: the count starts again from nothing.
    s_install = 0;
    s_have_install = true;
  }

  const cJSON *code = cJSON_GetObjectItemCaseSensitive(root, "wifiCode");
  bool collect = cJSON_IsString(code) && strcmp(code->valuestring, "pending") == 0;

  // A change in "advance" means fetch the next image now. The first value
  // seen is just a baseline.
  const cJSON *a = cJSON_GetObjectItemCaseSensitive(root, "advance");
  if (cJSON_IsNumber(a)) {
    if (*have_advance && a->valuedouble != *advance) {
      ESP_LOGI(TAG, "Server asked for the next image now");
      xEventGroupSetBits(s_events, BIT_ADVANCE);
    }
    *advance = a->valuedouble;
    *have_advance = true;
  }
  cJSON_Delete(root);
  if (collect) collect_wifi_code(session);
  return 0;
}

static void events_task(void *arg) {
  struct remote_session *session = remote_session_new();
  double version = -1, advance = 0;
  bool have_advance = false;
  int retry_ms = RETRY_MIN_MS;

  for (;;) {
    if (version < 0) {
      snprintf(s_url_events, sizeof(s_url_events), "%s/api/device/events",
               s_cfg->server);
    } else {
      snprintf(s_url_events, sizeof(s_url_events),
               "%s/api/device/events?v=%.0f", s_cfg->server, version);
    }
    struct remote_request req = {
        .url = s_url_events,
        .cert_pem = s_cfg->cert,
        .token = s_cfg->token,
        .timeout_ms = EVENTS_TIMEOUT_MS,
        .max_len = EVENTS_MAX_LEN,
    };
    struct remote_response resp;
    int failed = session ? remote_session_request(session, &req, &resp)
                         : remote_request(&req, &resp);
    if (!failed) secured();

    int wait_ms = 0;
    if (failed) {
      wait_ms = retry_ms;
    } else if (resp.status == 200 && resp.body != NULL) {
      if (apply_state(session, (const char *)resp.body, resp.len, &version,
                      &advance, &have_advance)) {
        wait_ms = retry_ms;
      } else {
        accepted();
        retry_ms = RETRY_MIN_MS;
      }
    } else if (resp.status == 401) {
      ESP_LOGE(TAG,
               "The server doesn't recognise this device's token (removed in "
               "the dashboard?). Pair it again with tools/configure.py.");
      wait_ms = REJECTED_RETRY_MS;
    } else {
      ESP_LOGE(TAG, "Events: unexpected HTTP status %d", resp.status);
      wait_ms = retry_ms;
    }
    free(resp.body);
    xEventGroupSetBits(s_events, BIT_FIRST_STATE);

    if (wait_ms > 0) {
      vTaskDelay(pdMS_TO_TICKS(wait_ms));
      if (retry_ms < RETRY_MAX_MS) retry_ms *= 2;
      if (retry_ms > RETRY_MAX_MS) retry_ms = RETRY_MAX_MS;
    }
  }
}

// Fetches the next image. Returns how long to wait before the next fetch
// may happen, in ms.
static struct remote_session *s_next_session;

static int fetch_next(bool now) {
  struct remote_request req = {
      .url = s_url_next,
      .cert_pem = s_cfg->cert,
      .token = s_cfg->token,
  };
  struct remote_response resp;
  int failed = s_next_session ? remote_session_request(s_next_session, &req, &resp)
                              : remote_request(&req, &resp);
  if (failed) {
    return RETRY_MIN_MS * 2;
  }
  secured();
  if (resp.brightness >= 0) {
    display_set_brightness(resp.brightness);
  }
  int wait = s_dwell_ms;
  switch (resp.status) {
    case 200:
      accepted();
      ESP_LOGI(TAG, "Downloaded webp (%d bytes)", resp.len);
      ESP_LOGI(TAG, "Available heap : %d bytes | psram : %d bytes | internal : %d bytes (lowest %d)",
               esp_get_free_heap_size(),
               heap_caps_get_free_size(MALLOC_CAP_SPIRAM),
               heap_caps_get_free_size(MALLOC_CAP_INTERNAL),
               heap_caps_get_minimum_free_size(MALLOC_CAP_INTERNAL));
      gfx_give(resp.body, resp.len, now);
      resp.body = NULL;  // the graphics task's now
      break;
    case 204:
      accepted();
      ESP_LOGW(TAG, "The server has no apps to show");
      break;
    case 401:
      ESP_LOGE(TAG, "Token rejected; pair this device again");
      wait = REJECTED_RETRY_MS;
      break;
    default:
      ESP_LOGE(TAG, "Next: unexpected HTTP status %d", resp.status);
      wait = RETRY_MIN_MS * 2;
  }
  free(resp.body);
  return wait;
}

void device_run(const struct device_config *cfg) {
  s_cfg = cfg;
  s_fresh = !config_pairing_confirmed();
  snprintf(s_url_next, sizeof(s_url_next), "%s/api/device/next", cfg->server);
  ESP_LOGI(TAG, "Paired with %s", cfg->server);

  s_next_session = remote_session_new();

  // Settings come first: the first image waits for them, so even the first
  // transition is the server's, and the two TLS handshakes (CPU-heavy)
  // don't run at the same time at boot.
  s_events = xEventGroupCreate();
  if (s_events == NULL ||
      xTaskCreatePinnedToCore(events_task, "device_events", EVENTS_TASK_STACK,
                              NULL, EVENTS_TASK_PRIO, NULL,
                              EVENTS_TASK_CORE) != pdPASS) {
    ESP_LOGE(TAG, "Could not start the events task; fetching on a timer only");
  }

  if (s_events != NULL) {
    xEventGroupWaitBits(s_events, BIT_FIRST_STATE, pdFALSE, pdTRUE,
                        pdMS_TO_TICKS(FIRST_STATE_WAIT_MS));
  }

  TickType_t last = 0;
  int wait_ms = 0;
  bool fetched = false;  // the first image is fetched whatever the panel shows
  bool idle = false;
  for (;;) {
    bool now = false;
    if (s_events != NULL) {
      EventBits_t bits = xEventGroupWaitBits(s_events, BIT_ADVANCE, pdTRUE,
                                             pdFALSE,
                                             pdMS_TO_TICKS(READY_CHECK_MS));
      now = bits & BIT_ADVANCE;
    } else {
      vTaskDelay(pdMS_TO_TICKS(READY_CHECK_MS));
    }

    // Normally: once the panel's image has had its turn, and not more often
    // than the server's pace (an unchanged image doesn't restart its turn).
    bool due = xTaskGetTickCount() - last >= pdMS_TO_TICKS(wait_ms) &&
               gfx_ready_for_next(s_dwell_ms);
    if (ota_busy()) continue;  // the connection and the panel are the update's
    // Nobody can see the panel: leave the server alone until they can. The
    // events connection stays open, so a change of brightness still
    // arrives, and anything the server asks for outright is still fetched.
    bool dark = fetched && s_idle_when_dark && display_is_dark();
    if (dark && !now) {
      if (!idle) ESP_LOGI(TAG, "Panel is dark: not fetching images");
      idle = true;
      continue;
    }
    if (idle && !dark) {
      ESP_LOGI(TAG, "Panel is lit again: fetching");
      idle = false;
      due = true;  // what is on the panel is as old as the dark was long
    }
    if (!now && !due) {
      continue;
    }
    wait_ms = fetch_next(now);
    fetched = true;
    last = xTaskGetTickCount();

  }
}
