// Modified by ByteBoard contributors, 2026: no splash image argument (the splash is drawn in code); gfx_update returns int
// Modified by ByteBoard contributors, 2026: playback options, readiness for the next image, show-now; splash styles and padlock
// Modified by ByteBoard contributors, 2026: pairing animation in place of the splash
// Modified by ByteBoard contributors, 2026: overlays drawn over the image (button feedback, WiFi code, timer)
// Modified by ByteBoard contributors, 2026: turn the picture over with an animation; overlays that arrive through the transition
// Modified by ByteBoard contributors, 2026: a prompt in the corner when a firmware update is waiting
// Modified by ByteBoard contributors, 2026: gfx_give replaces gfx_update; the image is handed over

#pragma once

#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>

// gfx_set_options transition values besides an effects_transition.
#define GFX_TRANSITION_RANDOM (-1)
#define GFX_TRANSITION_NONE (-2)

#define GFX_DEFAULT_MAX_HOLD_MS 60000
#define GFX_DEFAULT_TRANSITION_MS 500

// Starts the display and the graphics task, which shows an animated splash
// until the first image arrives.
int gfx_initialize(void);

// Queues an image to show. It replaces the current one once that has played
// through at least once, or straight away if immediate, with a transition.
// Identical images are ignored. webp must come from malloc or heap_caps_malloc
// and belongs to the graphics task from here on, whatever this returns: the
// caller must neither use it again nor free it.
int gfx_give(void* webp, size_t len, bool immediate);

// max_hold_ms: an image still on its first loop after this long gives way
// to a newer one anyway. transition: an effects_transition,
// GFX_TRANSITION_RANDOM or GFX_TRANSITION_NONE.
void gfx_set_options(int max_hold_ms, int transition, int transition_ms);

// True when the image on the panel has had its turn: no newer image is
// waiting, it has shown for at least dwell_ms, and it has played through
// once (or hit the max hold). Also true before any image has arrived.
bool gfx_ready_for_next(int dwell_ms);

// Plays the padlock at the end of the splash (an enum effects_lock), once
// it's known whether the connection is secure. The first image waits for
// the animation to finish.
void gfx_set_lock(int state);

// Sets the splash style (an enum effects_splash).
void gfx_set_splash(int kind);

// Replays the splash with the padlock finale for state, then returns to the
// current image. For seeing both versions without changing settings.
void gfx_demo_lock(int state);

// Shows the pairing animation in place of the splash, for the first start
// after pairing. fp is the pinned certificate's SHA-256 (32 bytes). The
// digits churn until gfx_set_lock(EFFECTS_LOCK_SECURE), then settle into it.
// Call before gfx_initialize.
void gfx_set_pairing(const unsigned char fp[32]);

// Replays the pairing animation, then returns to the current image.
void gfx_demo_pairing(const unsigned char fp[32]);

// An overlay takes over the panel for a while: text the firmware draws
// itself. draw is called from the graphics task about 20 times a second with
// a black panel-sized RGB frame and the time since the overlay started.
typedef void (*gfx_overlay_fn)(uint8_t *rgb, uint32_t ms);

// Shows an overlay for duration_ms, replacing any overlay already up. The
// image underneath carries on from where it was afterwards.
void gfx_overlay_show(gfx_overlay_fn draw, uint32_t duration_ms);

// Like gfx_overlay_show, but the overlay arrives through the transition set
// for images, and its time starts once it is fully up.
void gfx_overlay_show_fx(gfx_overlay_fn draw, uint32_t duration_ms);

// Draws the picture upside down (or the usual way up again) from now on,
// turning it over with a short animation. Safe to call from any task.
void gfx_flip(bool flipped);

// Takes down the overlay, if draw is the one showing (NULL: whichever is).
void gfx_overlay_clear(gfx_overlay_fn draw);

// The overlay showing now, or NULL.
gfx_overlay_fn gfx_overlay_current(void);

// Shows or hides the update prompt: a yellow corner with an up arrow, at
// the top right of whatever is on the panel.
void gfx_set_badge(bool on);

void gfx_shutdown();
