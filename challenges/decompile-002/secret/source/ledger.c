/* ledger.c: a small balance ledger with a ring of recent postings.
 * Copyright (c) 2026 ModelPuddle. MIT licence. Written for the decompile-001 challenge. */
#include <stdint.h>

typedef struct Ledger {
    int32_t balance;     /* 0x00 */
    uint32_t flags;      /* 0x04 */
    int32_t count;       /* 0x08  postings since init */
    uint32_t head;       /* 0x0c  next slot of recent[] to write */
    int32_t recent[8];   /* 0x10  the last amounts posted, newest before head */
} Ledger;                /* 0x30 bytes */

enum {
    LEDGER_OPEN = 1u,
    LEDGER_LOCKED = 2u,
    LEDGER_OVERDRAWN = 4u
};

void ledger_init(Ledger *l) {
    l->balance = 0;
    l->flags = LEDGER_OPEN;
    l->count = 0;
    l->head = 0;
    for (int i = 0; i < 8; i++) {
        l->recent[i] = 0;
    }
}

int32_t ledger_post(Ledger *l, int32_t amount) {
    if (l->flags & LEDGER_LOCKED) {
        return -1;
    }
    l->balance += amount;
    l->recent[l->head & 7u] = amount;
    l->head = (l->head + 1u) & 7u;
    l->count += 1;
    if (l->balance < 0) {
        l->flags |= LEDGER_OVERDRAWN;
    } else {
        l->flags &= ~LEDGER_OVERDRAWN;
    }
    return l->balance;
}

int32_t ledger_sum_recent(const Ledger *l, int32_t n) {
    if (n > 8) {
        n = 8;
    }
    if (n > l->count) {
        n = l->count;
    }
    int32_t sum = 0;
    uint32_t slot = l->head;
    for (int32_t i = 0; i < n; i++) {
        slot = (slot + 7u) & 7u;
        sum += l->recent[slot];
    }
    return sum;
}

int32_t ledger_tier(int32_t balance) {
    if (balance < 0) {
        return -1;
    }
    if (balance < 100) {
        return 0;
    }
    if (balance < 1000) {
        return 1;
    }
    if (balance < 10000) {
        return 2;
    }
    if (balance < 100000) {
        return 3;
    }
    return 4;
}

uint32_t ledger_toggle_lock(Ledger *l) {
    l->flags ^= LEDGER_LOCKED;
    return (l->flags & LEDGER_LOCKED) != 0;
}

uint32_t ledger_checksum(const Ledger *l) {
    uint32_t h = 2166136261u;
    h = (h ^ (uint32_t)l->balance) * 16777619u;
    h = (h ^ l->flags) * 16777619u;
    h = (h ^ (uint32_t)l->count) * 16777619u;
    for (int i = 0; i < 8; i++) {
        h = (h ^ (uint32_t)l->recent[i]) * 16777619u;
    }
    return h;
}
