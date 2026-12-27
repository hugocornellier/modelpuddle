// extern "C" wrappers for tests/public/test_station.py (called by runner/host). Narrow
// arguments travel as 32-bit values and are narrowed here, as the PowerPC caller does.
#include <cstdint>

#include "station.h"

extern "C" {
uint32_t t_acc_add(Acc* a, int32_t v) { acc_add(a, v); return 0; }
int32_t t_avg4(const int16_t* p) { return avg4(p); }
uint32_t t_crc8(const uint8_t* p, uint32_t n) { return crc8(p, n); }
uint32_t t_minmax(Acc* a, int32_t v) { minmax(a, (int16_t)v); return 0; }
uint32_t t_pack(uint32_t hi, uint32_t lo, uint32_t flags) { return pack((uint8_t)hi, (uint8_t)lo, flags); }
}
