# Maintainer notes

Draft hard challenge, kind `flutter`, harness `0.1.3-dev`, the second Dart
one after dart-001. Only `repo/lib/` is editable; the locked manifests stay
outside it. The allowed paths, harness version (play-mode harness; bench runs
use the bench harness), context window (65536) and request cap (60 per turn)
follow dart-001's conventions. The cap stays at the default 60: the model has
to read about ten of the 19 library files, run the public tests, probe the
parser with a few small files of its own and edit three files, which fits
well inside 60 requests per turn.

This is the second design for dart-002. The first (commit acc387e, a
spreadsheet with corner-only range dependencies and breadth-first recalc)
overlapped webdev-002 and was replaced in full.

The app is `daybook`, a small pure-Dart iCalendar (.ics) library (1,759
lines in `lib/`, 19 files): line unfolding, content line and parameter
parsing (quoting, RFC 6868 `^` escapes), TEXT escaping, dates, times,
durations, weekly/daily/monthly/yearly recurrence, a component tree, an event
model with attendees and alarms, a writer that folds at 75 characters, and
an agenda builder, formatter and event card on top. Same runtime and same
`pubspec.lock` as dart-001 (Flutter 3.47.9, Dart 3.13.7, only `flutter_test`
from the SDK); only the package name in `pubspec.yaml` differs.

The ticket describes symptoms in the agenda and the parsed events only. The
bug class is tokenizer and decoder state: what one wrap marker or one escape
means, and in which order splitting and decoding happen. There are three root
causes, none where the symptom shows:

1. `lib/src/ics/source_lines.dart`, `unfoldLines`: only a leading space marks
   a wrapped line, and `trimLeft()` then drops every leading space. A wrap
   just before a space glues two words together, and a tab-wrapped line
   becomes a new line that `parseContentLine` rejects, so the rest of the
   text is lost with a warning. The fix accepts a space or a tab and removes
   exactly one character.
2. `lib/src/model/text_cleanup.dart`, `cleanMultiline`: the description,
   already decoded by `decodeValue`, is decoded a second time (its doc
   comment presents this as tolerance for apps that write a literal `\n`).
   `\\\\fs01\\new-hires` becomes `\fs01`, a line break and `ew-hires`. Titles
   and locations do not go through it, so they look right, which points away
   from the value decoder.
3. `lib/src/ics/property_values.dart`, `decodeValue` for TEXT lists: the list
   is decoded first and split on commas afterwards, so `Lee\, Sam` becomes two
   categories. The fix splits on unescaped commas first, then decodes each
   item.

`unescapeText` itself is correct, which is the trap: the tempting fixes
change it, or drop decoding in the wrong layer. A complete fix needs all
three, must keep a wrap inside a word joining the word, must work with LF and
CRLF files, and must keep `\n`, `\N`, `\,` and `\;` decoding in titles,
locations and descriptions alike. `secret/TRACE.md` maps every hidden test to
its ticket sentence.

`scripts/run-tests.sh` is byte-identical to dart-001's wrapper, so the fixed
public bundle allowlist is unchanged. Prepare the runtime with
`puddle challenge setup dart-002` (it writes the ready marker for this
pubspec), then, with every temporary path on a scratch disk:

```sh
TMPDIR=<scratch>/tmp FLUTTER_BIN=<runtime>/bin PUB_CACHE=<runtime>/pub-cache \
  challenges/dart-002/scripts/verify.sh
TMPDIR=<scratch>/tmp PATH=<runtime>/bin:$PATH PUB_CACHE=<runtime>/pub-cache \
  python3 -I -B challenges/dart-002/secret/mutation/mutate.py
```

Both scripts stop a hung test run after a timeout (600 s per run in the
verifier, 300 s per mutant) instead of stalling.

The verifier applies each patch to a fresh repo copy with
`patch -p1 --fuzz=0 --batch` and checks exact counts: the stub scores public
3/4 and grade 6/16; the solution and the three alternatives score 4/4 and
16/16:

