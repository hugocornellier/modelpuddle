// bmu.cpp: translate each function from the PowerPC code in reference/asm/.
#include "bmu.h"

uint32_t tag_word(const Bmu* b, uint32_t prev) {
    uint32_t t = (uint32_t)(int32_t)(int8_t)b->temp;
    return ((uint32_t)b->cell << 24) | ((t & 0x3FFu) << 8) | (prev & 0xFFu);
}

int32_t mv_mean(const uint16_t* v, int8_t off) {
    int32_t s = (int16_t)v[0] + (int16_t)v[1] + (int16_t)v[2] + (int16_t)v[3] + off;
    return s / 4;
}

void e_add(Bmu* b, int32_t d) {
    int64_t e = (int64_t)(((uint64_t)b->e_hi << 32) | b->e_lo) + d;
    int64_t l = (int64_t)(((uint64_t)b->lim_hi << 32) | b->lim_lo);
    b->e_hi = (uint32_t)((uint64_t)e >> 32);
    b->e_lo = (uint32_t)e;
    b->flags = (uint8_t)((b->flags & ~BMU_OVER) | (e >= l ? BMU_OVER : 0u));
}

uint32_t bal_mask(const uint16_t* v, uint32_t n, int16_t lim) {
    uint32_t m = 0;
    for (uint32_t i = 0; i < n; i++) {
        if (v[i] == 0) {
            break;
        }
        if ((uint32_t)v[i] > (uint32_t)(int32_t)lim) {
            m |= 1u << i;
        }
    }
    return m;
}

void e_step(Bmu* b, uint32_t dt) {
    int64_t p = (int64_t)(int16_t)b->ma * b->mv * dt;
    uint32_t plo = (uint32_t)p + ((uint32_t)(p >> 63) >> 20);
    int64_t e = (int64_t)(((uint64_t)p & 0xFFFFFFFF00000000ull) | plo) >> 12;
    uint32_t old_hi = b->e_hi;
    uint64_t t = (((uint64_t)b->e_hi << 32) | b->e_lo) + (uint64_t)e;
    b->e_hi = (uint32_t)(t >> 32);
    b->e_lo = (uint32_t)t;
    b->flags = (uint8_t)((b->flags & ~BMU_SIGN) | (((old_hi ^ b->e_hi) >> 31) << 4));
}

int32_t soc_scale(int32_t x) {
    int32_t y = (int32_t)(x < 0 ? (uint32_t)x - 18u : (uint32_t)x + 18u);
    int32_t q = (int32_t)(((int64_t)y * 0x38E38E39) >> 35);
    if (q <= -200) {
        q = -200;
    }
    if (q >= 1000) {
        q = 1000;
    }
    return q;
}

int32_t fault_pack(Bmu* b, uint32_t w, uint32_t k) {
    uint32_t m = (k & 32) ? 0u : w << (k & 31);
    k &= 31;
    uint32_t r = k ? (w << k) | (w >> (32 - k)) : w;
    uint32_t low = r & (0u - r);
    int32_t idx = -1;
    for (int i = 0; i < 32; i++) {
        if (low == (1u << i)) {
            idx = i;
        }
    }
    b->fault = (b->fault & 0x0FFFFFF0u) | (((r << 4) | (r >> 28)) & 0xF000000Fu);
    uint32_t f = b->flags & ~(BMU_ZERO | BMU_LOW);
    if (m == 0) {
        f |= BMU_ZERO;
    }
    if (r < b->fault) {
        f |= BMU_LOW;
    }
    b->flags = (uint8_t)f;
    return idx;
}
