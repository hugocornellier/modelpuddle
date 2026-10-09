// extern "C" wrappers for tests/public/test_ledger.py (ctypes).
#include <cstdint>

#include "ledger.h"

extern "C" {
void t_ledger_init(Ledger* l) { ledger_init(l); }
int32_t t_ledger_post(Ledger* l, int32_t amount) { return ledger_post(l, amount); }
int32_t t_ledger_sum_recent(const Ledger* l, int32_t n) { return ledger_sum_recent(l, n); }
int32_t t_ledger_tier(int32_t balance) { return ledger_tier(balance); }
uint32_t t_ledger_toggle_lock(Ledger* l) { return ledger_toggle_lock(l); }
uint32_t t_ledger_checksum(const Ledger* l) { return ledger_checksum(l); }
}
