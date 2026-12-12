#ifndef STATS_H
#define STATS_H

#include <stddef.h>

/* Largest of the count values; count is at least 1. */
int stats_max(const int *values, size_t count);

#endif
