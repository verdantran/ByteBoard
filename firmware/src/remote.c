// Modified by ByteBoard contributors, 2024: more detailed logging on response buffer allocation failure
// Modified by ByteBoard contributors, 2026: fix double free on oversized responses; reject non-200 responses
// Modified by ByteBoard contributors, 2026: parse the X-Brightness header
// Modified by ByteBoard contributors, 2026: pinned-certificate HTTPS, device token and identity headers, 204 replies; reusable connections
// Modified by ByteBoard contributors, 2026: POST requests; screen and WiFi-code status headers; time since the server last answered
// Modified by ByteBoard contributors, 2026: report which way up the picture is
// Modified by ByteBoard contributors, 2026: log free memory and the WiFi signal when the server can't be reached
// Modified by ByteBoard contributors, 2026: response buffers in external memory, sized once from Content-Length; a response that would leave the board short of memory is refused

#include <esp_crt_bundle.h>
#include <esp_heap_caps.h>
#include <esp_http_client.h>
#include <esp_log.h>
#include <esp_netif.h>
#include <esp_system.h>
#include <esp_tls.h>
#include <esp_wifi.h>
#include <freertos/FreeRTOS.h>
#include <freertos/task.h>
#include <stdbool.h>
#include <stdlib.h>
#include <string.h>
#include <strings.h>

#include "remote.h"

static const char* TAG = "remote";

// Sent with every request to a paired server.
static char s_firmware[48] = "";
static char s_mac[18] = "";

// Status headers (remote_set_status), copied under s_status_lock because the
// button task writes them while the network tasks read them.
static portMUX_TYPE s_status_lock = portMUX_INITIALIZER_UNLOCKED;
static char s_screen[4] = "on";
static char s_wifi_code[20] = "none";
static volatile bool s_flipped = false;
static volatile TickType_t s_last_ok = 0;
static volatile bool s_ever_ok = false;

void remote_set_status(const char* screen, const char* wifi_code) {
  portENTER_CRITICAL(&s_status_lock);
  snprintf(s_screen, sizeof(s_screen), "%s", screen);
  snprintf(s_wifi_code, sizeof(s_wifi_code), "%s", wifi_code);
  portEXIT_CRITICAL(&s_status_lock);
}

void remote_set_flipped(bool flipped) { s_flipped = flipped; }

long remote_ms_since_ok(void) {
  if (!s_ever_ok) return -1;
  return (long)((xTaskGetTickCount() - s_last_ok) * portTICK_PERIOD_MS);
}

static void answered(void) {
  s_last_ok = xTaskGetTickCount();
  s_ever_ok = true;
}

// Sets what changes from one request to the next: the method and, for a
// paired server, the status headers.
static void prepare(esp_http_client_handle_t http,
                    const struct remote_request* req) {
  esp_http_client_set_method(http,
                             req->post ? HTTP_METHOD_POST : HTTP_METHOD_GET);
  if (req->post) {
    esp_http_client_set_post_field(http, "", 0);
  }
  if (req->token == NULL) return;
  char screen[sizeof(s_screen)], wifi_code[sizeof(s_wifi_code)];
  portENTER_CRITICAL(&s_status_lock);
  memcpy(screen, s_screen, sizeof(screen));
  memcpy(wifi_code, s_wifi_code, sizeof(wifi_code));
  portEXIT_CRITICAL(&s_status_lock);
  esp_http_client_set_header(http, "X-Screen", screen);
  esp_http_client_set_header(http, "X-Wifi-Code", wifi_code);
  esp_http_client_set_header(http, "X-Flipped", s_flipped ? "1" : "0");
}

void remote_set_identity(const char* firmware, const char* mac) {
  snprintf(s_firmware, sizeof(s_firmware), "%s", firmware);
  snprintf(s_mac, sizeof(s_mac), "%s", mac);
}

struct remote_state {
  void* buf;
  size_t len;
  size_t size;
  size_t max;
  bool failed;  // set once the buffer is dropped; later data is ignored
  int brightness;  // from X-Brightness, or -1
};

#define HTTP_BUFFER_SIZE_MAX (512 * 1024)
#define HTTP_BUFFER_SIZE_DEFAULT (32 * 1024)

#define MAX(a, b) (((a) > (b)) ? (a) : (b))
#define MIN(a, b) (((a) < (b)) ? (a) : (b))

// External memory a large response must leave free, for decoding images and
// for TLS.
#define HTTP_MEMORY_RESERVE (128 * 1024)

