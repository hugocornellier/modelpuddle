# Maintainer notes

Draft medium challenge, kind `flutter`, harness `0.1.3-dev`. Only `repo/lib/`
is editable. The harness version, request cap (60 per turn), allowed paths
and context window (65536) match flutter-001. The runtime is the same pinned
Flutter **3.47.9** / Dart **3.13.7**, and `repo/pubspec.yaml`,
`repo/pubspec.lock` and `scripts/run-tests.sh` are byte-for-byte the same as
flutter-001's, so one `puddle challenge setup` prepares both (ready markers
are keyed by the two manifests). Runtime pins, archive checksums, the offline
package handling, the reporter and the image build are described in
`challenges/flutter-001/README.md` and apply here unchanged.

## The bug (spoiler)

`repo/lib` is a 708-line Material grocery list in 11 files: the model
(`ShoppingList`, `GroceryItem`, a name-to-aisle guesser), a `ListOptions`
view (sort by Added, Name or Aisle; Hide ticked), and one screen whose rows
(`ItemTile`) each have a tick box, a note field, a quantity stepper and a
bin. Two separate faults, and the ticket's symptoms need both fixed:

1. **Wiring by position.** `BasketScreen._buildRow` gets the row's index in
   the *shown* list (sorted and filtered) and passes it to
   `toggleAt`/`removeAt`/`setQuantityAt`/`setNoteAt`, which index the
   *underlying* list in the order items were added. As soon as the shown
   order differs (any sort, or Hide ticked), every control changes the
   wrong item.
2. **Row state by position.** `ItemTile` is stateful: its note
   `TextEditingController` is made once in `initState` from the item's
   note. Rows are not keyed, so when rows move (sort, hide, show, remove)
   Flutter reuses each State by position and the field keeps showing the
   previous item's note.

Fixing only (1) leaves notes wandering; fixing only (2) leaves controls
hitting the wrong item. The identity used must be the item, not its name:
the ticket's two "Apples" lines must stay separate. Both public tests are
the ticket's own examples (the bin with Hide ticked on; a note after a
removal); the sorted cases, typed notes and same-name lines are hidden.

- `secret/solution.patch`: model methods by id (`toggle`, `remove`,
  `setQuantity`, `setNote`), rows keyed by `ValueKey(item.id)` and wired by
  id.
- `secret/alt-fixes/identity.patch`: `ObjectKey(item)`, index methods kept,
  the index looked up with `indexOf(item)` when a control is used.
- `secret/alt-fixes/lifted-notes.patch`: rows not keyed; the screen owns one
  note controller per item id (pruned after removal) and passes it to the
  tile; controls look the index up by id.
- `secret/alt-fixes/resync.patch`: rows not keyed; model methods take the
  item; the tile resyncs its note field in `didUpdateWidget` when it is
  handed a different item.
- `secret/invalid-fixes/`: `01-remove-only` (the selected separating fix for
  the admin self-test), `02-by-name`, `03-resync-on-name`,
  `04-note-by-position`, `05-mapped-when-hidden`, `06-no-sort`,
  `07-controller-per-build`. Each passes public 2/2
  and fails grade; `secret/TRACE.md` lists which tests catch each one, and
  `verify.sh` checks that exact failing set.

## Gates

1. **Trace.** `secret/TRACE.md` maps each of the 11 grade tests to the
   ticket sentence it enforces. Tests read only what is on screen (names,
   tick boxes, quantities, note text) and touch only visible controls.
2. **Fixes.** `scripts/verify.sh` on 2026-11-27, pinned native arm64
   runtime, both download URLs dead:

   ```text
   ok    stub: public 0/2, grade 0/11
   ok    solution: public 2/2, grade 11/11
   ok    alt-identity: public 2/2, grade 11/11
   ok    alt-lifted-notes: public 2/2, grade 11/11
   ok    alt-resync: public 2/2, grade 11/11
   ok    invalid-01-remove-only: public 2/2, grade 8/11
   ok    invalid-02-by-name: public 2/2, grade 9/11
   ok    invalid-03-resync-on-name: public 2/2, grade 10/11
   ok    invalid-04-note-by-position: public 2/2, grade 10/11
   ok    invalid-05-mapped-when-hidden: public 2/2, grade 7/11
   ok    invalid-06-no-sort: public 2/2, grade 10/11
   ok    invalid-07-controller-per-build: public 2/2, grade 10/11
   ok    injected-test-zz_test.dart: public 0/2, grade 0/11
   ok    injected-lib-nested-zz_test.dart: public 0/2, grade 0/11
   ok    injected-lib-flutter_test_config.dart: public 0/2, grade 0/11
   ok    injected-test-flutter_test_config.dart: public 0/2, grade 0/11
   ok    compile-error: failing nonempty report
   ok    zero-tests: failing nonempty report
   ok    skipped: failing nonempty report
   flutter-002: all checks passed
   ```

3. **Mutation.** `secret/mutation/mutate.py` makes 42 mutants of the
   reference fix (row keys and callbacks, the id lookups, the tile's note
   field and controls). 5 are declared equivalent, with the reason in the
   script (`ObjectKey(item)`, `lastWhere` on a unique id, `remove(_byId)`,
   `setNote` without notifying, and `clearTicked` without notifying, which
   the ticket does not cover). All 37 others are killed: **100%**. A
   removed `notifyListeners();` is replaced with `{}`, so no mutant is a
   compile error counted as killed.
   Two survived the first suite and were closed with ticket-backed tests:
   `ValueKey(item.note)` (the row is rebuilt on every key, so typing a note
   loses the field after the first letter; killed by typing one key at a
   time, S3) and `_items[id - 1]` (wrong item once anything has been
   removed; killed by `after a removal, every control changes the item on
   its row`, S5).
4. **Flakes.** Public plus grade on the reference fix, 20 times in a row:
   20/20 green (2/2 and 11/11 each time). Every test uses explicit
   `pump`/`pumpAndSettle` after each action, a fixed 800x1400 window so all
   rows are built, no timers, clock, randomness, network, goldens or
   animations beyond Material's settled ink.
5. **Originality.** The app, ticket and tests were written for this
   challenge, not adapted from a tutorial or repo. Distinctive strings
   ("Everything left is ticked off", `setNoteAt`/`toggleAt`/`setQuantityAt`
   together, "Hide ticked" with `ListOptions`) have no GitHub code search
   hits (2026-11-27). The one hit for `guessAisle` is an unrelated
   TypeScript test. The app shares only its theme (a grocery list) and
   manifests with flutter-001, whose bug (added items not shown) is
   unrelated.

Not run locally: gate 4 in the droplet grader, gate 6 (pilot).

## Request cap

60, the same as the other challenges. The workspace has 14 files; the
largest Dart file is under 3 KB and the lock file 5.4 KB, so every file is
one read. A careful run reads the screen, tile, model and options files
(about 6 to 9 reads), runs the public tests 3 to 5 times and edits 2 or 3
files: about 20 to 35 requests.

## Publish notes

Same steps as flutter-001: build the challenge image on linux/amd64 from
`modelpuddle-flutter-base:1` without pulling, check every patch with GNU
patch, run both suites with dead download URLs as UID/GID 10001:10001 under
the real limits, and run the grader self-test before publishing:

```sh
sudo /usr/local/lib/modelpuddle/grader-selftest.sh /var/lib/modelpuddle/import/flutter-002
```

The self-test's invalid fix is `01-remove-only` (public pass, hidden fail).
Run the flake gate (20 runs) once more in the droplet grader, then the
pilot. Status stays `draft` until both pass.
