// extern "C" wrappers for tests/public/test_track.py (called by runner/host).
#include <cstdint>

#include "track.h"

extern "C" {
uint32_t t_track_check(uint32_t check, const uint8_t* p, int32_t n) { return track_check(check, p, n); }
int32_t t_track_put(Track* t, uint8_t* out, int32_t value) { return track_put(t, out, value); }
int32_t t_track_get(Track* t, const uint8_t* in, int32_t* value) { return track_get(t, in, value); }
}
