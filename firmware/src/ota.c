#include "ota.h"

#include <esp_http_client.h>
#include <esp_log.h>
#include <esp_ota_ops.h>
#include <esp_system.h>
#include <freertos/FreeRTOS.h>
#include <freertos/task.h>
#include <freertos/timers.h>
#include <mbedtls/base64.h>
#include <mbedtls/pk.h>
#include <mbedtls/sha256.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <strings.h>

#include "card.h"
#include "display.h"
#include "gfx.h"
#include "version.h"

static const char *TAG = "ota";

#define CHUNK 4096
#define HTTP_TIMEOUT_MS 15000
#define TASK_STACK 8192
// With the network tasks: core 0, below the graphics task.
#define TASK_PRIO 1
#define TASK_CORE 0
#define SCREEN_MS (15 * 60 * 1000)  // the progress card never outlasts this
#define RESULT_MS 4000

enum stage { IDLE, DOWNLOADING, RESTARTING, FAILED };

static volatile enum stage s_stage = IDLE;
static volatile int s_percent;
static volatile bool s_on_trial;
static volatile bool s_heard;  // on trial, and the server has answered
static char s_version[24];
static char s_why[CARD_TEXT_MAX + 1];

static struct {
  const struct device_config *cfg;
  int size;
  char sha256[65];
  char sig[160];  // base64; "" if the image isn't signed
} s_job;

// arduino-esp32 would otherwise accept a new firmware the moment it starts.
bool verifyRollbackLater(void) { return true; }

// --- the trial after an update

static void trial_over(TimerHandle_t t) {
  if (!s_on_trial || s_heard) return;
  ESP_LOGE(TAG, "No word from the server in %d s: going back to the previous firmware",
           OTA_TRIAL_MS / 1000);
  esp_ota_mark_app_invalid_rollback_and_reboot();
}

void ota_boot_check(void) {
  const esp_partition_t *running = esp_ota_get_running_partition();
  esp_ota_img_states_t state;
  if (running == NULL || esp_ota_get_state_partition(running, &state) != ESP_OK) return;
  ESP_LOGI(TAG, "Running from %s", running->label);
  if (state != ESP_OTA_IMG_PENDING_VERIFY) return;

  ESP_LOGW(TAG, "First start of updated firmware %s: on trial for %d min",
           BYTEBOARD_VERSION, OTA_PROVE_MS / 60000);
  s_on_trial = true;
  TimerHandle_t t = xTimerCreate("ota_trial", pdMS_TO_TICKS(OTA_TRIAL_MS), pdFALSE, NULL, trial_over);
  if (t == NULL || xTimerStart(t, 0) != pdPASS) {
    ESP_LOGE(TAG, "Could not start the trial timer");
  }
}

static void draw_updated(uint8_t *rgb, uint32_t ms) {
  struct card c = {.icon = CARD_OK, .wrap_words = true, .level = -1};
  snprintf(c.title, sizeof(c.title), "UPDATED");
  snprintf(c.text, sizeof(c.text), "%.*s", CARD_TEXT_MAX, BYTEBOARD_VERSION);
  card_draw(rgb, &c, ms, RESULT_MS, 0, 1);
}

// Ends the trial: this firmware stays.
static void keep(void) {
  s_on_trial = false;
  if (esp_ota_mark_app_valid_cancel_rollback() != ESP_OK) {
    ESP_LOGE(TAG, "Could not mark this firmware as good");
    return;
  }
  ESP_LOGI(TAG, "Firmware %s is kept", BYTEBOARD_VERSION);
}

void ota_confirm(void) {
  if (!s_on_trial) return;
  if (!s_heard) {
    s_heard = true;
    ESP_LOGI(TAG, "The server answered; still on trial in case of a crash");
    display_light_for(RESULT_MS);  // seen even on a panel that is off or at 0%
    gfx_overlay_show_fx(draw_updated, RESULT_MS);
  }
  // Ticks count from the start of the firmware.
  if (xTaskGetTickCount() >= pdMS_TO_TICKS(OTA_PROVE_MS)) keep();
}

// --- installing

