/* track.c: a delta codec for a stream of sensor readings. Each reading is stored as the
 * zigzag-coded difference from the previous one, seven bits per byte, low bits first.
 * Copyright (c) 2026 ModelPuddle. MIT licence. Written for the decompile-002 challenge. */
#include <stdint.h>

typedef struct Track {
    int32_t last;    /* 0x00 previous reading, the base of the next delta */
    uint32_t check;  /* 0x04 running check word over every byte written or read */
    uint16_t count;  /* 0x08 readings written or read */
    uint8_t flags;   /* 0x0A TRACK_* bits */
    uint8_t spare;   /* 0x0B */
} Track;             /* 12 bytes */

enum {
    TRACK_BAD = 1u,
    TRACK_WRAP = 2u
};

__attribute__((noinline)) uint32_t track_check(uint32_t check, const uint8_t *p, int32_t n) {
    for (int32_t i = 0; i < n; i++) {
        check = ((check << 5) | (check >> 27)) ^ p[i];
    }
    return check;
}

static void track_count(Track *t) {
    t->count++;
    if (t->count == 0) {
        t->flags |= TRACK_WRAP;
    }
}

int32_t track_put(Track *t, uint8_t *out, int32_t value) {
    uint32_t d = (uint32_t)value - (uint32_t)t->last;
    uint32_t z = (d << 1) ^ (uint32_t)((int32_t)d >> 31);
    int32_t n = 0;
    while (z >= 0x80) {
        out[n++] = (uint8_t)(z | 0x80);
        z >>= 7;
    }
    out[n++] = (uint8_t)z;
    t->check = track_check(t->check, out, n);
    t->last = value;
    track_count(t);
    return n;
}

int32_t track_get(Track *t, const uint8_t *in, int32_t *value) {
    uint32_t z = 0, b;
    int32_t n = 0;
    do {
        b = in[n];
        z |= (b & 0x7F) << (7 * n);
        n++;
    } while ((b & 0x80) && n < 5);
    t->check = track_check(t->check, in, n);
    if (b & 0x80) {
        t->flags |= TRACK_BAD;
        return 0;
    }
    int32_t v = t->last + (int32_t)((z >> 1) ^ (0u - (z & 1)));
    t->last = v;
    *value = v;
    track_count(t);
    return n;
}
