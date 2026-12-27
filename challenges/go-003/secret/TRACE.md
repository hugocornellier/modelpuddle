# go-003 hidden test trace

Every hidden test in `secret/tests/grade/gateway_test.go`, each check in it,
and the ticket sentence (`description.md`) it enforces. Nothing is checked
that the ticket does not state. Behaviour the untouched code already gets
right (rule matching, the API key header, one bucket per client and rule,
the 429 body's error and rule fields, the burst itself) is used as given,
never re-specified.

Ticket sentences, numbered:

- T1 "A bucket must earn one token per interval (1s for 60/min, 6s for 10/min) however often the client asks in between:"
- T2 "refused requests and the sweep must not delay the next token,"
- T3 "and each token is let through on the client's first request after it comes back."
- T4 "Tokens stop at burst, and time a bucket spends full earns nothing: once a full bucket is taken from, its next token comes one interval later."
- T5 "Retry-After (the header, and retry_after in the 429 body) must be the time until the refused request would be let through, in whole seconds rounded up, so a client that retries after exactly Retry-After seconds gets in."

The symptom above them (a client retrying every 700ms is refused for as long
as it keeps retrying) is TestRetryEvery700ms.

Rig: the public test config (search 60/min burst 5; export POST 10/min burst
4 cost 2), a fake clock from 2026-03-02 09:00 UTC moved only with `Set`, an
upstream that answers 200. `send` checks that every 429 carries a numeric
Retry-After equal to the body's retry_after (T5 "the header, and
retry_after"). `allow(n)` expects n requests let through and the next one
refused. Every request instant is at least 50ms away from a token's arrival,
except one search at 0.999s (1ms early, still refused with Retry-After 1)
and the instants T5 names itself: a retry after exactly Retry-After seconds,
and a wait of exactly a whole number of seconds that rounding up must leave
alone.

| Hidden test | Public | What it checks | Ticket |
| --- | --- | --- | --- |
| TestRetryEvery700ms | no | after the burst, a retry every 700ms from 0.75s to 20.35s is let through exactly when a new whole second has passed since the last token it got, 20 times in 20s | T1, T2, T3 |
| TestRefusedRequestsDoNotDelay | no | refused at 0.3, 0.6 and 0.9s (Retry-After 1), let through at 1.1s, refused at 1.2 and 1.9s, let through at 2.05s | T2, T3, T5 |
| TestSweepDoesNotDelay | no | sweeps at 0.2, 0.4, 0.8 and 1.9s: still refused at 0.9 and 1.95s, let through at 1.1 and 2.05s; a bucket dropped while idle comes back with just its burst (Retry-After 1 after it); a bucket one token short of full survives a sweep and gives only the 4 tokens it has | T2, T4, T5 |
| TestPartialRefill | no | 2.5s after the burst: 2 tokens, then Retry-After 1; let through at 3.1s, refused at 3.2s, let through at 4.05s (the half second already earned counts) | T1, T3, T5 |
| TestFullBucketEarnsNothing | no | one search at 0, full from 1s; at 3.7s the 5-token burst, then refused at 4.5s (Retry-After 1), let through at 4.8s; the same at 60.3s; for export (6s) one at 61.4s, exactly full at 73.4s, emptied at 76.4s: refused at 81.4s with Retry-After 7, let through at 88.9s | T4, T5, T1 |
| TestTokensStopAtBurst | no | an hour and 0.3s idle gives the burst and no more (Retry-After 1 after 5 searches), and the 0.3s spent full earns nothing (refused at 1.1s after it, let through at 1.4s); 2 exports, then an hour and 3.1s later 2 more and Retry-After 12 | T4, T5, T3 |
| TestRetryAfterRoundsUp | no | search 0.2s and 0.999s after the burst: Retry-After 1; export waits of 11, 8.5, 6.1, 5.9, 2.1, exactly 2 and 0.05s give 11, 9, 7, 6, 3, 2 and 1; at 12s the export is let through | T5, T1 |
| TestRetryAfterIsWhenAllowed | no | export refused at 3.5s with 9, refused at 11.5s with 1, let through at 12.5s; refused at 15s with 9 and let through exactly 9s later | T5 |
| TestClientsAndRulesSeparate | no | two clients and two rules drained in turn: 1.5s later each search bucket has its own token, a fresh client still gets its export burst, alice's export Retry-After is 11 | T1, T5 |

Public tests (`tests/public/gateway_test.go`), for reference: the burst then
a 429 with Retry-After 1 and another key let through, a retry every 500ms let
through once a second (the only one the stub fails), Retry-After 1 at 0.2s
after the burst, and an hour of idling refilling just the burst.

Not checked, because the ticket does not ask for it: X-RateLimit-Remaining
and X-RateLimit-Limit, the debug endpoint, Buckets() and the sweep's count,
config parsing, client IP and proxy handling, and a clock that steps back.
