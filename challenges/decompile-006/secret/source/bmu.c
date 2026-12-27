/* bmu.c: secret source of decompile-006 (battery monitor helpers). Built for 32-bit PowerPC by
   tools/ppc/build.sh. The public header repo/include/bmu.h gives the same layout with sizes
   only; the signs below are what the listing shows. */
#include <stdint.h>

typedef struct Bmu {
    uint32_t e_hi;    /* 0x00 */
    uint32_t e_lo;    /* 0x04 */
    uint32_t lim_hi;  /* 0x08 */
    uint32_t lim_lo;  /* 0x0C */
    uint32_t fault;   /* 0x10 */
    int16_t  ma;      /* 0x14 */
    uint16_t mv;      /* 0x16 */
    int8_t   temp;    /* 0x18 */
    uint8_t  cell;    /* 0x19 */
    uint8_t  spare;   /* 0x1A */
    uint8_t  flags;   /* 0x1B */
} Bmu;

#define BMU_ZERO 0x01u
#define BMU_LOW  0x02u
#define BMU_OVER 0x04u
#define BMU_SIGN 0x10u

uint32_t tag_word(const Bmu *b, uint32_t prev) {
    return ((uint32_t)b->cell << 24) | (((uint32_t)(int32_t)b->temp & 0x3FFu) << 8) | (prev & 0xFFu);
}

int32_t mv_mean(const int16_t *v, int8_t off) {
    return (v[0] + v[1] + v[2] + v[3] + off) / 4;
}

void e_add(Bmu *b, int32_t d) {
    int64_t e = (int64_t)(((uint64_t)b->e_hi << 32) | b->e_lo) + d;
    int64_t l = (int64_t)(((uint64_t)b->lim_hi << 32) | b->lim_lo);
    b->e_hi = (uint32_t)((uint64_t)e >> 32);
    b->e_lo = (uint32_t)e;
    b->flags = (uint8_t)((b->flags & ~BMU_OVER) | ((uint32_t)(e >= l) << 2));
}

/* n is at most 32. */
uint32_t bal_mask(const uint16_t *v, uint32_t n, int16_t lim) {
    uint32_t m = 0;
    for (uint32_t i = 0; i < n; i++) {
        if (v[i] == 0) break;
        if ((uint32_t)v[i] > (uint32_t)(int32_t)lim) m |= 1u << i;
    }
    return m;
}

void e_step(Bmu *b, uint32_t dt) {
    int64_t e = ((int64_t)b->ma * b->mv * dt) / 4096;
    uint64_t E = ((uint64_t)b->e_hi << 32) | b->e_lo;
    uint64_t t = E + (uint64_t)e;
    b->e_hi = (uint32_t)(t >> 32);
    b->e_lo = (uint32_t)t;
    b->flags = (uint8_t)((b->flags & ~BMU_SIGN) | ((((uint32_t)(E >> 32) ^ b->e_hi) >> 31) << 4));
}

int32_t soc_scale(int32_t x) {
    uint32_t s = (uint32_t)(x >> 31);
    int32_t y = (int32_t)((uint32_t)x + ((18u ^ s) - s));
    int32_t q = (int32_t)(((int64_t)y * 0x38E38E39) >> 35);
    if (q > 1000) q = 1000;
    if (q < -200) q = -200;
    return q;
}

int32_t fault_pack(Bmu *b, uint32_t w, uint32_t k) {
    uint32_t r = (w << (k & 31)) | (w >> ((32 - k) & 31));
    uint32_t low = r & (0u - r);
    int32_t idx = 31 - (int32_t)(low ? (uint32_t)__builtin_clz(low) : 32u);
    b->fault = (b->fault & 0x0FFFFFF0u) | (((r << 4) | (r >> 28)) & 0xF000000Fu);
    uint32_t m = (k & 32) ? 0u : w << (k & 31);  /* the bits of w left after the plain shift */
    b->flags = (uint8_t)((b->flags & ~(BMU_ZERO | BMU_LOW)) | (uint32_t)(m == 0) | ((uint32_t)(r < b->fault) << 1));
    return idx;
}
