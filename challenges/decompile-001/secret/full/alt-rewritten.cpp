// meter.cpp: translate each function from the PowerPC code in reference/.
#include "meter.h"

void meter_reset(Meter* m) {
    m->flags = METER_ENABLED;
    m->value = 0;
}

int32_t meter_add(Meter* m, int32_t amount) {
    if ((m->flags & METER_ENABLED) == 0) {
        return m->value;
    }
    int32_t next = m->value + amount;
    m->value = next;
    if (next >= m->limit) {
        m->flags = m->flags | METER_FULL;
    }
    return next;
}

int32_t meter_remaining(const Meter* m) {
    int32_t left = m->limit - m->value;
    return left > 0 ? left : 0;
}

uint32_t meter_is_full(const Meter* m) {
    return (m->flags & METER_FULL) ? 1u : 0u;
}

int32_t meter_level(const Meter* m) {
    if (m->value > 0) {
        return m->value < m->limit ? 1 : 2;
    }
    return 0;
}
