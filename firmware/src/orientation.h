#pragma once

#include <stdbool.h>
#include <stdint.h>

// Which way up the picture is drawn.
//
// The MatrixPortal S3 carries an accelerometer (LIS3DH), so the device can
// tell when it has been turned upside down. There are three modes, chosen in
// the dashboard and remembered on the device:
//
//   "auto"     the picture follows the device: turn it over and it flips
//   "normal"   locked the usual way up
//   "flipped"  locked upside down
//
// Only a half turn is possible: apps are drawn 64 wide and 32 tall. When the
// picture is flipped the two buttons swap roles, so the one on top always
// skips.

#ifdef __cplusplus
extern "C" {
#endif

// Applies the remembered mode and starts watching the accelerometer. Call
// before the first frame is drawn.
void orientation_start(void);

// Sets the mode: "auto", "normal" or "flipped". Anything else is ignored.
// Safe to call from any task; remembered across restarts.
void orientation_set_mode(const char *mode);

// Reads the accelerometer once: x, y, z in thousandths of g. Returns false
// if it didn't answer.
bool orientation_read(int mg[3]);

// Prints the mode, which way up the picture is and a reading, for the USB
// console.
void orientation_print(void);

#ifdef __cplusplus
}
#endif
