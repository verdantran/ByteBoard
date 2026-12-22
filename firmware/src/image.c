#include "image.h"

#include <stdlib.h>
#include <string.h>

struct image {
  int holds;  // changed from more than one task: only with __atomic_*
  size_t len;
  uint8_t *data;
};

static int s_count;

struct image *image_new(void *data, size_t len) {
  struct image *img = data != NULL && len > 0 ? malloc(sizeof(*img)) : NULL;
  if (img == NULL) {
    free(data);
    return NULL;
  }
  img->holds = 1;
  img->len = len;
  img->data = data;
  __atomic_add_fetch(&s_count, 1, __ATOMIC_RELAXED);
  return img;
}

struct image *image_hold(struct image *img) {
  if (img != NULL) __atomic_add_fetch(&img->holds, 1, __ATOMIC_RELAXED);
  return img;
}

void image_release(struct image **slot) {
  struct image *img = *slot;
  *slot = NULL;
  if (img == NULL || __atomic_sub_fetch(&img->holds, 1, __ATOMIC_ACQ_REL) > 0) return;
  free(img->data);
  free(img);
  __atomic_sub_fetch(&s_count, 1, __ATOMIC_RELAXED);
}

const uint8_t *image_data(const struct image *img) { return img->data; }

size_t image_len(const struct image *img) { return img->len; }

bool image_equals(const struct image *img, const void *data, size_t len) {
  return img != NULL && img->len == len && memcmp(img->data, data, len) == 0;
}

int image_count(void) { return __atomic_load_n(&s_count, __ATOMIC_RELAXED); }
