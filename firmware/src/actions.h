// What the buttons do.
//
// UP skips to the next image. DOWN has a short-press and a long-press
// action, chosen in the dashboard; the server sends them and the device
// keeps the last copy. The device carries out four of them by itself, so
// they work with no network:
//
//   screen  turn the panel off, or back on
//   wifi    show the guest WiFi network and password for 30 s
//   status  show the device's address, signal, server and firmware
//   timer   count down, taking over the panel
//
// Every other action belongs to the server: the device reports the press
// (POST /api/device/button) and shows the short text the server answers
// with. While the panel is off, any press just turns it back on.

#pragma once

#include "config.h"

// Starts handling button presses. cfg must stay valid. Call after
// gfx_initialize; needs no network.
void actions_start(const struct device_config *cfg);

// The actions the server has assigned to this device's DOWN button. Saved
// if they changed.
void actions_set_buttons(const struct button_config *buttons);

// The dashboard asked for the panel to come back on.
void actions_wake(void);

// The stored guest WiFi network changed (collected from the server).
void actions_guest_changed(bool stored);

// For a device that isn't paired: called when UP is pressed, to fetch the
// next image straight away.
void actions_on_skip(void (*fn)(void));
