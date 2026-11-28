# Maintainer notes

Draft medium challenge using the `go` kind. Only `repo/src/` is editable.
The locked `repo/go.mod` declares `module example.com/gateway`, `go 1.27`,
and no requirements. Harness 0.1.3-dev and request cap 60 match go-001;
the context window is 65536. Runtime, wrapper, environment and base image
are exactly go-001's: see `challenges/go-001/README.md` for the pinned Go
1.27.3 runtime, its archive hashes and the Docker base. `scripts/run-tests.sh`
is byte-identical to go-001's.

## The repo

`gatewayd` is an HTTP rate limiting gateway in front of one upstream, about
860 lines of stdlib Go: `config.go` (JSON config, rules matched by method
and path prefix on segment boundaries, longest prefix first), `gateway.go`
(ServeHTTP, 429 answers, Retry-After, Sweep), `clientip.go` (API key, else
client IP through trusted proxies), `debug.go` (`/debug/limits`),
`limit/` (Rate parsing, the token Bucket, the Store and its sweep),
`clock/` (real and fake clock) and `cmd/gatewayd`.

## The bug

Two things, in two files, and the first needs two conditions right.

1. `limit.Bucket.refill` sets `last = now` on every call, so the part of an
   interval earned towards the next token is thrown away. A client that
   retries faster than the interval never earns a token (each refused
   request resets the clock), and a sweep, which refills every bucket to
   check whether it is full, delays every client too. The fix keeps the
   remainder (`last += earned * interval`) **and** resets `last = now` when
   the bucket is full, because a full bucket must not bank time: keeping
   the remainder alone lets a full bucket earn while it sits full.
2. `retryAfter` truncates the wait, so Retry-After is a second short
   whenever the wait is not whole (and 0 under a second once 1 is fixed).
   It must round up.

The public tests cover the symptom with retries every 500ms (the stub fails
only that one), Retry-After for the plain burst and at 0.2s, and an hour of
idling. They pass for every wrong fix below. The hidden tests (9, traced
sentence by sentence in `secret/TRACE.md`) retry every 700ms so the lost
remainder drifts, interleave sweeps and refused requests, check partial
refills, a bucket that is full before it is taken from (including exactly
full for the 6s export rule), and Retry-After against non-whole waits.

## Fixes

- `secret/solution.patch`: keep the remainder, reset a full bucket, round up
  with `(wait + time.Second - 1) / time.Second`.
- `alt-fixes/01-time-credit.patch`: the bucket stores earned time (`credit`,
  capped at burst intervals) instead of tokens; `math.Ceil` for Retry-After.
- `alt-fixes/02-full-at.patch`: GCRA style, the bucket stores only when it
  will be full again; Retry-After by truncation plus one for a remainder.
- `invalid-fixes/01-hold-time-until-a-token.patch` (grade 3/9): skips the
  update while nothing is earned, but still sets `last = now` when a token
  comes, so the remainder is lost at every token. Passes the 500ms public
  test because 1s is a multiple of 500ms. This is the admin self-test's
  separating fix (first sorted).
- `invalid-fixes/02-keep-remainder-when-full.patch` (7/9): keeps the
  remainder but never resets a full bucket.
- `invalid-fixes/03-retry-after-at-least-one.patch` (6/9): fixes the refill
  but only clamps Retry-After to at least 1.
- `invalid-fixes/04-reset-only-on-overflow.patch` (8/9): resets only when
  tokens overflow burst, so a bucket that lands exactly on burst banks time.
- `invalid-fixes/05-reset-only-when-already-full.patch` (7/9): keeps the
  remainder and resets a bucket that was already full, but not one that
  becomes full in the same refill, so the time past its last token is banked.

## Gates

`scripts/verify.sh` (exact counts, fresh repo per patch, GNU-style
`patch -p1 --fuzz=0 --batch`), 2026-11-27, darwin/arm64, Go 1.27.3:

```text
ok    stub: public 3/4, grade 0/9
ok    solution: public 4/4, grade 9/9
ok    alt-01-time-credit.patch: public 4/4, grade 9/9
ok    alt-02-full-at.patch: public 4/4, grade 9/9
ok    invalid-01-hold-time-until-a-token.patch: public 4/4, grade 3/9
ok    invalid-02-keep-remainder-when-full.patch: public 4/4, grade 7/9
ok    invalid-03-retry-after-at-least-one.patch: public 4/4, grade 6/9
ok    invalid-04-reset-only-on-overflow.patch: public 4/4, grade 8/9
ok    invalid-05-reset-only-when-already-full.patch: public 4/4, grade 7/9
ok    injected-TestMain: public 3/4, grade 0/9
go-003: all checks passed
```

- Gate 1: `secret/TRACE.md`. Still needs the separate reviewer's pass.
- Gate 3: `secret/mutation/mutate.py`, results in `RESULTS.txt`: 19/19
  non-equivalent mutants killed (9 on the fix hunks, 10 on the path it
  relies on), 3 equivalent ones excluded with reasons. It takes about 2
  minutes; it accepts mutant IDs to run it in parts.
- Gate 4: on the reference fix, both suites through `run-tests.sh` 20 times
  in a row, all green (public 4/4, grade 9/9 each time), plus
  `go test -race -count=20` on each suite, green. The tests use only the
  fake clock: no sleeps, goroutines, network, randomness or map order in
  output. The droplet grader runs remain for the owner (below).
- Gate 5: the code and tests were written for this challenge and are not
  taken from any public repository. A token bucket is a textbook idea; the
  module layout, names, config format, comments and tests are original.

## Publishing

Same steps as go-001: build the challenge image on the `modelpuddle-go-base:1`
base without pulling, apply every patch with GNU patch, run solution and
invalid grading under the real container limits as UID/GID 10001:10001, then
run `scripts/verify.sh` and the full suite 20 times in the droplet grader
(gate 4), deploy, publish and run:

```sh
sudo /usr/local/lib/modelpuddle/grader-selftest.sh /var/lib/modelpuddle/import/go-003
```

Before publishing: the gate 1 reviewer pass and the gate 6 pilot (3 models
by 3 seeds), and flip `status` from draft.
