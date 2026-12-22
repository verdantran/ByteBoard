#pragma once

// A downloaded picture, shared by whatever is using it.
//
// Pictures are a large part of the board's memory, so there is one copy of
// each, and it can be in several hands at once: waiting its turn, playing,
// and still moving while the next arrives. Each of them holds it, and it is
// freed when the last lets go, so nobody can free it under anyone else.
//
// Plain C with no ESP-IDF, so test/host can run it off the board.

#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>

struct image;

// Takes over data (from malloc or heap_caps_malloc), which is freed with the
// picture, or at once if this fails. The caller holds the picture returned.
// NULL if there is no data or no memory.
struct image *image_new(void *data, size_t len);

// Holds a picture that is already held, for one more user. Returns it.
struct image *image_hold(struct image *img);

// Lets go of a picture and clears the pointer to it, so it can't be used or
// let go of again through that. Letting go of NULL does nothing.
void image_release(struct image **img);

const uint8_t *image_data(const struct image *img);
size_t image_len(const struct image *img);

// Whether img is exactly these bytes.
bool image_equals(const struct image *img, const void *data, size_t len);

// How many pictures there are in memory.
int image_count(void);
