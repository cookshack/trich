/* Fast test-only PPM assertion helper (parity with tests/lib.sh node helpers).
 * Usage:
 *   ppm-check ink FILE W H MIN
 *   ppm-check halves FILE W H MIN
 * Exit 0 on success; prints the same progress line as the old node helper.
 */
#include <errno.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

static const char *base_name(const char *p) {
  const char *s = strrchr(p, '/');

  return s ? s + 1 : p;
}

static int read_file(const char *path, unsigned char **out, size_t *len) {
  FILE *f;
  long n;
  unsigned char *buf;

  f = fopen(path, "rb");
  if (!f) {
    fprintf(stderr, "test: PPM dump missing: %s\n", path);
    return -1;
  }
  if (fseek(f, 0, SEEK_END) != 0 || (n = ftell(f)) < 0) {
    fclose(f);
    fprintf(stderr, "test: PPM read failed: %s: %s\n", path,
            strerror(errno));
    return -1;
  }
  rewind(f);
  buf = malloc((size_t)n + 1);
  if (!buf) {
    fclose(f);
    return -1;
  }
  if (n > 0 && fread(buf, 1, (size_t)n, f) != (size_t)n) {
    free(buf);
    fclose(f);
    fprintf(stderr, "test: PPM read failed: %s\n", path);
    return -1;
  }
  fclose(f);
  *out = buf;
  *len = (size_t)n;
  return 0;
}

static int token(const unsigned char *buf, size_t len, size_t *pos,
                 char *out, size_t cap) {
  size_t s, n;

  while (*pos < len && buf[*pos] <= 32)
    (*pos)++;
  s = *pos;
  while (*pos < len && buf[*pos] > 32)
    (*pos)++;
  n = *pos - s;
  if (n >= cap)
    n = cap - 1;
  memcpy(out, buf + s, n);
  out[n] = 0;
  return n > 0;
}

static int parse_header(const char *path, const unsigned char *buf,
                        size_t len, int want_w, int want_h, size_t *data_pos,
                        int strict_size) {
  size_t pos = 0;
  char magic[16], tw[32], th[32], tm[32];
  int w, h, maxv;
  size_t expected;

  (void)strict_size;
  if (len < 2) {
    fprintf(stderr, "test: PPM header is not P6: %s\n", path);
    return -1;
  }
  if (memcmp(buf, "P6", 2) != 0) {
    fprintf(stderr, "test: PPM header is not P6: %s\n", path);
    return -1;
  }
  if (!token(buf, len, &pos, magic, sizeof(magic)) ||
      strcmp(magic, "P6") != 0) {
    fprintf(stderr, "test: bad PPM magic (%s)\n", path);
    return -1;
  }
  if (!token(buf, len, &pos, tw, sizeof(tw)) ||
      !token(buf, len, &pos, th, sizeof(th)) ||
      !token(buf, len, &pos, tm, sizeof(tm))) {
    fprintf(stderr, "test: bad PPM header (%s)\n", path);
    return -1;
  }
  w = atoi(tw);
  h = atoi(th);
  maxv = atoi(tm);
  if (w != want_w || h != want_h || maxv != 255) {
    fprintf(stderr, "test: bad PPM header %dx%d max=%d (%s)\n", w, h, maxv,
            path);
    return -1;
  }
  if (pos < len && buf[pos] == 13 && pos + 1 < len && buf[pos + 1] == 10)
    pos += 2;
  else if (pos < len)
    pos++;
  expected = pos + (size_t)w * (size_t)h * 3;
  if (len != expected) {
    fprintf(stderr, "test: PPM size %zu != expected %zu (%s)\n", len,
            expected, path);
    return -1;
  }
  *data_pos = pos;
  return 0;
}

static int cmd_ink(const char *path, int w, int h, long min) {
  unsigned char *buf = NULL;
  size_t len = 0, pos = 0;
  const unsigned char *d;
  long ink = 0;
  int x, y;

  if (read_file(path, &buf, &len) != 0)
    return 1;
  if (parse_header(path, buf, len, w, h, &pos, 1) != 0) {
    free(buf);
    return 1;
  }
  d = buf + pos;
  for (y = 0; y < h - 20; y++) {
    const unsigned char *row = d + (size_t)y * (size_t)w * 3;

    for (x = 0; x < w; x++) {
      const unsigned char *p = row + (size_t)x * 3;

      if (p[0] != 30 || p[1] != 30 || p[2] != 30)
        ink++;
    }
  }
  free(buf);
  if (ink < min) {
    fprintf(stderr, "test: PPM buffer ink %ld < %ld (%s)\n", ink, min, path);
    return 1;
  }
  printf("  ppm buffer ink pixels=%ld (%s)\n", ink, base_name(path));
  return 0;
}

static int cmd_halves(const char *path, int w, int h, long min) {
  unsigned char *buf = NULL;
  size_t len = 0, pos = 0;
  const unsigned char *d;
  unsigned int *counts = NULL;
  unsigned int best = 0;
  unsigned int bg = 0;
  long top = 0, bottom = 0;
  int x, y, mid, limit;

  if (read_file(path, &buf, &len) != 0)
    return 1;
  if (parse_header(path, buf, len, w, h, &pos, 0) != 0) {
    free(buf);
    return 1;
  }
  d = buf + pos;
  limit = h - 20;
  counts = calloc(1u << 24, sizeof(*counts));
  if (!counts) {
    free(buf);
    return 1;
  }
  for (y = 0; y < limit; y++) {
    const unsigned char *row = d + (size_t)y * (size_t)w * 3;

    for (x = 0; x < w; x++) {
      const unsigned char *p = row + (size_t)x * 3;
      unsigned int key = ((unsigned int)p[0] << 16) |
                         ((unsigned int)p[1] << 8) | (unsigned int)p[2];
      unsigned int n = ++counts[key];

      if (n > best) {
        best = n;
        bg = key;
      }
    }
  }
  mid = limit / 2;
  for (y = 0; y < limit; y++) {
    const unsigned char *row = d + (size_t)y * (size_t)w * 3;

    for (x = 0; x < w; x++) {
      const unsigned char *p = row + (size_t)x * 3;
      unsigned int key = ((unsigned int)p[0] << 16) |
                         ((unsigned int)p[1] << 8) | (unsigned int)p[2];

      if (key == bg)
        continue;
      if (y < mid)
        top++;
      else
        bottom++;
    }
  }
  free(counts);
  free(buf);
  if (top < min || bottom < min) {
    fprintf(stderr,
            "test: PPM split halves ink top=%ld bottom=%ld min=%ld (%s)\n",
            top, bottom, min, path);
    return 1;
  }
  printf("  ppm split halves ink top=%ld bottom=%ld (%s)\n", top, bottom,
         base_name(path));
  return 0;
}

int main(int argc, char **argv) {
  if (argc == 6 && strcmp(argv[1], "ink") == 0)
    return cmd_ink(argv[2], atoi(argv[3]), atoi(argv[4]), atol(argv[5]));
  if (argc == 6 && strcmp(argv[1], "halves") == 0)
    return cmd_halves(argv[2], atoi(argv[3]), atoi(argv[4]), atol(argv[5]));
  fprintf(stderr,
          "usage: %s ink|halves FILE W H MIN\n", argv[0]);
  return 2;
}
