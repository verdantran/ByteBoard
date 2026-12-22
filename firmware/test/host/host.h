#pragma once
// Stand-ins for the parts of ESP-IDF and FreeRTOS that gfx.c, remote.c and
// effects.c use, so stress.c can run them on a computer. Tasks are threads,
// and time runs HOST_SPEED times faster.

#include <pthread.h>
#include <stdbool.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#define HOST_SPEED 40

// --- FreeRTOS
typedef uint32_t TickType_t;
typedef int BaseType_t;
typedef void *TaskHandle_t;
typedef pthread_mutex_t *SemaphoreHandle_t;
typedef pthread_mutex_t portMUX_TYPE;
#define portMUX_INITIALIZER_UNLOCKED PTHREAD_MUTEX_INITIALIZER
#define portENTER_CRITICAL(m) pthread_mutex_lock(m)
#define portEXIT_CRITICAL(m) pthread_mutex_unlock(m)
#define portMAX_DELAY 0xffffffffu
#define portTICK_PERIOD_MS 1
#define pdMS_TO_TICKS(ms) ((TickType_t)(ms))
#define pdTRUE 1
#define pdFALSE 0
#define pdPASS 1
TickType_t xTaskGetTickCount(void);
void vTaskDelay(TickType_t ticks);
BaseType_t xTaskDelayUntil(TickType_t *last, TickType_t ticks);
BaseType_t xTaskCreatePinnedToCore(void (*fn)(void *), const char *name, int stack, void *arg,
                                   int prio, TaskHandle_t *task, int core);
int xPortGetCoreID(void);
SemaphoreHandle_t xSemaphoreCreateMutex(void);
#define xSemaphoreTake(m, wait) (pthread_mutex_lock(m) == 0 ? pdTRUE : pdFALSE)
#define xSemaphoreGive(m) pthread_mutex_unlock(m)

// --- logging, random numbers
void host_log(char level, const char *tag, const char *fmt, ...) __attribute__((format(printf, 3, 4)));
#define ESP_LOGE(tag, ...) host_log('E', tag, __VA_ARGS__)
#define ESP_LOGW(tag, ...) host_log('W', tag, __VA_ARGS__)
#define ESP_LOGI(tag, ...) host_log('I', tag, __VA_ARGS__)
#define ESP_LOGD(tag, ...) ((void)0)
uint32_t esp_random(void);

// --- memory: host_free is what the board says is free
extern size_t host_free;
#define MALLOC_CAP_SPIRAM 1
#define MALLOC_CAP_INTERNAL 2
void *heap_caps_malloc(size_t len, int caps);
void *heap_caps_realloc(void *p, size_t len, int caps);
size_t heap_caps_get_free_size(int caps);
size_t heap_caps_get_largest_free_block(int caps);
size_t heap_caps_get_minimum_free_size(int caps);
int esp_get_free_heap_size(void);

// --- the HTTP client: each request is answered with host_reply
typedef int esp_err_t;
#define ESP_OK 0
#define ESP_ERR_NO_MEM 0x101
const char *esp_err_to_name(esp_err_t err);
enum { HTTP_METHOD_GET, HTTP_METHOD_POST };
enum {
  HTTP_EVENT_ERROR, HTTP_EVENT_ON_CONNECTED, HTTP_EVENT_HEADER_SENT, HTTP_EVENT_ON_HEADER,
  HTTP_EVENT_ON_DATA, HTTP_EVENT_ON_FINISH, HTTP_EVENT_DISCONNECTED
};
typedef struct {
  int event_id;
  void *user_data, *data;
  int data_len;
  char *header_key, *header_value;
} esp_http_client_event_t;
typedef struct {
  const char *url, *cert_pem;
  esp_err_t (*event_handler)(esp_http_client_event_t *);
  void *user_data;
  int timeout_ms;
  bool skip_cert_common_name_check, keep_alive_enable;
  esp_err_t (*crt_bundle_attach)(void *);
} esp_http_client_config_t;
typedef esp_http_client_config_t *esp_http_client_handle_t;
struct host_reply {
  const uint8_t *body;
  size_t len;
  bool says_length;  // sends Content-Length
  bool breaks;       // the connection drops half way
};
extern struct host_reply host_reply;
esp_err_t esp_crt_bundle_attach(void *conf);
esp_http_client_handle_t esp_http_client_init(const esp_http_client_config_t *config);
esp_err_t esp_http_client_perform(esp_http_client_handle_t http);
int esp_http_client_get_status_code(esp_http_client_handle_t http);
esp_err_t esp_http_client_cleanup(esp_http_client_handle_t http);
#define esp_http_client_set_url(...) ((void)0)
#define esp_http_client_set_method(...) ((void)0)
#define esp_http_client_set_header(...) ((void)0)
#define esp_http_client_set_post_field(...) ((void)0)
esp_err_t esp_tls_get_and_clear_last_error(void *h, int *code, int *flags);
typedef struct { int rssi; } wifi_ap_record_t;
esp_err_t esp_wifi_sta_get_ap_info(wifi_ap_record_t *ap);
