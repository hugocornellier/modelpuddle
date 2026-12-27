# Maintainer notes

Draft medium challenge using the `ruby` kind (Ruby 4.0.9, minitest 6.0.0, no
other gems, offline). Only `repo/src/` is editable. Harness 0.1.3-dev,
request cap 60 and context window 65536 match go-003. Runtime, wrapper and
base image are the kind's own: the CLI-managed Ruby 4.0.9 runtime locally and
`modelpuddle-ruby-base:1` (`server/deploy/ruby-base.Dockerfile`) in the
grader. `scripts/run-tests.sh` is byte-identical to
`testdata/kinds/ruby-000/scripts/run-tests.sh`. The grade suite holds a copy
of the public file (`secret/tests/grade/test_moorline.rb`); keep the two
identical if either changes.

## The repo

1056 lines of plain Ruby (762 without blanks and comments), in two parts:

- `moorline/` is a small HTTP/1.1 request reader with no sockets. A
  `Connection` is fed one network read at a time with `feed(data)`. It returns
  a `Request` once one is complete and raises typed errors (`BadRequest` 400,
  `PayloadTooLarge` 413, `HeaderTooLarge` 431, and others). The parts are
  `request_head.rb` (request line, headers, framing and TE/CL rules),
  `line_reader.rb` (CRLF lines held across reads, with a limit), `fixed_body.rb`,
  `chunked_body.rb`, `limits.rb`, `headers.rb`, `request.rb`, and a `Session`
  that turns errors into responses and closes, with `Router` and `Response`.
- `tidewell/` is a tide-gauge base station built on it: `IngestApp`
  (POST /v1/readings with CSV readings, plus status, latest and range queries),
  `Readings` and the `Store`.

## The bug

`ChunkedBody#start_chunk` handles three cases:

- The whole chunk and its two ending bytes are in this read. It checks that
  they are CR LF.
- Everything but the final LF is in this read.
- The read ends inside the data.

The last two leave `@owed` (the data still to come plus the ending) to
`read_owed`, which consumes the owed bytes but never looks at the ending
bytes. The CR-only case never checks its CR either. So a chunk whose data is
followed by anything other than CR LF is rejected only when the chunk ends
inside one read. The ticket's gauges send the same bytes over a slow link,
where reads end mid-chunk, and get 200.

The fix (`secret/solution.patch`, 12 lines added, 1 removed) adds a helper,
`check_ending(buf, at, count, ending_owed)`. It compares the ending bytes
present in a read against the matching slice of CR LF, at the offset given
by how many ending bytes were still owed. `read_owed` and the CR-only branch
both call it.

The bug is modelled on a published HTTP server fix (an unchecked chunk ending
after a partial read). Nothing is copied: the code, names, product, structure
and tests were written for this challenge.

Why medium: the reader is about 760 code lines across 17 files. The public
tests show only the ticket's own split (which the stub fails, alone among
the 8). The model has to find that two of three branches skip the check.
The ending can straddle reads (CR in one read, LF in the next, or the CR
alone in the CR-only branch), so a fix must track which ending byte comes
next. Fixing only `read_owed`, or always comparing from the start of CR LF,
passes the public tests and fails the hidden ones.

The public tests (8) cover the request line and headers, a Content-Length
body over reads, a chunked body in one read with an extension and a trailer,
a chunked body cut inside its data, a bad ending in one read and cut inside
the data, the body limit, and the session's 200 and 400. The hidden tests
(12 new, plus the 8 public, traced in `secret/TRACE.md`) run 11 malformed
endings, 8 valid uploads and 6 other bodies in every two-read split, many
three-read splits and byte by byte, against the one-read outcome. They also
cover cuts inside the CR LF, extensions and trailers, the size limit (also
for an upload that never ends), and the session's status and stored count.

## Fixes

- `secret/solution.patch`: the `check_ending` helper, called from
  `read_owed` and the CR-only branch.
- `alt-fixes/01-byte-at-a-time-ending.patch`: separate counters for data and
  ending bytes, and the ending is checked one byte at a time.
- `alt-fixes/02-hold-ending-bytes.patch`: collects the ending bytes across
  reads and checks them against CR LF once both are in.
- `alt-fixes/03-decode-from-the-start.patch`: keeps every body byte seen so
  far and decodes all of it from the start on each read, so a chunk is never
  resumed halfway (slow, but correct).