bool ota_busy(void) { return s_stage == DOWNLOADING || s_stage == RESTARTING; }

static void draw(uint8_t *rgb, uint32_t ms) {
  struct card c = {.icon = CARD_UPDATE, .wrap_words = true, .level = -1};
  snprintf(c.title, sizeof(c.title), "UPDATE");
  switch (s_stage) {
    case DOWNLOADING:
      snprintf(c.text, sizeof(c.text), "%.*s", CARD_COLS, s_version);
      c.level = s_percent;
      break;
    case RESTARTING:
      snprintf(c.text, sizeof(c.text), "restarting");
      break;
    default:
      c.icon = CARD_WARN;
      snprintf(c.text, sizeof(c.text), "%s", s_why);
      break;
  }
  card_draw(rgb, &c, ms, 0, 0, 1);
}

static void fail(const char *why) {
  ESP_LOGE(TAG, "Update failed: %s", why);
  snprintf(s_why, sizeof(s_why), "%s", why);
  s_stage = FAILED;
  display_light_for(RESULT_MS);  // and then back to what the panel was set to
  gfx_overlay_show(draw, RESULT_MS);
}

// Whether the image whose SHA-256 is sum may be installed, going by its
// signature. Returns NULL if so, or why not.
static const char *check_signature(const unsigned char sum[32]) {
  if (s_job.sig[0] == '\0') {
    if (BYTEBOARD_SIGNED_ONLY) return "not signed";
    ESP_LOGW(TAG, "The image isn't signed; this build accepts that");
    return NULL;
  }
  static const char key[] = BYTEBOARD_RELEASE_KEY;
  unsigned char sig[100];
  size_t sig_len = 0;
  if (mbedtls_base64_decode(sig, sizeof(sig), &sig_len, (const unsigned char *)s_job.sig,
                            strlen(s_job.sig)) != 0) {
    return "bad signature";
  }
  mbedtls_pk_context pk;
  mbedtls_pk_init(&pk);
  // The length passed for a PEM key includes its closing zero.
  int err = mbedtls_pk_parse_public_key(&pk, (const unsigned char *)key, sizeof(key));
  if (err == 0) err = mbedtls_pk_verify(&pk, MBEDTLS_MD_SHA256, sum, 32, sig, sig_len);
  mbedtls_pk_free(&pk);
  if (err != 0) {
    ESP_LOGE(TAG, "Signature check failed (mbedtls -0x%x)", -err);
    return "bad signature";
  }
  ESP_LOGI(TAG, "The image is signed with the release key");
  return NULL;
}

