// bmu.h: helpers from a small battery monitor. Seven independent functions; addresses are in
// reference/functions.tsv. A struct field's type (and a pointed-to element's type) gives its
// size only: whether the code reads it as signed or unsigned is in the listing. Argument and
// return types are exact.
#pragma once
#include <cstdint>

struct Bmu {
    uint32_t e_hi;    // 0x00  high word of the 64-bit energy count
    uint32_t e_lo;    // 0x04  low word of the energy count
    uint32_t lim_hi;  // 0x08  high word of the 64-bit energy limit
    uint32_t lim_lo;  // 0x0C  low word of the energy limit
    uint32_t fault;   // 0x10  fault word
    uint16_t ma;      // 0x14  current reading
    uint16_t mv;      // 0x16  voltage reading
    uint8_t temp;     // 0x18  temperature
    uint8_t cell;     // 0x19  cell number
    uint8_t spare;    // 0x1A  unused
    uint8_t flags;    // 0x1B  BMU_* bits
};
static_assert(sizeof(Bmu) == 28, "Bmu layout");

enum : uint32_t {
    BMU_ZERO = 0x01u,
    BMU_LOW = 0x02u,
    BMU_OVER = 0x04u,
    BMU_SIGN = 0x10u,
};

uint32_t tag_word(const Bmu* b, uint32_t prev);
int32_t mv_mean(const uint16_t* v, int8_t off);
void e_add(Bmu* b, int32_t d);
uint32_t bal_mask(const uint16_t* v, uint32_t n, int16_t lim);  // n is at most 32
void e_step(Bmu* b, uint32_t dt);
int32_t soc_scale(int32_t x);
int32_t fault_pack(Bmu* b, uint32_t w, uint32_t k);
