// The board's two user buttons (the third, RESET, restarts the chip by
// itself). UP skips to the next image; DOWN is assignable, with separate
// actions for a short and a long press.

#pragma once

#include <freertos/FreeRTOS.h>
#include <freertos/queue.h>

enum button_event {
  BUTTON_UP,          // UP pressed
  BUTTON_DOWN_SHORT,  // DOWN pressed and let go
  BUTTON_DOWN_LONG,   // DOWN held for BUTTON_LONG_MS
};

#define BUTTON_LONG_MS 600

// Starts watching the buttons. Each press puts an enum button_event (as an
// int) on queue. Returns 0 on success.
int buttons_start(QueueHandle_t queue);
