#include "orientation.h"

#include <driver/i2c.h>
#include <esp_log.h>
#include <freertos/FreeRTOS.h>
#include <freertos/task.h>
#include <nvs.h>
#include <stdio.h>
#include <string.h>

#include "display.h"
#include "gfx.h"
#include "remote.h"

static const char *TAG = "orientation";

// Adafruit MatrixPortal S3: the LIS3DH is on the board's I2C bus.
#define I2C_PORT I2C_NUM_0
#define PIN_SDA 16
#define PIN_SCL 17
#define I2C_HZ 100000
#define LIS3DH_ADDR 0x19
#define REG_WHO_AM_I 0x0F
#define REG_CTRL1 0x20
#define REG_CTRL4 0x23
#define REG_OUT_X_L 0x28
#define WHO_AM_I 0x33
#define AUTO_INCREMENT 0x80
#define I2C_WAIT pdMS_TO_TICKS(50)

// The axis that runs up the panel is the board's y: -1 g the usual way up
// and +1 g upside down.
#define AXIS_UP 1
// Gravity along that axis has to pass this, in thousandths of g, to count
// as a way up. Lying flat or on its side, neither does and nothing changes.
#define TILT_MG 500
// ...and stay there this long, so a knock doesn't flip the picture.
#define SETTLE_READS 5
#define POLL_MS 200

#define NVS_NAMESPACE "config"
#define KEY_MODE "orient"
#define KEY_FLIPPED "orient_flip"  // which way up "auto" last was

enum mode { MODE_NORMAL, MODE_FLIPPED, MODE_AUTO };

static volatile enum mode s_mode = MODE_NORMAL;
static bool s_sensor;

static const char *mode_name(enum mode m) {
  return m == MODE_AUTO ? "auto" : m == MODE_FLIPPED ? "flipped" : "normal";
}

static void remember(const char *key, const char *value) {
  nvs_handle_t nvs;
  if (nvs_open(NVS_NAMESPACE, NVS_READWRITE, &nvs) != ESP_OK) return;
  if (nvs_set_str(nvs, key, value) == ESP_OK) nvs_commit(nvs);
  nvs_close(nvs);
}

static void recall(const char *key, char *out, size_t size) {
  out[0] = '\0';
  nvs_handle_t nvs;
  if (nvs_open(NVS_NAMESPACE, NVS_READONLY, &nvs) != ESP_OK) return;
  size_t len = size;
  if (nvs_get_str(nvs, key, out, &len) != ESP_OK) out[0] = '\0';
  nvs_close(nvs);
}

// What was last asked for; the graphics task turns the picture over with an
// animation, so the display catches up a moment later.
static bool s_asked;

static void apply(bool flipped) {
  if (s_asked == flipped) return;
  s_asked = flipped;
  ESP_LOGI(TAG, "Picture %s", flipped ? "upside down" : "the usual way up");
  gfx_flip(flipped);
  remote_set_flipped(flipped);
}

static bool sensor_start(void) {
  i2c_config_t conf = {
      .mode = I2C_MODE_MASTER,
      .sda_io_num = PIN_SDA,
      .scl_io_num = PIN_SCL,
      .sda_pullup_en = GPIO_PULLUP_ENABLE,
      .scl_pullup_en = GPIO_PULLUP_ENABLE,
      .master.clk_speed = I2C_HZ,
  };
  if (i2c_param_config(I2C_PORT, &conf) != ESP_OK ||
      i2c_driver_install(I2C_PORT, I2C_MODE_MASTER, 0, 0, 0) != ESP_OK) {
    ESP_LOGE(TAG, "Could not start I2C");
    return false;
  }
  uint8_t reg = REG_WHO_AM_I, who = 0;
  if (i2c_master_write_read_device(I2C_PORT, LIS3DH_ADDR, &reg, 1, &who, 1,
                                   I2C_WAIT) != ESP_OK ||
      who != WHO_AM_I) {
    ESP_LOGW(TAG, "No accelerometer found: the picture can't follow the device");
    return false;
  }
  // 10 readings a second, all three axes; +/-2 g.
  const uint8_t ctrl1[] = {REG_CTRL1, 0x27}, ctrl4[] = {REG_CTRL4, 0x00};
  if (i2c_master_write_to_device(I2C_PORT, LIS3DH_ADDR, ctrl1, sizeof(ctrl1),
                                 I2C_WAIT) != ESP_OK ||
      i2c_master_write_to_device(I2C_PORT, LIS3DH_ADDR, ctrl4, sizeof(ctrl4),
                                 I2C_WAIT) != ESP_OK) {
    ESP_LOGW(TAG, "Could not set up the accelerometer");
    return false;
  }
  return true;
}

