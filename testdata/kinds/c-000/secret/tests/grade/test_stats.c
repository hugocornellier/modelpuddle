#undef NDEBUG
#include <assert.h>
#include "stats.h"

void test_max_first(void) {
    int values[] = {9, 1, 2};
    assert(stats_max(values, 3) == 9);
}

void test_max_last(void) {
    int values[] = {1, 2, 7};
    assert(stats_max(values, 3) == 7);
}

void test_max_negative(void) {
    int values[] = {-5, -3, -9};
    assert(stats_max(values, 3) == -3);
}
