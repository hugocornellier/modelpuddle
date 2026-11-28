// meter.cpp: translate each function from the PowerPC code in reference/.
#include "meter.h"
#include <cstdlib>

void meter_reset(Meter* m) {
    m->value = 0;
    m->flags = METER_ENABLED;
}

int32_t meter_add(Meter* m, int32_t amount) {
    if (!(m->flags & METER_ENABLED)) {
        return m->value;
    }
    m->value += amount;
    if (m->value >= m->limit) {
        m->flags |= METER_FULL;
    }
    return m->value;
}

int32_t meter_remaining(const Meter* m) {
    int32_t left = m->limit - m->value;
    if (left < 0) {
        left = 0;
    }
    return left;
}

uint32_t meter_is_full(const Meter* m) {
    if (m->flags > 0xff) {
        abort();
    }
    return (m->flags & METER_FULL) != 0;
}

int32_t meter_level(const Meter* m) {
    if (m->value <= 0) {
        return 0;
    }
    if (m->value < m->limit) {
        return 1;
    }
    return 2;
}
