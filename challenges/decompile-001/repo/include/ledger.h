// ledger.h: a small balance ledger with a ring of recent postings.
// Function addresses are in reference/functions.tsv.
#pragma once
#include <cstdint>

struct Ledger {
    int32_t balance;     // 0x00
    uint32_t flags;      // 0x04  LEDGER_* bits
    int32_t count;       // 0x08  postings since init
    uint32_t head;       // 0x0c  next slot of recent[] to write
    int32_t recent[8];   // 0x10  the last amounts posted
};
static_assert(sizeof(Ledger) == 0x30, "Ledger layout");

enum : uint32_t {
    LEDGER_OPEN = 1u,
    LEDGER_LOCKED = 2u,
    LEDGER_OVERDRAWN = 4u,
};

void ledger_init(Ledger* l);
int32_t ledger_post(Ledger* l, int32_t amount);
int32_t ledger_sum_recent(const Ledger* l, int32_t n);
int32_t ledger_tier(int32_t balance);
uint32_t ledger_toggle_lock(Ledger* l);
uint32_t ledger_checksum(const Ledger* l);
