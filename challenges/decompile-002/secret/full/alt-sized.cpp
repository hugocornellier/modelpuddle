// track.cpp: translate each function from the PowerPC code in reference/.
#include "track.h"

uint32_t track_check(uint32_t check, const uint8_t* p, int32_t n) {
    for (int32_t i = 0; i < n; ++i) {
        uint64_t twice = (uint64_t)check << 5;
        check = (uint32_t)twice | (uint32_t)(twice >> 32);
        check ^= p[i];
    }
    return check;
}

int32_t track_put(Track* t, uint8_t* out, int32_t value) {
    int64_t wide = (int64_t)value - (int64_t)t->last;
    int32_t d = (int32_t)(uint32_t)(uint64_t)wide;
    uint32_t z = ((uint32_t)d << 1) ^ (d < 0 ? 0xFFFFFFFFu : 0u);
    int32_t n = 1;
    if (z >= 1u << 7) n = 2;
    if (z >= 1u << 14) n = 3;
    if (z >= 1u << 21) n = 4;
    if (z >= 1u << 28) n = 5;
    for (int32_t i = 0; i < n; ++i) {
        uint8_t byte = (uint8_t)((z >> (7 * i)) & 0x7F);
        out[i] = i + 1 < n ? (uint8_t)(byte | 0x80) : byte;
    }
    t->check = track_check(t->check, out, n);
    t->last = value;
    uint32_t count = (uint32_t)t->count + 1;
    t->count = (uint16_t)count;
    if (count & 0x10000) {
        t->flags |= TRACK_WRAP;
    }
    return n;
}

int32_t track_get(Track* t, const uint8_t* in, int32_t* value) {
    int32_t n = 0;
    while (n < 4 && (in[n] & 0x80)) {
        ++n;
    }
    ++n;
    uint32_t z = 0;
    for (int32_t i = n - 1; i >= 0; --i) {
        z = (z << 7) | (in[i] & 0x7Fu);
    }
    t->check = track_check(t->check, in, n);
    if (in[n - 1] & 0x80) {
        t->flags |= TRACK_BAD;
        return 0;
    }
    uint32_t d = (z >> 1) ^ (uint32_t)-(int32_t)(z & 1);
    int32_t v = (int32_t)((uint32_t)t->last + d);
    t->last = v;
    *value = v;
    uint32_t count = (uint32_t)t->count + 1;
    t->count = (uint16_t)count;
    if (count & 0x10000) {
        t->flags |= TRACK_WRAP;
    }
    return n;
}
