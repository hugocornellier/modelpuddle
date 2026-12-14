// station.h: sample handling for a small weather station. Five independent functions over
// one accumulator struct and raw sensor buffers. Addresses are in reference/functions.tsv.
#pragma once
#include <cstdint>

struct Acc {
    uint32_t hi;     // 0x00  high word of the 64-bit running total
    uint32_t lo;     // 0x04  low word of the running total
    uint16_t n;      // 0x08  samples added
    int16_t min;     // 0x0A  lowest sample seen
    int16_t max;     // 0x0C  highest sample seen
    uint8_t flags;   // 0x0E  ACC_* bits
    uint8_t spare;   // 0x0F
    uint32_t limit;  // 0x10  alarm threshold
};
static_assert(sizeof(Acc) == 20, "Acc layout");

enum : uint32_t {
    ACC_WRAP = 0x01u,
    ACC_HIGH = 0x20u,
};

void acc_add(Acc* a, int32_t v);
int32_t avg4(const int16_t* p);
uint32_t crc8(const uint8_t* p, uint32_t n);
void minmax(Acc* a, int16_t v);
uint32_t pack(uint8_t hi, uint8_t lo, uint32_t flags);
