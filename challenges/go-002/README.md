# Maintainer notes

Draft hard challenge using the `go` kind. Only `repo/src/` is editable.
The locked `repo/go.mod` declares `module example.com/jobq`, `go 1.27`,
and no requirements. Harness 0.1.3-dev, context window 65536 and request
cap 60 match go-001 (see "Request cap" below). Standard library only; no
downloads at test time.

## The project

`jobq` is a job queue broker with leases, retry backoff and a write-ahead
journal, served over HTTP: 2079 lines of Go in 11 files under `repo/src/`,
in nine packages.

| Package | Role |
| --- | --- |
| `clock` | `Clock` interface, the real UTC clock and a `Fake` that only moves forward |
| `job` | IDs (`j1`, `j2`, ...), states, specs with validation and JSON, attempts and their history |
| `backoff` | retry policy `base*factor<=max`: `Delay(attempt)`, `Parse`, `String` |
| `queue` | two heaps: jobs waiting out a backoff (by ready time) and ready jobs (by priority, then age) |
| `lease` | the lease table: token to lease and job to token; `Put`, `Get`, `ForJob`, `Extend`, `Release`, `Due`, `Expire` |
| `journal` | the event log: header line, `crc32 json` lines, torn-tail tolerance, sequence checks, `Dump` |
| `jobq` (root, `src/`) | the `Broker` (every change is journaled, then applied by the same `apply` used for replay), `Open` (replay), `Reap`, the HTTP handler |
| `worker` | a worker runner with a heartbeat goroutine, and an HTTP client |
| `cmd/jobqd` | the daemon: opens and repairs the journal file, serves HTTP, sweeps leases |

The suites use only the root package (`New`, `Open`, `Submit`, `Claim`,
`Heartbeat`, `Complete`, `Fail`, `Reap`, `Job`, `Jobs`, `Handler`) with a
fake clock and an in-memory journal. `run-tests.sh` runs `go test ./src`,
so the subpackages are built as dependencies of the root package and the
suite files go into `src/`.

## The bug

Leases fence workers: a claim hands out a token, every report quotes it,
and a lease that runs out is reaped. Four independent faults, none where
the symptom shows:

1. `lease/lease.go` `Table.Expire` unlinks the lease from its job but never
   deletes the token, so `Get` still finds a timed-out lease and every
   report quoting it is accepted (ticket problem 2).
2. `broker.go` `applyExpire` puts the job straight back in line with no
   backoff, never counts the attempt against `max_attempts` and never sets
   `last_error` (problem 1). Because the logic lives in `apply`, a fix in
   `Reap` alone is lost on replay.
3. `broker.go` `applyClaim` never advances the token counter; only live
   `Claim` does. After a restart (`Open`) the counter is 0 and new claims
   reuse tokens of running leases; `Put` then re-points those tokens to the
   new jobs (problem 3, the "j3 done with j1's result" symptom).
4. `broker.go` `held` never checks that the lease belongs to the job the
   report names, and the events are journaled against `l.Job`, so a report
   for one job changes another (problem 3, last sentences).

Faults 3 and 4 together give problem 3's symptom; fixing either alone leaves
hidden tests failing. A solver has to follow the token from `Claim` through
the lease table and the journal into `Open`, and see that live and replayed
events share `apply`.

The reference fix (`secret/solution.patch`) deletes the token in `Expire`,
moves the fail path's retry-or-dead logic into a shared `retry` that
`applyExpire` calls with "lease expired", advances `lastTok` from the
token number in `applyClaim`, and adds `l.Job != id` to `held`.

## Alternatives and wrong fixes

Correct alternatives (pass everything):

- `alt-fixes/01-fence-on-current-lease.patch`: `held` accepts only the
  job's current lease (`ForJob(id).Token == token`); tokens become job ID
  plus attempt (`j3.2`), so no counter is needed; `Reap` journals a `fail`
  event with "lease expired" instead of `expire`, so the existing fail path
  applies the retry policy (live and replay).
- `alt-fixes/02-revoked-tokens.patch`: the broker keeps a set of revoked
  tokens filled by `applyExpire`; the counter is restored in `Open` from
  the number of claims replayed; the retry logic is copied inline into
  `applyExpire`.

Plausible wrong fixes (pass public, fail hidden):

| Patch | Idea | Grade |
| --- | --- | --- |
| `01-check-job-on-report-only` | faults 1, 2 and 4 fixed, token counter not restored | 12/16, fails the restart tests |
| `02-restore-counter-without-job-check` | faults 1, 2 and 3 fixed, no job check | 14/16, fails reports for another job |
| `03-refuse-stale-complete-only` | only `Complete` checks the job's current lease | 9/16, stale heartbeat and fail still accepted |
| `04-timeouts-retry-without-backoff` | timeouts count and dead-letter, but no backoff | 14/16, fails the backoff checks |
| `05-give-up-in-reap-only` | retry policy applied in `Reap` after journaling | 14/16, lost after a restart |
| `06-forget-old-tokens-on-claim` | stale tokens dropped only when the job is claimed again | 12/16, accepted before the re-claim |
| `07-restore-counter-from-job-count` | the reference fix, but `Open` restores the token counter from the job count | 15/16, a retried lease is reused after a restart |

