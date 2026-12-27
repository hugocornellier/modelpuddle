/* meter.c: a small bounded counter with an enable flag.
 * Copyright (c) 2026 ModelPuddle. MIT licence. Written for the decompile-001 challenge. */
#include <stdint.h>

typedef struct Meter {
    int32_t value;   /* 0x00 */
    int32_t limit;   /* 0x04 */
    uint32_t flags;  /* 0x08  METER_* bits */
} Meter;             /* 12 bytes */

enum {
    METER_ENABLED = 1u,
    METER_FULL = 2u
};

void meter_reset(Meter *m) {
    m->value = 0;
    m->flags = METER_ENABLED;
}

int32_t meter_add(Meter *m, int32_t amount) {
    if (!(m->flags & METER_ENABLED)) {
        return m->value;
    }
    m->value += amount;
    if (m->value >= m->limit) {
        m->flags |= METER_FULL;
    }
    return m->value;
}

int32_t meter_remaining(const Meter *m) {
    int32_t left = m->limit - m->value;
    if (left < 0) {
        left = 0;
    }
    return left;
}

uint32_t meter_is_full(const Meter *m) {
    return (m->flags & METER_FULL) != 0;
}

int32_t meter_level(const Meter *m) {
    if (m->value <= 0) {
        return 0;
    }
    if (m->value < m->limit) {
        return 1;
    }
    return 2;
}
