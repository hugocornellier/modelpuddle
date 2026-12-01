// track.h: a delta codec for a stream of sensor readings. Each reading is stored as the
// zigzag-coded difference from the previous one, seven bits per byte, low bits first.
// Function addresses are in reference/functions.tsv.
#pragma once
#include <cstdint>

struct Track {
    int32_t last;    // 0x00  previous reading, the base of the next delta
    uint32_t check;  // 0x04  running check word over every byte written or read
    uint16_t count;  // 0x08  readings written or read
    uint8_t flags;   // 0x0A  TRACK_* bits
    uint8_t spare;   // 0x0B
};
static_assert(sizeof(Track) == 12, "Track layout");

enum : uint32_t {
    TRACK_BAD = 1u,
    TRACK_WRAP = 2u,
};

uint32_t track_check(uint32_t check, const uint8_t* p, int32_t n);
int32_t track_put(Track* t, uint8_t* out, int32_t value);
int32_t track_get(Track* t, const uint8_t* in, int32_t* value);