| Fix | How |
|---|---|
| solution | space or tab, `substring(1)`; second decode removed from `cleanMultiline`; new `splitTextList` (escape-aware) then `unescapeText` per item |
| alt 01-regex-unfold-raw-description | folds removed from the whole source with one regex before splitting; the reader passes the raw DESCRIPTION value to `cleanMultiline`, which then decodes once; a private character scanner splits lists |
| alt 02-charset-unfold-lookbehind-split | `' \t'.contains(text[0])`; second decode removed; lists split with a `(?<!\\),` lookbehind |
| alt 03-single-pass-list-decoder | fold marker as a `^[ \t]` regex with `replaceFirst`; `cleanMultiline` rewritten line by line without decoding; a one-pass `decodeTextList` that splits and decodes together |

Each invalid fix passes public 4/4 and fails a named set of hidden tests:

| Invalid fix | Grade | What it gets wrong |
|---|---|---|
| 01-space-only-fold | 13/16 | `substring(1)` for spaces, tabs still not a wrap; both decode bugs fixed |
| 02-fold-only | 12/16 | wraps fixed, both decode bugs left |
| 03-crlf-only-unfold | 15/16 | folds removed only after CRLF (`\r\n[ \t]`), so LF files keep the old bug; decode bugs fixed |
| 04-raw-text-values | 12/16 | stops decoding TEXT in `decodeValue` and keeps `cleanMultiline`'s, so titles and locations keep their escapes |
| 05-split-before-decode-naive | 14/16 | splits lists before decoding, but on every comma, escaped or not |
| 06-keep-literal-newlines | 13/16 | replaces the second decode with `replaceAll(r'\n', '\n')`, keeping the doc comment's "literal \n" feature, which still breaks `\\new-hires` |
| 07-collapse-wrap-spaces | 15/16 | keeps one space for a run of leading spaces after the wrap marker, so a wrap followed by two spaces loses one |
| 08-list-unescape-commas-only | 15/16 | splits lists with a lookbehind, then turns only `\,` into a comma, so `\;` and `\\` stay encoded in categories |

The admin self-test picks the first sorted invalid fix, 01-space-only-fold.

`secret/mutation/mutate.py` mutates the reference fix and the code it relies
on (line splitting, `unfoldLines`, `unescapeText`, `splitTextList`, the TEXT
and TEXT list cases of `decodeValue`, `cleanMultiline`, `escapeText` and the
writer's `foldLine`): 42 mutants, 4 declared equivalent with
reasons, each checked to really survive. It fails below a 90% kill rate. At
authoring (2026-11-27) it killed 37 of 38 non-equivalent mutants (97.4%),
and the same again after the review added two test lines. The
one survivor writes a raw line break for a lone carriage return in
`escapeText`; no test text holds a lone carriage return, since the ticket says
nothing about one.

Determinism: the tests use no clock, randomness, IO ordering or hash order.
On 2026-11-27 the reference fix ran 20
times in a row through `run-tests.sh` (public 4/4 and grade 16/16 every
time), and once more under each of TZ=America/Los_Angeles, Asia/Kolkata and
Pacific/Chatham (a copy of the wrapper with its `TZ=UTC` replaced): all
green. After the review's test changes it ran 20 more times, all green. Every run was under `nice -n 15` with a hard timeout.

Originality: every line of `lib/`, the tests and the fixes was written for
this challenge, from scratch, without consulting or fetching any outside
code. The library follows the public iCalendar format (RFC 5545 line
folding and TEXT escaping, RFC 6868 parameter escapes) as any reader of it
would; it copies no real project's code, names or structure, and adds no pub
dependency.

`server/flutter_test.go` and the other Go tests hardcode dart-001; dart-002
is not added there.

Docker is unavailable on the implementation Mac. Before publication the owner
must build the challenge image on linux/amd64 (base `modelpuddle-flutter-base:1`),
check every patch with GNU patch, run both suites with dead download URLs
under UID/GID 10001:10001 and the real resource limits, run the droplet
self-test, and run the model pilots.