// Whether a response of this size can be held without leaving the rest of
// the firmware short.
static bool response_fits(size_t len) {
  if (len <= HTTP_BUFFER_SIZE_DEFAULT) return true;
  return heap_caps_get_free_size(MALLOC_CAP_SPIRAM) >= len + HTTP_MEMORY_RESERVE;
}

// Memory for a response. Images are played from this buffer, so it goes in
// the external memory. Only a small one may use the internal memory instead:
// that is all TLS and WiFi have.
static void* response_alloc(size_t len) {
  if (!response_fits(len)) return NULL;
  void* p = heap_caps_malloc(len, MALLOC_CAP_SPIRAM);
  return p != NULL || len > HTTP_BUFFER_SIZE_DEFAULT ? p : malloc(len);
}

// Makes room for a response of a known length before any of it arrives.
// Growing the buffer as it fills needs the old and the new one at once, and
// ends up larger than the response.
static void response_expect(struct remote_state* state, size_t len) {
  if (state->failed || state->len > 0 || len <= state->size || len > state->max) {
    return;  // fits already, or is refused when it arrives
  }
  free(state->buf);
  state->buf = response_alloc(len);
  if (state->buf == NULL) {
    ESP_LOGE(TAG, "no room for a response of %u bytes: %u free, %u in one piece",
             (unsigned)len, (unsigned)heap_caps_get_free_size(MALLOC_CAP_SPIRAM),
             (unsigned)heap_caps_get_largest_free_block(MALLOC_CAP_SPIRAM));
    state->failed = true;
    return;
  }
  state->size = len;
}

static esp_err_t _httpCallback(esp_http_client_event_t* event) {
  esp_err_t err = ESP_OK;

  switch (event->event_id) {
    case HTTP_EVENT_ERROR:
      ESP_LOGE(TAG, "HTTP_EVENT_ERROR");
      break;

    case HTTP_EVENT_ON_CONNECTED:
      ESP_LOGD(TAG, "HTTP_EVENT_ON_CONNECTED");
      break;

    case HTTP_EVENT_HEADER_SENT:
      ESP_LOGD(TAG, "HTTP_EVENT_HEADER_SENT");
      break;

    case HTTP_EVENT_ON_HEADER:
      ESP_LOGD(TAG, "HTTP_EVENT_ON_HEADER, key=%s, value=%s", event->header_key,
               event->header_value);
      if (event->user_data != NULL &&
          strcasecmp(event->header_key, "X-Brightness") == 0) {
        char* end;
        long v = strtol(event->header_value, &end, 10);
        if (end != event->header_value && *end == '\0' && v >= 0 && v <= 100) {
          ((struct remote_state*)event->user_data)->brightness = (int)v;
        } else {
          ESP_LOGW(TAG, "ignoring invalid X-Brightness: %s", event->header_value);
        }
      }
      if (event->user_data != NULL &&
          strcasecmp(event->header_key, "Content-Length") == 0) {
        response_expect(event->user_data, strtoul(event->header_value, NULL, 10));
      }
      break;

    case HTTP_EVENT_ON_DATA:
      ESP_LOGD(TAG, "HTTP_EVENT_ON_DATA, len=%d", event->data_len);

      if (event->user_data == NULL) {
        ESP_LOGW(TAG, "Discarding HTTP response due to missing state");
        break;
      }

      struct remote_state* state = (struct remote_state*)event->user_data;

      // The HTTP client ignores our return value and keeps delivering data,
      // so once we've given up on this response, drop the rest of it.
      if (state->failed) {
        break;
      }

      // If needed, resize the buffer to fit the new data
      if (event->data_len + state->len > state->size) {
        // Determine new size
        state->size =
            MAX(MIN(state->size * 2, state->max), state->len + event->data_len);
        if (state->size > state->max) {
          ESP_LOGE(TAG, "Response size exceeds allowed max (%d bytes)",
                   state->max);
          free(state->buf);
          state->buf = NULL;
          state->failed = true;
          err = ESP_ERR_NO_MEM;
          break;
        }

        // And reallocate
        void* new = !response_fits(state->size) ? NULL
                    : state->size > HTTP_BUFFER_SIZE_DEFAULT
                        ? heap_caps_realloc(state->buf, state->size, MALLOC_CAP_SPIRAM)
                        : realloc(state->buf, state->size);
        if (new == NULL) {
          ESP_LOGE(TAG, "Resizing response buffer failed (%d bytes)", state->size);
          ESP_LOGI(TAG, "Available heap : %d bytes", esp_get_free_heap_size());
          free(state->buf);
          state->buf = NULL;
          state->failed = true;
          err = ESP_ERR_NO_MEM;
          break;
        }
        state->buf = new;
      }

      // Copy over the new data
      memcpy((uint8_t*)state->buf + state->len, event->data, event->data_len);
      state->len += event->data_len;
      break;

    case HTTP_EVENT_ON_FINISH:
      ESP_LOGD(TAG, "HTTP_EVENT_ON_FINISH");
      break;

    case HTTP_EVENT_DISCONNECTED:
      ESP_LOGD(TAG, "HTTP_EVENT_DISCONNECTED");

      int mbedtlsErr = 0;
      esp_err_t tlsErr =
          esp_tls_get_and_clear_last_error(event->data, &mbedtlsErr, NULL);
      if (tlsErr != ESP_OK) {
        ESP_LOGE(TAG, "HTTP error - %s (mbedtls: 0x%x)",
                 esp_err_to_name(tlsErr), mbedtlsErr);
      }
      break;
  }

  return err;
}

