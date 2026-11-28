// extern "C" wrappers for tests/public/test_meter.py (called by runner/host).
#include <cstdint>

#include "meter.h"

extern "C" {
void t_meter_reset(Meter* m) { meter_reset(m); }
int32_t t_meter_add(Meter* m, int32_t amount) { return meter_add(m, amount); }
int32_t t_meter_remaining(const Meter* m) { return meter_remaining(m); }
uint32_t t_meter_is_full(const Meter* m) { return meter_is_full(m); }
int32_t t_meter_level(const Meter* m) { return meter_level(m); }
}