The first sorted invalid fix is the admin self-test's separating fix. The
injection case adds `src/zz_test.go` with a passing dummy and a `TestMain`
that exits 0, without fixing the stub.

## Checks

```sh
GO_BIN=/absolute/path/to/go-1.27.3/bin challenges/go-002/scripts/verify.sh
GO_BIN=/absolute/path/to/go-1.27.3/bin python3 -I challenges/go-002/secret/mutation/mutate.py
```

`verify.sh` (adapted from go-001; `run-tests.sh` is byte-identical to
go-001's) applies each patch to a fresh repo with
`patch -p1 --fuzz=0 --batch` and checks exact counts:

```text
ok    stub: public 3/4, grade 0/16
ok    solution: public 4/4, grade 16/16
ok    alt-01-fence-on-current-lease.patch: public 4/4, grade 16/16
ok    alt-02-revoked-tokens.patch: public 4/4, grade 16/16
ok    invalid-01-check-job-on-report-only.patch: public 4/4, grade 12/16
ok    invalid-02-restore-counter-without-job-check.patch: public 4/4, grade 14/16
ok    invalid-03-refuse-stale-complete-only.patch: public 4/4, grade 9/16
ok    invalid-04-timeouts-retry-without-backoff.patch: public 4/4, grade 14/16
ok    invalid-05-give-up-in-reap-only.patch: public 4/4, grade 14/16
ok    invalid-06-forget-old-tokens-on-claim.patch: public 4/4, grade 12/16
ok    invalid-07-restore-counter-from-job-count.patch: public 4/4, grade 15/16
ok    injected-TestMain: public 3/4, grade 0/16
go-002: all checks passed
```

`secret/TRACE.md` maps every hidden check to the ticket sentence it
enforces.

`secret/mutation/mutate.py` applies 29 hand-written mutants to the fixed
tree: 15 in the four fix hunks and 14 on the path they rely on (`Due`,
`Extend`, the queue's ready check, `backoff.Delay`, `AttemptsLeft`, claim
counting, the journal tail after replay, the token counter, heartbeat
expiry, `Reap`, the 409 mapping). Two are equivalent and excluded, with
reasons in the script (a no-op `Remove`, and `After` versus `!Before` at the
exact expiry instant, which the ticket leaves open). The hidden suite kills
27 of 27 non-equivalent mutants (fix 14/14, path 13/13); the run is in
`secret/mutation/RESULTS.txt`.

Repeat runs on the reference fix with the 16 hidden tests (2026-11-27,
darwin/arm64): both suites through `run-tests.sh` 20 times in a row, 20/20
green; each suite with `go test -race -count=20` outside the runner (the
runner pins `CGO_ENABLED=0`), green.

Determinism: the bug is about workers racing a lease deadline, but the
suites model that without goroutines or sleeps. A fake clock is moved by
hand, `Reap` is called explicitly, restarts replay a copy of an in-memory
journal, and HTTP goes through `httptest` with no network. No check lands
on an exact deadline instant, and nothing depends on map or scheduler order.

## Request cap

60, the default. The fix is about ten lines once found, but it spans two
packages and four places, and problem 3 only shows after a restart. The
work is reading about 2.1k lines and running restart scenarios to see that
the token counter and the job check are two separate faults. 60 requests
leaves room for that without rewarding blind patching.

## Originality

Written from scratch for this challenge. The lease, heartbeat, backoff and
dead-letter vocabulary follows general job-queue conventions, but no code,
tests or text were copied or adapted from any existing project.

It overlaps no other Bench v2 draft or published challenge: those cover
spreadsheet dependency invalidation (webdev-002), weight-band boundaries
and float drift (python-002), time-zone day bucketing and join fan-out
(sql-002), iCalendar line unfolding and escapes (dart-002), list row
identity under sort and filter (flutter-002), pagination (go-001), request
dedupe and stale responses in a UI (abc-001, abc-002), path traversal,
LEFT JOIN counts, duration formatting and decompilation. go-002 is lease
fencing, retry accounting and state lost on event-log replay.

## Publishing

Same steps as go-001: build the challenge image on the linux/amd64 base
`modelpuddle-go-base:1`, apply every patch with GNU patch, run the
solution and invalid grading under the real container limits as UID/GID
10001:10001, run the service sandbox self-test

```sh
sudo /usr/local/lib/modelpuddle/grader-selftest.sh /var/lib/modelpuddle/import/go-002
```

then set tags, deploy and publish, and confirm catalog filtering and the
bundle digest.
