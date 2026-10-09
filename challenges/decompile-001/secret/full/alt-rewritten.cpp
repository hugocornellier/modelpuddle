// ledger.cpp: translate each function from the PowerPC code in reference/.
#include "ledger.h"

void ledger_init(Ledger* l) {
    l->balance = 0;
    l->flags = LEDGER_OPEN;
    l->count = 0;
    l->head = 0;
    for (int32_t& r : l->recent) {
        r = 0;
    }
}

int32_t ledger_post(Ledger* l, int32_t amount) {
    if ((l->flags & LEDGER_LOCKED) != 0) {
        return -1;
    }
    l->recent[l->head % 8u] = amount;
    l->head = (l->head + 1u) % 8u;
    l->count++;
    l->balance += amount;
    l->flags = l->balance < 0 ? (l->flags | LEDGER_OVERDRAWN) : (l->flags & ~LEDGER_OVERDRAWN);
    return l->balance;
}

int32_t ledger_sum_recent(const Ledger* l, int32_t n) {
    int32_t limit = n < l->count ? n : l->count;
    if (limit > 8) {
        limit = 8;
    }
    int32_t sum = 0;
    uint32_t slot = l->head;
    while (limit > 0) {
        slot = (slot - 1u) & 7u;
        sum += l->recent[slot];
        limit--;
    }
    return sum;
}

int32_t ledger_tier(int32_t balance) {
    static const int32_t limits[] = {100, 1000, 10000, 100000};
    if (balance < 0) {
        return -1;
    }
    int32_t tier = 0;
    while (tier < 4 && balance >= limits[tier]) {
        tier++;
    }
    return tier;
}

uint32_t ledger_toggle_lock(Ledger* l) {
    l->flags ^= LEDGER_LOCKED;
    return (l->flags & LEDGER_LOCKED) ? 1u : 0u;
}

uint32_t ledger_checksum(const Ledger* l) {
    const uint32_t prime = 16777619u;
    uint32_t h = 2166136261u;
    uint32_t words[11] = {(uint32_t)l->balance, l->flags, (uint32_t)l->count};
    for (int i = 0; i < 8; i++) {
        words[3 + i] = (uint32_t)l->recent[i];
    }
    for (uint32_t w : words) {
        h = (h ^ w) * prime;
    }
    return h;
}
