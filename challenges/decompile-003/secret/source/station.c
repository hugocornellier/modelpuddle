/* station.c: sample handling for a small weather station. Five independent helpers over one
 * accumulator struct and raw sensor buffers.
 * Copyright (c) 2026 ModelPuddle. MIT licence. Written for the decompile-003 challenge. */
#include <stdint.h>

typedef struct Acc {
    uint32_t hi;     /* 0x00 high word of the 64-bit running total */
    uint32_t lo;     /* 0x04 low word of the running total */
    uint16_t n;      /* 0x08 samples added */
    int16_t min;     /* 0x0A lowest sample seen */
    int16_t max;     /* 0x0C highest sample seen */
    uint8_t flags;   /* 0x0E ACC_* bits */
    uint8_t spare;   /* 0x0F */
    uint32_t limit;  /* 0x10 alarm threshold */
} Acc;               /* 20 bytes */

enum {
    ACC_WRAP = 0x01u,
    ACC_HIGH = 0x20u
};

/* Add a signed sample to the 64-bit total and count it. */
void acc_add(Acc *a, int32_t v) {
    uint64_t t = (((uint64_t)a->hi << 32) | a->lo) + (uint64_t)(int64_t)v;
    a->hi = (uint32_t)(t >> 32);
    a->lo = (uint32_t)t;
    a->n++;
    if (a->n == 0) {
        a->flags |= ACC_WRAP;
    }
}

/* Mean of four signed samples, rounded toward zero. */
int32_t avg4(const int16_t *p) {
    int32_t s = p[0] + p[1] + p[2] + p[3];
    return s / 4;
}

/* CRC-8, polynomial 0x31 taken least significant bit first (0x8C), initial value 0xFF. A quirk
 * of the original: each byte is sign-extended into the 32-bit CRC word, so a byte of 0x80 or more
 * brings set bits in above bit 7, and the right shifts walk them down into the result. */
uint32_t crc8(const uint8_t *p, uint32_t n) {
    uint32_t c = 0xFF;
    for (uint32_t i = 0; i < n; i++) {
        c ^= (uint32_t)(int32_t)(int8_t)p[i];
        int k = 8;
        do {
            c = (c & 1) ? (c >> 1) ^ 0x8C : c >> 1;
        } while (--k);
    }
    return c;
}

/* Track the lowest and highest sample, and raise ACC_HIGH while the sample is over the limit.
 * The limit check compares the sign-extended sample as unsigned (a quirk of the original). */
void minmax(Acc *a, int16_t v) {
    if (v < a->min) {
        a->min = v;
    }
    if (v > a->max) {
        a->max = v;
    }
    uint32_t over = (uint32_t)(int32_t)v > a->limit;
    a->flags = (uint8_t)((a->flags & ~ACC_HIGH) | (over << 5));
}

/* Radio word: hi in bits 31-24, lo in 23-16, the signed 8-bit step lo - hi sign-extended to
 * 12 bits in 15-4, the top three bits of flags in 3-1, and in bit 0 a "stale" bit: set when
 * flags, taken as unsigned, is below the header (hi and lo in the top half, low half zero).
 * The stale bit is the borrow of a 64-bit subtraction, which clang emits as subfc + subfze. */
uint32_t pack(uint8_t hi, uint8_t lo, uint32_t flags) {
    int8_t d = (int8_t)(lo - hi);
    uint32_t head = ((uint32_t)hi << 24) | ((uint32_t)lo << 16);
    uint32_t borrow = (uint32_t)(((uint64_t)flags - head) >> 32);
    return head | (((uint32_t)(int32_t)d & 0xFFFu) << 4) | ((flags >> 29) << 1) | (borrow & 1);
}
