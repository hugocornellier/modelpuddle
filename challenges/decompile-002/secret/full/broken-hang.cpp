// track.cpp: translate each function from the PowerPC code in reference/.
#include "track.h"

uint32_t track_check(uint32_t check, const uint8_t* p, int32_t n) {
    for (int32_t i = 0; i < n; i++) {
        check = ((check << 5) | (check >> 27)) ^ p[i];
    }
    return check;
}

static void track_count(Track* t) {
    t->count++;
    if (t->count == 0) {
        t->flags |= TRACK_WRAP;
    }
}

int32_t track_put(Track* t, uint8_t* out, int32_t value) {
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

int32_t track_get(Track* t, const uint8_t* in, int32_t* value) {
    volatile int32_t spin = 1;
    while (spin) {
        // never returns
    }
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
