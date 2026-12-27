// station.cpp: translate each function from the PowerPC code in reference/.
#include "station.h"

void acc_add(Acc* a, int32_t v) {
    uint64_t t = (((uint64_t)a->hi << 32) | a->lo) + (uint64_t)(int64_t)v;
    a->hi = (uint32_t)(t >> 32);
    a->lo = (uint32_t)t;
    a->n++;
    if (a->n == 0) {
        a->flags |= ACC_WRAP;
    }
}

int32_t avg4(const int16_t* p) {
    uint32_t s = (uint32_t)(uint16_t)p[1] + (uint32_t)(uint16_t)p[0] + (uint32_t)(uint16_t)p[2] + (uint32_t)(uint16_t)p[3];
    return ((int32_t)s >> 2) + (uint32_t)((int32_t)s < 0 && (s & 3) != 0);
}

uint32_t crc8(const uint8_t* p, uint32_t n) {
    uint32_t c = 0xFF;
    for (uint32_t i = 0; i < n; i++) {
        c ^= p[i];
        for (int k = 0; k < 8; k++) {
            uint32_t low = c & 1;
            c = c >> 1;
            if (low) {
                c ^= 0x8C;
            }
        }
    }
    return c;
}

void minmax(Acc* a, int16_t v) {
    if (v < a->min) {
        a->min = v;
    }
    if (v > a->max) {
        a->max = v;
    }
    uint32_t over = (uint32_t)(int32_t)v > a->limit;
    a->flags = (uint8_t)((a->flags & ~ACC_HIGH) | (over << 5));
}

uint32_t pack(uint8_t hi, uint8_t lo, uint32_t flags) {
    int8_t d = (int8_t)(lo - hi);
    uint32_t head = ((uint32_t)hi << 24) | ((uint32_t)lo << 16);
    uint32_t below = flags < head;
    return head | (((uint32_t)(int32_t)d & 0xFFFu) << 4) | ((flags >> 28) & 0xEu) | below;
}
