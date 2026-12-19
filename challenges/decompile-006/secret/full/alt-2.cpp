// alt-2: a third correct translation, written with plain 64-bit arithmetic and division.
#include "bmu.h"

uint32_t tag_word(const Bmu* b, uint32_t prev) {
    int32_t t = (int8_t)b->temp;
    return (uint32_t)b->cell * 0x01000000u + ((uint32_t)t & 0x3FFu) * 0x100u + prev % 256u;
}

int32_t mv_mean(const uint16_t* v, int8_t off) {
    int64_t s = off;
    for (int i = 0; i < 4; i++) {
        s += (int16_t)v[i];
    }
    return (int32_t)(s / 4);
}

void e_add(Bmu* b, int32_t d) {
    uint64_t e = (((uint64_t)b->e_hi << 32) | b->e_lo) + (uint64_t)(int64_t)d;
    uint64_t l = ((uint64_t)b->lim_hi << 32) | b->lim_lo;
    bool over = (e ^ 0x8000000000000000ull) >= (l ^ 0x8000000000000000ull);
    b->e_hi = (uint32_t)(e >> 32);
    b->e_lo = (uint32_t)e;
    b->flags = over ? (uint8_t)(b->flags | BMU_OVER) : (uint8_t)(b->flags & ~BMU_OVER);
}

uint32_t bal_mask(const uint16_t* v, uint32_t n, int16_t lim) {
    uint32_t m = 0;
    uint32_t i = 0;
    while (i < n) {
        uint32_t x = v[i];
        if (x == 0) {
            return m;
        }
        if (lim < 0) {
            // A sign-extended negative limit is at least 0xFFFF8000 as unsigned.
        } else if (x > (uint32_t)lim) {
            m |= 1u << i;
        }
        i++;
    }
    return m;
}

void e_step(Bmu* b, uint32_t dt) {
    int32_t ma = (int16_t)b->ma;
    int64_t p = (int64_t)ma * (int64_t)((uint64_t)dt * b->mv);
    int64_t e = p < 0 ? -(int64_t)((uint64_t)(-p) >> 12) : (int64_t)((uint64_t)p >> 12);
    uint64_t E = ((uint64_t)b->e_hi << 32) | b->e_lo;
    uint64_t t = E + (uint64_t)e;
    bool flip = ((int64_t)E < 0) != ((int64_t)t < 0);
    b->e_hi = (uint32_t)(t >> 32);
    b->e_lo = (uint32_t)t;
    b->flags = flip ? (uint8_t)(b->flags | BMU_SIGN) : (uint8_t)(b->flags & ~BMU_SIGN);
}

int32_t soc_scale(int32_t x) {
    int32_t y = (int32_t)((uint32_t)x + (x < 0 ? 0xFFFFFFEEu : 18u));
    int64_t q = y >= 0 ? (int64_t)y / 36 : ((int64_t)y - 36) / 36;
    if (q < -200) {
        q = -200;
    }
    if (q > 1000) {
        q = 1000;
    }
    return (int32_t)q;
}

int32_t fault_pack(Bmu* b, uint32_t w, uint32_t k) {
    uint32_t r = w;
    for (uint32_t i = 0; i < (k & 31u); i++) {
        r = (r << 1) | (r >> 31);
    }
    int32_t idx = -1;
    if (r != 0) {
        idx = 0;
        while (((r >> idx) & 1u) == 0) {
            idx++;
        }
    }
    uint32_t top = ((r >> 24) & 0x0Fu) << 28;
    uint32_t bottom = (r >> 28) & 0x0Fu;
    b->fault = (b->fault & 0x0FFFFFF0u) | top | bottom;
    uint8_t fl = (uint8_t)(b->flags & ~(BMU_ZERO | BMU_LOW));
    if ((k & 63u) >= 32u || (w << (k & 31u)) == 0) {
        fl |= BMU_ZERO;
    }
    if (r < b->fault) {
        fl |= BMU_LOW;
    }
    b->flags = fl;
    return idx;
}