- `invalid-fixes/01-check-carried-bytes-only.patch` (grade 17/20): checks the
  ending in `read_owed` but not the CR in the CR-only branch. This is the
  admin self-test's separating fix (first sorted).
- `invalid-fixes/02-ending-offset-from-start.patch` (11/20): always compares
  against CR LF from its first byte, so an LF arriving after the CR is
  compared with CR, and valid uploads cut between CR and LF are refused.
- `invalid-fixes/03-collect-whole-body-first.patch` (16/20): holds the body
  until a rough scan finds its end, then decodes it in one pass. Some split
  malformed bodies are never answered (the scan never finds an end), and the
  size limit waits for the end of the upload.
- `invalid-fixes/04-check-only-complete-endings.patch` (17/20): checks the
  ending only when the read holds all of what is owed, so an ending split
  across reads goes unchecked.
- `invalid-fixes/05-check-final-lf-only.patch` (16/20): checks the CR in the
  CR-only branch, but only that the last ending byte is LF in `read_owed`.

## Gates

`scripts/verify.sh` (`RUBY_BIN` set to the CLI Ruby 4.0.9 bin dir): exact
counts, fresh repo per patch, `patch -p1 --fuzz=0 --batch`, patches only in
`src/`. It then runs the server's grading script, extracted from
`server/ruby_grader.go` with /work moved to a temp dir, for the solution and
every alt and invalid fix. Run 2026-12-12, darwin/arm64, Ruby 4.0.9:

```text
ok    stub public 7/8                 ok    stub grade 14/20
ok    solution public 8/8             ok    solution grade 20/20
ok    alt-01..03 public 8/8           ok    alt-01..03 grade 20/20
ok    invalid-01 public 8/8           ok    invalid-01 grade 17/20
ok    invalid-02 public 8/8           ok    invalid-02 grade 11/20
ok    invalid-03 public 8/8           ok    invalid-03 grade 16/20
ok    invalid-04 public 8/8           ok    invalid-04 grade 17/20
ok    invalid-05 public 8/8           ok    invalid-05 grade 16/20
ok    grading <each of the 9 patches> public and hidden, same counts
ruby-001: all checks passed
```

- Gate 1: `secret/TRACE.md`. Still needs the separate reviewer's pass.
- Gate 2: the reference fix and 3 alt fixes pass both suites. 5 invalid fixes
  pass public 8/8 and fail hidden.
- Gate 3: `secret/mutation/mutate.py`, results in `RESULTS.txt`. All 31
  non-equivalent mutants were killed (18 on the fix hunks, 13 on the decoder
  paths the fix relies on), with none marked equivalent. It takes under a
  minute and accepts mutant IDs to run in parts.
- Gate 4: `secret/repeat.sh 20` runs both suites on the reference fix 20
  times in a row, all green (public 8/8, grade 20/20 each time). The tests
  use no sockets, threads, sleeps, clocks or randomness, and the wrapper pins
  seed 0. A grade run takes about 1 second.
- Gate 5: the code and tests were written for this challenge and are not
  taken from any public repository. Chunked transfer coding is a public
  standard (RFC 9112). The bug class is modelled on a published fix, but the
  library, product, names, structure, comments and tests are original.

`go vet ./...` and `go test -count=1 ./...` in `server/` pass with ruby-001
present, so the description code-span check is satisfied.

## Publishing

1. Build `modelpuddle-ruby-base:1` on the droplet (`ops/publish-kinds-crr.sh
   ruby`) if it is not there yet.
2. Deploy a server that knows the ruby kind (branch feat/kinds-c-rust-ruby).
3. Check every patch with Linux GNU patch in the grading image, as
   `ops/NEW-KIND.md` asks. This was checked only with macOS patch here.
4. Run `scripts/verify.sh` and `secret/repeat.sh 20` in the droplet grader.
5. Publish and run:

```sh
sudo /usr/local/lib/modelpuddle/grader-selftest.sh /var/lib/modelpuddle/import/ruby-001
```

Before publishing: the gate 1 reviewer pass and the gate 6 pilot (3 models
by 3 seeds), and flip `status` from draft.

## Not overlapping

The other v2 drafts are go-003 (rate-limit gateway token bucket), c-001
(printer event ring buffer), rust-001 (config dotted keys), webdev-002
(spreadsheets) and webdev-003 (mesh triangulation). This one is an HTTP
chunked-body reader that must give the same result however the bytes are
split into reads, in a tide-gauge station. Its bug class (a check made only
on one read path) and its domain are both new.