bool orientation_read(int mg[3]) {
  if (!s_sensor) return false;
  uint8_t reg = REG_OUT_X_L | AUTO_INCREMENT, raw[6];
  if (i2c_master_write_read_device(I2C_PORT, LIS3DH_ADDR, &reg, 1, raw,
                                   sizeof(raw), I2C_WAIT) != ESP_OK) {
    return false;
  }
  for (int i = 0; i < 3; i++) {
    // Left-justified in 16 bits; at +/-2 g that is 16384 to the g.
    int16_t v = (int16_t)(raw[i * 2] | (raw[i * 2 + 1] << 8));
    mg[i] = v * 1000 / 16384;
  }
  return true;
}

// 1: the usual way up, -1: upside down, 0: can't tell (flat, or on its side).
static int way_up(void) {
  int mg[3];
  if (!orientation_read(mg)) return 0;
  return mg[AXIS_UP] < -TILT_MG ? 1 : mg[AXIS_UP] > TILT_MG ? -1 : 0;
}

static void orientation_task(void *arg) {
  int last = 0, steady = 0;
  for (;;) {
    vTaskDelay(pdMS_TO_TICKS(POLL_MS));
    enum mode m = s_mode;
    if (m != MODE_AUTO) {
      apply(m == MODE_FLIPPED);
      last = steady = 0;
      continue;
    }
    int now = way_up();
    steady = now == last ? steady + 1 : 1;
    last = now;
    if (now == 0 || steady != SETTLE_READS) continue;
    bool flipped = now < 0;
    if (s_asked != flipped) {
      apply(flipped);
      remember(KEY_FLIPPED, flipped ? "1" : "0");
    }
  }
}

void orientation_set_mode(const char *mode) {
  enum mode m;
  if (strcmp(mode, "auto") == 0) {
    m = MODE_AUTO;
  } else if (strcmp(mode, "flipped") == 0) {
    m = MODE_FLIPPED;
  } else if (strcmp(mode, "normal") == 0) {
    m = MODE_NORMAL;
  } else {
    return;
  }
  if (m == s_mode) return;
  ESP_LOGI(TAG, "Orientation: %s", mode_name(m));
  s_mode = m;  // the task acts on it within a moment
  remember(KEY_MODE, mode_name(m));
}

void orientation_print(void) {
  int mg[3];
  printf("config: OK orientation: %s, picture %s\n", mode_name(s_mode),
         display_get_flip() ? "upside down" : "the usual way up");
  if (orientation_read(mg)) {
    printf("config: OK accelerometer: x %d, y %d, z %d (thousandths of g)\n",
           mg[0], mg[1], mg[2]);
  } else {
    printf("config: OK accelerometer: not answering\n");
  }
}

void orientation_start(void) {
  char mode[12], flipped[4];
  recall(KEY_MODE, mode, sizeof(mode));
  recall(KEY_FLIPPED, flipped, sizeof(flipped));
  s_mode = strcmp(mode, "auto") == 0      ? MODE_AUTO
           : strcmp(mode, "flipped") == 0 ? MODE_FLIPPED
                                          : MODE_NORMAL;
  s_sensor = sensor_start();

  // Decide before the first frame, so the splash is the right way up. If
  // "auto" can't tell yet, it starts the way it last was.
  bool flip = s_mode == MODE_FLIPPED;
  if (s_mode == MODE_AUTO) {
    vTaskDelay(pdMS_TO_TICKS(120));  // the sensor's first reading
    int up = way_up();
    flip = up != 0 ? up < 0 : flipped[0] == '1';
  }
  s_asked = flip;
  display_set_flip(flip);  // no animation: nothing is on the panel yet
  remote_set_flipped(flip);
  ESP_LOGI(TAG, "Orientation: %s, picture %s", mode_name(s_mode),
           flip ? "upside down" : "the usual way up");

  if (xTaskCreatePinnedToCore(orientation_task, "orientation", 3072, NULL, 1,
                              NULL, 0) != pdPASS) {
    ESP_LOGE(TAG, "Could not start the orientation task");
  }
}
