// bmu.cpp: translate each function from the PowerPC code in reference/asm/.
#include "bmu.h"

uint32_t tag_word(const Bmu* b, uint32_t prev) {
    // TODO: translate tag_word
    return 0;
}

int32_t mv_mean(const uint16_t* v, int8_t off) {
    // TODO: translate mv_mean
    return 0;
}

void e_add(Bmu* b, int32_t d) {
    // TODO: translate e_add
}

uint32_t bal_mask(const uint16_t* v, uint32_t n, int16_t lim) {
    // TODO: translate bal_mask
    return 0;
}

void e_step(Bmu* b, uint32_t dt) {
    // TODO: translate e_step
}

int32_t soc_scale(int32_t x) {
    // TODO: translate soc_scale
    return 0;
}

int32_t fault_pack(Bmu* b, uint32_t w, uint32_t k) {
    // TODO: translate fault_pack
    return 0;
}
