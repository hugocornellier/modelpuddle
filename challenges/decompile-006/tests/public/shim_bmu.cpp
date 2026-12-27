// extern "C" wrappers for tests/public/test_bmu.py (called by runner/host). Narrow arguments
// travel as 32-bit values and are narrowed here, as the PowerPC caller does.
#include <cstdint>

#include "bmu.h"

extern "C" {
uint32_t t_tag_word(const Bmu* b, uint32_t prev) { return tag_word(b, prev); }
uint32_t t_mv_mean(const uint16_t* v, uint32_t off) { return (uint32_t)mv_mean(v, (int8_t)off); }
uint32_t t_e_add(Bmu* b, uint32_t d) { e_add(b, (int32_t)d); return 0; }
uint32_t t_bal_mask(const uint16_t* v, uint32_t n, uint32_t lim) { return bal_mask(v, n, (int16_t)lim); }
uint32_t t_e_step(Bmu* b, uint32_t dt) { e_step(b, dt); return 0; }
uint32_t t_soc_scale(uint32_t x) { return (uint32_t)soc_scale((int32_t)x); }
uint32_t t_fault_pack(Bmu* b, uint32_t w, uint32_t k) { return (uint32_t)fault_pack(b, w, k); }
}