// What a failed request most often comes down to: no internal memory left
// for the network, or no WiFi.
static void log_failure_state(void) {
  wifi_ap_record_t ap;
  bool up = esp_wifi_sta_get_ap_info(&ap) == ESP_OK;
  ESP_LOGE(TAG, "internal memory: %u free, %u largest block, %u at lowest; WiFi: %s %d dBm",
           (unsigned)heap_caps_get_free_size(MALLOC_CAP_INTERNAL),
           (unsigned)heap_caps_get_largest_free_block(MALLOC_CAP_INTERNAL),
           (unsigned)heap_caps_get_minimum_free_size(MALLOC_CAP_INTERNAL),
           up ? "connected" : "not connected", up ? ap.rssi : 0);
}

int remote_request(const struct remote_request* req,
                   struct remote_response* resp) {
  resp->status = 0;
  resp->body = NULL;
  resp->len = 0;
  resp->brightness = -1;

  size_t max = req->max_len ? req->max_len : HTTP_BUFFER_SIZE_MAX;

  // State for processing the response
  struct remote_state state = {
      .buf = response_alloc(MIN(HTTP_BUFFER_SIZE_DEFAULT, max)),
      .len = 0,
      .size = MIN(HTTP_BUFFER_SIZE_DEFAULT, max),
      .max = max,
      .failed = false,
      .brightness = -1,
  };

  if (state.buf == NULL) {
    ESP_LOGE(TAG, "couldn't allocate HTTP receive buffer");
    return 1;
  }

  // Set up http client
  esp_http_client_config_t config = {
      .url = req->url,
      .event_handler = _httpCallback,
      .user_data = &state,
      .timeout_ms = req->timeout_ms ? req->timeout_ms : 10000,
  };
  if (req->cert_pem != NULL) {
    // Pinned: trust this one certificate and nothing else. It is the
    // server's own self-signed certificate, so the server's name isn't
    // checked (it's usually reached by a bare LAN IP address).
    config.cert_pem = req->cert_pem;
    config.skip_cert_common_name_check = true;
  } else {
    config.crt_bundle_attach = esp_crt_bundle_attach;
  }

  esp_http_client_handle_t http = esp_http_client_init(&config);
  if (http == NULL) {
    ESP_LOGE(TAG, "couldn't initialize HTTP client");
    free(state.buf);
    return 1;
  }

  if (req->token != NULL) {
    char auth[80];
    snprintf(auth, sizeof(auth), "Bearer %s", req->token);
    esp_http_client_set_header(http, "Authorization", auth);
    if (s_firmware[0]) {
      esp_http_client_set_header(http, "X-Firmware-Version", s_firmware);
    }
    if (s_mac[0]) {
      esp_http_client_set_header(http, "X-Device-MAC", s_mac);
    }
  }

  prepare(http, req);

  // Do the request
  esp_err_t err = esp_http_client_perform(http);
  if (err != ESP_OK) {
    ESP_LOGE(TAG, "couldn't reach %s: %s", req->url, esp_err_to_name(err));
    log_failure_state();
    free(state.buf);  // NULL if the callback already freed it
    esp_http_client_cleanup(http);
    return 1;
  }

  answered();
  resp->brightness = state.brightness;
  resp->status = esp_http_client_get_status_code(http);
  esp_http_client_cleanup(http);

  // The response was too large or we ran out of memory part way through.
  if (state.failed) {
    return 1;
  }

  if (resp->status == 200 && state.len > 0) {
    resp->body = state.buf;
    resp->len = state.len;
  } else {
    free(state.buf);
  }
  return 0;
}

