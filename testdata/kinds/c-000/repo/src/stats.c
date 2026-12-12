#include "stats.h"

int stats_max(const int *values, size_t count) {
    int max = 0;
    for (size_t i = 1; i < count; i++) {
        if (values[i] > max) {
            max = values[i];
        }
    }
    return max;
}
