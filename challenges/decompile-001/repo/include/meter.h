// meter.h: a small bounded counter with an enable flag.
// Function addresses are in reference/functions.tsv.
#pragma once
#include <cstdint>

struct Meter {
    int32_t value;   // 0x00
    int32_t limit;   // 0x04
    uint32_t flags;  // 0x08  METER_* bits
};
static_assert(sizeof(Meter) == 12, "Meter layout");

enum : uint32_t {
    METER_ENABLED = 1u,
    METER_FULL = 2u,
};

void meter_reset(Meter* m);
int32_t meter_add(Meter* m, int32_t amount);
int32_t meter_remaining(const Meter* m);
uint32_t meter_is_full(const Meter* m);
int32_t meter_level(const Meter* m);
