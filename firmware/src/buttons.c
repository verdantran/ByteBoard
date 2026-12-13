#include "buttons.h"

#include <driver/gpio.h>
#include <esp_log.h>
#include <freertos/task.h>
#include <stdbool.h>

#include "display.h"

static const char *TAG = "buttons";

// Adafruit MatrixPortal S3: both buttons connect their pin to ground.
#define PIN_UP GPIO_NUM_6
#define PIN_DOWN GPIO_NUM_7

#define POLL_MS 10
#define DEBOUNCE_MS 30

static QueueHandle_t s_queue;

static void send(enum button_event e) {
  int v = (int)e;
  if (xQueueSend(s_queue, &v, 0) != pdTRUE) {
    ESP_LOGW(TAG, "Press dropped: still busy with earlier ones");
  }
}

// One button's debounced state.
struct button {
  gpio_num_t pin;
  bool down;        // debounced
  int changing_ms;  // how long the raw reading has disagreed with `down`
  int held_ms;      // how long it has been down
  bool long_sent;
};

// Returns true on the poll where the debounced state changes.
static bool poll(struct button *b) {
  bool raw = gpio_get_level(b->pin) == 0;
  if (raw == b->down) {
    b->changing_ms = 0;
    if (b->down) b->held_ms += POLL_MS;
    return false;
  }
  b->changing_ms += POLL_MS;
  if (b->changing_ms < DEBOUNCE_MS) return false;
  b->down = raw;
  b->changing_ms = 0;
  if (raw) {
    b->held_ms = 0;
    b->long_sent = false;
  }
  return true;
}

static void buttons_task(void *arg) {
  struct button up = {.pin = PIN_UP}, down = {.pin = PIN_DOWN};
  TickType_t tick = xTaskGetTickCount();
  for (;;) {
    // Upside down, the buttons swap roles: the one on top still skips.
    bool flipped = display_get_flip() != 0;
    up.pin = flipped ? PIN_DOWN : PIN_UP;
    down.pin = flipped ? PIN_UP : PIN_DOWN;

    if (poll(&up) && up.down) send(BUTTON_UP);

    bool changed = poll(&down);
    if (down.down && !down.long_sent && down.held_ms >= BUTTON_LONG_MS) {
      down.long_sent = true;  // fires while still held, so it feels immediate
      send(BUTTON_DOWN_LONG);
    }
    if (changed && !down.down && !down.long_sent) send(BUTTON_DOWN_SHORT);

    xTaskDelayUntil(&tick, pdMS_TO_TICKS(POLL_MS));
  }
}

int buttons_start(QueueHandle_t queue) {
  s_queue = queue;
  gpio_config_t io = {
      .pin_bit_mask = (1ULL << PIN_UP) | (1ULL << PIN_DOWN),
      .mode = GPIO_MODE_INPUT,
      .pull_up_en = GPIO_PULLUP_ENABLE,
      .pull_down_en = GPIO_PULLDOWN_DISABLE,
      .intr_type = GPIO_INTR_DISABLE,
  };
  if (gpio_config(&io) != ESP_OK) {
    ESP_LOGE(TAG, "Could not set up the button pins");
    return 1;
  }
  if (xTaskCreatePinnedToCore(buttons_task, "buttons", 2048, NULL, 3, NULL,
                              0) != pdPASS) {
    ESP_LOGE(TAG, "Could not start the buttons task");
    return 1;
  }
  return 0;
}