// Downloads the image into part. Returns NULL on success, or why it failed
// (as it should read on the panel).
static const char *download(const esp_partition_t *part) {
  static char url[CONFIG_SERVER_MAX_LEN + 32];
  snprintf(url, sizeof(url), "%s/api/device/firmware", s_job.cfg->server);
  esp_http_client_config_t config = {
      .url = url,
      .cert_pem = s_job.cfg->cert,
      .skip_cert_common_name_check = true,
      .timeout_ms = HTTP_TIMEOUT_MS,
      .buffer_size = CHUNK,
  };
  esp_http_client_handle_t http = esp_http_client_init(&config);
  uint8_t *buf = malloc(CHUNK);
  if (http == NULL || buf == NULL) {
    if (http != NULL) esp_http_client_cleanup(http);
    free(buf);
    return "no memory";
  }
  char auth[80];
  snprintf(auth, sizeof(auth), "Bearer %s", s_job.cfg->token);
  esp_http_client_set_header(http, "Authorization", auth);
  esp_http_client_set_header(http, "X-Firmware-Version", BYTEBOARD_VERSION);

  const char *why = NULL;
  esp_ota_handle_t ota = 0;
  bool begun = false;
  mbedtls_sha256_context sha;
  mbedtls_sha256_init(&sha);
  mbedtls_sha256_starts(&sha, 0);

  int total = 0;
  if (esp_http_client_open(http, 0) != ESP_OK) {
    why = "server not answering";
  } else if (esp_http_client_fetch_headers(http) != s_job.size ||
             esp_http_client_get_status_code(http) != 200) {
    ESP_LOGE(TAG, "Status %d, %d bytes offered, %d expected",
             esp_http_client_get_status_code(http),
             (int)esp_http_client_get_content_length(http), s_job.size);
    why = "server said no";
  } else if (esp_ota_begin(part, OTA_WITH_SEQUENTIAL_WRITES, &ota) != ESP_OK) {
    why = "storage error";
  } else {
    begun = true;
    while (total < s_job.size) {
      int n = esp_http_client_read(http, (char *)buf, CHUNK);
      if (n <= 0) {
        why = "download stopped";
        break;
      }
      if (total + n > s_job.size) {
        why = "wrong size";
        break;
      }
      mbedtls_sha256_update(&sha, buf, n);
      if (esp_ota_write(ota, buf, n) != ESP_OK) {
        why = "storage error";
        break;
      }
      total += n;
      s_percent = (int)((int64_t)total * 100 / s_job.size);
    }
  }
  esp_http_client_close(http);
  esp_http_client_cleanup(http);
  free(buf);

  unsigned char sum[32];
  mbedtls_sha256_finish(&sha, sum);
  mbedtls_sha256_free(&sha);
  if (why == NULL) {
    char hex[65];
    for (int i = 0; i < 32; i++) snprintf(&hex[i * 2], 3, "%02x", sum[i]);
    if (strcasecmp(hex, s_job.sha256) != 0) why = "check failed";
  }
  if (why == NULL) why = check_signature(sum);
  if (why != NULL) {
    if (begun) esp_ota_abort(ota);
    return why;
  }
  // esp_ota_end checks the image itself is whole and for this chip.
  if (esp_ota_end(ota) != ESP_OK) return "bad image";
  return NULL;
}

static void ota_task(void *arg) {
  ESP_LOGI(TAG, "Installing firmware %s (%d bytes)", s_version, s_job.size);
  gfx_set_badge(false);
  // An update is shown whatever the brightness is set to, and even if the
  // panel was turned off: nobody should unplug a dark board mid-install.
  display_light_for(SCREEN_MS);
  gfx_overlay_show_fx(draw, SCREEN_MS);

  const esp_partition_t *part = esp_ota_get_next_update_partition(NULL);
  const char *why = NULL;
  if (part == NULL || s_job.size <= 0 || (uint32_t)s_job.size > part->size) {
    why = "no room";
  } else {
    why = download(part);
  }
  if (why == NULL && esp_ota_set_boot_partition(part) != ESP_OK) {
    why = "storage error";
  }
  if (why != NULL) {
    fail(why);
    vTaskDelete(NULL);
    return;
  }
  ESP_LOGI(TAG, "Firmware %s is in %s: restarting", s_version, part->label);
  s_stage = RESTARTING;
  vTaskDelay(pdMS_TO_TICKS(2000));
  esp_restart();
}

void ota_start(const struct device_config *cfg, const char *version, int size,
               const char *sha256, const char *sig) {
  if (ota_busy()) return;
  if (cfg == NULL || version == NULL || sha256 == NULL || strlen(sha256) != 64) {
    ESP_LOGE(TAG, "The server's update is missing details");
    return;
  }
  s_job.cfg = cfg;
  s_job.size = size;
  snprintf(s_job.sha256, sizeof(s_job.sha256), "%s", sha256);
  if (sig != NULL && strlen(sig) >= sizeof(s_job.sig)) {
    ESP_LOGE(TAG, "The server's signature is too long");
    return;
  }
  snprintf(s_job.sig, sizeof(s_job.sig), "%s", sig != NULL ? sig : "");
  snprintf(s_version, sizeof(s_version), "%s", version);
  // An image can't be written while the running one is on trial. This one has
  // reached the server, and someone wants it replaced: that is good enough.
  if (s_on_trial) keep();
  s_percent = 0;
  s_stage = DOWNLOADING;
  if (xTaskCreatePinnedToCore(ota_task, "ota", TASK_STACK, NULL, TASK_PRIO, NULL,
                              TASK_CORE) != pdPASS) {
    fail("no memory");
  }
}