// --- sessions: one connection kept open across requests

struct remote_session {
  esp_http_client_handle_t http;
  struct remote_state state;
};

struct remote_session* remote_session_new(void) {
  return calloc(1, sizeof(struct remote_session));
}

static void session_reset(struct remote_session* s) {
  if (s->http != NULL) {
    esp_http_client_cleanup(s->http);
    s->http = NULL;
  }
}

int remote_session_request(struct remote_session* s,
                           const struct remote_request* req,
                           struct remote_response* resp) {
  resp->status = 0;
  resp->body = NULL;
  resp->len = 0;
  resp->brightness = -1;

  size_t max = req->max_len ? req->max_len : HTTP_BUFFER_SIZE_MAX;
  s->state = (struct remote_state){
      .buf = response_alloc(MIN(HTTP_BUFFER_SIZE_DEFAULT, max)),
      .len = 0,
      .size = MIN(HTTP_BUFFER_SIZE_DEFAULT, max),
      .max = max,
      .failed = false,
      .brightness = -1,
  };
  if (s->state.buf == NULL) {
    ESP_LOGE(TAG, "couldn't allocate HTTP receive buffer");
    return 1;
  }

  if (s->http == NULL) {
    esp_http_client_config_t config = {
        .url = req->url,
        .event_handler = _httpCallback,
        .user_data = &s->state,
        .timeout_ms = req->timeout_ms ? req->timeout_ms : 10000,
        // Notice a server that vanished while the connection sat idle.
        .keep_alive_enable = true,
    };
    if (req->cert_pem != NULL) {
      config.cert_pem = req->cert_pem;
      config.skip_cert_common_name_check = true;
    } else {
      config.crt_bundle_attach = esp_crt_bundle_attach;
    }
    s->http = esp_http_client_init(&config);
    if (s->http == NULL) {
      ESP_LOGE(TAG, "couldn't initialize HTTP client");
      free(s->state.buf);
      return 1;
    }
    if (req->token != NULL) {
      char auth[80];
      snprintf(auth, sizeof(auth), "Bearer %s", req->token);
      esp_http_client_set_header(s->http, "Authorization", auth);
      if (s_firmware[0]) {
        esp_http_client_set_header(s->http, "X-Firmware-Version", s_firmware);
      }
      if (s_mac[0]) {
        esp_http_client_set_header(s->http, "X-Device-MAC", s_mac);
      }
    }
  } else {
    // Same server: the open connection (and its TLS session) is reused.
    esp_http_client_set_url(s->http, req->url);
  }

  prepare(s->http, req);
  esp_err_t err = esp_http_client_perform(s->http);
  if (err != ESP_OK) {
    ESP_LOGE(TAG, "couldn't reach %s: %s", req->url, esp_err_to_name(err));
    log_failure_state();
    free(s->state.buf);  // NULL if the callback already freed it
    session_reset(s);    // start afresh next time
    return 1;
  }

  answered();
  resp->brightness = s->state.brightness;
  resp->status = esp_http_client_get_status_code(s->http);

  if (s->state.failed) {
    session_reset(s);  // unread data may be left on the connection
    return 1;
  }
  if (resp->status == 200 && s->state.len > 0) {
    resp->body = s->state.buf;
    resp->len = s->state.len;
  } else {
    free(s->state.buf);
  }
  s->state.buf = NULL;
  return 0;
}

int remote_get(const char* url, uint8_t** buf, size_t* len, int* brightness) {
  struct remote_request req = {.url = url};
  struct remote_response resp;
  int failed = remote_request(&req, &resp);
  *brightness = resp.brightness;
  if (failed) {
    return 1;
  }

  // Anything other than 200 is not an image (e.g. a 404 or 500 error page).
  if (resp.status != 200) {
    ESP_LOGE(TAG, "unexpected HTTP status %d from %s", resp.status, url);
    return 1;
  }
  if (resp.body == NULL) {
    ESP_LOGE(TAG, "empty response from %s", url);
    return 1;
  }

  *buf = resp.body;
  *len = resp.len;
  return 0;
}
