// track.cpp: translate each function from the PowerPC code in reference/.
#include "track.h"

uint32_t track_check(uint32_t check, const uint8_t* p, int32_t n) {
    if (n <= 0) {
        return check;
    }
    const uint8_t* end = p + n;
    while (p != end) {
        check = (check << 5 | check >> 27) ^ (uint32_t)*p++;
    }
    return check;
}

static void bump(Track* t) {
    if (t->count == 0xFFFF) {
        t->flags = (uint8_t)(t->flags | TRACK_WRAP);
    }
    t->count = (uint16_t)(t->count + 1);
}

int32_t track_put(Track* t, uint8_t* out, int32_t value) {
    int32_t d = value - t->last;
    uint32_t z = d < 0 ? ~((uint32_t)d << 1) : (uint32_t)d << 1;
    int32_t n = 0;
    for (; z > 0x7F; z >>= 7) {
        out[n] = (uint8_t)(0x80 | (z & 0x7F));
        n++;
    }
    out[n] = (uint8_t)z;
    n++;
    t->check = track_check(t->check, out, n);
    t->last = value;
    bump(t);
    return n;
}

int32_t track_get(Track* t, const uint8_t* in, int32_t* value) {
    uint32_t z = 0;
    int32_t n = 0;
    bool more = true;
    for (int shift = 0; more && n < 5; shift += 7) {
        uint8_t byte = in[n++];
        z |= (uint32_t)(byte & 0x7F) << shift;
        more = (byte & 0x80) != 0;
    }
    t->check = track_check(t->check, in, n);
    if (more) {
        t->flags = (uint8_t)(t->flags | TRACK_BAD);
        return 0;
    }
    uint32_t half = z >> 1;
    int32_t delta = (z & 1) ? (int32_t)~half : (int32_t)half;
    t->last = (int32_t)((uint32_t)t->last + (uint32_t)delta);
    *value = t->last;
    bump(t);
    return n;
}
