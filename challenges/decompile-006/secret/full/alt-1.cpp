// alt-1: a second correct translation, written close to the listing's register steps.
#include "bmu.h"

uint32_t tag_word(const Bmu* b, uint32_t prev) {
    uint32_t r = prev & 0xFFu;
    uint32_t t = (uint32_t)(int32_t)(int8_t)b->temp;
    r = (r & ~0x0003FF00u) | ((t << 8) & 0x0003FF00u);
    r = (r & ~0xFF000000u) | ((uint32_t)b->cell << 24);
    return r;
}

int32_t mv_mean(const uint16_t* v, int8_t off) {
    int32_t s = (int32_t)off;
    for (int i = 0; i < 4; i++) {
        s += (int16_t)v[i];
    }
    return s < 0 ? -(int32_t)((0u - (uint32_t)s) >> 2) : s >> 2;
}

void e_add(Bmu* b, int32_t d) {
    uint32_t lo = b->e_lo + (uint32_t)d;
    uint32_t c = lo < b->e_lo;
    uint32_t hi = b->e_hi + (uint32_t)(d >> 31) + c;
    bool over;
    if ((int32_t)hi != (int32_t)b->lim_hi) {
        over = (int32_t)hi > (int32_t)b->lim_hi;
    } else {
        over = lo >= b->lim_lo;
    }
    b->e_lo = lo;
    b->e_hi = hi;
    b->flags = (uint8_t)((b->flags & 0xFBu) | (over ? 4u : 0u));
}

uint32_t bal_mask(const uint16_t* v, uint32_t n, int16_t lim) {
    uint32_t m = 0;
    uint32_t l = (uint32_t)(int32_t)lim;
    for (uint32_t i = 0; i < n && v[i] != 0; i++) {
        m |= (uint32_t)(v[i] > l) << i;
    }
    return m;
}

void e_step(Bmu* b, uint32_t dt) {
    int64_t p = (int64_t)(int16_t)b->ma * (int64_t)dt * (int64_t)b->mv;
    uint64_t bias = p < 0 ? 0xFFFu : 0u;
    int64_t e = (int64_t)((uint64_t)p + bias) >> 12;
    uint32_t old_hi = b->e_hi;
    uint32_t lo = b->e_lo + (uint32_t)e;
    uint32_t hi = b->e_hi + (uint32_t)((uint64_t)e >> 32) + (lo < b->e_lo ? 1u : 0u);
    b->e_lo = lo;
    b->e_hi = hi;
    b->flags = (uint8_t)((b->flags & ~BMU_SIGN) | (((old_hi ^ hi) & 0x80000000u) ? BMU_SIGN : 0u));
}

int32_t soc_scale(int32_t x) {
    uint32_t s = (uint32_t)(x >> 31);
    int32_t y = (int32_t)((uint32_t)x + ((18u ^ s) - s));
    int32_t hi = (int32_t)(((int64_t)y * (int64_t)0x38E38E39) >> 32);
    int32_t q = hi >> 3;
    if (q < -200) {
        q = -200;
    }
    if (q > 1000) {
        q = 1000;
    }
    return q;
}

int32_t fault_pack(Bmu* b, uint32_t w, uint32_t k) {
    uint32_t s = k & 31u;
    uint32_t r = (w << s) | (w >> ((32u - s) & 31u));
    int32_t idx = r ? __builtin_ctz(r) : -1;
    uint32_t sw = w << s;
    uint32_t z = (k & 32u) | (sw ? (uint32_t)__builtin_clz(sw) : 32u);
    uint32_t f = (b->fault & 0x0FFFFFF0u) | (r >> 24 << 28) | (r >> 28);
    b->fault = f;
    uint32_t fl = (b->flags & 0xFCu) | ((z >> 5) & 1u) | (r < f ? BMU_LOW : 0u);
    b->flags = (uint8_t)fl;
    return idx;
}
